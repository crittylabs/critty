package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/form"
	"github.com/crittylabs/critty/v3/internal/icons"
)

const footerMinHeight = 22
const footerHelpPrompt = "M-? (Meta+Shift+?) opens Help"

func (m AppModel) footerHeight() int {
	if footer := m.renderFooter(); footer != "" {
		return lipgloss.Height(footer)
	}
	return 0
}

func (m AppModel) footerEchoWidth() int {
	if len(m.footerActions()) == 0 {
		return m.width
	}
	return m.width / 2
}

func (m AppModel) renderFooter() string {
	if m.width <= 0 {
		return ""
	}
	if m.resizeStart != nil {
		hint := "Resize · ←↓↑→ / hjkl / C-b/n/p/f move border · RET apply · C-c/C-g cancel"
		if ansi.StringWidth(hint) > m.width {
			hint = "Resize · ←↓↑→ move · RET apply · C-c/C-g cancel"
		}
		return renderFooterEcho(hint, footerNoticeStyle, m.width, true)
	}
	if m.isearch.active && m.modal == noModal {
		controls, _ := m.isearchControls(0)
		return m.renderISearchPrompt() + "\n" + controls
	}
	if p := m.folder.pane; p != nil && m.modal == noModal && !m.controlXPending {
		if p.isearch.active {
			return p.renderFooter()
		}
		return ansi.Truncate(" Local folder preview · s switch panes · Esc close", m.width, "")
	}

	echo, style, wrap := m.footerEcho()
	buttons := m.footerActions()
	if len(buttons) == 0 {
		return renderFooterEcho(echo, style, m.width, wrap)
	}
	echoWidth := m.width / 2
	if echo == footerHelpPrompt && echoWidth < ansi.StringWidth(echo) {
		echo = "M-? Help"
	}
	left := lipgloss.NewStyle().Width(echoWidth).Render(renderFooterEcho(echo, style, echoWidth, wrap))
	right := m.renderFooterButtons(buttons, m.width-echoWidth)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

func renderFooterEcho(text string, style lipgloss.Style, width int, wrap bool) string {
	if text == "" || width <= 0 {
		return ""
	}
	if !wrap {
		return style.Render(ansi.Truncate(text, width, "…"))
	}
	first, rest, _ := strings.Cut(lipgloss.Wrap(text, width, ""), "\n")
	if rest == "" {
		return style.Render(first)
	}
	return style.Render(first) + "\n" + style.Render(ansi.Truncate(strings.ReplaceAll(rest, "\n", " "), width, "…"))
}

func (m AppModel) footerEcho() (string, lipgloss.Style, bool) {
	switch {
	case m.prCheck.loading:
		return "Reloading GitHub PR…  ESC cancel", footerNoticeStyle, false
	case m.prCheck.cancel != nil:
		return "Checking GitHub PR…  ESC cancel", footerNoticeStyle, false
	case m.prCheck.problem != "":
		return headerLabel(m.prCheck.problem), footerErrorStyle, true
	case m.reload.err != nil:
		return m.renderReloadStatus(), footerErrorStyle, true
	case m.locationError != "":
		if m.locationError == copiedTextNotice || strings.HasPrefix(m.locationError, "Opened ") {
			return headerLabel(m.locationError), footerNoticeStyle, false
		}
		return headerLabel(m.locationError), footerErrorStyle, true
	case m.modal == noModal && m.prCheck.watchProblem != "":
		return headerLabel(m.prCheck.watchProblem), footerNoticeStyle, true
	case m.modal == noModal && m.prCheck.changed:
		return "PR head or base changed. Reload? M-r or click Reload PR", footerNoticeStyle, true
	case m.modal == noModal && m.prCheck.polling:
		return "Watch: checking GitHub PR…", footerNoticeStyle, false
	case m.finishPromptWarning != "" && m.modal == noModal:
		return headerLabel(m.finishPromptWarning), footerErrorStyle, true
	case m.controlXPending:
		if m.browser != nil && m.modal == noModal {
			return "C-x · w resize · / project search · C-g cancel", footerStyle, false
		}
		if m.modal == noModal {
			if m.focused == contentPane && len(m.tabs) > 0 && m.tab().doc != nil && !m.tab().isBinary {
				return "C-x · w resize · h select all · C-g cancel", footerStyle, false
			}
			return "C-x · w resize · C-g cancel", footerStyle, false
		}
		return "C-x · h select all · C-g cancel", footerStyle, false
	case m.browser != nil && m.sidebarView == projectSearchView && m.browser.search.prefix:
		return "M-s · i case · w word · r regexp · h hidden", footerStyle, false
	case m.notice.text != "":
		if m.notice.warning {
			return headerLabel(m.notice.text), footerErrorStyle, true
		}
		return headerLabel(m.notice.text), footerNoticeStyle, false
	case m.editorMark && m.isTextModal() && m.modalTextarea.Focused() && !m.modalTextarea.HasSelection():
		return "Mark set · move to select", footerStyle, false
	case m.modal != noModal && m.modal != helpModal && m.modalSelectedText() != "":
		return "C-c/C-g · ESC cancel selection", footerStyle, false
	case m.height < footerMinHeight:
		return "", footerStyle, false
	case m.projectSearchFocused():
		hint := "Tab fields · M-s i/w/r/h mode · Enter search · Esc Files"
		switch m.browser.search.field {
		case typeField:
			s := &m.browser.search
			switch {
			case s.labelFocus != 0:
				hint = "←/→ move · Backspace/Del/C-d remove type"
			case s.menu.active():
				hint = "↑/↓ select · Tab add · Esc dismiss"
			case s.inputs[2].Value() != "" && !s.menu.dismissed:
				hint = "No completion"
			case len(s.labels) > 0:
				hint = "Prefix + Tab · ← select · Backspace remove"
			default:
				hint = "Prefix + Tab to add a type · Empty for all"
			}
		case hitsField:
			hint = "↑↓ preview · Enter open · / edit · Esc Files"
		}
		return hint, footerStyle, false
	case m.modal == commitPickerModal && m.editingCommitRange():
		return "RET save range · ESC cancel", footerStyle, false
	case m.modal == commitPickerModal:
		if m.reviewModel().comparison.loadRemote != nil {
			return "RET view commit · ESC cancel", footerStyle, false
		}
		return "RET view commit · SPC edit range", footerStyle, false
	case m.modal != noModal:
		return footerHelpPrompt, footerStyle, false
	}
	return m.footerFocusGuide(), footerStyle, false
}

func (m AppModel) footerFocusGuide() string {
	if m.comparison.selection.hasText() || m.hasSelectedSourceText() {
		return "C-c/C-g · ESC cancel selection"
	}
	if m.focused == commitPane {
		return "M-n/M-p switch commit · n/N jump to message"
	}
	if len(m.tabs) == 0 {
		return footerHelpPrompt
	}
	t := m.tab()
	if t.selecting {
		if m.readOnly {
			return "M-w copy lines · C-c/C-g/ESC cancel"
		}
		return "RET comment on lines · C-c/C-g/ESC cancel"
	}
	if id := m.selectedCommentID(); id != "" {
		comment, drifted := m.driftedComment(id)
		if m.threadCollapsed(id, comment.Resolved, drifted, true) {
			return "RET unfold thread"
		}
		if m.readOnly {
			return "RET open thread · ← fold"
		}
		if comment.Resolved {
			return "RET open thread · r unresolve"
		}
		return "RET open · r resolve · R resolve+next"
	}
	if m.focused == contentPane && !m.readOnly && !t.markdownSourceView && t.cursorSide == "" && !t.cursorOnAnnotation {
		if item := m.formRows[t.path][t.cursorLine].item; item != nil {
			switch {
			case item.RankFixed:
				return "SPC confirm order · fixed item"
			case item.Rank:
				return "SPC confirm · M-↑/↓ move · M-←/→ level"
			case item.SelectAll != nil:
				return "SPC select or clear all"
			case form.IsTextField(*item):
				return "SPC edit answer"
			case item.Choice:
				return "SPC choose option"
			default:
				return "SPC toggle answer"
			}
		}
	}
	if m.focused == commentPane && m.sidebarView == filesView && m.outline.focused {
		return "↑/↓ jump to entry · RET return to source"
	}
	if m.caretMode && m.focused == contentPane {
		return "M-b/M-f move by word · v/C-SPC select text"
	}
	return footerHelpPrompt
}

func (m AppModel) footerActions() []string {
	switch {
	case m.modal != noModal && m.modal != helpModal && m.modalSelectedText() != "":
		return []string{m.copyTextButton()}
	case m.modal == noModal && m.hasSelectedSourceText():
		buttons := []string{m.copyTextButton()}
		if !m.readOnly {
			buttons = append(buttons, m.quoteCommentButton())
			if m.canAskAI() {
				buttons = append(buttons, renderFooterAction("Ask AI"))
			}
		}
		return buttons
	case m.height < footerMinHeight || m.modal == commitPickerModal:
		return nil
	case m.focused == commitPane && m.comparison.selection.hasText():
		return []string{m.copyTextButton()}
	case len(m.tabs) == 0:
		return nil
	}
	buttons := []string{m.lineNumbersButton(), m.caretButton(), m.imagesButton()}
	if m.modal == noModal && m.canAskAI() {
		buttons = append([]string{renderFooterAction("Ask AI")}, buttons...)
	}
	if m.showPRReload() {
		buttons = append([]string{renderFooterAction("Reload PR")}, buttons...)
	}
	return buttons
}

func (m AppModel) showPRReload() bool {
	return m.prCheck.check != nil && m.modal == noModal && !m.comparison.active() && m.prCheck.changed && m.prCheck.cancel == nil
}

func renderFooterAction(label string) string {
	return footerActionStyle.Render(label + " ")
}

func (m AppModel) footerToggle(enabled bool) string {
	ld := lipgloss.LightDark(terminalIsDark)
	style := footerActionStyle.Padding(0).Width(2)
	if enabled {
		return style.Foreground(ld(lipgloss.Color("#246627"), lipgloss.Color("#82C899"))).
			Render(m.icons.Glyph(icons.ToggleOn, "☑︎"))
	}
	return style.Foreground(ld(lipgloss.Color("#646464"), lipgloss.Color("#A5A5A5"))).
		Render(m.icons.Glyph(icons.ToggleOff, "☐"))
}

func (m AppModel) renderFooterStatus(mark, label string) string {
	style := footerActionStyle.Padding(0)
	if m.icons {
		label = " " + label
	}
	return style.Render(" ") + mark + style.Render(label+" ")
}

// Wrap between whole actions so a visible button always has a complete hit area.
func (m AppModel) renderFooterButtons(buttons []string, width int) string {
	if width <= 0 {
		return ""
	}
	maxRows := 1
	if m.height >= 30 {
		maxRows = 2
	}
	separator := footerActionStyle.Padding(0).Foreground(footerActionDivider).Render(m.icons.Glyph(icons.DividerLeft, "‹"))
	leading := m.headerEdge(icons.TabLeft, footerActionStyle.GetBackground(), lipgloss.NewStyle())

	var rows []string
	var row string
	rowWidth := 0
	omitted := false
	for _, button := range buttons {
		partWidth := lipgloss.Width(separator + button)
		if partWidth > width {
			omitted = true
			continue
		}
		if row != "" && rowWidth+partWidth > width {
			if len(rows)+1 == maxRows {
				omitted = true
				break
			}
			rows = append(rows, row)
			row, rowWidth = "", 0
		}
		if row == "" {
			row = leading
		} else {
			row += separator
		}
		row += button
		rowWidth += partWidth
	}
	if row != "" {
		rows = append(rows, row)
	}
	if omitted {
		if len(rows) == 0 {
			rows = append(rows, "…")
		} else if last := len(rows) - 1; lipgloss.Width(rows[last]) < width {
			rows[last] += footerStyle.Render("…")
		}
	}
	align := lipgloss.NewStyle().Width(width).Align(lipgloss.Right)
	return align.Render(strings.Join(rows, "\n"))
}
