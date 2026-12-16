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
	layout.locate(buttonCopyText, footer, footerTop, m.copyTextButton())
	if m.browser == nil {
		m.locateBarButtons(&layout, m.renderReviewBar(), true)
	}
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
		var layout renderedScreenLayout
		m.locateBarButtons(&layout, m.renderReviewBar(), true)
		if id, ok := layout.at(msg.Mouse()); ok {
			cmd, _ := m.pressScreenButton(id)
			return m, cmd
		}
	}
	return m, nil
}
