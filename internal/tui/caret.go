package tui

import (
	"math"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

func (m *AppModel) caretPoint() (textPoint, bool) {
	spans := m.contentLayout.textSpans
	if !m.caretMode || m.focused != contentPane || len(m.tabs) == 0 || len(spans) == 0 ||
		m.tab().cursorOnAnnotation || m.tab().cursorOnForm || m.viewedFocused || m.tab().selecting {
		return textPoint{}, false
	}
	s := &m.textSelection
	if s.active && s.tab == m.activeTab {
		return s.cursor, true
	}
	t := m.tab()
	for i, span := range spans {
		if span.ref == (lineRef{line: t.cursorLine, side: t.cursorSide}) {
			return textPoint{span: i}, true
		}
	}
	return textPoint{}, false
}

func (m *AppModel) toggleCaretMode() {
	m.caretMode = !m.caretMode
	m.textSelection = contentTextSelection{}
	if m.caretMode && len(m.contentLayout.textSpans) > 0 {
		m.focused = contentPane
		t := m.tab()
		t.selecting, t.cursorOnAnnotation, t.cursorOnForm, m.viewedFocused = false, false, false, false
		if _, ok := m.caretPoint(); !ok {
			spans := m.contentLayout.textSpans
			i := 0
			for i+1 < len(spans) && spans[i].row < m.contentViewport.YOffset() {
				i++
			}
			t.cursorLine, t.cursorSide = spans[i].ref.line, spans[i].ref.side
		}
	}
	m.recalculateLayout()
	m.rebuildContent()
	m.revealCaret()
}

func (m *AppModel) handleCaretKey(msg tea.KeyPressMsg) bool {
	if m.focused != contentPane || m.modal != noModal || m.isearch.active {
		return false
	}
	if key.Matches(msg, keys.CaretMode) {
		m.toggleCaretMode()
		return true
	}
	wordMotion := msg.String() == "alt+b" || msg.String() == "alt+f"
	p, ok := m.caretPoint()
	if !ok {
		// At an annotation or other non-text row there is no word to move to.
		return m.caretMode && wordMotion
	}
	s := &m.textSelection
	spans := m.contentLayout.textSpans
	span := spans[p.span]
	hadText := m.hasTextSelection()
	oldRef := span.ref
	switch {
	case key.Matches(msg, keys.VisualMode):
		if !s.marking {
			s.anchor = p
		}
		s.marking = !s.marking
	case key.Matches(msg, keys.Cancel):
		s.marking = false
		s.anchor = p
	case wordMotion:
		step := 1
		if msg.String() == "alt+b" {
			step = -1
		}
		p = stepCaretWord(spans, p, step)
		s.hasGoal = false
	case key.Matches(msg, keys.HorizontalLeft, keys.HorizontalRight):
		step := 1
		if key.Matches(msg, keys.HorizontalLeft) {
			step = -1
		}
		p = stepCaret(spans, p, step)
		s.hasGoal = false
	case key.Matches(msg, keys.HorizontalStart, keys.HorizontalEnd):
		p.offset = 0
		if key.Matches(msg, keys.HorizontalEnd) {
			p.offset = len(span.text)
		}
		s.hasGoal = false
	case key.Matches(msg, keys.Up, keys.Down):
		if !s.hasGoal {
			s.goalX = span.left + ansi.StringWidth(span.text[:p.offset])
			s.hasGoal = true
		}
		step := 1
		if key.Matches(msg, keys.Up) {
			step = -1
		}
		p = verticalCaret(spans, p, step, s.goalX)
	default:
		return false
	}
	if !s.marking && !key.Matches(msg, keys.VisualMode) {
		s.anchor = p
	}
	s.active, s.tab, s.cursor, s.spans = true, m.activeTab, p, spans
	next := spans[p.span]
	t := m.tab()
	t.cursorLine, t.cursorSide = next.ref.line, next.ref.side
	hasText := m.hasTextSelection()
	if hadText != hasText || key.Matches(msg, keys.VisualMode) {
		m.recalculateLayout()
	}
	if oldRef != next.ref || hadText || hasText {
		m.rebuildContent()
	}
	m.revealCaret()
	return true
}

func stepCaret(spans []contentTextSpan, p textPoint, step int) textPoint {
	span := spans[p.span]
	atEdge := step < 0 && p.offset == 0 || step > 0 && p.offset == len(span.text)
	if atEdge {
		next, joined := adjacentCaretSpan(spans, p, step)
		if !joined {
			return next
		}
		p, span = next, spans[next.span]
	}
	if step > 0 {
		cluster, _ := ansi.FirstGraphemeCluster(span.text[p.offset:], ansi.GraphemeWidth)
		p.offset += len(cluster)
	} else {
		end := p.offset
		for i := 0; i < end; {
			p.offset = i
			cluster, _ := ansi.FirstGraphemeCluster(span.text[i:], ansi.GraphemeWidth)
			i += len(cluster)
		}
	}
	return p
}

// Return the adjacent span on this side of the diff. A soft wrap joins
// spans when both edges represent the same offset in the source line.
func adjacentCaretSpan(spans []contentTextSpan, p textPoint, step int) (textPoint, bool) {
	span := spans[p.span]
	for i := p.span + step; i >= 0 && i < len(spans); i += step {
		next := spans[i]
		if next.column != span.column {
			continue
		}
		q := textPoint{span: i}
		if step < 0 {
			q.offset = len(next.text)
		}
		joined := next.ref == span.ref && !next.literal && !span.literal &&
			next.offset+q.offset == span.offset+p.offset
		return q, joined
	}
	return p, false
}

// Like the comment editor, skip whitespace and cross the nearest run of
// non-space characters. A word can occupy more than one displayed row.
func stepCaretWord(spans []contentTextSpan, p textPoint, step int) textPoint {
	inWord := false
	for {
		text := spans[p.span].text
		from, to := p.offset, len(text)
		if step < 0 {
			from, to = 0, p.offset
		}
		start, end := nearestCaretWord(text[from:to], step)
		edge := to
		if step < 0 {
			edge = from
		}
		if start >= 0 {
			entry, exit := from+start, from+end
			if step < 0 {
				entry, exit = exit, entry
			}
			if inWord && entry != p.offset {
				return p
			}
			p.offset, inWord = exit, true
			if exit != edge {
				return p
			}
		} else if inWord && from != to {
			return p
		}
		p.offset = edge
		next, joined := adjacentCaretSpan(spans, p, step)
		if next == p || inWord && !joined {
			return p
		}
		p = next
	}
}

func nearestCaretWord(text string, step int) (start, end int) {
	start, end = -1, -1
	gs := uniseg.NewGraphemes(text)
	for gs.Next() {
		r, _ := utf8.DecodeRuneInString(gs.Str())
		if unicode.IsSpace(r) {
			if start >= 0 && step > 0 {
				break
			}
			continue
		}
		a, b := gs.Positions()
		if a != end {
			start = a
		}
		end = b
	}
	return start, end
}

// Keep the preferred screen column across short lines and skip decorations
// and the other side of a split diff.
func verticalCaret(spans []contentTextSpan, p textPoint, step, x int) textPoint {
	origin := spans[p.span]
	bestRow, bestX := math.MaxInt, math.MaxInt
	for i, span := range spans {
		dy := step * (span.row - origin.row)
		if dy <= 0 || dy > bestRow || span.column != origin.column {
			continue
		}
		dx := max(0, span.left-x, x-span.left-ansi.StringWidth(span.text))
		if dy < bestRow || dx < bestX {
			bestRow, bestX = dy, dx
			p = textPoint{i, textColumnOffset(span.text, x-span.left)}
		}
	}
	return p
}

func (m *AppModel) revealCaret() {
	p, ok := m.caretPoint()
	if !ok {
		return
	}
	span := m.contentLayout.textSpans[p.span]
	if block := m.horizontalBlockAtLine(span.ref.line); block != nil && span.clipRight > 0 {
		x := span.left + ansi.StringWidth(span.text[:p.offset]) - span.clipLeft + block.window.offset
		_, width := ansi.FirstGraphemeCluster(span.text[p.offset:], ansi.GraphemeWidth)
		m.scrollHorizontalBlock(*block, block.window.reveal(x, x+max(1, width))-block.window.offset)
	}
	top := m.contentViewport.YOffset()
	m.contentViewport.SetYOffset(max(span.row-m.contentViewport.Height()+1, min(top, span.row)))
}

func (m *AppModel) contentCaret() *tea.Cursor {
	if m.modal != noModal || m.isearch.active {
		return nil
	}
	p, ok := m.caretPoint()
	if !ok {
		return nil
	}
	span := m.contentLayout.textSpans[p.span]
	left, top, right, bottom := m.contentBounds()
	x := span.left + ansi.StringWidth(span.text[:p.offset])
	limit := right - left
	if cols := m.contentLayout.columns; span.column == 0 && span.row < len(cols) && cols[span.row].split > 0 {
		limit = min(limit, cols[span.row].split)
	}
	if span.clipRight > 0 {
		limit = min(limit, span.clipRight)
		if x < span.clipLeft {
			return nil
		}
	}
	if p.offset == len(span.text) && x == limit {
		x--
	}
	y := top + span.row - m.contentViewport.YOffset()
	if x < 0 || x >= limit || y < top || y >= bottom {
		return nil
	}
	return tea.NewCursor(left+x, y)
}

func (m AppModel) caretButton() string {
	label := "Caret: off"
	if m.caretMode {
		label = "Caret: on"
	}
	return modalBtnFocusedLabel.Render(label) + modalBtnFocusedKey.Render("F7")
}
