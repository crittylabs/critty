package document

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

type Document struct {
	Path       string
	Content    string
	Lines      []string
	Hash       string
	LineEnding string       // LF or CRLF when all line endings agree
	Known      map[int]bool // nil for complete documents
	Symlink    bool
}

func (d *Document) HasLine(n int) bool {
	return n >= 1 && n <= len(d.Lines) && (d.Known == nil || d.Known[n])
}

func Load(path string) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading document: %w", err)
	}

	return FromContent(path, data), nil
}

// LoadEntry reads a filesystem entry, preserving the contents of a symbolic link.
func LoadEntry(path string) (*Document, error) {
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return nil, err
		}
		doc := FromContent(path, []byte(target))
		doc.Symlink = true
		return doc, nil
	}
	return Load(path)
}

// FileHasLine checks a source location without loading the entire file.
// Like Document.HasLine, it includes the cursor row after a final newline.
func FileHasLine(path string, line int) (bool, error) {
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		doc, err := LoadEntry(path)
		return err == nil && doc.HasLine(line), err
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReader(file)
	if _, err := reader.Peek(1); err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	for line > 1 {
		_, err := reader.ReadSlice('\n')
		switch {
		case err == nil:
			line--
		case errors.Is(err, io.EOF):
			return false, nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return false, err
		}
	}
	return line == 1, nil
}

// FromContent builds a document from content supplied by another source.
func FromContent(path string, data []byte) *Document {
	content := string(data)
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	lines := strings.Split(content, "\n")
	crlf := strings.Count(content, "\r\n")
	if crlf > 0 {
		for i := range lines[:len(lines)-1] {
			lines[i] = strings.TrimSuffix(lines[i], "\r")
		}
	}
	var lineEnding string
	switch {
	case crlf > 0 && crlf == len(lines)-1:
		lineEnding = "CRLF"
	case crlf == 0 && len(lines) > 1:
		lineEnding = "LF"
	}

	return &Document{
		Path:       path,
		Content:    content,
		Lines:      lines,
		Hash:       hash,
		LineEnding: lineEnding,
	}
}

// LineText removes a terminating LF or CRLF, preserving an isolated CR.
func LineText(line string) string {
	if text, ok := strings.CutSuffix(line, "\n"); ok {
		return strings.TrimSuffix(text, "\r")
	}
	return line
}

func (d *Document) LineAt(n int) string {
	if n < 1 || n > len(d.Lines) {
		return ""
	}
	return d.Lines[n-1]
}

func (d *Document) LineCount() int {
	return len(d.Lines)
}

// SourceLineCount excludes the cursor row after a final newline and the
// sole cursor row of an empty document.
func (d *Document) SourceLineCount() int {
	count := d.LineCount()
	if count > 0 && d.Known == nil && d.Lines[count-1] == "" &&
		(d.Content == "" || strings.HasSuffix(d.Content, "\n")) {
		return count - 1
	}
	return count
}
