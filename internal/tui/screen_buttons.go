package tui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// screenButton names a control in the review bar, the file header, or the
// footer.  Laying out the screen records where each one is, so clicks, key
// presses, and activation feedback all find it the same way.
type screenButton uint8

const (
	buttonBack screenButton = iota
	buttonForward
	buttonWatch
	buttonTrust
	buttonFinish
	buttonWhitespace
	buttonSplit
	buttonWhitespaceMarker
	buttonScope
	buttonCommit
	buttonMarkdownView
	buttonCopyText
	buttonQuoteComment
	buttonAskAI
	buttonReloadPR
	buttonSmartCase
	buttonLineNumbers
	buttonCaret
	buttonImages
	screenButtonCount
)

// screenButtons holds the screen rectangle of each button drawn in a frame.
type screenButtons struct {
	rects [screenButtonCount]mouseRect
	shown [screenButtonCount]bool
}

// place records a button's rectangle.  A button that is drawn but not shown
// keeps its rectangle as an anchor and ignores clicks.
func (b *screenButtons) place(id screenButton, rect mouseRect, shown bool) {
	b.rects[id], b.shown[id] = rect, shown
}

// placeAll records buttons whose rectangles were noted while rendering.
func (b *screenButtons) placeAll(buttons []placedButton) {
	for _, button := range buttons {
		b.place(button.id, button.rect, true)
	}
}

// locate finds a rendered button in a block that starts at screen row top.
func (b *screenButtons) locate(id screenButton, block string, top int, button string) {
	rect, ok := buttonRect(block, top, button)
	b.place(id, rect, ok)
}

func (b *screenButtons) rect(id screenButton) mouseRect { return b.rects[id] }

func (b *screenButtons) has(id screenButton) bool { return b.shown[id] }

func (b *screenButtons) hit(id screenButton, mouse tea.Mouse) bool {
	return b.shown[id] && b.rects[id].contains(mouse)
}

// at returns the button under the pointer.
func (b *screenButtons) at(mouse tea.Mouse) (screenButton, bool) {
	for id := range screenButtonCount {
		if b.hit(id, mouse) {
			return id, true
		}
	}
	return 0, false
}

// screenButtonKeys pairs each key that has a button with that button, so
// pressing the key gives the same feedback as clicking it.
func screenButtonKeys() []struct {
	binding key.Binding
	button  screenButton
} {
	return []struct {
		binding key.Binding
		button  screenButton
	}{
		{keys.CommitPicker, buttonCommit},
		{keys.RoundScope, buttonScope},
		{keys.Reload, buttonReloadPR},
		{keys.Watch, buttonWatch},
		{keys.Quit, buttonFinish},
		{keys.Copy, buttonCopyText},
		{keys.CaretMode, buttonCaret},
		{keys.MarkdownSource, buttonMarkdownView},
		{key.NewBinding(key.WithKeys("#")), buttonLineNumbers},
		{keys.Images, buttonImages},
	}
}

// pressScreenButton runs a button's action.  It reports false for a button
// whose action depends on what is selected; those are handled where that
// context is known.
func (m *AppModel) pressScreenButton(id screenButton) (tea.Cmd, bool) {
	switch id {
	case buttonBack:
		return m.stepViewHistory(false), true
	case buttonForward:
		return m.stepViewHistory(true), true
	case buttonWatch:
		return m.toggleWatch(), true
	case buttonTrust:
		m.openTrustDialog()
	case buttonFinish:
		m.leaveCommit()
		if m.readOnly {
			return tea.Quit, true
		}
		m.openFinishModal()
	case buttonWhitespace, buttonWhitespaceMarker:
		m.toggleWhitespace()
	case buttonSplit:
		m.toggleSplit()
	case buttonScope:
		return m.openDiffScope(), true
	case buttonCommit:
		return m.openCommitPicker(), true
	case buttonMarkdownView:
		return m.toggleMarkdownSource(), true
	case buttonSmartCase:
		return m.toggleSmartCase(), true
	case buttonLineNumbers:
		m.toggleLineNumbers()
	case buttonCaret:
		if m.storyFocused() {
			_, cmd := m.handleStoryNavigationKey(tea.KeyPressMsg{Code: tea.KeyF7})
			return cmd, true
		}
		if p := m.folder.pane; p != nil {
			p.toggleCaretMode()
			m.focused = p.focused
			m.renderFileTree()
			return nil, true
		}
		if m.folder.active() {
			return nil, true
		}
		m.toggleCaretMode()
	case buttonImages:
		return m.toggleImages(), true
	default:
		return nil, false
	}
	return nil, true
}
