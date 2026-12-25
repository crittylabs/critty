package tui

import (
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// The Story uses an embedded document viewer for text navigation. The regular
// sidebar renderer still owns links and mouse targets, and the review's
// Contents pane retains its own cursor and viewport.
func (m *AppModel) storyViewer() *AppModel {
	story := &m.story
	if story.viewer != nil {
		return story.viewer
	}
	index := slices.IndexFunc(m.tabs, func(tab FileTab) bool { return tab.path == story.tab.path })
	if index < 0 || story.tab.doc == nil {
		return nil
	}
	pane := &AppModel{
		access: m.access, rootMarkers: m.rootMarkers,
		tabs: slices.Clone(m.tabs), activeTab: index, focused: contentPane,
		contentViewport: story.viewport, contentLayout: story.layout,
		width: m.width, height: m.height, embedded: true, hideLineNumbers: true, readOnly: true,
		session: m.session, attachments: m.attachments, icons: m.icons,
		maxWrapWidth: m.maxWrapWidth, maxFrontmatterLines: m.maxFrontmatterLines, remoteImages: m.remoteImages,
		searchHistory: m.isearchHistory(), killRing: m.killRing,
		lineColumn: story.lineColumn, textSelection: story.selection,
	}
	pane.tabs[index] = story.tab
	m.syncEmbeddedImageDisplay(pane)
	pane.tab().cursorLine = max(1, story.sourceLine(story.cursor))
	pane.textSelection.tab = index
	pane.isearch.isearchOptions = m.isearch.isearchOptions
	story.viewer = pane
	return pane
}

func (m *AppModel) storyViewerActive() bool {
	p := m.story.viewer
	return p != nil && (p.caretMode || p.isearch.active || m.tableResize != nil && m.tableResize.area == tableStory && !m.tableResize.dragging)
}

func (m AppModel) isStoryViewer() bool {
	return m.embedded && len(m.tabs) > 0 && m.tab().attachment != nil && m.tab().attachment.Story
}

func (m *AppModel) syncStoryViewer() {
	p := m.story.viewer
	if p == nil {
		return
	}
	index := slices.IndexFunc(m.tabs, func(tab FileTab) bool { return tab.path == p.tab().path })
	if index < 0 {
		m.story.viewer = nil
		return
	}
	m.setStoryRendering(p, index, p.tab().cursorLine, p.contentViewport.YOffset(), true)
	p.contentViewport.SetYOffset(m.story.viewport.YOffset())
	if !m.storyViewerActive() {
		m.story.viewer = nil
		m.layoutStory()
	}
}

func (m *AppModel) handleStoryNavigationKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.modal != noModal || m.isearch.active || !m.storyFocused() {
		return false, nil
	}
	if m.story.viewer == nil && key.Matches(msg, keys.SelectVertical, keys.SelectHorizontal) {
		m.storyViewer()
	}
	if p := m.story.viewer; p != nil && (p.caretMode || key.Matches(msg, keys.SelectVertical, keys.SelectHorizontal)) {
		p.focused = contentPane
		if key.Matches(msg, keys.Copy) && p.hasTextSelection() {
			return true, m.copyStoryViewerSelection()
		}
		if p.handleCaretKey(msg) {
			m.syncStoryViewer()
			return true, nil
		}
	}
	if key.Matches(msg, keys.CaretMode) {
		if p := m.storyViewer(); p != nil {
			p.toggleCaretMode()
			m.syncStoryViewer()
		}
		return true, nil
	}
	switch msg.String() {
	case "ctrl+s", "ctrl+r", "/", "?":
		if p := m.storyViewer(); p != nil {
			p.rememberCaretColumn()
			p.clearTextSelection()
			p.startISearch(msg.String() == "ctrl+s" || msg.String() == "/")
			m.syncStoryViewer()
		}
		return true, nil
	}
	return false, nil
}

func (m *AppModel) copyStoryViewerSelection() tea.Cmd {
	p := m.story.viewer
	m.flashSelectedText()
	p.killRing = m.killRing
	cmd := p.copySelectedText()
	m.killRing = p.killRing
	m.locationError = p.locationError
	m.syncStoryViewer()
	return cmd
}

func (m *AppModel) syncStoryMouseSelection() {
	story := &m.story
	p := story.viewer
	if p == nil || !p.caretMode {
		return
	}
	p.textSelection = story.selection
	p.textSelection.tab = p.activeTab
	p.contentViewport.SetYOffset(story.viewport.YOffset())
	if p.textSelection.active {
		p.tab().cursorLine = p.textSelection.spans[p.textSelection.cursor.span].ref.line
	} else {
		p.tab().cursorLine = story.sourceLine(story.cursor)
	}
	p.rebuildContent()
	m.syncStoryViewer()
}

func (m *AppModel) moveStoryViewerToCursor() {
	story := &m.story
	if p := story.viewer; p != nil {
		p.tab().cursorLine = story.sourceLine(story.cursor)
		p.textSelection = contentTextSelection{}
		p.contentViewport.SetYOffset(story.viewport.YOffset())
		p.rebuildContent()
		p.setCursorColumn(0)
		m.syncStoryViewer()
	}
}
