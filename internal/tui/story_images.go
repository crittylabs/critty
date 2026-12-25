package tui

import tea "charm.land/bubbletea/v2"

// The Story sidebar uses its own placements. The same attachment can also
// be open at a different width in the main pane.
func (m *AppModel) storyImageView() AppModel {
	view := AppModel{
		access: m.access, rootMarkers: m.rootMarkers, tabs: []FileTab{m.story.tab}, embedded: true, hideLineNumbers: true,
		contentViewport: m.story.viewport, contentLayout: m.story.layout,
		maxWrapWidth: m.maxWrapWidth, icons: m.icons, session: m.session, attachments: m.attachments,
		remoteImages: m.remoteImages, svg: m.svg,
	}
	m.syncEmbeddedImageDisplay(&view)
	view.images.cacheClock = m.images.cacheClock
	return view
}

func copyStoryImageState(dst, src *FileTab) {
	dst.markdownImages = src.markdownImages
	dst.markdownImagesPending = src.markdownImagesPending
	dst.previewBlocked = src.previewBlocked
	dst.refreshImages = src.refreshImages
}

func (m *AppModel) prepareStoryImages() tea.Cmd {
	if m.sidebarView != storyView || !m.sidebarVisible() || m.story.tab.doc == nil ||
		m.session != nil && m.session.CJ.RoundState.Finished {
		return nil
	}
	view := m.storyImageView()
	retired := view.releaseHiddenMarkdownImages()
	cmd := m.prepareMarkdownImageView(&view)
	copyStoryImageState(&m.story.tab, view.tab())
	if cmd != nil {
		m.layoutStory()
	}
	return tea.Batch(retired, cmd)
}

func (m *AppModel) storyImageMessage(msg tea.Msg) (bool, tea.Cmd) {
	doc := previewMessageDocument(msg)
	if doc == nil || doc != m.story.tab.doc {
		return false, nil
	}
	view := m.storyImageView()
	model, cmd := view.updateMessage(msg)
	updated := model.(AppModel)
	copyStoryImageState(&m.story.tab, updated.tab())
	m.layoutStory()
	return true, cmd
}

func (m *AppModel) forgetStoryImage(id int) tea.Cmd {
	for _, ref := range m.story.tab.markdownImages {
		if ref.transmitted() && ref.image.id == id {
			view := m.storyImageView()
			cmd := view.forgetImage(id)
			copyStoryImageState(&m.story.tab, view.tab())
			m.layoutStory()
			return cmd
		}
	}
	return nil
}

func (m *AppModel) refreshStoryImages() {
	if m.story.tab.doc != nil {
		view := m.storyImageView()
		view.refreshPreviews(true)
		copyStoryImageState(&m.story.tab, view.tab())
	}
}

func (m *AppModel) finishStoryImagePlacement(msg markdownPlacementMsg) (bool, tea.Cmd) {
	for _, ref := range m.story.tab.markdownImages {
		if ref.image.awaitingPlacement() && ref.image.id == msg.id {
			view := m.storyImageView()
			cmd := view.finishMarkdownPlacement(msg)
			copyStoryImageState(&m.story.tab, view.tab())
			m.layoutStory()
			return true, cmd
		}
	}
	return false, nil
}
