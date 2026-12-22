package git

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

// ReviewSource describes both sides of a code review without treating refs as
// command options or reading working-tree contents for committed comparisons.
type ReviewSource struct {
	TextconvDrivers []string `json:"textconv_drivers,omitempty"`
	Scope           string
	Range           string
	Base            string
	Head            string
}

// IsCommitRange distinguishes an explicit A..B or A...B range from a single
// revision, which also uses two trees for its diff.
func (s ReviewSource) IsCommitRange() bool {
	return s.Scope == "range" && strings.Contains(s.Range, "..")
}

type Commit struct {
	ID, ShortID, Subject string
}

// Commits lists the head side of the resolved comparison, newest first.
func (s ReviewSource) Commits() ([]Commit, error) {
	if !s.IsCommitRange() {
		return nil, nil
	}
	out, err := gitCommand("log", "--no-color", "--no-show-signature", "--topo-order", "-z", "--format=%H%x00%h%x00%s", s.Base+".."+s.Head, "--")
	if err != nil {
		return nil, err
	}
	var commits []Commit
	for out != "" {
		var c Commit
		c.ID, out, _ = strings.Cut(out, "\x00")
		c.ShortID, out, _ = strings.Cut(out, "\x00")
		c.Subject, out, _ = strings.Cut(out, "\x00")
		commits = append(commits, c)
	}
	return commits, nil
}

type CommitDetails struct {
	Parent                string
	Author, Date, Message string
	Files                 []CommitFileStat
}

type CommitFileStat struct {
	FileChange
	Added, Deleted int
}

// commitStatRecords reads one NUL-delimited file list per commit. An empty
// token before each SHA separates commits, even when a commit has no changes.
func commitStatRecords(batch []Commit, flag string) ([]string, error) {
	args := []string{"log", "--no-walk=unsorted", "--no-color", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--find-renames", "--diff-merges=first-parent", "--root", "-z", "--format=%x00%H", flag}
	for _, c := range batch {
		args = append(args, c.ID)
	}
	out, err := gitCommand(append(args, "--")...)
	if err != nil {
		return nil, err
	}
	records := strings.Split(strings.TrimPrefix(out, "\x00"), "\x00\x00")
	if len(records) != len(batch) {
		return nil, fmt.Errorf("unexpected number of commit records for %s", flag)
	}
	for i, record := range records {
		id, data, _ := strings.Cut(record, "\x00")
		if id != batch[i].ID {
			return nil, fmt.Errorf("missing %s for %s", flag, batch[i].ID)
		}
		records[i] = strings.TrimPrefix(data, "\n")
	}
	return records, nil
}

// ReadCommitDetails preserves picker order, including across merge branches.
func ReadCommitDetails(commits []Commit) ([]CommitDetails, error) {
	details := make([]CommitDetails, 0, len(commits))
	for len(commits) > 0 {
		batch := commits[:min(128, len(commits))]
		args := []string{"log", "--no-walk=unsorted", "--no-color", "--no-show-signature", "-z", "--format=%H%x00%an <%ae>%x00%aI%x00%B"}
		for _, c := range batch {
			args = append(args, c.ID)
		}
		out, err := gitCommand(append(args, "--")...)
		if err != nil {
			return nil, err
		}
		names, err := commitStatRecords(batch, "--raw")
		if err != nil {
			return nil, err
		}
		nums, err := commitStatRecords(batch, "--numstat")
		if err != nil {
			return nil, err
		}
		batchStart := len(details)
		for i, c := range batch {
			id, rest, _ := strings.Cut(out, "\x00")
			author, rest, _ := strings.Cut(rest, "\x00")
			date, rest, _ := strings.Cut(rest, "\x00")
			message, next, ok := strings.Cut(rest, "\x00")
			if id != c.ID || !ok {
				return nil, fmt.Errorf("missing commit details for %s", c.ID)
			}
			detail := CommitDetails{Author: author, Date: date, Message: message}
			counts := parseNumstatZ(nums[i])
			for _, file := range parseNameStatusZ(names[i]) {
				n, ok := counts[file.Path]
				if !ok {
					return nil, fmt.Errorf("missing line counts for %s in %s", file.Path, id)
				}
				file.Binary = n.Binary
				detail.Files = append(detail.Files, CommitFileStat{FileChange: file, Added: n.Added, Deleted: n.Deleted})
			}
			details = append(details, detail)
			out = next
		}
		var sizes []binarySizeRequest
		for i, commit := range batch {
			source := ReviewSource{Scope: "range", Base: commit.ID + "^", Head: commit.ID}
			for j := range details[batchStart+i].Files {
				file := &details[batchStart+i].Files[j].FileChange
				if file.IsBinary() || file.IsRasterImage() {
					sizes = append(sizes, source.binarySizeRequest(file))
				}
			}
		}
		if err := loadBinarySizes(sizes); err != nil {
			return nil, err
		}
		commits = commits[len(batch):]
	}
	return details, nil
}

// Fingerprint detects source changes without loading file contents or running
// text conversions.  Working files contribute their size, mode, and mtime;
// committed and index contents contribute Git object IDs.
func (s ReviewSource) Fingerprint(files []FileChange) (string, error) {
	out, err := gitCommand(append(s.diffArgs(), "--raw", "--no-abbrev", "-z", "--")...)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	if err := encoder.Encode(struct {
		Source ReviewSource
		Files  []FileChange
		Raw    string
	}{s, files, out}); err != nil {
		return "", err
	}
	if s.Scope == "all" || s.Scope == "unstaged" {
		for _, file := range files {
			if file.Status == StatusDeleted {
				continue
			}
			info, err := os.Lstat(file.Path)
			if err != nil {
				return "", err
			}
			if err := encoder.Encode(struct {
				Path     string
				Size     int64
				Modified int64
				Mode     os.FileMode
			}{file.Path, info.Size(), info.ModTime().UnixNano(), info.Mode()}); err != nil {
				return "", err
			}
		}
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func resolveCommit(ref string) (string, error) {
	out, err := gitCommand("rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	return strings.TrimSpace(out), err
}

// ResolveCommit compares a commit with its first parent, or the empty tree
// for a root commit.  It uses the same snapshot representation as a range.
func ResolveCommit(value string) (ReviewSource, error) {
	head, err := resolveCommit(value)
	if err != nil {
		return ReviewSource{}, err
	}
	out, err := gitCommand("rev-list", "--parents", "-n", "1", head)
	if err != nil {
		return ReviewSource{}, err
	}
	parents := strings.Fields(out)
	var base string
	if len(parents) > 1 {
		base = parents[1]
	} else {
		out, err := gitCommand("mktree")
		if err != nil {
			return ReviewSource{}, err
		}
		base = strings.TrimSpace(out)
	}
	return ReviewSource{Scope: "range", Range: value, Base: base, Head: head}, nil
}

func ResolveRange(value string) (ReviewSource, error) {
	separator := ".."
	if strings.Contains(value, "...") {
		separator = "..."
	}
	left, right, ok := strings.Cut(value, separator)
	if !ok || strings.Contains(right, "..") {
		return ReviewSource{}, fmt.Errorf("range must be A..B or A...B")
	}
	if left == "" {
		left = "HEAD"
	}
	if right == "" {
		right = "HEAD"
	}
	base, err := resolveCommit(left)
	if err != nil {
		return ReviewSource{}, err
	}
	head, err := resolveCommit(right)
	if err != nil {
		return ReviewSource{}, err
	}
	if separator == "..." {
		out, err := gitCommand("merge-base", "--all", base, head)
		if err != nil {
			return ReviewSource{}, err
		}
		bases := strings.Fields(out)
		if len(bases) != 1 {
			return ReviewSource{}, fmt.Errorf("range requires a unique merge base")
		}
		base = bases[0]
	}
	return ReviewSource{Scope: "range", Range: value, Base: base, Head: head}, nil
}

func (s ReviewSource) diffArgs() []string {
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--find-renames"}
	switch s.Scope {
	case "staged":
		return append(args, "--cached")
	case "unstaged":
		return args
	case "range":
		return append(args, s.Base, s.Head)
	default:
		base := s.Base
		if base == "" {
			base = "HEAD"
		}
		return append(args, base)
	}
}

func (s ReviewSource) Files() ([]FileChange, error) {
	out, err := gitCommand(append(s.diffArgs(), "--raw", "-z", "--")...)
	if err != nil {
		return nil, err
	}
	files := parseNameStatusZ(out)
	out, err = gitCommand(append(s.diffArgs(), "--numstat", "-z", "--")...)
	if err != nil {
		return nil, err
	}
	counts := parseNumstatZ(out)
	for i := range files {
		files[i].Binary = counts[files[i].Path].Binary
	}
	if s.Scope == "all" || s.Scope == "unstaged" {
		paths, err := untrackedFiles()
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			info, err := os.Lstat(path)
			if err != nil {
				return nil, err
			}
			files = append(files, FileChange{Path: path, Status: StatusUntracked, Symlink: info.Mode()&os.ModeSymlink != 0})
		}
	}
	paths := make([]string, len(files))
	for i, file := range files {
		paths[i] = file.Path
	}
	conversions, err := textconvsForPaths(paths, s.TextconvDrivers)
	if err != nil {
		return nil, err
	}
	var sizes []binarySizeRequest
	for i := range files {
		if files[i].Symlink || files[i].OldSymlink {
			continue
		}
		conversion := conversions[files[i].Path]
		files[i].Textconv = conversion
		if conversion.Command != "" {
			files[i].Binary = false
		}
		if files[i].IsBinary() || files[i].IsRasterImage() {
			sizes = append(sizes, s.binarySizeRequest(&files[i]))
		}
	}
	if err := loadBinarySizes(sizes); err != nil {
		return nil, err
	}
	return files, nil
}

// Diffs loads the requested text diffs together.  Renames and text conversions
// retain their per-file checks and path pairing.
func (s ReviewSource) Diffs(changes []FileChange) (map[string]*DiffInfo, error) {
	diffs := make(map[string]*DiffInfo, len(changes))
	paths := make(map[string]bool, len(changes))
	for _, change := range changes {
		if change.IsBinary() && !change.IsMixedSymlink() || change.Status == StatusUntracked {
			continue
		}
		if change.OldPath != "" || len(s.TextconvDrivers) > 0 {
			source := s
			if change.Symlink || change.OldSymlink {
				source.TextconvDrivers = nil
			}
			diff, err := source.Diff(change.Path, change.OldPath)
			if err != nil {
				return nil, err
			}
			diffs[change.Path] = diff
			continue
		}
		paths[change.Path] = true
	}
	if len(paths) > 0 {
		// Git emits two patches at one path when the file type changes.
		args := append(s.diffArgs(), "--no-renames", "--")
		out, err := gitCommand(args...)
		if err != nil {
			return nil, err
		}
		files, _, err := gitdiff.Parse(strings.NewReader(out))
		if err != nil {
			return nil, err
		}
		grouped := make(map[string][]*gitdiff.File)
		for _, file := range files {
			path := file.NewName
			if file.IsDelete {
				path = file.OldName
			}
			if paths[path] {
				grouped[path] = append(grouped[path], file)
			}
		}
		for path, group := range grouped {
			diffs[path] = diffInfo(group)
		}
	}
	for _, change := range changes {
		if change.OldSymlink && diffs[change.Path] != nil {
			path := change.Path
			if change.OldPath != "" {
				path = change.OldPath
			}
			target, err := s.BeforeContent(path)
			if err != nil {
				return nil, err
			}
			diffs[change.Path].OldLinkTarget = string(target)
		}
	}
	return diffs, nil
}

// Diff returns the diff of path.  oldPath is the file's previous path when it
// was renamed, else "".
func (s ReviewSource) Diff(path, oldPath string) (*DiffInfo, error) {
	conversion, err := textconvForPath(path, s.TextconvDrivers)
	if err != nil {
		return nil, err
	}
	args := s.diffArgs()
	if oldPath != "" && oldPath != path {
		oldConversion, err := textconvForPath(oldPath, s.TextconvDrivers)
		if err != nil {
			return nil, err
		}
		if conversion != oldConversion {
			return nil, fmt.Errorf("textconv drivers differ across rename from %s to %s", oldPath, path)
		}
	}
	if conversion.Command != "" {
		args = append(args, "--textconv")
	}
	out, err := gitCommand(append(args, diffPathspec(path, oldPath)...)...)
	if err != nil {
		return nil, err
	}
	if !utf8.ValidString(out) || strings.ContainsRune(out, '\x00') {
		if conversion.Command != "" {
			return nil, fmt.Errorf("textconv %s for %s did not produce UTF-8 text", conversion.Driver, path)
		}
	}
	files, _, err := gitdiff.Parse(strings.NewReader(out))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, nil
	}
	return diffInfo(files), nil
}

func (s ReviewSource) Content(path string) ([]byte, error) {
	switch s.Scope {
	case "staged":
		return FileContentFromIndex(path)
	case "range":
		out, err := gitCommand("show", s.Head+":"+path)
		return []byte(out), err
	default:
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			return []byte(target), err
		}
		return os.ReadFile(path)
	}
}

// BeforeContent returns the original blob on the old side of the comparison.
func (s ReviewSource) BeforeContent(path string) ([]byte, error) {
	out, err := gitCommand("cat-file", "blob", "--", s.previewRef(path, true))
	return []byte(out), err
}

// PreviewContent bounds reads before loading binary data into memory.
func (s ReviewSource) PreviewContent(path string, before bool, limit int64) ([]byte, error) {
	data, _, err := s.previewContent(path, before, limit, false)
	return data, err
}

// PreviewPrefix reads enough of an image for metadata and reports the
// original byte size even when a full preview would exceed the limit.
func (s ReviewSource) PreviewPrefix(path string, before bool, limit int64) ([]byte, int64, error) {
	return s.previewContent(path, before, limit, true)
}

func (s ReviewSource) previewContent(path string, before bool, limit int64, prefix bool) ([]byte, int64, error) {
	ref := s.previewRef(path, before)
	if ref == "" {
		return readPreviewFile(path, limit, prefix)
	}
	out, err := gitCommand("rev-parse", "--verify", "--end-of-options", ref)
	if err != nil {
		return nil, 0, err
	}
	object := strings.TrimSpace(out)
	out, err = gitCommand("cat-file", "-s", object)
	if err != nil {
		return nil, 0, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return nil, 0, err
	}
	if size > limit {
		if !prefix {
			return nil, size, previewSizeError(limit)
		}
		data, err := readBlobPrefix(object, limit)
		return data, size, err
	}
	out, err = gitCommand("cat-file", "blob", object)
	return []byte(out), size, err
}

func readBlobPrefix(object string, limit int64) ([]byte, error) {
	cmd := exec.Command("git", "cat-file", "blob", object)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, pipe.Close())
	}
	data, readErr := io.ReadAll(io.LimitReader(pipe, limit))
	closeErr := pipe.Close()
	waitErr := cmd.Wait()
	if int64(len(data)) != limit {
		return nil, errors.Join(io.ErrUnexpectedEOF, readErr, closeErr, waitErr)
	}
	// Git may exit on SIGPIPE when the remaining bytes are discarded.
	return data, errors.Join(readErr, closeErr)
}

// PreviewObjectID identifies the same revision as PreviewContent without
// loading a potentially large binary blob into Critty.
func (s ReviewSource) PreviewObjectID(path string, before bool) (string, error) {
	if ref := s.previewRef(path, before); ref != "" {
		out, err := gitCommand("rev-parse", "--verify", "--end-of-options", ref)
		return strings.TrimSpace(out), err
	}
	out, err := gitCommand("hash-object", "--no-filters", "--", path)
	return strings.TrimSpace(out), err
}

func (s ReviewSource) previewRef(path string, before bool) string {
	if !before && s.Scope != "staged" && s.Scope != "range" {
		return ""
	}
	ref := ":" + path
	if before && s.Scope != "unstaged" {
		base := s.Base
		if base == "" {
			base = "HEAD"
		}
		ref = base + ":" + path
	} else if !before && s.Scope == "range" {
		ref = s.Head + ":" + path
	}
	return ref
}

func previewSizeError(limit int64) error {
	switch {
	case limit > 0 && limit%(1<<20) == 0:
		return fmt.Errorf("image exceeds %d MiB", limit>>20)
	case limit > 0 && limit%(1<<10) == 0:
		return fmt.Errorf("image exceeds %d KiB", limit>>10)
	default:
		return fmt.Errorf("image exceeds %d bytes", limit)
	}
}

func readPreviewFile(path string, limit int64, prefix bool) (data []byte, size int64, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("image is not a regular file")
	}
	if !prefix && info.Size() > limit {
		return nil, 0, previewSizeError(limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err = f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("image is not a regular file")
	}
	if !prefix && info.Size() > limit {
		return nil, 0, previewSizeError(limit)
	}
	if prefix {
		data, err = io.ReadAll(io.LimitReader(f, limit))
		return data, info.Size(), err
	}
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, 0, previewSizeError(limit)
	}
	return data, int64(len(data)), err
}

// Snapshot records raw changes, including mode and binary changes, without
// applying the display's whitespace filtering.
func (s ReviewSource) Snapshot() (ReviewSource, string, error) {
	args := append(s.diffArgs(), "--binary", "--full-index", "--")
	out, err := gitCommand(args...)
	if err != nil {
		return s, "", err
	}
	if s.Scope != "unstaged" && s.Scope != "range" {
		base := s.Base
		if base == "" {
			base = "HEAD"
		}
		sha, err := gitCommand("rev-parse", "--verify", "--end-of-options", base+"^{commit}")
		if err != nil {
			return s, "", err
		}
		s.Base = strings.TrimSpace(sha)
	}
	return s, out, nil
}
