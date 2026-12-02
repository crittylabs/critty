package tui

import (
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v2/internal/icons"
)

func (m AppModel) renderTabLabel(style lipgloss.Style, label string) string {
	width := style.GetWidth()
	if width > 0 && width < 3 {
		return inlineBackground(style, style.Render(label))
	}
	body := style.Padding(0)
	if width > 0 {
		body = body.Width(width - 2)
	}
	edge := lipgloss.NewStyle().Foreground(style.GetBackground())
	return edge.Render(m.icons.Edge(icons.TabLeft)) +
		inlineBackground(body, body.Render(label)) +
		edge.Render(m.icons.Edge(icons.TabRight))
}

// Keep the badge against the outer edge. Spare cells remain a clickable gap.
func (m AppModel) renderTabOverflow(count, width int, left bool) string {
	label := "+" + strconv.Itoa(count)
	style := inactiveTabStyle.Padding(0)
	edge := lipgloss.NewStyle().Foreground(style.GetBackground())
	badge := style.Render(label)
	if width >= len(label)+2 {
		badge = edge.Render(m.icons.Edge(icons.PillLeft)) + badge + edge.Render(m.icons.Edge(icons.PillRight))
	} else if width < len(label) {
		arrow := "↦"
		if left {
			arrow = "↤"
		}
		badge = style.Render(arrow)
	}
	gap := strings.Repeat(" ", max(0, width-lipgloss.Width(badge)))
	if left {
		return badge + gap
	}
	return gap + badge
}

type tabBarItem struct {
	text        string
	left, width int
	target      int
	overflow    bool
}

// tabBarItems is shared by rendering and mouse targeting.  Overflow controls
// stay at the pane edges; spare space previews the next hidden tab or extends
// the control when a meaningful preview cannot fit.
func (m *AppModel) tabBarItems() []tabBarItem {
	labels := m.tabLabels()
	capacity := max(0, m.contentPaneWidth()-4)
	if len(labels) == 0 || capacity == 0 {
		return nil
	}
	shares := min(len(labels), 4)
	maximum := max(1, (capacity-shares+1)/shares)
	widthAt := func(i int) int {
		if labels[i].rendered != "" {
			return labels[i].width
		}
		limit := maximum
		if i == m.activeTab {
			limit = max(limit, min(capacity, m.minimumTabWidth(labels, i)))
		}
		labels[i].rendered = m.renderTabWithin(labels, i, limit, false)
		labels[i].width = lipgloss.Width(labels[i].rendered)
		return labels[i].width
	}
	overflowWidth := func(count int) int {
		if count == 0 {
			return 0
		}
		return len(strconv.Itoa(count)) + 3
	}
	rangeWidth := func(start, end, width int) int {
		if start > 0 {
			width += overflowWidth(start) + 1
		}
		if end < len(labels) {
			width += overflowWidth(len(labels)-end) + 1
		}
		return width
	}
	// Stop measuring once even the tabs alone exceed the pane.  Large reviews
	// cannot fit their inter-tab gaps, so only the active window needs rendering.
	start, end := 0, len(labels)
	coreWidth := len(labels) - 1
	for i := 0; i < len(labels) && coreWidth <= capacity; i++ {
		coreWidth += widthAt(i)
	}
	if coreWidth > capacity {
		start, end = m.activeTab, m.activeTab+1
		coreWidth = widthAt(m.activeTab)
		for {
			expanded := false
			if start > 0 && rangeWidth(start-1, end, coreWidth+widthAt(start-1)+1) <= capacity {
				coreWidth += widthAt(start-1) + 1
				start--
				expanded = true
			}
			if end < len(labels) && rangeWidth(start, end+1, coreWidth+widthAt(end)+1) <= capacity {
				coreWidth += widthAt(end) + 1
				end++
				expanded = true
			}
			if !expanded {
				break
			}
		}
	}
	leftWidth, rightWidth := overflowWidth(start), overflowWidth(len(labels)-end)
	overflows := 0
	if leftWidth > 0 {
		overflows++
	}
	if rightWidth > 0 {
		overflows++
	}
	var items []tabBarItem
	x := 2
	appendItem := func(text string, target int, overflow bool) {
		width := lipgloss.Width(text)
		items = append(items, tabBarItem{text: text, left: x, width: width, target: target, overflow: overflow})
		x += width + 1
	}
	if capacity < 2*overflows+1 {
		appendItem(m.renderTabWidth(labels, m.activeTab, capacity), m.activeTab, false)
		return items
	}
	minimumActive := min(labels[m.activeTab].width, m.minimumTabWidth(labels, m.activeTab))
	budget := max(overflows, capacity-coreWidth+labels[m.activeTab].width-minimumActive-overflows)
	leftWidth, rightWidth = fitTabOverflowWidths(leftWidth, rightWidth, budget)
	activeWidth := min(labels[m.activeTab].width, capacity-coreWidth+labels[m.activeTab].width-leftWidth-rightWidth-overflows)
	coreWidth += activeWidth - labels[m.activeTab].width
	extra := capacity - coreWidth - leftWidth - rightWidth - overflows
	leftExtra, rightExtra := 0, 0
	switch {
	case leftWidth > 0 && rightWidth > 0:
		leftExtra, rightExtra = extra/2, extra-extra/2
		if extra >= 5 {
			leftPreview := labels[start-1].width > 4
			rightPreview := labels[end].width > 4
			if leftPreview && !rightPreview {
				leftExtra, rightExtra = extra, 0
			} else if rightPreview && (!leftPreview || extra < 10) {
				leftExtra, rightExtra = 0, extra
			}
		}
	case leftWidth > 0:
		leftExtra = extra
	case rightWidth > 0:
		rightExtra = extra
	}
	if leftWidth > 0 {
		preview := partialTabWidth(leftExtra, labels[start-1].width)
		leftWidth += leftExtra
		if preview > 0 {
			leftWidth -= preview + 1
		}
		appendItem(m.renderTabOverflow(start, leftWidth, true), start-1, true)
		if preview > 0 {
			appendItem(m.renderTabWidth(labels, start-1, preview), start-1, false)
		}
	}
	for i := start; i < end; i++ {
		text := labels[i].rendered
		if i == m.activeTab && activeWidth < labels[i].width {
			text = m.renderTabWidth(labels, i, activeWidth)
		}
		appendItem(text, i, false)
	}
	if rightWidth > 0 {
		preview := partialTabWidth(rightExtra, labels[end].width)
		rightWidth += rightExtra
		if preview > 0 {
			rightWidth -= preview + 1
			appendItem(m.renderTabWidth(labels, end, preview), end, false)
		}
		appendItem(m.renderTabOverflow(len(labels)-end, rightWidth, false), end, true)
	}
	return items
}

// The current filename takes priority over neighboring tabs and overflow labels.
func (m *AppModel) minimumTabWidth(labels []tabLabel, i int) int {
	name := strings.TrimSuffix(labels[i].text, labels[i].suffix)
	if labels[i].path != "" {
		name = filepath.Base(labels[i].path)
	}
	width := lipgloss.Width(name+labels[i].suffix) + m.tabStyle(i).GetHorizontalFrameSize()
	if m.tabs[i].unread {
		width += lipgloss.Width(m.tabs[i].unreadMarker())
	}
	return width
}

func fitTabOverflowWidths(left, right, budget int) (int, int) {
	if left+right <= budget {
		return left, right
	}
	if left == 0 {
		return 0, budget
	}
	if right == 0 {
		return budget, 0
	}
	left = min(left, (budget+1)/2)
	right = min(right, budget-left)
	return budget - right, right
}

// A preview needs padding, at least one filename cell, an ellipsis, and a gap.
func partialTabWidth(extra, natural int) int {
	if extra < 5 || natural <= 4 {
		return 0
	}
	return min(extra-1, natural-1)
}
