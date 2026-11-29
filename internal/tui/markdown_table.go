package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v2/internal/git"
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

func formatTableRow(cells []string, colWidths []int, isHeader bool) string {
	pipe := mdTablePipe.Render("│")

	style := mdTableCellStyle
	if isHeader {
		style = mdTableHeaderStyle
	}
	var row strings.Builder
	row.WriteString(pipe)
	for i, width := range colWidths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		// Cells have already been wrapped to this column's width.
		padding := max(0, width-ansi.StringWidth(cell))
		row.WriteString(style.Render(" " + cell + strings.Repeat(" ", padding+1)))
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

func wrappedMarkdownTables(source *markdownSource, width int) map[int]*tableBlock {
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
		// The regular comment renderer keeps multi-row previews intact.
		if slices.ContainsFunc(source.lines[table.startLine-1:table.endLine], func(line markdownLine) bool {
			return line.previewTokens != nil || line.previewHidden
		}) {
			continue
		}
		if width < 1+(3+minTableCellWidth)*len(table.colWidths) {
			continue
		}
		table.fitColumns(width, minTableCellWidth)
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
}

func wrapTableCells(cells []string, widths []int, line *markdownLine) [][]tableCellFragment {
	columns := make([][]tableCellFragment, len(widths))
	for i, width := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		plain := ansi.Strip(cell)
		wrapText := plain
		if line != nil && i < len(line.cells) {
			wrapText = line.tableCellWrapText(i, plain)
		}
		plainOffset := 0
		for styledLine := range strings.SplitSeq(cell, "\n") {
			var wrapLine string
			wrapLine, wrapText, _ = strings.Cut(wrapText, "\n")
			plainLine := ansi.Strip(styledLine)
			offset := 0
			for _, fragment := range strings.Split(lipgloss.Wrap(wrapLine, width, ""), "\n") {
				if start := strings.Index(wrapLine[offset:], fragment); start >= 0 {
					offset += start
				}
				start := ansi.StringWidth(wrapLine[:offset])
				row := ansi.Cut(styledLine, start, start+ansi.StringWidth(fragment))
				columns[i] = append(columns[i], tableCellFragment{row, plainOffset + len(ansi.Truncate(plainLine, start, ""))})
				offset += len(fragment)
			}
			plainOffset += len(plainLine) + 1
		}
	}
	return columns
}

// Keep synthetic code padding attached while wrapping, then cut the original
// styled cell so text, hyperlinks, and source offsets stay unchanged.
func (line *markdownLine) tableCellWrapText(column int, plain string) string {
	base := 0
	end := line.cells[column][1]
	var b strings.Builder
	start := 0
	for _, token := range line.displayTokens() {
		if token.start < line.cells[column][0] || token.end > end || token.style&markdownCodePadding == 0 {
			continue
		}
		if start == 0 {
			base = line.displayOffset(line.cells[column][0])
		}
		offset := line.displayOffset(token.start) - base
		b.WriteString(plain[start:offset])
		b.WriteRune('\u00a0')
		start = offset + 1
	}
	if start == 0 {
		return plain
	}
	b.WriteString(plain[start:])
	return b.String()
}

func tableRowHeight(columns [][]tableCellFragment) int {
	height := 1
	for _, column := range columns {
		height = max(height, len(column))
	}
	return height
}

func tableRowCells(columns [][]tableCellFragment, row int) []string {
	cells := make([]string, len(columns))
	for i, column := range columns {
		if row < len(column) {
			cells[i] = column[row].text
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

func (line *markdownLine) displayOffset(sourceOffset int) int {
	offset := 0
	for i, token := range line.displayTokens() {
		if token.decoration != noDecoration {
			if token.start < sourceOffset || token.start == sourceOffset && token.decoration == openingDecoration {
				offset += len(line.displayTokenText(i))
			}
			continue
		}
		if token.start >= sourceOffset {
			break
		}
		if token.end <= sourceOffset {
			offset += len(line.displayTokenText(i))
		} else if len(token.text) == token.end-token.start {
			offset += len(displaySourceText(token.text[:sourceOffset-token.start]))
		}
	}
	return offset
}

// Keep spans in source order even though wrapped cells share display rows.
func (l *renderedContentLayout) addTableSpans(firstRow, diffColumn int, columns [][]tableCellFragment, widths []int, line *markdownLine, target contentMouseTarget, viewport horizontalBlockViewport) {
	source := ansi.Strip(line.render(nil, diffCommonTextBg, diffAddedTextBg, nil))
	left := viewport.left - viewport.window.offset
	for i, column := range columns {
		if i >= len(line.cells) {
			break
		}
		start := line.displayOffset(line.cells[i][0])
		end := line.displayOffset(line.cells[i][1])
		for row := range tableRowHeight(columns) {
			offset, text := end, ""
			if row < len(column) {
				text = ansi.Strip(column[row].text)
				offset = start + column[row].offset
			}
			if row == 0 {
				offset = 0
				if i > 0 {
					offset = line.displayOffset(line.cells[i-1][1])
				}
			}
			text = "│ " + text + strings.Repeat(" ", max(0, widths[i]-ansi.StringWidth(text))) + " "
			if i == len(columns)-1 {
				text += "│"
			}
			l.textSpans = append(l.textSpans, contentTextSpan{
				row: firstRow + row, left: left, right: left + ansi.StringWidth(text), column: diffColumn,
				clipLeft: viewport.left, clipRight: viewport.left + viewport.window.width,
				ref: lineRef{line: target.line, side: target.side}, text: text,
				offset: offset, source: line.source, tableSource: source, literal: true, mapped: true,
			})
		}
		left += widths[i] + 3
	}
}

func (parsed *markdownLine) renderTableCells(inline []gitpkg.InlineSegment, base, changed lipgloss.Style, links []linkSpan) []string {
	var cells []string
	for _, span := range parsed.cells {
		cell := markdownLine{literal: true, source: parsed.source}
		for _, token := range parsed.displayTokens() {
			if token.decoration != noDecoration && token.start >= span[0] && token.start <= span[1] {
				cell.tokens = append(cell.tokens, token)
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
			cell.tokens = append(cell.tokens, part)
		}
		for _, token := range cell.tokens {
			if token.style&markdownRendered != 0 {
				cell.previewTokens = cell.tokens
				break
			}
		}
		cells = append(cells, cell.render(inline, base, changed, links))
	}
	return cells
}
