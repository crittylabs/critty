package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const checkboxFeedbackDuration = 400 * time.Millisecond

type checkboxFollowup struct {
	path string
	run  func(*AppModel) tea.Cmd
}

// afterCheckbox keeps the checked control visible before replacing its view.
func (m *AppModel) afterCheckbox(run func(*AppModel) tea.Cmd) {
	m.checkboxFollowup = &checkboxFollowup{path: m.tab().path, run: run}
}

func (m *AppModel) checkboxFeedback(previous *checkboxFollowup) tea.Cmd {
	followup := m.checkboxFollowup
	if followup == nil || followup == previous {
		return nil
	}
	return tea.Tick(checkboxFeedbackDuration, func(time.Time) tea.Msg { return followup })
}

func (m *AppModel) finishCheckboxFeedback(followup *checkboxFollowup) tea.Cmd {
	if followup == nil || m.checkboxFollowup != followup {
		return nil
	}
	m.checkboxFollowup = nil
	if m.err != nil || m.modal != noModal || len(m.tabs) == 0 || m.tab().path != followup.path {
		return nil
	}
	return followup.run(m)
}
