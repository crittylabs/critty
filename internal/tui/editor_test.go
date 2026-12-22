package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/review"
)

// Run this test binary as an editor so help probing is tested without depending
// on an installed editor or starting a GUI.
func TestSourceEditorHelper(t *testing.T) {
	mode := os.Getenv("TEST_CRITTY_SOURCE_EDITOR")
	if mode == "" {
		return
	}
	if len(os.Args) == 0 || os.Args[len(os.Args)-1] != "--help" {
		os.Exit(2)
	}
	switch mode {
	case "code":
		_, _ = fmt.Fprintln(os.Stdout, "  -g --goto <file:line[:character]>  Open a file at a line")
	case "stderr":
		_, _ = fmt.Fprintln(os.Stderr, "  -g, --goto <file:line>  Open file")
		os.Exit(1)
	case "nvi":
		_, _ = fmt.Fprintln(os.Stderr, "nvi: invalid option -- '-'\nusage: vi [-eFlRrSv] [-c command] [file ...]")
		os.Exit(1)
	case "slow":
		time.Sleep(10 * time.Second)
	}
	os.Exit(0)
}

func TestSourceEditorArgumentsAndProbeCache(t *testing.T) {
	for _, mode := range []string{"code", "stderr", "nvi", "plain", "slow"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("TEST_CRITTY_SOURCE_EDITOR", mode)
			if mode == "slow" {
				timeout := editorProbeTimeout
				editorProbeTimeout = 100 * time.Millisecond
				t.Cleanup(func() { editorProbeTimeout = timeout })
			}
			editor := fmt.Sprintf("%q -test.run=TestSourceEditorHelper -- --profile 'Review Profile'", os.Args[0])
			editorGotoCache.Delete(editor)
			t.Cleanup(func() { editorGotoCache.Delete(editor) })
			t.Setenv("EDITOR", editor)
			path := filepath.Join(t.TempDir(), "space $(literal) file.go")
			cmd, err := sourceEditorCommand(path, 40)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{os.Args[0], "-test.run=TestSourceEditorHelper", "--", "--profile", "Review Profile"}
			if mode == "code" || mode == "stderr" {
				want = append(want, "--goto", path+":40")
			} else {
				want = append(want, "+40", path)
			}
			if !reflect.DeepEqual(cmd.Args, want) {
				t.Fatalf("args = %#v, want %#v", cmd.Args, want)
			}
			if _, cached := editorGotoCache.Load(editor); !cached {
				t.Fatal("probe was not cached")
			}
			// A second launch must reuse the result even if the helper changes.
			t.Setenv("TEST_CRITTY_SOURCE_EDITOR", "plain")
			again, err := sourceEditorCommand(path, 40)
			if err != nil || !reflect.DeepEqual(again.Args, want) {
				t.Fatal("probe cache was not reused")
			}
		})
	}
}

func TestSourceEditorWithoutLineSkipsProbe(t *testing.T) {
	t.Setenv("EDITOR", "nonexistent-editor --wait")
	editorGotoCache.Delete("nonexistent-editor --wait")
	cmd, err := sourceEditorCommand("file.go", 0)
	if err != nil || strings.Join(cmd.Args, " ") != "nonexistent-editor --wait file.go" {
		t.Fatalf("command = %v, %v", cmd, err)
	}
	if _, ok := editorGotoCache.Load("nonexistent-editor --wait"); ok {
		t.Fatal("unnecessary help probe")
	}
}

func TestConfigEditor(t *testing.T) {
	root := filepath.Join(t.TempDir(), "config home")
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("EDITOR", "editor --wait --profile 'My Profile'")
	path := filepath.Join(root, "critty", "config.toml")
	cmd, err := configEditorCommand()
	if err != nil || !reflect.DeepEqual(cmd.Args, []string{"editor", "--wait", "--profile", "My Profile", path}) {
		t.Fatalf("config editor command = %v, %v", cmd, err)
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		t.Fatalf("config directory was not created: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("opening settings created a config file before the editor: %v", err)
	}
	before, err := configEditorSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	checkChange := func(want bool) {
		t.Helper()
		if changed, err := configEditorChanged(path, before); err != nil || changed != want {
			t.Fatalf("config change = %t, %v; want %t", changed, err, want)
		}
	}
	checkChange(false)
	if err := os.WriteFile(path, []byte("line_numbers = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checkChange(true)
	before, err = configEditorSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Now(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	checkChange(false)
	if err := os.WriteFile(path, []byte("line_numbers = false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checkChange(true)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	checkChange(true)
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.openFileComment()
	app.modalTextarea.SetValue("Draft comment")
	app, launch := updateApp(app, tea.KeyPressMsg{Code: ',', Mod: tea.ModAlt})
	if launch == nil {
		t.Fatal("M-, did not launch the editor from the dialog")
	}
	app, _ = updateApp(app, configEditorFinishedMsg{})
	if app.notice.text != "" {
		t.Fatal("unchanged settings displayed a reboot notice")
	}
	app, launch = updateApp(app, configEditorFinishedMsg{changed: true})
	if launch == nil || app.modal != fileCommentModal || app.modalTextarea.Value() != "Draft comment" || app.notice.text != configEditorNotice || !app.notice.warning {
		t.Fatal("returning from configuration editing did not preserve the draft and show the notice")
	}
	if !hasForeground(app.View().Content, footerErrorStyle.GetForeground(), "C-x C-c r RET") {
		t.Fatal("reboot notice did not use the warning color")
	}
	app, _ = updateApp(app, noticeExpiredMsg(app.notice.generation))
	if app.notice.text != "" {
		t.Fatal("reboot notice did not expire")
	}
}

func TestHelpHasGotoRequiresAnOption(t *testing.T) {
	for _, help := range []string{"use --goto to navigate", "--goto-other thing", "app version 1.0"} {
		if helpHasGoto(help) {
			t.Fatalf("not an option: %q", help)
		}
	}
	for _, help := range []string{"--goto FILE", " -g, --goto FILE", "  -g --goto FILE"} {
		if !helpHasGoto(help) {
			t.Fatalf("missing option: %q", help)
		}
	}
}

func TestExternalEditorCommandParsesArguments(t *testing.T) {
	t.Setenv("EDITOR", `code --wait --profile "Review Profile"`)
	cmd, err := externalEditorCommand("comment.md")
	if err != nil {
		t.Fatalf("externalEditorCommand: %v", err)
	}
	want := []string{"code", "--wait", "--profile", "Review Profile", "comment.md"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("editor args = %#v, want %#v", cmd.Args, want)
	}

	t.Setenv("EDITOR", `vim "unterminated`)
	if _, err := externalEditorCommand("comment.md"); err == nil {
		t.Fatal("externalEditorCommand accepted malformed $EDITOR")
	}
}

func TestFinishExternalEditReplacesCommentAndRemovesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comment.md")
	if err := os.WriteFile(path, []byte("edited externally\n"), 0600); err != nil {
		t.Fatalf("writing editor file: %v", err)
	}
	app := NewApp("test.go", AppConfig{})
	app.modal = commentModal
	app.modalTextarea.SetValue("original")

	updated, _ := app.Update(editorFinishedMsg{path: path})
	app = updated.(AppModel)

	if got := app.modalTextarea.Value(); got != "edited externally\n" {
		t.Fatalf("edited comment = %q", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("editor file was not removed: %v", err)
	}
}

func TestReturningFromSourceEditorReloadsFile(t *testing.T) {
	t.Setenv("EDITOR", "true")
	body := "\nKeep the cursor here.\n" + strings.Repeat("Text.\n", 80)
	for _, view := range []bool{false, true} {
		t.Run(fmt.Sprintf("view=%t", view), func(t *testing.T) {
			var app AppModel
			if view {
				root := t.TempDir()
				path := filepath.Join(root, "view.md")
				if err := os.WriteFile(path, []byte("# Before\n"+body), 0600); err != nil {
					t.Fatal(err)
				}
				app = NewFileBrowser(path, root, false, AppConfig{})
				app, _ = updateApp(app, app.loadDocuments()())
			} else {
				app = setupPrivateAppWithDoc(t, "# Before\n"+body)
			}
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
			app.tab().cursorLine = 3
			app.rebuildContent()
			app.contentViewport.SetYOffset(25)
			_, prepare := app.updateMessage(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
			ready := browserTestMessage[sourceEditorReadyMsg](t, prepare)
			if ready.err != nil || ready.reloadPath != app.tab().path {
				t.Fatalf("opening live source did not request reload: %v", ready.err)
			}
			old := app.tab().doc
			if err := os.Chtimes(ready.reloadPath, time.Unix(100, 0), time.Unix(100, 0)); err != nil {
				t.Fatal(err)
			}
			reload := func() {
				var cmd tea.Cmd
				app, cmd = updateApp(app, sourceEditorFinishedMsg{reloadPath: ready.reloadPath})
				if view {
					app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
				} else {
					app, _ = updateApp(app, browserTestMessage[reloadMsg](t, cmd))
				}
			}
			reload()
			if app.tab().doc != old || app.tab().cursorLine != 3 || app.contentViewport.YOffset() != 25 {
				t.Fatal("unchanged file was rebuilt or moved")
			}
			edited := "# After\n" + body
			if err := os.WriteFile(ready.reloadPath, []byte(edited), 0600); err != nil {
				t.Fatal(err)
			}
			reload()
			if app.tab().doc.Content != edited || app.tab().cursorLine != 3 || app.contentViewport.YOffset() != 25 || app.reload.watch {
				t.Fatal("source did not reload in place with Watch off")
			}
		})
	}
	snapshot := prepareSnapshotEditor("note.md", 1, "Snapshot")
	if snapshot.cleanup != nil {
		defer snapshot.cleanup()
	}
	if snapshot.err != nil || snapshot.reloadPath != "" {
		t.Fatal("editor opened on a temporary snapshot requested a source reload")
	}
}

func TestReturningFromSourceEditorReloadsFolderNote(t *testing.T) {
	t.Setenv("EDITOR", "true")
	root := t.TempDir()
	path := filepath.Join(root, "README.md")
	body := "\nKeep the cursor here.\n" + strings.Repeat("Text.\n", 80)
	if err := os.WriteFile(path, []byte("# Before\n"+body), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app = pressKey(app, 's')
	app.folder.pane.tab().cursorLine = 3
	app.folder.pane.rebuildContent()
	app.folder.pane.contentViewport.SetYOffset(25)
	_, cmd = updateApp(app, tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	ready := browserTestMessage[sourceEditorReadyMsg](t, cmd)
	if ready.err != nil || ready.reloadPath != path {
		t.Fatalf("folder editor did not request reload: %+v", ready)
	}
	previous := app.folder.pane
	app, cmd = updateApp(app, sourceEditorFinishedMsg{reloadPath: ready.reloadPath})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.pane != previous || previous.tab().cursorLine != 3 || previous.contentViewport.YOffset() != 25 {
		t.Fatal("unchanged folder note was rebuilt or moved")
	}
	edited := "# After\n" + body
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	app, cmd = updateApp(app, sourceEditorFinishedMsg{reloadPath: ready.reloadPath})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	p := app.folder.pane
	if p == nil || p.tab().cursorLine != 3 || p.contentViewport.YOffset() != 25 || app.focused != contentPane || app.folder.note.Content != edited ||
		!strings.Contains(p.tab().doc.Content, "Index of ") || app.reload.watch {
		t.Fatal("folder note did not reload in place with Watch off")
	}
}

func TestReturningFromSourceEditorReloadsReviewFolder(t *testing.T) {
	t.Setenv("EDITOR", "true")
	root := newGitRepo(t)
	path := filepath.Join(root, "docs", "README.md")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("# Base\n")
	runGitIn(t, root, "add", ".")
	runGitIn(t, root, "commit", "-qm", "base")
	write("# Before\n")
	source := gitpkg.ReviewSource{Scope: "all", Base: "HEAD"}
	files, err := source.Files()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := review.OpenCodeSessionWithArgs("", []string{"--scope", "all"})
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(files, "HEAD", AppConfig{Session: sess, Source: &source})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app.focusDirectory("docs")
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, app.syncFolderPreview()))
	app.focusFolderPreview(contentPane)
	ready := browserTestMessage[sourceEditorReadyMsg](t, app.openFocusedSource(true))
	if ready.err != nil || ready.reloadPath != path {
		t.Fatalf("unexpected folder editor: %+v", ready)
	}
	previous, oldDoc := app.folder.pane, app.tab().doc
	app, cmd := updateApp(app, sourceEditorFinishedMsg{reloadPath: ready.reloadPath})
	folder := browserTestMessage[folderLoaded](t, cmd)
	updated := browserTestMessage[reloadMsg](t, cmd)
	app, _ = updateApp(app, updated)
	app, _ = updateApp(app, folder)
	if app.folder.pane != previous || app.tab().doc != oldDoc {
		t.Fatal("unchanged review folder or diff was rebuilt")
	}
	const edited = "# After\n"
	write(edited)
	app, cmd = updateApp(app, sourceEditorFinishedMsg{reloadPath: ready.reloadPath})
	folder = browserTestMessage[folderLoaded](t, cmd)
	updated = browserTestMessage[reloadMsg](t, cmd)
	app, _ = updateApp(app, updated)
	app, _ = updateApp(app, folder)
	if app.folder.pane == nil || app.focused != contentPane || app.folder.note.Content != edited || app.tab().doc.Content != edited {
		t.Fatal("review and folder note did not both reload in place")
	}
}

func TestEditorReloadDeferredWithWatchOff(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "Before\n")
	path := app.tab().path
	if err := os.WriteFile(path, []byte("After\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app.modal = helpModal
	if cmd := app.finishSourceEditor(sourceEditorFinishedMsg{reloadPath: path}); cmd != nil || !app.reload.editorPending {
		t.Fatal("editor reload was not deferred while the modal was open")
	}
	app.modal = noModal
	msg := browserTestMessage[reloadMsg](t, app.resumeReload())
	app, _ = updateApp(app, msg)
	if app.tab().doc.Content != "After\n" || app.reload.watch || app.reload.editorPending {
		t.Fatal("deferred editor reload did not complete with Watch off")
	}
}

func TestExternalEditorShortcutWithExplicitShift(t *testing.T) {
	for _, code := range []rune{'e', 'E'} {
		t.Run(string(code), func(t *testing.T) {
			t.Setenv("EDITOR", "vi")
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			app := NewApp("test.go", AppConfig{})
			app.modal = commentModal
			app.modalTextarea.SetValue("draft")

			app.handleTextModal(tea.KeyPressMsg{Code: code, Mod: tea.ModAlt | tea.ModShift, Text: "E"})

			files, err := filepath.Glob(filepath.Join(dir, "critty-comment-*.md"))
			if err != nil || len(files) != 1 {
				t.Fatalf("expected an external editor draft, found %v (%v)", files, err)
			}
		})
	}
}
