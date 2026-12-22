package tui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/review"
)

type reviewSearchScope struct {
	root, revision string
	index          bool
}

func sameReviewSearchScope(a, b *reviewSearchScope) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (m AppModel) canProjectSearch() bool {
	return m.browser != nil || m.reviewSearchScope() != nil
}

func (m AppModel) reviewSearchScope() *reviewSearchScope {
	if m.source == nil || m.patch != nil || !m.multiFile {
		return nil
	}
	root := m.paths.repositoryRoot(m.paths.cwd)
	if root == "" {
		return nil
	}
	scope := &reviewSearchScope{root: root}
	switch m.source.Scope {
	case "staged":
		scope.index = true
	case "range":
		if !gitpkg.FullCommitID(m.source.Head) {
			return nil
		}
		scope.revision = m.source.Head
	}
	return scope
}

// Search the same Git input as the review without touching the checkout.
func (s *projectSearch) gitReviewSearch(ctx context.Context, cancel context.CancelFunc, query string, filters projectScope) tea.Cmd {
	review, id := *s.review, s.request
	args := []string{"-c", "color.grep.filename=normal", "-c", "color.grep.lineNumber=normal",
		"-c", "color.grep.separator=normal", "-c", "color.grep.selected=normal",
		"-c", "color.grep.match=bold red", "grep", "--color=always", "-I", "-z", "-n", "--full-name", "--no-textconv"}
	switch s.mode {
	case isearchRegexp:
		args = append(args, "-E")
	case isearchWord:
		args = append(args, "-F", "-w")
	default:
		args = append(args, "-F")
	}
	if !s.caseSensitive(query) {
		args = append(args, "-i")
	}
	switch {
	case review.index:
		args = append(args, "--cached")
	case review.revision == "":
		args = append(args, "--untracked")
		if filters.includeIgnored {
			args = append(args, "--no-exclude-standard")
		} else {
			args = append(args, "--exclude-standard")
		}
	}
	args = append(args, "-e", query)
	if review.revision != "" {
		args = append(args, review.revision)
	}
	args = append(args, "--")
	return func() tea.Msg {
		defer cancel()
		result := projectResults{id: id}
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = review.root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			result.setSearchError(err)
			return result
		}
		err = result.readGitMatches(bufio.NewReader(out), review.revision, filters)
		if err == nil && filters.includeIgnored && !review.index && review.revision == "" && ctx.Err() == nil {
			result.classifyIgnoredReviewHits(ctx, review.root)
		}
		if err != nil || result.status != "" {
			cancel()
		}
		waitErr := cmd.Wait()
		if err == nil && result.status == "" && ctx.Err() == nil && waitErr != nil && cmd.ProcessState.ExitCode() != 1 {
			err = waitErr
			if message := strings.TrimSpace(stderr.String()); message != "" {
				err = errors.New(message)
			}
		}
		result.setSearchError(err)
		return result
	}
}

func (r *projectResults) classifyIgnoredReviewHits(ctx context.Context, root string) {
	if len(r.hits) == 0 {
		return
	}
	var paths []string
	for _, hit := range r.hits {
		if len(paths) == 0 || paths[len(paths)-1] != hit.path {
			paths = append(paths, hit.path)
		}
	}
	ignored, err := gitpkg.IgnoredPathsIn(ctx, root, paths)
	if err != nil {
		return
	}
	r.ignored = make(map[string]bool, len(paths))
	for _, path := range paths {
		r.ignored[filepath.Join(root, path)] = ignored[path]
	}
}

func (r *projectResults) readGitMatches(reader *bufio.Reader, revision string, filters projectScope) error {
	patterns := grepTypePatterns(filters.labels)
	for {
		path, err := reader.ReadString(0)
		if err == io.EOF && path == "" {
			return nil
		}
		if err != nil {
			return err
		}
		number, err := reader.ReadString(0)
		if err != nil {
			return err
		}
		body, err := reader.ReadString('\n')
		if err != nil && (err != io.EOF || body == "") {
			return err
		}
		path = strings.TrimSuffix(path, "\x00")
		if revision != "" {
			path = strings.TrimPrefix(path, revision+":")
		}
		if !filepath.IsLocal(path) || imagePath(path) || !projectGlobMatches(filters.glob, path) ||
			slices.ContainsFunc(strings.Split(path, "/"), projectExcludedName) {
			continue
		}
		if len(filters.labels) > 0 && !slices.ContainsFunc(patterns, func(pattern string) bool {
			match, _ := filepath.Match(pattern, filepath.Base(path))
			return match
		}) {
			continue
		}
		line, err := strconv.Atoi(strings.TrimSuffix(number, "\x00"))
		if err != nil {
			return fmt.Errorf("unexpected Git search output: %w", err)
		}
		text, matches := grepMatches(strings.ReplaceAll(strings.TrimRight(body, "\r\n"), "\x1b[1;31m", "\x1b[01;31m"))
		r.hits = append(r.hits, projectHit{filepath.FromSlash(path), text, line, matches})
		if len(r.hits) >= 1000 {
			r.status = "First 1000 lines"
			return nil
		}
	}
}

// Search results with discussions remain available even if manually unpinned.
func (m *AppModel) syncReviewSearchFiles(paths []string) tea.Cmd {
	wanted := make(map[string]bool, len(paths))
	for _, path := range paths {
		wanted[path] = true
	}
	active := ""
	if len(m.tabs) > 0 {
		active = m.tab().path
	}
	var retired []FileTab
	m.tabs = slices.DeleteFunc(m.tabs, func(tab FileTab) bool {
		if tab.searchFile && !tab.pinned && !wanted[tab.path] && len(tab.state.Comments) == 0 {
			retired = append(retired, tab)
			return true
		}
		return false
	})
	existing := make(map[string]bool, len(m.tabs))
	m.activeTab = 0
	for i, t := range m.tabs {
		if t.path == active {
			m.activeTab = i
		}
		if t.attachment == nil {
			existing[m.sourcePath(t.path)] = true
		}
	}
	for _, path := range paths {
		if !existing[path] {
			m.tabs = append(m.tabs, m.newReviewReference(path, *m.search.review, nil))
		}
	}
	m.fileTree.syncedTab = -1
	m.updateCommentSidebar()
	m.rebuildContent()
	return m.releaseRetiredMarkdownImages(retired)
}

func (m *AppModel) newReviewReference(path string, scope reviewSearchScope, doc *document.Document) FileTab {
	tab := m.newViewTab(path, doc)
	tab.outsideChanges, tab.searchFile = true, true
	tab.searchScope = scope
	tab.state.Comments = m.sessionComments(path)
	tab.pinned = len(tab.state.Comments) != 0
	if m.comparison.active() {
		tab.commitSHA, tab.commitBase = m.source.Head, m.comparisonBase()
	}
	return tab
}

func (tab *FileTab) referenceSnapshot() review.SnapshotFile {
	source := tab.searchScope.revision
	if tab.searchScope.index {
		source = "index"
	} else if source == "" {
		source = "worktree"
	}
	return review.SnapshotFile{Content: tab.doc.Content, OutsideScope: true, Reference: source}
}

func (m *AppModel) saveReferenceSnapshot(tab *FileTab) {
	if tab.doc == nil || len(tab.state.Comments) == 0 {
		return
	}
	path := review.NormalizePath(tab.path)
	round := &m.session.CJ.RoundState
	if previous, ok := round.Files[path]; ok && (!previous.OutsideScope || previous.Reference != "") {
		return
	}
	if round.Files == nil {
		round.Files = make(map[string]review.SnapshotFile)
	}
	round.Files[path] = tab.referenceSnapshot()
}

func (m *AppModel) closeProjectSearch() tea.Cmd {
	s := m.search
	s.stop()
	s.reviewOpen, s.reviewFilesDirty = false, false
	m.sidebarView = filesView
	if s.review != nil {
		s.paths, s.hits, s.entries = nil, nil, nil
		return m.syncReviewSearchFiles(nil)
	}
	m.updateCommentSidebar()
	m.rebuildContent()
	return nil
}

type reviewSearchFileLoaded struct {
	path  string
	scope reviewSearchScope
	doc   *document.Document
	err   error
}

func (scope reviewSearchScope) read(path string) reviewSearchFileLoaded {
	msg := reviewSearchFileLoaded{path: path, scope: scope}
	relative, err := filepath.Rel(scope.root, path)
	if err != nil || !filepath.IsLocal(relative) {
		msg.err = fmt.Errorf("file is outside the review worktree")
		return msg
	}
	if scope.revision == "" && !scope.index {
		if !regularFile(path) {
			msg.err = fmt.Errorf("not a regular file: %s", path)
		} else {
			msg.doc, msg.err = document.Load(path)
		}
		return msg
	}
	cmd := exec.Command("git", "show", "--no-textconv", scope.revision+":"+filepath.ToSlash(relative), "--")
	cmd.Dir = scope.root
	content, err := cmd.Output()
	if err != nil {
		msg.err = fmt.Errorf("read %s from Git: %w", relative, err)
	} else {
		msg.doc = document.FromContent(path, content)
	}
	return msg
}

func (m *AppModel) prepareReviewSearchFile() tea.Cmd {
	var cleanup tea.Cmd
	if s := m.search; s != nil && s.reviewFilesDirty && !m.isearch.active {
		s.reviewFilesDirty = false
		cleanup = m.syncReviewSearchFiles(s.paths)
	}
	if len(m.tabs) == 0 {
		return cleanup
	}
	index := m.activeTab
	if pending := m.pendingReviewISearchFile(); pending >= 0 {
		index = pending
	} else if pending := m.pendingFolderReviewSearchFile(); pending >= 0 {
		index = pending
	}
	tab := &m.tabs[index]
	if !tab.searchFile || tab.doc != nil || tab.loadErr != nil || tab.searchLoading {
		return cleanup
	}
	tab.searchLoading = true
	path, scope := tab.path, tab.searchScope
	return tea.Batch(cleanup, func() tea.Msg { return scope.read(path) })
}

func (m *AppModel) finishReviewSearchFile(msg reviewSearchFileLoaded) {
	index := m.browserTabIndex(msg.path)
	if index < 0 {
		return
	}
	tab := &m.tabs[index]
	if !tab.searchFile || tab.searchScope != msg.scope || tab.doc != nil {
		return
	}
	waiting := m.pendingReviewISearchFile() >= 0
	tab.searchLoading = false
	tab.doc, tab.loadErr = msg.doc, msg.err
	if index == m.activeTab {
		m.rebuildContent()
		m.updateCommentSidebar()
	}
	if waiting && m.pendingReviewISearchFile() < 0 {
		m.isearchFromOrigin()
	}
}

// A review searches pinned references and the file where isearch started.
// Leave the query in place while the required reference files are loading.
func (m *AppModel) pendingReviewISearchFile() int {
	s := &m.isearch
	if !s.active || s.target != searchFiles || s.query == "" || s.editing || s.invalid || m.browser != nil {
		return -1
	}
	all := m.isearchAllFiles()
	for i, t := range m.tabs {
		if t.searchFile && t.doc == nil && t.loadErr == nil && (i == s.originTab || all && t.pinned) {
			return i
		}
	}
	return -1
}

func (m *AppModel) reviewSearchTabIndex(path string) int {
	return slices.IndexFunc(m.tabs, func(tab FileTab) bool {
		return tab.attachment == nil && m.sourcePath(tab.path) == path
	})
}

func (m *AppModel) previewReviewSearchHit(p projectPreview, path string) tea.Cmd {
	i := m.reviewSearchTabIndex(path)
	if i < 0 {
		return nil
	}
	tab := &m.tabs[i]
	if tab.doc != nil && (!tab.searchFile || len(tab.state.Comments) != 0 || tab.doc.HasLine(p.hit.line) && tab.doc.LineAt(p.hit.line) == p.hit.text) {
		p.doc = tab.doc
		m.showReviewSearchHit(p)
		return nil
	}
	scope := *m.search.review
	return func() tea.Msg {
		msg := scope.read(path)
		p.doc, p.err = msg.doc, msg.err
		return p
	}
}

func (m *AppModel) showReviewSearchHit(p projectPreview) {
	path := filepath.Join(m.search.root, p.hit.path)
	i := m.reviewSearchTabIndex(path)
	if i < 0 || p.doc == nil || !p.doc.HasLine(p.hit.line) {
		m.search.status = "Match is outside the displayed revision"
		return
	}
	if p.doc.LineAt(p.hit.line) != p.hit.text {
		m.search.status = "File changed"
		return
	}
	m.activateTab(i)
	tab := m.tab()
	if tab.searchFile && tab.doc != p.doc {
		tab.resetHighlightCache()
		tab.markdown = nil
		tab.doc, tab.viewPage, tab.loadErr = p.doc, p.page, nil
	}
	tab.cursorLine, tab.cursorSide = p.hit.line, ""
	tab.cursorOnAnnotation, tab.cursorOnForm = false, false
	m.sourceJump = sourceJumpHighlight{}
	if len(p.hit.matches) > 0 && p.doc.LineAt(p.hit.line) == p.hit.text {
		match := p.hit.matches[0]
		m.sourceJump = sourceJumpHighlight{path: tab.path, text: p.hit.text, line: p.hit.line, start: match.Start, end: match.End}
	}
	m.rebuildContent()
	m.updateCommentSidebar()
	m.positionSourceJump(jumpToLine)
}
