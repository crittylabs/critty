package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func linkNavApp(t *testing.T, source string) AppModel {
	t.Helper()
	app := setupAppWithDoc(t, source)
	app.width, app.height = 100, 20
	app.recalculateLayout()
	app.rebuildContent()
	app.focused = contentPane
	return app
}

func pressKeys(t *testing.T, app AppModel, keys ...tea.KeyPressMsg) AppModel {
	t.Helper()
	for _, key := range keys {
		app, _ = updateApp(app, key)
	}
	return app
}

var (
	keyL     = tea.KeyPressMsg{Code: 'L', Text: "L"}
	keyQ     = tea.KeyPressMsg{Code: 'q', Text: "q"}
	keyDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	keyUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	keyRight = tea.KeyPressMsg{Code: tea.KeyRight}
)

func TestLinkNavigation(t *testing.T) {
	const source = "Intro\n\n[one](https://example.org/1) and [two](https://example.org/2)\n\ntext\n\n[three](https://example.org/3)\n"
	focused := func(app AppModel) string {
		link, ok := app.focusedLink()
		if !ok {
			return ""
		}
		return link.text
	}
	app := linkNavApp(t, source)
	app = pressKeys(t, app, keyL)
	if app.linkNav == nil || focused(app) != "one" || app.tab().cursorLine != 3 {
		t.Fatalf("L focused %q on line %d", focused(app), app.tab().cursorLine)
	}
	if got := sourceJumpText(app.contentViewport.View()); got != "one" {
		t.Fatalf("highlight = %q, want the focused link", got)
	}
	screen, layout := app.renderReviewScreen()
	guide := ansi.Strip(strings.Split(screen, "\n")[app.height-1])
	if strings.Contains(guide, "example.org") || !strings.Contains(guide, "o follow · M-w copy URL · M-W copy text") {
		t.Fatalf("guide = %q", guide)
	}
	border := ansi.Strip(strings.Split(screen, "\n")[app.height-2])
	for _, label := range []string{"↑", "↓", "↗", "URL", "Copy", "×"} {
		if !strings.Contains(border, label) {
			t.Fatalf("border %q lacks button %q", border, label)
		}
	}
	// A click on the border's down button arrives as its key.
	var down mouseRect
	for _, region := range layout.footerKeys {
		if region.rect.top == app.height-2 && region.key.Code == tea.KeyDown {
			down = region.rect
		}
	}
	app, _ = updateApp(app, tea.MouseClickMsg{X: down.left, Y: down.top, Button: tea.MouseLeft})
	if focused(app) != "two" {
		t.Fatalf("down button focused %q", focused(app))
	}
	app = pressKeys(t, app, keyRight)
	if focused(app) != "three" || app.tab().cursorLine != 7 {
		t.Fatalf("next line focused %q on line %d", focused(app), app.tab().cursorLine)
	}
	app = pressKeys(t, app, keyDown)
	if focused(app) != "three" || app.notice.text != noMoreLinks {
		t.Fatalf("past the last link: %q, notice %q", focused(app), app.notice.text)
	}
	app = pressKeys(t, app, tea.KeyPressMsg{Code: 'N', Text: "N"}, tea.KeyPressMsg{Code: 'n', Text: "n"})
	if focused(app) != "three" {
		t.Fatalf("N then n focused %q", focused(app))
	}
	app = pressKeys(t, app, keyUp, keyUp, keyUp)
	if focused(app) != "one" || app.notice.text != noPreviousLinks {
		t.Fatalf("before the first link: %q, notice %q", focused(app), app.notice.text)
	}

	// Leaving keeps the position only while the cursor stays on the line.
	app = pressKeys(t, app, keyDown, keyQ)
	if app.linkNav != nil || app.sourceJump.line != 0 {
		t.Fatal("q must leave the mode and drop the highlight")
	}
	app = pressKeys(t, app, keyL)
	if focused(app) != "two" {
		t.Fatalf("L on the same line resumed at %q", focused(app))
	}
	app = pressKeys(t, app, keyQ, tea.KeyPressMsg{Code: 'k', Text: "k"}, tea.KeyPressMsg{Code: 'j', Text: "j"}, keyL)
	if focused(app) != "one" {
		t.Fatalf("L after moving away and back focused %q", focused(app))
	}

	// The mouse elsewhere leaves the mode first.
	app, _ = updateApp(app, tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelDown})
	if app.linkNav != nil {
		t.Fatal("the wheel must leave the mode")
	}
}

func TestLinkNavigationCopyAndOpen(t *testing.T) {
	app := linkNavApp(t, "See [the notes](https://example.org/notes).\n")
	app = pressKeys(t, app, keyL)
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	if cmd == nil || app.notice.text != "Copied reference: https://example.org/notes" || app.linkNav == nil {
		t.Fatalf("M-w: notice %q, mode on %t", app.notice.text, app.linkNav != nil)
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt | tea.ModShift})
	if cmd == nil || app.notice.text != "Copied text: the notes" || app.linkNav == nil {
		t.Fatalf("M-W: notice %q, mode on %t", app.notice.text, app.linkNav != nil)
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || app.linkNav != nil {
		t.Fatal("RET must open the link and leave the mode")
	}
}

func TestLinkNavigationHighlightsHTMLAnchor(t *testing.T) {
	app := linkNavApp(t, `An HTML <a href="https://example.org/html">anchor</a> here.`+"\n")
	app = pressKeys(t, app, keyL)
	link, ok := app.focusedLink()
	if !ok || link.text != "anchor" {
		t.Fatalf("focused link text = %q", link.text)
	}
	if got := sourceJumpText(app.contentViewport.View()); got != "anchor" {
		t.Fatalf("highlight = %q, want the anchor's text", got)
	}
}

// The destination appears under the focused link, and moves left when it
// would not fit before the pane's right edge.
func TestLinkNavigationTip(t *testing.T) {
	const url = "https://example.org/a/long/destination"
	app := linkNavApp(t, "[near](https://example.org/1) "+strings.Repeat("word ", 14)+"[far]("+url+")\n\ntext\n")
	tip := func(app AppModel) (string, int) {
		screen, _ := app.renderReviewScreen()
		for _, row := range strings.Split(ansi.Strip(screen), "\n") {
			if at := strings.Index(row, "↳"); at >= 0 {
				return row, ansi.StringWidth(row[:at])
			}
		}
		t.Fatalf("no tip on the screen:\n%s", ansi.Strip(screen))
		return "", 0
	}
	app = pressKeys(t, app, keyL)
	row, near := tip(app)
	if !strings.Contains(row, "↳ https://example.org/1 ") {
		t.Fatalf("tip = %q", row)
	}
	app = pressKeys(t, app, keyDown)
	row, far := tip(app)
	_, _, right, _ := app.contentBounds()
	if !strings.Contains(row, "↳ "+url+" ") {
		t.Fatalf("tip near the right edge is cut: %q", row)
	}
	if far <= near || far+len("↳ "+url) >= right+1 {
		t.Fatalf("tips start at columns %d and %d with the pane ending at %d", near, far, right)
	}
}

// With Nerd Font symbols each button is one symbol between the pill's edges.
func TestLinkNavigationSymbolButtons(t *testing.T) {
	app := linkNavApp(t, "[one](https://example.org/1)\n")
	app.icons = icons.Set(true)
	app.recalculateLayout()
	app.rebuildContent()
	app = pressKeys(t, app, keyL)
	_, layout := app.renderReviewScreen()
	buttons := 0
	for _, region := range layout.footerKeys {
		if region.rect.top != app.height-2 {
			continue
		}
		buttons++
		if width := region.rect.right - region.rect.left; width != 3 {
			t.Fatalf("button %q is %d columns wide, want 3", region.key.String(), width)
		}
	}
	if buttons != 6 {
		t.Fatalf("%d buttons on the border, want 6", buttons)
	}
}

// Footnote references and return marks lead only within the file, so there
// is nothing to copy from them and the copy buttons are dimmed.
func TestLinkNavigationOnFootnotes(t *testing.T) {
	border := func(app AppModel) string {
		screen, _ := app.renderReviewScreen()
		return strings.Split(screen, "\n")[app.height-2]
	}
	noCopy := func(app AppModel, what string) {
		t.Helper()
		if guide := app.linkNavGuide(); strings.Contains(guide, "copy") {
			t.Fatalf("guide offers copying from %s: %q", what, guide)
		}
		for _, key := range []tea.KeyPressMsg{{Code: 'w', Mod: tea.ModAlt}, {Code: 'w', Mod: tea.ModAlt | tea.ModShift}} {
			app, _ = updateApp(app, key)
			if !strings.HasPrefix(app.notice.text, "No link") {
				t.Fatalf("%s copied from %s: %q", key.String(), what, app.notice.text)
			}
		}
	}
	app := linkNavApp(t, "A [link](https://example.org) and text[^1].\n\n[^1]: The note.\n")
	app = pressKeys(t, app, keyL)
	enabled := border(app)
	app = pressKeys(t, app, keyDown)
	if link, ok := app.focusedLink(); !ok || !strings.HasPrefix(link.uri, footnoteLinkPrefix) || app.tab().cursorLine != 1 {
		t.Fatalf("focused %+v, want the footnote reference", link)
	}
	noCopy(app, "a footnote reference")
	dimmed := border(app)
	if ansi.Strip(dimmed) != ansi.Strip(enabled) || dimmed == enabled {
		t.Fatalf("the copy buttons must keep their place and change their look:\n%q\n%q", enabled, dimmed)
	}
	app = pressKeys(t, app, keyDown)
	link, ok := app.focusedLink()
	if !ok || !footnoteReturnLink(link.uri) || app.tab().cursorLine != 3 {
		t.Fatalf("focused %+v on line %d, want the footnote's return mark", link, app.tab().cursorLine)
	}
	if got := sourceJumpText(app.contentViewport.View()); got != "↩" {
		t.Fatalf("highlight = %q, want the return mark", got)
	}
	noCopy(app, "a return mark")
}

func TestLinkNavigationWithoutLinks(t *testing.T) {
	app := linkNavApp(t, "[only](https://example.org)\n\nplain\n\nplain\n")
	app = pressKeys(t, app, tea.KeyPressMsg{Code: 'j', Text: "j"}, tea.KeyPressMsg{Code: 'j', Text: "j"})
	line := app.tab().cursorLine
	app = pressKeys(t, app, keyL)
	if app.linkNav == nil || app.linkNav.index != -1 || app.tab().cursorLine != line || app.notice.text != noMoreLinks {
		t.Fatalf("L below the last link: mode %v, line %d, notice %q", app.linkNav, app.tab().cursorLine, app.notice.text)
	}
	app = pressKeys(t, app, keyDown)
	if app.notice.text != noMoreLinks {
		t.Fatalf("down without a focus: notice %q", app.notice.text)
	}
	app = pressKeys(t, app, keyUp)
	if link, ok := app.focusedLink(); !ok || link.text != "only" {
		t.Fatal("up without a focus must find the link above")
	}
}
