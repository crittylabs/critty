package tui

import (
	"time"

	"charm.land/bubbles/v2/key"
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

func (m AppModel) canResizeCommit() bool {
	return m.comparison.active() && m.maxCommitRows() > minCommitRows
}

func (m AppModel) canResizeSidebar() bool {
	return (len(m.tabs) > 0 || m.browser != nil) && m.sidebarVisible() &&
		m.width-minFilePaneWidth > m.sidebarMinimumWidth()
}

func (m AppModel) paneBorder(target pane) lipgloss.Border {
	border := lipgloss.RoundedBorder()
	drag := m.paneResize.divider
	if m.scrollDrag != nil {
		drag = noDivider
	}
	if target == commitPane {
		if drag == commitDivider || m.resizeStart != nil && m.canResizeCommit() {
			border.Bottom = "╌"
		}
	} else if drag == sidebarDivider || m.resizeStart != nil && m.focused != commitPane && m.canResizeSidebar() {
		if target == contentPane {
			border.Right = "┆"
		} else {
			border.Left = "┆"
		}
	}
	return border
}

func (m *AppModel) startPaneResize(mouse tea.Mouse) bool {
	m.paneResize = paneResizeDrag{}
	if m.canResizeCommit() && mouse.X >= 0 && mouse.X < m.width && mouse.Y == m.headerHeight()-1 {
		m.paneResize = paneResizeDrag{divider: commitDivider, origin: mouse.Y, size: m.visibleCommitRows(), view: &cachedView{}}
		return true
	}
	if !m.canResizeSidebar() {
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
		m.resizeCommit(drag.size + mouse.Y - drag.origin)
	case sidebarDivider:
		m.resizeSidebar(drag.size + drag.origin - mouse.X)
	}
}

func (m *AppModel) resizeCommit(rows int) {
	if !m.canResizeCommit() {
		return
	}
	rows = max(minCommitRows, min(m.maxCommitRows(), rows))
	if rows != m.visibleCommitRows() {
		m.paneSizes.commitRows = rows
		m.moveCommitCursor(0)
	}
}

func (m *AppModel) resizeSidebar(width int) {
	if !m.canResizeSidebar() {
		return
	}
	width = max(m.sidebarMinimumWidth(), min(m.width-minFilePaneWidth, width))
	if width != m.commentPanelWidth() {
		m.setSidebarWidth(width)
	}
}

func (m *AppModel) setSidebarWidth(width int) {
	attention := m.captureDiffAttention()
	m.paneSizes.sidebarWidth = width
	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
	m.restoreDiffAttention(attention)
}

func (m *AppModel) startKeyboardResize() tea.Cmd {
	if !m.canResizeCommit() && (m.focused == commitPane || !m.canResizeSidebar()) {
		return m.flashWarning("No movable border for this pane.")
	}
	m.paneResize = paneResizeDrag{}
	sizes := m.paneSizes
	m.resizeStart = &sizes
	return nil
}

func (m *AppModel) resizeKey(msg tea.KeyPressMsg) {
	switch {
	case key.Matches(msg, keys.Confirm):
		m.resizeStart = nil
	case key.Matches(msg, keys.CancelSelection, keys.Cancel):
		sizes := *m.resizeStart
		m.resizeStart = nil
		if m.paneSizes.commitRows != sizes.commitRows {
			m.paneSizes.commitRows = sizes.commitRows
			m.moveCommitCursor(0)
		}
		if m.paneSizes.sidebarWidth != sizes.sidebarWidth {
			m.setSidebarWidth(sizes.sidebarWidth)
		}
	case m.focused != commitPane && key.Matches(msg, keys.HorizontalLeft):
		m.resizeSidebar(m.commentPanelWidth() + 1)
	case m.focused != commitPane && key.Matches(msg, keys.HorizontalRight):
		m.resizeSidebar(m.commentPanelWidth() - 1)
	case m.comparison.active() && key.Matches(msg, keys.Down):
		m.resizeCommit(m.visibleCommitRows() + 1)
	case m.comparison.active() && key.Matches(msg, keys.Up):
		m.resizeCommit(m.visibleCommitRows() - 1)
	}
}
