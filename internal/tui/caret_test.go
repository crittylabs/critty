package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCaretSelectCopyAndQuote(t *testing.T) {
	app := setupAppWithDoc(t, "Aé界👩‍💻Z")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app = pressKey(app, tea.KeyF7)
	origin := app.View().Cursor
	if origin == nil {
		t.Fatal("missing terminal cursor")
	}
	app = pressKey(app, tea.KeyRight)
	app = pressKey(app, 'v')
	for _, x := range []int{2, 4, 6} {
		app = pressKey(app, tea.KeyRight)
		if c := app.View().Cursor; c == nil || c.X != origin.X+x || c.Y != origin.Y {
			t.Fatalf("terminal cursor after moving to column %d = %v", x, c)
		}
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl})
	want := "é界👩‍💻"
	if app.textSelection.marking || app.selectedText() != want {
		t.Fatalf("finished selection = %q, marking = %v", app.selectedText(), app.textSelection.marking)
	}
	quoted := pressKey(app, tea.KeyEnter)
	if quoted.modal != commentModal || quoted.commentQuote.quote != want || quoted.commentQuote.offset != 1 {
		t.Fatalf("comment quote = %+v", quoted.commentQuote)
	}
	app = pressKey(app, 'Y')
	if got := app.killRing.current(); got != want || app.hasTextSelection() {
		t.Fatalf("copied %q, want %q", got, want)
	}
	if c := app.View().Cursor; c == nil || c.X != origin.X+6 {
		t.Fatalf("copy moved caret: %v", c)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	app = pressKey(app, 'v')
	if app.View().Cursor != nil || !app.tab().selecting {
		t.Fatal("Shift+Enter did not restore line selection")
	}
}

func TestCaretWrappedRowsAndScroll(t *testing.T) {
	content := strings.Repeat("word ", 30) + "\n\nend"
	app := setupAppWithDoc(t, content)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 55, Height: 10})
	app = pressKey(app, tea.KeyF7)
	app = pressKey(app, 'v')
	for range len(app.contentLayout.rows) {
		app = pressKey(app, tea.KeyDown)
	}
	app = pressKey(app, '$')
	if got := app.selectedText(); got != content {
		t.Fatalf("selected across wrapped and blank rows = %q", got)
	}
	c := app.View().Cursor
	_, top, _, bottom := app.contentBounds()
	if app.contentViewport.YOffset() == 0 || c == nil || c.Y < top || c.Y >= bottom {
		t.Fatalf("cursor not scrolled into view: %v, scroll %d", c, app.contentViewport.YOffset())
	}
}

func TestCaretSplitDiffKeepsMarkedSide(t *testing.T) {
	app := patchApp(t, formatsPatch)
	app.split = true
	app.rebuildContent()
	app = pressKey(app, tea.KeyF7)
	for _, span := range app.contentLayout.textSpans {
		if span.text != "old one" {
			continue
		}
		app.contentViewport.SetYOffset(span.row)
		left, top, _, _ := app.contentBounds()
		app = clickMouse(app, left+span.left+3, top+span.row-app.contentViewport.YOffset())
		app = pressKey(app, 'v')
		for range 3 {
			app = pressKey(app, tea.KeyLeft)
		}
		app = pressKey(app, 'v')
		if got := app.quoteSelection(); got.quote != "old" || got.side != "old" {
			t.Fatalf("reverse selection in the left column = %+v", got)
		}
		return
	}
	t.Fatal("missing deletion in split diff")
}

func TestCaretSoftWrapBoundary(t *testing.T) {
	spans := []contentTextSpan{{text: "abc"}, {text: "z", column: 1}, {text: "def", offset: 3}}
	if got := stepCaret(spans, textPoint{0, 3}, 1); got != (textPoint{2, 1}) {
		t.Fatalf("right from soft wrap = %+v", got)
	}
	if got := stepCaret(spans, textPoint{2, 0}, -1); got != (textPoint{0, 2}) {
		t.Fatalf("left from soft wrap = %+v", got)
	}
}

func TestCaretWordAcrossSpans(t *testing.T) {
	// The first word wraps beside another diff column. The next wrap
	// omits a space, and the final word starts on a different source line.
	spans := []contentTextSpan{
		{text: "ab"},
		{text: "other", column: 1},
		{text: "é界", offset: 2},
		{text: "next", offset: 2 + len("é界 ")},
		{text: "  last word", ref: lineRef{line: 2}},
	}
	p := textPoint{}
	for _, want := range []textPoint{{2, len("é界")}, {3, 4}, {4, 6}, {4, 11}} {
		p = stepCaretWord(spans, p, 1)
		if p != want {
			t.Fatalf("forward = %v, want %v", p, want)
		}
	}
	for _, want := range []textPoint{{4, 7}, {4, 2}, {3, 0}, {0, 0}} {
		p = stepCaretWord(spans, p, -1)
		if p != want {
			t.Fatalf("backward = %v, want %v", p, want)
		}
	}
}
