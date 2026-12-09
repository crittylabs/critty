package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	prSaveDraft    = 0
	prKeepEditing  = 1 // Existing exit confirmation starts on Back.
	prDiscardDraft = 2
	prSavePending  = 3
)

func (m *AppModel) handlePRDraftExitKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "s":
		return m.choosePRDraftExit(prSaveDraft)
	case "d":
		return m.choosePRDraftExit(prDiscardDraft)
	case "enter":
		return m.choosePRDraftExit(m.modalFocus)
	case "esc", "q", "ctrl+c":
		return m.choosePRDraftExit(prKeepEditing)
	case "tab", "shift+tab", "left", "right", "h", "l":
		order := []int{prSaveDraft, prDiscardDraft, prKeepEditing}
		step := 1
		if key := msg.String(); key == "shift+tab" || key == "left" || key == "h" {
			step = -1
		}
		index := max(0, slices.Index(order, m.modalFocus))
		m.modalFocus = order[(index+step+len(order))%len(order)]
	}
	return m, nil
}

func (m *AppModel) choosePRDraftExit(action int) (tea.Model, tea.Cmd) {
	if action == prSavePending && m.prCheck.check != nil {
		return m.beginPRCheck(prCheckPending, "")
	}
	return m.exitWithPRDraft(action)
}

func (m *AppModel) exitWithPRDraft(action int) (tea.Model, tea.Cmd) {
	var exit DraftExit
	switch action {
	case prSaveDraft, prSavePending:
		m.session.CJ.RoundState.Verdict = m.publicVerdict()
		m.saveFinishDraft()
		if m.err == nil {
			m.err = m.session.SavePRDraft()
		}
		if m.err != nil {
			return m, nil
		}
		exit = DraftSaved
		if action == prSavePending {
			exit = DraftSavePending
		}
	case prDiscardDraft:
		exit = DraftDiscarded
	default:
		m.backFromFinishConfirmation()
		return m, nil
	}
	m.prDraftExit = exit
	if m.finishCh != nil {
		m.finishCh <- FinishEvent{DraftExit: exit}
	}
	return m, tea.Quit
}

func (m AppModel) prDraftExitContent(width int) (string, []modalMouseRegion) {
	title, closeRegion := m.modalTitleRow(modalTitleStyle.MarginBottom(0).Render("Exit PR review?"), width)
	prefix := lipgloss.Wrap(title+"\nSave a draft to resume later, or discard this round's changes.\n\n", width, "")
	if m.err != nil {
		prefix += lipgloss.Wrap(m.err.Error(), width, "") + "\n\n"
	}
	buttons, regions := layoutModalActions([]modalButtonSpec{
		{rendered: m.renderPrimaryModalButton("Save & exit", "s", m.modalFocus == prSaveDraft), action: modalMouseAction{focus: prSaveDraft}},
		{rendered: m.renderDangerModalButton("Discard & exit", "d", m.modalFocus == prDiscardDraft), action: modalMouseAction{focus: prDiscardDraft}},
		{rendered: m.renderModalButton("Back", "esc", m.modalFocus == prKeepEditing), action: modalMouseAction{focus: prKeepEditing}},
	}, width, strings.Count(prefix, "\n"))
	return prefix + buttons, append(regions, closeRegion)
}
