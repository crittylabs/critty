package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestParenthesesScrollTableWithoutMovingSelection(t *testing.T) {
	content := "| Name | Description | Notes |\n| --- | --- | --- |\n| Example | " + strings.Repeat("word ", 20) + " | " + strings.Repeat("note ", 20) + " |"
	app := setupPrivateAppWithDoc(t, content)
	app.tab().cursorLine = 3
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 60, Height: 25})
	app = pressKey(app, tea.KeyF7)
	app = pressKey(app, 'v')
	app = ctrlKey(app, 'f')
	selected := app.textSelection
	if !selected.hasText() {
		t.Fatal("fixture should have selected text")
	}
	gutter := func() string {
		row := app.contentLayout.lineRanges[3].start
		return ansi.Cut(ansi.Strip(strings.Split(app.contentViewport.GetContent(), "\n")[row]), 0, app.sourceGutterWidth())
	}
	before := gutter()
	for _, k := range []rune{')', '('} {
		app = pressKey(app, k)
		block := app.horizontalBlockAtLine(3)
		if block == nil || (block.window.offset > 0) != (k == ')') {
			t.Fatalf("%c did not scroll the table", k)
		}
		got := app.textSelection
		if got.anchor != selected.anchor || got.cursor != selected.cursor || !got.marking || app.tab().cursorLine != 3 || gutter() != before {
			t.Fatalf("%c: selection %v..%v -> %v..%v marking %v, line %d, gutter %q -> %q", k, selected.anchor, selected.cursor, got.anchor, got.cursor, got.marking, app.tab().cursorLine, before, gutter())
		}
	}
}

func TestTableHorizontalControlsAndResize(t *testing.T) {
	t.Parallel()
	content := "| ID | Description | Notes |\n| --- | --- | --- |\n| 1 | " + strings.Repeat("word ", 20) + " | " + strings.Repeat("note ", 20) + " |"
	app := setupPrivateAppWithDoc(t, content+"\n\n"+content)
	app.viewMode = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 40})
	app.tab().cursorLine = 3
	first := *app.horizontalBlockAtLine(3)
	if first.window.maxOffset() <= 0 || first.window.contentWidth != 92 {
		t.Fatalf("unexpected table width: %+v", first)
	}
	if !strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "▶") {
		t.Fatal("missing overflow indicator")
	}
	app = pressKey(app, tea.KeyRight)
	if app.horizontalBlockAtLine(3).window.offset == 0 || app.horizontalBlockAtLine(7).window.offset != 0 {
		t.Fatal("keyboard did not scroll only the cursor's table")
	}
	app = pressKey(app, 'h')
	if app.horizontalBlockAtLine(3).window.offset != 0 || app.openAll || !app.viewMode {
		t.Fatal("h did not scroll left while preserving comment display")
	}
	app = pressKey(app, 'l')
	if app.horizontalBlockAtLine(3).window.offset == 0 {
		t.Fatal("l did not scroll right")
	}
	left, top, _, _ := app.contentBounds()
	row := app.contentLayout.lineRanges[1].start
	app = clickMouse(app, left+gutterWidth, top+row)
	if app.horizontalBlockAtLine(3).window.offset != 0 {
		t.Fatal("left button did not scroll back")
	}
	row = app.contentLayout.lineRanges[5].start
	app, _ = updateApp(app, tea.MouseWheelMsg{X: left + gutterWidth + 2, Y: top + row, Button: tea.MouseWheelRight})
	if app.horizontalBlockAtLine(3).window.offset != 0 || app.horizontalBlockAtLine(7).window.offset == 0 {
		t.Fatal("wheel did not target the table under the pointer")
	}
	before := app.horizontalBlockAtLine(7).window.contentWidth
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 140, Height: 40})
	wide := app.horizontalBlockAtLine(7).window
	if wide.offset != 0 || wide.contentWidth <= before || wide.maxOffset() != 0 {
		t.Fatalf("wide table did not grow into the viewport after scrolling: %+v", wide)
	}
}

func TestTableUsesSpareWidthForLongDescription(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Date | Changes |\n| --- | --- |\n| Nov 30 | "+strings.Repeat("Description ", 20)+"|")
	app.viewMode = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 180, Height: 40})
	for _, limit := range []int{0, 80} {
		app.maxWrapWidth = limit
		app.rebuildContent()
		table := app.horizontalBlockAtLine(3).window
		if table.contentWidth != table.width || (limit > 0 && table.width != limit) {
			t.Fatalf("wrap limit %d: table uses %d of %d columns", limit, table.contentWidth, table.width)
		}
		row := ansi.Strip(strings.Split(app.contentViewport.GetContent(), "\n")[app.contentLayout.lineRanges[3].start])
		if !strings.Contains(row, "│ Nov 30 │ Description") {
			t.Fatalf("short column grew with the description: %q", row)
		}
	}
}

func TestScrolledTableKeepsBordersAlignedAcrossWideCharacters(t *testing.T) {
	t.Parallel()
	content := "| Name | Notes |\n| --- | --- |\n| 字 | " + strings.Repeat("word ", 12) + " |"
	app := setupPrivateAppWithDoc(t, content)
	app.viewMode = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 44, Height: 24})
	app.scrollHorizontalBlock(*app.horizontalBlockAtLine(3), 3)
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	separatorColumn := func(line int, separator string) int {
		row := ansi.Strip(rows[app.contentLayout.lineRanges[line].start])
		index := strings.Index(row, separator)
		if index < 0 {
			t.Fatalf("line %d has no separator %q: %q", line, separator, row)
		}
		return ansi.StringWidth(row[:index])
	}
	want := separatorColumn(2, "┼")
	for _, line := range []int{1, 3} {
		if got := separatorColumn(line, "│"); got != want {
			t.Errorf("line %d: separator at column %d, want %d", line, got, want)
		}
	}
}

func TestHorizontalViewportClipsWideCharactersAtBothEdges(t *testing.T) {
	t.Parallel()
	const url = "https://example.org"
	text := ansi.SetHyperlink(url) + "字é語" + ansi.ResetHyperlink()
	for _, tc := range []struct {
		name          string
		offset, width int
		want          string
	}{
		{"both", 1, 3, " é "},
		{"left", 1, 4, " é語"},
		{"right", 0, 4, "字é "},
		{"within one character", 1, 1, " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := horizontalViewport{offset: tc.offset, width: tc.width, contentWidth: 5}.render(text)
			if got := ansi.Strip(view); got != tc.want || ansi.StringWidth(got) != tc.width {
				t.Errorf("visible text = %q, want %q in %d columns", got, tc.want, tc.width)
			}
			if strings.Contains(tc.want, "é") && !strings.Contains(view, ansi.SetHyperlink(url)) {
				t.Error("clipped link lost its destination")
			}
		})
	}
}

func TestTableSearchRevealsHiddenLinkAndWrappedRow(t *testing.T) {
	t.Parallel()
	content := "| First | Second |\n| --- | --- |\n| " + strings.Repeat("left ", 25) + " | " + strings.Repeat("filler ", 30) + " [日本語](https://hidden.example) |"
	app := setupPrivateAppWithDoc(t, content)
	app.viewMode = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 60, Height: 14})
	app = ctrlKey(app, 's')
	app = typeSearch(app, "hidden.example")
	table := app.horizontalBlockAtLine(3)
	if table.window.offset == 0 || table.match == nil || table.match.top < app.contentViewport.YOffset() || table.match.bottom > app.contentViewport.YOffset()+app.contentViewport.Height() {
		t.Fatalf("match was not revealed: table=%+v, y=%d", table, app.contentViewport.YOffset())
	}
	assertISearchHighlight(t, app.contentViewport.GetContent(), "日本語", true)
	if !strings.Contains(app.contentViewport.GetContent(), ansi.SetHyperlink("https://hidden.example")) {
		t.Fatal("clipped link lost its destination")
	}
	for _, width := range []int{110, 60} {
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: width, Height: 14})
		if !strings.Contains(ansi.Strip(app.contentViewport.View()), "日本語") {
			t.Fatalf("match not visible after resize to %d: table=%+v\n%s", width, app.horizontalBlockAtLine(3), ansi.Strip(app.contentViewport.View()))
		}
	}
}

func TestScrolledTableSelectionKeepsMarkdownAndGutter(t *testing.T) {
	t.Parallel()
	const label = "日本語 é label"
	const link = "[**" + label + "**](https://example.org/path)"
	app := setupPrivateAppWithDoc(t, "| First | Second |\n| --- | --- |\n| "+strings.Repeat("words ", 20)+" | "+link+" |")
	app.viewMode = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 45, Height: 30})
	table := *app.horizontalBlockAtLine(3)
	app.scrollHorizontalBlock(table, table.window.maxOffset())
	var span contentTextSpan
	for _, candidate := range app.contentLayout.textSpans {
		if strings.Contains(candidate.text, label) {
			span = candidate
			break
		}
	}
	at := strings.Index(span.text, label)
	if at < 0 {
		t.Fatal("label span missing")
	}
	left, top, _, _ := app.contentBounds()
	x := left + span.left + ansi.StringWidth(span.text[:at])
	app = pressMouse(app, x, top+span.row)
	app = releaseMouse(app, x+ansi.StringWidth(label), top+span.row)
	if got := app.selectedText(); got != link {
		t.Fatalf("copied %q, want %q", got, link)
	}
	for _, row := range strings.Split(app.contentViewport.GetContent(), "\n") {
		if !utf8.ValidString(row) || ansi.StringWidth(row) > app.contentViewport.Width() {
			t.Fatalf("invalid or oversized clipped row: %q", row)
		}
	}
	// Scrolling keeps the selection's source anchors and cannot paint over the gutter.
	app.scrollHorizontalBlock(*app.horizontalBlockAtLine(3), -1)
	if got := app.selectedText(); got != link {
		t.Fatalf("scroll changed selected source: %q", got)
	}
}
