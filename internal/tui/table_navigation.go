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
		hadText := view.hasTextSelection()
		view.textSelection = contentTextSelection{}
		if hadText {
			view.recalculateLayout()
		}
		tab.cursorLine, tab.cursorSide = resize.line, ""
		tab.cursorOnAnnotation, tab.cursorOnForm, tab.selecting = false, false, false
		view.lineColumn = lineColumn{path: tab.path, ref: lineRef{line: resize.line}, column: tableCellStart(tab, resize.line, resize.column)}
		if !view.embedded {
			view.updateCommentSidebar()
		}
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

func (m *AppModel) moveTableCellRow(step int) {
	resize := m.tableResize
	_, block := m.resizingTable()
	if block == nil {
		m.leaveTableMode()
		return
	}
	_, layout := m.tableResizeView(resize.area)
	var rows []int
	for _, target := range layout.rows {
		if target.annotation || target.side != "" || target.line < block.startLine || target.line > block.endLine || target.line == block.startLine+1 {
			continue
		}
		if len(rows) == 0 || rows[len(rows)-1] != target.line {
			rows = append(rows, target.line)
		}
	}
	if index := slices.Index(rows, resize.line); index >= 0 {
		resize.line = rows[max(0, min(index+step, len(rows)-1))]
		m.focusTableCell()
	}
}

func (m *AppModel) tableNavigationKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	resize := m.tableResize
	view := m.tablePane(resize.area)
	if msg.String() == "alt+h" {
		m.selectTableCell()
		return true, nil
	}
	if key.Matches(msg, keys.Copy) {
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
			view.toggleCaretMode()
			if view.caretMode {
				view.focusTableCaret(resize.line, resize.column)
			} else {
				m.focusTableCell()
			}
			return true, nil
		}
		switch msg.String() {
		case "ctrl+s", "/", "ctrl+r", "?":
			view.rememberCaretColumn()
			view.clearTextSelection()
			resize.searching = true
			view.startISearch(msg.String() == "ctrl+s" || msg.String() == "/")
			return true, nil
		case "enter", "q", "ctrl+g", "ctrl+c", "esc":
			return false, nil
		}
		if view.caretMode && view.handleCaretKey(msg) {
			m.syncTableMode()
			return true, nil
		}
	}
	switch {
	case key.Matches(msg, keys.Up):
		m.moveTableCellRow(-1)
	case key.Matches(msg, keys.Down):
		m.moveTableCellRow(1)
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
	if resize == nil || resize.dragging || resize.sizing || m.activePaneSearch() != nil {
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
			p := textPoint{span: i, offset: len("│ ")}
			m.textSelection = contentTextSelection{active: true, tab: m.activeTab, anchor: p, cursor: p, spans: spans}
			m.revealCaret()
			return
		}
	}
}
