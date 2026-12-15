package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

type tableWidthKey struct {
	origin markdownLineOrigin
	header string
}

func (t *FileTab) tableWidthKey(line int) tableWidthKey {
	return tableWidthKey{t.markdownOrigin(line), t.doc.Lines[line-1]}
}

type tableResizeArea uint8

const (
	tableContents tableResizeArea = iota
	tableFolder
	tableStory
)

type tableDivider struct {
	area   tableResizeArea
	path   string
	key    tableWidthKey
	column int
}

const tableDoubleClickInterval = 400 * time.Millisecond

type tableDividerClick struct {
	tableDivider
	x, y int
	at   time.Time
}

type tableResize struct {
	tableDivider
	dragging    bool
	doubleClick bool
	moved       bool
	x, y, width int
	initial     []int
	offset      int
}

func (block *horizontalBlockViewport) columnDivider(column int) int {
	x := 0
	for _, width := range block.tableWidths[:column+1] {
		x += width + 3
	}
	return x
}

func (m *AppModel) tableResizeView(area tableResizeArea) (*FileTab, *renderedContentLayout) {
	switch area {
	case tableStory:
		if m.sidebarView == storyView && m.sidebarVisible() && m.story.tab.doc != nil {
			return &m.story.tab, &m.story.layout
		}
	case tableFolder:
		if p := m.folder.pane; p != nil && len(p.tabs) > 0 {
			return p.tab(), &p.contentLayout
		}
	default:
		if len(m.tabs) > 0 && m.folder.pane == nil {
			return m.tab(), &m.contentLayout
		}
	}
	return nil, nil
}

func (m *AppModel) startTableResizeDrag(mouse tea.Mouse) bool {
	left, top, right, bottom := m.contentBounds()
	area, offset := tableContents, m.contentViewport.YOffset()
	if mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
		if p := m.folder.pane; p != nil {
			area, offset = tableFolder, p.contentViewport.YOffset()
		}
	} else {
		area, offset = tableStory, m.story.viewport.YOffset()
		left, top, right, bottom = m.commentBounds()
		left += paneHorizontalPadding
		if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
			return false
		}
	}
	tab, layout := m.tableResizeView(area)
	y := mouse.Y - top + offset
	if tab == nil || tab.selecting || m.rangeSelecting() || y < 0 || y >= len(layout.rows) {
		return false
	}
	target := layout.rows[y]
	block := layout.horizontalBlockAtLine(target.line)
	x := mouse.X - left
	if target.annotation || target.side != "" || tab.markdownSourceAt(target.line, false) ||
		block == nil || x < block.left || x >= block.left+block.window.width {
		return false
	}
	position := x - block.left + block.window.offset
	divider := 0
	for col, width := range block.tableWidths {
		divider += width + 3
		if position != divider {
			continue
		}
		if area == tableStory {
			m.focused = commentPane
		} else if area == tableFolder {
			m.focusFolderPreview(contentPane)
		} else {
			m.focused = contentPane
		}
		target := tableDivider{area: area, path: tab.path, key: tab.tableWidthKey(block.startLine), column: col}
		last := m.tableClick
		m.tableClick = tableDividerClick{}
		m.tableResize = &tableResize{
			tableDivider: target, dragging: true, x: mouse.X, y: mouse.Y, width: block.tableWidths[col],
			doubleClick: last.tableDivider == target && last.x == mouse.X && last.y == mouse.Y &&
				time.Since(last.at) <= tableDoubleClickInterval,
		}
		m.reflowTableResize(area)
		return true
	}
	return false
}

func (m *AppModel) startKeyboardTableResize() tea.Cmd {
	area, line := tableContents, 0
	switch m.focused {
	case contentPane:
		if m.folder.pane != nil {
			area = tableFolder
		}
	case commentPane:
		area, line = tableStory, m.story.sourceLine(m.story.cursor)
	default:
		return m.flashWarning("Move to a Markdown table to resize its columns.")
	}
	tab, layout := m.tableResizeView(area)
	if tab != nil && !tab.selecting && tab.cursorSide == "" && !tab.cursorOnAnnotation {
		if area != tableStory {
			line = tab.cursorLine
		}
		if block := layout.horizontalBlockAtLine(line); block != nil && len(block.tableWidths) > 0 && !tab.markdownSourceAt(line, false) {
			key := tab.tableWidthKey(block.startLine)
			m.tableResize = &tableResize{tableDivider: tableDivider{area: area, path: tab.path, key: key},
				initial: tab.tableColumnWidths[key], offset: block.window.offset}
			m.reflowTableResize(area)
			m.revealTableResizeDivider()
			return nil
		}
	}
	return m.flashWarning("Move to a Markdown table to resize its columns.")
}

func (m *AppModel) resizingTable() (*FileTab, *horizontalBlockViewport) {
	resize := m.tableResize
	tab, layout := m.tableResizeView(resize.area)
	if tab == nil || tab.path != resize.path {
		return nil, nil
	}
	line := tab.markdownDisplayLineAt(resize.key.origin)
	block := layout.horizontalBlockAtLine(line)
	if block == nil || block.startLine != line || resize.column >= len(block.tableWidths) || tab.tableWidthKey(line) != resize.key {
		return nil, nil
	}
	return tab, block
}

func (m *AppModel) handleTableResizeInput(msg tea.Msg) bool {
	resize := m.tableResize
	if resize.dragging {
		switch input := msg.(type) {
		case tea.MouseMotionMsg:
			if input.Button == tea.MouseLeft {
				m.dragTableColumn(input.Mouse())
			}
			return true
		case tea.MouseReleaseMsg:
			if input.Button == tea.MouseLeft {
				m.dragTableColumn(input.Mouse())
				if !resize.moved {
					if resize.doubleClick {
						if tab, block := m.resizingTable(); block != nil {
							m.setTableColumnWidth(tab, block, block.naturalColumnWidth(resize.column))
						}
					} else {
						m.tableClick = tableDividerClick{resize.tableDivider, resize.x, resize.y, time.Now()}
					}
				}
				m.tableResize = nil
				m.reflowTableResize(resize.area)
			}
			return true
		case tea.BlurMsg, tea.WindowSizeMsg, tea.MouseClickMsg, tea.KeyPressMsg:
			m.tableResize = nil
			m.reflowTableResize(resize.area)
		}
		return false
	}
	switch input := msg.(type) {
	case tea.KeyPressMsg:
		m.resizeTableKey(input.String())
		return true
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg, tea.MouseWheelMsg, tea.PasteMsg:
		return true
	default:
		return false
	}
}

func (m *AppModel) dragTableColumn(mouse tea.Mouse) {
	resize := m.tableResize
	resize.moved = resize.moved || mouse.X != resize.x || mouse.Y != resize.y
	if !resize.moved {
		return
	}
	tab, block := m.resizingTable()
	if block != nil {
		size := max(minTableCellWidth, resize.width+min(max(mouse.X, 0), m.width-1)-resize.x)
		if block.tableWidths[resize.column] != size {
			m.setTableColumnWidth(tab, block, size)
		}
	}
}

func (block *horizontalBlockViewport) naturalColumnWidth(column int) int {
	return max(minTableCellWidth, block.tableNaturalWidths[column])
}

func (m *AppModel) resizeTableKey(key string) {
	resize := m.tableResize
	tab, block := m.resizingTable()
	if block == nil {
		m.tableResize = nil
		m.reflowTableResize(resize.area)
		return
	}
	switch key {
	case "enter":
		m.tableResize = nil
	case "ctrl+g", "ctrl+c", "esc":
		tab.setTableWidths(resize.key, resize.initial)
		tab.setHorizontalOffset(block.startLine, resize.offset)
		m.tableResize = nil
	case "tab", "alt+t":
		resize.column = (resize.column + 1) % len(block.tableWidths)
	case "shift+tab":
		resize.column = (resize.column + len(block.tableWidths) - 1) % len(block.tableWidths)
	case "left", "right", "=", "0":
		size := block.tableWidths[resize.column]
		switch key {
		case "right":
			size++
		case "left":
			if size <= minTableCellWidth {
				return
			}
			size--
		case "=":
			size = block.naturalColumnWidth(resize.column)
		case "0":
			size = 0
		}
		m.setTableColumnWidth(tab, block, size)
		m.revealTableResizeDivider()
		return
	default:
		return
	}
	m.reflowTableResize(resize.area)
	if m.tableResize != nil {
		m.revealTableResizeDivider()
	}
}

func (m *AppModel) setTableColumnWidth(tab *FileTab, block *horizontalBlockViewport, size int) {
	resize := m.tableResize
	widths := make([]int, len(block.tableWidths))
	copy(widths, tab.tableColumnWidths[resize.key])
	if widths[resize.column] == size {
		return
	}
	widths[resize.column] = size
	tab.setTableWidths(resize.key, widths)
	m.reflowTableResize(resize.area)
}

func (t *FileTab) setTableWidths(key tableWidthKey, widths []int) {
	if !slices.ContainsFunc(widths, func(width int) bool { return width > 0 }) {
		delete(t.tableColumnWidths, key)
		return
	}
	if t.tableColumnWidths == nil {
		t.tableColumnWidths = make(map[tableWidthKey][]int)
	}
	t.tableColumnWidths[key] = widths
}

func (m *AppModel) revealTableResizeDivider() {
	tab, block := m.resizingTable()
	if block == nil {
		return
	}
	x := block.columnDivider(m.tableResize.column)
	if offset := block.window.reveal(x, x+1); offset != block.window.offset {
		tab.setHorizontalOffset(block.startLine, offset)
		m.reflowTableResize(m.tableResize.area)
	}
}

func (m *AppModel) reflowTableResize(area tableResizeArea) {
	switch area {
	case tableStory:
		m.layoutStory()
	case tableFolder:
		if p := m.folder.pane; p != nil {
			p.tableResize = m.tableResize
			attention := p.captureDiffAttention()
			p.rebuildContent()
			p.restoreDiffAttention(attention)
			p.tableResize = nil
		}
	default:
		attention := m.captureDiffAttention()
		m.rebuildContent()
		m.restoreDiffAttention(attention)
	}
}

func (m *AppModel) tableResizeDivider(tab *FileTab, table *tableBlock) int {
	resize := m.tableResize
	if resize != nil && !(resize.area == tableStory && m.story.document != nil) &&
		resize.path == tab.path && resize.column < len(table.viewport.tableWidths) &&
		resize.key == tab.tableWidthKey(table.startLine) {
		return table.viewport.columnDivider(resize.column)
	}
	return 0
}
