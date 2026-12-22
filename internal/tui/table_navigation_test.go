package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/review"
)

func assertTableCell(t *testing.T, app AppModel, line, column int) {
	t.Helper()
	if resize := app.tableResize; resize == nil || resize.line != line || resize.column != column || app.tab().cursorLine != line {
		t.Fatalf("cell = %+v, cursor line = %d, want %d:%d", resize, app.tab().cursorLine, line, column)
	}
}

func TestTableCellNavigation(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Details |\n| --- | --- |\n| Zulu | First<br>Second |\n| Alpha | Last |\n\nAfter")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 110, Height: 30})
	app.tab().cursorLine = 3
	app = pressKey(app, 'T')
	assertTableCell(t, app, 3, 0)
	app = ctrlKey(app, 'f')
	assertTableCell(t, app, 3, 1)
	if got := app.cursorColumn(); got != strings.Index(app.tab().doc.LineAt(3), "First") {
		t.Fatalf("cursor column = %d", got)
	}
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	row := app.contentLayout.lineRanges[3].start
	for i, word := range []string{"First", "Second"} {
		if style := sourceWordStyle(t, rows[row+i], word); !sameColor(style.Bg, buttonBackground) {
			t.Errorf("%q lacks the cell cursor background: %+v", word, style)
		}
	}
	if style := sourceWordStyle(t, rows[row], "Zulu"); sameColor(style.Bg, buttonBackground) {
		t.Fatal("cursor highlights the neighboring cell")
	}
	app = pressAltKey(app, 'h')
	if got := app.selectedText(); got != "First<br>Second" {
		t.Fatalf("selected cell = %q", got)
	}
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "First<br>Second" || app.hasTextSelection() {
		t.Fatalf("copied cell = %q, selection = %v", got, app.hasTextSelection())
	}
	assertTableCell(t, app, 3, 1)
	app = ctrlKey(app, 'p')
	assertTableCell(t, app, 1, 1)
	app = pressKey(app, 'j')
	assertTableCell(t, app, 3, 1)
	app = pressKey(app, tea.KeyDown)
	assertTableCell(t, app, 4, 1)
	app = pressKey(app, 'h')
	app = pressKey(app, 's')
	assertTableCell(t, app, 4, 0)
	app = ctrlKey(app, 'n')
	assertTableCell(t, app, 3, 0)
	app = pressKey(app, 'k')
	assertTableCell(t, app, 4, 0)
}

func TestTableCellCursorColors(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		app := setupPrivateAppWithDoc(t, "| Name | Details |\n| --- | --- |\n| Alpha | Before `code` |\n")
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
		app.tab().cursorLine = 3
		app = pressKey(pressKey(app, 'T'), 'l')
		rows := strings.Split(app.contentViewport.GetContent(), "\n")
		row := rows[app.contentLayout.lineRanges[3].start]
		if style := sourceWordStyle(t, row, "Before"); !sameColor(style.Bg, buttonBackground) {
			t.Errorf("dark=%t: cell cursor background = %v", dark, style.Bg)
		}
		if style := sourceWordStyle(t, row, "Alpha"); sameColor(style.Bg, buttonBackground) {
			t.Errorf("dark=%t: neighboring cell is highlighted", dark)
		}
		if style := sourceWordStyle(t, row, "code"); style.Bg == nil || sameColor(style.Bg, buttonBackground) {
			t.Errorf("dark=%t: inline code has no distinct background", dark)
		}
	}
}

func TestTableModeCaret(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Details |\n| --- | --- |\n| Alpha | Beta |\n\nOutside")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app.tab().cursorLine = 3
	app = pressKey(pressKey(app, 'T'), 'l')
	app = pressKey(app, tea.KeyF7)
	if p, ok := app.caretPoint(); !ok || app.contentLayout.textSpans[p.span].tableCell != 2 {
		t.Fatalf("caret did not start in the focused cell: %+v", p)
	}
	column := app.cursorColumn()
	app = pressKey(app, tea.KeyRight)
	if app.cursorColumn() <= column {
		t.Fatal("caret did not move within the cell")
	}
	assertTableCell(t, app, 3, 1)
	app = pressKey(app, tea.KeyF7)
	assertTableCell(t, app, 3, 1)
	if app.caretMode {
		t.Fatal("caret remained enabled")
	}
	app = pressKey(app, tea.KeyF7)
	app = pressKey(app, tea.KeyDown)
	if app.tableResize != nil || !app.caretMode || app.tab().cursorLine <= 3 {
		t.Fatalf("caret outside table: mode %+v, caret %t, line %d", app.tableResize, app.caretMode, app.tab().cursorLine)
	}
}

func TestShiftArrowFromTableCell(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Details |\n| --- | --- |\n| Zulu | Last |\n| Alpha | First |\n\nOutside")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app.tab().cursorLine = 3
	app = pressKey(pressKey(app, 'T'), 's')
	app = pressKey(app, tea.KeyUp) // Alpha appears above Zulu.
	assertTableCell(t, app, 4, 0)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	if app.caretMode || app.tableResize.selection == nil {
		t.Fatal("Shift-arrows did not select a rectangle of cells")
	}
	assertTableCell(t, app, 3, 1)
	if got := app.tableResize.selectedTableRows(); !slices.Equal(got, []int{4, 3}) {
		t.Fatalf("selected rows = %v", got)
	}
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "| Name | Details |\n| --- | --- |\n| Alpha | First |\n| Zulu | Last |" {
		t.Fatalf("copied rectangle = %q", got)
	}
	app = pressKey(app, tea.KeyF7)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	if !app.caretMode || app.selectedText() != "L" || app.tableResize.selection != nil {
		t.Fatalf("Shift+Right in Caret mode selected %q", app.selectedText())
	}
	app = pressKey(app, tea.KeyEscape)
	if app.hasTextSelection() || app.tableResize == nil {
		t.Fatal("Escape did not clear the selection while retaining table mode")
	}
	app = pressKey(app, tea.KeyF7)
	app = pressKey(app, 'v')
	app = pressKey(app, tea.KeyLeft)
	app = pressKey(app, tea.KeyUp)
	if got := app.tableResize.selectedTableRows(); !slices.Equal(got, []int{4, 3}) || app.tableResize.column != 0 {
		t.Fatalf("marked rectangle rows = %v, column = %d", got, app.tableResize.column)
	}
	app = pressKey(app, 'v')
	if app.tableResize.selection != nil {
		t.Fatal("mark toggle did not clear the rectangle")
	}
}

func TestTableMouseSelection(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Details | Third |\n| --- | --- | --- |\n| Alpha | First | X |\n| Beta | Last | Y |\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app.tab().cursorLine = 3
	app = pressKey(app, 'T')
	point := func(line, col, offset int) (int, int) {
		t.Helper()
		for _, span := range app.contentLayout.textSpans {
			if span.ref.line == line && span.tableCell == col {
				left, top, _, _ := app.contentBounds()
				return left + span.left + offset, top + span.row - app.contentViewport.YOffset()
			}
		}
		t.Fatal("missing table cell")
		return 0, 0
	}
	x, y := point(3, 1, 1) // leading cell padding
	app = pressMouse(app, x, y)
	x, y = point(4, 2, 3)
	app = moveMouse(app, x, y)
	app = releaseMouse(app, x, y)
	assertTableCell(t, app, 4, 1)
	if app.tableResize.selection == nil {
		t.Fatal("drag from padding did not select cells")
	}
	row := strings.Split(app.contentViewport.GetContent(), "\n")[app.contentLayout.lineRanges[3].start]
	if style := sourceWordStyle(t, row, "Alpha"); !sameColor(style.Bg, textSelectionBg.GetBackground()) {
		t.Fatal("selected cell was not highlighted")
	}
	if style := sourceWordStyle(t, row, "X"); sameColor(style.Bg, textSelectionBg.GetBackground()) {
		t.Fatal("cell outside the rectangle was highlighted")
	}
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "| Name | Details |\n| --- | --- |\n| Alpha | First |\n| Beta | Last |" {
		t.Fatalf("copied mouse rectangle = %q", got)
	}
	x, y = point(3, 1, 3) // inside Alpha
	app = pressMouse(app, x, y)
	x, y = point(3, 1, 6)
	app = moveMouse(app, x, y)
	app = releaseMouse(app, x, y)
	if got := app.selectedText(); got != "lph" || app.tableResize.selection != nil {
		t.Fatalf("text drag selected %q", got)
	}
	app = pressKey(app, tea.KeyF7)
	x, y = point(4, 3, 10) // space beyond the last cell
	app = pressMouse(app, x, y)
	x, y = point(3, 2, 1)
	app = moveMouse(app, x, y)
	app = releaseMouse(app, x, y)
	if app.caretMode || app.tableResize.selection == nil {
		t.Fatal("padding drag in Caret mode did not start cell selection")
	}
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "| Details | Third |\n| --- | --- |\n| First | X |\n| Last | Y |" {
		t.Fatalf("copied reverse rectangle = %q", got)
	}
}

func TestTableSelectionText(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "| Name | Detail |\n| --- | --- |\n| **Bold** | `code` & text<br>next |\n")
	for _, tc := range []struct {
		name           string
		rows           []int
		first, last    int
		markdown, rich string
	}{
		{"with header", []int{1, 3}, 0, 1, "| Name | Detail |\n| --- | --- |\n| **Bold** | `code` & text<br>next |", "<table><tr><th>Name</th><th>Detail</th></tr><tr><td>Bold</td><td>code &amp; text<br>next</td></tr></table>"},
		{"data only", []int{3}, 1, 1, "| Detail |\n| --- |\n| `code` & text<br>next |", "<table><tr><td>code &amp; text<br>next</td></tr></table>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			markdown, rich := tableSelectionText(app.tab(), tc.rows, tc.first, tc.last, 1)
			if markdown != tc.markdown {
				t.Fatalf("Markdown = %q", markdown)
			}
			if rich != tc.rich {
				t.Fatalf("HTML = %q", rich)
			}
		})
	}
}

func TestTableModeClickCell(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Details |\n| --- | --- |\n| Zulu | First<br>Second |\n| Alpha | Last |\n\nOutside\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app.tab().cursorLine = 3
	app = pressKey(pressKey(app, 'T'), 's') // display Alpha before Zulu
	clickWord := func(word string, index int) {
		t.Helper()
		for _, span := range app.contentLayout.textSpans {
			if at := strings.Index(span.text, word); at >= 0 && span.tableCell > 0 {
				left, top, _, _ := app.contentBounds()
				x := span.left + ansi.StringWidth(span.text[:at]) + index
				app = clickMouse(app, left+x, top+span.row-app.contentViewport.YOffset())
				return
			}
		}
		t.Fatalf("missing cell %q", word)
	}
	clickWord("Second", 2)
	assertTableCell(t, app, 3, 1)
	want := strings.Index(app.tab().doc.LineAt(3), "Second") + 2
	if got := app.cursorColumn(); got != want {
		t.Fatalf("wrapped click column = %d, want %d", got, want)
	}
	app = pressKey(app, tea.KeyF7)
	if got := app.cursorColumn(); got != want {
		t.Fatalf("caret started at %d, want clicked column %d", got, want)
	}
	clickWord("Last", 2)
	assertTableCell(t, app, 4, 1)
	want = strings.Index(app.tab().doc.LineAt(4), "Last") + 2
	if got := app.cursorColumn(); got != want {
		t.Fatalf("caret click column = %d, want %d", got, want)
	}
	app = pressKey(app, tea.KeyF7)
	if got := app.cursorColumn(); got != want {
		t.Fatalf("leaving Caret moved the clicked column to %d, want %d", got, want)
	}
	clickWord("Name", 1)
	assertTableCell(t, app, 1, 0)
	if sort := app.tab().markdown.tableSorts[1]; sort.column != 0 || sort.descending {
		t.Fatalf("clicking the header changed the sort: %+v", sort)
	}
	app = pressKey(app, 'j')
	assertTableCell(t, app, 4, 0)
}

func TestTableHoverEntersMode(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Item | Detail |\n| --- | --- |\n| Alpha | First<br>Second |\n| Beta | Last |\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	left, top, _, _ := app.contentBounds()
	var first, second contentTextSpan
	for _, span := range app.contentLayout.textSpans {
		if span.ref.line == 3 && span.tableCell == 2 {
			if span.tableContinuation {
				second = span
			} else {
				first = span
			}
		}
	}
	if second.text == "" {
		t.Fatal("missing wrapped cell")
	}
	markerX, markerY := left+first.left+1, top+first.row-app.contentViewport.YOffset()
	app = hoverMouse(app, left+second.left+3, top+second.row-app.contentViewport.YOffset())
	rows := strings.Split(app.View().Content, "\n")
	if cell := terminalRowCells(rows[markerY], 0).At(markerX); cell == nil || cell.Content != "▸" {
		t.Fatal("hover did not mark the first row of the cell")
	}
	if app.tableResize != nil {
		t.Fatal("hover activated table mode")
	}
	app = hoverMouse(app, 0, 0)
	if cell := terminalRowCells(strings.Split(app.View().Content, "\n")[markerY], 0).At(markerX); cell != nil && cell.Content == "▸" {
		t.Fatal("hover marker persisted outside the table")
	}
	app = hoverMouse(app, left+second.left+3, top+second.row-app.contentViewport.YOffset())
	app = hoverMouse(app, markerX, markerY)
	app = applyActionFlashInput(app, tea.MouseClickMsg{X: markerX, Y: markerY, Button: tea.MouseLeft})
	assertTableCell(t, app, 3, 1)
	if app.actionFlash == nil {
		t.Fatal("click did not flash the marker")
	}
	assertActionFlashCell(t, app, markerX, markerY)
	rows = strings.Split(app.View().Content, "\n")
	for _, point := range [][2]int{{markerX + 1, markerY}, {markerX + 1, markerY + 1}, {markerX - 2, markerY}} {
		if cell := terminalRowCells(rows[point[1]], 0).At(point[0]); sameColor(cell.Style.Bg, headerSelection) {
			t.Fatal("flash extended outside the marker")
		}
	}
	app = applyActionFlashInput(app, actionFlashExpiredMsg{app.actionFlash})
	if !strings.Contains(ansi.Strip(app.renderFooter()), "Table") {
		t.Fatal("table mode did not replace activation feedback")
	}
	// The marker is still visible under the pointer in table mode.
	target, ok := app.tableHoverTarget()
	if !ok || target.line != 3 || target.column != 1 {
		t.Fatal("missing hover marker in table mode")
	}
	app = applyActionFlashInput(app, tea.MouseClickMsg{X: target.marker.left, Y: target.marker.top, Button: tea.MouseLeft})
	if app.tableResize != nil || app.actionFlash == nil || app.tab().cursorLine != 3 {
		t.Fatal("clicking the marker again did not leave table mode at the focused row")
	}
	assertActionFlashCell(t, app, target.marker.left, target.marker.top)
}

func TestStoryTableHoverEntersMode(t *testing.T) {
	app := newStoryTableApp()
	app.focused = contentPane
	left, top, _, _ := app.tableMouseBounds(tableStory)
	for _, span := range app.story.layout.textSpans {
		if span.ref.line == 3 && span.tableCell == 2 {
			app = hoverMouse(app, left+span.left+3, top+span.row-app.story.viewport.YOffset())
			target, ok := app.tableHoverTarget()
			if !ok || target.area != tableStory {
				t.Fatal("missing Story hover marker")
			}
			app = clickMouse(app, target.marker.left, target.marker.top)
			if app.tableResize == nil || app.tableResize.area != tableStory || app.tableResize.line != 3 || app.tableResize.column != 1 || !app.storyFocused() {
				t.Fatalf("Story marker did not focus the cell: %+v", app.tableResize)
			}
			target, ok = app.tableHoverTarget()
			if !ok {
				t.Fatal("missing Story marker in table mode")
			}
			app = clickMouse(app, target.marker.left, target.marker.top)
			if app.tableResize != nil || !app.storyFocused() {
				t.Fatal("Story marker did not leave table mode")
			}
			return
		}
	}
	t.Fatal("missing Story table cell")
}

func TestSelectEntireTableCell(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"**Bold** [label](https://example.org) `code`", "<br>First<br>", "One \\| two", "日本語 é and words", ""} {
		t.Run(value, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "| Name | Details |\n| --- | --- |\n| Alpha | "+value+" |\n")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
			app.tab().setTableWidths(app.tab().tableWidthKey(1), []int{5, 9})
			app.tab().cursorLine = 3
			app.rebuildContent()
			app = pressKey(pressKey(app, 'T'), 'l')
			app = pressAltKey(app, 'h')
			if got := app.selectedText(); got != value {
				t.Errorf("selected cell = %q, want %q", got, value)
			}
		})
	}
}

func TestTableModeISearch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                 string
		key                  tea.KeyPressMsg
		line                 int
		query                string
		wantLine, wantColumn int
	}{
		{"ctrl+s", tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}, 3, "needle", 4, 1},
		{"slash", tea.KeyPressMsg{Code: '/', Text: "/"}, 3, "needle", 4, 1},
		{"ctrl+r", tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}, 4, "earlier", 3, 1},
		{"question", tea.KeyPressMsg{Code: '?', Text: "?"}, 4, "earlier", 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "| Name | Details |\n| --- | --- |\n| Alpha | earlier |\n| Beta | needle |\n\nOutside")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
			app.tab().cursorLine = tc.line
			app = pressKey(app, 'T')
			app, _ = updateApp(app, tc.key)
			if !app.isearch.active || !strings.Contains(app.renderFooter(), "I-search") {
				t.Fatalf("search did not start: %q", app.renderFooter())
			}
			app = typeSearch(app, tc.query)
			app = pressKey(app, tea.KeyEnter)
			assertTableCell(t, app, tc.wantLine, tc.wantColumn)
			app = typeSearch(ctrlKey(app, 's'), "Outside")
			if app.tableResize == nil || app.tab().cursorLine != 6 {
				t.Fatal("search left table mode before submission")
			}
			app = ctrlKey(app, 'g')
			assertTableCell(t, app, tc.wantLine, tc.wantColumn)
			app = typeSearch(ctrlKey(app, 's'), "Outside")
			app = pressKey(app, tea.KeyEnter)
			if app.tableResize != nil || app.tab().cursorLine != 6 {
				t.Fatalf("search outside table: mode %+v, line %d", app.tableResize, app.tab().cursorLine)
			}
		})
	}
}

func TestFolderTableNavigation(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("| Name | Details |\n| --- | --- |\n| Alpha | Needle |\n\nOutside note\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other.txt"), []byte("Other"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{MathRaTeX: "off"})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app.focusFolderPreview(contentPane)
	p := app.folder.pane
	block := p.contentLayout.horizontalBlocks[0]
	p.tab().cursorLine = block.startLine + 2
	p.rebuildContent()
	for _, span := range p.contentLayout.textSpans {
		if span.ref.line == block.startLine+2 && span.tableCell == 2 {
			left, top, _, _ := app.contentBounds()
			app = hoverMouse(app, left+span.left+3, top+span.row-p.contentViewport.YOffset())
			target, ok := app.tableHoverTarget()
			if !ok || target.area != tableFolder {
				t.Fatal("missing folder hover marker")
			}
			app = clickMouse(app, target.marker.left, target.marker.top)
			break
		}
	}
	if app.tableResize == nil || app.tableResize.area != tableFolder || app.tableResize.column != 1 {
		t.Fatalf("folder marker did not focus its cell: %+v", app.tableResize)
	}
	key := p.tab().tableWidthKey(block.startLine)
	for _, ruled := range []bool{true, false} {
		left, top, _, _ := app.contentBounds()
		row := p.contentLayout.lineRanges[block.startLine+1].start - p.contentViewport.YOffset()
		app = clickMouse(app, left+block.left+2, top+row)
		if app.tableResize == nil || p.tab().tableRowRules[key] != ruled || app.tableResize.line != block.startLine {
			t.Fatalf("folder header rule click did not set row rules to %t", ruled)
		}
	}
	for _, span := range p.contentLayout.textSpans {
		if at := strings.Index(span.text, "Needle"); at >= 0 && span.tableCell > 0 {
			left, top, _, _ := app.contentBounds()
			app = clickMouse(app, left+span.left+ansi.StringWidth(span.text[:at])+2, top+span.row-p.contentViewport.YOffset())
			break
		}
	}
	if app.tableResize == nil || app.tableResize.column != 1 || app.tableResize.area != tableFolder {
		t.Fatalf("folder table mode: %+v", app.tableResize)
	}
	if got, want := p.cursorColumn(), strings.Index(p.tab().doc.LineAt(p.tab().cursorLine), "Needle")+2; got != want {
		t.Fatalf("folder clicked column = %d, want %d", got, want)
	}
	app = pressAltKey(app, 'h')
	if got := p.selectedText(); got != "Needle" {
		t.Fatalf("folder cell selection = %q", got)
	}
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "Needle" {
		t.Fatalf("folder cell copy = %q", got)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift})
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "| Name | Details |\n| --- | --- |\n| Alpha | Needle |" {
		t.Fatalf("folder rectangle copy = %q", got)
	}
	app = pressKey(app, tea.KeyRight)
	app = pressKey(app, tea.KeyF7)
	if c := app.View().Cursor; c == nil || !p.caretMode {
		t.Fatal("folder caret is missing")
	}
	app = pressKey(app, tea.KeyF7)
	app = typeSearch(ctrlKey(app, 's'), "Outside note")
	if !p.isearch.active || !p.isearch.found {
		t.Fatal("folder search did not find the match")
	}
	app = pressKey(app, tea.KeyEnter)
	if app.tableResize != nil || p.tableResize != nil || p.isearch.active {
		t.Fatal("folder search outside the table did not leave table mode")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift})
	if got := p.selectedText(); got != "e" {
		t.Fatalf("folder Shift+Left selected %q", got)
	}
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "e" || p.hasTextSelection() {
		t.Fatalf("folder Shift-arrow copy = %q", got)
	}
}

func newStoryTableApp() AppModel {
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Story: true,
		Content: "| Name | Details |\n| --- | --- |\n| Alpha | Needle |\n| Beta | Last |\n\nOutside story\n"}
	app := NewApp("target.md", AppConfig{MathRaTeX: "off", Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		if tab.attachment != nil {
			tab.doc = document.FromContent(tab.path, []byte(story.Content))
		} else {
			tab.doc = document.FromContent(tab.path, []byte("source\n"))
		}
	}
	app.width, app.height = 100, 24
	app.focused, app.sidebarView = commentPane, storyView
	app.recalculateLayout()
	app.rebuildContent()
	return app
}

func TestStoryTableNavigation(t *testing.T) {
	app := newStoryTableApp()
	app.story.setCursor(app.story.layout.lineRanges[3].start)
	app = pressKey(app, 'T')
	for _, span := range app.story.layout.textSpans {
		if at := strings.Index(span.text, "Needle"); at >= 0 && span.tableCell > 0 {
			left, top, _, _ := app.commentBounds()
			app = clickMouse(app, left+paneHorizontalPadding+span.left+ansi.StringWidth(span.text[:at])+2, top+span.row-app.story.viewport.YOffset())
			break
		}
	}
	if app.tableResize == nil || app.tableResize.column != 1 || app.tableResize.line != 3 || app.tableResize.area != tableStory {
		t.Fatalf("Story table cell = %+v", app.tableResize)
	}
	if p := app.story.viewer; p.cursorColumn() != strings.Index(p.tab().doc.LineAt(3), "Needle")+2 {
		t.Fatalf("Story clicked column = %d", p.cursorColumn())
	}
	app = pressKey(app, 'j')
	if app.story.sourceLine(app.story.cursor) != 4 || app.tableResize.line != 4 {
		t.Fatal("Story cell did not move down")
	}
	app = pressAltKey(app, 'h')
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "Last" {
		t.Fatalf("Story cell copy = %q", got)
	}
	app = pressKey(app, 's')
	if sort := app.story.tab.markdown.tableSorts[1]; sort.column != 1 || app.tableResize.line != 4 {
		t.Fatalf("Story sort = %+v, cell = %+v", sort, app.tableResize)
	}
	app = pressKey(app, 'j')
	if app.story.sourceLine(app.story.cursor) != 3 {
		t.Fatal("Story cell did not follow sorted order")
	}
	left, top, _, _ := app.tableMouseBounds(tableStory)
	p := app.story.viewer
	block := p.horizontalBlockAtLine(1)
	key := p.tab().tableWidthKey(1)
	app = clickMouse(app, left+block.left+2, top+p.contentLayout.lineRanges[2].start-p.contentViewport.YOffset())
	if app.tableResize == nil || !p.tab().tableRowRules[key] {
		t.Fatal("Story header rule did not enable row rules")
	}
	for row, target := range p.contentLayout.rows {
		if target.tableRule {
			anchor := p.contentLayout.lineRanges[target.line].start - p.contentViewport.YOffset()
			app = clickMouse(app, left+block.left+2, top+row-p.contentViewport.YOffset())
			if app.tableResize == nil || p.tab().tableRowRules[key] || p.contentLayout.lineRanges[target.line].start-p.contentViewport.YOffset() != anchor {
				t.Fatal("Story body rule did not toggle and preserve the row above")
			}
			return
		}
	}
	t.Fatal("missing Story body rule")
}

func TestStoryTableCaretAndISearch(t *testing.T) {
	t.Parallel()
	app := newStoryTableApp()
	path, line := app.tab().path, app.tab().cursorLine
	app.story.setCursor(app.story.layout.lineRanges[3].start)
	app = pressKey(pressKey(app, 'T'), 'l')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	app = pressAltKey(app, 'w')
	if got := app.killRing.current(); got != "| Details |\n| --- |\n| Needle |\n| Last |" {
		t.Fatalf("Story rectangle copy = %q", got)
	}
	app = pressKey(app, tea.KeyUp)
	app = pressKey(app, tea.KeyF7)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	p := app.story.viewer
	left, top, right, bottom := app.commentBounds()
	if c := app.View().Cursor; c == nil || c.X < left || c.X >= right || c.Y < top || c.Y >= bottom || !p.caretMode {
		t.Fatalf("Story caret = %v", c)
	}
	if point, ok := p.caretPoint(); !ok || p.contentLayout.textSpans[point.span].tableCell != 2 {
		t.Fatal("Story caret did not start in the focused cell")
	}
	if got := p.selectedText(); got != "N" {
		t.Fatalf("Story Shift+Right selected %q", got)
	}
	app = pressKey(app, tea.KeyEscape)
	app = pressKey(app, tea.KeyDown)
	if app.tableResize == nil || app.tableResize.line != 4 {
		t.Fatalf("Story caret did not move to the next cell: %+v", app.tableResize)
	}
	app = pressKey(app, tea.KeyDown)
	if app.tableResize != nil || !p.caretMode || app.story.sourceLine(app.story.cursor) <= 4 {
		t.Fatal("Story caret did not leave table mode")
	}
	app = pressKey(app, tea.KeyF7)
	if app.story.viewer != nil || app.View().Cursor != nil {
		t.Fatal("Story caret did not turn off")
	}
	app = typeSearch(ctrlKey(app, 'r'), "Needle")
	if p := app.story.viewer; p == nil || !p.isearch.active || !p.isearch.found || !strings.Contains(app.renderFooter(), "Story") {
		t.Fatalf("Story search did not find its match: %q", app.renderFooter())
	}
	app = clickISearchAction(t, app, isearchKeep)
	if app.story.viewer != nil || app.story.sourceLine(app.story.cursor) != 3 {
		t.Fatal("Story search did not keep the match")
	}
	app = pressKey(app, 'T')
	if app.tableResize == nil || app.tableResize.column != 1 {
		t.Fatalf("Story search did not preserve its cell: %+v", app.tableResize)
	}
	app = typeSearch(ctrlKey(app, 's'), "Outside story")
	if app.tableResize == nil || app.story.viewer == nil || !app.story.viewer.isearch.found {
		t.Fatal("Story table search left the mode prematurely")
	}
	app = ctrlKey(app, 'g')
	if app.tableResize == nil || app.tableResize.line != 3 || app.tableResize.column != 1 {
		t.Fatalf("Story search cancellation did not restore its cell: %+v", app.tableResize)
	}
	app = typeSearch(ctrlKey(app, 's'), "Outside story")
	app = pressKey(app, tea.KeyEnter)
	if app.tableResize != nil || app.story.viewer != nil || app.story.sourceLine(app.story.cursor) != 6 {
		t.Fatal("Story search outside the table did not leave table mode")
	}
	if app.tab().path != path || app.tab().cursorLine != line {
		t.Fatal("Story navigation moved the Contents cursor")
	}
}
