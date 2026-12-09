package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *AppModel) sidebarSearchTarget() isearchTarget {
	if m.focused == commentPane && m.sidebarVisible() {
		switch m.sidebarView {
		case filesView:
			if m.outline.focused {
				return searchOutline
			}
			return searchFileTree
		case commentsView:
			return searchComments
		}
	}
	return searchFiles
}

func (target isearchTarget) sidebar() bool {
	return target == searchFileTree || target == searchOutline || target == searchComments
}

func (m *AppModel) searchViewport(target isearchTarget) *viewport.Model {
	switch target {
	case searchFileTree:
		return &m.fileTree.viewport
	case searchOutline:
		return &m.outline.viewport
	default:
		return &m.commentViewport
	}
}

func (m *AppModel) sidebarSearchOrigin(target isearchTarget) int {
	switch target {
	case searchFileTree:
		return m.fileTree.cursor
	case searchOutline:
		return m.outline.active
	default:
		origin := 0
		for row, item := range m.sidebarTargets {
			if item == m.tab().sidebarCursor {
				origin = row
				if m.isearch.forward {
					break
				}
			}
		}
		return origin
	}
}

func (m *AppModel) sidebarSearchLines() []string {
	var lines []string
	switch m.isearch.target {
	case searchFileTree:
		for i := range m.fileTree.rows {
			lines = append(lines, ansi.Strip(m.treeRowText(i)))
		}
	case searchOutline:
		for _, heading := range m.outline.rows {
			lines = append(lines, ansi.Strip(heading.displayLabel(m.icons, lipgloss.NewStyle(), nil)))
		}
	case searchComments:
		rows := strings.Split(m.commentViewport.GetContent(), "\n")
		for _, row := range rows[:min(len(rows), len(m.sidebarTargets))] {
			lines = append(lines, ansi.Strip(row))
		}
	}
	return lines
}

// Search previews scroll the pane. Only accepting a hit navigates the source.
func (m *AppModel) revealSidebarSearch() {
	s := &m.isearch
	v := m.searchViewport(s.target)
	row := s.match.index
	v.SetYOffset(max(row-max(1, v.Height())+1, min(row, v.YOffset())))
}

func (m *AppModel) acceptSidebarSearch() {
	s := &m.isearch
	row := s.match.index
	switch s.target {
	case searchFileTree:
		m.setTreeCursor(row)
		m.scrollToTreeCursor()
	case searchOutline:
		m.jumpOutline(row)
	case searchComments:
		if item, ok := m.sidebarMouseTarget(row); ok {
			// Preserve the matched row when the expanded search view returns
			// to the ordinary, independently scrollable thread.
			first := row
			for first > 0 && m.sidebarTargets[first-1] == item {
				first--
			}
			m.selectSidebarItem(item)
			t := m.tab()
			id := t.sidebarItems[item].id
			delete(t.foldedComments, id)
			m.updateCommentSidebar()
			key := threadViewKey{path: t.path, id: id, sidebar: true}
			if scroll, ok := m.threadScrolls[key]; ok && scroll.maxOffset > 0 {
				scroll.offset = min(scroll.maxOffset, max(0, row-first-1))
				scroll.manual = true
				m.threadScrolls[key] = scroll
				m.updateCommentSidebar()
			}
			m.rebuildContent()
			m.scrollToSidebarCursor()
		}
	}
}

// Highlight before truncating tree labels so a match past the right edge
// can be brought into view without moving the gutter.
func (s *isearchState) sidebarHighlight(target isearchTarget, row int, text string, width int) string {
	if !s.active || s.target != target || s.re == nil {
		return text
	}
	plain := ansi.Strip(text)
	locs := s.findMatches(plain)
	current := -1
	if s.found && s.match.index == row {
		current = s.match.ordinal
	}
	text, _ = highlightISearch(text, locs, current)
	if width > 0 && current >= 0 && current < len(locs) {
		loc := locs[current]
		v := horizontalViewport{width: width, contentWidth: ansi.StringWidth(plain)}
		v.offset = v.reveal(ansi.StringWidth(plain[:loc[0]]), ansi.StringWidth(plain[:loc[1]]))
		if v.offset > 0 {
			return v.render(text)
		}
	}
	return text
}

func (m AppModel) commentSidebarView() string {
	view := m.commentViewport.View()
	if !m.isearch.active || m.isearch.target != searchComments || m.isearch.re == nil {
		return view
	}
	lines := strings.Split(view, "\n")
	for i, line := range lines {
		lines[i] = m.isearch.sidebarHighlight(searchComments, m.commentViewport.YOffset()+i, line, 0)
	}
	return strings.Join(lines, "\n")
}
