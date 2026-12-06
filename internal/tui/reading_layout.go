package tui

func (m *AppModel) sourceGutterWidth() int {
	if m.hideLineNumbers {
		return 1
	}
	return gutterWidth
}

func (m *AppModel) toggleLineNumbers() {
	attention := m.captureDiffAttention()
	m.clearTextSelection()
	m.hideLineNumbers = !m.hideLineNumbers
	m.recalculateLayout()
	m.rebuildContent()
	m.restoreDiffAttention(attention)
}

func (m AppModel) lineNumbersButton() string {
	return m.renderFooterStatus(m.footerToggle(!m.hideLineNumbers), "Lines")
}
