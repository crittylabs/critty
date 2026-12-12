package document

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCRLFLeavesRawContentAndIsolatedCRIntact(t *testing.T) {
	const raw = "first\r\nsecond\r\nlast\r"
	doc := FromContent("test.txt", []byte(raw))
	if doc.LineEnding != "CRLF" || doc.LineAt(1) != "first" || doc.LineAt(3) != "last\r" {
		t.Fatalf("CRLF lines: %+v", doc)
	}
	if doc.Content != raw || doc.Hash != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) {
		t.Fatal("line ending detection changed the source content or hash")
	}
	mixed := FromContent("mixed.txt", []byte("first\r\nsecond\n"))
	if mixed.LineEnding != "" || mixed.LineAt(1) != "first" || mixed.LineAt(2) != "second" {
		t.Fatalf("mixed endings: %+v", mixed)
	}
	if lf := FromContent("lf.txt", []byte("first\nsecond")); lf.LineEnding != "LF" {
		t.Fatalf("LF endings: %+v", lf)
	}
	if single := FromContent("single.txt", []byte("first")); single.LineEnding != "" {
		t.Fatalf("unterminated single line: %+v", single)
	}
}

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.md")
	content := "line one\nline two\nline three\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Path != path || doc.Content != content {
		t.Errorf("Load = %+v", doc)
	}
	// The trailing newline yields an empty last line.
	if doc.LineCount() != 4 {
		t.Errorf("LineCount = %d, want 4", doc.LineCount())
	}
	for line, want := range map[int]string{-1: "", 0: "", 1: "line one", 3: "line three", 4: "", 5: ""} {
		if got := doc.LineAt(line); got != want {
			t.Errorf("LineAt(%d) = %q, want %q", line, got, want)
		}
	}

	if _, err := Load(filepath.Join(t.TempDir(), "missing.md")); err == nil {
		t.Error("loaded a missing file")
	}
}
