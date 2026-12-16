package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

type sourceJumpHighlight struct {
	path, text, side, quoteID string
	line                      int
	start, end                int // source byte range
	// uri picks a link added to the line's display, such as a footnote's
	// return mark, which has no source bytes of its own at start.
	uri    string
	target mouseRect
}

func (m *AppModel) setSourceJump(tab *FileTab, location sourceLocation) {
	m.sourceJump = sourceJumpHighlight{}
	if location.column == 0 {
		return
	}
	raw := tab.doc.Lines[location.line-1]
	start, end := sourceColumnRange(raw, location.column, location.endColumn)
	if start < end {
		m.sourceJump.path, m.sourceJump.text = tab.path, raw
		m.sourceJump.line = location.line
		m.sourceJump.start, m.sourceJump.end = start, end
	}
}

func sourceColumnRange(text string, start, end int) (int, int) {
	from, to := len(text), len(text)
	g := uniseg.NewGraphemes(text)
	for column := 1; g.Next(); column++ {
		a, b := g.Positions()
		if column == start {
			from = a
		}
		if column == end {
			to = b
			break
		}
	}
	return from, to
}

func (j *sourceJumpHighlight) clearIfMoved(tab *FileTab) {
	if j.line == 0 {
		return
	}
	moved := tab.path != j.path || tab.cursorLine != j.line || tab.cursorSide != j.side || tab.cursorOnAnnotation || tab.doc == nil
	if j.quoteID == "" && !moved {
		if j.side == "old" {
			tab.ensureMarkdownCache()
			cache := tab.markdown
			moved = cache == nil || cache.before == nil || j.line > len(cache.before.lines) || cache.before.lines[j.line-1].source != j.text
		} else {
			moved = !tab.doc.HasLine(j.line) || tab.doc.Lines[j.line-1] != j.text
		}
	}
	if moved {
		*j = sourceJumpHighlight{}
	}
}

// jumpKind says what a jump leads to, which decides where it lands.
type jumpKind int

const (
	// A line or a match, read with the lines around it.
	jumpToLine jumpKind = iota
	// A heading, anchor, or declaration, read from there on.
	jumpToSection
)

// jumpOffset returns the viewport offset that shows row after a jump.
//
// A target already between a small top margin and the upper third stays
// where it is, so steps between nearby targets do not move the text.
// Any other target moves to a fixed row, whether it was above, below, or
// low in the pane: a section goes to the top margin, because the reader
// continues below it, and a line goes a quarter of the way down, which
// keeps the lines that lead up to it.
func jumpOffset(row, top, height int, kind jumpKind) int {
	margin := min(2, height/8)
	if at := row - top; at >= margin && at <= height/3 {
		return top
	}
	if kind == jumpToSection {
		return row - margin
	}
	return row - max(margin, height/4)
}

func (m *AppModel) revealJump(row int, kind jumpKind) {
	m.contentViewport.SetYOffset(max(0, jumpOffset(row, m.contentViewport.YOffset(), m.sourceRevealHeight(), kind)))
}

// revealCursorJump positions the cursor line as the target of a jump.
func (m *AppModel) revealCursorJump(kind jumpKind) {
	t := m.tab()
	if r, ok := m.contentRenderedRange(t.cursorSide, t.cursorLine, t.cursorLine); ok && !t.cursorOnAnnotation {
		m.revealJump(r.start, kind)
		return
	}
	m.scrollToCursor()
}

func (m *AppModel) positionSourceJump(kind jumpKind) {
	row, ok := m.sourceJumpRow()
	if !ok {
		m.scrollToCursor()
		return
	}
	m.revealJump(row, kind)
	m.startSourceJumpFlash()
}

// sourceJumpRow returns the content row of the jump's target, after
// scrolling a table or other wide block sideways to show it.
func (m *AppModel) sourceJumpRow() (int, bool) {
	t := m.tab()
	r, ok := m.contentRenderedRange(t.cursorSide, t.cursorLine, t.cursorLine)
	if !ok {
		return 0, false
	}
	row := r.start
	if target := m.sourceJump.target; target.bottom > 0 {
		if block := m.horizontalBlockAtLine(m.sourceJump.line); block != nil {
			left := target.left - block.left + block.window.offset
			right := target.right - block.left + block.window.offset
			m.scrollHorizontalBlock(*block, block.window.reveal(left, right)-block.window.offset)
			target = m.sourceJump.target
		}
		if target.bottom > 0 {
			row = target.top
		}
	}
	return row, true
}

func sourceJumpColumnStyle() lipgloss.Style {
	background := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#FFE0A6"), isearchCurrentStyle.GetBackground())
	return lipgloss.NewStyle().Foreground(lipgloss.Black).Background(background)
}

type sourceTextRange struct {
	ref        lineRef
	text       string
	start, end int
	uri        string
}

func sourceDisplayRanges(tab *FileTab, source sourceTextRange) [][2]int {
	if tab.isMarkdown && !tab.markdownSourceAt(source.ref.line, source.ref.side == "old") && tab.markdown != nil {
		lines := tab.markdown.after
		if source.ref.side == "old" {
			lines = tab.markdown.before
		}
		if lines == nil || source.ref.line > len(lines.lines) {
			return nil
		}
		line := &lines.lines[source.ref.line-1]
		if line.source == source.text && source.uri != "" && source.start == source.end {
			var ranges [][2]int
			offset := 0
			for _, token := range line.displayTokens() {
				value := token.displayText()
				if token.uri == source.uri && token.start == source.start && token.decoration != noDecoration && value != "" {
					ranges = append(ranges, [2]int{offset, offset + len(value)})
				}
				offset += len(value)
			}
			return ranges
		}
		if line.source == source.text {
			return searchDisplayRanges(line.searchDisplayTokens(), source.start, source.end)
		}
		return nil
	}
	swatches := tab.codeSwatches(source.text)
	return [][2]int{swatches.displayRange(source.text, source.start, source.end, tab.symbols)}
}

func sourceSpanRect(span contentTextSpan, r [2]int) mouseRect {
	from, to := max(0, r[0]-span.offset), min(len(span.text), r[1]-span.offset)
	if span.literal {
		from, to = tableJumpRange(span, r[0], r[1])
	}
	if from >= to {
		return mouseRect{}
	}
	x, y := span.left+ansi.StringWidth(span.text[:from]), span.left+ansi.StringWidth(span.text[:to])
	return mouseRect{left: x, right: y, top: span.row, bottom: span.row + 1}
}

func (m *AppModel) decorateSourceJump(content string) string {
	jump := &m.sourceJump
	jump.target = mouseRect{}
	if jump.line == 0 || jump.quoteID != "" {
		return content
	}
	ref := lineRef{line: jump.line, side: jump.side}
	source := sourceTextRange{ref: ref, text: jump.text, start: jump.start, end: jump.end, uri: jump.uri}
	ranges := sourceDisplayRanges(m.tab(), source)
	if len(ranges) == 0 {
		return content
	}
	var rows []string
	style := sourceJumpColumnStyle()
	for _, span := range m.contentLayout.textSpans {
		if span.ref != ref || span.source != jump.text {
			continue
		}
		for _, r := range ranges {
			rect := sourceSpanRect(span, r)
			x, y := rect.left, rect.right
			if jump.target.bottom == 0 && x < y {
				jump.target = rect
			}
			if span.clipRight > 0 {
				x, y = max(x, span.clipLeft), min(y, span.clipRight)
			}
			if x >= y {
				continue
			}
			if rows == nil {
				rows = strings.Split(content, "\n")
			}
			row := rows[span.row]
			middle := sourceLineHighlight(style, ansi.Cut(row, x, y))
			rows[span.row] = ansi.Cut(row, 0, x) + middle + ansi.Cut(row, y, ansi.StringWidth(row))
		}
	}
	if rows == nil {
		return content
	}
	return strings.Join(rows, "\n")
}

// Table spans include synthesized padding and may wrap independently by cell.
func tableJumpRange(span contentTextSpan, start, end int) (int, int) {
	source := span.tableSource[span.offset:]
	start, end = start-span.offset, end-span.offset
	if end <= 0 || start >= tableSourceOffset(source, span.text, len(span.text), true) {
		return 0, 0
	}
	from, to := len(span.text), 0
	g := uniseg.NewGraphemes(span.text)
	for g.Next() {
		a, b := g.Positions()
		left := tableSourceOffset(source, span.text, a, false)
		if left >= end {
			break
		}
		right := tableSourceOffset(source, span.text, b, true)
		if left < right && right > start {
			from, to = min(from, a), b
		}
	}
	return from, to
}
