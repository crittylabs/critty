package tui

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const fileBrowserPageSize = 128

type fileBrowser struct {
	root        *treeNode
	directories map[string]*browserDirectory
	activePath  string
	reveal      string
	openPath    string
	focusFile   bool
}

type browserDirectory struct {
	node    *treeNode
	entries []os.DirEntry
	next    int
	pinned  *treeNode
	loading bool
	loaded  bool
}

type browserDirectoryLoaded struct {
	path    string
	entries []os.DirEntry
	err     error
}

// NewFileBrowser opens a file or directory in its nearest project tree.
func NewFileBrowser(path, root string, directory bool, cfg AppConfig) AppModel {
	cfg.ReadOnly = true
	m := NewApp(path, cfg)
	start := path
	if directory {
		m.filePath = ""
		m.tabs = nil
		m.focused = commentPane
	} else {
		start = filepath.Dir(path)
		m.tab().viewDocument = true
		m.browsing.watchPath = path
	}
	browser := &fileBrowser{directories: make(map[string]*browserDirectory), reveal: path}
	if directory {
		browser.root = browser.addDirectory(path, nil)
	} else {
		browser.root = browser.addDirectory(start, browserNode(path, false))
	}
	for dir := start; dir != root; {
		dir = filepath.Dir(dir)
		browser.root = browser.addDirectory(dir, browser.root)
	}
	m.browser = browser
	return m
}

// FindFileBrowserRoot returns the starting tree root and whether it has a Git marker.
func FindFileBrowserRoot(path string, directory bool) (string, bool) {
	if !directory {
		path = filepath.Dir(path)
	}
	home, _ := os.UserHomeDir()
	return fileBrowserRoot(path, home)
}

func fileBrowserRoot(start, home string) (string, bool) {
	if home != "" {
		home = filepath.Clean(home)
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(filepath.Join(dir, ".git")); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			return dir, true
		}
		if info, err := os.Stat(filepath.Join(dir, ".obsidian")); err == nil && info.IsDir() {
			return dir, false
		}
		if dir == home || filepath.Dir(dir) == dir {
			return dir, false
		}
	}
}

func browserNode(path string, directory bool) *treeNode {
	return &treeNode{name: browserLabel(filepath.Base(path)), path: path, isDir: directory, tabIndex: -1}
}

func (browser *fileBrowser) addDirectory(path string, pinned *treeNode) *treeNode {
	node := browserNode(path, true)
	if pinned != nil {
		node.children = []*treeNode{pinned}
	}
	browser.directories[path] = &browserDirectory{node: node, pinned: pinned}
	return node
}

func (m *AppModel) syncBrowserTree() {
	browser, tree := m.browser, &m.fileTree
	root := browser.root
	tree.root = &treeNode{isDir: true, children: []*treeNode{root}}
	if parent := filepath.Dir(root.path); parent != root.path {
		tree.root.children = []*treeNode{{name: "..", path: parent, up: true, tabIndex: -1}, root}
	}
	oldCursor, offset := tree.cursor, tree.viewport.YOffset()
	cursorVisible := oldCursor >= offset && oldCursor < offset+tree.viewport.Height()
	var selected treeRow
	if tree.cursor < len(tree.rows) {
		selected = tree.rows[tree.cursor]
	}
	path := ""
	if len(m.tabs) > 0 {
		path = m.sourcePath(m.tab().path)
	}
	follow := path != browser.activePath
	browser.activePath = path
	if follow && path != root.path && within(root.path, path) {
		for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
			delete(tree.collapsed, parent)
			if parent == root.path {
				break
			}
		}
	}
	reveal := browser.reveal
	if reveal == "" && follow {
		reveal = path
	}
	tree.rows = visibleTreeRows(tree.root, tree.collapsed)
	for i := range tree.rows {
		row := &tree.rows[i]
		if !row.isDir && !row.more && !row.up && row.path == path {
			row.tabIndex = m.activeTab
		}
		if row.path == selected.path && row.more == selected.more && row.up == selected.up {
			tree.cursor = i
		}
	}
	if i := slices.IndexFunc(tree.rows, func(row treeRow) bool {
		return !row.more && !row.up && row.path == reveal
	}); i >= 0 {
		tree.cursor = i
		if tree.viewport.Height() > 0 {
			browser.reveal = ""
		}
	}
	tree.cursor = min(tree.cursor, max(0, len(tree.rows)-1))
	m.renderFileTree()
	if reveal != "" || cursorVisible && tree.cursor != oldCursor {
		m.scrollToTreeCursor()
	}
}

func (m *AppModel) prepareFileBrowser() tea.Cmd {
	browser, tree := m.browser, &m.fileTree
	if browser == nil {
		return nil
	}
	if path := browser.openPath; path != "" {
		browser.openPath = ""
		if len(m.tabs) > 0 && m.sourcePath(m.tab().path) == path {
			if browser.focusFile {
				m.focused = contentPane
				m.updateCommentSidebar()
				m.rebuildContent()
			}
			return nil
		}
		return m.loadViewLink(viewLinkLoadedMsg{
			path: path, fromBrowser: true, keepTreeFocus: !browser.focusFile,
		})
	}
	if !m.sidebarVisible() || m.sidebarView != filesView || m.isearch.active {
		return nil
	}
	first, last := tree.viewport.YOffset(), tree.viewport.YOffset()+tree.viewport.Height()
	for i := first; i < min(last, len(tree.rows)); i++ {
		row := tree.rows[i]
		if row.more {
			m.appendBrowserPage(row.path, i)
			break
		}
		if !row.isDir || row.collapsed {
			continue
		}
		dir := browser.directories[row.path]
		if dir != nil && !dir.loading && !dir.loaded {
			dir.loading = true
			return func() tea.Msg {
				entries, err := os.ReadDir(row.path)
				slices.SortStableFunc(entries, func(a, b os.DirEntry) int {
					switch {
					case a.IsDir() && !b.IsDir():
						return -1
					case b.IsDir() && !a.IsDir():
						return 1
					default:
						return cmp.Compare(a.Name(), b.Name())
					}
				})
				return browserDirectoryLoaded{path: row.path, entries: entries, err: err}
			}
		}
	}
	return nil
}

func (m *AppModel) finishBrowserDirectory(msg browserDirectoryLoaded) tea.Cmd {
	dir := m.browser.directories[msg.path]
	if dir == nil || !dir.loading {
		return nil
	}
	dir.loading, dir.loaded = false, true
	if msg.err != nil {
		return m.reportLocationError("Cannot list directory: " + browserLabel(msg.err.Error()))
	}
	dir.entries = msg.entries
	m.appendBrowserPage(msg.path, -1)
	return nil
}

func (m *AppModel) appendBrowserPage(path string, moreRow int) {
	browser, tree := m.browser, &m.fileTree
	dir := browser.directories[path]
	end := min(dir.next+fileBrowserPageSize, len(dir.entries))
	pinned := dir.pinned
	if pinned != nil {
		dir.node.children = dir.node.children[:len(dir.node.children)-1]
	}
	var firstAdded string
	for _, entry := range dir.entries[dir.next:end] {
		path := filepath.Join(path, entry.Name())
		if pinned != nil && path == pinned.path {
			dir.node.children = append(dir.node.children, pinned)
			dir.pinned, pinned = nil, nil
			continue
		}
		if firstAdded == "" {
			firstAdded = path
		}
		if entry.IsDir() {
			dir.node.children = append(dir.node.children, browser.addDirectory(path, nil))
			tree.collapsed[path] = true
		} else {
			dir.node.children = append(dir.node.children, browserNode(path, false))
		}
	}
	if pinned != nil {
		dir.node.children = append(dir.node.children, pinned)
	}
	dir.next = end
	dir.node.more = end < len(dir.entries)
	if !dir.node.more {
		dir.entries, dir.next = nil, 0
	}
	if tree.cursor == moreRow && firstAdded != "" {
		browser.reveal = firstAdded
	}
	m.syncBrowserTree()
}

func browserLabel(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, name)
}

func (m *AppModel) openBrowserRow(row treeRow, focusFile bool) {
	if row.up {
		browser := m.browser
		browser.reveal = browser.root.path
		browser.root = browser.addDirectory(row.path, browser.root)
		delete(m.fileTree.collapsed, row.path)
		m.syncBrowserTree()
		return
	}
	if row.more {
		m.appendBrowserPage(row.path, m.fileTree.cursor)
		return
	}
	m.browser.openPath, m.browser.focusFile = row.path, focusFile
}

func (m AppModel) emptyBrowserHeader() string {
	path := m.paths.render(browserLabel(m.browser.root.path), headerPathStyle, false, true)
	prefix := m.headerBreadcrumb()
	if prefix == "" || ansi.StringWidth(prefix)+4 > m.width {
		prefix = " "
	}
	title := prefix + truncateLeftToWidth(path, max(0, m.width-ansi.StringWidth(prefix)))
	padding := strings.Repeat(" ", max(0, m.width-ansi.StringWidth(title)))
	return m.renderReviewBar() + "\n" + inlineBackground(headerPathStyle, title+padding)
}

func (m AppModel) renderEmptyBrowser() (string, renderedScreenLayout) {
	title := m.emptyBrowserHeader()
	width := m.contentPaneWidth()
	body := lipgloss.NewStyle().Width(max(0, width-2)).Height(m.contentViewport.Height()).
		Render("")
	pane := renderPane(m.renderTabBar(), body, lipgloss.RoundedBorder(), m.filePaneBorderStyle())
	if m.sidebarVisible() {
		pane = lipgloss.JoinHorizontal(lipgloss.Top, pane, m.renderSidebarPane())
	}
	screen := lipgloss.JoinVertical(lipgloss.Left, title, pane)
	footerTop := lipgloss.Height(screen)
	screen = lipgloss.JoinVertical(lipgloss.Left, screen, m.renderFooter())
	var layout renderedScreenLayout
	m.layoutISearch(footerTop, &layout)
	if m.modal != noModal {
		screen, layout.modalRegions = m.renderWithModalLayout(screen, footerTop)
	}
	return screen, layout
}

func (m *AppModel) handleEmptyBrowserMouse(mouse tea.Mouse) tea.Cmd {
	left, top, right, bottom := m.commentBounds()
	if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
		return nil
	}
	switch mouse.Button {
	case tea.MouseWheelUp:
		m.scrollFilesSidebar(mouse.Y-top, -3)
	case tea.MouseWheelDown:
		m.scrollFilesSidebar(mouse.Y-top, 3)
	case tea.MouseLeft:
		return m.handleFilesSidebarClick(mouse.X-left-paneHorizontalPadding, mouse.Y-top)
	}
	return nil
}

func (m *AppModel) reportBrowserFileError(path string, err error) tea.Cmd {
	return m.reportLocationError(browserLabel(fmt.Sprintf("Cannot open %s: %v", filepath.Base(path), err)))
}
