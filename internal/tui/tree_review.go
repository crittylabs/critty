package tui

import (
	"path/filepath"
	"slices"
	"sort"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/review"
)

func (m AppModel) treeReview() bool {
	return m.browser != nil && m.session != nil && m.session.Meta.Mode == "tree"
}

func (m AppModel) canStartTreeReview() bool {
	return m.readOnly && m.browser != nil && m.browser.directory
}

// TreeReviewStart carries the viewer's location and pins into a saved review.
type TreeReviewStart struct {
	Root, Path string
	Line       int
	Pins       []string
}

func (m AppModel) TreeReviewRequest() TreeReviewStart {
	var request TreeReviewStart
	if !m.startTreeReview {
		return request
	}
	request.Root = m.browser.root.path
	for _, tab := range m.tabs {
		if tab.pinned {
			request.Pins = append(request.Pins, tab.path)
		}
	}
	view := &m
	if m.folder.pane != nil && m.focused == contentPane {
		view = m.folder.pane
	}
	if len(view.tabs) == 0 {
		return request
	}
	tab := view.tab()
	if !viewableFile(tab.path) || (!within(request.Root, tab.path) && !tab.pinned) {
		return request
	}
	request.Path = tab.path
	if tab.doc != nil && tab.doc.HasLine(tab.cursorLine) {
		request.Line = tab.markdownOrigin(tab.cursorLine).source
		if tab.markdownBreak > 0 && request.Line >= tab.markdownBreak {
			request.Line = 0
		}
	}
	return request
}

func (m *AppModel) addTreeReviewTabs() {
	pins := m.session.CJ.RoundState.TreePins
	pinned := make(map[string]bool, len(pins))
	for _, path := range pins {
		pinned[path] = true
	}
	var discussions []string
	for path, file := range m.session.CJ.Files {
		if len(file.Comments) != 0 && !m.roundAttachmentPaths[path] && !pinned[path] {
			discussions = append(discussions, path)
		}
	}
	sort.Strings(discussions)
	for _, path := range slices.Concat(pins, discussions) {
		abs := m.sourcePath(path)
		if i := m.browserTabIndex(abs); i >= 0 {
			m.tabs[i].pinned = pinned[path]
			continue
		}
		tab := m.newViewTab(abs, nil)
		tab.pinned = pinned[path]
		if !viewableFile(abs) {
			tab.outsideChanges = true
			if snapshot, ok := m.session.CJ.RoundState.Files[path]; ok {
				tab.doc = document.FromContent(abs, []byte(snapshot.Content))
				tab.doc.Symlink = snapshot.Symlink
				if snapshot.Symlink {
					tab.isBinary = false
				}
			}
		}
		m.tabs = append(m.tabs, tab)
	}
}

func (t *FileTab) treeReviewSnapshot() review.SnapshotFile {
	snapshot := review.SnapshotFile{Partial: t.viewPage != nil || t.doc == nil, Symlink: t.symlinkSide(false)}
	if t.doc != nil && !t.isBinary {
		snapshot.Content = t.originalMarkdownDocument().Content
	}
	return snapshot
}

func (m *AppModel) restoreTreeReviewTab(tab *FileTab) {
	path := review.NormalizePath(tab.path)
	tab.state.Comments = m.sessionComments(path)
	previous, exists := m.session.CJ.RoundState.Files[path]
	if len(tab.state.Comments) == 0 || !exists || tab.doc == nil {
		return
	}
	next := tab.treeReviewSnapshot()
	if previous == next {
		return
	}
	if err := m.session.Update(func(s *review.Session) error {
		previous, exists := s.CJ.RoundState.Files[path]
		if !exists || previous == next {
			return nil
		}
		comments := s.FileComments(path)
		if previous.Partial || next.Partial {
			comments = review.CarryForwardPartial(comments, previous.Content != next.Content, review.Now())
		} else {
			comments = review.CarryForwardFile(comments, previous.Content, next.Content, review.Now())
		}
		s.SetFileComments(path, "", comments)
		s.CJ.RoundState.Files[path] = next
		return nil
	}); err != nil {
		m.err = err
		return
	}
	tab.state.Comments = m.sessionComments(path)
}

func (m AppModel) canCommentOnTreeFile(tab *FileTab) bool {
	if !m.treeReview() || tab.attachment != nil || tab.path == overallCommentsPath {
		return true
	}
	return m.treeReviewContains(tab.path)
}

func (m AppModel) treeReviewContains(path string) bool {
	if isSymlink(path) {
		path = filepath.Dir(path)
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	root, err := filepath.EvalSymlinks(m.browser.root.path)
	return err == nil && within(root, path)
}

func (m AppModel) treeReviewLastLine(path string) int {
	line := 0
	if m.treeReview() {
		for _, c := range m.session.FileComments(path) {
			line = max(line, c.EndAt())
		}
	}
	return line
}
