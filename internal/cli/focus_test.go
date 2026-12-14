package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/mattn/go-shellwords"
)

func TestParseFocus(t *testing.T) {
	for _, tt := range []struct {
		value, path  string
		line, column int
		invalid      bool
	}{
		{value: "a.go", path: "a.go"},
		{value: "dir/a.go:42", path: "dir/a.go", line: 42},
		{value: "dir/a:b.go:42:5", path: "dir/a:b.go", line: 42, column: 5},
		{value: "dir/a:b.go:2", path: "dir/a:b.go", line: 2},
		{value: "a:b.go", path: "a:b.go"},
		{value: "日本語 file.go:3", path: "日本語 file.go", line: 3},
		{value: "", invalid: true},
		{value: ":2", invalid: true},
		{value: "a.go:0", invalid: true},
		{value: "a.go:-1", invalid: true},
		{value: "a.go:0:1", invalid: true},
		{value: "a.go:2:0", invalid: true},
		{value: "a.go:2:-1", invalid: true},
		{value: "a.go:2:999999999999999999999999", invalid: true},
		{value: "a.go:999999999999999999999999", invalid: true},
	} {
		t.Run(tt.value, func(t *testing.T) {
			path, line, column, err := parseFocus(tt.value)
			if (err != nil) != tt.invalid || err == nil && (path != tt.path || line != tt.line || column != tt.column) {
				t.Fatalf("parseFocus(%q) = %q, %d, %d, %v", tt.value, path, line, column, err)
			}
		})
	}
}

func TestDirectoryViewFocus(t *testing.T) {
	t.Chdir(t.TempDir())
	old := reviewFocus
	t.Cleanup(func() { reviewFocus = old })
	if err := os.MkdirAll("root/sub", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"root/sub/file", "root/sub/file:3", "outside"} {
		if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.Abs("root")
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(filepath.Dir(root), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	for _, focus := range []string{
		"sub/file:2:1", "root/sub/file:2:1",
		filepath.Join(root, "sub/file:2:1"), filepath.Join(alias, "sub/file:2:1"),
	} {
		reviewFocus = focus
		mode := &reviewMode{docDirectory: true, docPath: "root"}
		if err := resolveFocus(mode); err != nil || mode.focusPath != filepath.Join(root, "sub/file") || mode.focusLine != 2 || mode.focusColumn != 1 {
			t.Fatalf("focus %q = %q:%d:%d, %v", focus, mode.focusPath, mode.focusLine, mode.focusColumn, err)
		}
	}
	linked := &reviewMode{docDirectory: true, docPath: alias}
	reviewFocus = filepath.Join(root, "sub")
	if err := resolveFocus(linked); err != nil || linked.focusDir != filepath.Join(alias, "sub") {
		t.Fatalf("focus in linked tree = %q, %v", linked.focusDir, err)
	}
	mode := &reviewMode{docDirectory: true, docPath: "root"}
	reviewFocus = "sub/file:3"
	if err := resolveFocus(mode); err != nil || mode.focusPath != filepath.Join(root, "sub/file:3") || mode.focusLine != 0 {
		t.Fatalf("literal file name = %q, %v", mode.focusPath, err)
	}
	for _, focus := range []string{"sub:1", "sub/missing", "sub/file:9", "../outside", filepath.Join(filepath.Dir(root), "outside")} {
		reviewFocus = focus
		if err := resolveFocus(mode); err == nil {
			t.Errorf("accepted %q", focus)
		}
	}
}

func TestResolveFocusPatchAndCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	originalFocus, originalExec := reviewFocus, resolveExec
	t.Cleanup(func() { reviewFocus, resolveExec = originalFocus, originalExec })
	resolveExec = func() (string, error) { return "/a path/critty", nil }
	patch, err := git.ParsePatch(strings.NewReader("diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -10 +10 @@\n-old\n+new\n"))
	if err != nil {
		t.Fatal(err)
	}
	// Disk content must not supply lines missing from the diff.
	if err := os.WriteFile("a.txt", []byte(strings.Repeat("disk\n", 30)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, focus := range []string{"a.txt", filepath.Join(t.TempDir(), "../missing.txt"), "./a.txt:10", "./a.txt:10:2", "a.txt:1", "a.txt:30"} {
		reviewFocus = focus
		mode := &reviewMode{patch: patch, files: patch.Changes(), sessionKey: "test"}
		err := resolveFocus(mode)
		valid := focus == "a.txt" || focus == "./a.txt:10" || focus == "./a.txt:10:2"
		if (err == nil) != valid {
			t.Fatalf("resolveFocus(%q): %v", focus, err)
		}
		if !valid {
			continue
		}
		command, err := buildTUICommand(mode, "tmux")
		if err != nil {
			t.Fatal(err)
		}
		args, err := shellwords.Parse(command)
		want := []string{"--focus-file", mode.focusPath}
		if mode.focusLine > 0 {
			want = append(want, "--focus-line", strconv.Itoa(mode.focusLine))
		}
		if focus == "./a.txt:10:2" {
			want = append(want, "--focus-column", "2")
		}
		if err != nil || len(args) < len(want) || !slices.Equal(args[len(args)-len(want):], want) {
			t.Fatalf("command = %q, want suffix %q, error = %v", command, want, err)
		}
	}
}

func TestResolveFocusPlan(t *testing.T) {
	t.Chdir(t.TempDir())
	original := reviewFocus
	t.Cleanup(func() { reviewFocus = original })
	mode := &reviewMode{docPath: "saved/current.md", planFile: "plan.md", planContent: []byte("one\ntwo"), planSlug: "plan"}
	path, err := filepath.Abs("plan.md")
	if err != nil {
		t.Fatal(err)
	}
	reviewFocus = path + ":2"
	if err := resolveFocus(mode); err != nil {
		t.Fatal(err)
	}
	if mode.focusPath != mode.docPath || mode.focusLine != 2 {
		t.Fatalf("focus = %q:%d", mode.focusPath, mode.focusLine)
	}
}

func TestDocumentLineArgument(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, path := range []string{"notes.md", "notes.md:2", "+notes.md"} {
		if err := os.WriteFile(path, []byte("one\ntwo\nthree"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	originalFocus := reviewFocus
	t.Cleanup(func() { reviewFocus = originalFocus })
	for _, tc := range []struct {
		args         []string
		path         string
		line, column int
	}{
		{args: []string{"notes.md:2:2"}, path: "notes.md", line: 2, column: 2},
		{args: []string{"notes.md:2"}, path: "notes.md:2"},
		{args: []string{"+2", "notes.md"}, path: "notes.md", line: 2},
		{args: []string{"notes.md", "+2:2"}, path: "notes.md", line: 2, column: 2},
		{args: []string{"+2", "notes.md:2"}, path: "notes.md:2", line: 2},
		{args: []string{"notes.md:2", "+2:2"}, path: "notes.md:2", line: 2, column: 2},
		{args: []string{"+2:2", "+notes.md"}, path: "+notes.md", line: 2, column: 2},
		{args: []string{"notes.md:0"}},
		{args: []string{"notes.md:-1"}},
		{args: []string{"notes.md:4"}},
		{args: []string{"+0", "notes.md"}},
		{args: []string{"notes.md", "+2:0"}},
		{args: []string{"notes.md", "+2:"}},
		{args: []string{"notes.md", "+2:4:5"}},
		{args: []string{"+2", "+3"}},
		{args: []string{"notes.md", "other.md"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			mode, err := resolveReviewMode(tc.args)
			if tc.path == "" {
				if err == nil {
					t.Fatalf("accepted invalid arguments: %v", tc.args)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode.docPath != tc.path || mode.focusLine != tc.line || mode.focusColumn != tc.column ||
				(tc.line > 0 && mode.focusPath != tc.path) {
				t.Fatalf("document mode = %+v", mode)
			}
		})
	}

	if _, err := resolveReviewMode([]string{"notes.md:3", "+2"}); err == nil || err.Error() != "file not found: notes.md:3" {
		t.Fatalf("missing literal file error = %v", err)
	}

	mode, err := resolveReviewMode([]string{"notes.md", "+2:2"})
	if err != nil {
		t.Fatal(err)
	}
	reviewFocus = "notes.md:3"
	if err := resolveFocus(mode); err != nil || mode.focusLine != 3 || mode.focusColumn != 0 {
		t.Fatalf("explicit focus did not override document position: %+v, %v", mode, err)
	}

	mode, err = resolveReviewMode([]string{"notes.md:2", "+2"})
	if err != nil {
		t.Fatal(err)
	}
	reviewFocus = "notes.md:2"
	if err := resolveFocus(mode); err != nil || mode.focusPath != reviewFocus || mode.focusLine != 0 {
		t.Fatalf("explicit focus lost the exact reviewed path: %+v, %v", mode, err)
	}
}
