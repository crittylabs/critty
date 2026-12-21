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

// tableResize is the table the user is working on: a divider being dragged,
// or table mode with its focused cell.  Sizing means the arrow keys change
// that column's width instead of moving between columns.
type tableResize struct {
	tableDivider
	dragging    bool
	sizing      bool
	searching   bool
	line        int
	selection   *tableCellSelection
	selectDrag  bool
	textDrag    bool
	doubleClick bool
	moved       bool
	x, y, width int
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
			if p := m.story.viewer; p != nil && m.storyViewerActive() {
				return p.tab(), &p.contentLayout
			}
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

// keyboardTable finds the table at the cursor of the focused pane.
func (m *AppModel) keyboardTable() (tableResizeArea, *FileTab, *horizontalBlockViewport, bool) {
	area, line := tableContents, 0
	switch m.focused {
	case contentPane:
		if m.folder.pane != nil {
			area = tableFolder
		}
	case commentPane:
		area, line = tableStory, m.story.sourceLine(m.story.cursor)
	default:
		return area, nil, nil, false
	}
	tab, layout := m.tableResizeView(area)
	if tab == nil || tab.selecting || tab.cursorSide != "" || tab.cursorOnAnnotation {
		return area, nil, nil, false
	}
	if area != tableStory {
		line = tab.cursorLine
	}
	block := layout.horizontalBlockAtLine(line)
	if block == nil || len(block.tableWidths) == 0 || tab.markdownSourceAt(line, false) {
		return area, nil, nil, false
	}
	return area, tab, block, true
}

// startTableMode focuses the cell at the cursor.
func (m *AppModel) startTableMode() {
	area, tab, block, ok := m.keyboardTable()
	if !ok {
		return
	}
	line, column := tab.cursorLine, 0
	if area == tableStory {
		line = m.story.sourceLine(m.story.cursor)
		m.storyViewer()
	}
	if view := m.tablePane(area); view != nil {
		column = tableColumnAt(tab, line, view.cursorColumn())
	}
	if line == block.startLine+1 {
		line = block.startLine
	}
	m.enterTableMode(area, tab, block, line, column)
}

func (m *AppModel) enterTableMode(area tableResizeArea, tab *FileTab, block *horizontalBlockViewport, line, column int) {
	resize := &tableResize{tableDivider: tableDivider{area: area, path: tab.path, key: tab.tableWidthKey(block.startLine), column: min(column, len(block.tableWidths)-1)}, line: line}
	if area == tableStory {
		m.focused = commentPane
		m.storyViewer()
	} else if area == tableFolder {
		m.focusFolderPreview(contentPane)
	} else {
		m.focused = contentPane
	}
	m.viewedFocused = false
	if view := m.tablePane(area); view != nil && view.caretMode {
		view.toggleCaretMode()
	}
	m.tableResize = resize
	m.focusTableCell()
}

func (m *AppModel) tablePane(area tableResizeArea) *AppModel {
	switch area {
	case tableContents:
		return m
	case tableFolder:
		return m.folder.pane
	case tableStory:
		return m.story.viewer
	default:
		return nil
	}
}

// tableModeView returns the view that sorts and rules the table in table mode.
func (m *AppModel) tableModeView() *AppModel {
	view := m.tablePane(m.tableResize.area)
	if view == nil || view.currentSortableTable() == nil {
		return nil
	}
	return view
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

func (m *AppModel) handleTableResizeInput(msg tea.Msg) (bool, tea.Cmd) {
	resize := m.tableResize
	if resize.selectDrag || resize.textDrag {
		switch input := msg.(type) {
		case tea.MouseMotionMsg:
			if input.Button == tea.MouseLeft {
				m.dragTableSelection(input.Mouse(), true)
			}
			return true, nil
		case tea.MouseReleaseMsg:
			if input.Button == tea.MouseLeft {
				m.dragTableSelection(input.Mouse(), false)
				resize.selectDrag, resize.textDrag = false, false
			}
			return true, nil
		case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.BlurMsg, tea.WindowSizeMsg:
			if resize.textDrag {
				if view := m.tablePane(resize.area); view != nil {
					view.textSelection.dragging = false
				}
			}
			resize.selectDrag, resize.textDrag = false, false
		}
	}
	if resize.dragging {
		switch input := msg.(type) {
		case tea.MouseMotionMsg:
			if input.Button == tea.MouseLeft {
				m.dragTableColumn(input.Mouse())
			}
			return true, nil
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
			return true, nil
		case tea.BlurMsg, tea.WindowSizeMsg, tea.MouseClickMsg, tea.KeyPressMsg:
			m.tableResize = nil
			m.reflowTableResize(resize.area)
		}
		return false, nil
	}
	if m.activePaneSearch() != nil {
		return false, nil
	}
	switch input := msg.(type) {
	case tea.KeyPressMsg:
		if !resize.sizing {
			if handled, cmd := m.tableNavigationKey(input); handled {
				return true, cmd
			}
		}
		m.resizeTableKey(input.String())
		return true, nil
	case tea.MouseClickMsg:
		if m.toggleTableRulesAtMouse(input.Mouse()) || m.focusTableCellAtMouse(input.Mouse()) {
			return true, nil
		}
		m.leaveTableMode()
		return false, nil
	case tea.MouseWheelMsg:
		m.leaveTableMode()
		return false, nil
	case tea.PasteMsg:
		return true, nil
	default:
		return false, nil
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
	if !resize.sizing {
		switch key {
		case "enter", "q", "ctrl+g", "ctrl+c", "esc":
			m.leaveTableMode()
			return
		case "right", "l", "ctrl+f":
			resize.column = min(resize.column+1, len(block.tableWidths)-1)
		case "left", "h", "ctrl+b":
			resize.column = max(resize.column-1, 0)
		case "tab":
			resize.column = (resize.column + 1) % len(block.tableWidths)
		case "shift+tab":
			resize.column = (resize.column + len(block.tableWidths) - 1) % len(block.tableWidths)
		case "w":
			resize.sizing = true
		case "g":
			// Back to the table as written: automatic widths, source order,
			// and no lines between rows.
			tab.setTableWidths(resize.key, nil)
			delete(tab.tableRowRules, resize.key)
			if _, sorted := tab.markdown.tableSorts[block.startLine]; sorted {
				delete(tab.markdown.tableSorts, block.startLine)
			}
		case "s":
			if view := m.tableModeView(); view != nil {
				view.cycleTableSort(view.currentSortableTable(), resize.column, resize.line)
			}
		case "-", "_":
			if view := m.tableModeView(); view != nil {
				view.toggleTableRules()
			}
		default:
			return
		}
		resize.selection = nil
		m.focusTableCell()
		return
	}
	switch key {
	case "enter", "q", "ctrl+g", "ctrl+c", "esc":
		resize.sizing = false
	case "tab":
		resize.column = (resize.column + 1) % len(block.tableWidths)
	case "shift+tab":
		resize.column = (resize.column + len(block.tableWidths) - 1) % len(block.tableWidths)
	case "left", "h", "ctrl+b", "right", "l", "ctrl+f", "=", "g":
		size := block.tableWidths[resize.column]
		switch key {
		case "right", "l", "ctrl+f":
			size++
		case "left", "h", "ctrl+b":
			if size <= minTableCellWidth {
				return
			}
			size--
		case "=":
			size = block.naturalColumnWidth(resize.column)
		case "g":
			size = 0
		}
		m.setTableColumnWidth(tab, block, size)
		m.revealTableResizeDivider()
		return
	default:
		return
	}
	m.focusTableCell()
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
	// Table mode shows the whole focused column; resizing follows its divider.
	resize := m.tableResize
	x := block.columnDivider(resize.column)
	left := x
	if !resize.sizing && !resize.dragging {
		left = x - block.tableWidths[resize.column] - 3
	}
	if offset := block.window.reveal(left, x+1); offset != block.window.offset {
		tab.setHorizontalOffset(block.startLine, offset)
		m.reflowTableResize(m.tableResize.area)
	}
}

func (m *AppModel) reflowTableResize(area tableResizeArea) {
	switch area {
	case tableStory:
		if p := m.story.viewer; p != nil {
			p.tableResize = m.tableResize
		}
		m.layoutStory()
	case tableFolder:
		if p := m.folder.pane; p != nil {
			p.tableResize = m.tableResize
			attention := p.captureDiffAttention()
			p.rebuildContent()
			p.restoreDiffAttention(attention)
		}
	default:
		attention := m.captureDiffAttention()
		m.rebuildContent()
		m.restoreDiffAttention(attention)
	}
}

// tableModeColumn reports the column of the table that table mode or a resize
// works on.
func (m *AppModel) tableModeColumn(tab *FileTab, table *tableBlock) (*tableResize, bool) {
	resize := m.tableResize
	return resize, resize != nil && !(resize.area == tableStory && m.story.document != nil) &&
		resize.path == tab.path && resize.column < len(table.viewport.tableWidths) &&
		resize.key == tab.tableWidthKey(table.startLine)
}

// tableResizeDivider locates the divider to highlight while a column's width
// is being changed.
func (m *AppModel) tableResizeDivider(tab *FileTab, table *tableBlock) int {
	if resize, ok := m.tableModeColumn(tab, table); ok && (resize.sizing || resize.dragging) {
		return table.viewport.columnDivider(resize.column)
	}
	return 0
}

// tableFocusColumn returns the column focused in table mode, or -1.
func (m *AppModel) tableFocusColumn(tab *FileTab, table *tableBlock, line int) int {
	if resize, ok := m.tableModeColumn(tab, table); ok && m.tableFocusOnLine(tab, line) {
		return resize.column
	}
	return -1
}

func (m *AppModel) tableFocusOnLine(tab *FileTab, line int) bool {
	resize := m.tableResize
	return resize != nil && !resize.dragging && !m.isearch.active && resize.path == tab.path && resize.line == line &&
		!(resize.area == tableStory && m.story.document != nil)
}
