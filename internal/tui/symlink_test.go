package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

func TestBrowserSymlinkEntries(t *testing.T) {
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("ripgrep unavailable")
	}
	root, outside := t.TempDir(), t.TempDir()
	for _, dir := range []string{"only", "ignored-dir"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, target := range map[string]string{
		"broken.md": "missing", "dir-link": outside, "only/link": "missing",
		"ignored-link": "missing", "ignored-keep": "missing", "ignored-dir/link": "missing",
	} {
		if err := os.Symlink(target, filepath.Join(root, path)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".ignore"), []byte("ignored-*\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".rgignore"), []byte("!ignored-keep\n"), 0600); err != nil {
		t.Fatal(err)
	}
	files := &browserRGFiles{root: root}
	entries, err := browserDirectoryEntries(root)
	if err != nil {
		t.Fatal(err)
	}
	entries, _, _ = visibleBrowserTreeEntries(root, entries, files, false)
	visible := make(map[string]bool)
	for _, entry := range entries {
		visible[entry.Name()] = true
		if entry.Name() == "dir-link" && entry.IsDir() {
			t.Fatal("directory symlink was treated as a browsable directory")
		}
	}
	for _, name := range []string{"broken.md", "dir-link", "only", "ignored-keep"} {
		if !visible[name] {
			t.Errorf("missing entry %q: %v", name, visible)
		}
	}
	if visible["ignored-link"] || visible["ignored-dir"] || files.children[filepath.Join(root, "dir-link")] != nil {
		t.Fatalf("ignore rule or directory-link traversal failed: %v", visible)
	}
}

func TestSymlinkReviewLinks(t *testing.T) {
	previousDark := terminalIsDark
	initAdaptiveStyles(true)
	t.Cleanup(func() { initAdaptiveStyles(previousDark) })
	const patchText = `diff --git a/link.md b/link.md
index 1111111..2222222 120000
--- a/link.md
+++ b/link.md
@@ -1 +1 @@
-old target.md
\ No newline at end of file
+new target.md
\ No newline at end of file
`
	patch, err := gitpkg.ParseRemotePatch(strings.NewReader(patchText))
	if err != nil {
		t.Fatal(err)
	}
	for _, split := range []bool{false, true} {
		app := NewCodeReviewApp(patch.Changes(), "", AppConfig{Patch: patch, Split: split, NerdFonts: true})
		app, _ = updateApp(app, app.loadDocuments()())
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
		screen := app.View().Content
		plain := ansi.Strip(screen)
		if !strings.Contains(plain, "old target.md") || !strings.Contains(plain, "new target.md") || !strings.Contains(plain, "Symlink") {
			t.Fatalf("split=%v: missing link diff:\n%s", split, plain)
		}
		if !strings.Contains(app.treeEntryText(treeRow{name: "link.md", tabIndex: 0}), icons.Nerd.Glyph(icons.Symlink, "")) ||
			strings.Contains(app.treeEntryText(treeRow{name: "folder", isDir: true, tabIndex: 0}), icons.Nerd.Glyph(icons.Symlink, "")) {
			t.Fatal("only the symbolic link should receive its icon")
		}
		app.focused = contentPane
		app.tab().cursorLine, app.tab().cursorSide = 1, "old"
		app.rebuildContent()
		oldURI := app.markdownDestinations(1, true)[0].uri
		var common, changed bool
		for _, row := range uv.NewStyledString(app.View().Content).Lines(ansi.GraphemeWidth) {
			for _, cell := range row {
				if cell.Link.URL != oldURI {
					continue
				}
				common = common || cell.Style.Bg == buttonBackground
				changed = changed || cell.Style.Bg == diffFocusedDeletedText
			}
		}
		if !common || !changed {
			t.Fatalf("split=%v: selected link did not use both focused backgrounds (common=%t changed=%t)", split, common, changed)
		}
		for _, before := range []bool{false, true} {
			choices := app.markdownDestinations(1, before)
			want := "new target.md"
			if before {
				want = "old target.md"
			}
			if len(choices) != 1 {
				t.Fatalf("split=%v, before=%v: choices = %v", split, before, choices)
			}
			path, ok := symlinkDestinationPath(choices[0].uri)
			if !ok || filepath.Base(path) != want || !strings.Contains(screen, choices[0].uri) {
				t.Fatalf("split=%v, before=%v: destination = %q, link not rendered in screen:\n%s", split, before, path, screen)
			}
		}
	}
}
