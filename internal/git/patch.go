package git

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

// Patch is a self-contained snapshot: reopening it never reads worktree files.
type Patch struct {
	Raw   string
	Files []PatchFile
}

type PatchFile struct {
	Change         FileChange
	Content        string
	Diff           *DiffInfo
	BinaryRevision string `json:",omitempty"`
	// Known is nil for complete content, otherwise it identifies the lines
	// supplied by the patch.  Empty placeholders must never become anchors.
	Known map[int]bool
}

// ParsePatch accepts Git-style unified diffs, including git show preambles.
func ParsePatch(r io.Reader) (*Patch, error) {
	return parsePatch(r, true)
}

// ParseRemotePatch builds a patch using only the content received from the forge.
func ParseRemotePatch(r io.Reader) (*Patch, error) {
	return parsePatch(r, false)
}

func parsePatch(r io.Reader, useLocalObjects bool) (*Patch, error) {
	const maxBytes = 64 << 20
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading diff: %w", err)
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("diff exceeds 64 MiB")
	}
	if len(raw) == 0 {
		return &Patch{}, nil
	}
	files, _, err := gitdiff.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parsing diff: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no file changes found in diff")
	}
	p := &Patch{Raw: string(raw)}
	seen := make(map[string]int)
	groups := make(map[string][]*gitdiff.File)
	for _, f := range files {
		path := f.NewName
		if f.IsDelete {
			path = f.OldName
		}
		if !filepath.IsLocal(path) || strings.ContainsRune(path, '\x00') {
			return nil, fmt.Errorf("invalid diff path %q", path)
		}
		path = filepath.ToSlash(filepath.Clean(path))
		pf := PatchFile{Change: FileChange{Path: path, Binary: f.IsBinary}, Diff: diffInfo([]*gitdiff.File{f})}
		pf.Change.OldSymlink = !f.IsNew && f.OldMode == 0120000
		pf.Change.Symlink = !f.IsDelete && (f.NewMode == 0120000 || f.NewMode == 0 && pf.Change.OldSymlink)
		pf.BinaryRevision = patchBinaryRevision(f)
		pf.Change.BinarySizes = patchBinarySizes(f)
		switch {
		case f.IsDelete:
			pf.Change.Status = StatusDeleted
		case f.IsNew:
			pf.Change.Status = StatusAdded
		case f.IsRename || f.IsCopy:
			pf.Change.Status = StatusRenamed
			pf.Change.OldPath = f.OldName
		}
		if !f.IsBinary && !f.IsDelete {
			pf.Content, pf.Known, err = patchContent(f, useLocalObjects)
			if err != nil {
				return nil, fmt.Errorf("reading diff for %s: %w", path, err)
			}
			if pf.Change.Symlink && pf.Known != nil {
				if target, complete := patchLinkTarget(f, false); complete {
					pf.Content, pf.Known = target, nil
				}
			}
		}
		if i, exists := seen[path]; exists {
			previous := &p.Files[i]
			// A Git type change is emitted as a deletion and an addition at
			// the same path. Keep both sides in a single reviewable file.
			if previous.Change.Status != StatusDeleted || pf.Change.Status != StatusAdded || previous.Change.OldSymlink == pf.Change.Symlink {
				return nil, fmt.Errorf("duplicate diff path %q; supply a single combined diff", path)
			}
			pf.Change.Status = StatusModified
			pf.Change.OldSymlink = previous.Change.OldSymlink
			pf.Change.Binary = pf.Change.Binary || previous.Change.Binary
			if pf.BinaryRevision == "" {
				pf.BinaryRevision = previous.BinaryRevision
			}
			pf.Diff = diffInfo(append(groups[path], f))
			*previous = pf
			continue
		}
		seen[path] = len(p.Files)
		groups[path] = []*gitdiff.File{f}
		p.Files = append(p.Files, pf)
	}
	return p, nil
}

// A link target may contain multiple lines. Only make a patch-only target
// navigable when we know its full bytes, including the end of the last line.
func patchLinkTarget(file *gitdiff.File, before bool) (string, bool) {
	var target strings.Builder
	next := int64(1)
	complete := false
	for _, fragment := range file.TextFragments {
		position, count := fragment.NewPosition, fragment.NewLines
		if before {
			position, count = fragment.OldPosition, fragment.OldLines
		}
		if count == 0 {
			continue
		}
		if position != next {
			return "", false
		}
		for _, line := range fragment.Lines {
			if before && line.Old() || !before && line.New() {
				target.WriteString(line.Line)
				complete = line.NoEOL()
			}
		}
		next += count
	}
	complete = complete || before && file.IsDelete || !before && file.IsNew
	if !complete {
		return "", false
	}
	return target.String(), true
}

func patchBinarySizes(file *gitdiff.File) *BinarySizes {
	forward, reverse := file.BinaryFragment, file.ReverseBinaryFragment
	if sizes := binaryFragmentSizes(forward); sizes != nil {
		return sizes
	}
	if sizes := binaryFragmentSizes(reverse); sizes != nil {
		return &BinarySizes{Before: sizes.After, After: sizes.Before}
	}
	forwardLiteral := forward != nil && forward.Method == gitdiff.BinaryPatchLiteral
	reverseLiteral := reverse != nil && reverse.Method == gitdiff.BinaryPatchLiteral
	switch {
	case file.IsNew && forwardLiteral:
		return &BinarySizes{After: forward.Size}
	case file.IsDelete && reverseLiteral:
		return &BinarySizes{Before: reverse.Size}
	case forwardLiteral && reverseLiteral:
		return &BinarySizes{Before: reverse.Size, After: forward.Size}
	}
	return nil
}

func binaryFragmentSizes(fragment *gitdiff.BinaryFragment) *BinarySizes {
	if fragment == nil || fragment.Method != gitdiff.BinaryPatchDelta {
		return nil
	}
	// Git deltas begin with the source and result sizes. Read just the
	// header, without expanding or applying the patch.
	header := bufio.NewReaderSize(fragment.Data(), 2*binary.MaxVarintLen64)
	before, err := binary.ReadUvarint(header)
	if err != nil || before > math.MaxInt64 {
		return nil
	}
	after, err := binary.ReadUvarint(header)
	if err != nil || after > math.MaxInt64 {
		return nil
	}
	return &BinarySizes{Before: int64(before), After: int64(after)}
}

func patchBinaryRevision(f *gitdiff.File) string {
	if !f.IsBinary || f.BinaryFragment == nil && (f.OldOIDPrefix == "" || f.NewOIDPrefix == "") {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(f.String())))
}

func patchContent(f *gitdiff.File, useLocalObjects bool) (string, map[int]bool, error) {
	// Apply to the old blob rather than using the current file, which may
	// belong to an entirely different revision.  This also handles worktree
	// diffs whose new blob has never been written to the object database.
	if f.IsNew {
		var out bytes.Buffer
		if err := gitdiff.Apply(&out, bytes.NewReader(nil), f); err != nil {
			return "", nil, err
		}
		return out.String(), nil, nil
	}
	if useLocalObjects && validObjectPrefix(f.OldOIDPrefix) {
		if old, err := gitCommand("cat-file", "blob", f.OldOIDPrefix); err == nil {
			var out bytes.Buffer
			if err := gitdiff.Apply(&out, strings.NewReader(old), f); err == nil {
				return out.String(), nil, nil
			}
		}
	}

	// A unified diff need not contain enough context to reconstruct a file.
	// Keep its original coordinates while explicitly tracking unknown lines.
	known := make(map[int]bool)
	var lines []string
	lastEnd := int64(0)
	for _, frag := range f.TextFragments {
		end := frag.NewPosition + frag.NewLines
		if frag.NewPosition < lastEnd || end > 1_000_000 {
			return "", nil, fmt.Errorf("overlapping hunks or line number exceeds 1000000")
		}
		lastEnd = end
		pos := int(frag.NewPosition)
		for _, line := range frag.Lines {
			if !line.New() {
				continue
			}
			for len(lines) < pos {
				lines = append(lines, "")
			}
			lines[pos-1] = strings.TrimSuffix(line.Line, "\n")
			known[pos] = true
			pos++
		}
		// A zero-context deletion still needs its new-side anchor represented.
		for len(lines) < int(frag.NewPosition) {
			lines = append(lines, "")
		}
	}
	return strings.Join(lines, "\n"), known, nil
}

func validObjectPrefix(s string) bool {
	if len(s) < 4 || len(s) > 64 || strings.Trim(s, "0") == "" {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}

func (p *Patch) Changes() []FileChange {
	files := make([]FileChange, 0, len(p.Files))
	for _, f := range p.Files {
		files = append(files, f.Change)
	}
	return files
}

func (p *Patch) File(path string) *PatchFile {
	for i := range p.Files {
		if p.Files[i].Change.Path == path {
			return &p.Files[i]
		}
	}
	return nil
}

func LoadPatch(path string) (*Patch, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading diff snapshot: %w", err)
	}
	var p Patch
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("parsing diff snapshot: %w", err)
	}
	if len(p.Files) == 0 && p.Raw != "" {
		return nil, fmt.Errorf("empty diff snapshot")
	}
	// Recover display coordinates and binary revisions from older snapshots,
	// without reading files or applying the patch again.
	hasBinaryData := strings.Contains(p.Raw, "\nGIT binary patch")
	missing, hasEOF := false, false
	for _, file := range p.Files {
		hasEOF = hasEOF || file.Diff != nil && (file.Diff.OldNoFinalNewline != 0 || file.Diff.NewNoFinalNewline != 0)
		missing = missing || file.Diff != nil && file.Diff.CommonLines == nil ||
			file.Change.IsBinary() && (file.BinaryRevision == "" || hasBinaryData && file.Change.BinarySizes == nil)
	}
	missingEOF := !hasEOF && strings.Contains(p.Raw, "\n\\ No newline at end of file")
	if (missing || missingEOF) && p.Raw != "" {
		files, _, err := gitdiff.Parse(strings.NewReader(p.Raw))
		if err != nil {
			return nil, fmt.Errorf("parsing saved diff: %w", err)
		}
		for _, file := range files {
			path := file.NewName
			if file.IsDelete {
				path = file.OldName
			}
			saved := p.File(filepath.ToSlash(filepath.Clean(path)))
			if saved == nil {
				continue
			}
			if saved.Diff != nil && (saved.Diff.CommonLines == nil || missingEOF) {
				info := diffInfo([]*gitdiff.File{file})
				if saved.Diff.CommonLines == nil {
					saved.Diff.CommonLines = info.CommonLines
				}
				saved.Diff.OldNoFinalNewline = max(saved.Diff.OldNoFinalNewline, info.OldNoFinalNewline)
				saved.Diff.NewNoFinalNewline = max(saved.Diff.NewNoFinalNewline, info.NewNoFinalNewline)
			}
			if saved.BinaryRevision == "" {
				saved.BinaryRevision = patchBinaryRevision(file)
			}
			if saved.Change.BinarySizes == nil {
				saved.Change.BinarySizes = patchBinarySizes(file)
			}
		}
	}
	return &p, nil
}
