package tui

import (
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v4/internal/icons"
)

func (m AppModel) renderTabLabel(style lipgloss.Style, label string) string {
	return renderTabLabel(m.icons, style, label)
}

func renderTabLabel(symbols icons.Set, style lipgloss.Style, label string) string {
	width := style.GetWidth()
	if width > 0 && width < 3 {
		return inlineBackground(style, style.Render(label))
	}
	body := style.Padding(0)
	if width > 0 {
		body = body.Width(width - 2)
	}
	fill, surface := style.GetBackground(), lipgloss.NewStyle()
	return renderEdge(symbols, icons.TabLeft, fill, surface) +
		inlineBackground(body, body.Render(label)) +
		renderEdge(symbols, icons.TabRight, fill, surface)
}

// Keep the badge against the outer edge. Spare cells remain a clickable gap.
func (m AppModel) renderTabOverflow(count, width int, left bool) string {
	label := "+" + strconv.Itoa(count)
	style := inactiveTabStyle.Padding(0)
	badge := style.Render(label)
	if width >= len(label)+2 {
		badge = m.pillLabel(style, label)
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
	name        mouseRect
}

// tabBarItems is shared by rendering and mouse targeting.  Overflow controls
// stay at the pane edges; spare space previews the next hidden tab or extends
// the control when a meaningful preview cannot fit.
func (m AppModel) tabBarItems() []tabBarItem {
	labels := m.tabLabels()
	if m.folder.pane != nil {
		m.activeTab = m.folderTabIndex()
	}
	capacity := max(0, m.contentPaneWidth()-2)
	if len(labels) == 0 || capacity == 0 {
		return nil
	}
	shares := min(len(labels), 4)
	maximum := max(1, capacity/shares)
	widthAt := func(i int) int {
		if labels[i].rendered != "" {
			return labels[i].width
		}
		limit := maximum
		if i == m.activeTab {
			limit = max(limit, min(capacity, m.minimumTabWidth(labels, i)))
		}
		labels[i].rendered, labels[i].name = m.renderTabWithName(labels, i, limit, false)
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
		return width + overflowWidth(start) + overflowWidth(len(labels)-end)
	}
	// Stop measuring once the tabs exceed the pane. Only the active window
	// and its neighbors need rendering after that.
	start, end := 0, len(labels)
	coreWidth := 0
	for i := 0; i < len(labels) && coreWidth <= capacity; i++ {
		coreWidth += widthAt(i)
	}
	if coreWidth > capacity {
		start, end = m.activeTab, m.activeTab+1
		coreWidth = widthAt(m.activeTab)
		for {
			expanded := false
			if start > 0 && rangeWidth(start-1, end, coreWidth+widthAt(start-1)) <= capacity {
				coreWidth += widthAt(start - 1)
				start--
				expanded = true
			}
			if end < len(labels) && rangeWidth(start, end+1, coreWidth+widthAt(end)) <= capacity {
				coreWidth += widthAt(end)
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
	x := 1
	appendItem := func(text string, target int, overflow bool) {
		width := lipgloss.Width(text)
		items = append(items, tabBarItem{text: text, left: x, width: width, target: target, overflow: overflow})
		x += width
	}
	if capacity < overflows+1 {
		text, name := m.renderTabWithName(labels, m.activeTab, capacity, true)
		appendItem(text, m.activeTab, false)
		items[len(items)-1].name = name
		return items
	}
	minimumActive := min(labels[m.activeTab].width, m.minimumTabWidth(labels, m.activeTab))
	budget := max(overflows, capacity-coreWidth+labels[m.activeTab].width-minimumActive)
	leftWidth, rightWidth = fitTabOverflowWidths(leftWidth, rightWidth, budget)
	activeWidth := min(labels[m.activeTab].width, capacity-coreWidth+labels[m.activeTab].width-leftWidth-rightWidth)
	coreWidth += activeWidth - labels[m.activeTab].width
	extra := capacity - coreWidth - leftWidth - rightWidth
	leftExtra, rightExtra := 0, 0
	switch {
	case leftWidth > 0 && rightWidth > 0:
		leftExtra, rightExtra = extra/2, extra-extra/2
		if extra >= 4 {
			leftPreview := labels[start-1].width > 4
			rightPreview := labels[end].width > 4
			if leftPreview && !rightPreview {
				leftExtra, rightExtra = extra, 0
			} else if rightPreview && (!leftPreview || extra < 8) {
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
		leftWidth += leftExtra - preview
		appendItem(m.renderTabOverflow(start, leftWidth, true), start-1, true)
		if preview > 0 {
			appendItem(m.renderTabWidth(labels, start-1, preview), start-1, false)
		}
	}
	for i := start; i < end; i++ {
		text, name := labels[i].rendered, labels[i].name
		if i == m.activeTab && activeWidth < labels[i].width {
			text, name = m.renderTabWithName(labels, i, activeWidth, true)
		}
		appendItem(text, i, false)
		items[len(items)-1].name = name
	}
	if rightWidth > 0 {
		preview := partialTabWidth(rightExtra, labels[end].width)
		rightWidth += rightExtra - preview
		if preview > 0 {
			appendItem(m.renderTabWidth(labels, end, preview), end, false)
		}
		appendItem(m.renderTabOverflow(len(labels)-end, rightWidth, false), end, true)
	}
	return items
}

// The current filename takes priority over neighboring tabs and overflow labels.
func (m *AppModel) minimumTabWidth(labels []tabLabel, i int) int {
	name := labels[i].text
	if labels[i].path != "" {
		name = filepath.Base(labels[i].path)
	}
	file := labels[i].tab
	width := lipgloss.Width(name) + m.tabStyle(i, labels[i]).GetHorizontalFrameSize()
	if marks := labels[i].indicators.fit(-1); marks != "" {
		width += 1 + lipgloss.Width(marks)
	}
	if file.unread {
		width += lipgloss.Width(file.unreadMarker())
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

// A preview needs space for its edges, part of the filename, and an ellipsis.
func partialTabWidth(extra, natural int) int {
	if extra < 4 || natural <= 4 {
		return 0
	}
	return min(extra, natural-1)
}
