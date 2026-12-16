package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestDragScrolledTableDivider(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("text ", 20)
	table := "| Notes | More | ID |\n| --- | --- | --- |\n| " + long + " | " + long + " | 10 |\n| x | y | 2 |"
	app := setupPrivateAppWithDoc(t, table+"\n\n"+table)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 65, Height: 35})
	block := app.horizontalBlockAtLine(1)
	original := slices.Clone(block.tableWidths)
	app.scrollHorizontalBlock(*block, block.window.maxOffset())
	block = app.horizontalBlockAtLine(1)
	left, top, _, _ := app.contentBounds()
	x := left + block.left + block.columnDivider(1) - block.window.offset
	y := top + app.contentLayout.lineRanges[1].start - app.contentViewport.YOffset()
	app = pressMouse(app, x, y)
	if resize := app.tableResize; resize == nil || !resize.dragging || resize.column != 1 {
		t.Fatalf("clicked scrolled divider, got %+v", resize)
	}
	app = moveMouse(app, x-5, y)
	app = releaseMouse(app, x-5, y)
	want := slices.Clone(original)
	want[1] -= 5
	if got := app.horizontalBlockAtLine(1).tableWidths; !slices.Equal(got, want) {
		t.Fatalf("resized table widths = %v, want %v", got, want)
	}
	if got := app.horizontalBlockAtLine(6).tableWidths; !slices.Equal(got, original) {
		t.Fatalf("second table widths = %v, want %v", got, original)
	}
	if app.tableResize != nil || len(app.tab().markdown.tableSorts) != 0 {
		t.Fatal("drag should end without sorting")
	}
}

func TestKeyboardTableResize(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | Size |\n| --- | --- |\n| Zulu | 20 |\n| Able | 10 |")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app.tab().cursorLine = 1
	initial := slices.Clone(app.horizontalBlockAtLine(1).tableWidths)
	check := func(want ...int) {
		t.Helper()
		if got := app.horizontalBlockAtLine(1).tableWidths; !slices.Equal(got, want) {
			t.Fatalf("table widths = %v, want %v", got, want)
		}
	}

	app = pressKey(pressKey(app, 'T'), 'w')
	app = pressKey(app, tea.KeyRight)
	app = pressKey(app, tea.KeyTab)
	app = pressKey(app, tea.KeyLeft)
	check(initial[0]+1, initial[1]-1)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	app = pressKey(app, 'g')
	check(initial[0], initial[1]-1)
	// Leaving the width keys keeps the widths and stays in table mode.
	app = ctrlKey(app, 'g')
	check(initial[0], initial[1]-1)
	if app.tableResize == nil || app.tableResize.sizing || app.tableResize.column != 0 {
		t.Fatalf("table mode after C-g = %+v", app.tableResize)
	}
	app = pressKey(app, 'g')
	check(initial...)
	if len(app.tab().tableColumnWidths) > 0 {
		t.Fatal("reset should restore automatic widths")
	}

	// w works on the focused column.
	app = pressKey(pressKey(app, 'l'), 'w')
	app = pressKey(app, tea.KeyRight)
	app = pressKey(pressKey(app, 'q'), 'q')
	if app.tableResize != nil {
		t.Fatal("q should leave the width keys, then table mode")
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 85, Height: 25})
	check(initial[0], initial[1]+1)
}

func TestFitTableColumnToLongestCell(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("表", 30)
	app := setupPrivateAppWithDoc(t, "| Notes | ID |\n| --- | --- |\n| Short | 1 |\n| "+long+" | 2 |")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 65, Height: 25})
	app.tab().cursorLine = 1
	original := slices.Clone(app.horizontalBlockAtLine(1).tableWidths)
	if original[0] >= 60 {
		t.Fatalf("expected a wrapped column, got %v", original)
	}
	app = pressKey(pressKey(app, 'T'), 'w')
	app = pressKey(app, '=')
	block := app.horizontalBlockAtLine(1)
	if block.tableWidths[0] != 60 || block.tableWidths[1] != original[1] {
		t.Fatalf("fit widths = %v, want [60 %d]", block.tableWidths, original[1])
	}
	if lines := app.contentLayout.lineRanges[4]; lines.end != lines.start+1 {
		t.Fatalf("fit should display the longest cell in one row, got %+v", lines)
	}
	app = pressKey(app, 'g')
	if got := app.horizontalBlockAtLine(1).tableWidths; !slices.Equal(got, original) {
		t.Fatalf("automatic widths = %v, want %v", got, original)
	}
}

func TestDoubleClickTableDividerFitsAfterDrag(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Name | ID |\n| --- | --- |\n| Long name | 2 |")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	block := app.horizontalBlockAtLine(1)
	original := slices.Clone(block.tableWidths)
	left, top, _, _ := app.contentBounds()
	y := top + app.contentLayout.lineRanges[1].start - app.contentViewport.YOffset()
	x := left + block.left + block.columnDivider(0) - block.window.offset
	app = pressMouse(app, x, y)
	app = moveMouse(app, x+8, y)
	app = releaseMouse(app, x+8, y)

	block = app.horizontalBlockAtLine(1)
	x = left + block.left + block.columnDivider(0) - block.window.offset
	app = clickMouse(app, x, y)
	if got := app.horizontalBlockAtLine(1).tableWidths[0]; got != original[0]+8 {
		t.Fatalf("first click after drag changed width to %d", got)
	}
	app = clickMouse(app, x, y)
	if got := app.horizontalBlockAtLine(1).tableWidths; !slices.Equal(got, original) {
		t.Fatalf("double click widths = %v, want %v", got, original)
	}
	if app.tableResize != nil || len(app.tab().markdown.tableSorts) != 0 {
		t.Fatal("double click should end resize without sorting")
	}
}
