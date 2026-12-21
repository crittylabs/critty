package tui

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

const (
	minTableCellWidth          = 2 // Leave room for wide characters.
	scrollableTableColumnLimit = 40
)

// tableBlock represents a contiguous range of markdown table lines.
type tableBlock struct {
	startLine int
	endLine   int
	colWidths []int
	viewport  horizontalBlockViewport
	// ruledUntil is the last displayed row when lines separate the rows,
	// and zero otherwise.  The line goes below every body row before it.
	ruledUntil int
}

func detectTableBlocks(lines []markdownLine) []tableBlock {
	var blocks []tableBlock
	var current *tableBlock
	for i := range lines {
		line := &lines[i]
		if len(line.cells) == 0 && !line.tableSep {
			current = nil
			continue
		}
		if current == nil {
			blocks = append(blocks, tableBlock{startLine: i + 1})
			current = &blocks[len(blocks)-1]
		}
		current.endLine = i + 1
		for col, cell := range line.renderTableCells(nil, lipgloss.Style{}, lipgloss.Style{}, nil) {
			width := lipgloss.Width(cell)
			if col == len(current.colWidths) {
				current.colWidths = append(current.colWidths, width)
			} else {
				current.colWidths[col] = max(current.colWidths[col], width)
			}
		}
	}
	return blocks
}

func formatTableRow(cells []tableRowCell, colWidths []int, isHeader bool) string {
	return formatTableRowWithMarker(cells, colWidths, isHeader, -1, "", -1)
}

// formatHeaderRow marks the sorted column, if any, and the column focused in
// table mode, or -1.
func formatHeaderRow(cells []tableRowCell, widths []int, sort *tableSort, symbols icons.Set, focus int) string {
	if sort == nil {
		return formatTableRowWithMarker(cells, widths, true, -1, "", focus)
	}
	marker := symbols.Glyph(icons.SortAscending, "↑")
	if sort.descending {
		marker = symbols.Glyph(icons.SortDescending, "↓")
	}
	return formatTableRowWithMarker(cells, widths, true, sort.column, marker, focus)
}

func formatTableRowWithMarker(cells []tableRowCell, colWidths []int, isHeader bool, column int, marker string, focus int) string {
	pipe := mdTablePipe.Render("│")

	style := mdTableCellStyle
	if isHeader {
		style = mdTableHeaderStyle
	}
	var row strings.Builder
	row.WriteString(pipe)
	for i, width := range colWidths {
		var cell tableRowCell
		if i < len(cells) {
			cell = cells[i]
		}
		// Cells have already been wrapped to this column's width.
		// A wrapped cell shows ↩ right after its text and ↪ before the rest,
		// as wrapped source lines do.  The padding columns keep room for both.
		lead, text, end := " ", cell.text, " "
		if cell.continued {
			lead = endOfFileStyle.Render("↪")
		}
		if i == column {
			end = marker
		}
		fill := width + ansi.StringWidth(end) - ansi.StringWidth(text)
		if cell.continues && (fill > 1 || i != column) {
			text += endOfFileStyle.Render("↩")
			fill--
			if fill == 0 {
				end = ""
			}
		}
		padding := max(0, fill-ansi.StringWidth(end))
		cellText := style.Render(lead + text + strings.Repeat(" ", padding) + end)
		if i == focus {
			cellText = fillMarkdownCursor(cellText, width+2)
		}
		row.WriteString(cellText)
		row.WriteString(pipe)
	}
	return row.String()
}

func formatTableSep(colWidths []int) string {
	pipe := mdTablePipe.Render("│")
	var parts []string
	for _, w := range colWidths {
		parts = append(parts, mdTableSepStyle.Render(strings.Repeat("─", w+2)))
	}
	return pipe + strings.Join(parts, mdTablePipe.Render("┼")) + pipe
}

// fitColumns shares the available space among long columns after short ones
// take their natural widths. Scrollable tables may overflow at the given limit.
func (table *tableBlock) fitColumns(width, minLimit int) int {
	remaining := width - 1 - 3*len(table.colWidths)
	sorted := slices.Clone(table.colWidths)
	slices.Sort(sorted)
	limit, extra := minLimit, 0
	for i, natural := range sorted {
		count := len(sorted) - i
		limit = max(minLimit, remaining/count)
		if natural > limit {
			extra = max(0, remaining-limit*count)
			break
		}
		remaining -= max(minTableCellWidth, natural)
	}
	total := 1
	for i, natural := range table.colWidths {
		cell := max(minTableCellWidth, min(natural, limit))
		if natural > limit && extra > 0 {
			cell++
			extra--
		}
		table.colWidths[i] = cell
		total += cell + 3
	}
	return total
}

func wrappedMarkdownTables(source *markdownSource, width int, inset func(int) int) map[int]*tableBlock {
	if source == nil {
		return nil
	}
	tables := detectTableBlocks(source.lines)
	if len(tables) == 0 {
		return nil
	}
	rows := make(map[int]*tableBlock)
	for i := range tables {
		table := &tables[i]
		tableWidth := width
		if inset != nil {
			tableWidth -= 2 * inset(table.startLine)
		}
		// The regular comment renderer keeps multi-row previews intact.
		if slices.ContainsFunc(source.lines[table.startLine-1:table.endLine], func(line markdownLine) bool {
			return line.previewTokens != nil || line.previewHidden
		}) {
			continue
		}
		if tableWidth < 1+(3+minTableCellWidth)*len(table.colWidths) {
			continue
		}
		table.fitColumns(tableWidth, minTableCellWidth)
		for line := table.startLine; line <= table.endLine; line++ {
			rows[line] = table
		}
	}
	return rows
}

func commentTableRows(line *markdownLine, widths []int, header bool, style lipgloss.Style, links []linkSpan) []string {
	if line.tableSep {
		return []string{formatTableSep(widths)}
	}
	cells := line.renderTableCells(nil, style, style, links)
	columns := wrapTableCells(cells, widths, line)
	rows := make([]string, tableRowHeight(columns))
	for row := range rows {
		rows[row] = formatTableRow(tableRowCells(columns, row), widths, header)
	}
	return rows
}

type tableCellFragment struct {
	text   string
	offset int
	// wrapped marks a fragment that continues the previous one's line.
	wrapped bool
}

// tableRowCell is one cell's text on a display row of a wrapped table row.
type tableRowCell struct {
	text                 string
	continued, continues bool
}

func wrapTableCells(cells []string, widths []int, line *markdownLine) [][]tableCellFragment {
	columns := make([][]tableCellFragment, len(widths))
	spans := line.inlineCodeSpans()
	for i, width := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		var layout proseLayout
		if len(spans) > 0 && i < len(line.cells) {
			layout.offset = line.displayOffset(line.cells[i][0])
			end := layout.offset + len(ansi.Strip(cell))
			for _, span := range spans {
				if span.start >= layout.offset && span.end <= end {
					layout.spans = append(layout.spans, span)
				}
			}
		}
		plainOffset := 0
		for styledLine := range strings.SplitSeq(cell, "\n") {
			plain := ansi.Strip(styledLine)
			offset := 0
			// Cells wrap as lines of prose do, spaces at the wrap included.
			for n, fragment := range layout.rows(styledLine, width) {
				fragment = ansi.Strip(fragment)
				if start := strings.Index(plain[offset:], fragment); start >= 0 {
					offset += start
				}
				start := ansi.StringWidth(plain[:offset])
				row := ansi.Cut(styledLine, start, start+ansi.StringWidth(fragment))
				columns[i] = append(columns[i], tableCellFragment{row, plainOffset + offset, n > 0})
				offset += len(fragment)
			}
			plainOffset += len(plain) + 1
			layout.offset += len(plain) + 1
		}
	}
	return columns
}

func tableRowHeight(columns [][]tableCellFragment) int {
	height := 1
	for _, column := range columns {
		height = max(height, len(column))
	}
	return height
}

func tableRowCells(columns [][]tableCellFragment, row int) []tableRowCell {
	cells := make([]tableRowCell, len(columns))
	for i, column := range columns {
		if row < len(column) {
			cells[i] = tableRowCell{
				text:      column[row].text,
				continued: column[row].wrapped,
				continues: row+1 < len(column) && column[row+1].wrapped,
			}
		}
	}
	return cells
}

func (m *AppModel) highlightTableCells(source *markdownSource, ref lineRef, cells []string) {
	s := &m.isearch
	if !s.active || s.re == nil {
		return
	}
	line := &source.lines[ref.line-1]
	highlights := s.markdownSearchHighlights(source)[ref.line]
	for i, cell := range cells {
		offset := line.displayOffset(line.cells[i][0])
		length := len(ansi.Strip(cell))
		var spans []isearchHighlight
		for _, h := range highlights {
			start, end := max(0, h.start-offset), min(length, h.end-offset)
			if start < end {
				current := s.found && s.match.tab == m.activeTab && s.match.ref == ref && s.match.ordinal == h.ordinal
				spans = append(spans, isearchHighlight{start, end, current})
			}
		}
		cells[i], _ = highlightISearchSpans(cell, spans)
	}
}

// Keep spans in source order even though wrapped cells share display rows.
func (l *renderedContentLayout) addTableSpans(firstRow, diffColumn int, columns [][]tableCellFragment, widths []int, line *markdownLine, target contentMouseTarget, viewport horizontalBlockViewport) {
	source := ansi.Strip(line.render(nil, diffCommonTextBg, diffAddedTextBg, nil))
	left := viewport.left - viewport.window.offset
	for i, column := range columns {
		start, end := len(source), len(source)
		if i < len(line.cells) {
			start = line.displayOffset(line.cells[i][0])
			end = line.displayOffset(line.cells[i][1])
		}
		for row := range tableRowHeight(columns) {
			offset, text := end, ""
			if row < len(column) {
				text = ansi.Strip(column[row].text)
				offset = start + column[row].offset
			}
			if row == 0 && i < len(line.cells) {
				offset = 0
				if i > 0 {
					offset = line.displayOffset(line.cells[i-1][1])
				}
			}
			textWidth := ansi.StringWidth(text)
			text = "│ " + text + strings.Repeat(" ", max(0, widths[i]-textWidth)) + " "
			if i == len(columns)-1 {
				text += "│"
			}
			l.textSpans = append(l.textSpans, contentTextSpan{
				row: firstRow + row, left: left, right: left + ansi.StringWidth(text), column: diffColumn,
				clipLeft: viewport.left, clipRight: viewport.left + viewport.window.width,
				ref: lineRef{line: target.line, side: target.side}, text: text,
				offset: offset, source: line.source, tableSource: source, literal: true, mapped: true,
				tableContinuation: row > 0,
				tableCell:         i + 1,
				tableTextWidth:    textWidth,
			})
		}
		left += widths[i] + 3
	}
}

var tableISOTime = regexp.MustCompile(`^T([01][0-9]|2[0-3]):[0-5][0-9](:[0-5][0-9]([.,][0-9]+)?)?(Z|[+-]([01][0-9]|2[0-3]):?[0-5][0-9])?$`)

func (cell *markdownLine) tableValueStyle(span [2]int, base lipgloss.Style) lipgloss.Style {
	raw := cell.source[span[0]:span[1]]
	value := strings.TrimSpace(raw)
	if value == "" || !strings.ContainsRune("0123456789+-.", rune(value[0])) {
		return base
	}
	if match := tableQuantity.FindStringSubmatch(value); match != nil && match[3] == "" {
		if shade := unitColors[match[2]]; shade != nil {
			return base.Foreground(shade)
		}
	}
	const dateLen = len(time.DateOnly)
	if len(value) < dateLen || len(value) > dateLen && !tableISOTime.MatchString(value[dateLen:]) {
		return base
	}
	if _, err := time.Parse(time.DateOnly, value[:dateLen]); err != nil {
		return base
	}
	if len(value) > dateLen {
		start := span[0] + strings.Index(raw, value)
		cell.tokens = cell.tokens[:0]
		add := func(from, to int, style markdownStyle) {
			if from < to {
				cell.tokens = append(cell.tokens, markdownToken{start: start + from, end: start + to, text: value[from:to], style: style})
			}
		}
		end := len(value)
		if zone := strings.IndexAny(value[dateLen:], "Z+-"); zone >= 0 {
			end = dateLen + zone
		}
		add(0, dateLen, 0)
		add(dateLen, dateLen+1, markdownTimeMarker)
		add(dateLen+1, end, 0)
		add(end, len(value), markdownTimeMarker)
	}
	return base.Foreground(textColors.cyan)
}

func (parsed *markdownLine) tableCellTokens(span [2]int) []markdownToken {
	var tokens []markdownToken
	for _, token := range parsed.displayTokens() {
		if token.decoration != noDecoration && token.start >= span[0] && token.start <= span[1] {
			tokens = append(tokens, token)
			continue
		}
		from, to := max(span[0], token.start), min(span[1], token.end)
		if from >= to {
			continue
		}
		part := token
		if len(token.text) == token.end-token.start {
			part.text = token.text[from-token.start : to-token.start]
		}
		part.start, part.end = from, to
		tokens = append(tokens, part)
	}
	return tokens
}

func (parsed *markdownLine) renderTableCells(inline []gitpkg.InlineSegment, base, changed lipgloss.Style, links []linkSpan) []string {
	var cells []string
	for _, span := range parsed.cells {
		cell := markdownLine{literal: true, source: parsed.source, changedLinks: parsed.changedLinks, tokens: parsed.tableCellTokens(span)}
		for _, token := range cell.tokens {
			if token.style&markdownRendered != 0 {
				cell.previewTokens = cell.tokens
				break
			}
		}
		style := base
		if !parsed.tableHeader {
			style = cell.tableValueStyle(span, base)
		}
		cells = append(cells, cell.render(inline, style, changed, links))
	}
	return cells
}
