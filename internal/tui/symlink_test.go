package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

	app := NewFileBrowser(root, root, true, AppConfig{NerdFonts: true})
	app.browser.includeIgnored = true
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app.folder = folderPreview{}
	for _, name := range []string{"broken.md", "ignored-link"} {
		path := filepath.Join(root, name)
		doc, _, _, err := readViewDocument(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		app.tabs = append(app.tabs, app.newViewTab(path, doc))
	}
	app.syncBrowserTree()
	defer initAdaptiveStylesWithBackground(terminalIsDark, terminalBackground)
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		if sameColor(symlinkColor(true), symlinkColor(false)) || sameColor(symlinkColor(true), ignoredFileColor()) {
			t.Fatal("ignored links need a distinct muted amber")
		}
		for i, name := range []string{"broken.md", "ignored-link"} {
			ignored := i == 1
			path := filepath.Join(root, name)
			row := slices.IndexFunc(app.fileTree.rows, func(row treeRow) bool { return row.path == path })
			if row < 0 || app.ignoredFilePath(path) != ignored {
				t.Fatalf("unexpected ignored status for %s", name)
			}
			app.setTreeCursor(row)
			line := app.fileTree.lines[row]
			for _, word := range []string{name, app.icons.Glyph(icons.Symlink, "")} {
				if got := sourceWordStyle(t, line, word).Fg; !sameColor(got, symlinkColor(ignored)) {
					t.Errorf("dark=%t: %s tree foreground = %v, want %v", dark, word, got, symlinkColor(ignored))
				}
			}
			for _, active := range []int{0, 1} {
				app.activeTab = active
				line := app.renderTabWidth(app.tabLabels(), i, 35)
				if got := sourceWordStyle(t, line, name).Fg; !sameColor(got, symlinkColor(ignored)) {
					t.Errorf("dark=%t active=%t: %s tab foreground = %v, want %v", dark, active == i, name, got, symlinkColor(ignored))
				}
			}
			app.activeTab = i
			app.focused = contentPane
			app.rebuildContent()
			runes, styles := renderedCells(app.contentViewport.GetContent())
			plain := string(runes)
			at := strings.Index(plain, "missing")
			if at < 0 {
				t.Fatal("missing rendered link target")
			}
			start := len([]rune(plain[:at]))
			for _, style := range styles[start : start+len("missing")] {
				if !sameColor(style.Bg, symlinkTargetStyle().GetBackground()) || style.Underline == uv.UnderlineNone {
					t.Errorf("dark=%t: %s target character has style %+v", dark, name, style)
				}
			}
		}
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
				isCommon := sameColor(cell.Style.Bg, symlinkTargetStyle().GetBackground())
				isChanged := sameColor(cell.Style.Bg, diffFocusedDeletedText)
				if (!isCommon && !isChanged) || cell.Style.Underline == uv.UnderlineNone {
					t.Fatalf("split=%v: link character lost its background or underline: %v", split, cell.Style)
				}
				common = common || isCommon
				changed = changed || isChanged
			}
		}
		if !common || !changed {
			t.Fatalf("split=%v: selected link did not use amber and focused diff backgrounds (common=%t changed=%t)", split, common, changed)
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
