package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

type sourceJumpHighlight struct {
	path, text string
	line       int
	start, end int // source byte range
	target     mouseRect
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
	if j.line > 0 && (tab.path != j.path || tab.cursorLine != j.line || tab.cursorSide != "" || tab.cursorOnAnnotation ||
		tab.doc == nil || !tab.doc.HasLine(j.line) || tab.doc.Lines[j.line-1] != j.text) {
		*j = sourceJumpHighlight{}
	}
}

func (m *AppModel) positionSourceJump() {
	t := m.tab()
	r, ok := m.contentRenderedRange(t.cursorSide, t.cursorLine, t.cursorLine)
	if !ok {
		m.scrollToCursor()
		return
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
	// Keep some preceding context and leave most of the pane below the jump.
	m.contentViewport.SetYOffset(row - m.contentViewport.Height()/3)
	m.startSourceJumpFlash()
}

func sourceJumpColumnStyle() lipgloss.Style {
	background := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#FFE0A6"), isearchCurrentStyle.GetBackground())
	return lipgloss.NewStyle().Foreground(lipgloss.Black).Background(background)
}

func (m *AppModel) decorateSourceJump(content string) string {
	jump := &m.sourceJump
	jump.target = mouseRect{}
	if jump.line == 0 {
		return content
	}
	tab := m.tab()
	var ranges [][2]int
	if tab.isMarkdown && !tab.markdownSourceView && tab.markdown != nil && tab.markdown.after != nil {
		if jump.line > len(tab.markdown.after.lines) {
			return content
		}
		line := &tab.markdown.after.lines[jump.line-1]
		if line.source == jump.text {
			ranges = searchDisplayRanges(line.searchDisplayTokens(), jump.start, jump.end)
		}
	} else {
		ranges = [][2]int{{len(displaySourceText(jump.text[:jump.start])), len(displaySourceText(jump.text[:jump.end]))}}
	}
	if len(ranges) == 0 {
		return content
	}
	var rows []string
	style := sourceJumpColumnStyle()
	for _, span := range m.contentLayout.textSpans {
		if span.ref != (lineRef{line: jump.line}) || span.source != jump.text {
			continue
		}
		for _, r := range ranges {
			from, to := max(0, r[0]-span.offset), min(len(span.text), r[1]-span.offset)
			if span.literal {
				from, to = tableJumpRange(span, r[0], r[1])
			}
			if from >= to {
				continue
			}
			x, y := span.left+ansi.StringWidth(span.text[:from]), span.left+ansi.StringWidth(span.text[:to])
			if jump.target.bottom == 0 && x < y {
				jump.target = mouseRect{left: x, right: y, top: span.row, bottom: span.row + 1}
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
