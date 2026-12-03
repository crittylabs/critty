package git

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type binarySizeRequest struct {
	file          *FileChange
	before, after string
}

func (s ReviewSource) binarySizeRequest(file *FileChange) binarySizeRequest {
	request := binarySizeRequest{file: file}
	if file.Status != StatusAdded && file.Status != StatusUntracked {
		path := file.OldPath
		if path == "" {
			path = file.Path
		}
		request.before = s.previewRef(path, true)
	}
	if file.Status != StatusDeleted {
		request.after = s.previewRef(file.Path, false)
	}
	return request
}

func loadBinarySizes(requests []binarySizeRequest) error {
	if len(requests) == 0 {
		return nil
	}
	var refs []string
	seen := make(map[string]bool)
	for _, request := range requests {
		for _, ref := range []string{request.before, request.after} {
			if ref != "" && !seen[ref] {
				refs = append(refs, ref)
				seen[ref] = true
			}
		}
	}
	sizes, err := blobSizes(refs)
	if err != nil {
		return err
	}
	for _, request := range requests {
		before, beforeKnown := sizes[request.before]
		after, afterKnown := sizes[request.after]
		if request.file.Status == StatusDeleted {
			afterKnown = true
		} else if request.after == "" {
			info, err := os.Lstat(request.file.Path)
			afterKnown = err == nil && info.Mode().IsRegular()
			if afterKnown {
				after = info.Size()
			}
		}
		if (request.before == "" || beforeKnown) && afterKnown {
			request.file.BinarySizes = &BinarySizes{Before: before, After: after}
		}
	}
	return nil
}

func blobSizes(refs []string) (map[string]int64, error) {
	sizes := make(map[string]int64, len(refs))
	var input strings.Builder
	var queries []string
	for _, ref := range refs {
		query := ref
		// The batch protocol on older Git versions uses newline delimiters.
		if strings.ContainsAny(ref, "\r\n") {
			id, err := gitCommand("rev-parse", "--verify", "--end-of-options", ref)
			if err != nil {
				continue
			}
			query = strings.TrimSpace(id)
		}
		queries = append(queries, ref)
		input.WriteString(query + "\n")
	}
	if len(queries) == 0 {
		return sizes, nil
	}
	cmd := exec.Command("git", "cat-file", "--batch-check=%(objecttype) %(objectsize)", "--buffer")
	cmd.Stdin = strings.NewReader(input.String())
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("reading Git blob sizes: %w", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(queries) {
		return nil, fmt.Errorf("unexpected Git blob size count")
	}
	for i, line := range lines {
		kind, value, _ := strings.Cut(line, " ")
		if kind != "blob" {
			continue
		}
		size, err := strconv.ParseInt(value, 10, 64)
		if err != nil || size < 0 {
			return nil, fmt.Errorf("invalid Git blob size for %q", queries[i])
		}
		sizes[queries[i]] = size
	}
	return sizes, nil
}
