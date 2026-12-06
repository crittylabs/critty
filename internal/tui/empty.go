package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m AppModel) renderEmptyReview() (string, renderedScreenLayout) {
	status := m.renderReloadStatus()
	if status == "" && m.notice.text != "" {
		status = footerStyle.Foreground(warning).Render(m.notice.text)
	}
	if m.roundDepartures != "" {
		status = m.roundDepartures + "\n" + status
	}
	empty := "No changes remain in this review."
	if m.comparison.active() {
		empty = "This commit has no file changes."
		if m.comparison.index != m.comparison.last {
			empty = "The selected commits have no net file changes."
		}
	}
	if (m.focused == commitPane || m.modal == commitPickerModal) && (status == "" || m.isearch.active) {
		status = m.renderFooterControls()
	}
	prefix := m.renderHeader() + "\n\n" + empty + "\n\n"
	body := prefix + status
	var layout renderedScreenLayout
	m.layoutISearch(status, lipgloss.Height(prefix)-1, &layout)
	layout.copyTextButton, layout.hasCopyTextButton = buttonRect(status, lipgloss.Height(prefix)-1, m.copyTextButton())
	body = lipgloss.NewStyle().Width(m.width).Height(m.height).Render(body)
	if m.modal != noModal {
		body, layout.modalRegions = m.renderWithModalLayout(body)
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
