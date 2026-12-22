package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownTableValueColors(t *testing.T) {
	t.Parallel()
	const header = "| 2024-02-29 | 512B |\n| --- | --- |\n"
	tests := []struct {
		row  string
		unit string
	}{
		{"| 2024-02-29 | 512B |", "B"},
		{"| 2024-02-29T12:34:56 | 1,024KB |", "KB"},
		{"| 2024-02-29T12:34:56.123Z | 2MB |", "MB"},
		{"| 2024-02-29T12:34+09:00 | 1,024.5 KiB |", "KB"},
		{"| 2024-02-29T12:34:56-0500 | 4GiB |", "GB"},
		{"| 2023-02-29 | 1,24MiB |", ""},
		{"| 2024-02-29T25:00 | 2MB free |", ""},
		{"| [2024-02-29](./date) | `512B` |", ""},
	}
	var rows []string
	for _, tt := range tests {
		rows = append(rows, tt.row)
	}
	app := setupPrivateAppWithDoc(t, header+strings.Join(rows, "\n"))
	for i, tt := range tests {
		t.Run(tt.row, func(t *testing.T) {
			cells := app.tab().markdownTableCells(i+3, nil, nil)
			if len(cells) != 2 {
				t.Fatalf("%s: got %q", tt.row, cells)
			}
			want := tt.unit != ""
			date, clock, timestamp := strings.Cut(ansi.Strip(cells[0]), "T")
			if hasForeground(cells[0], textColors.cyan, date) != want {
				t.Errorf("date highlight: got %q, want highlighted = %v", cells[0], want)
			}
			if want && timestamp {
				zone := strings.IndexAny(clock, "Z+-")
				if !hasForeground(cells[0], measurementAccentStyle.GetForeground(), "T") ||
					zone >= 0 && !hasForeground(cells[0], measurementAccentStyle.GetForeground(), clock[zone:]) {
					t.Errorf("missing timestamp accent: %q", cells[0])
				}
			}
			for _, unit := range byteUnits {
				if hasForeground(cells[1], unitColors[unit], ansi.Strip(cells[1])) != (want && unit == tt.unit) {
					t.Errorf("unexpected %s shade result for %q", unit, cells[1])
				}
			}
		})
	}
	cells := app.tab().markdownTableCells(1, nil, nil)
	if len(cells) != 2 || hasForeground(cells[0], textColors.cyan, "2024-02-29") {
		t.Fatalf("header was highlighted as data: %q", cells)
	}
	for _, unit := range byteUnits {
		if hasForeground(cells[1], unitColors[unit], "512B") {
			t.Errorf("header received %s shade: %q", unit, cells[1])
		}
	}
}

func TestWrapTableCells(t *testing.T) {
	t.Parallel()
	const uri = "https://example.org/path"
	cells := []string{linkedText(uri, "long linked label"), "日本語 é and text"}
	widths := []int{6, 8}
	columns := wrapTableCells(cells, widths, nil)
	if tableRowHeight(columns) < 2 {
		t.Fatal("cells did not wrap")
	}
	for row := range tableRowHeight(columns) {
		rendered := formatTableRow(tableRowCells(columns, row), widths, false)
		if got := lipgloss.Width(rendered); got != 21 {
			t.Fatalf("row %d width = %d, want 21: %q", row, got, rendered)
		}
		plain := ansi.Strip(rendered)
		if strings.Count(plain, "│") != 3 {
			t.Fatalf("row %d lost table borders: %q", row, rendered)
		}
		// Each cell marks its own wraps right after its text, whether or not
		// it holds a link.
		for i, cell := range strings.Split(strings.Trim(plain, "│"), "│") {
			continued, continues := row > 0 && row < len(columns[i]), row+1 < len(columns[i])
			text := strings.TrimRight(cell, " ")
			// The marker follows the text, after the space the wrap consumed
			// when the column has room for it.  A full row passes the space
			// to the next one.
			if want := []string{" long ↩ ", "↪linked↩", "↪ label "}; i == 0 && row < len(want) && cell != want[row] {
				t.Fatalf("row %d = %q, want %q", row, cell, want[row])
			}
			if strings.HasPrefix(cell, "↪") != continued || strings.HasSuffix(text, "↩") != continues {
				t.Fatalf("row %d cell %d wrap markers: %q", row, i, cell)
			}
		}
	}
	for _, fragment := range columns[0] {
		if !strings.Contains(fragment.text, ansi.SetHyperlink(uri)) {
			t.Fatalf("wrapped link lost destination: %q", fragment.text)
		}
	}
	// "linked" fills the column, so its space moves to the next row.
	if len(columns[0]) != 3 || columns[0][2].offset != len("long linked") {
		t.Fatalf("carried space lost its source position: %+v", columns[0])
	}
}

func TestWrapTableCellAtHyphenKeepsColumnsAligned(t *testing.T) {
	t.Parallel()
	const label = "aaaaaaaa - next item"
	const uri = "https://example.org/path"
	widths := []int{8, 4}
	columns := wrapTableCells([]string{linkedText(uri, label), "date"}, widths, nil)
	for i, fragment := range columns[0] {
		row := formatTableRow(tableRowCells(columns, i), widths, false)
		if got := ansi.StringWidth(row); got != 19 {
			t.Fatalf("row %d width = %d, want 19: %q", i, got, ansi.Strip(row))
		}
		plain := ansi.Strip(fragment.text)
		if label[fragment.offset:fragment.offset+len(plain)] != plain || !strings.Contains(fragment.text, ansi.SetHyperlink(uri)) {
			t.Fatalf("wrapped fragment lost its source position or link: %+v", fragment)
		}
	}
}

func TestTableCodePaddingWrap(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Terminal |\n| --- |\n| `xdg-terminal`, `ghostty-window`, `iterm-window` |")
	cells := app.tab().markdownTableCells(3, nil, nil)
	columns := wrapTableCells(cells, []int{40}, &app.tab().markdown.after.lines[2])
	if got := ansi.Strip(columns[0][1].text); got != "▍iterm-window▋" {
		t.Fatalf("continuation = %q, want code padding to stay with its text", got)
	}
	for _, fragment := range columns[0] {
		plain := ansi.Strip(fragment.text)
		cell := ansi.Strip(cells[0])
		if got := cell[fragment.offset : fragment.offset+len(plain)]; got != plain {
			t.Fatalf("fragment = %q, source at offset %d = %q", plain, fragment.offset, got)
		}
	}
}

func TestTableWrapCommandWithSpaces(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| File | Command |\n| --- | --- |\n| A | Run `ls -a` now |")
	cells := app.tab().markdownTableCells(3, nil, nil)
	columns := wrapTableCells(cells, []int{4, 7}, &app.tab().markdown.after.lines[2])
	command := columns[1]
	if len(command) != 3 || ansi.Strip(command[1].text) != "▍ls -a▋" || command[1].offset != len("Run ") {
		t.Errorf("wrapped command = %+v", command)
	}
}

func TestMarkdownTableHTMLBreaks(t *testing.T) {
	t.Parallel()
	const link = "[Beta](https://example.org)"
	const row = "| Alpha<br><br>" + link + " | Gamma |"
	app := setupPrivateAppWithDoc(t, "| Left | Right |\n| --- | --- |\n"+row)
	app.width, app.height = 110, 30
	app.recalculateLayout()
	app.rebuildContent()
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	firstRow := app.contentLayout.lineRanges[3].start
	for i, tt := range []struct {
		text, neighbor string
	}{{"Alpha", "Gamma"}, {"", ""}, {"Beta ↗", ""}} {
		plain := ansi.Strip(rows[firstRow+i])
		_, right, ok := strings.Cut(plain, "│")
		if !ok {
			t.Fatalf("row %d has no cell borders: %q", i, plain)
		}
		cell, neighbor, ok := strings.Cut(right, "│")
		neighbor, _, _ = strings.Cut(neighbor, "│")
		if !ok || strings.TrimSpace(cell) != tt.text || strings.TrimSpace(neighbor) != tt.neighbor {
			t.Fatalf("row %d = %q, want cells %q and %q", i, plain, tt.text, tt.neighbor)
		}
	}
	if !strings.Contains(rows[firstRow+2], ansi.SetHyperlink("https://example.org")) {
		t.Fatal("link after the break lost its destination")
	}
	var first, last contentTextSpan
	for _, span := range app.contentLayout.textSpans {
		if strings.Contains(span.text, "Alpha") {
			first = span
		}
		if strings.Contains(span.text, "Beta") {
			last = span
		}
	}
	left, top, _, _ := app.contentBounds()
	app = pressMouse(app, left+first.left+ansi.StringWidth(first.text[:strings.Index(first.text, "Alpha")]), top+first.row)
	app = releaseMouse(app, left+last.left+ansi.StringWidth(last.text[:strings.Index(last.text, "Beta")])+len("Beta"), top+last.row)
	if got := app.selectedText(); got != "Alpha<br><br>"+link {
		t.Fatalf("copied source = %q", got)
	}
}

func TestWrappedMarkdownTableSelection(t *testing.T) {
	t.Parallel()
	const label = "first one two three four five six seven eight nine last"
	const link = "[" + label + "](https://example.org/path)"
	const note = "**alpha bravo charlie delta echo foxtrot golf hotel omega**"
	const code = "``startCode one two three 日本語 é ` four five six seven eight nine endCode``"
	const content = "| Link | Notes | Code |\n| --- | --- | --- |\n| " + link + " | " + note + " | " + code + " |"
	app := setupPrivateAppWithDoc(t, content)
	app.width, app.height, app.viewMode = 145, 40, true
	app.recalculateLayout()
	app.rebuildContent()
	for _, selection := range []string{"link", "note", "code", "whole"} {
		t.Run(selection, func(t *testing.T) {
			t.Cleanup(app.clearTextSelection)
			spans := app.contentLayout.textSpans
			first, last := spans[0], spans[len(spans)-1]
			start, end, want := 0, len(last.text), content
			if selection != "whole" {
				a, b := "first", "last"
				want = link
				if selection == "note" {
					a, b, want = "alpha", "omega", note
				} else if selection == "code" {
					a, b, want = "startCode", "endCode", code
				}
				for _, span := range spans {
					if at := strings.Index(span.text, a); at >= 0 {
						first, start = span, at
					}
					if at := strings.Index(span.text, b); at >= 0 {
						last, end = span, at+len(b)
					}
				}
				if first.row == last.row {
					t.Fatal("test selection did not cross wrapped cell rows")
				}
			}
			left, top, _, _ := app.contentBounds()
			app = pressMouse(app, left+first.left+ansi.StringWidth(first.text[:start]), top+first.row)
			app = releaseMouse(app, left+last.left+ansi.StringWidth(last.text[:end]), top+last.row)
			if got := app.selectedText(); got != want {
				t.Fatalf("copied = %q, want %q", got, want)
			}
		})
	}
}

func TestWrappedTableSelectionStaysInsideCell(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "| Date | Details |\n| --- | --- |\n| Today | First Second Third |\n")
	app.width, app.height = 100, 30
	app.hideLineNumbers = true
	app.tab().setTableWidths(app.tab().tableWidthKey(1), []int{5, 7})
	app.recalculateLayout()
	app.rebuildContent()
	var first, last contentTextSpan
	for _, span := range app.contentLayout.textSpans {
		if strings.Contains(span.text, "First") {
			first = span
		}
		if strings.Contains(span.text, "Third") {
			last = span
		}
	}
	left, top, _, _ := app.contentBounds()
	app = pressMouse(app, left+first.left+2, top+first.row)
	app = moveMouse(app, left+last.left+4, top+last.row)
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	for row := first.row + 1; row <= last.row; row++ {
		runes, styles := renderedCells(rows[row])
		if runes[first.left] != '│' {
			t.Fatalf("missing left border: %q", rows[row])
		}
		for _, style := range styles[:first.left+1] {
			if sameColor(style.Bg, textSelectionBg.GetBackground()) {
				t.Errorf("selection reached the left border or beyond: %q", rows[row])
				break
			}
		}
		if !sameColor(styles[first.left+2].Bg, textSelectionBg.GetBackground()) {
			t.Errorf("missing selected cell content: %q", rows[row])
		}
	}
	app = releaseMouse(app, left+last.left+4, top+last.row)
	if got := app.selectedText(); got != "First Second Th" {
		t.Fatalf("selected %q", got)
	}
}

func TestMarkdownTableKeepsColumnsWhenResized(t *testing.T) {
	t.Parallel()
	content := "| PR | Notes |\n| --- | --- |\n| [日本語 é long label](https://example.org) | " + strings.Repeat("words ", 20) + " |\n"
	for _, width := range []int{80, 110} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, content)
			app.width, app.height = width, 40
			app.recalculateLayout()
			app.rebuildContent()
			rows := strings.Split(app.contentViewport.GetContent(), "\n")
			count, rowWidth := 0, 0
			for i, target := range app.contentLayout.rows {
				if target.line != 3 {
					continue
				}
				plain := ansi.Strip(rows[i])
				if !strings.Contains(plain, "│") {
					t.Fatalf("table borders missing: %q", plain)
				}
				w := ansi.StringWidth(rows[i])
				if count > 0 && w != rowWidth || w > app.contentViewport.Width() {
					t.Fatalf("row width = %d, previous = %d, viewport = %d", w, rowWidth, app.contentViewport.Width())
				}
				count++
				rowWidth = w
			}
			if count < 2 {
				t.Fatal("table did not wrap")
			}
		})
	}
}
