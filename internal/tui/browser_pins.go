package tui

import (
	"image/color"
	"path/filepath"
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v4/internal/icons"
)

func pinColor(dark bool) color.Color {
	return lipgloss.LightDark(dark)(lipgloss.Color("#cf222e"), lipgloss.Color("#ff7b72"))
}

func (m *AppModel) pinMark(pinned, dark bool) string {
	if pinned {
		return lipgloss.NewStyle().Foreground(pinColor(dark)).Render(m.icons.Glyph(icons.Pin, "⚑"))
	}
	return lipgloss.NewStyle().Foreground(viewedMutedColor(dark)).Render(m.icons.Glyph(icons.Unpinned, "⚐"))
}

func isPinKey(msg tea.KeyPressMsg) bool {
	switch msg.String() {
	case "P", "shift+p", "shift+P":
		return true
	}
	return false
}

func (m *AppModel) toggleFocusedPin() tea.Cmd {
	if m.projectSearchFocused() {
		s := m.search
		if s.field == hitsField && len(s.hits) > 0 {
			return m.toggleProjectFilePin(filepath.Join(s.root, s.hits[s.selected].path))
		}
		return nil
	}
	if m.focused == commentPane && m.sidebarView == filesView && !m.outline.focused {
		tree := &m.fileTree
		if tree.cursor < len(tree.rows) && tree.rows[tree.cursor].browserFile() {
			return m.toggleProjectFilePin(tree.rows[tree.cursor].path)
		}
		return nil
	}
	if len(m.tabs) > 0 {
		return m.toggleProjectFilePin(m.tab().path)
	}
	return nil
}

func (row treeRow) browserFile() bool {
	return !row.isDir && !row.more && !row.up
}

func (m *AppModel) browserTabIndices() map[string]int {
	indices := make(map[string]int, len(m.tabs))
	for i := range m.tabs {
		indices[m.tabs[i].path] = i
	}
	return indices
}

func (m *AppModel) browserTabIndex(path string) int {
	for i := range m.tabs {
		if m.tabs[i].path == path {
			return i
		}
	}
	return -1
}

// A browser has at most one replaceable preview.  History and search
// snapshots restore the document, but pinning belongs to the live tab.
func (m *AppModel) installBrowserTab(tab FileTab) []FileTab {
	m.saveTabViewport()
	m.viewedFocused = false
	if m.treeReview() && tab.attachment == nil && tab.path != overallCommentsPath {
		m.restoreTreeReviewTab(&tab)
	}
	index := m.browserTabIndex(tab.path)
	tab.pinned = index >= 0 && m.tabs[index].pinned
	if index < 0 {
		index = slices.IndexFunc(m.tabs, func(t FileTab) bool { return !t.pinned && !m.treeTabHasDiscussion(t) })
	}
	if index < 0 {
		m.activeTab = len(m.tabs)
		m.tabs = append(m.tabs, tab)
		return nil
	}
	old := m.tabs[index]
	m.activeTab, m.tabs[index] = index, tab
	return []FileTab{old}
}

func (m *AppModel) cyclePinnedTab(msg tea.KeyPressMsg) bool {
	step := 1
	switch {
	case key.Matches(msg, keys.PrevTab):
		step = -1
	case !key.Matches(msg, keys.NextTab):
		return false
	}
	return m.stepPinnedTab(step, true)
}

func (m *AppModel) stepPinnedTab(step int, focusFile bool) bool {
	index := m.activeTab
	if m.folder.pane != nil {
		index = m.folderTabIndex()
		if step > 0 {
			index--
		}
	} else if path := m.browser.stepPath; path != "" {
		if i := m.browserTabIndex(path); i >= 0 && m.tabs[i].pinned {
			index = i
		}
	}
	for range m.tabs {
		index = (index + step + len(m.tabs)) % len(m.tabs)
		if m.tabs[index].pinned {
			m.selectBrowserTab(index)
			m.browser.focusFile = focusFile
			return true
		}
	}
	return false
}

func (m *AppModel) selectBrowserTab(index int) {
	if index < 0 || index >= len(m.tabs) {
		return
	}
	m.folder.pane = nil
	m.search.preview++
	m.browsing.request++
	m.browser.step, m.browser.stepPath = 0, m.tabs[index].path
	m.browser.openPath, m.browser.focusFile = m.tabs[index].path, true
}

func (m *AppModel) toggleBrowserPin(path string) tea.Cmd {
	i := m.browserTabIndex(path)
	if i < 0 || !m.tabs[i].pinned {
		return m.pinBrowserFiles([]string{path})
	}
	return m.unpinBrowserFiles([]string{path})
}

func (m *AppModel) unpinBrowserFiles(paths []string) tea.Cmd {
	remove := make(map[string]bool, len(paths))
	for _, path := range paths {
		remove[path] = true
	}
	// The active file becomes the preview if its pin is removed.
	active := m.tab().path
	var retired []FileTab
	for i := range m.tabs {
		if remove[m.tabs[i].path] && m.treeTabHasDiscussion(m.tabs[i]) {
			m.tabs[i].pinned = false
		}
	}
	m.tabs = slices.DeleteFunc(m.tabs, func(tab FileTab) bool {
		replacePreview := remove[active] && !tab.pinned
		if tab.path == active || m.treeTabHasDiscussion(tab) || !(remove[tab.path] || replacePreview) {
			return false
		}
		retired = append(retired, tab)
		return true
	})
	m.activeTab = m.browserTabIndex(active)
	if remove[active] {
		m.tab().pinned = false
	}
	if m.treeReview() {
		m.persist()
	}
	m.syncBrowserTree()
	return m.releaseRetiredMarkdownImages(retired)
}

func (m *AppModel) projectResultsPinned() bool {
	paths := m.projectPinnablePaths()
	if len(paths) == 0 || len(paths) > len(m.tabs) {
		return false
	}
	indices := m.browserTabIndices()
	for _, path := range paths {
		if i, ok := indices[path]; !ok || !m.tabs[i].pinned {
			return false
		}
	}
	return true
}

func (m *AppModel) toggleProjectPins() tea.Cmd {
	paths := m.projectPinnablePaths()
	if m.browser == nil {
		pin := !m.projectResultsPinned()
		for _, path := range paths {
			m.tabs[m.browserTabIndex(path)].pinned = pin
		}
		m.renderFileTree()
		return nil
	}
	if m.projectResultsPinned() {
		return m.unpinBrowserFiles(paths)
	}
	return m.pinBrowserFiles(paths)
}

func (m *AppModel) projectPinnablePaths() []string {
	if m.browser != nil {
		return m.search.paths
	}
	indices := m.browserTabIndices()
	var paths []string
	for _, path := range m.search.paths {
		if i, ok := indices[path]; ok && m.tabs[i].searchFile {
			paths = append(paths, path)
		}
	}
	return paths
}

func (m *AppModel) canPinReviewSearchFile(path string) bool {
	i := m.browserTabIndex(path)
	return i >= 0 && m.tabs[i].searchFile
}

func (m *AppModel) focusedReviewSearchFile() bool {
	if m.focused == commentPane && m.sidebarView == filesView && !m.outline.focused {
		tree := &m.fileTree
		return tree.cursor < len(tree.rows) && m.canPinReviewSearchFile(tree.rows[tree.cursor].path)
	}
	return m.focused == contentPane && len(m.tabs) > 0 && m.tab().searchFile
}

func (m *AppModel) toggleProjectFilePin(path string) tea.Cmd {
	if m.browser != nil {
		return m.toggleBrowserPin(path)
	}
	i := m.browserTabIndex(path)
	if i < 0 || !m.tabs[i].searchFile {
		return nil
	}
	m.tabs[i].pinned = !m.tabs[i].pinned
	if !m.tabs[i].pinned && (m.search == nil || !m.search.reviewOpen) {
		return m.syncReviewSearchFiles(nil)
	}
	m.renderFileTree()
	return nil
}

func (m *AppModel) pinBrowserFiles(paths []string) tea.Cmd {
	if len(paths) == 0 {
		return nil
	}
	if len(m.tabs) == 0 {
		return m.loadViewLink(viewLinkLoadedMsg{
			path: paths[0], fromBrowser: true, keepTreeFocus: true, pinPaths: paths,
		})
	}
	indices := m.browserTabIndices()
	for _, path := range paths {
		i, ok := indices[path]
		if !ok {
			// Load inactive pins only when opened, even for large result sets.
			i = len(m.tabs)
			indices[path] = i
			m.tabs = append(m.tabs, m.newViewTab(path, nil))
		}
		m.tabs[i].pinned = true
	}
	if m.treeReview() {
		m.persist()
	}
	m.syncBrowserTree()
	return nil
}

func (m AppModel) treeTabHasDiscussion(tab FileTab) bool {
	return m.treeReview() && tab.state != nil && len(tab.state.Comments) != 0
}
