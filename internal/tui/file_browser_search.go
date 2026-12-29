package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/document"
)

type browserISearch struct {
	origin *viewVisit
	focus  pane
	scan   *browserSearchScan
	more   bool
}

func (s *browserISearch) hasSelection() bool {
	return s.origin != nil && s.origin.tab.selecting
}

type browserSearchScan struct {
	id        uint64
	after     string
	directory bool
	cancel    context.CancelFunc
}

type browserSearchResult struct {
	id   uint64
	path string
	doc  *document.Document
	page *viewFilePage
}

func (m *AppModel) startBrowserISearch(forward bool) {
	m.browser.openPath, m.browser.step = "", 0
	m.browsing.request++
	search := &browserISearch{focus: m.focused}
	state := isearchState{isearchOptions: m.isearch.isearchOptions, active: true, echoRows: m.footerHeight(), forward: forward, browser: search}
	if len(m.tabs) > 0 {
		origin := m.currentFileVisit()
		search.origin = &origin
		state.originTab = m.activeTab
		state.origin = lineRef{line: origin.tab.cursorLine, side: origin.tab.cursorSide}
	}
	m.isearch = state
	m.setISearchOriginColumn()
	m.focused = contentPane
	m.recalculateLayout()
	m.rebuildContent()
}

func (search *browserISearch) cancelScan() {
	if search.scan != nil {
		if search.scan.cancel != nil {
			search.scan.cancel()
		}
		search.scan = nil
	}
}

func (m *AppModel) scanBrowserSearch(after string) {
	m.scanBrowserSearchFrom(after, false)
}

func (m *AppModel) scanBrowserSearchFrom(after string, directory bool) {
	s := &m.isearch
	s.browser.cancelScan()
	m.browser.searchID++
	s.browser.scan = &browserSearchScan{id: m.browser.searchID, after: after, directory: directory}
	s.failing = false
}

func (m *AppModel) scanAfterSearchFile() {
	after := ""
	if len(m.tabs) > 0 {
		after = m.sourcePath(m.tab().path)
	}
	m.scanBrowserSearch(after)
}

func (m AppModel) isearchPagePrompt() bool {
	if m.isearch.browser == nil || !m.isearch.browser.more || len(m.tabs) == 0 {
		return false
	}
	page := m.tab().viewPage
	return page != nil && m.browsing.pendingPage != page
}

func (m *AppModel) offerISearchPage() bool {
	s := &m.isearch
	if s.browser == nil || !s.forward || len(m.tabs) == 0 || m.tab().viewPage == nil || s.re.timedOut.Load() {
		return false
	}
	s.browser.more = true
	return true
}

func (m *AppModel) answerISearchPageKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "y", "Y":
		return m.loadISearchPage()
	case "n", "N", "ctrl+c", "ctrl+g", "esc":
		m.skipISearchPage()
	}
	return nil
}

func (m *AppModel) loadISearchPage() tea.Cmd {
	if !m.isearchPagePrompt() {
		return nil
	}
	cmd := m.loadMoreViewFile(m.isearch.re)
	if cmd != nil {
		m.isearch.browser.more = false
	}
	return cmd
}

func (m *AppModel) skipISearchPage() {
	if !m.isearchPagePrompt() {
		return
	}
	s := &m.isearch
	s.browser.more = false
	if m.isearchAllFiles() {
		m.scanAfterSearchFile()
	} else {
		s.failing = true
	}
}

func (m *AppModel) startBrowserSearchScan() tea.Cmd {
	s := &m.isearch
	if !s.active || s.browser == nil || s.browser.scan == nil || s.browser.scan.cancel != nil {
		return nil
	}
	scan := s.browser.scan
	ctx, cancel := context.WithCancel(context.Background())
	scan.cancel = cancel
	return browserSearchCommand(ctx, cancel, m.browser, scan.after, scan.directory, s.forward, scan.id, *s)
}

func browserSearchCommand(ctx context.Context, cancel context.CancelFunc, browser *fileBrowser, after string, directory, forward bool, id uint64, state isearchState) tea.Cmd {
	query := isearchState{isearchOptions: state.isearchOptions, query: state.query, re: state.re}
	root, cache := browser.root.path, &browser.binarySearchFiles
	return func() tea.Msg {
		defer cancel()
		result := browserSearchResult{id: id}
		walkBrowserSearch(ctx, root, after, directory, forward, func(path string) bool {
			if query.re.timedOut.Load() {
				return true
			}
			if imagePath(path) || !regularFile(path) {
				return false
			}
			doc, page, unsupported, err := readViewDocumentWithCache(path, 0, cache)
			if err != nil || unsupported {
				return false
			}
			for _, line := range doc.Lines {
				if ctx.Err() != nil || query.re.timedOut.Load() {
					return true
				}
				if len(query.findMatches(displaySourceText(line))) > 0 {
					result.path, result.doc, result.page = path, doc, page
					return true
				}
			}
			return false
		})
		return result
	}
}

// Walk in the same depth-first order as an expanded tree, seeking directly to
// the current file's branch before reading entries on the requested side.
func walkBrowserSearch(ctx context.Context, root, after string, directory, forward bool, visit func(string) bool) {
	if directory && after == root && !forward {
		return
	}
	var anchor []string
	if after != "" && after != root && within(root, after) {
		rel, err := filepath.Rel(root, after)
		if err == nil {
			anchor = strings.Split(rel, string(filepath.Separator))
		}
	}
	step := 1
	if !forward {
		step = -1
	}
	var walk func(string, []string) bool
	walk = func(dir string, from []string) bool {
		if ctx.Err() != nil {
			return true
		}
		entries, _ := browserDirectoryEntries(dir)
		i := 0
		if !forward {
			i = len(entries) - 1
		}
		if len(from) > 0 {
			index, present := slices.BinarySearchFunc(entries, from[0], func(entry os.DirEntry, name string) int {
				return compareBrowserEntry(entry.Name(), entry.IsDir(), name, len(from) > 1 || directory)
			})
			if present && (len(from) > 1 || directory && forward) && walk(filepath.Join(dir, from[0]), from[1:]) {
				return true
			}
			i = index
			if present && forward {
				i++
			} else if !forward {
				i--
			}
		}
		for ; i >= 0 && i < len(entries); i += step {
			if ctx.Err() != nil {
				return true
			}
			entry := entries[i]
			path := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				if walk(path, nil) {
					return true
				}
			} else if visit(path) {
				return true
			}
		}
		return false
	}
	walk(root, anchor)
}

func (m *AppModel) finishBrowserSearch(result browserSearchResult) {
	if m.finishFolderBrowserSearch(result) {
		return
	}
	s := &m.isearch
	if !s.active || s.browser == nil || s.browser.scan == nil || s.browser.scan.id != result.id {
		return
	}
	s.browser.scan = nil
	if result.doc == nil {
		s.failing = true
		return
	}
	tab := m.newViewTab(result.path, result.doc)
	tab.viewPage = result.page
	matches := m.isearchTabMatches(&tab, 0)
	if len(matches) == 0 {
		m.scanBrowserSearch(result.path)
		return
	}
	match := matches[0]
	if !s.forward {
		match = matches[len(matches)-1]
	}
	m.replaceBrowserSearchTab(&tab)
	match.tab = m.activeTab
	m.isearchLand(match, true)
}

func (m *AppModel) replaceBrowserSearchTab(tab *FileTab) {
	var old []FileTab
	if tab != nil {
		old = m.installBrowserTab(*tab)
		if m.isearch.browser != nil {
			m.isearch.originTab = m.activeTab
		}
		m.browser.reveal = m.sourcePath(tab.path)
		m.refreshViewDocument(false)
	} else {
		old, m.tabs, m.activeTab = m.tabs, nil, 0
		m.focused = m.isearch.browser.focus
		m.recalculateLayout()
		m.rebuildContent()
		m.syncBrowserTree()
	}
	m.browser.searchRelease = tea.Batch(m.browser.searchRelease, m.releaseRetiredMarkdownImages(old))
}

func (m *AppModel) restoreBrowserSearchOrigin() {
	origin := m.isearch.browser.origin
	if origin == nil {
		if len(m.tabs) > 0 {
			m.replaceBrowserSearchTab(nil)
		}
		m.focused = m.isearch.browser.focus
		return
	}
	if len(m.tabs) == 0 || m.tab().path != origin.tab.path {
		m.replaceBrowserSearchTab(&origin.tab)
	}
	t := m.tab()
	t.cursorLine, t.cursorSide = origin.tab.cursorLine, origin.tab.cursorSide
	t.selecting, t.selectAnchor, t.selectSide = origin.tab.selecting, origin.tab.selectAnchor, origin.tab.selectSide
	t.blockSelection = origin.tab.blockSelection
	m.rebuildContent()
	m.contentViewport.SetYOffset(origin.tab.contentOffset)
}

func (m *AppModel) repeatBrowserISearch(forward bool) {
	s := &m.isearch
	if scan := s.browser.scan; scan != nil && forward == s.forward {
		return
	}
	s.browser.cancelScan()
	wrap := s.failing && forward == s.forward
	s.forward = forward
	if wrap {
		s.wrapped = true
		m.scanBrowserSearch("")
		return
	}
	matches := m.isearchMatches()
	if !s.found {
		if s.folderOrigin != nil {
			m.scanBrowserSearchFrom(s.folderOrigin.visit.folder.target.dir, true)
			return
		}
		if match, ok := m.firstFromOrigin(matches, forward); ok {
			m.isearchLand(match, true)
			return
		}
	} else if forward {
		for _, candidate := range matches {
			if s.match.before(candidate) {
				m.isearchLand(candidate, true)
				return
			}
		}
	} else {
		for i := len(matches) - 1; i >= 0; i-- {
			if matches[i].before(s.match) {
				m.isearchLand(matches[i], true)
				return
			}
		}
	}
	if m.offerISearchPage() {
		return
	}
	m.scanAfterSearchFile()
}
