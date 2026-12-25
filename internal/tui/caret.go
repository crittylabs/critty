package tui

import (
	"math"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *AppModel) caretPoint() (textPoint, bool) {
	spans := m.contentLayout.textSpans
	if !m.caretMode || m.focused != contentPane || len(m.tabs) == 0 || len(spans) == 0 ||
		m.tab().cursorOnAnnotation || m.tab().cursorOnForm || m.viewedFocused || m.tab().selecting {
		return textPoint{}, false
	}
	s := &m.textSelection
	if s.retained != nil {
		return textPoint{}, false
	}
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
	column := m.cursorColumn()
	var origin lineRef
	if len(m.tabs) > 0 {
		origin = lineRef{line: m.tab().cursorLine, side: m.tab().cursorSide}
	}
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
	// The caret starts where a search or link left off, and leaves its own
	// position behind.
	if len(m.tabs) > 0 {
		if t := m.tab(); !t.cursorOnAnnotation && origin == (lineRef{line: t.cursorLine, side: t.cursorSide}) {
			m.setCursorColumn(column)
		}
	}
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
	extending := key.Matches(msg, keys.SelectVertical, keys.SelectHorizontal)
	if !m.caretMode && extending && (m.embedded || key.Matches(msg, keys.SelectHorizontal)) && len(m.contentLayout.textSpans) > 0 {
		m.toggleCaretMode()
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
	oldAnchor, oldCursor := s.anchor, s.cursor
	oldRef := span.ref
	if extending {
		if !s.marking && !hadText {
			s.anchor = p
		}
		msg.Mod &^= tea.ModShift
	}
	switch {
	case key.Matches(msg, keys.VisualMode):
		if !s.marking {
			s.anchor = p
		}
		s.marking = !s.marking
	case key.Matches(msg, keys.Cancel), key.Matches(msg, keys.CancelSelection) && (hadText || s.marking):
		s.marking = false
		s.anchor = p
	case wordMotion:
		step := 1
		if msg.String() == "alt+b" {
			step = -1
		}
		p = m.caretWords.move(spans, p, step)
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
	s.wholeCell = false
	if !s.marking && !extending && !key.Matches(msg, keys.VisualMode) {
		s.anchor = p
	}
	s.active, s.tab, s.cursor, s.spans = true, m.activeTab, p, spans
	next := spans[p.span]
	t := m.tab()
	t.cursorLine, t.cursorSide = next.ref.line, next.ref.side
	hasText := m.hasTextSelection()
	if !m.embedded && (hadText != hasText || key.Matches(msg, keys.VisualMode)) {
		// Only the footer can change size during selection. Keep the
		// rendered Story and editor layout when resizing the file pane.
		if h := m.mainPaneHeight(); h != m.contentViewport.Height() {
			m.contentViewport.SetHeight(h)
			m.commentViewport.SetHeight(h)
			if m.story.document != nil {
				m.story.viewport.SetHeight(h)
				m.story.viewport.SetYOffset(m.story.viewport.YOffset())
				m.story.revealCursor()
			}
			m.layoutFilesSidebar()
		}
	}
	rangeChanged := s.anchor != oldAnchor || s.cursor != oldCursor
	if oldRef != next.ref || (hadText || hasText) && rangeChanged {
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
	m.contentViewport.SetYOffset(max(span.row-m.sourceRevealHeight()+1, min(top, span.row)))
}

func (m *AppModel) contentCaret() *tea.Cursor {
	if m.modal != noModal || m.activePaneSearch() != nil || m.tableResize != nil && m.tableResize.sizing {
		return nil
	}
	if p := m.story.viewer; p != nil && m.storyFocused() {
		left, top, _, bottom := m.commentBounds()
		left += paneHorizontalPadding
		return p.caretInBounds(left, top, left+p.contentViewport.Width(), bottom)
	}
	if m.focused != contentPane {
		return nil
	}
	left, top, right, bottom := m.contentBounds()
	if p := m.folder.pane; p != nil {
		if p.isearch.active {
			return nil
		}
		return p.caretInBounds(left, top, right, bottom)
	}
	return m.caretInBounds(left, top, right, bottom)
}

func (m *AppModel) caretInBounds(left, top, right, bottom int) *tea.Cursor {
	p, ok := m.caretPoint()
	if !ok {
		return nil
	}
	span := m.contentLayout.textSpans[p.span]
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
	active := m.caretMode
	if m.storyFocused() {
		active = m.story.viewer != nil && m.story.viewer.caretMode
	} else if m.folder.active() {
		active = m.folder.pane != nil && m.folder.pane.caretMode
	}
	return m.renderFooterStatus(m.footerToggle(active), "Caret")
}
