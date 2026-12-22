package tui

import (
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// tableColumnAt finds the cell containing a source position, including positions
// at the end of its text. The separator belongs to the preceding cell.
func tableColumnAt(tab *FileTab, line, column int) int {
	parsed := tab.markdownParsedLine(line, false)
	if parsed == nil {
		return 0
	}
	index := 0
	for i, cell := range parsed.cells {
		if cell[0] > column {
			break
		}
		index = i
	}
	return index
}

func tableCellStart(tab *FileTab, line, column int) int {
	if parsed := tab.markdownParsedLine(line, false); parsed != nil {
		if column < len(parsed.cells) {
			return parsed.cells[column][0]
		}
		return len(parsed.source)
	}
	return 0
}

func (m *AppModel) leaveTableMode() {
	resize := m.tableResize
	m.tableResize = nil
	if resize != nil {
		m.reflowTableResize(resize.area)
	}
}

// Focus follows a source row so sorting and wrapping cannot change its identity.
func (m *AppModel) focusTableCell() {
	resize := m.tableResize
	tab, block := m.resizingTable()
	if block == nil {
		m.leaveTableMode()
		return
	}
	if view := m.tablePane(resize.area); view != nil {
		view.setTableCellCursor(resize.line, tableCellStart(tab, resize.line, resize.column))
	} else if r, ok := m.story.layout.lineRanges[resize.line]; ok {
		m.story.selection = contentTextSelection{}
		m.story.setCursor(r.start)
	}
	m.reflowTableResize(resize.area)
	m.revealTableResizeDivider()
	if view := m.tablePane(resize.area); view != nil {
		if r, ok := view.contentLayout.lineRanges[resize.line]; ok {
			top := view.contentViewport.YOffset()
			view.contentViewport.SetYOffset(max(r.start-view.sourceRevealHeight()+1, min(top, r.start)))
		}
		if view.caretMode && !resize.sizing {
			view.focusTableCaret(resize.line, resize.column)
		}
	} else {
		m.story.revealCursor()
	}
}

func (m *AppModel) setTableCellCursor(line, column int) {
	hadText := m.hasTextSelection()
	m.textSelection = contentTextSelection{}
	if hadText {
		m.recalculateLayout()
	}
	tab := m.tab()
	tab.cursorLine, tab.cursorSide = line, ""
	tab.cursorOnAnnotation, tab.cursorOnForm, tab.selecting = false, false, false
	m.lineColumn = lineColumn{path: tab.path, ref: lineRef{line: line}, column: column}
	if !m.embedded {
		m.updateCommentSidebar()
	}
}

// A horizontal divider controls row rules throughout its table. Anchor the
// source row immediately above it before the reflow adds or removes rules.
func (m *AppModel) toggleTableRulesAtMouse(mouse tea.Mouse) bool {
	resize := m.tableResize
	view := m.tablePane(resize.area)
	if mouse.Button != tea.MouseLeft || view == nil || resize.sizing {
		return false
	}
	left, top, right, bottom := m.tableMouseBounds(resize.area)
	if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
		return false
	}
	x, row := mouse.X-left, mouse.Y-top+view.contentViewport.YOffset()
	layout := &view.contentLayout
	if row < 0 || row >= len(layout.rows) {
		return false
	}
	target := layout.rows[row]
	tab, block := view.tab(), layout.horizontalBlockAtLine(target.line)
	if target.annotation || target.side != "" || block == nil || len(block.tableWidths) == 0 || tab.markdownSourceAt(target.line, false) ||
		x < block.left || x >= block.left+min(block.window.width, block.window.contentWidth) {
		return false
	}
	line := target.line
	if target.line == block.startLine+1 {
		line = block.startLine // The permanent rule below the header.
	} else if !target.tableRule {
		return false
	}
	before, ok := layout.lineRanges[line]
	if !ok {
		return false
	}
	screenRow := before.start - view.contentViewport.YOffset()
	resize.key, resize.line = tab.tableWidthKey(block.startLine), line
	resize.column = min(resize.column, len(block.tableWidths)-1)
	resize.selection = nil
	tab.toggleTableRowRules(resize.key)
	m.focusTableCell()
	if after, ok := view.contentLayout.lineRanges[line]; ok {
		view.contentViewport.SetYOffset(max(0, after.start-screenRow))
	}
	return true
}

// A click inside a cell keeps table mode and remembers the clicked text
// position. Dividers and clicks outside cells retain their usual actions.
func (m *AppModel) focusTableCellAtMouse(mouse tea.Mouse) bool {
	resize := m.tableResize
	view := m.tablePane(resize.area)
	if mouse.Button != tea.MouseLeft || view == nil {
		return false
	}
	left, top, right, bottom := m.tableMouseBounds(resize.area)
	if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
		return false
	}
	x, row := mouse.X-left, mouse.Y-top+view.contentViewport.YOffset()
	if row < 0 || row >= len(view.contentLayout.rows) {
		return false
	}
	layout := &view.contentLayout
	target := layout.rows[row]
	block := layout.horizontalBlockAtLine(target.line)
	if target.annotation || target.side != "" || block == nil || len(block.tableWidths) == 0 || x < block.left {
		return false
	}
	position := x - block.left + block.window.offset
	for col := range block.tableWidths {
		if position == block.columnDivider(col) {
			return false // Preserve divider resizing.
		}
	}
	point, ok := tableMouseCell(layout, block, x, row)
	if !ok {
		return false
	}
	span := layout.textSpans[point.span]
	text := span.row == row && x >= span.left+2 && x < span.left+2+span.tableTextWidth
	tab := view.tab()
	column := span.tableCell - 1
	sourceColumn := view.pointSourceColumn(point)
	if parsed := tab.markdownParsedLine(span.ref.line, false); parsed != nil && column < len(parsed.cells) {
		cell := parsed.cells[column]
		sourceColumn = min(max(sourceColumn, cell[0]), cell[1])
	}
	wrappedRow := span.row - layout.lineRanges[span.ref.line].start
	resize.key, resize.line, resize.column = tab.tableWidthKey(block.startLine), span.ref.line, column
	resize.searching, resize.selection = false, nil
	view.setTableCellCursor(resize.line, sourceColumn)
	m.reflowTableResize(resize.area)
	if resize.sizing {
		return true
	}
	if text || view.caretMode {
		row := view.contentLayout.lineRanges[resize.line].start + wrappedRow
		for i, current := range view.contentLayout.textSpans {
			if current.ref == span.ref && current.tableCell == span.tableCell && current.row == row {
				view.focusTablePoint(textPoint{span: i, offset: min(point.offset, len(current.text))})
				if text {
					view.textSelection.dragging = true
					resize.textDrag = true
					view.rebuildContent()
				}
				break
			}
		}
	}
	if !text {
		resize.selectDrag = true
	}
	return true
}

func (m *AppModel) moveTableCellRow(step int) {
	resize := m.tableResize
	_, block := m.resizingTable()
	if block == nil {
		m.leaveTableMode()
		return
	}
	_, layout := m.tableResizeView(resize.area)
	rows := displayedTableRows(layout, block)
	if index := slices.Index(rows, resize.line); index >= 0 {
		resize.line = rows[max(0, min(index+step, len(rows)-1))]
		m.focusTableCell()
	}
}

func (m *AppModel) tableNavigationKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	resize := m.tableResize
	view := m.tablePane(resize.area)
	if msg.String() == "alt+h" {
		resize.selection = nil
		m.selectTableCell()
		return true, nil
	}
	if key.Matches(msg, keys.Copy) {
		if resize.selection != nil {
			return true, m.copyTableSelection()
		}
		if resize.area == tableStory && view != nil {
			return true, m.copyStoryViewerSelection()
		}
		if view == m {
			return true, m.copySelectedText()
		}
		if view != nil && view.hasTextSelection() {
			view.killRing = m.killRing
			cmd := view.copySelectedText()
			m.killRing = view.killRing
			m.locationError = view.locationError
			return true, cmd
		}
		return true, nil
	}
	if view != nil {
		if key.Matches(msg, keys.CaretMode) {
			resize.selection = nil
			view.toggleCaretMode()
			if view.caretMode {
				if p, ok := view.caretPoint(); !ok || view.contentLayout.textSpans[p.span].tableCell != resize.column+1 {
					view.focusTableCaret(resize.line, resize.column)
				}
			} else if view.tab().cursorLine != resize.line {
				m.focusTableCell()
			}
			m.reflowTableResize(resize.area)
			return true, nil
		}
		switch msg.String() {
		case "ctrl+s", "/", "ctrl+r", "?":
			resize.selection = nil
			view.rememberCaretColumn()
			view.clearTextSelection()
			resize.searching = true
			forward := msg.String() == "ctrl+s" || msg.String() == "/"
			if view == m.folder.pane {
				m.startFolderISearch(forward)
			} else {
				view.startISearch(forward)
			}
			return true, nil
		case "enter", "q", "ctrl+g", "ctrl+c", "esc":
			if resize.selection != nil && key.Matches(msg, keys.Cancel, keys.CancelSelection) {
				resize.selection = nil
				m.reflowTableResize(resize.area)
				return true, nil
			}
			if (view.hasTextSelection() || view.textSelection.marking) && key.Matches(msg, keys.Cancel, keys.CancelSelection) {
				if view.caretMode {
					view.handleCaretKey(msg)
				} else {
					view.clearTextSelection()
				}
				m.syncTableMode()
				return true, nil
			}
			return false, nil
		}
		if view.caretMode && view.handleCaretKey(msg) {
			m.syncTableMode()
			return true, nil
		}
	}
	if key.Matches(msg, keys.VisualMode) {
		if resize.selection == nil {
			m.startTableCellSelection()
			if resize.selection != nil {
				resize.selection.marking = true
			}
			m.focusTableCell()
		} else {
			resize.selection = nil
			m.reflowTableResize(resize.area)
		}
		return true, nil
	}
	if key.Matches(msg, keys.SelectVertical, keys.SelectHorizontal) {
		if resize.selection == nil {
			m.startTableCellSelection()
		}
		msg.Mod &^= tea.ModShift
	} else if key.Matches(msg, keys.Up, keys.Down, keys.HorizontalLeft, keys.HorizontalRight) && resize.selection != nil && !resize.selection.marking {
		resize.selection = nil
	}
	switch {
	case key.Matches(msg, keys.Up):
		m.moveTableCellRow(-1)
	case key.Matches(msg, keys.Down):
		m.moveTableCellRow(1)
	case key.Matches(msg, keys.HorizontalLeft):
		m.moveTableCellColumn(-1)
	case key.Matches(msg, keys.HorizontalRight):
		m.moveTableCellColumn(1)
	default:
		return false, nil
	}
	return true, nil
}

func (m *AppModel) selectTableCell() {
	resize := m.tableResize
	_, layout := m.tableResizeView(resize.area)
	if layout == nil {
		return
	}
	first, last := -1, -1
	for i, span := range layout.textSpans {
		if span.ref != (lineRef{line: resize.line}) || span.tableCell != resize.column+1 {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	if first < 0 {
		return
	}
	selection := contentTextSelection{active: true, wholeCell: true, anchor: textPoint{span: first}, cursor: textPoint{last, len(layout.textSpans[last].text)}, spans: slices.Clone(layout.textSpans)}
	if view := m.tablePane(resize.area); view != nil {
		selection.tab = view.activeTab
		view.textSelection = selection
		view.recalculateLayout()
		view.rebuildContent()
	} else {
		m.story.selection = selection
		m.recalculateLayout()
	}
}

// Search may temporarily visit other tables or files. Decide whether to keep
// table mode only after the search has finished. Caret motion tracks the cell
// containing point and leaves table mode when point leaves the original table.
func (m *AppModel) syncTableMode() {
	resize := m.tableResize
	if resize == nil || resize.dragging || resize.selectDrag || resize.textDrag || resize.sizing || m.activePaneSearch() != nil {
		return
	}
	if resize.area == tableStory && !m.storyFocused() || resize.area != tableStory && m.focused != contentPane {
		m.leaveTableMode()
		return
	}
	view := m.tablePane(resize.area)
	if view == nil {
		if resize.area != tableStory || m.story.document == nil || m.sidebarView != storyView {
			m.leaveTableMode()
		}
		return
	}
	tab, block := m.resizingTable()
	if block == nil || tab.cursorLine < block.startLine || tab.cursorLine > block.endLine || tab.cursorSide != "" || tab.cursorOnAnnotation {
		m.leaveTableMode()
		return
	}
	if !view.caretMode && !resize.searching {
		return
	}
	wasSearching := resize.searching
	resize.searching = false
	line := tab.cursorLine
	if line == block.startLine+1 {
		line = block.startLine
	}
	column := min(tableColumnAt(tab, line, view.cursorColumn()), len(block.tableWidths)-1)
	if p, ok := view.caretPoint(); ok {
		if cell := view.contentLayout.textSpans[p.span].tableCell; cell > 0 {
			column = cell - 1
		}
	}
	changed := line != resize.line || column != resize.column
	resize.line, resize.column = line, column
	if wasSearching && !view.caretMode {
		m.focusTableCell()
	} else if changed || wasSearching {
		m.reflowTableResize(resize.area)
		view.revealCaret()
	}
}

func (m *AppModel) tableKeyAfterSearch(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.tableResize == nil || !m.tableResize.searching {
		return false, nil
	}
	m.syncTableMode()
	if m.tableResize != nil {
		return m.handleTableResizeInput(msg)
	}
	return false, nil
}

func (m *AppModel) focusTableCaret(line, column int) {
	spans := m.contentLayout.textSpans
	for i, span := range spans {
		if span.ref == (lineRef{line: line}) && span.tableCell == column+1 {
			m.focusTablePoint(textPoint{span: i, offset: len("│ ")})
			return
		}
	}
}

func (m *AppModel) focusTablePoint(p textPoint) {
	m.textSelection = contentTextSelection{active: true, tab: m.activeTab, anchor: p, cursor: p, spans: m.contentLayout.textSpans}
	m.revealCaret()
}
