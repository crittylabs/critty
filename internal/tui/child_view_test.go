package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/config"
)

func TestLinkOutsideProjectAsksForChildViewer(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, vault := filepath.Join(base, "project"), filepath.Join(base, "vault")
	for _, dir := range []string{filepath.Join(project, ".git"), filepath.Join(vault, ".obsidian"), filepath.Join(vault, "notes")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, text := range map[string]string{
		filepath.Join(vault, "notes", "note.md"):  "# Note\n\n[Other](other.md)\n",
		filepath.Join(vault, "notes", "other.md"): "# Other\n",
		filepath.Join(project, "inside.md"):       "# Inside\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The project reaches the note through a symbolic link.
	link := filepath.Join(project, "link.md")
	if err := os.Symlink(filepath.Join(vault, "notes", "note.md"), link); err != nil {
		t.Fatal(err)
	}
	browser := NewFileBrowser(filepath.Join(project, "inside.md"), project, false, AppConfig{})
	browser.setProjectAccess(project, config.Trusted)
	browser.openBrowserRow(treeRow{path: link}, true)
	loaded := browserTestMessage[viewLinkLoadedMsg](t, browser.prepareBrowserTree())
	browser, _ = updateApp(browser, loaded)
	if browser.tab().path != link || !browser.tab().hasSymlink() || browser.tab().doc.Content != filepath.Join(vault, "notes", "note.md") {
		t.Fatalf("opening link in Files: tab = %s, content = %q", browser.tab().path, browser.tab().doc.Content)
	}
	choices := browser.markdownDestinations(1, false)
	if len(choices) != 1 {
		t.Fatalf("link choices = %v", choices)
	}
	if cmd, ok := browser.activateReference(choices[0].uri); !ok || cmd != nil || browser.modal != openViewerModal {
		t.Fatalf("following link in Files: modal = %v, command = %v", browser.modal, cmd)
	}
	if browser.pendingLocation.path != filepath.Join(vault, "notes", "note.md") || browser.childViewer.root != vault {
		t.Fatalf("child viewer = %+v, location = %+v", browser.childViewer, browser.pendingLocation)
	}
	if cmd := browser.confirmSourceEditor(); cmd == nil {
		t.Fatal("opening the linked file did not start a viewer")
	} else if ready := cmd().(sourceEditorReadyMsg); ready.err != nil || !slices.Equal(ready.cmd.Args[1:], []string{"view", filepath.Join(vault, "notes", "note.md")}) {
		t.Fatalf("child viewer command = %+v", ready)
	}
	if browser.tab().path != link {
		t.Fatal("Files changed the original viewer's document")
	}
	app := NewFileBrowser(link, project, false, AppConfig{})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 200, Height: 24})

	// A link in the linked note resolves from where the note really is.
	target := filepath.Join(vault, "notes", "other.md")
	if path, ok := app.localLinkPath("other.md", false); !ok || path != target {
		t.Fatalf("link path = %q, want %q", path, target)
	}
	if cmd, ok := app.followLink("other.md"); !ok || cmd != nil || app.modal != openViewerModal {
		t.Fatalf("followed = %v, modal = %v", ok, app.modal)
	}
	content, _ := app.locationModalContent(200)
	dialog := ansi.Strip(content)
	for _, want := range []string{"Open in a viewer?", `The link "other.md" points outside this project.`,
		"Open it in the project directory " + vault + " read-only?", "Closing the viewer (with q) returns to this session."} {
		if !strings.Contains(dialog, want) {
			t.Fatalf("dialog lacks %q:\n%s", want, dialog)
		}
	}
	// Only ESC and RET answer, so a stray y or n changes nothing.
	for _, key := range []rune{'y', 'n'} {
		var cmd tea.Cmd
		if app, cmd = pressKeyCmd(app, key); app.modal != openViewerModal || cmd != nil {
			t.Fatalf("after %c: modal %v, cmd %v", key, app.modal, cmd)
		}
	}
	if app = pressKey(app, tea.KeyEscape); app.modal != noModal || len(app.tabs) != 1 {
		t.Fatalf("after ESC: modal %v, %d tabs", app.modal, len(app.tabs))
	}
	// RET starts a viewer for the target in this terminal.
	_, _ = app.followLink("other.md")
	app, cmd := pressKeyCmd(app, tea.KeyEnter)
	if app.modal != noModal || cmd == nil {
		t.Fatalf("after RET: modal %v, cmd %v", app.modal, cmd)
	}
	ready, ok := cmd().(sourceEditorReadyMsg)
	if !ok || ready.err != nil || !slices.Equal(ready.cmd.Args[1:], []string{"view", target}) ||
		!slices.Contains(ready.cmd.Env, "CRITTY_VIEW_CHILD=1") {
		t.Fatalf("viewer command = %+v", ready)
	}
	// A link within the project needs no question.
	if _, ok := app.followLink(filepath.Join(project, "inside.md")); !ok || app.modal != noModal {
		t.Fatalf("link inside the project: followed %v, modal %v", ok, app.modal)
	}
	// A recording has nothing to show in a viewer.  Ask before opening its
	// physical path in the default application.
	clip := filepath.Join(vault, "notes", "clip.mp4")
	if err := os.WriteFile(clip, []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cmd, ok := app.followLink("clip.mp4"); !ok || cmd != nil || app.modal != openExternalModal {
		t.Fatalf("link to a recording: followed %v, cmd %v, modal %v", ok, cmd, app.modal)
	}
	content, _ = app.locationModalContent(200)
	if !strings.Contains(content, trustLabel(app.externalFilePrompt.file.path)) {
		t.Fatalf("confirmation did not show the destination: %s", content)
	}
}

func TestLinkToUnreviewedDirectoryAsksForChildViewer(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("samples", 0700); err != nil {
		t.Fatal(err)
	}
	app := newFileTreeTestApp()
	target := app.sourcePath("samples")
	if cmd, ok := app.followLink("../../samples/"); !ok || cmd != nil || app.modal != openViewerModal {
		t.Fatal("expected an offer to open the unreviewed directory")
	}
	content, _ := app.locationModalContent(100)
	if !strings.Contains(ansi.Strip(content), "outside this review's file tree") {
		t.Fatal("dialog should explain why the directory needs a child viewer")
	}
	app, cmd := pressKeyCmd(app, tea.KeyEnter)
	ready, ok := cmd().(sourceEditorReadyMsg)
	if !ok || ready.err != nil || !slices.Equal(ready.cmd.Args[1:], []string{"view", target}) ||
		!slices.Contains(ready.cmd.Env, "CRITTY_VIEW_CHILD=1") {
		t.Fatal("expected the child viewer to open the directory")
	}
}

func TestOutsideImageOpensInItsOwnViewer(t *testing.T) {
	root := newGitRepo(t)
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte("Note"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, root, "add", "note.md")
	target := filepath.Join(root, "scratch", "image.png")
	if err := os.Mkdir(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(filepath.Dir(target), ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, previewPNG(t, 10, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, source string }{
		{"Markdown link", "[Image](scratch/image.png)"},
		{"Markdown embed", "![Image](scratch/image.png)"},
		{"Wiki", "[[scratch/image.png]]"},
		{"Wiki embed", "![[scratch/image.png]]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.source), 0o600); err != nil {
				t.Fatal(err)
			}
			app := NewFileBrowser(path, root, false, AppConfig{})
			app.setProjectAccess(root, config.Untrusted)
			app, _ = updateApp(app, app.loadDocuments()())
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 25})
			app.focused = contentPane
			app.tab().cursorLine = 1
			app.tab().markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
			if app.allowsPreviewFile(target, false) {
				t.Fatal("outside image must remain blocked for automatic previews")
			}
			app, cmd := pressKeyCmd(app, 'o')
			if tc.name == "Wiki" {
				resolved := browserTestMessage[wikiLinkResolvedMsg](t, cmd)
				app, cmd = updateApp(app, resolved)
			}
			ready := browserTestMessage[sourceEditorReadyMsg](t, cmd)
			if ready.err != nil || !slices.Equal(ready.cmd.Args[1:], []string{"view", "--require-trust", target}) ||
				!slices.Contains(ready.cmd.Env, "CRITTY_VIEW_CHILD=1") || app.tab().path != path || app.access.trusted {
				t.Fatalf("outside viewer command = %+v", ready)
			}
		})
	}
}
