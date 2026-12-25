package tui

// Keep the marker column wide enough for a bubble across resolution changes.
func (m *AppModel) sourceMarkerWidth() int {
	if len(m.tabs) == 0 || m.tab().state == nil {
		return 1
	}
	comments := m.tab().state.Comments
	for i := range comments {
		if !isGeneralCommentScope(comments[i].Scope) {
			return 2
		}
	}
	return 1
}

func (m *AppModel) sourceGutterWidth() int {
	if m.hideLineNumbers {
		return m.sourceMarkerWidth()
	}
	return gutterWidth - 1 + m.sourceMarkerWidth()
}

func (m *AppModel) toggleLineNumbers() {
	attention := m.captureDiffAttention()
	m.clearTextSelection()
	m.hideLineNumbers = !m.hideLineNumbers
	var folderAttention diffAttention
	if p := m.folder.pane; p != nil {
		folderAttention = p.captureDiffAttention()
		p.clearTextSelection()
	}
	m.recalculateLayout()
	m.rebuildContent()
	m.restoreDiffAttention(attention)
	if p := m.folder.pane; p != nil {
		p.restoreDiffAttention(folderAttention)
	}
}

func (m AppModel) lineNumbersButton() string {
	return m.renderFooterStatus(m.footerToggle(!m.hideLineNumbers), "Lines")
}
