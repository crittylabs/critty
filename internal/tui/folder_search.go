package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

// A folder is searched locally first. Its index is never part of the file
// scan, including when that scan wraps or changes direction.
type folderISearch struct {
	visit     viewVisit
	requested bool
	after     string // resume after a raw match missing from the rendered document
	scan      *browserSearchScan
}

type folderSearchOrigin struct {
	visit    viewVisit
	preview  folderPreview
	previous *viewVisit
	tab      int
}

func (m *AppModel) startFolderISearch(forward bool) {
	p := m.folder.pane
	if m.browser != nil {
		m.browser.openPath, m.browser.step = "", 0
		m.browsing.request++
	}
	p.isearch.isearchOptions = m.isearch.isearchOptions
	p.startISearch(forward)
	p.isearch.folderStart = &folderISearch{visit: m.currentViewVisit()}
}

func (s *isearchState) cancelFolderScan() {
	if folder := s.folderStart; folder != nil {
		if folder.scan != nil {
			folder.scan.cancel()
			folder.scan = nil
		}
		folder.requested = false
		folder.after = ""
	}
}

func (m *AppModel) requestFolderSearch(wrap bool) {
	s := &m.isearch
	s.folderStart.requested = true
	s.wrapped = wrap
	s.failing = false
	m.countISearch()
	m.refreshISearchContent()
}

func (m *AppModel) prepareFolderSearch() tea.Cmd {
	p := m.folder.pane
	if p == nil || !p.isearch.active || p.isearch.folderStart == nil {
		return nil
	}
	s := &p.isearch
	m.isearch.allFiles = s.allFiles
	folder := s.folderStart
	if !folder.requested || s.editing || m.pendingFolderReviewSearchFile() >= 0 {
		return nil
	}
	folder.requested = false
	if m.browser == nil {
		m.searchReviewFromFolder(p)
		return nil
	}
	after, directory := folder.after, false
	if after == "" && !s.wrapped {
		after, directory = m.folder.target.dir, true
	}
	m.browser.searchID++
	ctx, cancel := context.WithCancel(context.Background())
	folder.scan = &browserSearchScan{id: m.browser.searchID, after: after, cancel: cancel}
	return browserSearchCommand(ctx, cancel, m.browser.root.path, after, directory, s.forward, folder.scan.id, *s)
}

func (m *AppModel) finishFolderBrowserSearch(result browserSearchResult) bool {
	p := m.folder.pane
	if p == nil || !p.isearch.active || p.isearch.folderStart == nil {
		return false
	}
	s := &p.isearch
	folder := s.folderStart
	if folder.scan == nil || folder.scan.id != result.id {
		return false
	}
	folder.scan = nil
	if result.doc == nil {
		s.failing = true
		return true
	}
	tab := m.newViewTab(result.path, result.doc)
	tab.viewPage = result.page
	search := *m
	search.isearch = *s
	matches := search.isearchTabMatches(&tab, 0)
	if len(matches) == 0 {
		// The file has raw matches but none in its displayed document.
		folder.after = result.path
		folder.requested = true
		return true
	}
	match := matches[0]
	if !s.forward {
		match = matches[len(matches)-1]
	}
	origin, state := m.leaveFolderSearch(p)
	old := m.installBrowserTab(tab)
	m.browser.searchRelease = tea.Batch(m.browser.searchRelease, m.releaseRetiredMarkdownImages(old))
	m.browser.reveal = result.path
	m.refreshViewDocument(false)
	match.tab = m.activeTab
	m.adoptFolderSearch(origin, state, match)
	return true
}

func (m *AppModel) pendingFolderReviewSearchFile() int {
	p := m.folder.pane
	if m.browser != nil || p == nil || !p.isearch.active || p.isearch.folderStart == nil || !p.isearch.folderStart.requested {
		return -1
	}
	for i, tab := range m.tabs {
		if tab.searchFile && tab.pinned && tab.doc == nil && tab.loadErr == nil {
			return i
		}
	}
	return -1
}

// The folder's position is between tabs. No match in the generated index
// participates in this comparison, even when revising the query.
func firstFromFolder(matches []isearchMatch, index int, forward bool) (isearchMatch, bool) {
	if forward {
		for _, match := range matches {
			if match.tab >= index {
				return match, true
			}
		}
	} else {
		for i := len(matches) - 1; i >= 0; i-- {
			if matches[i].tab < index {
				return matches[i], true
			}
		}
	}
	return isearchMatch{}, false
}

func (m *AppModel) searchReviewFromFolder(p *AppModel) {
	s := &p.isearch
	start, end, step := min(m.folder.target.index, len(m.tabs)), len(m.tabs), 1
	if !s.forward {
		start, end, step = start-1, -1, -1
	}
	if s.wrapped {
		if s.forward {
			start = 0
		} else {
			start = len(m.tabs) - 1
		}
	}
	search := *m
	search.isearch = *s
	for i := start; i != end; i += step {
		tab := &m.tabs[i]
		if tab.searchFile && !tab.pinned {
			continue
		}
		matches := search.isearchTabMatches(tab, i)
		if len(matches) == 0 {
			continue
		}
		match := matches[0]
		if !s.forward {
			match = matches[len(matches)-1]
		}
		origin, state := m.leaveFolderSearch(p)
		m.selectTab(i)
		m.adoptFolderSearch(origin, state, match)
		return
	}
	s.failing = true
}

func (m *AppModel) leaveFolderSearch(p *AppModel) (*folderSearchOrigin, isearchState) {
	state := p.isearch
	origin := &folderSearchOrigin{visit: state.folderStart.visit, preview: m.folder, tab: m.activeTab}
	if m.browser != nil && len(m.tabs) > 0 {
		visit := m.currentFileVisit()
		origin.previous = &visit
	}
	// Keep a restorable snapshot with no live image handles.
	p.endISearch(true, false)
	snapshot := *p
	snapshot.tabs = []FileTab{origin.visit.tab}
	snapshot.isearch = isearchState{isearchOptions: state.isearchOptions}
	origin.preview.pane = &snapshot
	state.folderStart = nil
	m.folder = folderPreview{}
	m.focused = contentPane
	return origin, state
}

func (m *AppModel) adoptFolderSearch(origin *folderSearchOrigin, state isearchState, match isearchMatch) {
	m.isearch.isearchOptions = state.isearchOptions
	m.startISearch(state.forward)
	m.isearch.folderOrigin = origin
	m.isearch.query, m.isearch.history, m.isearch.ring = state.query, state.history, state.ring
	m.isearch.re, m.isearch.wrapped = state.re, state.wrapped
	m.isearchLand(match, true)
	// A file-only search starts at this match. Multi-file query edits use
	// the original directory boundary, and cancellation restores its view.
	m.isearch.origin = match.ref
	m.isearch.originColumn = match.start
	if !state.forward {
		m.isearch.originColumn = match.end
	}
	if m.isearch.browser != nil {
		visit := m.currentFileVisit()
		m.isearch.browser.origin = &visit
	}
}

func (m *AppModel) restoreFolderSearchOrigin(origin *folderSearchOrigin) {
	if m.browser == nil {
		m.selectTab(origin.tab)
	}
	if target := m.folderHistoryTarget(origin.visit.folder.target); target != nil {
		m.focusDirectory(target.path)
		m.folder = origin.preview
		m.folder.target = target
		m.focused = origin.visit.folder.focus
		m.layoutFolderPreview()
		m.folder.pane.contentViewport.SetYOffset(origin.visit.tab.contentOffset)
	}
}
