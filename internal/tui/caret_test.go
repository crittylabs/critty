package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCaretSelectionHighlightsDiffText(t *testing.T) {
	previous := terminalIsDark
	initAdaptiveStyles(true)
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, split := range []bool{false, true} {
		for _, text := range []string{"old one", "new one"} {
			t.Run(fmt.Sprintf("split=%t/%s", split, text), func(t *testing.T) {
				app := patchApp(t, formatsPatch)
				app.split = split
				app.rebuildContent()
				var span contentTextSpan
				for _, candidate := range app.contentLayout.textSpans {
					if candidate.text == text {
						span = candidate
						break
					}
				}
				if span.text == "" {
					t.Fatalf("missing diff text %q", text)
				}
				app.tab().cursorLine, app.tab().cursorSide = span.ref.line, span.ref.side
				app = pressKey(app, tea.KeyF7)
				app = pressKey(app, 'v')
				for range 3 {
					app = pressKey(app, tea.KeyRight)
				}
				if got := app.selectedText(); got != text[:3] {
					t.Fatalf("selection = %q, want %q", got, text[:3])
				}
				row := strings.Split(app.contentViewport.GetContent(), "\n")[span.row]
				cells := terminalRowCells(row, 0)
				for i := range len(text) {
					if selected := sameColor(cells[span.left+i].Style.Bg, textSelectionBg.GetBackground()); selected != (i < 3) {
						t.Fatalf("cell %d selected = %t", i, selected)
					}
				}
			})
		}
	}
}

func TestCaretSelectCopyAndQuote(t *testing.T) {
	app := setupParallelAppWithDoc(t, "Aé界👩‍💻Z")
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

func TestShiftArrowSelection(t *testing.T) {
	app := setupParallelAppWithDoc(t, "abc\ndef\nghi")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app.tab().cursorLine = 1
	app.rebuildContent()
	shift := func(code rune) {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: code, Mod: tea.ModShift})
	}
	shift(tea.KeyDown)
	if tab := app.tab(); !tab.selecting || tab.selectAnchor != 1 || tab.cursorLine != 2 {
		t.Fatalf("Shift+Down line selection: selecting=%t anchor=%d cursor=%d", tab.selecting, tab.selectAnchor, tab.cursorLine)
	}
	shift(tea.KeyUp)
	if tab := app.tab(); !tab.selecting || tab.cursorLine != 1 {
		t.Fatal("Shift+Up did not shrink the line selection")
	}
	app = pressKey(app, tea.KeyEscape)
	shift(tea.KeyRight)
	if !app.caretMode || app.selectedText() != "a" {
		t.Fatalf("Shift+Right selected %q", app.selectedText())
	}
	shift(tea.KeyDown)
	if got := app.selectedText(); got != "abc\nd" {
		t.Fatalf("Shift+Down in Caret browsing selected %q", got)
	}
	shift(tea.KeyUp)
	shift(tea.KeyLeft)
	if app.hasTextSelection() {
		t.Fatal("reversing the Shift-arrow movement did not clear the range")
	}
	shift(tea.KeyRight)
	app = pressKey(app, tea.KeyRight)
	if app.hasTextSelection() || app.cursorColumn() != 2 {
		t.Fatal("unmodified arrow did not resume caret movement")
	}
}

func TestCaretWrappedRowsAndScroll(t *testing.T) {
	t.Parallel()
	content := strings.Repeat("word ", 30) + "\n\nend"
	app := setupPrivateAppWithDoc(t, content)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 55, Height: 10})
	app = pressKey(app, tea.KeyF7)
	fullHeight := app.contentViewport.Height()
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
	if app.contentViewport.Height() != fullHeight || app.commentViewport.Height() != fullHeight {
		t.Fatal("selection buttons should fit in the reserved echo row")
	}
	app = pressKey(app, tea.KeyEscape)
	app, _ = updateApp(app, noticeExpiredMsg(app.notice.generation))
	if app.contentViewport.Height() != fullHeight || app.commentViewport.Height() != fullHeight {
		t.Fatal("clearing the selection should restore both pane heights")
	}
}

func TestCaretSplitDiffKeepsMarkedSide(t *testing.T) {
	t.Parallel()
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
		{text: "é👾", offset: 2},
		{text: "next", offset: 2 + len("é👾 ")},
		{text: "  last word", ref: lineRef{line: 2}},
	}
	var motion caretWordMotion
	p := textPoint{}
	for _, want := range []textPoint{{2, len("é👾")}, {3, 4}, {4, 6}, {4, 11}} {
		p = motion.move(spans, p, 1)
		if p != want {
			t.Fatalf("forward = %v, want %v", p, want)
		}
	}
	for _, want := range []textPoint{{4, 7}, {4, 2}, {3, 0}, {0, 0}} {
		p = motion.move(spans, p, -1)
		if p != want {
			t.Fatalf("backward = %v, want %v", p, want)
		}
	}
}

func TestJapaneseCaretWords(t *testing.T) {
	app := setupParallelAppWithDoc(t, "私は学生です")
	app = pressKey(app, tea.KeyF7)
	app = pressKey(app, 'v')
	for _, want := range []string{"私", "私は", "私は学生", "私は学生です"} {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
		if got := app.selectedText(); got != want {
			t.Fatalf("forward selection = %q, want %q", got, want)
		}
	}
	for _, want := range []string{"私は学生", "私は", "私", ""} {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
		if got := app.selectedText(); got != want {
			t.Fatalf("backward selection = %q, want %q", got, want)
		}
	}

	// The wrap falls inside 学生. Moving from either side must use the
	// same word boundaries, including when starting inside the word.
	spans := []contentTextSpan{{text: "私は学"}, {text: "other", column: 1}, {text: "生です", offset: len("私は学")}}
	var motion caretWordMotion
	if got := motion.move(spans, textPoint{0, len("私は")}, 1); got != (textPoint{2, len("生")}) {
		t.Fatalf("forward across wrap = %v", got)
	}
	if got := motion.move(spans, textPoint{2, 0}, -1); got != (textPoint{0, len("私は")}) {
		t.Fatalf("backward across wrap = %v", got)
	}
}
