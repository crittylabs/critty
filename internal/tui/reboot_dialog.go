package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	rebootInputFocus = iota
	rebootCancelFocus
	rebootConfirmFocus
)

const (
	rebootInputPrompt    = "> "
	rebootDefaultCommand = "critty"
)

type rebootDialog struct {
	input             lineEditor
	focus             int
	problem           string
	clipboardID       uint64
	killRing          killRing
	prefix            bool
	completion        completionState
	completionSource  executableCompletionSource
	completionEntries []completionItem
	completionLoaded  bool
	completionRequest *rebootCompletionRequest
}

type rebootEditorPasteMsg struct {
	dialog *rebootDialog
	paste  lineEditorPasteMsg
}

func (menu *exitMenuState) openReboot(defaultPath func() string, ring killRing) tea.Cmd {
	path := rebootDefaultCommand
	if defaultPath != nil {
		path = defaultPath()
	}
	menu.focus = exitReboot
	menu.reboot = &rebootDialog{input: newLineEditor(path, 0),
		killRing: killRing{entries: slices.Clone(ring.entries)}}
	return menu.reboot.input.Focus()
}

func (d *rebootDialog) fail(reason string) tea.Cmd {
	d.problem = headerLabel(reason)
	d.completion.dismiss()
	d.completionRequest = nil
	return tea.Batch(d.setFocus(rebootInputFocus), tea.Raw("\a"))
}

func (d *rebootDialog) setFocus(focus int) tea.Cmd {
	d.focus = focus
	if focus == rebootInputFocus {
		return d.input.Focus()
	}
	d.input.Blur()
	d.completion.items, d.completionRequest = nil, nil
	d.completion.key = completionKey{}
	return nil
}

func (d *rebootDialog) handle(msg tea.Msg, regions func() []modalMouseRegion, width, height int) (bool, int, tea.Cmd) {
	switch input := msg.(type) {
	case tea.KeyPressMsg:
		if key.Matches(input, keys.Help) {
			return false, exitNoAction, nil
		}
		if d.focus == rebootInputFocus {
			var cmd tea.Cmd
			if d.completion.handleKey(input, func() { cmd = d.acceptCompletion() }) {
				return true, exitNoAction, cmd
			}
			if input.String() == "tab" && !d.input.hasSelection() {
				return true, exitNoAction, d.refreshCompletion(true)
			}
		}
		switch input.String() {
		case "esc", "ctrl+c", "ctrl+g":
			return true, exitCancelReboot, nil
		case "enter":
			if d.focus == rebootCancelFocus {
				return true, exitCancelReboot, nil
			}
			return true, exitConfirmReboot, nil
		case "tab", "shift+tab":
			step := 1
			if input.String() == "shift+tab" {
				step = 2
			}
			return true, exitNoAction, d.setFocus((d.focus + step) % 3)
		}
		if d.focus == rebootInputFocus {
			return true, exitNoAction, d.edit(input)
		}
		return true, exitNoAction, nil
	case tea.MouseClickMsg:
		if input.Button == tea.MouseLeft {
			visible := regions()
			_, rect, offset := d.completionLayout(visible, width, height)
			var cmd tea.Cmd
			if d.completion.click(input.Mouse(), rect, offset, func() { cmd = d.acceptCompletion() }) {
				return true, exitNoAction, cmd
			}
			for _, region := range visible {
				if !region.rect.contains(input.Mouse()) || region.action.dialog {
					continue
				}
				if region.action.lineInput {
					cmd := d.setFocus(rebootInputFocus)
					left, width := lineEditorColumns(rebootInputPrompt, region.rect)
					d.input.click(input.X-left, width)
					return true, exitNoAction, tea.Batch(cmd, d.refreshCompletion(false))
				}
				if region.action.close || region.action.focus == rebootCancelFocus {
					return true, exitCancelReboot, nil
				}
				return true, exitConfirmReboot, nil
			}
		}
		return true, exitNoAction, nil
	case tea.MouseMotionMsg:
		if d.input.dragging {
			for _, region := range regions() {
				if region.action.lineInput {
					left, width := lineEditorColumns(rebootInputPrompt, region.rect)
					d.input.drag(input.X-left, width)
					break
				}
			}
		}
		return true, exitNoAction, nil
	case tea.MouseReleaseMsg:
		d.input.release()
		return true, exitNoAction, d.refreshCompletion(false)
	case tea.PasteMsg:
		if d.focus == rebootInputFocus {
			d.input.paste(input.Content)
			d.problem = ""
			return true, exitNoAction, d.refreshCompletion(false)
		}
		return true, exitNoAction, nil
	case tea.MouseWheelMsg:
		if d.completion.active() {
			switch input.Button {
			case tea.MouseWheelUp:
				d.completion.move(-1)
			case tea.MouseWheelDown:
				d.completion.move(1)
			}
		}
		return true, exitNoAction, nil
	}
	return false, exitNoAction, nil
}

func (d *rebootDialog) edit(msg tea.KeyPressMsg) tea.Cmd {
	if d.prefix {
		d.prefix = false
		if msg.String() == "h" {
			d.input.input.CursorEnd()
			d.input.anchor, d.input.selecting = 0, true
			return d.refreshCompletion(false)
		}
		return nil
	}
	if msg.String() == "ctrl+x" {
		d.prefix = true
		return nil
	}
	if msg.String() == "alt+w" {
		text := d.input.selectedText()
		if text == "" {
			return nil
		}
		d.input.clearSelection()
		d.killRing.interrupt()
		d.killRing.add(text, false)
		d.killRing.interrupt()
		return tea.SetClipboard(text)
	}
	if kill, _ := lineEditorKill(msg, d.input.input.KeyMap); !kill && msg.String() != "ctrl+y" {
		d.killRing.interrupt()
	}
	m := AppModel{killRing: d.killRing, clipboardID: d.clipboardID}
	before := d.input.snapshot()
	cmd := m.editLineEditor(&d.input, msg)
	d.killRing, d.clipboardID = m.killRing, m.clipboardID
	if d.input.Value() != before.value {
		d.problem = ""
	}
	var complete tea.Cmd
	if d.input.snapshot() != before {
		complete = d.refreshCompletion(false)
	}
	if cmd == nil {
		return complete
	}
	return tea.Batch(complete, func() tea.Msg {
		msg := cmd()
		if paste, ok := msg.(lineEditorPasteMsg); ok {
			return rebootEditorPasteMsg{dialog: d, paste: paste}
		}
		return msg
	})
}

func (menu *exitMenuState) finishRebootPaste(msg rebootEditorPasteMsg) tea.Cmd {
	if menu == nil || menu.reboot != msg.dialog || msg.paste.id != msg.dialog.clipboardID || msg.dialog.focus != rebootInputFocus {
		return nil
	}
	if msg.paste.err != nil {
		return msg.dialog.fail("Clipboard: " + msg.paste.err.Error())
	}
	msg.dialog.input.paste(msg.paste.text)
	msg.dialog.problem = ""
	return msg.dialog.refreshCompletion(false)
}

func (m AppModel) rebootModalContent(width int) (string, []modalMouseRegion) {
	d := m.exitMenu.reboot
	title, closeRegion := m.modalTitle("Reboot Critty", width)
	message := lipgloss.Wrap("Re-execute Critty using the selected executable and reload settings.", width, "")
	label := "Executable:  "
	text, _ := d.input.view(max(1, width-lipgloss.Width(rebootInputPrompt)), rebootDefaultCommand)
	if d.input.Value() == "" {
		label += footerDescStyle.Render("default from PATH") + "  "
		text = lipgloss.NewStyle().Faint(true).Render(text)
	}
	label += keyLabelStyle().Render("TAB") + footerStyle.Render(" complete")
	prefix := title + "\n" + message + "\n\n" + lipgloss.Wrap(label, width, "") + "\n"
	regions := []modalMouseRegion{{
		rect:   mouseRect{top: strings.Count(prefix, "\n"), bottom: strings.Count(prefix, "\n") + 1, right: width},
		action: modalMouseAction{lineInput: true},
	}}
	content := prefix + rebootInputPrompt + text + "\n\n"
	if d.problem != "" {
		content += footerErrorStyle.Render(lipgloss.Wrap(d.problem, width, "")) + "\n\n"
	}
	buttons, buttonRegions := layoutModalActions([]modalButtonSpec{
		{rendered: m.renderPrimaryModalButton("Reboot", "RET", d.focus == rebootConfirmFocus), action: modalMouseAction{focus: rebootConfirmFocus}},
		{rendered: m.renderModalButton("Cancel", "ESC", d.focus == rebootCancelFocus), action: modalMouseAction{focus: rebootCancelFocus}},
	}, width, strings.Count(content, "\n"))
	return content + buttons, append(append(regions, buttonRegions...), closeRegion)
}

func (m AppModel) placeRebootCursor(view *tea.View, regions []modalMouseRegion) {
	if m.exitMenu == nil || m.exitMenu.reboot == nil {
		return
	}
	for _, region := range regions {
		if !region.action.lineInput {
			continue
		}
		if c := lineEditorCursor(m.exitMenu.reboot.input, rebootInputPrompt, region.rect); c != nil {
			c.X, c.Y = c.X+region.rect.left, c.Y+region.rect.top
			if c.X >= 0 && c.X < m.width && c.Y >= 0 && c.Y < m.height {
				view.Cursor = c
			}
		}
		return
	}
}
