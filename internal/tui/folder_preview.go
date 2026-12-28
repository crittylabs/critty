package tui

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/icons"
)

// The preview owns a separate viewer even when the same path is open
// as a review file or a browser pin.
type folderPreview struct {
	target       *folderTarget
	pane         *AppModel
	indexTitle   string
	pendingIndex string
	note         *document.Document
	entries      []*treeNode
	restoreVisit *viewVisit
}

type folderVisit struct {
	target    folderTarget
	focus     pane
	entryPath string
}

type folderTarget struct {
	path  string
	dir   string
	index int
}

func (f folderPreview) active() bool {
	return f.target != nil && f.target.dir != ""
}

type folderLoaded struct {
	target    *folderTarget
	note      *document.Document
	page      *viewFilePage
	err       error
	reload    bool
	entries   []os.DirEntry
	untracked map[string]bool
	ignored   map[string]bool
	info      map[string]os.FileInfo
}

func (m *AppModel) reviewDirectory(node *treeNode) (string, int) {
	depth := 0
	for node != nil && node.isDir && len(node.children) > 0 {
		node = node.children[0]
		depth++
	}
	if node == nil || node.isDir {
		return "", -1
	}
	dir := m.sourcePath(node.path)
	for range depth {
		dir = filepath.Dir(dir)
	}
	return dir, node.tabIndex
}

func (m *AppModel) syncFolderPreview() tea.Cmd {
	if m.isearch.active {
		return nil
	}
	tree := &m.fileTree
	if m.sidebarView != filesView || !m.sidebarVisible() || m.outline.focused ||
		tree.cursor >= len(tree.rows) || !tree.rows[tree.cursor].isDir {
		m.folder = folderPreview{}
		return nil
	}
	row := tree.rows[tree.cursor]
	if m.browser != nil && m.browser.restoringVisibility && m.browser.reveal != row.path {
		return nil
	}
	if m.focused != commentPane && m.folder.pane == nil {
		m.folder = folderPreview{}
		return nil
	}
	if target := m.folder.target; target != nil && target.path == row.path {
		return nil
	}
	m.folder = folderPreview{}
	if m.focused != commentPane || m.modal != noModal || strings.HasPrefix(row.path, "\x00") {
		return nil
	}
	target := &folderTarget{path: row.path, dir: row.path}
	if m.browser == nil {
		// A review tree can shorten absolute paths.  Recover the directory
		// from its first file, even when the branch is folded.
		node := findTreeDir(tree.root, row.path)
		target.dir, target.index = m.reviewDirectory(node)
		if target.index < 0 {
			return nil
		}
	}
	m.folder.target = target
	return m.loadFolderPreview(target, false, 0)
}

func (m *AppModel) reloadFolderPreview() tea.Cmd {
	target := *m.folder.target
	m.folder.target = &target
	tab := m.folder.pane.tab()
	line := tab.markdownOrigin(tab.cursorLine).source
	if tab.viewPage != nil {
		line = tab.originalMarkdownDocument().SourceLineCount()
	}
	return m.loadFolderPreview(&target, true, line)
}

// A review reload rebuilds the Files tree and normally selects the active
// file. Keep an open folder selected when it still belongs to the review.
func (m *AppModel) restoreFolderSelection() {
	target := m.folder.target
	if m.folder.pane == nil || target == nil || m.browser != nil {
		return
	}
	for i, row := range m.fileTree.rows {
		if !row.isDir || row.path != target.path {
			continue
		}
		dir, index := m.reviewDirectory(findTreeDir(m.fileTree.root, row.path))
		if dir == target.dir && index >= 0 {
			target.index = index
			m.setTreeCursor(i)
		}
		return
	}
}

func (m *AppModel) loadFolderPreview(target *folderTarget, reload bool, focusLine int) tea.Cmd {
	browser := m.browser != nil
	var rgFiles *browserRGFiles
	var includeIgnored bool
	var reviewed map[string]bool
	if browser {
		rgFiles = m.browser.rgFileList(target.dir)
		includeIgnored = m.browser.includeIgnored
	} else if node := findTreeDir(m.fileTree.root, target.path); node != nil {
		reviewed = make(map[string]bool, len(node.children))
		for _, child := range node.children {
			reviewed[child.name] = true
		}
	}
	return func() tea.Msg {
		msg := folderLoaded{target: target, reload: reload}
		entries, err := browserDirectoryEntries(target.dir)
		if err != nil && browser {
			msg.err = err
			return msg
		}
		if browser {
			msg.entries, msg.untracked, msg.ignored = visibleBrowserTreeEntries(target.dir, entries, rgFiles, includeIgnored)
			entries = msg.entries
		}
		if name := folderDocumentName(target.dir, entries); name != "" {
			msg.note, msg.page, _, err = readViewDocument(filepath.Join(target.dir, name), focusLine)
			if reload && err != nil {
				msg.err = err
				return msg
			}
		}
		msg.info = make(map[string]os.FileInfo)
		for _, entry := range entries {
			if !browser && !reviewed[entry.Name()] {
				continue
			}
			if info, err := entry.Info(); err == nil {
				msg.info[entry.Name()] = info
			}
		}
		return msg
	}
}

// The title, blank line, column headings and separator precede the links.
const firstDirectoryEntryLine = 5

func (m *AppModel) directoryIndexPath(dir string) string {
	root := m.sourcePath(".")
	if m.browser != nil {
		root = m.browser.projectRoot
	} else if repo := m.paths.repositoryRoot(root); repo != "" {
		root = repo
	}
	if !within(root, dir) {
		return filepath.Base(dir)
	}
	rel, _ := filepath.Rel(root, dir)
	return filepath.ToSlash(filepath.Join(filepath.Base(root), rel))
}

func (m *AppModel) directoryListing(msg folderLoaded) FileTab {
	dir := msg.target.dir
	if m.browser != nil {
		d := m.browser.directories[dir]
		if !d.loaded {
			d.loaded, d.loading, d.entries, d.untracked = true, false, msg.entries, msg.untracked
			m.browser.recordIgnoredPaths(dir, msg.ignored)
			m.appendBrowserPage(dir, -1)
		}
		m.folder.entries = slices.Clone(d.node.children)
		if d.pinned != nil && d.node.more {
			m.folder.entries = m.folder.entries[:len(m.folder.entries)-1]
		}
		for _, entry := range d.entries[d.next:] {
			node := browserNode(filepath.Join(dir, entry.Name()), entry.IsDir())
			node.symlink = entry.Type()&os.ModeSymlink != 0
			m.folder.entries = append(m.folder.entries, node)
		}
	} else if node := findTreeDir(m.fileTree.root, msg.target.path); node != nil {
		m.folder.entries = node.children
	}
	var md strings.Builder
	path := strings.TrimSuffix(m.directoryIndexPath(dir), "/") + "/"
	m.folder.indexTitle = m.icons.Glyph(icons.FolderClosed, "") + browserLabel(path)
	fmt.Fprintf(&md, "# Index of %s\n\n", markdownLiteral(m.folder.indexTitle))
	line := 1
	if len(m.folder.entries) == 0 {
		md.WriteString("Empty directory\n")
	} else {
		line = firstDirectoryEntryLine
		md.WriteString("| Name | Last modified | Size |\n| --- | --- | ---: |\n")
		for _, entry := range m.folder.entries {
			m.writeDirectoryEntry(&md, entry, msg.info[filepath.Base(entry.path)])
		}
	}
	doc := document.FromContent(dir, []byte(md.String()))
	return FileTab{path: dir, doc: doc, state: &fileReview{}, cursorLine: line, symbols: m.icons,
		viewDocument: true, highlighted: true, isMarkdown: true, folderIndex: true}
}

func (m *AppModel) writeDirectoryEntry(md *strings.Builder, entry *treeNode, info os.FileInfo) {
	name := browserLabel(entry.name)
	destination := "./" + url.PathEscape(filepath.Base(entry.path))
	icon := "▪ "
	if entry.isDir {
		name += "/"
		destination += "/"
		icon = m.icons.Glyph(icons.FolderClosed, disclosureGlyph(true))
	} else if entry.symlink || entry.tabIndex >= 0 && m.tabs[entry.tabIndex].hasSymlink() {
		icon = m.icons.Glyph(icons.Symlink, "↗ ")
	} else if m.icons == icons.Nerd {
		binary := entry.tabIndex >= 0 && m.tabs[entry.tabIndex].isBinary
		icon = m.icons.Glyph(fileIcon(name, binary), "")
	}
	stamp, size := "-", "-"
	if info != nil {
		stamp = info.ModTime().Local().Format("2006-01-02T15:04:05")
		if !entry.isDir {
			value, unit := byteCount(info.Size())
			size = value + unit
		}
	}
	fmt.Fprintf(md, "| %s%s | %s | %s |\n", icon, partialAutoLink(name, destination), stamp, size)
}

func (m *AppModel) showFolderPreview(msg folderLoaded) {
	if msg.target != m.folder.target || m.modal != noModal || m.isearch.active || m.focused != commentPane && !msg.reload {
		return
	}
	if msg.err != nil {
		if msg.reload {
			m.locationError = "Cannot reload folder: " + msg.err.Error()
		} else {
			m.folder.target = &folderTarget{path: msg.target.path}
		}
		return
	}
	previous := m.folder.pane
	if msg.reload && previous == nil {
		return
	}
	previousNote, previousIndex := m.folder.note, m.folder.pendingIndex
	m.folder.note, m.folder.pendingIndex = nil, ""
	tab := m.directoryListing(msg)
	if msg.note != nil && (msg.page != nil || strings.TrimSpace(msg.note.Content) != "") {
		index := tab.doc.Content
		tab.path, tab.doc, tab.syntax = msg.note.Path, msg.note, m.syntax
		tab.cursorLine, tab.viewPage = 1, msg.page
		if msg.page == nil {
			tab.isMarkdown = tab.markdownFile()
			if tab.isMarkdown {
				m.folder.note = msg.note
			}
			appendFolderIndex(&tab, index)
		} else {
			tab.highlighted = false
			m.folder.pendingIndex = index
		}
	}
	if msg.reload {
		old := previous.tab()
		line := old.markdownOrigin(old.cursorLine).source
		if old.path == tab.path {
			if old.originalMarkdownDocument().Hash == tab.doc.Hash && (old.viewPage == nil) == (tab.viewPage == nil) && previousIndex == m.folder.pendingIndex {
				old.viewPage = tab.viewPage
				m.folder.note, m.folder.pendingIndex = previousNote, previousIndex
				return
			}
			if old.viewPage == nil && line > old.markdownBreak {
				line += tab.markdownBreak - old.markdownBreak
			} else if msg.note != nil && tab.viewPage == nil {
				line = min(line, max(1, msg.note.SourceLineCount()))
			}
			tab.cursorLine = min(max(1, line), max(1, tab.doc.LineCount()))
			tab.markdownSourceView = old.markdownSourceView
		}
	}
	restore := m.folder.restoreVisit
	m.folder.restoreVisit = nil
	if restore != nil {
		tab = m.restoreFolderTab(tab, *restore)
		m.focused = restore.folder.focus
	}
	m.folder.pane = &AppModel{
		access: m.access, rootMarkers: m.rootMarkers,
		tabs: []FileTab{tab}, readOnly: true, viewMode: true, embedded: true,
		contentViewport: viewport.New(),
		icons:           m.icons, paths: m.paths, maxWrapWidth: m.maxWrapWidth, maxFrontmatterLines: m.maxFrontmatterLines,
		remoteImages: m.remoteImages, math: m.math, mermaid: m.mermaid, svg: m.svg,
		searchHistory: m.searchHistory,
	}
	m.layoutFolderPreview()
	if restore != nil {
		m.folder.pane.contentViewport.SetYOffset(restore.tab.contentOffset)
	} else if msg.reload {
		p := m.folder.pane
		p.contentViewport.SetYOffset(previous.contentViewport.YOffset())
	}
}

// Recover the directory from the current file tree, not the saved tab list.
func (m *AppModel) folderHistoryTarget(target folderTarget) *folderTarget {
	if m.browser != nil {
		if info, err := os.Stat(target.dir); err != nil || !info.IsDir() || m.browser.directories[target.dir] == nil {
			return nil
		}
		m.browser.reveal = target.path
	} else {
		node := findTreeDir(m.reviewFileTree(), target.path)
		dir, index := m.reviewDirectory(node)
		if dir != target.dir || index < 0 {
			return nil
		}
		target.index = index
	}
	for dir := target.path; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		delete(m.fileTree.collapsed, filepath.Dir(dir))
	}
	return &target
}

func (m *AppModel) restoreFolderHistory(target *folderTarget, visit viewVisit) tea.Cmd {
	m.browsing.request++
	m.reload.busy = false
	m.focusDirectory(target.path)
	m.folder.target, m.folder.restoreVisit = target, &visit
	line := visit.tab.markdownOrigin(visit.tab.cursorLine).source
	return m.loadFolderPreview(target, false, line)
}

func (m *AppModel) restoreFolderTab(tab FileTab, visit viewVisit) FileTab {
	old := visit.tab
	if old.path == tab.path && old.originalMarkdownDocument().Hash == tab.doc.Hash && (old.viewPage == nil) == (tab.viewPage == nil) {
		old.viewPage = tab.viewPage
		old.selecting = false
		return old
	}
	// A changed directory listing may have moved the chosen entry.
	line := old.markdownOrigin(old.cursorLine).source
	if i := slices.IndexFunc(m.folder.entries, func(entry *treeNode) bool { return entry.path == visit.folder.entryPath }); i >= 0 {
		line = len(tab.doc.Lines) - len(m.folder.entries) + i
	}
	tab.cursorLine = min(max(1, line), max(1, tab.doc.LineCount()))
	tab.markdownSourceView = old.markdownSourceView
	tab.horizontalOffsets = old.horizontalOffsets
	tab.tableColumnWidths = old.tableColumnWidths
	tab.tableRowRules = old.tableRowRules
	return tab
}

func (m *AppModel) layoutFolderPreview() {
	p := m.folder.pane
	if p == nil {
		return
	}
	p.width, p.height = m.contentPaneWidth(), m.height
	p.focused = m.focused
	p.hideLineNumbers = m.hideLineNumbers
	p.contentViewport.SetWidth(m.contentViewport.Width())
	p.contentViewport.SetHeight(m.contentViewport.Height())
	m.syncFolderImageDisplay()
	p.rebuildContent()
}

// The embedded viewer shares terminal capability and image ownership with
// the parent, while retaining its own document and viewport.
func (m *AppModel) syncFolderImageDisplay() bool {
	return m.syncEmbeddedImageDisplay(m.folder.pane)
}

func (m *AppModel) syncEmbeddedImageDisplay(p *AppModel) bool {
	changed := p.images.enabled != m.images.enabled || p.images.hidden != m.images.hidden || p.images.cell != m.images.cell
	p.images.enabled, p.images.hidden, p.images.cell = m.images.enabled, m.images.hidden, m.images.cell
	p.images.sent, p.images.tmux = m.images.sent, m.images.tmux
	p.images.previewInfo = m.images.previewInfo
	return changed
}

// Route document-specific preview results by document identity. A folder
// note can also be open as a regular tab, and either view can be replaced
// while a render is running.
func (m *AppModel) folderImageMessage(msg tea.Msg) (bool, tea.Cmd) {
	p := m.folder.pane
	if p == nil {
		return false, nil
	}
	if doc := previewMessageDocument(msg); doc == nil || doc != p.tab().doc {
		return false, nil
	}
	model, cmd := p.updateMessage(msg)
	*p = model.(AppModel)
	return true, cmd
}

func previewMessageDocument(msg tea.Msg) *document.Document {
	switch msg := msg.(type) {
	case markdownImagesMsg:
		return msg.doc
	case imageLoadedMsg:
		return msg.previewDoc
	case imageTransmittedMsg:
		return msg.previewDoc
	case markdownVideoProbeMsg:
		return msg.previewDoc
	}
	return nil
}

func (m *AppModel) folderTabIndex() int {
	target := m.folder.target
	if m.browser == nil {
		return min(target.index, len(m.tabs))
	}
	// Browser tabs can be pinned in any order.  Keep their order and
	// insert before the first tab in this folder or a later branch.
	for i, tab := range m.tabs {
		dir, path := target.dir, tab.path
		for filepath.Dir(dir) != dir && !within(filepath.Dir(dir), path) {
			dir = filepath.Dir(dir)
		}
		rel, err := filepath.Rel(filepath.Dir(dir), path)
		if err != nil {
			continue
		}
		first, _, nested := strings.Cut(rel, string(filepath.Separator))
		if compareBrowserEntry(first, nested, filepath.Base(dir), true) >= 0 {
			return i
		}
	}
	return len(m.tabs)
}

func (m *AppModel) selectFolderTab(index int) {
	at := m.folderTabIndex()
	if index == at {
		m.focusFolderPreview(contentPane)
		return
	}
	if index > at {
		index--
	}
	if index < 0 || index >= len(m.tabs) {
		return
	}
	m.folder.pane = nil
	if m.browser != nil {
		m.selectBrowserTab(index)
	} else {
		m.fileTree.syncedTab = -1
		m.selectTab(index)
		m.updateCommentSidebar()
	}
}

func (m *AppModel) focusFolderPreview(focus pane) {
	m.focused = focus
	m.renderFileTree()
	m.layoutFolderPreview()
}

func (m *AppModel) closeFolderPreview() {
	m.folder = folderPreview{target: &folderTarget{path: m.folder.target.path}}
	if len(m.tabs) == 0 {
		m.focused = commentPane
	}
	m.updateCommentSidebar()
	m.rebuildContent()
}

func (m *AppModel) followDirectory(destination, path string) (tea.Cmd, bool) {
	if m.browser != nil {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return m.openBrowserDirectory(path), true
		}
		return nil, false
	}
	info, err := os.Stat(path)
	if m.singleFileView() || m.embedded || err == nil && !info.IsDir() {
		return nil, false
	}
	// Match the physical path even if Files abbreviates the displayed path
	// or the directory was removed in the working tree.
	var visit func(*treeNode) *treeNode
	visit = func(node *treeNode) *treeNode {
		if !node.isDir || strings.HasPrefix(node.path, "\x00") {
			return nil
		}
		dir, _ := m.reviewDirectory(node)
		if dir == path {
			return node
		}
		for _, child := range node.children {
			if found := visit(child); found != nil {
				delete(m.fileTree.collapsed, node.path)
				return found
			}
		}
		return nil
	}
	for _, root := range m.reviewFileTree().children {
		if node := visit(root); node != nil {
			delete(m.fileTree.collapsed, node.path)
			m.rememberViewVisit()
			m.focusDirectory(node.path)
			return nil, true
		}
	}
	if err == nil {
		return m.askChildViewer(destination, path, 0, true), true
	}
	return nil, false
}

func (m *AppModel) focusDirectory(path string) {
	m.folder = folderPreview{}
	m.locationError = ""
	m.focused, m.viewMode, m.sidebarView = commentPane, false, filesView
	m.outline.focused = false
	m.recalculateLayout()
	m.syncFileTree()
	for i, row := range m.fileTree.rows {
		if row.isDir && row.path == path {
			m.setTreeCursor(i)
			break
		}
	}
	m.rebuildContent()
}

func (f *folderPreview) entryIndex(line int) int {
	if f.pendingIndex != "" {
		return -1
	}
	// The index always ends with its last entry and a final newline.
	i := line - (len(f.pane.tab().doc.Lines) - len(f.entries))
	if i < 0 || i >= len(f.entries) {
		return -1
	}
	return i
}

func (m *AppModel) openDirectoryEntry(line int) tea.Cmd {
	i := m.folder.entryIndex(line)
	if i < 0 {
		return nil
	}
	entry := m.folder.entries[i]
	dir := m.folder.target.dir
	if entry.isDir {
		if m.browser != nil {
			return m.openBrowserDirectory(entry.path)
		}
		m.rememberViewVisit()
		delete(m.fileTree.collapsed, m.folder.target.path)
		delete(m.fileTree.collapsed, entry.path)
		m.focusDirectory(entry.path)
		return nil
	}
	delete(m.fileTree.collapsed, m.folder.target.path)
	if m.browser != nil {
		if d := m.browser.directories[dir]; d.node.more && i >= d.next {
			m.appendBrowserEntries(dir, i+1, -1)
		}
		m.browser.reveal = entry.path
		m.browser.step, m.browser.stepPath = 0, ""
		return m.followViewTarget(entry.path, "", false)
	}
	m.rememberViewVisit()
	m.folder = folderPreview{}
	m.fileTree.syncedTab = -1
	m.focused = contentPane
	if entry.tabIndex == m.activeTab {
		m.updateCommentSidebar()
		m.rebuildContent()
	} else {
		m.selectTab(entry.tabIndex)
	}
	return nil
}

func (m *AppModel) folderPreviewClick(mouse tea.Mouse) (bool, tea.Cmd) {
	left, top, right, bottom := m.contentBounds()
	if mouse.Y == top-1 && mouse.X < right {
		for _, item := range m.tabBarItems() {
			if mouse.X >= item.left && mouse.X < item.left+item.width {
				m.selectFolderTab(item.target)
				break
			}
		}
		return true, nil
	}
	if mouse.Y >= top && mouse.Y < bottom && mouse.X >= left && mouse.X < right {
		if m.startTableResizeDrag(mouse) {
			return true, nil
		}
		p := m.folder.pane
		if table := p.horizontalBlockAtPosition(mouse.X-left, mouse.Y-top+p.contentViewport.YOffset()); table != nil && table.preserveFocus && p.scrollHorizontalBlockAtEdge(table, mouse.X-left) {
			return true, nil
		}
		if p.sortTableAt(mouse.X-left, mouse.Y-top+p.contentViewport.YOffset()) {
			m.focusFolderPreview(contentPane)
			return true, nil
		}
		if target, ok := p.contentMouseTargetAt(mouse.X-left, mouse.Y-top+p.contentViewport.YOffset()); ok {
			p.tab().cursorLine = p.previewFocusRef(lineRef{line: target.line, side: target.side}).line
			if target.side == expandDown {
				return true, p.loadMoreViewFile(nil)
			}
			if uri := m.referenceAt(mouse.X, mouse.Y); uri != "" {
				if p.tab().activatePanelTab(uri) {
					m.flashClickedLink(uri, mouse)
					m.focusFolderPreview(contentPane)
					p.rebuildContent()
					return true, nil
				}
				if !m.folder.onNote(target.line) {
					return true, m.openDirectoryEntry(target.line)
				}
				m.focusFolderPreview(contentPane)
				return true, m.followFolderNoteLink(uri)
			}
		}
		m.focusFolderPreview(contentPane)
		return true, nil
	}
	return false, nil
}

func (m *AppModel) folderPreviewKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	p := m.folder.pane
	if !p.isearch.active {
		switch msg.String() {
		case "alt+left", "alt+b", "alt+shift+b", "alt+shift+B", "alt+B":
			return true, m.stepViewHistory(false)
		case "alt+right", "alt+f", "alt+shift+f", "alt+shift+F", "alt+F":
			return true, m.stepViewHistory(true)
		}
	}
	if m.focused == contentPane && !p.isearch.active {
		if key.Matches(msg, keys.Copy) && p.hasTextSelection() {
			p.killRing = m.killRing
			cmd := p.copySelectedText()
			m.killRing = p.killRing
			m.locationError = p.locationError
			return true, cmd
		}
		if p.handleCaretKey(msg) {
			return true, nil
		}
		if step := markdownTabStep(msg.String()); step != 0 {
			t := p.tab()
			if t.stepPanelTab(lineRef{line: t.cursorLine, side: t.cursorSide}, step) {
				p.rebuildContent()
				p.scrollToCursor()
				return true, nil
			}
		}
	}
	switch {
	case msg.String() == "#":
		m.flashReviewKeyButton(msg)
		m.toggleLineNumbers()
		return true, nil
	case key.Matches(msg, keys.Images):
		m.flashReviewKeyButton(msg)
		return true, m.toggleImages()
	case key.Matches(msg, keys.Cancel):
		m.closeFolderPreview()
		return true, nil
	case key.Matches(msg, keys.Tab):
		if m.focused == commentPane {
			m.focusFolderPreview(contentPane)
		} else {
			m.focusFolderPreview(commentPane)
		}
		return true, nil
	case key.Matches(msg, keys.PrevTab, keys.NextTab):
		index := m.folderTabIndex()
		if key.Matches(msg, keys.PrevTab) {
			index--
		} else {
			index++
		}
		if m.browser != nil && (index < 0 || index > len(m.tabs)) {
			return false, nil
		}
		m.selectFolderTab(index)
		return true, nil
	case key.Matches(msg, keys.Quit, keys.Help, keys.FileTree, keys.Reload, keys.Watch), msg.String() == "alt+p":
		return false, nil
	case m.focused == commentPane:
		return false, nil
	case key.Matches(msg, keys.Confirm), msg.String() == "o", msg.String() == "alt+o":
		if p.tab().cursorSide == expandDown {
			return true, p.loadMoreViewFile(nil)
		}
		if m.folder.onNote(p.tab().cursorLine) {
			return true, m.openFolderNoteLinks()
		}
		return true, m.openDirectoryEntry(p.tab().cursorLine)
	}
	switch msg.String() {
	case "/", "?", "ctrl+s", "ctrl+r":
		p.rememberCaretColumn()
		p.clearTextSelection()
		m.startFolderISearch(msg.String() == "/" || msg.String() == "ctrl+s")
		return true, nil
	}
	if s := msg.String(); len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		m.selectFolderTab(int(s[0] - '1'))
		return true, nil
	}
	if _, move := sidebarStep(msg, 1, p.contentViewport.Height); move ||
		key.Matches(msg, keys.ScrollLeft, keys.ScrollRight, keys.MarkdownSource, keys.Confirm) || msg.String() == "u" {
		_, cmd := p.handleReviewKey(msg)
		return true, cmd
	}
	return true, nil
}
