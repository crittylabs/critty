package tui

import (
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/document"
)

type documentsLoadedMsg struct {
	documents       map[string]*document.Document
	viewPages       map[string]*viewFilePage
	unsupportedView string
}

type errMsg struct {
	err error
}

func (m AppModel) finishDocumentsLoad(msg documentsLoadedMsg) (tea.Model, tea.Cmd) {
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.isBinary || t.outsideChanges {
			continue
		}
		if t.isDeleted {
			t.doc = &document.Document{Path: t.path}
		} else {
			t.doc = msg.documents[t.path]
			t.viewPage = msg.viewPages[t.path]
		}
	}
	if err := m.restoreRound(); err != nil {
		m.err = err
		return m, nil
	}
	// Load existing review comments for each tab.  Syntax
	// highlighting dominates startup for large files, so source tabs are
	// highlighted concurrently; Markdown parsing stays on this goroutine.
	for i := range m.tabs {
		t := &m.tabs[i]
		t.state = &fileReview{Comments: m.sessionComments(t.path)}
	}
	var wg sync.WaitGroup
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.isBinary || t.outsideChanges {
			continue
		}
		if t.markdownFile() {
			t.ensureHighlightCache()
			continue
		}
		wg.Go(t.ensureHighlightCache)
	}
	wg.Wait()
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.isBinary || t.outsideChanges {
			continue
		}
		if t.isDeleted || m.patch != nil || m.alternateDiff(t) {
			if lines := m.visualLines(t); len(lines) > 0 {
				t.cursorLine, t.cursorSide = lines[0].line, lines[0].side
			}
		}
	}

	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
	m.focusStartupLocation()
	var openCmd tea.Cmd
	if msg.unsupportedView != "" {
		openCmd = m.openLocalApplication(msg.unsupportedView, msg.unsupportedView)
	}
	m.focusNewReply()
	cmd := m.resumeEditorDraft()
	return m, tea.Batch(openCmd, cmd)
}
