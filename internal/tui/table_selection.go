package tui

import (
	"html"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/clipboard"
)

// The anchor is in displayed row order, which may differ from source order.
// Store the source lines as well so resizing a wrapped row does not move it.
type tableCellSelection struct {
	rows                 []int
	indices              map[int]int
	anchorRow, anchorCol int
	marking              bool
}

func displayedTableRows(layout *renderedContentLayout, block *horizontalBlockViewport) []int {
	var rows []int
	for _, target := range layout.rows {
		if target.annotation || target.side != "" || target.line < block.startLine || target.line > block.endLine || target.line == block.startLine+1 {
			continue
		}
		if len(rows) == 0 || rows[len(rows)-1] != target.line {
			rows = append(rows, target.line)
		}
	}
	return rows
}

func (m *AppModel) startTableCellSelection() {
	resize := m.tableResize
	_, block := m.resizingTable()
	if block == nil {
		return
	}
	_, layout := m.tableResizeView(resize.area)
	rows := displayedTableRows(layout, block)
	anchor := slices.Index(rows, resize.line)
	if anchor < 0 {
		return
	}
	indices := make(map[int]int, len(rows))
	for i, line := range rows {
		indices[line] = i
	}
	resize.selection = &tableCellSelection{rows: rows, indices: indices, anchorRow: anchor, anchorCol: resize.column}
}

func (resize *tableResize) selectedTableRows() []int {
	selection := resize.selection
	if selection == nil {
		return nil
	}
	row, ok := selection.indices[resize.line]
	if !ok {
		return nil
	}
	return selection.rows[min(row, selection.anchorRow) : max(row, selection.anchorRow)+1]
}

func (m *AppModel) moveTableCellColumn(step int) {
	resize := m.tableResize
	_, block := m.resizingTable()
	if block != nil {
		resize.column = max(0, min(resize.column+step, len(block.tableWidths)-1))
		m.focusTableCell()
	}
}

func (m *AppModel) tableMouseBounds(area tableResizeArea) (left, top, right, bottom int) {
	if area == tableStory {
		left, top, right, bottom = m.commentBounds()
		left += paneHorizontalPadding
		return
	}
	return m.contentBounds()
}

// Locate the nearest cell in the table, including padding and space past its
// right edge. All fragments of a wrapped cell share a source line and column.
func tableMouseCell(layout *renderedContentLayout, block *horizontalBlockViewport, x, row int) (textPoint, bool) {
	position := x - block.left + block.window.offset
	column := len(block.tableWidths) - 1
	divider := 0
	for i, width := range block.tableWidths {
		divider += width + 3
		if position < divider {
			column = i
			break
		}
	}
	best, distance := -1, int(^uint(0)>>1)
	for i, span := range layout.textSpans {
		if span.tableCell != column+1 || span.ref.side != "" || span.ref.line < block.startLine || span.ref.line > block.endLine {
			continue
		}
		d := max(row-span.row, span.row-row)
		if d < distance {
			best, distance = i, d
			if d == 0 {
				break
			}
		}
	}
	if best < 0 {
		return textPoint{}, false
	}
	span := layout.textSpans[best]
	return textPoint{span: best, offset: textColumnOffset(span.text, x-span.left)}, true
}

func (m *AppModel) dragTableSelection(mouse tea.Mouse, motion bool) {
	resize := m.tableResize
	view := m.tablePane(resize.area)
	_, block := m.resizingTable()
	if view == nil || block == nil {
		return
	}
	left, top, _, bottom := m.tableMouseBounds(resize.area)
	if motion && mouse.Y <= top {
		view.contentViewport.ScrollUp(1)
	} else if motion && mouse.Y >= bottom-1 {
		view.contentViewport.ScrollDown(1)
	}
	x, row := mouse.X-left, min(max(mouse.Y, top), bottom-1)-top+view.contentViewport.YOffset()
	if resize.textDrag {
		if view.textSelection.active {
			view.extendTextSelection(x, row)
			view.textSelection.dragging = motion
			if view.caretMode {
				ref := view.textSelection.spans[view.textSelection.cursor.span].ref
				view.tab().cursorLine, view.tab().cursorSide = ref.line, ref.side
			}
		}
		return
	}
	point, ok := tableMouseCell(&view.contentLayout, block, x, row)
	if !ok {
		return
	}
	span := view.contentLayout.textSpans[point.span]
	moved := resize.line != span.ref.line || resize.column != span.tableCell-1
	started := resize.selection == nil && (motion || moved)
	if started {
		if view.caretMode {
			view.toggleCaretMode()
		}
		m.startTableCellSelection()
	}
	if moved || started {
		resize.line, resize.column = span.ref.line, span.tableCell-1
		m.focusTableCell()
	}
}

func (m *AppModel) paintTableSelection(tab *FileTab, table *tableBlock, line int, row string) string {
	resize, ok := m.tableModeColumn(tab, table)
	if !ok || resize.selection == nil {
		return row
	}
	selection := resize.selection
	index, ok := selection.indices[line]
	end, hasEnd := selection.indices[resize.line]
	if !ok || !hasEnd || index < min(selection.anchorRow, end) || index > max(selection.anchorRow, end) {
		return row
	}
	first, last := min(selection.anchorCol, resize.column), max(selection.anchorCol, resize.column)
	left, right := 1, table.viewport.columnDivider(last)
	if first > 0 {
		left = table.viewport.columnDivider(first-1) + 1
	}
	selected := paintInlineColors(textSelectionBg, ansi.Cut(row, left, right), inlineColorOptions{override: true, adjustContrast: true})
	return ansi.Cut(row, 0, left) + selected + ansi.Cut(row, right, ansi.StringWidth(row))
}

// Include the original column headers in Markdown even when only data rows
// are selected. The HTML table contains exactly the selected cells.
func tableSelectionText(tab *FileTab, rows []int, first, last, header int) (string, string) {
	var markdown, rich strings.Builder
	headerSelected := slices.Contains(rows, header)
	if !headerSelected {
		rows = slices.Concat([]int{header}, rows)
	}
	rich.WriteString("<table>")
	for index, line := range rows {
		parsed := tab.markdownParsedLine(line, false)
		if parsed == nil {
			continue
		}
		markdown.WriteString("|")
		var richRow strings.Builder
		richRow.WriteString("<tr>")
		tag := "td"
		if line == header {
			tag = "th"
		}
		for col := first; col <= last; col++ {
			raw := ""
			var plain strings.Builder
			if col < len(parsed.cells) {
				cell := parsed.cells[col]
				raw = parsed.source[cell[0]:cell[1]]
				for _, token := range parsed.tableCellTokens(cell) {
					if token.decoration == noDecoration && token.style&markdownCodePadding == 0 {
						plain.WriteString(token.displayText())
					}
				}
			}
			markdown.WriteString(" " + raw + " |")
			richRow.WriteString("<" + tag + ">" + strings.ReplaceAll(html.EscapeString(plain.String()), "\n", "<br>") + "</" + tag + ">")
		}
		markdown.WriteByte('\n')
		if line != header || headerSelected {
			richRow.WriteString("</tr>")
			rich.WriteString(richRow.String())
		}
		if index == 0 {
			markdown.WriteString("|" + strings.Repeat(" --- |", last-first+1) + "\n")
		}
	}
	rich.WriteString("</table>")
	return strings.TrimSuffix(markdown.String(), "\n"), rich.String()
}

func (m *AppModel) copyTableSelection() tea.Cmd {
	resize := m.tableResize
	tab, block := m.resizingTable()
	rows := resize.selectedTableRows()
	if block == nil || len(rows) == 0 {
		return nil
	}
	first, last := min(resize.selection.anchorCol, resize.column), max(resize.selection.anchorCol, resize.column)
	markdown, rich := tableSelectionText(tab, rows, first, last, block.startLine)
	if m.copyFeedbackEnabled() {
		m.flashTableSelection(rows, first, last)
	}
	resize.selection = nil
	m.reflowTableResize(resize.area)
	fallback := m.copyText(markdown)
	copy := func() tea.Msg {
		if clipboard.WriteRichText(markdown, rich) {
			return nil
		}
		return fallback()
	}
	return tea.Batch(copy, m.setFooterNotice("Copied table", false))
}

func (m *AppModel) flashTableSelection(rows []int, first, last int) {
	resize := m.tableResize
	view := m.tablePane(resize.area)
	if view == nil {
		return
	}
	left, top, right, bottom := m.tableMouseBounds(resize.area)
	offset := view.contentViewport.YOffset()
	var rects []mouseRect
	for _, span := range view.contentLayout.textSpans {
		if span.row < offset || span.row >= offset+bottom-top || span.tableCell < first+1 || span.tableCell > last+1 || !slices.Contains(rows, span.ref.line) {
			continue
		}
		x, end := max(span.left+1, span.clipLeft), min(span.right, span.clipRight)
		if strings.HasSuffix(span.text, "│") {
			end = min(end, span.right-1)
		}
		if x < end {
			y := top + span.row - offset
			rects = append(rects, mouseRect{left: left + x, right: min(right, left+end), top: y, bottom: y + 1})
		}
	}
	screen, _ := m.renderReviewScreen()
	m.flashCopiedRegions(screen, rects)
}
