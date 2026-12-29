package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/review"
)

const fileBrowserPageSize = 128

type fileBrowser struct {
	projectRoot         string
	searchRoot          string
	searchGit           bool
	independent         bool
	includeIgnored      bool
	ignoredPaths        map[string]bool
	ignoredPending      map[string]bool
	directory           bool
	root                *treeNode
	directories         map[string]*browserDirectory
	rgFiles             *browserRGFiles
	independentFiles    *browserRGFiles
	activePath          string
	explicitFile        string
	reveal              string
	restoringVisibility bool
	pendingDir          string
	openPath            string
	previewPath         string
	previewOrigin       *viewVisit
	focusFile           bool
	step                int
	stepPath            string // last file selected for opening, even if it could not be displayed
	searchID            uint64
	searchRelease       tea.Cmd
	binarySearchFiles   searchBinaryCache
}

type browserDirectory struct {
	node      *treeNode
	entries   []os.DirEntry
	untracked map[string]bool
	next      int
	pinned    *treeNode
	loading   bool
	loaded    bool
}

type browserDirectoryLoaded struct {
	directory *browserDirectory
	path      string
	entries   []os.DirEntry
	untracked map[string]bool
	ignored   map[string]bool
	err       error
}

// NewFileBrowser opens a directory or reveals a file in its project tree.
func NewFileBrowser(path, root string, directory bool, cfg AppConfig) AppModel {
	treeReview := cfg.Session != nil && cfg.Session.Meta.Mode == "tree"
	cfg.ReadOnly = !treeReview
	// Browser pins use live source paths, including for attachments outside
	// the tree.  Only a file inside the tree can expand its ancestors.
	pins := cfg.Documents
	if treeReview {
		pins = nil
	} else {
		cfg.Documents = nil
	}
	file := path
	if directory {
		file = cfg.FocusPath
		if treeReview && slices.ContainsFunc(cfg.Documents, func(doc review.AttachedDocument) bool { return doc.Path() == file }) {
			file = ""
		}
		if !treeReview && file == "" && len(pins) > 0 {
			file = pins[0].Source
		}
	}
	m := NewApp(file, cfg)
	m.isearch.allFiles = directory
	if file == "" {
		m.tabs = slices.DeleteFunc(m.tabs, func(tab FileTab) bool { return tab.path == "" })
		m.activeTab = 0
		m.focused = commentPane
	} else {
		m.activeTab = m.browserTabIndex(file)
		m.tab().viewDocument = true
		m.browsing.watchPath = file
	}
	for i, pin := range pins {
		if pin.Source == file {
			m.tabs[i].pinned = true
			continue
		}
		tab := m.newViewTab(pin.Source, nil)
		tab.pinned = true
		m.tabs = slices.Insert(m.tabs, i, tab)
		if i <= m.activeTab {
			m.activeTab++
		}
	}
	start, reveal := path, path
	if directory && path != root && cfg.FocusPath == "" {
		m.focused = commentPane
	} else if file != "" && within(root, file) {
		start, reveal = filepath.Dir(file), file
	}
	browser := &fileBrowser{directories: make(map[string]*browserDirectory), reveal: reveal, directory: directory}
	browser.searchRoot = root
	// Files can start at home or / for navigation.  Do not automatically
	// search that entire tree when the caller opened a smaller directory.
	home, _ := os.UserHomeDir()
	if !directory && root != start && (root == home || root == filepath.Dir(root)) {
		if _, project := browserProject(root, cfg.RootMarkers); !project {
			browser.searchRoot = start
		}
	}
	var child *treeNode
	if reveal != start {
		child = browserNode(reveal, false)
		child.symlink = isSymlink(reveal)
		browser.explicitFile = reveal
	}
	browser.setSearchScope(browser.searchRoot, cfg.RootMarkers)
	browser.root = browser.addDirectory(start, child)
	for dir := start; dir != root; {
		dir = filepath.Dir(dir)
		browser.root = browser.addDirectory(dir, browser.root)
	}
	m.browser = browser
	m.search = &projectSearch{}
	if treeReview {
		for i := range m.tabs {
			if m.tabs[i].attachment != nil {
				m.tabs[i].pinned = true
			}
		}
		m.addTreeReviewTabs()
	}
	return m
}

// FindFileBrowserRoot returns the starting tree root and whether it has a Git marker.
func FindFileBrowserRoot(path string, directory bool, rootMarkers []string) (string, bool) {
	if directory {
		return path, hasGitMarker(path)
	}
	home, _ := os.UserHomeDir()
	return fileBrowserRoot(filepath.Dir(path), home, rootMarkers)
}

func fileBrowserRoot(start, home string, rootMarkers []string) (string, bool) {
	project, err := config.LocateProject(start, rootMarkers)
	if err != nil {
		return start, hasGitMarker(start)
	}
	if project.Root != "" {
		return project.Root, hasGitMarker(project.Root)
	}
	if home != "" {
		home = filepath.Clean(home)
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		if dir == home || filepath.Dir(dir) == dir {
			return dir, false
		}
	}
}

func browserProject(dir string, rootMarkers []string) (git, project bool) {
	return config.ProjectMarker(dir, rootMarkers)
}

func (browser *fileBrowser) setSearchScope(root string, markers []string) {
	browser.searchRoot = root
	project, err := config.LocateProject(root, markers)
	browser.projectRoot = root
	if err == nil && project.Root != "" {
		browser.projectRoot = project.Root
	}
	browser.searchGit = err == nil && project.Git
	browser.independent = err == nil && project.Independent
	browser.rgFiles = nil
	if browser.independent {
		browser.independentFiles = &browserRGFiles{root: root, independent: true}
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
	if parent := filepath.Dir(root.path); parent != root.path && !m.treeReview() {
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
	if follow {
		browser.stepPath = ""
	}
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
	indices := m.browserTabIndices()
	tree.rows = visibleTreeRows(tree.root, tree.collapsed)
	for i := range tree.rows {
		row := &tree.rows[i]
		if row.browserFile() {
			if index, ok := indices[row.path]; ok {
				row.tabIndex = index
			}
			if dir := browser.directories[filepath.Dir(row.path)]; dir != nil {
				row.untracked = dir.untracked[filepath.Base(row.path)]
			}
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
			browser.restoringVisibility = false
		}
	}
	tree.cursor = min(tree.cursor, max(0, len(tree.rows)-1))
	m.renderFileTree()
	if reveal != "" || cursorVisible && tree.cursor != oldCursor {
		m.scrollToTreeCursor()
	}
}

func (m *AppModel) prepareFileBrowser() tea.Cmd {
	if m.browser == nil {
		return nil
	}
	release := m.browser.searchRelease
	m.browser.searchRelease = nil
	return tea.Batch(release, m.startBrowserSearchScan(), m.prepareBrowserTree(), m.prepareIgnoredTabs())
}

func (m *AppModel) prepareBrowserTree() tea.Cmd {
	browser, tree := m.browser, &m.fileTree
	if browser.step != 0 && m.modal == noModal && !m.isearch.active {
		if cmd := m.advanceBrowserFile(); cmd != nil {
			return cmd
		}
	}
	if path := cmp.Or(browser.openPath, browser.previewPath); path != "" {
		preview := browser.openPath == ""
		browser.openPath, browser.previewPath = "", ""
		if len(m.tabs) > 0 && m.sourcePath(m.tab().path) == path {
			browser.stepPath = ""
			if !preview {
				m.acceptBrowserPreview(path)
				browser.reveal = path
				m.syncBrowserTree()
			}
			if !preview && browser.focusFile {
				m.focused = contentPane
				m.updateCommentSidebar()
				m.rebuildContent()
			}
			return nil
		}
		if i := m.browserTabIndex(path); i >= 0 && m.tabs[i].doc != nil {
			if !preview && !m.acceptBrowserPreview(path) {
				m.rememberViewVisit()
			}
			m.activateTab(i)
			m.refreshViewDocument(false)
			if (preview || !browser.focusFile) && m.sidebarVisible() {
				m.focused = commentPane
				m.renderFileTree()
			}
			return m.restartViewWatch()
		}
		return m.loadViewLink(viewLinkLoadedMsg{
			path: path, fromBrowser: true, preview: preview, keepTreeFocus: preview || !browser.focusFile,
		})
	}
	if !m.sidebarVisible() || m.sidebarView != filesView || m.isearch.active {
		return nil
	}
	if browser.restoringVisibility && browser.reveal != "" {
		for path := filepath.Dir(browser.reveal); within(browser.root.path, path); path = filepath.Dir(path) {
			if dir := browser.directories[path]; dir != nil && !dir.loaded {
				return browser.readDirectory(path)
			}
			if path == browser.root.path {
				break
			}
		}
	}
	first, last := tree.viewport.YOffset(), tree.viewport.YOffset()+tree.viewport.Height()
	for i := first; i < min(last, len(tree.rows)); i++ {
		row := tree.rows[i]
		if row.more {
			m.appendBrowserPage(row.path, i)
			if browser.previewPath != "" {
				return m.prepareBrowserTree()
			}
			break
		}
		if !row.isDir || row.collapsed {
			continue
		}
		if cmd := browser.readDirectory(row.path); cmd != nil {
			return cmd
		}
	}
	return nil
}

func (browser *fileBrowser) readDirectory(path string) tea.Cmd {
	dir := browser.directories[path]
	if dir == nil || dir.loading || dir.loaded {
		return nil
	}
	dir.loading = true
	rgFiles := browser.rgFileList(path)
	includeIgnored := browser.includeIgnored
	return func() tea.Msg {
		entries, err := browserDirectoryEntries(path)
		msg := browserDirectoryLoaded{directory: dir, path: path, entries: entries, err: err}
		if err == nil {
			msg.entries, msg.untracked, msg.ignored = visibleBrowserTreeEntries(path, entries, rgFiles, includeIgnored)
		}
		return msg
	}
}

func visibleBrowserTreeEntries(path string, entries []os.DirEntry, rgFiles *browserRGFiles, includeIgnored bool) ([]os.DirEntry, map[string]bool, map[string]bool) {
	entries = slices.DeleteFunc(entries, func(entry os.DirEntry) bool { return projectExcludedName(entry.Name()) })
	if len(entries) == 0 {
		return entries, nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if rgFiles != nil && rgFiles.independent {
		return rgBrowserEntries(ctx, path, entries, rgFiles, includeIgnored)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
		if entry.IsDir() {
			names[i] += "/"
		}
	}
	ignored, err := git.IgnoredPathsIn(ctx, path, names)
	if err != nil {
		if rgFiles != nil && (errors.Is(err, git.ErrNotWorktree) || errors.Is(err, exec.ErrNotFound)) {
			return rgBrowserEntries(ctx, path, entries, rgFiles, includeIgnored)
		}
		return rgBrowserEntries(ctx, path, entries, nil, includeIgnored)
	}
	untracked := git.UntrackedFilesIn(ctx, path)
	status := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			status[entry.Name()] = ignored[entry.Name()]
		}
	}
	if includeIgnored {
		return entries, untracked, status
	}
	visible := entries[:0]
	for i, entry := range entries {
		// An ignored directory can still contain tracked files. Git's
		// inventory below decides which directory branches have visible files.
		if entry.IsDir() || !ignored[names[i]] {
			visible = append(visible, entry)
		}
	}
	return pruneGitBrowserDirectories(ctx, path, visible), untracked, status
}

func browserDirectoryEntries(path string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(path)
	slices.SortStableFunc(entries, func(a, b os.DirEntry) int {
		return compareBrowserEntry(a.Name(), a.IsDir(), b.Name(), b.IsDir())
	})
	return entries, err
}

func rgBrowserEntries(ctx context.Context, path string, entries []os.DirEntry, rgFiles *browserRGFiles, includeIgnored bool) ([]os.DirEntry, map[string]bool, map[string]bool) {
	if rgFiles != nil {
		if names, ok := rgFiles.listedNames(path); ok {
			ignored := make(map[string]bool, len(entries))
			for _, entry := range entries {
				if !entry.IsDir() {
					ignored[entry.Name()] = !names[entry.Name()]
				}
			}
			if !includeIgnored {
				entries = slices.DeleteFunc(entries, func(entry os.DirEntry) bool { return !names[entry.Name()] })
			}
			return entries, nil, ignored
		}
	}
	if !includeIgnored {
		entries = slices.DeleteFunc(entries, func(entry os.DirEntry) bool {
			return entry.IsDir() && !browserDirectoryHasFiles(ctx, filepath.Join(path, entry.Name()))
		})
	}
	return entries, nil, nil
}

func browserDirectoryHasFiles(ctx context.Context, path string) bool {
	found := false
	err := filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !entry.IsDir() {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	// A failed scan does not establish that the directory is empty.
	return found || err != nil
}

func pruneGitBrowserDirectories(ctx context.Context, dir string, entries []os.DirEntry) []os.DirEntry {
	if !slices.ContainsFunc(entries, os.DirEntry.IsDir) {
		return entries
	}
	scope := projectScope{root: dir}
	populated := make(map[string]bool)
	err := scope.gitFiles(ctx, func(path string, info fs.FileInfo) error {
		name, _, nested := strings.Cut(path, "/")
		if (nested || info.IsDir()) && !populated[name] && gitBrowserEntryHasFiles(ctx, filepath.Join(dir, path), info) {
			populated[name] = true
		}
		return nil
	})
	if err != nil {
		return entries
	}
	return slices.DeleteFunc(entries, func(entry os.DirEntry) bool {
		return entry.IsDir() && !populated[entry.Name()]
	})
}

func gitBrowserEntryHasFiles(ctx context.Context, path string, info fs.FileInfo) bool {
	if !info.IsDir() {
		return true
	}
	if !hasGitMarker(path) {
		return false
	}
	scope := projectScope{root: path}
	err := scope.gitFiles(ctx, func(name string, info fs.FileInfo) error {
		if gitBrowserEntryHasFiles(ctx, filepath.Join(path, name), info) {
			return fs.SkipAll
		}
		return nil
	})
	return err != nil
}

// Share one recursive listing across the Files tree and its folder previews.
type browserRGFiles struct {
	root        string
	independent bool
	load        sync.Once
	children    map[string]map[string]bool
}

func (browser *fileBrowser) rgFileList(path string) *browserRGFiles {
	if files := browser.independentFiles; files != nil && within(files.root, path) {
		return files
	}
	if !within(browser.searchRoot, path) {
		return nil
	}
	if browser.rgFiles == nil || browser.rgFiles.root != browser.searchRoot {
		browser.rgFiles = &browserRGFiles{root: browser.searchRoot, independent: browser.independent}
	}
	return browser.rgFiles
}

func (files *browserRGFiles) listedNames(dir string) (map[string]bool, bool) {
	files.load.Do(files.read)
	if files.children == nil {
		return nil, false
	}
	return files.children[dir], true
}

func (files *browserRGFiles) read() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := append([]string{"--no-config", "--files", "--null"}, rgVisibilityArgs(false)...)
	if files.independent {
		args = append(args, "--no-ignore-vcs")
	}
	cmd := exec.CommandContext(ctx, "rg", append(args, "--", ".")...)
	cmd.Dir = files.root
	out, err := cmd.Output()
	if err != nil && (cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1) {
		return
	}
	files.children = make(map[string]map[string]bool)
	for path := range strings.SplitSeq(string(out), "\x00") {
		if !filepath.IsLocal(path) {
			continue
		}
		files.addPath(filepath.Join(files.root, path))
	}
	files.readSymlinks(ctx)
}

func (files *browserRGFiles) addPath(path string) {
	for child := path; child != files.root; {
		dir, name := filepath.Dir(child), filepath.Base(child)
		names := files.children[dir]
		if names == nil {
			names = make(map[string]bool)
			files.children[dir] = names
		}
		if names[name] {
			break
		}
		names[name] = true
		child = dir
	}
}

func compareBrowserEntry(a string, aDir bool, b string, bDir bool) int {
	if aDir != bDir {
		if aDir {
			return -1
		}
		return 1
	}
	return cmp.Compare(a, b)
}

func (m *AppModel) advanceBrowserFile() tea.Cmd {
	browser, tree := m.browser, &m.fileTree
	step := browser.step
	path := cmp.Or(browser.stepPath, browser.activePath)
	// A file opened on startup may be pinned beyond the page currently shown.
	// Bring its place in the sorted directory into view before stepping from it.
	for child := path; child != browser.root.path && within(browser.root.path, child); {
		parent := filepath.Dir(child)
		dir := browser.directories[parent]
		if dir != nil && dir.pinned != nil && dir.pinned.path == child && !tree.collapsed[parent] {
			if !dir.loaded {
				return browser.readDirectory(parent)
			}
			if i := slices.IndexFunc(dir.entries[dir.next:], func(entry os.DirEntry) bool {
				return entry.Name() == filepath.Base(child)
			}); i >= 0 {
				end := (dir.next+i)/fileBrowserPageSize*fileBrowserPageSize + fileBrowserPageSize
				m.appendBrowserEntries(parent, min(end, len(dir.entries)), -1)
			}
		}
		child = parent
	}

	for {
		start := m.browserFileStepOrigin(path, step)
		loadedPage := false
		for i := start + step; i >= 0 && i < len(tree.rows); i += step {
			row := tree.rows[i]
			switch {
			case row.more:
				if step > 0 {
					m.appendBrowserPage(row.path, -1)
				} else {
					m.appendBrowserEntries(row.path, len(browser.directories[row.path].entries), -1)
				}
				loadedPage = true
			case row.isDir:
				if dir := browser.directories[row.path]; !row.collapsed && dir != nil && !dir.loaded {
					return browser.readDirectory(row.path)
				}
			case !row.up:
				m.setTreeCursor(i)
				m.openBrowserRow(row, m.focused != commentPane)
				return nil
			}
			if loadedPage {
				break
			}
		}
		if !loadedPage {
			browser.step = 0
			return nil
		}
	}
}

func (m *AppModel) browserFileStepOrigin(path string, step int) int {
	rows := m.fileTree.rows
	for i, row := range rows {
		if !row.more && !row.up && (row.path == path || row.collapsed && within(row.path, path)) {
			return i
		}
	}
	if path != "" && len(rows) != 0 {
		return m.fileTree.cursor
	}
	if step < 0 {
		return len(rows)
	}
	return -1
}

func (m *AppModel) finishBrowserDirectory(msg browserDirectoryLoaded) tea.Cmd {
	if m.browser == nil {
		return nil
	}
	dir := m.browser.directories[msg.path]
	if dir == nil || dir != msg.directory || !dir.loading {
		return nil
	}
	dir.loading, dir.loaded = false, true
	if msg.err != nil {
		m.browser.pendingDir = ""
		if m.browser.restoringVisibility {
			m.browser.reveal = msg.path
			m.syncBrowserTree()
		}
		return m.reportLocationError("Cannot list directory: " + browserLabel(msg.err.Error()))
	}
	dir.entries, dir.untracked = msg.entries, msg.untracked
	m.browser.recordIgnoredPaths(msg.path, msg.ignored)
	m.appendBrowserPage(msg.path, -1)
	if path := m.browser.pendingDir; path != "" {
		return m.openBrowserDirectory(path)
	}
	return nil
}

// Follow a directory link through folded or not-yet-loaded ancestors.
func (m *AppModel) openBrowserDirectory(path string) tea.Cmd {
	b := m.browser
	b.pendingDir = ""
	if m.treeReview() && !within(b.root.path, path) {
		return m.reportLocationError("Directory is outside the review tree.")
	}
	for !within(b.root.path, path) {
		parent := filepath.Dir(b.root.path)
		if parent == b.root.path {
			return m.reportLocationError("Directory is outside the file tree.")
		}
		b.root = b.addDirectory(parent, b.root)
	}
	rel, _ := filepath.Rel(b.root.path, path)
	parent := b.root.path
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		delete(m.fileTree.collapsed, parent)
		child := filepath.Join(parent, name)
		if b.directories[child] == nil {
			dir := b.directories[parent]
			if !dir.loaded {
				b.pendingDir = path
				return b.readDirectory(parent)
			}
			if i := slices.IndexFunc(dir.entries[dir.next:], func(e os.DirEntry) bool { return e.Name() == name && e.IsDir() }); i >= 0 {
				m.appendBrowserEntries(parent, dir.next+i+1, -1)
			}
			if b.directories[child] == nil {
				return m.reportLocationError("Directory not found in Files.")
			}
		}
		parent = child
	}
	delete(m.fileTree.collapsed, path)
	b.reveal, b.step, b.stepPath = path, 0, ""
	if m.folder.pane == nil || m.folder.target.path != path {
		m.rememberViewVisit()
	}
	m.focusDirectory(path)
	return nil
}

func (m *AppModel) appendBrowserPage(path string, moreRow int) {
	browser := m.browser
	dir := browser.directories[path]
	end := min(dir.next+fileBrowserPageSize, len(dir.entries))
	if browser.restoringVisibility && browser.reveal != path && within(path, browser.reveal) {
		rel, _ := filepath.Rel(path, browser.reveal)
		name, _, _ := strings.Cut(rel, string(filepath.Separator))
		if i := slices.IndexFunc(dir.entries, func(entry os.DirEntry) bool { return entry.Name() == name }); i >= 0 {
			end = max(end, i+1)
		} else {
			browser.reveal = path
		}
	}
	m.appendBrowserEntries(path, end, moreRow)
}

func (m *AppModel) appendBrowserEntries(path string, end, moreRow int) {
	browser, tree := m.browser, &m.fileTree
	dir := browser.directories[path]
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
			if _, known := tree.collapsed[path]; !known {
				tree.collapsed[path] = true
			}
			if browser.reveal != "" && within(path, browser.reveal) {
				tree.collapsed[path] = false
			}
		} else {
			node := browserNode(path, false)
			node.symlink = entry.Type()&os.ModeSymlink != 0
			dir.node.children = append(dir.node.children, node)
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
	selectedMore := tree.cursor == moreRow && firstAdded != ""
	if selectedMore {
		browser.reveal = firstAdded
	}
	m.syncBrowserTree()
	if selectedMore && m.readOnly && m.fileTreeFocused() {
		m.previewBrowserRow(tree.rows[tree.cursor])
	}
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
	m.browser.step = 0
	if row.up {
		browser := m.browser
		browser.stepPath = ""
		browser.reveal = browser.root.path
		browser.root = browser.addDirectory(row.path, browser.root)
		browser.setSearchScope(row.path, m.rootMarkers)
		delete(m.fileTree.collapsed, row.path)
		m.syncBrowserTree()
		return
	}
	if row.more {
		m.appendBrowserPage(row.path, m.fileTree.cursor)
		return
	}
	m.browser.openPath, m.browser.focusFile = row.path, focusFile
	m.browser.stepPath = row.path
}

func (m *AppModel) previewBrowserRow(row treeRow) {
	if !row.browserFile() {
		return
	}
	browser := m.browser
	if browser.previewOrigin == nil {
		origin := viewVisit{}
		if m.hasCurrentVisit() {
			origin = m.currentViewVisit()
		}
		browser.previewOrigin = &origin
	}
	browser.previewPath = row.path
}

// Record the file or folder that was open before browsing the tree.
func (m *AppModel) acceptBrowserPreview(path string) bool {
	if m.browser == nil || m.browser.previewOrigin == nil {
		return false
	}
	if origin, ok := m.viewHistoryOrigin(); ok && (origin.folder != nil || origin.tab.path != path) {
		m.browsing.back = appendViewVisit(m.browsing.back, origin)
		m.browsing.forward = nil
	}
	return true
}

func (m AppModel) emptyBrowserHeader() string {
	return m.documentHeader(m.browser.root.path)
}

func (m AppModel) documentHeader(name string) string {
	path := m.paths.render(browserLabel(name), headerPathStyle, false, true)
	prefix := m.headerBreadcrumb()
	if prefix == "" || ansi.StringWidth(prefix)+4 > m.width {
		prefix = " "
	}
	title := prefix + truncateLeftToWidth(path, max(0, m.width-ansi.StringWidth(prefix)))
	padding := strings.Repeat(" ", max(0, m.width-ansi.StringWidth(title)))
	return m.renderReviewBar() + "\n" + inlineBackground(headerPathStyle, title+padding)
}

func (m AppModel) renderEmptyBrowser() (string, renderedScreenLayout) {
	width, height := max(0, m.contentPaneWidth()-2), m.contentViewport.Height()
	hint := "Select a file to view its contents here."
	if width < len(hint) {
		hint = "Select a file."
	}
	if width < len(hint) || height == 0 {
		hint = ""
	}
	body := lipgloss.NewStyle().Width(width).Height(height).
		Align(lipgloss.Center).PaddingTop(min(2, max(0, height-1))).
		Foreground(lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#427479"), lipgloss.Color("#78A3A7"))).
		Render(hint)
	return m.renderDocumentPane(body)
}

func (m AppModel) renderDocumentPane(body string, thumbs ...scrollThumb) (string, renderedScreenLayout) {
	title := m.renderHeader()
	pane := renderPane(m.renderTabBar(), body, m.paneBorder(contentPane), m.paneRail(contentPane), thumbs...)
	if m.sidebarVisible() {
		pane = lipgloss.JoinHorizontal(lipgloss.Top, pane, m.renderSidebarPane())
	}
	screen := lipgloss.JoinVertical(lipgloss.Left, title, pane)
	footerTop := lipgloss.Height(screen)
	footer, regions := m.renderFooterLayout(footerTop)
	screen = lipgloss.JoinVertical(lipgloss.Left, screen, footer)
	layout := renderedScreenLayout{footerKeys: regions.keys}
	layout.placeAll(regions.buttons)
	m.locateBarButtons(&layout, title, true)
	screen = m.renderISearchFrame(screen, footerTop, &layout)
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
