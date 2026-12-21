package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestTableSortKey(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{
		{"aaa 20 ccc", "aaa 100 bbb"}, {"cache 900 us", "cache 1 ms"}, {"size 900KiB", "size 1 MiB"},
		{"run 2 chunk 9", "run 2 chunk 10"}, {"build-2.md", "build-10.md"}, {"delta -10", "delta -2"},
		{"alpha 20", "beta"}, {"abc-123-2", "abc-123-10"}, {"AAA100", "AAA20"}, {"item_100", "item_20"}, {"v2 build 2", "v2 build 10"},
		{"run 2 900us", "run 2 1ms"}, {"Ω100", "Ω20"},
		{"-1,234.5", "-10"}, {".2", "1"}, {"2 ms elapsed", "10ms total"}, {"2kg", "10 kg"},
		{"2KB", "10KiB"}, {"1,023B", "1KiB"}, {"1.5MiB", "2MB"}, {"1.1YB", "1YiB"},
		{"2024-12-01", "2025-01-01"}, {"📁 z", "▪ a"}, {"2", "10 ms"}, {"9 kg", "1 ms"},
		{"900 ms", "1 s"}, {"1.2 kg", "1,250g"}, {"1MHz", "1,200 kHz"}, {"2 items", "10 items"},
	} {
		a, b := newTableSortKey(pair[0]), newTableSortKey(pair[1])
		if a.compare(b) >= 0 || b.compare(a) <= 0 {
			t.Errorf("want %q before %q", pair[0], pair[1])
		}
	}
	for _, pair := range [][2]string{{"1,024B", "1 KiB"}, {"1.0kB", "1000 B"}, {"2 ms total", "2ms elapsed"}} {
		if newTableSortKey(pair[0]).compare(newTableSortKey(pair[1])) != 0 {
			t.Errorf("want equal: %v", pair)
		}
	}
}

func TestTableSortSymbolsAndUnits(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Rate | Time |\n| --- | --- |\n| 2 MHz | 900 ms |\n| 100 kHz | 1 s |")
	app.focused = contentPane
	app.tab().cursorLine = 1
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	for _, tc := range []struct {
		symbols               icons.Set
		ascending, descending string
	}{
		{icons.Nerd, "󰌼", "󰒿"},
		{icons.Plain, "↑", "↓"},
	} {
		app.icons = tc.symbols
		for i, marker := range []string{tc.ascending, tc.descending} {
			app = leaveTable(tableKey(app, 's'))
			screen := ansi.Strip(app.contentViewport.GetContent())
			low, high := strings.Index(screen, "100 kHz"), strings.Index(screen, "2 MHz")
			if !strings.Contains(screen, marker) || low < 0 || high < 0 || (low < high) != (i == 0) {
				t.Fatalf("wrong order for %q:\n%s", marker, screen)
			}
		}
		app = leaveTable(tableKey(app, 's'))
	}
	cells := app.tab().markdownTableCells(3, nil, nil)
	if !hasForeground(cells[0], unitColors["MB"], "2 MHz") || !hasForeground(cells[1], unitColors["ms"], "900 ms") {
		t.Fatalf("missing unit colors: %q", cells)
	}
}

func TestTableMicroseconds(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| ASCII | Micro | Mu |\n| --- | --- | --- |\n| 1000 us | 1000 µs | 1000 μs |")
	cells := app.tab().markdownTableCells(3, nil, nil)
	for _, cell := range cells {
		value := ansi.Strip(cell)
		if !hasForeground(cell, unitColors["us"], value) || newTableSortKey(value).compare(newTableSortKey("1 ms")) != 0 {
			t.Errorf("expected a highlighted value equal to 1 ms: %q", cell)
		}
	}
}

func TestScrolledTableSort(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("text ", 20)
	doc := "| Notes | More | ID |\n| --- | --- | --- |\n| " + long + " | " + long + " | 10 |\n| x | y | 2 |"
	app := setupPrivateAppWithDoc(t, doc+"\n\n"+doc)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 65, Height: 35})
	app.tab().cursorLine = 1
	if got := ansi.Strip(app.renderFooter()); !strings.Contains(got, "(/) scroll") {
		t.Fatalf("wide table footer = %q, want scroll guide", got)
	}
	block := app.horizontalBlockAtLine(1)
	app.scrollHorizontalBlock(*block, block.window.maxOffset())
	block = app.horizontalBlockAtLine(1)
	left, top, _, _ := app.contentBounds()
	app = clickMouse(app, left+block.left+block.window.width-3, top+app.contentLayout.lineRanges[1].start)
	order := app.lineOrder(app.tab())
	if order[2] != 3 || order[7] != 7 {
		t.Fatalf("expected only the first table to sort by ID: %v", order)
	}
}

func TestTableSortOrder(t *testing.T) {
	t.Parallel()
	const doc = "| Name | Size |\n| --- | --- |\n| [Zulu](./z) | 2KB |\n| Able | 1KiB |\n| Beta | 1,024B |\n\nEnd"
	app := setupPrivateAppWithDoc(t, doc)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app.tab().cursorLine = 1
	const footerTablePrompt = "T table"
	if !strings.Contains(ansi.Strip(app.renderFooter()), footerTablePrompt) {
		t.Fatalf("line %d footer = %q, want table sort guide", app.tab().cursorLine, ansi.Strip(app.renderFooter()))
	}
	app.tab().cursorLine = 7
	if strings.Contains(ansi.Strip(app.renderFooter()), footerTablePrompt) {
		t.Fatal("sort guide shown outside the table")
	}
	app.tab().cursorLine = 1
	left, top, _, _ := app.contentBounds()
	x := left + app.sourceGutterWidth() + app.horizontalBlockAtLine(1).tableWidths[0] + 5
	y := top + app.contentLayout.lineRanges[1].start
	check := func(want ...int) {
		t.Helper()
		order := app.lineOrder(app.tab())
		if !slices.Equal(order[2:5], want) {
			t.Fatalf("order %v, want %v\n%s", order, want, ansi.Strip(app.contentViewport.GetContent()))
		}
		for i, index := range want {
			if app.contentLayout.lineRanges[index+1].start != app.contentLayout.lineRanges[2].start+i+1 {
				t.Fatalf("wrong row for source line %d", index+1)
			}
		}
	}
	app = clickMouse(app, x, y)
	check(3, 4, 2)
	if !strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "↑") {
		t.Fatal("missing ascending marker")
	}
	app = pressKey(app, tea.KeyDown)
	app = pressKey(app, tea.KeyDown)
	if app.tab().cursorLine != 4 {
		t.Fatalf("cursor on %d", app.tab().cursorLine)
	}
	app = clickMouse(app, x, y)
	check(2, 3, 4)
	app = clickMouse(app, x, y)
	check(2, 3, 4)
	if len(app.tab().markdown.tableSorts) != 0 {
		t.Fatal("sort not cleared")
	}
	app = tableKey(app, 's')
	check(3, 4, 2)
	app = tableKey(app, 's')
	check(2, 4, 3)
	// The next column sorts on its own, starting ascending.
	app = leaveTable(tableKey(tableKey(app, tea.KeyRight), 's'))
	check(3, 4, 2)
	app = pressAltKey(app, 'u')
	check(2, 3, 4)
	app = pressAltKey(app, 'u')
	check(3, 4, 2)
	if strings.Join(app.tab().doc.Lines, "\n") != doc {
		t.Fatal("source changed")
	}
}

func TestFooterSourceGuide(t *testing.T) {
	t.Parallel()
	const doc = "Before\n\n$$\nx + y\n$$\n\n[Guide](guide.md)\n\n```go\nx := 1 // [Guide](guide.md)\n```\n\n> [!note]- Folded\n> body\n"
	app := setupPrivateAppWithDoc(t, doc)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().markdownImages = markdownMathRefs(doc, false)
	for _, tc := range []struct {
		line int
		want string
	}{
		{1, footerHelpPrompt},
		{4, "u line source · M-u file source"},
		{7, "o follow link: guide.md"},
		{9, "o copy code"},
		{10, footerHelpPrompt},
		{11, footerHelpPrompt},
		{13, "RET unfold"},
	} {
		app.tab().cursorLine = tc.line
		if got := ansi.Strip(app.renderFooter()); !strings.Contains(got, tc.want) {
			t.Errorf("line %d footer = %q, want %q", tc.line, got, tc.want)
		}
	}
	// A URL is underlined and follows the link on a click; other
	// destinations are only named.
	for _, tc := range []struct {
		target string
		width  int
		want   string
		click  []int
	}{
		{"https://example.com/a", 80, "o follow link: https://example.com/a", []int{15, 36}},
		{"https://example.com/a", 26, "o follow link: https://ex…", []int{15, 25}},
		{"guide.md", 80, "o follow link: guide.md", nil},
	} {
		row, regions := renderFooterKeyLine(openKeyHint(1, 0, false, false, tc.target), footerStyle, tc.width, 0)
		if got := ansi.Strip(row); got != tc.want {
			t.Errorf("%s at %d: row = %q, want %q", tc.target, tc.width, got, tc.want)
		}
		var click []int
		for _, region := range regions[1:] {
			if region.key.Code == 'o' {
				click = append(click, region.rect.left, region.rect.right)
			}
		}
		if !slices.Equal(click, tc.click) || strings.Contains(row, "\x1b[4;") != (tc.click != nil) {
			t.Errorf("%s at %d: click = %v, want %v; row %q", tc.target, tc.width, click, tc.click, row)
		}
	}
	app.focused = contentPane
	app = pressKey(app, tea.KeyEnter)
	if got := ansi.Strip(app.renderFooter()); !strings.Contains(got, "RET fold") {
		t.Errorf("open callout footer = %q", got)
	}
	app.tab().state.Comments = append(app.tab().state.Comments, review.Comment{ID: "c_quote", StartLine: 7, EndLine: 7, Body: "why", Quote: "Guide"})
	app.tab().cursorLine = 7
	if got := app.footerSourceGuide(true); !strings.Contains(got, "link") || !strings.Contains(got, "backlink") {
		t.Errorf("quoted link line guide = %q", got)
	}
	// A literal backtick must not corrupt key formatting, and long targets
	// must leave room for other hints.
	for _, tc := range []struct{ target, want string }{
		{"https://example.com/a`b", "https://example.com/a'b"},
		{strings.Repeat("a", 80), strings.Repeat("a", footerLinkTargetWidth-1) + "…"},
	} {
		row, _ := renderFooterKeyLine(openKeyHint(1, 0, false, false, tc.target), footerStyle, 100, 0)
		if !strings.HasSuffix(ansi.Strip(row), tc.want) {
			t.Errorf("link target rendered as %q, want %q", row, tc.want)
		}
	}
}

func TestCopySortedTable(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| ID |\n| --- |\n| 3 |\n| 9 |\n| 1 |")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app.focused = contentPane
	app.tab().cursorLine = 1
	app = leaveTable(tableKey(app, 's'))
	left, top, _, _ := app.contentBounds()
	x := left + app.sourceGutterWidth()
	app = pressMouse(app, x, top+app.contentLayout.lineRanges[5].start)
	app = releaseMouse(app, x+6, top+app.contentLayout.lineRanges[3].start)
	if got := app.selectedText(); got != "| 1 |\n| 3 |" {
		t.Fatalf("copied %q", got)
	}
}

// tableKey presses a key in table mode, entering it first when needed, and
// stays there.  leaveTable returns to the review.
func tableKey(app AppModel, code rune) AppModel {
	if app.tableResize == nil {
		app = pressKey(app, 'T')
	}
	return pressKey(app, code)
}

func leaveTable(app AppModel) AppModel {
	if app.tableResize != nil {
		app = pressKey(app, tea.KeyEnter)
	}
	return app
}

func TestTableMode(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Size |\n| --- | --- |\n| b | 1 |\n| a | 2 |\n\nEnd")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app.tab().cursorLine = 3
	if guide := app.footerSourceGuide(true); !strings.Contains(guide, "`T` table") {
		t.Fatalf("guide = %q", guide)
	}
	app = pressKey(app, 'T')
	footer := ansi.Strip(app.renderFooter())
	if app.tableResize == nil || app.tableResize.column != 0 || !strings.Contains(footer, "s sort · w width · - row lines · g reset") {
		t.Fatalf("table mode = %+v, footer = %q", app.tableResize, footer)
	}
	// Movement stops at the edges; unknown keys do nothing.
	for _, step := range []struct {
		key  rune
		want int
	}{{'h', 0}, {'l', 1}, {tea.KeyRight, 1}, {'z', 1}, {tea.KeyLeft, 0}, {'l', 1}} {
		if app = pressKey(app, step.key); app.tableResize == nil || app.tableResize.column != step.want {
			t.Fatalf("after %q: %+v, want column %d", step.key, app.tableResize, step.want)
		}
	}
	app = pressKey(pressKey(app, 's'), 's')
	if sort := app.tab().markdown.tableSorts[1]; sort.column != 1 || !sort.descending {
		t.Fatalf("sort = %+v, want the focused column descending", sort)
	}
	app = pressKey(app, '-')
	if len(app.tab().tableRowRules) != 1 {
		t.Fatal("- should rule the table whatever the focused column")
	}
	app = pressKey(app, 'g')
	if tab := app.tab(); len(tab.markdown.tableSorts) != 0 || len(tab.tableRowRules) != 0 || len(tab.tableColumnWidths) != 0 {
		t.Fatalf("reset left sorts %v, rules %v, widths %v", tab.markdown.tableSorts, tab.tableRowRules, tab.tableColumnWidths)
	}
	// Every exit key keeps what was done.
	app = pressKey(app, 's')
	if app = ctrlKey(app, 'g'); app.tableResize != nil || len(app.tab().markdown.tableSorts) != 1 {
		t.Fatalf("after C-g: mode %+v, sorts %v", app.tableResize, app.tab().markdown.tableSorts)
	}
	// The width keys take the same column keys. The wheel or a click
	// outside a cell leaves the mode.
	app = pressKey(pressKey(pressKey(app, 'T'), 'h'), 'w')
	width := app.horizontalBlockAtLine(1).tableWidths[0]
	app = ctrlKey(pressKey(pressKey(app, 'l'), 'l'), 'b')
	if got := app.horizontalBlockAtLine(1).tableWidths[0]; got != width+1 {
		t.Fatalf("width = %d, want %d", got, width+1)
	}
	app, _ = updateApp(app, tea.MouseWheelMsg{X: 30, Y: 5, Button: tea.MouseWheelDown})
	if app.tableResize != nil {
		t.Fatal("the wheel should leave table mode")
	}
	app = pressKey(app, 'T')
	left, top, _, _ := app.contentBounds()
	app = clickMouse(app, left+app.sourceGutterWidth(), top+app.contentLayout.lineRanges[6].start-app.contentViewport.YOffset())
	if app.tableResize != nil {
		t.Fatal("a click should leave table mode")
	}
	app.tab().cursorLine = 6
	app.rebuildContent()
	if app = pressKey(app, 'T'); app.tableResize != nil {
		t.Fatal("T entered table mode away from a table")
	}
}

func TestTableRowRulesKeepCursorRow(t *testing.T) {
	t.Parallel()
	doc := strings.Repeat("filler\n\n", 20) + "| Name |\n| --- |\n" + strings.Repeat("| row |\n", 8) + strings.Repeat("\nfiller\n", 20)
	app := setupPrivateAppWithDoc(t, doc)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 24})
	tab := app.tab()
	tab.cursorLine = 48 // the sixth body row
	app.rebuildContent()
	app.scrollToCursor()
	screenRow := func() int {
		t.Helper()
		r, ok := app.contentRenderedRange(tab.cursorSide, tab.cursorLine, tab.cursorLine)
		if !ok {
			t.Fatal("cursor row not rendered")
		}
		return r.start - app.contentViewport.YOffset()
	}
	want, top := screenRow(), app.contentViewport.YOffset()
	if top == 0 {
		t.Fatal("the view must be scrolled for the test to mean anything")
	}
	app = leaveTable(tableKey(app, '-'))
	if got := screenRow(); got != want || app.contentViewport.YOffset() != top+5 {
		t.Fatalf("ruled: screen row = %d, want %d; top = %d, want %d", got, want, app.contentViewport.YOffset(), top+5)
	}
	app = leaveTable(tableKey(app, '-'))
	if got := screenRow(); got != want || app.contentViewport.YOffset() != top {
		t.Fatalf("plain: screen row = %d, want %d; top = %d, want %d", got, want, app.contentViewport.YOffset(), top)
	}
}

func TestTableRuleClickKeepsRowAbove(t *testing.T) {
	t.Parallel()
	prefix := strings.Repeat("filler\n\n", 16)
	doc := prefix + "| Name | Note |\n| --- | --- |\n| G | last |\n| F | first<br>second |\n| E | note |\n| D | note |\n| C | note |\n| B | note |\n| A | note |\n" + strings.Repeat("\nfiller\n", 16)
	app := setupPrivateAppWithDoc(t, doc)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	header := strings.Count(prefix, "\n") + 1
	app.tab().cursorLine = header
	app.rebuildContent()
	app = tableKey(app, 's') // the F row is now near the end of the table
	key := app.tab().tableWidthKey(header)
	clickRule := func(rule, anchor int, ruled bool) {
		t.Helper()
		before := app.contentLayout.lineRanges[anchor].start - app.contentViewport.YOffset()
		left, top, _, _ := app.contentBounds()
		block := app.horizontalBlockAtLine(anchor)
		app = clickMouse(app, left+block.left+2, top+rule-app.contentViewport.YOffset())
		if app.tableResize == nil || app.tab().tableRowRules[key] != ruled || app.tableResize.line != anchor {
			t.Fatalf("rule click did not toggle table mode's row rules: %+v", app.tableResize)
		}
		if after := app.contentLayout.lineRanges[anchor].start - app.contentViewport.YOffset(); after != before {
			t.Fatalf("row %d shifted from %d to %d", anchor, before, after)
		}
	}
	app.contentViewport.SetYOffset(app.contentLayout.lineRanges[header].start - 2)
	clickRule(app.contentLayout.lineRanges[header+1].start, header, true)
	clickRule(app.contentLayout.lineRanges[header+1].start, header, false)
	clickRule(app.contentLayout.lineRanges[header+1].start, header, true)
	line := header + 3 // F, wrapped and sorted after five other rows
	app.contentViewport.SetYOffset(app.contentLayout.lineRanges[line].start - 4)
	rule := -1
	for row, target := range app.contentLayout.rows {
		if target.line == line && target.tableRule {
			rule = row
			break
		}
	}
	if rule < 0 {
		t.Fatal("missing rule below wrapped sorted row")
	}
	before := app.contentViewport.YOffset()
	clickRule(rule, line, false)
	if got := app.contentViewport.YOffset(); got >= before {
		t.Fatal("removing preceding rules did not reduce the viewport offset")
	}
}

func TestTableRowRulesToggle(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Note |\n| --- | --- |\n| b | one |\n| a | two |\n| c | three |\n\n| Other |\n| --- |\n| x |\n| y |\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 24})
	// rows lists what follows the gutter on each row of the first table.
	rows := func() []string {
		var rows []string
		for _, row := range strings.Split(ansi.Strip(app.contentViewport.View()), "\n") {
			_, cells, ok := strings.Cut(row, "│")
			if !ok {
				break
			}
			cell := strings.TrimSpace(strings.Split(cells, "│")[0])
			if strings.HasPrefix(cell, "─") {
				cell = "─"
			}
			rows = append(rows, cell)
		}
		return rows
	}
	const rule = "─"
	app = pressKey(app, 'j')
	if !strings.Contains(app.footerSourceGuide(true), "`T` table") {
		t.Fatalf("guide = %q", app.footerSourceGuide(true))
	}
	app = leaveTable(tableKey(app, '-'))
	if got, want := rows(), []string{"Name", rule, "b", rule, "a", rule, "c"}; !slices.Equal(got, want) {
		t.Fatalf("ruled rows = %q, want %q", got, want)
	}
	view := ansi.Strip(app.contentViewport.View())
	if strings.Contains(view, "↪") || strings.Count(strings.SplitN(view, "Other", 2)[1], "│─") != 1 {
		t.Fatalf("lines carry no continuation mark and the other table stays plain:\n%s", view)
	}
	// Sorting moves the rows; the last one shown still ends the table.
	app = leaveTable(tableKey(app, 's'))
	if got, want := rows(), []string{"Name↑", rule, "a", rule, "b", rule, "c"}; !slices.Equal(got, want) {
		t.Fatalf("sorted ruled rows = %q, want %q", got, want)
	}
	app = leaveTable(tableKey(app, '_'))
	if got, want := rows(), []string{"Name↑", rule, "a", "b", "c"}; !slices.Equal(got, want) {
		t.Fatalf("plain rows = %q, want %q", got, want)
	}
	// Outside a table the key keeps its other meanings.
	app.tab().cursorLine = 6
	if app.toggleTableRules() {
		t.Fatal("toggle applied outside a table")
	}
}

func TestTableRowRuleCursorHighlight(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name |\n| --- |\n| first<br>continued |\n| last |\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 24})
	app.focused = contentPane
	app.tab().cursorLine = 3
	app.rebuildContent()
	app = leaveTable(tableKey(app, '-'))
	rows := func() []string {
		return strings.Split(app.contentViewport.GetContent(), "\n")
	}
	start := app.contentLayout.lineRanges[3].start
	for i, word := range []string{"first", "continued"} {
		if style := sourceWordStyle(t, rows()[start+i], word); !sameColor(style.Bg, buttonBackground) {
			t.Errorf("%q lacks the cursor background: %+v", word, style)
		}
	}
	rule := rows()[start+2]
	if !strings.Contains(ansi.Strip(rule), "─") {
		t.Fatalf("missing row rule: %q", rule)
	}
	app = pressKey(app, 'j')
	if app.tab().cursorLine != 4 {
		t.Fatalf("cursor moved to line %d, want 4", app.tab().cursorLine)
	}
	if got := rows()[start+2]; got != rule {
		t.Errorf("row rule changes with the cursor: %q vs %q", rule, got)
	}
}
