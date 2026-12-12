package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const noticeDuration = 2 * time.Second

type footerNotice struct {
	text       string
	generation uint64
	warning    bool
}

type noticeExpiredMsg uint64

func (m *AppModel) flashNotice(text string) tea.Cmd {
	return m.showFooterNotice(text, false)
}

func (m *AppModel) flashWarning(text string) tea.Cmd {
	return m.showFooterNotice(text, true)
}

func (m *AppModel) flashError(text string) tea.Cmd {
	return tea.Batch(tea.Raw("\a"), m.flashWarning(text))
}

func (m *AppModel) showFooterNotice(text string, warning bool) tea.Cmd {
	cmd := m.setFooterNotice(text, warning)
	m.relayoutNotice()
	return cmd
}

func (m *AppModel) setFooterNotice(text string, warning bool) tea.Cmd {
	m.notice.text = text
	m.notice.warning = warning
	m.notice.generation++
	generation := m.notice.generation
	return tea.Tick(noticeDuration, func(time.Time) tea.Msg { return noticeExpiredMsg(generation) })
}

func (m *AppModel) expireNotice(msg noticeExpiredMsg) {
	if uint64(msg) != m.notice.generation {
		return
	}
	m.notice.text = ""
	m.relayoutNotice()
}

func (m *AppModel) relayoutNotice() {
	attention := m.captureDiffAttention()
	offset := m.contentViewport.YOffset()
	m.recalculateLayout()
	m.rebuildContent()
	m.contentViewport.SetYOffset(offset)
	m.restoreDiffAttention(attention)
}
