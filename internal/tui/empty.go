package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m AppModel) renderEmptyReview() (string, renderedScreenLayout) {
	empty := "No changes remain in this review."
	if m.comparison.active() {
		empty = "This commit has no file changes."
		if m.comparison.index != m.comparison.last {
			empty = "The selected commits have no net file changes."
		}
	}
	body := m.renderHeader() + "\n\n" + empty
	if m.roundDepartures != "" {
		body += "\n\n" + m.roundDepartures
	}
	footer, footerKeys := m.renderFooterWithKeys(0)
	footerTop := m.height
	if footer != "" {
		footerTop = max(0, m.height-lipgloss.Height(footer))
	}
	body = lipgloss.NewStyle().Width(m.width).Height(footerTop).MaxHeight(footerTop).Render(body)
	if footer != "" {
		body = lipgloss.JoinVertical(lipgloss.Left, body, footer)
	}
	for i := range footerKeys {
		footerKeys[i].rect.top += footerTop
		footerKeys[i].rect.bottom += footerTop
	}
	layout := renderedScreenLayout{footerKeys: footerKeys}
	body = m.renderISearchFrame(body, footerTop, &layout)
	layout.copyTextButton, layout.hasCopyTextButton = buttonRect(footer, footerTop, m.copyTextButton())
	if m.modal != noModal {
		body, layout.modalRegions = m.renderWithModalLayout(body, footerTop)
	}
	return body, layout
}

func (m *AppModel) handleEmptyReviewClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if m.modal == finishResolveModal || m.modal == finishAbortModal {
		return m.handleFinishConfirmationMouse(msg.Mouse())
	}
	if m.modal == finishModal {
		return m.handleFinishModalMouse(msg.Mouse())
	}
	if m.modal == noModal {
		bar := m.renderReviewBar()
		var layout renderedScreenLayout
		m.layoutDiffControls(bar, &layout)
		if layout.commitButton.contains(msg.Mouse()) {
			m.openCommitPicker()
			return m, nil
		}
		if layout.scopeButton.contains(msg.Mouse()) {
			return m, m.openDiffScope()
		}
		if indicator := m.watchIndicator(); indicator != "" {
			if rect, ok := buttonRect(bar, 0, indicator); ok && rect.contains(msg.Mouse()) {
				return m, m.toggleWatch()
			}
		}
		if rect, ok := buttonRect(bar, 0, m.submitButton()); ok && rect.contains(msg.Mouse()) {
			m.leaveCommit()
			if m.readOnly {
				return m, tea.Quit
			}
			m.openFinishModal()
		}
	}
	return m, nil
}
