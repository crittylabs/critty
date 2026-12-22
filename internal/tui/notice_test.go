package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
)

func TestCopyNoticeExpires(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dark   bool
		height int
	}{
		{"light/short", false, 16}, {"light/tall", false, 30},
		{"dark/short", true, 16}, {"dark/tall", true, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initAdaptiveStyles(tc.dark)
			app := setupAppWithDoc(t, "one\ntwo\n")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: tc.height})
			footer, viewport := app.renderFooter(), app.contentViewport.Height()
			app, cmd := updateApp(app, tea.KeyPressMsg{Code: '@'})
			if cmd == nil || !strings.Contains(ansi.Strip(app.renderFooter()), "Copied reference") || !hasForeground(app.renderFooter(), footerNoticeStyle.GetForeground(), "Copied") {
				t.Fatal("copy did not show a styled timed notice")
			}
			if moved := pressKey(app, tea.KeyDown); moved.notice.text != "" {
				t.Fatal("navigation kept the copy notice")
			}
			app, _ = updateApp(app, noticeExpiredMsg(app.notice.generation))
			if app.notice.text != "" || app.renderFooter() != footer || app.contentViewport.Height() != viewport {
				t.Fatal("expiration did not restore footer and viewport")
			}
		})
	}
}

func TestNoticeReplacementAndPriority(t *testing.T) {
	app := setupParallelAppWithDoc(t, "text\n")
	app.width, app.height = 40, 30
	app.flashNotice("old")
	old := noticeExpiredMsg(app.notice.generation)
	app.flashNotice("new")
	app, _ = updateApp(app, old)
	if app.notice.text != "new" {
		t.Fatal("old timer cleared the newer notice")
	}
	app.locationError = "persistent error"
	app, _ = updateApp(app, noticeExpiredMsg(app.notice.generation))
	footer := app.renderFooter()
	if !hasForeground(footer, footerErrorStyle.GetForeground(), "persistent error") {
		t.Fatal("notice timeout cleared an error or removed its warning color")
	}
	if !strings.Contains(ansi.Strip(footer), "Lines") {
		t.Fatal("error removed the Lines button")
	}
	app.modal = gotoLineModal
	if !hasForeground(app.View().Content, footerErrorStyle.GetForeground(), "persistent error") {
		t.Fatal("dialog dimmed the echo area's warning")
	}
	app.modal = noModal
	app.locationError = ""
	app.flashNotice(strings.Repeat("日本語", 30))
	if lipgloss.Width(app.renderFooter()) > app.width {
		t.Fatal("notice overflowed terminal width")
	}
}

func TestSelectionNoticeYieldsToGuide(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "first\nsecond\nthird")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
	app.tab().cursorLine = 1
	app = ctrlKey(app, tea.KeySpace)
	if !strings.Contains(app.renderFooter(), "Selection started") {
		t.Fatal("starting the selection did not show a notice")
	}
	app, _ = updateApp(app, tea.MouseMotionMsg{Button: tea.MouseNone})
	if !strings.Contains(app.renderFooter(), "Selection started") {
		t.Fatal("hovering cleared the selection notice")
	}
	app = ctrlKey(app, 'n')
	footer := ansi.Strip(app.renderFooter())
	if strings.Contains(footer, "Selection started") || !strings.Contains(footer, "M-w copy") || !strings.Contains(footer, "RET comment") {
		t.Fatalf("extending the selection did not show the guide: %q", footer)
	}
	app = ctrlKey(app, 'g')
	if !strings.Contains(app.renderFooter(), "Selection cleared") {
		t.Fatal("clearing the selection did not show a notice")
	}
	app = pressKey(app, tea.KeyDown)
	if strings.Contains(app.renderFooter(), "Selection cleared") {
		t.Fatal("selection notice hid the guide after navigation")
	}
}

func TestWheelDismissesWrappedNotice(t *testing.T) {
	app := setupParallelAppWithDoc(t, strings.Repeat("sample\n", 40))
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 60, Height: 24})
	height := app.contentViewport.Height()
	app.flashWarning(strings.Repeat("warning ", 12))
	if app.contentViewport.Height() >= height {
		t.Fatal("wrapped warning did not make space in the footer")
	}
	left, top, _, _ := app.contentBounds()
	app, _ = updateApp(app, tea.MouseWheelMsg{X: left, Y: top + 1, Button: tea.MouseWheelDown})
	if app.notice.text != "" || app.contentViewport.Height() != height {
		t.Fatal("scrolling did not dismiss the notice and restore the viewport")
	}
}

func TestReloadNoticeOnlyForVisibleChanges(t *testing.T) {
	dir := newGitRepo(t)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "a base\n")
	write("b.txt", "b base\n")
	runGitIn(t, dir, "add", ".")
	runGitIn(t, dir, "commit", "-qm", "base")
	write("a.txt", "a one\n")
	write("b.txt", "b one\n")
	source := gitpkg.ReviewSource{Scope: "unstaged"}
	files, err := source.Files()
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(files, "HEAD", AppConfig{Source: &source})
	app, _ = updateApp(app, app.loadDocuments()())
	app.width, app.height = 80, 30
	if app.tab().path != "a.txt" {
		t.Fatal("wrong initial tab")
	}
	reloadApp(t, &app)
	if app.notice.text != "" {
		t.Fatal("unchanged reload flashed a notice")
	}
	write("b.txt", "b two\n")
	reloadApp(t, &app)
	if app.notice.text != "" || app.tabs[1].doc.Content != "b two\n" {
		t.Fatal("offscreen update flashed a notice or did not load")
	}
	write("a.txt", "a two\n")
	reloadApp(t, &app)
	if !strings.Contains(app.notice.text, "a.txt") {
		t.Fatal("visible text update did not flash")
	}
	app.expireNotice(noticeExpiredMsg(app.notice.generation))
	write("a.txt", "a staged\n")
	runGitIn(t, dir, "add", "a.txt")
	write("a.txt", "a two\n")
	reloadApp(t, &app)
	if !strings.Contains(app.notice.text, "a.txt") {
		t.Fatal("old-side diff update did not flash")
	}
}

func TestBinaryReloadNotice(t *testing.T) {
	for _, scope := range []string{"all", "staged"} {
		t.Run(scope, func(t *testing.T) {
			dir := newGitRepo(t)
			path := "image.bin"
			if err := os.WriteFile(path, []byte{0, 1, 2}, 0600); err != nil {
				t.Fatal(err)
			}
			other := "第二 image.bin"
			if err := os.WriteFile(other, []byte{0, 1, 2}, 0600); err != nil {
				t.Fatal(err)
			}
			runGitIn(t, dir, "add", path, other)
			runGitIn(t, dir, "commit", "-qm", "base")
			if err := os.WriteFile(path, []byte{0, 3, 4}, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(other, []byte{0, 3, 4}, 0600); err != nil {
				t.Fatal(err)
			}
			if scope == "staged" {
				runGitIn(t, dir, "add", path, other)
			}
			source := gitpkg.ReviewSource{Scope: scope}
			files, err := source.Files()
			if err != nil {
				t.Fatal(err)
			}
			app := NewCodeReviewApp(files, "HEAD", AppConfig{Source: &source})
			app, _ = updateApp(app, app.loadDocuments()())
			app.width, app.height = 80, 30
			reloadApp(t, &app)
			if app.notice.text != "" {
				t.Fatal("unchanged binary flashed a notice")
			}
			if err := os.WriteFile(other, []byte{0, 5, 6}, 0600); err != nil {
				t.Fatal(err)
			}
			if scope == "staged" {
				runGitIn(t, dir, "add", other)
			}
			reloadApp(t, &app)
			if app.notice.text != "" {
				t.Fatal("offscreen binary update flashed a notice")
			}
			if err := os.WriteFile(path, []byte{0, 5, 6}, 0600); err != nil {
				t.Fatal(err)
			}
			if scope == "staged" {
				runGitIn(t, dir, "add", path)
			}
			reloadApp(t, &app)
			if !strings.Contains(app.notice.text, "image.bin") {
				t.Fatal("staged binary update did not flash")
			}
		})
	}
}
