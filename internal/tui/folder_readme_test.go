package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/icons"
)

func TestReadmeName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"ReadMe", "README.TXT", "readme.Md", "ReadMe.rst.txt", "README.ad", "README.mdx"} {
		if !readmeName(name) {
			t.Errorf("missed %q", name)
		}
	}
	for _, name := range []string{"README.", "README.go", "README.md.bak", "README.en.md", "READMEs.md"} {
		if readmeName(name) {
			t.Errorf("unexpected match for %q", name)
		}
	}
}

func TestBrowserFolderNoteFallback(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "Notes.v1")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	// Add a README that sorts after the folder note.
	for _, name := range []string{"Notes.v1.MD", "readme.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		app := NewFileBrowser(root, root, true, AppConfig{})
		app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
		app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
		if p := app.folder.pane; p == nil || !strings.HasPrefix(strings.TrimSpace(p.tab().doc.Content), name+"\n\n---\n\n# Index of ") {
			t.Fatalf("expected a preview of %s", name)
		}
	}
}

func TestBrowserDirectoryLink(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	target := filepath.Join(root, "a b", "nested")
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "note.md"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("[Nested](a%20b/nested/)"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app = pressKey(app, 's')
	app, cmd = pressKeyCmd(app, tea.KeyEnter)
	app, cmd = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.target.dir != target || app.focused != commentPane || len(app.tabs) != 0 {
		t.Fatal("expected the nested directory in Files")
	}
}

func TestFolderNoteSeparator(t *testing.T) {
	app := AppModel{icons: icons.Nerd}
	if got := ansi.Strip(app.folderNoteSeparator("README.md", 40)); !strings.Contains(got, " End of README.md") {
		t.Fatalf("missing EOF marker in %q", got)
	}
	for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
		app.icons = symbols
		for _, width := range []int{0, 4, 5, 6, 23, 24, 40} {
			if got := ansi.StringWidth(app.folderNoteSeparator("README.md", width)); got != width {
				t.Fatalf("separator width = %d, want %d", got, width)
			}
		}
	}
}

func TestBrowserFolderReadme(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, content := range map[string]string{
		"README.go": "ignore", "Readme.MD": "# Heading\n\nExample text\n", "readme.txt": "later",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	msg := browserTestMessage[folderLoaded](t, cmd)
	app, _ = updateApp(app, msg)
	p := app.folder.pane
	if p == nil || !p.tab().isMarkdown || len(app.tabs) != 0 || app.focused != commentPane {
		t.Fatal("expected an independent Markdown preview with Files focused")
	}
	screen := ansi.Strip(app.View().Content)
	if !strings.Contains(screen, "Example text") || !strings.Contains(screen, "▐ ∅ End of Readme.MD ▌") || strings.Contains(screen, "# Heading") ||
		len(strings.Split(screen, "\n")) != app.height {
		t.Fatalf("unexpected preview:\n%s", screen)
	}
	app = pressKey(app, 's')
	app = pressKey(app, 'j')
	if app.focused != contentPane || p.tab().cursorLine == 1 {
		t.Fatal("preview did not accept cursor movement")
	}
	app = pressKey(app, '/')
	app, _ = updateApp(app, tea.PasteMsg{Content: "Example"})
	if !p.isearch.found || app.isearch.active || !strings.Contains(ansi.Strip(app.View().Content), "Example") {
		t.Fatal("search should stay inside the preview")
	}
	app = pressKey(app, tea.KeyEnter)
	app = pressKey(app, tea.KeyEscape)
	if app.folder.pane != nil || !strings.Contains(ansi.Strip(app.View().Content), "Select a file") {
		t.Fatal("closing a preview did not restore the empty browser")
	}
}

func TestFolderReadmePreviews(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trust   config.TrustStatus
		source  string
		mermaid bool
	}{
		{"trusted Mermaid", config.Trusted, "```mermaid\nflowchart LR\nA-->B\n```\n", true},
		{"restricted Mermaid", config.Untrusted, "```mermaid\nflowchart LR\nA-->B\n```\n", true},
		{"local image", config.Trusted, "![Sample](image.png)\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, bin := t.TempDir(), t.TempDir()
			root, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			write := func(path string, data []byte, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(path, data, mode); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(root, "README.md"), []byte("# Note\n\n"+tc.source), 0600)
			png := filepath.Join(root, "image.png")
			write(png, previewPNG(t, 120, 60), 0600)
			script := filepath.Join(bin, "merman")
			write(script, []byte("#!/bin/sh\ncp \"$RENDER_PNG\" \"$6\"\n"), 0700)
			t.Setenv("RENDER_PNG", png)
			app := NewFileBrowser(root, root, true, AppConfig{MermaidMerman: script, MermaidMmdr: "off"})
			app.setProjectAccess(root, tc.trust)
			app.images.enabled = true
			app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
			app.images.cell = cellSize{width: 8, height: 16}
			app, cmd = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
			app, cmd = updateApp(app, browserTestMessage[markdownImagesMsg](t, cmd))
			p := app.folder.pane
			if refs := p.tab().markdownImages; len(refs) != 1 || (refs[0].renderKind == renderedMermaid) != tc.mermaid {
				t.Fatalf("unexpected folder references: %+v", refs)
			}
			loaded := browserTestMessage[imageLoadedMsg](t, cmd)
			if loaded.err != nil || loaded.id == 0 {
				t.Fatalf("preview render failed: %v", loaded.err)
			}
			app, _ = updateApp(app, loaded)
			app, _ = updateApp(app, imageTransmittedMsg{loaded})
			app, _ = updateApp(app, markdownPlacementMsg{id: loaded.id})
			if screen := app.View().Content; !strings.ContainsRune(screen, kitty.Placeholder) || !strings.Contains(ansi.Strip(screen), "Index of ") {
				t.Fatal("expected rendered preview and directory index")
			}
			if _, ok := app.images.sent.ids[loaded.id]; !ok {
				t.Fatal("folder preview is missing from terminal image ownership")
			}
			app = pressKey(app, 'I')
			if strings.ContainsRune(app.View().Content, kitty.Placeholder) || !app.images.hidden {
				t.Fatal("Images did not hide the folder preview")
			}
			app = pressKey(app, 'I')
			if !strings.ContainsRune(app.View().Content, kitty.Placeholder) {
				t.Fatal("Images did not restore the folder preview")
			}
			app = pressKey(app, tea.KeyEscape)
			if _, ok := app.images.sent.ids[loaded.id]; ok || app.folder.pane != nil {
				t.Fatal("closing the folder preview retained its terminal image")
			}
			app, _ = updateApp(app, imageTransmittedMsg{loaded})
			if app.folder.pane != nil || len(app.tabs) != 0 {
				t.Fatal("a stale image result reopened the folder preview")
			}
		})
	}
}

func TestPagedFolderReadme(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	body := strings.Repeat("line\n", viewPageLines) + "Last line"
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app = pressKey(app, 's')
	app = pressKey(app, '>')
	app, cmd = pressKeyCmd(app, tea.KeyEnter)
	app, _ = updateApp(app, browserTestMessage[viewPageLoadedMsg](t, cmd))
	if !strings.HasPrefix(app.folder.pane.tab().doc.Content, body+"\n\n---\n\n# Index of ") {
		t.Fatal("expected the index after the final page")
	}
}

func TestFolderIndexAfterUnclosedFence(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("b", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("b/README.md", []byte("# About\n\n~~~\ntext"), 0600); err != nil {
		t.Fatal(err)
	}
	app := newFileTreeTestApp()
	app.focusDirectory("b")
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, app.syncFolderPreview()))
	view := ansi.Strip(app.View().Content)
	if !strings.Contains(view, "About") || !strings.Contains(view, "│ Name") || !strings.Contains(view, "│ ▪ x.go") {
		t.Fatalf("expected an independent index below the README:\n%s", view)
	}
	app = pressKey(app, 's')
	app = pressKey(app, tea.KeyEnter)
	if app.folder.pane == nil {
		t.Fatal("the README heading activated a file")
	}
	p := app.folder.pane
	p.tab().cursorLine = p.tab().doc.SourceLineCount()
	app = pressKey(app, tea.KeyEnter)
	if app.folder.pane != nil || app.tab().path != "b/x.go" {
		t.Fatal("expected the index entry to open the reviewed file")
	}
}
