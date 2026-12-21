package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

type tableHoverTarget struct {
	area         tableResizeArea
	tab          *FileTab
	block        *horizontalBlockViewport
	line, column int
	marker       mouseRect
}

// The marker occupies the leading padding column of the cell's first
// physical row, even when the pointer is over a continuation row.
func (m *AppModel) tableHoverTarget() (tableHoverTarget, bool) {
	if m.tableHover == nil || m.modal != noModal || m.linkNav != nil ||
		m.activePaneSearch() != nil || m.resizeStart != nil {
		return tableHoverTarget{}, false
	}
	if resize := m.tableResize; resize != nil {
		if resize.dragging || resize.selectDrag || resize.textDrag {
			return tableHoverTarget{}, false
		}
	} else if m.rangeSelecting() {
		return tableHoverTarget{}, false
	}
	mouse := *m.tableHover
	area := tableContents
	if m.folder.pane != nil {
		area = tableFolder
	}
	left, top, right, bottom := m.tableMouseBounds(area)
	if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
		area = tableStory
		left, top, right, bottom = m.tableMouseBounds(area)
		if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
			return tableHoverTarget{}, false
		}
	}
	tab, layout := m.tableResizeView(area)
	if tab == nil || layout == nil || tab.selecting {
		return tableHoverTarget{}, false
	}
	offset := m.contentViewport.YOffset()
	switch area {
	case tableFolder:
		offset = m.folder.pane.contentViewport.YOffset()
	case tableStory:
		offset = m.story.viewport.YOffset()
	}
	x, row := mouse.X-left, mouse.Y-top+offset
	if row < 0 || row >= len(layout.rows) {
		return tableHoverTarget{}, false
	}
	target := layout.rows[row]
	block := layout.horizontalBlockAtLine(target.line)
	if target.annotation || target.side != "" || block == nil || len(block.tableWidths) == 0 || tab.markdownSourceAt(target.line, false) {
		return tableHoverTarget{}, false
	}
	for i, span := range layout.textSpans {
		if span.row != row || span.tableCell == 0 || span.ref.side != "" || x < max(span.left, span.clipLeft) || x >= min(span.right, span.clipRight) {
			continue
		}
		// Table spans are grouped by cell across its wrapped rows.
		first := i
		for first > 0 && sameTableCell(layout.textSpans[first-1], span) {
			first--
		}
		markerX, markerY := left+span.left+1, top+layout.textSpans[first].row-offset
		if markerX < left+span.clipLeft || markerX >= min(right, left+span.clipRight) || markerY < top || markerY >= bottom {
			return tableHoverTarget{}, false
		}
		return tableHoverTarget{
			area: area, tab: tab, block: block, line: span.ref.line, column: span.tableCell - 1,
			marker: mouseRect{left: markerX, right: markerX + 1, top: markerY, bottom: markerY + 1},
		}, true
	}
	return tableHoverTarget{}, false
}

func sameTableCell(a, b contentTextSpan) bool {
	return a.ref == b.ref && a.column == b.column && a.tableCell == b.tableCell
}

func (m *AppModel) renderTableHover(screen string) string {
	target, ok := m.tableHoverTarget()
	if !ok {
		return screen
	}
	rows := strings.Split(screen, "\n")
	x, y := target.marker.left, target.marker.top
	if y >= len(rows) {
		return screen
	}
	cells := terminalRowCells(rows[y], 0)
	if cell := cells.At(x); cell != nil && cell.Content == " " {
		cell.Content = "▸"
		cell.Style.Fg = readableDiffForeground(textColors.cyan, cell.Style.Bg)
		rows[y] = cells.Render()
	}
	return strings.Join(rows, "\n")
}

func (m *AppModel) activateTableHover(mouse tea.Mouse) bool {
	if mouse.Button != tea.MouseLeft {
		return false
	}
	target, ok := m.tableHoverTarget()
	if !ok || !target.marker.contains(mouse) {
		return false
	}
	screen, _ := m.renderReviewScreen()
	rows := strings.Split(screen, "\n")
	if target.marker.top >= len(rows) {
		return false
	}
	cells := terminalRowCells(rows[target.marker.top], 0)
	if cell := cells.At(target.marker.left); cell == nil || cell.Content != "▸" {
		return false
	}
	m.flashActionRegions(screen, []mouseRect{target.marker})
	mouse.Button = tea.MouseNone
	m.tableHover = &mouse
	if m.tableResize != nil {
		m.leaveTableMode()
	} else {
		m.enterTableMode(target.area, target.tab, target.block, target.line, target.column)
	}
	return true
}
