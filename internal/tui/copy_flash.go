package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// Footer clicks keep the button's frame and suppress subsequent button feedback.
func (m *AppModel) copyFeedbackEnabled() bool {
	return m.actionInput || m.actionFlash != nil
}

func copyFlashStyle() lipgloss.Style {
	pick := lipgloss.LightDark(terminalIsDark)
	return lipgloss.NewStyle().Background(pick(lipgloss.Color("#D5E6FF"), lipgloss.Color("#C2BAFF"))).
		Foreground(pick(lipgloss.Color("#805000"), lipgloss.Color("#654300")))
}

// Apply copy feedback to the same activation frame as the button, when there
// is one.  Copy ranges use their own palette and last a little longer.
func (m *AppModel) flashCopiedRegions(screen string, rects []mouseRect) {
	if !m.copyFeedbackEnabled() || len(rects) == 0 {
		return
	}
	if f := m.actionFlash; f != nil && f.modal == m.modal && f.path == m.actionFile() {
		screen = f.frame
	}
	m.flashRegions(screen, rects, true)
}

func (m *AppModel) flashContentCopy(match func(int, string) bool) {
	if !m.copyFeedbackEnabled() {
		return
	}
	screen, _ := m.renderReviewScreen()
	m.flashCopiedRegions(screen, m.copiedLineRects(screen, match, false))
}

// Inspect each visible source column independently, including wrapped rows.
func (m *AppModel) copiedLineRects(screen string, match func(int, string) bool, numbersOnly bool) []mouseRect {
	left, top, right, bottom := m.contentBounds()
	offset := m.contentViewport.YOffset()
	rows := strings.Split(screen, "\n")
	// The left half of an unchanged split-diff row navigates to the new
	// line, while its source span retains the original line number.
	before := make(map[int]int)
	for _, span := range m.contentLayout.textSpans {
		if span.column == 0 && span.ref.side == "old" && span.row >= offset && span.row < offset+bottom-top {
			before[span.row] = span.ref.line
		}
	}
	var rects []mouseRect
	for y := top; y < min(bottom, len(rows)); y++ {
		row := y - top + offset
		columns := [][2]int{{0, right - left}}
		if row < len(m.contentLayout.columns) {
			if split := m.contentLayout.columns[row].split; split > 0 {
				columns = [][2]int{{0, split}, {split + 3, right - left}}
			}
		}
		for _, col := range columns {
			target, ok := m.contentMouseTargetAt(col[0], row)
			if target.passive && len(columns) == 2 && col[0] == 0 {
				target.side, target.line = "old", before[row]
			}
			if !ok || target.annotation || target.endOfFile || target.line <= 0 {
				continue
			}
			matches := match(target.line, target.side)
			if numbersOnly && !matches {
				ref := m.tab().previewCursorRef(lineRef{line: target.line, side: target.side})
				matches = match(ref.line, ref.side)
			}
			if !matches {
				continue
			}
			x, end := left+col[0]+m.contentLayout.gutter, left+col[1]
			if numbersOnly {
				if m.hideLineNumbers {
					continue
				}
				x, end = left+col[0], x-1
				// Include the marker and the padded number field, but skip wrap markers.
				cells := terminalRowCells(rows[y], 0)
				digit := x + m.sourceMarkerWidth()
				for digit < end && digit < len(cells) && cells[digit].Content == " " {
					digit++
				}
				if digit >= end || digit >= len(cells) || !strings.Contains("0123456789", cells[digit].Content) {
					continue
				}
			}
			rects = append(rects, mouseRect{left: x, right: end, top: y, bottom: y + 1})
		}
	}
	return rects
}

func (m *AppModel) flashFileReference(first, last int) {
	if !m.copyFeedbackEnabled() {
		return
	}
	screen, _ := m.renderReviewScreen()
	var rects []mouseRect
	for _, item := range m.tabBarItems() {
		if !item.overflow && item.target == m.activeTab {
			rect := item.name
			rect.translate(item.left, m.headerHeight())
			rects = append(rects, rect)
			break
		}
	}
	if first > 0 {
		rects = append(rects, m.copiedLineRects(screen, func(line int, side string) bool {
			return line >= first && line <= last && side == ""
		}, true)...)
	}
	m.flashCopiedRegions(screen, rects)
}

func (m *AppModel) flashLinkCopy(destination bool) {
	if !m.copyFeedbackEnabled() {
		return
	}
	screen, layout := m.renderReviewScreen()
	if destination {
		m.flashCopiedRegions(screen, []mouseRect{layout.linkTip})
		return
	}
	link, ok := m.focusedLink()
	if !ok {
		return
	}
	ref := m.linkNav.ref
	source := sourceTextRange{ref: ref, text: m.tab().lineSourceText(ref), start: link.start, end: link.end, uri: link.uri}
	left, top, right, bottom := m.contentBounds()
	var rects []mouseRect
	ranges := sourceDisplayRanges(m.tab(), source)
	for _, span := range m.contentLayout.textSpans {
		if span.ref != ref || span.source != source.text {
			continue
		}
		for _, r := range ranges {
			rect := sourceSpanRect(span, r)
			if span.clipRight > 0 {
				rect.left, rect.right = max(rect.left, span.clipLeft), min(rect.right, span.clipRight)
			}
			rect.translate(left, top-m.contentViewport.YOffset())
			if rect.top >= top && rect.bottom <= bottom {
				rect.right = min(rect.right, right)
				// The destination tip can cover a continuation of the label.
				tip := layout.linkTip
				if rect.top == tip.top && rect.left < tip.right+1 && rect.right > tip.left-2 {
					before, after := rect, rect
					before.right, after.left = min(rect.right, tip.left-2), max(rect.left, tip.right+1)
					rects = append(rects, before, after)
				} else {
					rects = append(rects, rect)
				}
			}
		}
	}
	m.flashCopiedRegions(screen, rects)
}

func (m *AppModel) flashCodeCopy(ref lineRef, story bool) {
	if !m.copyFeedbackEnabled() {
		return
	}
	left, top, right, bottom := m.contentBounds()
	offset, layout, tab := m.contentViewport.YOffset(), &m.contentLayout, m.tab()
	if story {
		left, top, right, bottom = m.commentBounds()
		left += paneHorizontalPadding
		offset, layout, tab = m.story.viewport.YOffset(), &m.story.layout, &m.story.tab
	}
	opening := tab.markdownParsedLine(ref.line, ref.side == "old")
	if opening == nil {
		return
	}
	var rects []mouseRect
	for _, span := range layout.textSpans {
		if span.ref.side != ref.side || span.ref.line <= ref.line || span.row < offset || span.row >= offset+bottom-top {
			continue
		}
		line := tab.markdownParsedLine(span.ref.line, ref.side == "old")
		if line == nil || line.fenceOpening != ref.line || line.fenceEdge.width != 0 {
			continue
		}
		x, end := layout.gutter+span.panelInset+opening.fenceInset(), right-left-span.panelInset-1
		if span.row < len(layout.columns) {
			if split := layout.columns[span.row].split; split > 0 {
				if span.column == 0 {
					end = split - span.panelInset - 1
				} else {
					x += split + 3
				}
			}
		}
		y := top + span.row - offset
		rects = append(rects, mouseRect{left: left + x, right: left + end, top: y, bottom: y + 1})
	}
	screen, _ := m.renderReviewScreen()
	m.flashCopiedRegions(screen, rects)
}

func (m *AppModel) flashSelectedText() {
	if !m.copyFeedbackEnabled() {
		return
	}
	left, top, right, bottom := m.contentBounds()
	offset, selection, layout := m.contentViewport.YOffset(), m.textSelection, &m.contentLayout
	if m.story.selection.hasText() {
		left, top, right, bottom = m.commentBounds()
		left += paneHorizontalPadding
		offset, selection, layout = m.story.viewport.YOffset(), m.story.selection, &m.story.layout
	}
	rects := selection.visibleRects(layout.textSpans)
	for i := range rects {
		rect := &rects[i]
		rect.translate(left, top-offset)
		rect.left, rect.right = max(left, rect.left), min(right, rect.right)
		rect.top, rect.bottom = max(top, rect.top), min(bottom, rect.bottom)
	}
	screen, _ := m.renderReviewScreen()
	m.flashCopiedRegions(screen, rects)
}
