package tui

import (
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// Help has its own navigation and search state when opened over another
// interactive surface. The underlying model continues to receive background
// results, including draft saves and clipboard reads.
type helpOverlay struct {
	offset      int
	search      isearchState
	searchInput lineEditor
	history     *isearchHistory
	drag        *scrollbarDrag
	clipboardID uint64
	killRing    killRing
}

func newHelpOverlay(m *AppModel) *helpOverlay {
	return &helpOverlay{search: isearchState{isearchOptions: m.isearch.isearchOptions}, history: m.isearchHistory(),
		killRing: killRing{entries: slices.Clone(m.killRing.entries)}}
}

func (h *helpOverlay) model(m AppModel) AppModel {
	m.modal, m.modalFocus = helpModal, 0
	m.helpOffset, m.isearch, m.isearchInput = h.offset, h.search, h.searchInput
	m.searchHistory, m.scrollDrag = h.history, h.drag
	m.clipboardID, m.killRing = h.clipboardID, h.killRing
	m.paneResize = paneResizeDrag{}
	m.completion = completionState{}
	m.wheelFrame = nil
	m.askAI = nil
	return m
}

func (h *helpOverlay) save(m *AppModel) {
	h.offset, h.search, h.searchInput = m.helpOffset, m.isearch, m.isearchInput
	h.history, h.drag = m.searchHistory, m.scrollDrag
	h.clipboardID, h.killRing = m.clipboardID, m.killRing
}

func (h *helpOverlay) view(m AppModel, background tea.View) tea.View {
	if m.width <= 0 || m.height <= 0 {
		return background
	}
	help := h.model(m)
	content, regions := help.renderWithModalLayout(background.Content)
	background.Content, background.Cursor = content, nil
	background.MouseMode = tea.MouseModeAllMotion
	help.placeModalCursor(&background, regions)
	return background
}

func (h *helpOverlay) resize(m AppModel) {
	help := h.model(m)
	help.scrollDrag = nil
	if help.isearch.target == searchHelp {
		help.resizeHelpSearch()
	}
	h.save(&help)
}

type helpLineEditorPasteMsg struct {
	overlay *helpOverlay
	paste   lineEditorPasteMsg
}

// input consumes interactive events while allowing all other messages to
// reach the underlying dialog or pane.
func (h *helpOverlay) input(m AppModel, msg tea.Msg, background func() tea.View) (handled, close bool, cmd tea.Cmd) {
	help := h.model(m)
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		help.scrollDrag = nil
		close, cmd = help.helpKey(msg)
	case helpLineEditorPasteMsg:
		if msg.overlay == h && msg.paste.id == h.clipboardID && help.isearch.active && help.isearch.editing {
			if msg.paste.err != nil {
				cmd = tea.Raw("\a")
			} else {
				help.isearchInput.paste(msg.paste.text)
			}
		}
	case tea.PasteMsg:
		if help.isearch.active {
			if help.isearch.editing {
				help.isearchInput.paste(msg.Content)
			} else {
				help.isearchPaste(msg.Content)
			}
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			_, regions := help.renderWithModalLayout(background().Content)
			help.scrollDrag = nil
			for _, region := range regions {
				r, thumb := region.rect, region.action.scrollbar
				if thumb != nil && msg.X == r.right-1 && msg.Y >= thumb.track && msg.Y < thumb.track+thumb.page {
					help.scrollDrag = &scrollbarDrag{target: scrollDialog, modal: helpModal, origin: msg.Mouse(), thumb: *thumb}
					if !thumb.contains(msg.Y) {
						cmd = help.dragScrollbar(msg.Mouse(), false)
					}
					break
				}
			}
			if help.scrollDrag == nil {
				close, cmd = help.clickHelpRegions(regions, msg.Mouse())
			}
		}
	case tea.MouseMotionMsg:
		if help.scrollDrag != nil {
			cmd = help.dragScrollbar(msg.Mouse(), false)
		}
	case tea.MouseReleaseMsg:
		if help.scrollDrag != nil {
			cmd = help.dragScrollbar(msg.Mouse(), true)
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			help.scrollHelp(-3)
		case tea.MouseWheelDown:
			help.scrollHelp(3)
		}
	default:
		return false, false, nil
	}
	h.save(&help)
	if cmd != nil {
		result := cmd
		cmd = func() tea.Msg {
			if msg := result(); msg != nil {
				if paste, ok := msg.(lineEditorPasteMsg); ok {
					return helpLineEditorPasteMsg{overlay: h, paste: paste}
				}
				return msg
			}
			return nil
		}
	}
	return true, close, cmd
}

// The keyboard help can interrupt dialog input, a focused search, or another
// transient interaction without accepting or cancelling that interaction.
func (m *AppModel) handleHelpOverlay(msg tea.Msg) (bool, tea.Cmd) {
	if m.dialogHelp == nil {
		if _, ok := msg.(helpLineEditorPasteMsg); ok {
			return true, nil
		}
	}
	if m.dialogHelp != nil {
		handled, close, cmd := m.dialogHelp.input(*m, msg, m.helpBackground)
		if close {
			m.dialogHelp = nil
		}
		return handled, cmd
	}
	press, ok := msg.(tea.KeyPressMsg)
	if !ok || !key.Matches(press, keys.Help) || m.modal == helpModal {
		return false, nil
	}
	if m.exitMenu == nil && m.modal == noModal && (len(m.tabs) > 0 || m.browser != nil) && m.trustDialog == nil && m.activePaneSearch() == nil && !m.projectSearchFocused() &&
		m.linkNav == nil && m.resizeStart == nil && m.tableResize == nil && !m.clipboardPending && m.prCheck.cancel == nil &&
		!m.controlXPending && !m.metaSPending && m.err == nil {
		return false, nil
	}
	m.dialogHelp = newHelpOverlay(m)
	m.actionFlash, m.wheelFrame = nil, nil
	return true, nil
}

func (m AppModel) helpBackground() tea.View {
	m.dialogHelp = nil
	m.actionFlash, m.wheelFrame, m.paneResize.view = nil, nil, nil
	return m.View()
}

// The same key handling is used by the standalone Help and the overlay.
func (m *AppModel) helpKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	if key.Matches(msg, keys.Help) {
		if m.isearch.active {
			return true, m.exitISearch(false)
		}
		return true, nil
	}
	if m.isearch.active {
		handled, cmd := m.handleISearchKey(msg)
		if handled {
			return false, cmd
		}
		close, next := m.helpKey(msg)
		return close, tea.Batch(cmd, next)
	}
	switch msg.String() {
	case "/", "ctrl+s", "?", "ctrl+r":
		m.startISearch(msg.String() == "/" || msg.String() == "ctrl+s")
	default:
		if msg.String() == "q" || key.Matches(msg, keys.Cancel) {
			return true, nil
		}
		m.navigateHelp(msg)
	}
	return false, nil
}
