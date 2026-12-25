package tui

import (
	"path/filepath"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
)

// sidebarView selects what the sidebar pane shows, in tab order.  The file
// tree is the default.
type sidebarView int

const (
	filesView sidebarView = iota
	commentsView
	storyView
	projectSearchView
)

const attachmentHistoryPath = "\x00attachment-history"

// treeIndent is the number of columns each nesting level adds.
const treeIndent = 1

// treeRow is a visible row of the file tree.
type treeRow struct {
	name      string
	path      string // slash-separated path of the entry
	depth     int
	isDir     bool
	collapsed bool
	more      bool
	up        bool
	untracked bool
	symlink   bool
	tabIndex  int // index into AppModel.tabs for files
}

// fileTree is the sidebar's file tree state.
type fileTree struct {
	root       *treeNode
	rows       []treeRow
	lines      []string
	cursor     int
	hscroll    int    // columns the scrolled row is shifted to the right
	scrollPath string // path of the row with a horizontal offset
	hoverPath  string
	collapsed  map[string]bool // directory path -> folded
	syncedTab  int             // tab the cursor last followed; -1 before the first sync
	viewport   viewport.Model
}

func newFileTree() fileTree {
	return fileTree{collapsed: map[string]bool{attachmentHistoryPath: true}, syncedTab: -1, viewport: viewport.New()}
}

type treeNode struct {
	name     string
	path     string
	isDir    bool
	tabIndex int
	more     bool
	up       bool
	symlink  bool
	children []*treeNode
}

// buildFileTree arranges tab paths into a directory tree.  Children are
// sorted with directories first, then by name.
func buildFileTree(paths []string) *treeNode {
	root := &treeNode{isDir: true}
	for i, p := range paths {
		parent := root
		parts := strings.Split(strings.Trim(filepath.ToSlash(p), "/"), "/")
		for j, part := range parts {
			if part == "" {
				continue
			}
			if j == len(parts)-1 {
				parent.children = append(parent.children, &treeNode{name: part, path: strings.Join(parts[:j+1], "/"), tabIndex: i})
				break
			}
			var dir *treeNode
			for _, child := range parent.children {
				if child.isDir && child.name == part {
					dir = child
					break
				}
			}
			if dir == nil {
				dir = &treeNode{name: part, path: strings.Join(parts[:j+1], "/"), isDir: true}
				parent.children = append(parent.children, dir)
			}
			parent = dir
		}
	}
	sortTree(root)
	return root
}

func sortTree(node *treeNode) {
	sort.SliceStable(node.children, func(i, j int) bool {
		a, b := node.children[i], node.children[j]
		if a.isDir != b.isDir {
			return a.isDir
		}
		return a.name < b.name
	})
	for _, child := range node.children {
		if child.isDir {
			sortTree(child)
		}
	}
}

// visibleTreeRows flattens the tree, skipping the children of folded
// directories.
func visibleTreeRows(root *treeNode, collapsed map[string]bool) []treeRow {
	var rows []treeRow
	var walk func(node *treeNode, depth int)
	walk = func(node *treeNode, depth int) {
		for _, child := range node.children {
			row := treeRow{name: child.name, path: child.path, depth: depth, isDir: child.isDir, up: child.up, tabIndex: child.tabIndex, symlink: child.symlink}
			if child.isDir {
				row.collapsed = collapsed[child.path]
			}
			rows = append(rows, row)
			if child.isDir && !row.collapsed {
				walk(child, depth+1)
			}
		}
		if node.more {
			rows = append(rows, treeRow{name: "…", path: node.path, depth: depth, more: true, tabIndex: -1})
		}
	}
	walk(root, 0)
	return rows
}

func unfoldTreeTab(node *treeNode, tabIndex int, collapsed map[string]bool) bool {
	if !node.isDir {
		return node.tabIndex == tabIndex
	}
	for _, child := range node.children {
		if unfoldTreeTab(child, tabIndex, collapsed) {
			delete(collapsed, node.path)
			return true
		}
	}
	return false
}

// reviewFileTree keeps attachment order separate from directory-first paths.
func (m *AppModel) reviewFileTree() *treeNode {
	var paths []string
	var indices []int
	var overall *treeNode
	attachments := &treeNode{name: "attachments", path: "\x00attachments", isDir: true}
	history := &treeNode{name: "attachment history (read-only)", path: attachmentHistoryPath, isDir: true}
	for i, t := range m.tabs {
		if t.path == overallCommentsPath {
			overall = &treeNode{name: t.displayPath(), path: t.path, tabIndex: i}
		} else if t.attachment != nil {
			name := t.attachment.Name
			if t.attachment.Removed {
				history.children = append(history.children, &treeNode{name: name, path: t.path, tabIndex: i})
				continue
			}
			attachments.children = append(attachments.children, &treeNode{name: name, path: t.path, tabIndex: i})
		} else {
			paths = append(paths, m.paths.treePath(t.path))
			indices = append(indices, i)
		}
	}
	root := buildFileTree(paths)
	var remap func(*treeNode)
	remap = func(node *treeNode) {
		if !node.isDir {
			node.tabIndex = indices[node.tabIndex]
			node.path = m.tabs[node.tabIndex].path
		}
		for _, child := range node.children {
			remap(child)
		}
	}
	remap(root)
	root.name = m.project
	if root.name == "" {
		root.name = "Files"
	}
	forest := &treeNode{isDir: true, path: "\x00root"}
	if overall != nil {
		forest.children = append(forest.children, overall)
	}
	if len(attachments.children) > 0 {
		forest.children = append(forest.children, attachments)
	}
	if len(paths) > 0 {
		forest.children = append(forest.children, root)
	}
	if len(history.children) > 0 {
		forest.children = append(forest.children, history)
	}
	return forest
}

func (m *AppModel) orderTabsByTree() {
	rows := visibleTreeRows(m.reviewFileTree(), nil)
	tabs := make([]FileTab, 0, len(m.tabs))
	for _, row := range rows {
		if !row.isDir {
			tabs = append(tabs, m.tabs[row.tabIndex])
		}
	}
	m.tabs = tabs
}

// syncFileTree rebuilds the visible rows and, when the active tab changed
// elsewhere, moves the cursor to it, unfolding its directories.
func (m *AppModel) syncFileTree() {
	tree := &m.fileTree
	if m.browser != nil {
		m.syncBrowserTree()
		return
	}
	if len(m.tabs) == 0 {
		tree.rows = nil
		tree.lines = nil
		tree.viewport.SetContent("")
		return
	}
	tree.root = m.reviewFileTree()
	if tree.syncedTab != m.activeTab {
		unfoldTreeTab(tree.root, m.activeTab, tree.collapsed)
	}
	tree.rows = visibleTreeRows(tree.root, tree.collapsed)
	if tree.syncedTab != m.activeTab {
		for i, row := range tree.rows {
			if !row.isDir && row.tabIndex == m.activeTab {
				tree.cursor = i
				tree.hscroll = 0
				break
			}
		}
		tree.syncedTab = m.activeTab
	}
	tree.cursor = max(0, min(tree.cursor, len(tree.rows)-1))
	m.renderFileTree()
	m.scrollToTreeCursor()
}

// treeRowText renders the horizontally scrollable part of row i.
func (m *AppModel) treeRowText(i int) string {
	return m.treeEntryText(m.fileTree.rows[i])
}

func (m *AppModel) treeDirIcon(collapsed bool, style lipgloss.Style) string {
	if m.icons != icons.Nerd {
		return style.Render(disclosureGlyph(collapsed))
	}
	kind := icons.FolderOpen
	if collapsed {
		kind = icons.FolderClosed
	}
	return m.renderFileTypeIcon(kind, style)
}

func (m *AppModel) treeEntryText(row treeRow) string {
	if row.more {
		return lipgloss.NewStyle().Foreground(textSecondary).Render(row.name)
	}
	if row.up {
		return lipgloss.NewStyle().Foreground(disclosureStyle.GetForeground()).Render(row.name)
	}
	var icon string
	label := row.name
	style := lipgloss.NewStyle().Foreground(textSecondary)
	if row.isDir {
		if !strings.HasSuffix(label, "/") {
			label += "/"
		}
		style = style.Foreground(disclosureStyle.GetForeground())
		if row.path == "\x00attachments" {
			style = style.Foreground(lipgloss.Magenta)
		}
	} else if row.tabIndex >= 0 && m.tabs[row.tabIndex].attachment != nil {
		style = style.Foreground(warning)
	}
	if !row.isDir && row.tabIndex == m.activeTab {
		style = style.Bold(true).Foreground(textPrimary)
		if m.tabs[row.tabIndex].attachment != nil {
			style = style.Foreground(activeAttachmentColor)
		}
	}
	if row.isDir {
		icon = m.treeDirIcon(row.collapsed, style)
	} else if m.icons == icons.Nerd {
		if row.tabIndex >= 0 {
			tab := &m.tabs[row.tabIndex]
			icon = m.renderFileTypeIcon(fileIcon(tab.displayPath(), tab.isBinary), style)
		} else {
			icon = m.renderFileTypeIcon(fileIcon(row.name, false), style)
		}
	}
	if row.untracked {
		style = style.Foreground(lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#5D6671"), lipgloss.Color("#A0A7B0")))
	}
	ignored := !row.isDir && m.ignoredFilePath(row.path)
	if ignored {
		style = style.Foreground(ignoredFileColor())
	}
	symlink := !row.isDir && row.symlink
	if !row.isDir && row.tabIndex >= 0 && (m.tabs[row.tabIndex].doc != nil || m.browser == nil) {
		symlink = m.tabs[row.tabIndex].hasSymlink()
	}
	if symlink {
		style = style.Foreground(symlinkColor(ignored))
		icon = m.symlinkIcon(ignored)
	}
	text := icon + style.Render(label)
	if row.isDir && row.path == "" {
		text += m.branchLabel(lipgloss.NewStyle().Foreground(textSecondary))
	}
	if !row.isDir && row.tabIndex >= 0 {
		if counts := m.tabs[row.tabIndex].changeSummary(m.width > 0 && m.width < 100, m.icons); counts != "" {
			text += " " + counts
		}
		if m.tabs[row.tabIndex].unread {
			text += " " + unreadDotStyle.Render("●")
		}
		if m.isViewed(row.path) {
			foreground := viewedForeground()
			if symlink {
				foreground = symlinkColor(ignored)
			}
			text = lipgloss.NewStyle().Foreground(foreground).Render(ansi.Strip(text))
		}
	}
	return text
}

func (m *AppModel) treeRowPrefix(i int) string {
	row := m.fileTree.rows[i]
	indent := row.depth * treeIndent
	if !row.isDir && row.tabIndex >= 0 && m.browser == nil && m.session != nil && !m.readOnly {
		indent = max(2, indent)
		if m.canMarkViewed(&m.tabs[row.tabIndex]) && (i == m.fileTree.cursor || row.path == m.fileTree.hoverPath || m.isViewed(row.path)) {
			checked := lipgloss.LightDark(terminalIsDark)(viewedColor(), lipgloss.Color("#78AFFF"))
			mark := m.viewedMark(row.path, checked)
			return mark + strings.Repeat(" ", max(0, indent-ansi.StringWidth(mark)))
		}
	}
	return strings.Repeat(" ", indent)
}

func (m *AppModel) updateFileTreeHover(mouse tea.Mouse) {
	var path string
	if m.modal == noModal && m.sidebarView == filesView && !m.singleFileView() {
		left, top, right, _ := m.commentBounds()
		row := mouse.Y - top
		tree := &m.fileTree
		if mouse.X >= left && mouse.X < right && row >= 0 && row < tree.viewport.Height() {
			if index := row + tree.viewport.YOffset(); index < len(tree.rows) {
				entry := tree.rows[index]
				if m.browser != nil && entry.browserFile() || !entry.isDir && entry.tabIndex >= 0 && m.canMarkViewed(&m.tabs[entry.tabIndex]) {
					path = entry.path
				}
			}
		}
	}
	m.setFileTreeHover(path)
}

func (m *AppModel) setFileTreeHover(path string) {
	if m.fileTree.hoverPath == path {
		return
	}
	m.fileTree.hoverPath = path
	m.renderFileTree()
}

// treeRowLayout gives the fixed edges priority over the scrollable filename.
func (m *AppModel) treeRowLayout(i int, indicators []fileIndicators) (prefix string, textWidth int, gutter string) {
	row := m.fileTree.rows[i]
	width := m.fileTree.viewport.Width()
	// Keep the last cell empty on rows without a marker.
	room := max(0, width-1)
	if !row.isDir && row.tabIndex >= 0 {
		gutter = indicators[row.tabIndex].fit(width)
		room = max(0, room-ansi.StringWidth(gutter))
	}
	if (m.browser != nil || row.tabIndex >= 0 && m.tabs[row.tabIndex].searchFile) && row.browserFile() && gutter == "" && width >= 2 &&
		(row.path == m.fileTree.hoverPath || i == m.fileTree.cursor && m.focused == commentPane) {
		gutter = m.pinMark(false, terminalIsDark)
		room = max(0, width-2)
	}
	prefix = ansi.Truncate(m.treeRowPrefix(i), room, "")
	return prefix, room - ansi.StringWidth(prefix), gutter
}

// renderFileTree draws the visible rows into the tree viewport.
func (m *AppModel) renderFileTree() {
	tree := &m.fileTree
	tree.lines = make([]string, len(tree.rows))
	indicators := m.tabIndicators()
	for i := range tree.rows {
		tree.lines[i] = m.renderFileTreeRow(i, indicators)
	}
	tree.viewport.SetContent(strings.Join(tree.lines, "\n"))
}

func (m *AppModel) refreshFileTreeRow(path string) {
	tree := &m.fileTree
	for i, row := range tree.rows {
		if row.isDir || row.tabIndex < 0 || m.tabs[row.tabIndex].path != path {
			continue
		}
		line := m.renderFileTreeRow(i, m.tabIndicators())
		if tree.lines[i] != line {
			tree.lines[i] = line
			tree.viewport.SetContent(strings.Join(tree.lines, "\n"))
		}
		return
	}
}

func (m *AppModel) renderFileTreeRow(i int, indicators []fileIndicators) string {
	tree := &m.fileTree
	row := tree.rows[i]
	focused := m.focused == commentPane && !m.outline.focused
	prefix, width, gutter := m.treeRowLayout(i, indicators)
	text := m.treeRowText(i)
	text = m.isearch.sidebarHighlight(searchFileTree, i, text, width)
	if !(m.isearch.active && m.isearch.target == searchFileTree) && row.path == tree.scrollPath && tree.hscroll > 0 {
		text = scrollTreeLabel(text, width, &tree.hscroll)
	}
	line := prefix + ansi.Truncate(text, width, "…")
	if gutter != "" {
		gap := tree.viewport.Width() - ansi.StringWidth(line) - ansi.StringWidth(gutter)
		line += strings.Repeat(" ", max(0, gap)) + gutter
	}
	active := focused && i == tree.cursor || !focused && !row.isDir && row.tabIndex == m.activeTab
	if m.folder.pane != nil {
		active = i == tree.cursor
	}
	viewed := !row.isDir && m.isViewed(row.path)
	if active || viewed {
		background := buttonBackground
		if viewed {
			background = viewedBackground(active)
		}
		padding := strings.Repeat(" ", max(0, tree.viewport.Width()-ansi.StringWidth(line)))
		// Reversing equal colors keeps the fill while preventing
		// background-color erase optimizations from dropping the padding.
		line += lipgloss.NewStyle().Foreground(background).Background(background).Reverse(true).Render(padding)
		line = inlineBackground(lipgloss.NewStyle().Background(background), line)
	}
	return line
}

// Keep the row prefix and gutter fixed while revealing the rest of the label.
func scrollTreeLabel(text string, width int, offset *int) string {
	textWidth := lipgloss.Width(text)
	*offset = min(*offset, max(0, textWidth-width))
	if *offset == 0 || width <= 0 {
		return text
	}
	start := *offset + 1
	return "…" + (horizontalViewport{offset: start, width: textWidth - start}).render(text)
}

// scrollTreeRow scrolls one row horizontally by delta columns and
// reports whether the view moved.
func (m *AppModel) scrollTreeRow(i, delta int) bool {
	tree := &m.fileTree
	path := tree.rows[i].path
	offset := 0
	if path == tree.scrollPath {
		offset = tree.hscroll
	}
	_, width, _ := m.treeRowLayout(i, m.tabIndicators())
	limit := max(0, ansi.StringWidth(m.treeRowText(i))-width)
	next := max(0, min(offset+delta, limit))
	if next == offset {
		return false
	}
	tree.scrollPath = path
	tree.hscroll = next
	m.renderFileTree()
	return true
}

func (m *AppModel) scrollToTreeCursor() {
	tree := &m.fileTree
	height, offset := tree.viewport.Height(), tree.viewport.YOffset()
	if height <= 0 {
		return
	}
	if tree.cursor < offset {
		tree.viewport.SetYOffset(tree.cursor)
	} else if tree.cursor >= offset+height {
		tree.viewport.SetYOffset(tree.cursor - height + 1)
	}
}

// setTreeCursor moves the cursor to row i.  Landing on a file opens its tab.
func (m *AppModel) setTreeCursor(i int) {
	tree := &m.fileTree
	if len(tree.rows) == 0 {
		return
	}
	if next := max(0, min(i, len(tree.rows)-1)); next != tree.cursor {
		tree.cursor = next
		tree.hscroll = 0
	}
	row := tree.rows[tree.cursor]
	if m.browser != nil {
		m.renderFileTree()
		m.scrollToTreeCursor()
		return
	}
	if !row.isDir && row.tabIndex != m.activeTab {
		tree.syncedTab = row.tabIndex
		m.selectTab(row.tabIndex)
		return
	}
	m.updateCommentSidebar()
}

// toggleTreeDir folds or unfolds the directory at row i.
func (m *AppModel) toggleTreeDir(i int) {
	tree := &m.fileTree
	if i < 0 || i >= len(tree.rows) || !tree.rows[i].isDir {
		return
	}
	m.toggleTreeFold(tree.rows[i])
	tree.cursor = i
	m.updateCommentSidebar()
}

func (m *AppModel) toggleTreeFold(row treeRow) {
	tree := &m.fileTree
	for node := findTreeDir(tree.root, row.path); node != nil; {
		if row.collapsed {
			delete(tree.collapsed, node.path)
		} else {
			tree.collapsed[node.path] = true
		}
		if m.browser != nil || len(node.children) != 1 || !node.children[0].isDir {
			break
		}
		node = node.children[0]
	}
}

func findTreeDir(node *treeNode, path string) *treeNode {
	if !node.isDir {
		return nil
	}
	if node.path == path {
		return node
	}
	for _, child := range node.children {
		if found := findTreeDir(child, path); found != nil {
			return found
		}
	}
	return nil
}

func (tree *fileTree) setSubtreeCollapsed(node *treeNode, collapsed bool) {
	if !node.isDir {
		return
	}
	if collapsed {
		tree.collapsed[node.path] = true
	} else {
		delete(tree.collapsed, node.path)
	}
	for _, child := range node.children {
		tree.setSubtreeCollapsed(child, collapsed)
	}
}

func (tree *fileTree) expandTreeLevels(node *treeNode, levels int) {
	if levels == 0 || !node.isDir {
		return
	}
	delete(tree.collapsed, node.path)
	for _, child := range node.children {
		tree.expandTreeLevels(child, levels-1)
	}
}

// collapseSiblingBranches folds siblings of the selected row and its ancestors.
func (tree *fileTree) collapseSiblingBranches(node *treeNode, selected treeRow) bool {
	if node.path == selected.path && node.isDir == selected.isDir && node.tabIndex == selected.tabIndex {
		return true
	}
	for _, child := range node.children {
		if tree.collapseSiblingBranches(child, selected) {
			for _, sibling := range node.children {
				if sibling != child {
					tree.setSubtreeCollapsed(sibling, true)
				}
			}
			return true
		}
	}
	return false
}

func (tree *fileTree) rebuildRows(selected treeRow) {
	tree.rows = visibleTreeRows(tree.root, tree.collapsed)
	for i, row := range tree.rows {
		if row.path == selected.path && row.isDir == selected.isDir && row.tabIndex == selected.tabIndex {
			tree.cursor = i
			break
		}
	}
}

func (m *AppModel) refreshTreeRows(selected treeRow) {
	if m.browser != nil {
		m.syncBrowserTree()
		for i, row := range m.fileTree.rows {
			if row.path == selected.path && row.more == selected.more && row.up == selected.up {
				m.fileTree.cursor = i
				break
			}
		}
	} else {
		m.fileTree.rebuildRows(selected)
	}
	m.renderFileTree()
	m.scrollToTreeCursor()
}

func (m *AppModel) descendTreeLevel(row treeRow) {
	tree := &m.fileTree
	for _, child := range tree.root.children {
		tree.expandTreeLevels(child, row.depth+1)
	}
	if !row.isDir || m.browser != nil {
		m.refreshTreeRows(row)
		if row.isDir {
			m.setTreeCursor(tree.cursor + 1)
		}
		return
	}
	tree.rebuildRows(row)
	m.setTreeCursor(tree.cursor + 1)
}

func (m *AppModel) limitTreeLevel(cursor int) {
	tree := &m.fileTree
	row := tree.rows[cursor]
	for i, other := range tree.rows {
		if i != cursor && other.isDir && other.depth == row.depth {
			tree.collapsed[other.path] = true
		}
	}
	if cursor != tree.cursor {
		tree.hscroll = 0
	}
	m.refreshTreeRows(row)
}

// treeParentRow returns the row of the directory containing row i.
func (m *AppModel) treeParentRow(i int) (int, bool) {
	rows := m.fileTree.rows
	for j := i - 1; j >= 0; j-- {
		if rows[j].depth < rows[i].depth {
			return j, true
		}
	}
	return 0, false
}

// sidebarStep uses the same half-screen stride for both sets of paging keys.
func sidebarStep(msg tea.KeyPressMsg, count int, height func() int) (int, bool) {
	switch {
	case key.Matches(msg, keys.Down):
		return 1, true
	case key.Matches(msg, keys.Up):
		return -1, true
	case key.Matches(msg, keys.HalfPageDown, keys.PageDown):
		return max(1, height()/2), true
	case key.Matches(msg, keys.HalfPageUp, keys.PageUp):
		return -max(1, height()/2), true
	case key.Matches(msg, keys.Top):
		return -count, true
	case key.Matches(msg, keys.Bottom):
		return count, true
	}
	return 0, false
}

// handleFileTreeKey handles navigation while the file tree is focused.  It
// reports whether the key was consumed.
func (m *AppModel) handleFileTreeKey(msg tea.KeyPressMsg) bool {
	tree := &m.fileTree
	if len(tree.rows) == 0 {
		return false
	}
	row := tree.rows[tree.cursor]
	switch {
	case key.Matches(msg, keys.TreeParent):
		if parent, ok := m.treeParentRow(tree.cursor); ok {
			m.setTreeCursor(parent)
		} else if row.isDir && row.depth == 0 && tree.rows[0].up {
			m.setTreeCursor(0)
		}
	case key.Matches(msg, keys.TreeLeft):
		if row.isDir && !row.collapsed {
			tree.collapsed[row.path] = true
			m.refreshTreeRows(row)
		} else if parent, ok := m.treeParentRow(tree.cursor); ok {
			m.setTreeCursor(parent)
		}
	case key.Matches(msg, keys.TreeRight):
		if row.isDir && row.collapsed {
			delete(tree.collapsed, row.path)
			m.refreshTreeRows(row)
		} else if row.isDir {
			m.setTreeCursor(tree.cursor + 1)
		}
	case key.Matches(msg, keys.TreeExpandAll):
		for _, child := range tree.root.children {
			tree.setSubtreeCollapsed(child, false)
		}
		m.refreshTreeRows(row)
	case key.Matches(msg, keys.TreeExpandBranch, keys.TreeCollapseBranch):
		if row.isDir {
			tree.setSubtreeCollapsed(findTreeDir(tree.root, row.path), key.Matches(msg, keys.TreeCollapseBranch))
			if row.path == "" {
				delete(tree.collapsed, row.path) // Keep the project root open for a recursive fold.
			}
			m.refreshTreeRows(row)
		}
	case key.Matches(msg, keys.TreeCollapseSiblings):
		tree.collapseSiblingBranches(tree.root, row)
		m.refreshTreeRows(row)
	case key.Matches(msg, keys.TreeDescendLevel):
		m.descendTreeLevel(row)
	case key.Matches(msg, keys.TreeAscendLevel):
		if parent, ok := m.treeParentRow(tree.cursor); ok {
			m.limitTreeLevel(parent)
		}
	case key.Matches(msg, keys.TreeLimitLevel):
		m.limitTreeLevel(tree.cursor)
	case key.Matches(msg, keys.Confirm):
		if row.isDir && m.folder.pane != nil {
			// The folder's index is showing; read it as RET reads a file.
			m.applyPaneFocus(paneFocus{pane: contentPane})
		} else if row.isDir {
			m.toggleTreeDir(tree.cursor)
		} else if m.browser != nil {
			m.openBrowserRow(row, true)
		} else {
			m.focused = contentPane
			m.updateCommentSidebar()
			m.rebuildContent()
		}
	case key.Matches(msg, keys.ScrollLeft):
		m.scrollTreeRow(tree.cursor, -m.treeScrollStep())
	case key.Matches(msg, keys.ScrollRight):
		m.scrollTreeRow(tree.cursor, m.treeScrollStep())
	default:
		step, ok := sidebarStep(msg, len(tree.rows), tree.viewport.Height)
		if !ok {
			return false
		}
		previous := tree.cursor
		m.setTreeCursor(tree.cursor + step)
		if m.browser != nil && m.readOnly && tree.cursor != previous {
			m.previewBrowserRow(tree.rows[tree.cursor])
		}
	}
	return true
}

// treeScrollStep is how many columns one horizontal scroll moves.
func (m *AppModel) treeScrollStep() int {
	return max(1, m.fileTree.viewport.Width()/2)
}

func (m *AppModel) clickTreeDirIcon(i, column int) bool {
	tree := &m.fileTree
	if i < 0 || i >= len(tree.rows) || !tree.rows[i].isDir {
		return false
	}
	row := tree.rows[i]
	icon := m.treeDirIcon(row.collapsed, lipgloss.NewStyle())
	if column >= row.depth*treeIndent+ansi.StringWidth(icon) {
		return false
	}
	selected, offset := tree.rows[tree.cursor], tree.viewport.YOffset()
	m.toggleTreeFold(row)
	tree.cursor = i // Fallback if the fold hides the selected row.
	m.refreshTreeRows(selected)
	tree.viewport.SetYOffset(offset)
	if tree.cursor == i && selected.path != row.path {
		// The cursor fell back to the folder.  An icon click only folds.
		m.folder = folderPreview{target: &folderTarget{path: row.path}}
	}
	return true
}

// handleFileTreeClick selects the clicked row and toggles directories.
func (m *AppModel) handleFileTreeClick(row int) {
	tree := &m.fileTree
	m.focused = commentPane
	if row < 0 || row >= len(tree.rows) {
		m.renderFileTree()
		m.renderOutline()
		return
	}
	if tree.rows[row].isDir {
		if m.folder.pane == nil {
			m.folder = folderPreview{}
		}
		m.toggleTreeDir(row)
		return
	}
	m.setTreeCursor(row)
	if m.browser != nil {
		m.openBrowserRow(tree.rows[tree.cursor], false)
	}
}

// toggleSidebarView cycles through the available views and focuses the sidebar.
func (m *AppModel) toggleSidebarView() {
	if m.browser != nil {
		if m.focused == commentPane && len(m.tabs) > 0 {
			m.focused = contentPane
		} else {
			m.focused, m.viewMode, m.sidebarView = commentPane, false, filesView
			m.outline.focused = false
		}
		m.recalculateLayout()
		m.updateCommentSidebar()
		m.rebuildContent()
		return
	}
	if m.singleFileView() {
		if m.focused == commentPane {
			m.focused = contentPane
			m.rebuildContent()
		} else {
			m.focusOutline()
		}
		return
	}
	if m.viewMode {
		m.viewMode = false
		m.recalculateLayout()
	}
	switch m.sidebarView {
	case storyView:
		m.sidebarView = filesView
	case filesView:
		m.sidebarView = commentsView
	default:
		m.sidebarView = filesView
		if m.story.document != nil {
			m.sidebarView = storyView
		}
	}
	m.focused = commentPane
	m.updateCommentSidebar()
	m.rebuildContent()
}
