package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	minFilePaneWidth = diffColumnMinimum + 2 // include the side borders
	minFilePaneRows  = 3
	minCommitRows    = 6
)

type paneSizes struct {
	sidebarWidth int
	commitRows   int
}

type paneDivider uint8

const (
	noDivider paneDivider = iota
	commitDivider
	sidebarDivider
)

type paneResizeDrag struct {
	divider paneDivider
	origin  int
	size    int
	mouse   tea.Mouse
	pending bool
	view    *cachedView
}

type paneResizeFrameMsg struct{ view *cachedView }

func (m AppModel) maxCommitRows() int {
	header, _ := m.renderFileHeader()
	rows := m.height - lipgloss.Height(header) - m.footerHeight() - 2 // Commit borders
	if len(m.tabs) == 0 {
		return rows - 2 // blank line and empty comparison message
	}
	return rows - m.tabBarHeight() - minFilePaneRows - 1 // File tab bar and bottom border
}

func (m *AppModel) startPaneResize(mouse tea.Mouse) bool {
	m.paneResize = paneResizeDrag{}
	if m.comparison.active() && mouse.X >= 0 && mouse.X < m.width && mouse.Y == m.headerHeight()-1 &&
		m.maxCommitRows() > minCommitRows {
		m.paneResize = paneResizeDrag{divider: commitDivider, origin: mouse.Y, size: m.visibleCommitRows(), view: &cachedView{}}
		return true
	}
	if (len(m.tabs) == 0 && m.browser == nil) || !m.sidebarVisible() || m.width-minFilePaneWidth <= m.sidebarMinimumWidth() {
		return false
	}
	_, top, _, bottom := m.contentBounds()
	border := m.contentPaneWidth() - 1
	if mouse.X < border || mouse.X > border+1 || mouse.Y < top-1 || mouse.Y > bottom {
		return false
	}
	m.paneResize = paneResizeDrag{divider: sidebarDivider, origin: mouse.X, size: m.commentPanelWidth(), view: &cachedView{}}
	return true
}

// Render at most one position per frame, using the most recent mouse event.
func (m *AppModel) queuePaneResize(mouse tea.Mouse) tea.Cmd {
	if mouse.Button != tea.MouseLeft {
		return nil
	}
	drag := &m.paneResize
	drag.mouse = mouse
	if drag.pending {
		return nil
	}
	drag.pending = true
	view := drag.view
	return tea.Tick(time.Second/60, func(time.Time) tea.Msg { return paneResizeFrameMsg{view} })
}

func (m *AppModel) resizePane(mouse tea.Mouse) {
	if m.modal != noModal {
		m.paneResize = paneResizeDrag{}
		return
	}
	drag := m.paneResize
	switch drag.divider {
	case commitDivider:
		limit := m.maxCommitRows()
		if !m.comparison.active() || limit <= minCommitRows {
			return
		}
		current := m.visibleCommitRows()
		if mouse.Y == drag.origin && current == drag.size {
			return
		}
		rows := max(minCommitRows, min(limit, drag.size+mouse.Y-drag.origin))
		if rows != current {
			m.paneSizes.commitRows = rows
			m.moveCommitCursor(0)
		}
	case sidebarDivider:
		minimum, limit := m.sidebarMinimumWidth(), m.width-minFilePaneWidth
		if !m.sidebarVisible() || limit <= minimum {
			return
		}
		width := max(minimum, min(limit, drag.size+drag.origin-mouse.X))
		if width != m.commentPanelWidth() {
			attention := m.captureDiffAttention()
			m.paneSizes.sidebarWidth = width
			m.recalculateLayout()
			m.rebuildContent()
			m.updateCommentSidebar()
			m.restoreDiffAttention(attention)
		}
	}
}
