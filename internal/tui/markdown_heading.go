package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/v2/ast"
)

const atxHeadingBlock = "█"

var headingTailBlocks = [...]struct {
	glyph   string
	inverse bool
}{
	{"▂", true},  // Upper 6/8
	{"▀", false}, // Upper 4/8
	{"▅", true},  // Upper 3/8
	{"▆", true},  // Upper 2/8
	{"▔", false}, // Upper 1/8
}

func (m *markdownSource) markHeadingTail(last, level, end int) {
	if level > len(headingTailBlocks) {
		return
	}
	// Keep the terminal cursor row at EOF separate from the decoration.
	if last+1 < end && last+1 < len(m.lines)-1 && strings.Trim(m.lines[last+1].source, " \t\r") == "" {
		m.lines[last+1].headingEdge = &m.lines[last]
	} else {
		m.lines[last].headingTail = true
	}
}

func headingBandColor(level int) color.Color {
	return tintedBackground(markdownHeadingStyle(level).GetForeground(), 20)
}

func headingMarkerColor(level int) color.Color {
	return tintedBackground(markdownHeadingStyle(level).GetForeground(), 60)
}

func (line *markdownLine) headingMarkerColumn() int {
	column := 0
	for i, token := range line.displayTokens() {
		if token.style&markdownHeadingMarker != 0 {
			return column
		}
		column += ansi.StringWidth(line.displayTokenText(i))
	}
	return -1
}

type headingCursorPosition uint8

const (
	headingCursorNone headingCursorPosition = iota
	headingCursorLine
	headingCursorEdge
)

func (line *markdownLine) renderHeadingEdge(width int, cursor headingCursorPosition) string {
	if width <= 0 {
		return ""
	}
	level := line.headingLevel
	block := headingTailBlocks[level-1]
	tint, clear := headingBandColor(level), terminalBackground
	switch cursor {
	case headingCursorLine:
		tint = sourceLineBackground(true, false).GetBackground()
		if line.headingTail {
			block.glyph, block.inverse = "▂", true // Upper 6/8
			clear = tint
		}
	case headingCursorEdge:
		clear = sourceLineBackground(true, false).GetBackground()
	}
	paint := func(columns int, ink color.Color) string {
		style := lipgloss.NewStyle().Foreground(ink)
		if block.inverse {
			// Swapping colors fills the space above the lower block.
			style = style.Foreground(clear).Background(ink)
		} else if cursor != headingCursorNone {
			style = style.Background(clear)
		}
		return style.Render(strings.Repeat(block.glyph, columns))
	}
	column := line.headingMarkerColumn()
	if column < 0 || column >= width {
		return paint(width, tint)
	}
	markerWidth := min(level, width-column)
	return paint(column, tint) + paint(markerWidth, headingMarkerColor(level)) +
		paint(width-column-markerWidth, tint)
}

func (line *markdownLine) headingRow(content string, width, prefix int, cursor headingCursorPosition) string {
	gutter := ansi.Cut(content, 0, prefix)
	if line.headingEdge != nil {
		return gutter + line.headingEdge.renderHeadingEdge(width-prefix, cursor)
	}
	style := lipgloss.NewStyle().Background(headingBandColor(line.headingLevel))
	body := ansi.Cut(content, prefix, ansi.StringWidth(content))
	return gutter + fillSourceBackground(body, width-prefix, &style)
}

func (line *markdownLine) headingTailRow(width int, current bool) string {
	if line == nil || !line.headingTail {
		return ""
	}
	cursor := headingCursorNone
	if current {
		cursor = headingCursorLine
	}
	return line.renderHeadingEdge(width, cursor)
}

func (m *AppModel) markdownHeadingCursorAt(line int, before bool) bool {
	tab := m.tab()
	return m.sourceCursorVisible() && tab.cursorLine == line && (tab.cursorSide == "old") == before
}

func (m *AppModel) markdownHeadingTail(line int, before bool, width int) string {
	return m.tab().markdownParsedLine(line, before).headingTailRow(width, m.markdownHeadingCursorAt(line, before))
}

func (m *AppModel) shadeMarkdownHeadings(content string, layout *renderedContentLayout, width int) string {
	tab := m.tab()
	after, before := tab.formattedMarkdownSource(false), tab.formattedMarkdownSource(true)
	if (after == nil || len(after.headings) == 0) && (before == nil || len(before.headings) == 0) {
		return content
	}
	rows := strings.Split(content, "\n")
	for _, span := range layout.textSpans {
		before := span.ref.side == "old"
		line := tab.markdownParsedLine(span.ref.line, before)
		if line == nil || line.headingLevel == 0 && line.headingEdge == nil {
			continue
		}
		cursor := headingCursorNone
		if line.headingEdge != nil {
			if m.markdownHeadingCursorAt(span.ref.line, before) {
				cursor = headingCursorEdge
			} else if m.markdownHeadingCursorAt(span.ref.line-1, before) {
				cursor = headingCursorLine
			}
		}
		i := span.row
		row := rows[i]
		right := m.sourceColumnRight(span, width)
		gutter := layout.gutter + span.panelInset
		if i < len(layout.columns) && layout.columns[i].split > 0 {
			rowWidth := ansi.StringWidth(row)
			leftWidth := layout.columns[i].split
			rightStart := leftWidth + 3
			if span.column == 0 {
				rows[i] = line.headingRow(ansi.Cut(row, 0, right), right, gutter, cursor) +
					ansi.Cut(row, right, rowWidth)
			} else {
				rows[i] = ansi.Cut(row, 0, rightStart) +
					line.headingRow(ansi.Cut(row, rightStart, right), right-rightStart, gutter, cursor) +
					ansi.Cut(row, right, rowWidth)
			}
		} else {
			rows[i] = line.shadedHeadingRow(row, right, gutter, cursor)
		}
	}
	return strings.Join(rows, "\n")
}

// headingShade remembers the last shaded row of a heading line.  Rebuilds
// shade the same row again unless the text, width, cursor, or palette changed.
type headingShade struct {
	row, shaded   string
	right, gutter int
	cursor        headingCursorPosition
	palette       uint64
}

func (line *markdownLine) shadedHeadingRow(row string, right, gutter int, cursor headingCursorPosition) string {
	key := headingShade{row: row, right: right, gutter: gutter, cursor: cursor, palette: markdownPaletteRevision}
	if cached := &line.shade; cached.shaded != "" && cached.right == right && cached.gutter == gutter &&
		cached.cursor == cursor && cached.palette == key.palette && cached.row == row {
		return cached.shaded
	}
	key.shaded = line.headingRow(ansi.Cut(row, 0, right), right, gutter, cursor) + ansi.Cut(row, right, ansi.StringWidth(row))
	line.shade = key
	return key.shaded
}

func addATXHeadingEdit(heading *ast.Heading, row int, offsets []int, edits [][]markdownEdit) {
	start := heading.Pos() - offsets[row]
	tokens := make([]markdownToken, heading.Level)
	for i := range tokens {
		column := start + i
		tokens[i] = markdownToken{start: column, end: column + 1, text: atxHeadingBlock, style: markdownAtomic | markdownHeadingMarker}
	}
	edits[row] = append(edits[row], markdownEdit{start, start + heading.Level, tokens})
}

type markdownHeadingLine struct {
	line       *markdownLine
	start, end int
}

func (h markdownHeadingLine) width(available int) int {
	content := h.line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
	plain := ansi.Strip(content)
	from := min(len(plain), h.line.displayOffset(h.start))
	to := min(len(plain), max(from, h.line.displayOffset(h.end)))
	prefix := ansi.StringWidth(plain[:from])
	unwrapped := ansi.StringWidth(strings.TrimRight(plain[from:to], " "))
	if available <= 0 || prefix+unwrapped <= available {
		return unwrapped
	}

	content = ansi.Truncate(content, prefix+unwrapped, "")
	widest := 0
	for _, row := range h.line.wrapRows(content, available, 0) {
		widest = max(widest, ansi.StringWidth(strings.TrimRight(ansi.Strip(row), " "))-prefix)
		prefix = h.line.continuationWidth(available)
	}
	return widest
}

type markdownSetextRule struct {
	line  *markdownLine
	title []markdownHeadingLine
	level int
	start int
}

func (rule *markdownSetextRule) width(available int) int {
	width := 0
	for _, line := range rule.title {
		width = max(width, line.width(available))
	}
	return width
}

func (rule *markdownSetextRule) apply() {
	line := rule.line
	marker, glyph := "-", "━"
	if rule.level == 1 {
		marker, glyph = "=", "═"
	}
	end := len(strings.TrimRight(line.source, " \t\r"))
	rule.start = len(strings.TrimRight(line.source[:end], marker))
	line.replaceTokenRange(rule.start, end, strings.Repeat(glyph, rule.width(0)), 0, 0)
	line.headingLevel = rule.level
	line.setextRule = rule
}
