package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/review"
)

type commitLoad struct {
	commitSpan
	filePath   string
	draft      *editorDraft
	focusPanel bool
}

type commitLoadedMsg struct {
	request *commitLoad
	commits []gitpkg.Commit
	model   AppModel
	docs    documentsLoadedMsg
	details []gitpkg.CommitDetails
	err     error
}

func (m *AppModel) stepCommit(step int) tea.Cmd {
	span := m.comparison.commitSpan
	if m.commitRequest != nil {
		span = m.commitRequest.commitSpan
	}
	index := span.index + step
	if step > 0 {
		index = span.last + step
	}
	if index < 0 {
		return m.flashError("No newer commit in this range.")
	}
	if index >= len(m.comparison.commits) {
		return m.flashError("No older commit in this range.")
	}
	return m.selectCommit(index)
}

func (m *AppModel) selectCommit(index int) tea.Cmd {
	return m.selectCommitSpan(singleCommit(index))
}

func (m *AppModel) selectCommitSpan(span commitSpan) tea.Cmd {
	parent := m.reviewModel()
	source := parent.source
	loadRemote := parent.comparison.loadRemote
	commits := m.comparison.commits
	if m.comparison.active() && m.comparison.commitSpan == span {
		m.commitRequest = nil
		return nil
	}
	request := &commitLoad{commitSpan: span}
	m.commitRequest = request
	showLines := !m.hideLineNumbers
	cfg := AppConfig{ReadOnly: true, Syntax: m.syntax, NerdFonts: bool(m.icons),
		LineNumbers: &showLines, RootMarkers: m.rootMarkers, Applications: m.applications,
		Project: m.project, GitProject: m.gitProject, Branch: m.branch,
		HideBranch: m.hideBranch, Topic: m.topic, Version: m.version, MaxWrapWidth: m.maxWrapWidth, MaxFrontmatterLines: m.maxFrontmatterLines, Split: m.split}
	return func() tea.Msg {
		result := commitLoadedMsg{request: request, commits: commits}
		if span.index < 0 || span.index > span.last || span.last >= len(commits) {
			result.err = fmt.Errorf("no commits on the head side of this range")
			return result
		}
		c := commits[span.index]
		if loadRemote != nil {
			if span.index != span.last {
				result.err = fmt.Errorf("select one GitHub commit at a time")
				return result
			}
			patch, details, err := loadRemote(c.ID)
			if err != nil {
				result.err = err
				return result
			}
			cfg.Patch = patch
			if files := parent.revisionFiles; files != nil {
				cfg.RevisionFiles = &gitpkg.RevisionFiles{Directory: files.Directory, Base: details.Parent, Head: c.ID}
			}
			result.details = []gitpkg.CommitDetails{details}
			return result.loadModel(patch.Changes(), "", cfg)
		}
		if source == nil {
			result.err = fmt.Errorf("commit source is unavailable")
			return result
		}
		selected, err := gitpkg.ResolveCommit(commits[span.last].ID)
		if err != nil {
			result.err = err
			return result
		}
		// Include the oldest checked commit by using its first parent as the base.
		if span.index != span.last {
			selected.Head = c.ID
			selected.Range = selected.Base + ".." + selected.Head
		}
		selected.TextconvDrivers = source.TextconvDrivers
		files, err := selected.Files()
		if err != nil {
			result.err = err
			return result
		}
		result.details, result.err = gitpkg.ReadCommitDetails(commits[span.index : span.last+1])
		if result.err != nil {
			return result
		}
		cfg.Source = &selected
		return result.loadModel(files, selected.Base, cfg)
	}
}

func (result commitLoadedMsg) loadModel(files []gitpkg.FileChange, base string, cfg AppConfig) commitLoadedMsg {
	result.model = newCodeReviewApp(files, base, cfg)
	switch loaded := result.model.loadDocuments()().(type) {
	case documentsLoadedMsg:
		result.docs = loaded
	case errMsg:
		result.err = loaded.err
	}
	return result
}

func (m *AppModel) finishCommitLoad(msg commitLoadedMsg) tea.Cmd {
	if m.commitRequest != msg.request {
		return nil
	}
	m.commitRequest = nil
	if msg.err != nil {
		if msg.request.draft != nil {
			return m.keepUnmatchedDraft(msg.err.Error())
		}
		return m.flashError(headerLabel(msg.err.Error()))
	}
	parent := m.comparison.review
	if parent == nil {
		saved := *m
		parent = &saved
	}
	next := msg.model
	next.width, next.height = m.width, m.height
	next.paneSizes = m.paneSizes
	next.access = m.access
	next.remoteImages, next.math, next.mermaid, next.svg = m.remoteImages, m.math, m.mermaid, m.svg
	next.images = m.images
	next.searchHistory = m.searchHistory
	next.notice = m.notice
	next.hideLineNumbers, next.split, next.ignoreWhitespace = m.hideLineNumbers, m.split, m.ignoreWhitespace
	comparison := commitComparison{review: parent, commits: msg.commits, commitSpan: msg.request.commitSpan, log: &commitLog{details: msg.details}}
	model, _ := next.updateMessage(msg.docs)
	loaded := model.(AppModel)
	if m.focused == commitPane {
		loaded.focused = commitPane
		comparison.previousFocus = m.comparison.previousFocus
	} else if msg.request.focusPanel {
		comparison.previousFocus = loaded.focused
		loaded.focused = commitPane
	}
	*m = loaded
	m.comparison = comparison
	if parent.comparison.loadRemote == nil {
		m.readOnly, m.session, m.author = parent.readOnly, parent.session, parent.author
		m.newFeedback = parent.newFeedback
		for i := range m.tabs {
			m.tabs[i].commitSHA = m.source.Head
			m.tabs[i].commitBase = m.comparisonBase()
		}
		m.refreshSavedComments()
	}
	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
	if m.ignoreWhitespace {
		m.ignoreWhitespace = false
		m.toggleWhitespace()
	}
	if msg.request.filePath != "" {
		m.focusCommitFile(msg.request.filePath)
	}
	if msg.request.draft != nil {
		return m.reopenEditor(msg.request.draft)
	}
	return nil
}

func (m *AppModel) leaveCommit() {
	m.commitRequest = nil
	parent := m.comparison.review
	if parent == nil {
		return
	}
	width, height := m.width, m.height
	sizes := m.paneSizes
	parent.comparison.commitSpan = singleCommit(m.comparison.index)
	*m = *parent
	m.width, m.height = width, height
	m.paneSizes = sizes
	m.paneResize = paneResizeDrag{}
	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
}

func (m *AppModel) comparisonBase() string {
	if m.comparison.index != m.comparison.last {
		return m.source.Base
	}
	return ""
}

// A commit tab only edits threads authored on its comparison. Preserve other threads,
// including concurrent replies merged by Session.Save.
func mergeCommitThreads(stored, selected []review.Comment, tab *FileTab) []review.Comment {
	var result []review.Comment
	for _, c := range stored {
		if !tab.matchesCommit(c) {
			result = append(result, c)
		}
	}
	return append(result, selected...)
}
