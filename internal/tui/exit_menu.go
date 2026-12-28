package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	exitSubmit = iota
	exitCancel
	exitReboot
	exitAbort
	exitActionCount
	exitConfirmReboot
	exitCancelReboot
)

type RebootRequest struct {
	Executable string
	FocusPath  string
	FocusLine  int
}

type exitMenuState struct {
	focus  int
	help   *helpOverlay
	reboot *rebootDialog
}

func (m AppModel) RebootRequest() RebootRequest { return m.reboot }

const exitNoAction = -1

func (menu *exitMenuState) handle(msg tea.Msg, regions func() []modalMouseRegion, width, height int) (bool, int, tea.Cmd) {
	if menu.reboot != nil {
		return menu.reboot.handle(msg, regions, width, height)
	}
	handled, action := menu.input(msg, regions)
	return handled, action, nil
}

func (menu *exitMenuState) input(msg tea.Msg, regions func() []modalMouseRegion) (bool, int) {
	switch input := msg.(type) {
	case tea.KeyPressMsg:
		if key.Matches(input, keys.Help) {
			return false, exitNoAction
		}
		switch input.String() {
		case "y", "q":
			return true, exitSubmit
		case "n", "esc", "ctrl+c", "ctrl+g":
			return true, exitCancel
		case "r":
			return true, exitReboot
		case "a":
			return true, exitAbort
		case "enter":
			return true, menu.focus
		case "tab", "right", "down":
			menu.focus = (menu.focus + 1) % exitActionCount
		case "shift+tab", "left", "up":
			menu.focus = (menu.focus + exitActionCount - 1) % exitActionCount
		}
		return true, exitNoAction
	case tea.MouseClickMsg:
		if input.Button == tea.MouseLeft {
			for _, r := range regions() {
				if r.rect.contains(input.Mouse()) && !r.action.dialog {
					if r.action.close {
						return true, exitCancel
					}
					return true, r.action.focus
				}
			}
		}
		return true, exitNoAction
	case tea.MouseReleaseMsg, tea.MouseMotionMsg, tea.MouseWheelMsg, tea.PasteMsg:
		return true, exitNoAction
	}
	return false, exitNoAction
}

// Track the exit prefix even when an interaction handles its own keys.
func (m *AppModel) handleExitMenu(msg tea.Msg) (bool, tea.Cmd) {
	if paste, ok := msg.(rebootEditorPasteMsg); ok {
		return true, m.exitMenu.finishRebootPaste(paste)
	}
	if completion, ok := msg.(rebootCompletionMsg); ok {
		return true, m.exitMenu.finishRebootCompletion(completion)
	}
	if menu := m.exitMenu; menu != nil && m.dialogHelp == nil {
		if press, ok := msg.(tea.KeyPressMsg); ok && key.Matches(press, keys.Help) && (m.modal == helpModal || menu.help != nil) {
			return true, nil
		}
		handled, action, cmd := menu.handle(msg, func() []modalMouseRegion {
			_, regions := m.renderExitMenu(m.exitMenuBackground().Content)
			return regions
		}, m.width, m.height)
		if action != exitNoAction {
			return true, tea.Batch(cmd, m.chooseExitAction(action))
		}
		return handled, cmd
	}
	switch input := msg.(type) {
	case tea.KeyPressMsg:
		prefix := (m.exitPrefix || m.controlXPending) && input.String() == "ctrl+c"
		shortcut := input.String() == "Q" && m.modal == noModal && m.dialogHelp == nil &&
			m.trustDialog == nil && m.activePaneSearch() == nil && m.focusedLineEditor() == nil && m.linkNav == nil
		if (prefix || shortcut) && m.exitMenu == nil {
			m.exitPrefix, m.controlXPending = false, false
			m.exitMenu = &exitMenuState{focus: exitCancel, help: m.dialogHelp}
			m.dialogHelp = nil
			m.actionFlash, m.wheelFrame = nil, nil
			return true, nil
		}
		m.exitPrefix = input.String() == "ctrl+x"
	case tea.MouseClickMsg, tea.PasteMsg, tea.BlurMsg:
		m.exitPrefix = false
	}
	return false, nil
}

func (m *AppModel) chooseExitAction(action int) tea.Cmd {
	menu := m.exitMenu
	switch action {
	case exitReboot:
		return menu.openReboot(m.reviewModel().defaultReboot, m.killRing)
	case exitCancelReboot:
		menu.reboot = nil
		return nil
	case exitConfirmReboot:
		return m.requestReboot()
	}
	m.exitMenu, m.dialogHelp = nil, menu.help
	switch action {
	case exitCancel:
		return nil
	case exitAbort:
		return tea.Quit
	case exitSubmit:
		m.dialogHelp = nil
		m.leaveCommit()
		if m.readOnly || m.err != nil {
			return tea.Quit
		}
		m.trustDialog = nil
		m.resizeStart, m.scrollDrag = nil, nil
		m.stopLinkNav()
		m.leaveTableMode()
		if m.prCheck.cancel != nil {
			m.cancelPRCheck()
		}
		switch m.modal {
		case finishModal:
			return nil
		case finishAbortModal, finishResolveModal, finishFormsModal:
			m.backFromFinishConfirmation()
			return nil
		}
		var cmd tea.Cmd
		if m.isearch.active {
			cmd = m.exitISearch(false)
		}
		if m.modal == lightboxModal {
			cmd = tea.Batch(cmd, m.closeLightbox())
		}
		if m.modal == deleteConfirmModal {
			m.cancelDeleteConfirmation()
		}
		if m.modal == discardChangesModal {
			m.exitSubmitPending = true
			return cmd
		}
		if m.isTextModal() {
			m.closeTextModal()
			if m.modal == discardChangesModal {
				m.exitSubmitPending = true
				return cmd
			}
		}
		m.openFinishModal()
		return cmd
	}
	return nil
}

func (m *AppModel) discardForExit() {
	submit := m.exitSubmitPending
	m.exitSubmitPending = false
	m.discardTextModal()
	if submit {
		m.openFinishModal()
	}
}

func (m *AppModel) requestReboot() tea.Cmd {
	menu := m.exitMenu
	dialog := menu.reboot
	resolve := m.reviewModel().resolveReboot
	if resolve == nil {
		return dialog.fail("Reboot is unavailable in this session.")
	}
	executable := dialog.input.Value()
	if executable == "" {
		executable = rebootDefaultCommand
	}
	path, err := resolve(executable)
	if err != nil {
		return dialog.fail(err.Error())
	}
	modal := m.modal
	switch modal {
	case discardChangesModal:
		modal = m.discardReturn
	case deleteConfirmModal:
		modal = m.deleteReturn
	case lightboxModal:
		modal = m.lightbox.returnTo
	}
	if modal == formTextModal && (m.modalTextarea.Value() != m.modalInitial || m.pendingFormAnswer != nil) {
		return dialog.fail("Save or close the form editor before rebooting.")
	}
	if err := m.SaveUnsubmittedDraft(); err != nil {
		return dialog.fail(err.Error())
	}
	m.exitMenu, m.dialogHelp = nil, menu.help
	m.reboot = RebootRequest{Executable: path}
	if len(m.tabs) > 0 && m.tab().path != overallCommentsPath {
		m.reboot.FocusPath = m.tab().path
		m.reboot.FocusLine = m.tab().markdownOrigin(m.tab().cursorLine).source
	}
	return tea.Quit
}

func (m AppModel) exitMenuContent(width int) (string, []modalMouseRegion) {
	title, closeRegion := m.modalTitle("Exit menu", width)
	submit := "Submit…"
	message := "Submit your review, reboot Critty, or abort without submitting."
	if m.reviewModel().readOnly {
		submit = "Exit"
		message = "Exit or reboot the viewer."
	}
	prefix := title + "\n" + message + "\n"
	if m.session != nil && m.session.InMemory() {
		prefix += "Reboot restarts the demo; its edits are temporary.\n"
	}
	prefix = lipgloss.Wrap(prefix, width, "") + "\n"
	buttons, regions := layoutModalActions([]modalButtonSpec{
		{rendered: m.renderPrimaryModalButton(submit, "y / q", m.modalFocus == exitSubmit), action: modalMouseAction{focus: exitSubmit}},
		{rendered: m.renderModalButton("Cancel", "n/ESC/C-c/C-g", m.modalFocus == exitCancel), action: modalMouseAction{focus: exitCancel}},
		{rendered: m.renderModalButton("Reboot…", "r", m.modalFocus == exitReboot), action: modalMouseAction{focus: exitReboot}},
		{rendered: m.renderDangerModalButton("Abort", "a", m.modalFocus == exitAbort), action: modalMouseAction{focus: exitAbort}},
	}, width, strings.Count(prefix, "\n"))
	return prefix + buttons, append(regions, closeRegion)
}

func (m AppModel) exitMenuBackground() tea.View {
	m.dialogHelp = m.exitMenu.help
	m.exitMenu, m.actionFlash, m.wheelFrame = nil, nil, nil
	return m.View()
}

func (m AppModel) renderExitMenu(background string) (string, []modalMouseRegion) {
	m.modal, m.modalFocus = exitMenuModal, m.exitMenu.focus
	m.isearch, m.completion, m.askAI = isearchState{}, completionState{}, nil
	content, regions := m.renderWithModalLayout(background)
	if m.exitMenu.reboot != nil {
		m.modal, m.modalFocus = rebootModal, m.exitMenu.reboot.focus
		return m.renderWithModalLayout(content)
	}
	return content, regions
}

func (m AppModel) exitMenuView() tea.View {
	view := m.exitMenuBackground()
	if m.width > 0 && m.height > 0 {
		var regions []modalMouseRegion
		view.Content, regions = m.renderExitMenu(view.Content)
		view.Cursor = nil
		m.placeRebootCursor(&view, regions)
		view.MouseMode = tea.MouseModeAllMotion
	}
	return view
}
