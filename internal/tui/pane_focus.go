package tui

import tea "charm.land/bubbletea/v2"

type paneFocus struct {
	pane    pane
	outline bool
}

func (m *AppModel) activePaneSearch() *AppModel {
	if m.isearch.active {
		return m
	}
	if p := m.folder.pane; p != nil && p.isearch.active {
		return p
	}
	if p := m.story.viewer; p != nil && p.isearch.active {
		return p
	}
	return nil
}

func (m *AppModel) currentPaneFocus() paneFocus {
	return paneFocus{pane: m.focused, outline: m.focused == commentPane && m.sidebarView == filesView && m.outline.focused}
}

func (m *AppModel) canFocusPane(target paneFocus, searching bool) bool {
	switch target.pane {
	case commitPane:
		return m.comparison.active()
	case contentPane:
		return !searching || len(m.tabs) > 0 || m.browser != nil || m.folder.pane != nil
	case commentPane:
		if !m.sidebarVisible() {
			return false
		}
		if target.outline {
			return m.sidebarView == filesView && m.outline.viewport.Height() > 0
		}
		if m.sidebarView == filesView {
			return !m.singleFileView()
		}
		return !searching || (m.sidebarView == commentsView || m.sidebarView == storyView) && len(m.tabs) > 0
	default:
		return false
	}
}

func (m *AppModel) movePaneFocus(direction string) tea.Cmd {
	current := m.currentPaneFocus()
	contents := paneFocus{pane: contentPane}
	sidebar := paneFocus{pane: commentPane}
	outline := paneFocus{pane: commentPane, outline: true}
	searching := m.activePaneSearch() != nil
	switch {
	case direction == "right" && current == contents:
		if m.canFocusPane(sidebar, searching) {
			return m.focusPane(sidebar)
		}
		return m.focusPane(outline)
	case direction == "left" && current.pane == commentPane:
		return m.focusPane(contents)
	case direction == "up" && current == outline && m.canFocusPane(sidebar, searching):
		return m.focusPane(sidebar)
	case direction == "up" && current.pane != commitPane:
		return m.focusPane(paneFocus{pane: commitPane})
	case direction == "down" && current.pane == commitPane:
		return m.focusPane(contents)
	case direction == "down" && current == sidebar:
		return m.focusPane(outline)
	default:
		return nil
	}
}

func (m *AppModel) paneFocusAt(mouse tea.Mouse) (paneFocus, bool) {
	left, top, right, bottom := m.contentBounds()
	if (mouseRect{left: left, top: top, right: right, bottom: bottom}).contains(mouse) {
		return paneFocus{pane: contentPane}, true
	}
	if m.comparison.active() {
		end := top - m.tabBarHeight()
		start := end - m.visibleCommitRows() - 2
		if mouse.Y >= start && mouse.Y < end && mouse.X >= 0 && mouse.X < m.width {
			return paneFocus{pane: commitPane}, true
		}
	}
	left, top, right, bottom = m.commentBounds()
	if (mouseRect{left: left, top: top, right: right, bottom: bottom}).contains(mouse) {
		outline := m.sidebarView == filesView && m.outline.viewport.Height() > 0 &&
			(m.singleFileView() || mouse.Y-top > m.fileTree.viewport.Height())
		return paneFocus{pane: commentPane, outline: outline}, true
	}
	return paneFocus{}, false
}

func (m *AppModel) focusPane(destination paneFocus) tea.Cmd {
	search := m.activePaneSearch()
	origin := m.currentPaneFocus()
	if destination == origin || !m.canFocusPane(destination, search != nil) {
		return nil
	}
	if search == nil {
		m.applyPaneFocus(destination)
		return nil
	}

	state, input := search.isearch, search.isearchInput
	if state.editing {
		search.isearch.editing = false
		search.isearchInput.Blur()
	}
	search.endISearch(true, false)
	if search == m.story.viewer {
		m.syncStoryViewer()
	}
	// A cross-file search preview can show an outline that the origin lacks.
	if !m.canFocusPane(destination, true) {
		destination = origin
	}
	m.applyPaneFocus(destination)

	target := m
	if m.focused == contentPane && m.folder.pane != nil {
		target = m.folder.pane
	} else if m.storyFocused() {
		if p := m.storyViewer(); p != nil {
			target = p
		}
	}
	target.isearch.isearchOptions = state.isearchOptions
	if target == m.folder.pane {
		m.startFolderISearch(state.forward)
	} else {
		target.startISearch(state.forward)
	}
	target.isearch.query, target.isearch.history, target.isearch.ring = state.query, state.history, state.ring
	if state.editing {
		target.isearchInput = input
		target.isearch.editing = true
		target.refreshISearchLayout()
		target.refreshISearchContent()
		return target.isearchInput.Focus()
	}
	target.isearchFromOrigin()
	return nil
}

func (m *AppModel) applyPaneFocus(target paneFocus) {
	if target.pane == commitPane {
		m.focusCommitPanel()
		return
	}
	if m.focused == commitPane {
		m.clearCommitSelection()
	}
	m.focused = target.pane
	if target.pane == commentPane && m.sidebarView == filesView {
		m.outline.focused = target.outline
	}
	m.recalculateLayout()
	m.updateCommentSidebar()
	m.rebuildContent()
	m.renderFileTree()
	m.renderOutline()
}
