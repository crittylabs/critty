package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestStartupFocus(t *testing.T) {
	for _, lateWindow := range []bool{false, true} {
		for _, line := range []int{0, 25} {
			t.Run(fmt.Sprintf("line=%d/lateWindow=%t", line, lateWindow), func(t *testing.T) {
				t.Chdir(t.TempDir())
				for _, path := range []string{"a.txt", "z.txt"} {
					if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 40)), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				column := 0
				if line > 0 {
					column = 2
				}
				app := NewCodeReviewApp([]gitpkg.FileChange{{Path: "z.txt"}, {Path: "a.txt"}}, "HEAD", AppConfig{FocusPath: "./z.txt", FocusLine: line, FocusColumn: column})
				probeID := app.images.probeID
				window := tea.WindowSizeMsg{Width: 100, Height: 18}
				if !lateWindow {
					app, _ = updateApp(app, window)
				}
				app.previousReplyIDs = []string{}
				app, _ = updateApp(app, app.loadDocuments()())
				app.tabs[0].state.Comments = []review.Comment{{ID: "thread", StartLine: 2, EndLine: 2, Replies: []review.Reply{{ID: "new", Author: "Agent"}}}}
				if lateWindow {
					app, _ = updateApp(app, window)
				}
				if app.activeTab != 1 || app.tab().cursorLine != max(1, line) || app.tab().cursorOnAnnotation {
					t.Fatalf("focus = tab %d, line %d, annotation %t", app.activeTab, app.tab().cursorLine, app.tab().cursorOnAnnotation)
				}
				if app.images.probeID != probeID {
					t.Fatal("startup focus retried image detection")
				}
				if line == 25 {
					row := app.contentLayout.lineRanges[line].start - app.contentViewport.YOffset()
					if row != lineJumpRow(&app) {
						t.Fatalf("focused line appeared on pane row %d", row)
					}
					if got := sourceJumpText(app.contentViewport.View()); got != "i" {
						t.Fatalf("startup focus highlighted %q", got)
					}
				}
				app.tab().cursorLine = 3
				app, _ = updateApp(app, window)
				if app.tab().cursorLine != 3 {
					t.Fatal("resize reapplied startup focus")
				}
			})
		}
	}
}

func TestGotoLinePrompt(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "one\ntwo\nthree\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'g', Mod: tea.ModAlt})
	if view := ansi.Strip(app.View().Content); !strings.Contains(view, "Line: 1 (1-3)") {
		t.Fatal("empty input did not show the line range after the current line")
	}
	rows := strings.Split(ansi.Strip(app.View().Content), "\n")
	for i, row := range rows {
		if strings.Contains(row, "Cancel") && !strings.Contains(rows[i+1], "╰─") {
			t.Fatalf("padding below the final button row: %q", rows[i+1])
		}
	}
	for _, row := range strings.Split(app.View().Content, "\n") {
		runes, styles := renderedCells(row)
		if i := strings.Index(string(runes), "Line: 1 (1-3)"); i >= 0 {
			at := len([]rune(string(runes)[:i])) + len("Line: ")
			for _, style := range styles[at : at+len("1 (1-3)")] {
				if !sameColor(style.Fg, footerStyle.GetForeground()) {
					t.Fatalf("default line and range are not faint: %+v", style)
				}
			}
		}
	}
	if closed := pressKey(app, tea.KeyEnter); closed.modal != noModal || closed.locationError != "" || closed.tab().cursorLine != app.tab().cursorLine {
		t.Fatal("RET on an empty input did not close the prompt at the current line")
	}
	app.lineInput.SetValue("120")
	if view := ansi.Strip(app.View().Content); !strings.Contains(view, "Line: 120 (1-3)") {
		t.Fatal("line range did not follow the typed number")
	}
	app.lineInput.SetValue("99999")
	app = pressKey(app, tea.KeyEnter)
	if app.modal != noModal || app.tab().cursorLine != 4 {
		t.Fatalf("a number past the end moved to line %d, want the row below the last line", app.tab().cursorLine)
	}
}

func TestGotoLineAndEditorFallback(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "one\ntwo\nthree")
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	app.updateCommentSidebar()
	app.tab().doc.Known = map[int]bool{1: true, 3: true}
	app.focused = commentPane
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'g', Mod: tea.ModAlt})
	if app.modal != gotoLineModal || app.View().Cursor == nil {
		t.Fatal("M-g did not open an input with a terminal cursor")
	}
	app.lineInput.SetValue("0")
	app = pressKey(app, tea.KeyEnter)
	if app.modal != gotoLineModal || app.locationError == "" {
		t.Fatal("invalid line number closed the prompt")
	}
	app.lineInput.SetValue("3")
	app = pressKey(app, tea.KeyEnter)
	if app.modal != noModal || app.tab().cursorLine != 3 || app.focused != contentPane {
		t.Fatal("known line did not navigate")
	}
	for _, line := range []string{"2", "99999"} {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 'g', Mod: tea.ModAlt})
		app, _ = updateApp(app, tea.PasteMsg{Content: line})
		app, cmd := pressKeyCmd(app, tea.KeyEnter)
		if cmd != nil || app.modal != openSourceModal || app.modalFocus != 1 {
			t.Fatal("missing line must ask before opening editor, defaulting to cancel")
		}
		if app.tab().cursorLine != 3 {
			t.Fatal("missing line changed the cursor")
		}
		cancelled, cmd := pressKeyCmd(app, tea.KeyEnter)
		if cmd != nil || cancelled.modal != noModal {
			t.Fatal("default confirmation did not cancel")
		}
		for _, region := range app.modalMouseRegions() {
			if region.action.focus == 0 {
				opened, cmd := clickMouseCmd(app, region.rect.left, region.rect.top)
				if cmd == nil || opened.modal != noModal {
					t.Fatal("Open click did not request editor launch")
				}
			}
		}
	}
}

func TestGotoLineButtons(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "one\ntwo\nthree")
	app.width, app.height = 80, 24
	app.recalculateLayout()
	app.rebuildContent()
	app.updateCommentSidebar()
	app.tab().cursorLine = 1

	for _, tc := range []struct{ focus, line int }{{2, 1}, {1, 3}} {
		app.openGotoLine()
		app.lineInput.SetValue("3")
		content, _ := app.locationModalContent(40)
		if !strings.Contains(ansi.Strip(content), "Go RET") || !strings.Contains(ansi.Strip(content), "Cancel ESC") {
			t.Fatal("dialog actions missing")
		}
		clicked := false
		for _, region := range app.modalMouseRegions() {
			if region.action.focus == tc.focus {
				app, _ = clickMouseCmd(app, region.rect.left, region.rect.top)
				clicked = true
				break
			}
		}
		if !clicked || app.modal != noModal {
			t.Fatal("dialog button was not clickable")
		}
		if app.tab().cursorLine != tc.line {
			t.Fatalf("cursor = %d, want %d", app.tab().cursorLine, tc.line)
		}
	}

	app.openGotoLine()
	app.lineInput.SetValue("2")
	app = pressKey(app, tea.KeyTab)
	if app.modalFocus != 2 || app.lineInput.Focused() {
		t.Fatal("Tab did not focus Cancel")
	}
	app = pressKey(app, tea.KeyTab)
	if app.modalFocus != 1 || app.lineInput.Focused() {
		t.Fatal("Tab did not focus Go")
	}
	app = pressKey(app, tea.KeyEnter)
	if app.tab().cursorLine != 2 || app.modal != noModal {
		t.Fatal("focused Go did not navigate")
	}
}

func TestSourceNavigationAcrossTabs(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "first")
	path := filepath.Join(filepath.Dir(app.tab().path), "second.go")
	app.tabs = append(app.tabs, FileTab{path: path,
		doc: document.FromContent(path, []byte("a\nb\nc")), state: &fileReview{}})
	app.tabs[1].cursorOnAnnotation, app.tabs[1].selecting = true, true
	app.navigateSource(sourceLocation{path: path, line: 2})
	if app.activeTab != 1 || app.tab().cursorLine != 2 || app.tab().cursorOnAnnotation || app.tab().selecting {
		t.Fatal("did not focus source in second tab")
	}
	// M-g can navigate a snapshot even if its file is gone from disk.
	if regularFile(path) {
		t.Fatal("fixture should not exist on disk")
	}
	app.navigateSource(sourceLocation{path: path, line: 99})
	if app.modal != noModal || app.locationError == "" {
		t.Fatal("missing file must not offer to create it")
	}
}

func TestOpenCurrentSourceAndModalIsolation(t *testing.T) {
	app := setupAppWithDoc(t, "first\nsecond")
	t.Setenv("EDITOR", "vi")
	editorGotoCache.Store("vi", false)
	t.Cleanup(func() { editorGotoCache.Delete("vi") })
	app.tab().cursorLine = 2
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	if cmd == nil || app.modal != noModal {
		t.Fatal("M-e should launch without confirmation")
	}
	ready := cmd().(sourceEditorReadyMsg)
	if ready.err != nil || !strings.HasSuffix(strings.Join(ready.cmd.Args, "|"), "|+2|"+app.tab().path) {
		t.Fatalf("editor command = %#v, %v", ready.cmd, ready.err)
	}
	app.tab().textconv = gitpkg.Textconv{Driver: "plist", Command: "plutil -convert xml1 -o -"}
	cmd = app.openSourceEditor(sourceLocation{path: app.tab().path, line: 42})
	ready = cmd().(sourceEditorReadyMsg)
	if ready.err != nil || len(ready.cmd.Args) != 2 || ready.cmd.Args[1] != app.tab().path {
		t.Fatalf("editor received converted coordinates: %#v, %v", ready.cmd, ready.err)
	}
	app.modal = commentModal
	app.modalTextarea.SetValue("draft")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'g', Mod: tea.ModAlt})
	if app.modal != commentModal {
		t.Fatal("M-g escaped comment input")
	}
	app.modal = noModal
	if err := os.Remove(app.tab().path); err != nil {
		t.Fatal(err)
	}
	_, cmd = updateApp(app, tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	if cmd != nil {
		t.Fatal("M-e must not create a missing file")
	}
}

func TestLineSourceJumpPreservesReadingContext(t *testing.T) {
	app := setupPrivateAppWithDoc(t, strings.Repeat("line\n", 70))
	app.width, app.height = 100, 28
	app.recalculateLayout()
	app.rebuildContent()
	for _, line := range []int{35, 20} {
		app.navigateSource(sourceLocation{path: app.tab().path, line: line})
		row := app.contentLayout.lineRanges[line].start - app.contentViewport.YOffset()
		if row != lineJumpRow(&app) {
			t.Fatalf("jump to line %d appeared on pane row %d", line, row)
		}
	}
}

func TestSourceJumpFlashPreservesColumnAndBeforeSide(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, tc := range []struct {
		name, row, column string
		dark              bool
	}{
		{name: "light", row: "#F8F9A5", column: "#FFE0A6"},
		{name: "dark", row: "#F4F66D", column: "208", dark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initAdaptiveStyles(tc.dark)
			if got := sourceJumpColumnStyle().GetBackground(); !sameColor(got, lipgloss.Color(tc.column)) {
				t.Fatalf("column background = %v, want %s", got, tc.column)
			}
			patch := "diff --git a/f.md b/f.md\n--- a/f.md\n+++ b/f.md\n@@ -1 +1 @@\n-Old **value**\n+New **value**\n"
			app := patchApp(t, patch)
			app.split = true
			app.navigateSource(sourceLocation{path: app.tab().path, line: 1, column: 7, endColumn: 7})
			content := app.contentViewport.View()
			flash := func() string {
				return app.renderSourceJumpFlash(content, app.contentViewport.Width())
			}
			before := sourceWordStyle(t, content, "Old").Bg
			first := flash()
			if !sameColor(sourceWordStyle(t, first, "Old").Bg, before) {
				t.Fatal("jump tinted the before side")
			}
			if got := sourceWordStyle(t, first, "New"); !sameColor(got.Bg, lipgloss.Color(tc.row)) || !sameColor(got.Fg, lipgloss.Black) {
				t.Fatalf("line did not flash with lime and black text: %+v", got)
			}
			if got := sourceJumpText(first); got != "v" || ansi.Strip(first) != ansi.Strip(content) {
				t.Fatalf("flash changed text or the column highlight: %q", got)
			}
			msg := sourceJumpFlashExpiredMsg(app.sourceFlash.generation)
			app.navigateSource(sourceLocation{path: app.tab().path, line: 1, column: 7, endColumn: 7})
			app, _ = updateApp(app, msg)
			if got := flash(); got != first {
				t.Fatal("old timer cleared the replacement flash")
			}
			app, _ = updateApp(app, sourceJumpFlashExpiredMsg(app.sourceFlash.generation))
			if got := flash(); got != content {
				t.Fatal("flash expiry did not restore the original rendering")
			}
		})
	}
}
