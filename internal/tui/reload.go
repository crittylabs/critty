package tui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

type reloadState struct {
	context       context.Context
	watcher       *sourceWatcher
	watch         bool
	epoch         uint64
	request       uint64
	busy          bool
	pending       bool
	editorPending bool
	dirty         bool
	fingerprint   string
	err           error
}

type reloadMsg struct {
	request     uint64
	epoch       uint64
	automatic   bool
	editor      bool
	fingerprint string
	model       *AppModel
	err         error
}

func (m AppModel) frozenDocument() bool {
	return m.session != nil && m.session.Meta.Mode == "plan"
}

func (m AppModel) canReload() bool {
	if m.comparison.active() {
		return false
	}
	if m.patch == nil && !m.frozenDocument() {
		return true
	}
	for _, d := range m.attachments {
		if !d.Removed && d.Source != "" {
			return true
		}
	}
	return false
}

// CanWatch reports whether at least one review input has a live source.
func (m AppModel) CanWatch() bool {
	return m.prCheck.check != nil || m.canWatchSources()
}

func (m AppModel) canWatchSources() bool {
	if m.patch == nil && !m.frozenDocument() && (m.source == nil || m.source.Scope != "range") {
		return true
	}
	for _, d := range m.attachments {
		if !d.Removed && d.Source != "" {
			return true
		}
	}
	return false
}

func (m AppModel) reloadBlocked() bool {
	return m.exitMenu != nil || m.modal != noModal || m.isearch.active || m.search != nil && m.search.reviewOpen ||
		m.textSelection.dragging || m.hasTextSelection() ||
		len(m.tabs) > 0 && (m.tab().state == nil || m.tab().selecting)
}

func (m *AppModel) toggleWatch() tea.Cmd {
	if !m.CanWatch() {
		return nil
	}
	m.reload.watch = !m.reload.watch
	m.reload.epoch++
	m.reload.dirty = false
	if m.reload.watcher != nil {
		m.reload.watcher.Close()
		m.reload.watcher = nil
	}
	m.prCheck.watchProblem = ""
	m.prCheck.polling = false
	if m.reload.watch {
		return m.startInputWatches()
	}
	return nil
}

func (m *AppModel) resumeReload() tea.Cmd {
	if (!m.reload.pending && !m.reload.editorPending && (!m.reload.watch || !m.reload.dirty)) || m.reloadBlocked() || m.reload.busy {
		return nil
	}
	force := m.reload.pending
	editor := m.reload.editorPending && !force
	m.reload.pending, m.reload.editorPending, m.reload.dirty = false, false, false
	return m.requestReloadMode(force, editor)
}

// backgroundContext bounds work that outlives one update, such as loading
// files and running converters.  A model configured without a context has none.
func (m *AppModel) backgroundContext() context.Context {
	if m.reload.context != nil {
		return m.reload.context
	}
	return context.Background()
}

// refreshGenerated asks for filter output and generated or embedded previews
// to be evaluated again.  A manual request also covers what is off screen.
func (m *AppModel) refreshGenerated(manual bool) {
	m.refreshMarkdownFilters()
	m.refreshPreviews(manual)
	if manual {
		m.refreshStoryImages()
	}
}

func (m *AppModel) requestReload(force bool) tea.Cmd {
	return m.requestReloadMode(force, false)
}

// An editor exit requests a change check independently of Watch, without
// forcing generated previews or rebuilding unchanged review inputs.
func (m *AppModel) requestReloadMode(force, editor bool) tea.Cmd {
	if force && m.readOnly && m.folder.note != nil {
		m.refreshGenerated(true)
		return nil
	}
	if m.browser != nil && len(m.tabs) == 0 {
		return nil
	}
	if force {
		m.refreshGenerated(true)
	}
	if (m.readOnly || m.treeReview()) && len(m.tabs) > 0 && m.tab().viewDocument {
		if m.reloadBlocked() || m.reload.busy {
			m.reload.pending = m.reload.pending || force
			m.reload.editorPending = m.reload.editorPending || editor
			return nil
		}
		m.reload.busy = true
		if force {
			m.remoteImages.Refresh()
		}
		return m.loadViewLink(viewLinkLoadedMsg{path: m.tab().path, reload: true, force: force, editor: editor, keepTreeFocus: m.browser != nil && m.fileTreeFocused()})
	}
	if !m.canReload() || m.err != nil {
		return nil
	}
	if m.reloadBlocked() || m.reload.busy {
		m.reload.pending = m.reload.pending || force
		m.reload.editorPending = m.reload.editorPending || editor
		return nil
	}
	m.reload.busy = true
	m.reload.request++
	request, epoch := m.reload.request, m.reload.epoch
	previous := m.reload.fingerprint
	filePath, frozen, patch := m.filePath, m.frozenDocument(), m.patch
	var source *gitpkg.ReviewSource
	if m.source != nil {
		copy := *m.source
		source = &copy
	} else if filePath == "" && patch == nil {
		scope := "all"
		if m.staged {
			scope = "staged"
		}
		source = &gitpkg.ReviewSource{Scope: scope, Base: m.baseRef}
	}
	docs := make([]review.AttachedDocument, 0, len(m.attachments))
	for _, tab := range m.tabs {
		if tab.attachment != nil {
			docs = append(docs, *tab.attachment)
		}
	}
	branch := ""
	if source != nil && m.session != nil {
		branch = m.session.Meta.Branch
	}
	return func() tea.Msg {
		msg := reloadMsg{request: request, epoch: epoch, automatic: !force && !editor, editor: editor}
		next, fingerprint, err := readReloadInputs(source, filePath, frozen, patch, docs, branch, previous, force || editor)
		msg.model, msg.fingerprint, msg.err = next, fingerprint, err
		return msg
	}
}

// readReloadInputs only reads sources.  Session changes stay on the UI loop.
func readReloadInputs(source *gitpkg.ReviewSource, filePath string, frozen bool, patch *gitpkg.Patch, docs []review.AttachedDocument, branch, previous string, force bool) (*AppModel, string, error) {
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	currentBranch, branchErr := gitpkg.CurrentBranch()
	if err := encoder.Encode(currentBranch); err != nil {
		return nil, "", err
	}
	var files []gitpkg.FileChange
	if source != nil {
		if branch != "" && source.Scope != "range" {
			if branchErr != nil {
				return nil, "", branchErr
			}
			if currentBranch != branch {
				return nil, "", fmt.Errorf("review belongs to branch %s", branch)
			}
		}
		var err error
		files, err = source.Files()
		if err != nil {
			return nil, "", err
		}
		fingerprint, err := source.Fingerprint(files)
		if err != nil {
			return nil, "", err
		}
		if err := encoder.Encode(fingerprint); err != nil {
			return nil, "", err
		}
	}
	paths := []string{}
	if filePath != "" && !frozen {
		paths = append(paths, filePath)
	}
	for _, d := range docs {
		if !d.Removed && d.Source != "" {
			paths = append(paths, d.Source)
		}
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, "", err
		}
		if err := encoder.Encode(struct {
			Path     string
			Size     int64
			Modified int64
			Mode     os.FileMode
		}{path, info.Size(), info.ModTime().UnixNano(), info.Mode()}); err != nil {
			return nil, "", err
		}
	}
	fingerprint := fmt.Sprintf("%x", hash.Sum(nil))
	if !force && fingerprint == previous {
		return nil, fingerprint, nil
	}
	var attachmentPaths []string
	for _, d := range docs {
		if !d.Removed && d.Source != "" {
			attachmentPaths = append(attachmentPaths, d.Source)
		}
	}
	fresh, err := review.ReadAttachedDocuments(attachmentPaths)
	if err != nil {
		return nil, "", err
	}
	bySource := make(map[string]review.AttachedDocument, len(fresh))
	for _, d := range fresh {
		bySource[d.Source] = d
	}
	for i, d := range docs {
		if next, ok := bySource[d.Source]; ok && !d.Removed {
			next.Story = d.Story
			docs[i] = next
		}
	}
	cfg := AppConfig{Documents: docs, Source: source, Patch: patch, Branch: currentBranch}
	var next AppModel
	if filePath != "" {
		next = NewApp(filePath, cfg)
	} else {
		if patch != nil {
			files = patch.Changes()
		}
		ref := ""
		if source != nil {
			ref = source.Base
		}
		next = NewCodeReviewApp(files, ref, cfg)
	}
	for i := range next.tabs {
		tab := &next.tabs[i]
		if tab.loadErr != nil {
			return nil, "", tab.loadErr
		}
		if tab.isBinary || tab.isDeleted {
			continue
		}
		doc, err := next.loadDocument(tab.path)
		if err != nil {
			return nil, "", err
		}
		tab.doc = doc
	}
	return &next, fingerprint, nil
}

func (m *AppModel) finishReload(msg reloadMsg) (cmd tea.Cmd) {
	if msg.request != m.reload.request {
		return nil
	}
	m.reload.busy = false
	if msg.automatic && (!m.reload.watch || msg.epoch != m.reload.epoch) {
		return nil
	}
	if m.reloadBlocked() {
		m.reload.pending = m.reload.pending || !msg.automatic && !msg.editor
		m.reload.editorPending = m.reload.editorPending || msg.editor
		m.reload.dirty = m.reload.dirty || msg.automatic
		return nil
	}
	if msg.err != nil {
		m.reload.err = msg.err
		return nil
	}
	if msg.model == nil {
		m.reload.err = nil
		return nil
	}
	if msg.editor && !m.reloadContentChanged(msg.model) {
		m.reload.fingerprint, m.reload.err = msg.fingerprint, nil
		return nil
	}
	if !msg.automatic {
		m.remoteImages.Refresh()
	}
	if m.readOnly && len(m.tabs) == 1 && len(msg.model.tabs) == 1 &&
		m.tab().hasLivePreviews() && !tabContentChanged(*m.tab(), msg.model.tabs[0]) {
		m.reload.fingerprint, m.reload.err = msg.fingerprint, nil
		return nil
	}
	m.persist()
	if m.err != nil {
		return nil
	}
	m.saveTabViewport()
	active := ""
	var previous FileTab
	if len(m.tabs) > 0 {
		active = m.tab().path
		previous = *m.tab()
	}
	old := make(map[string]FileTab, len(m.tabs))
	threads := make(map[string]string, len(m.tabs))
	for i := range m.tabs {
		tab := &m.tabs[i]
		old[tab.path] = *tab
		if id := m.cursorThreadID(tab); id != "" {
			threads[tab.path] = id
		}
	}
	next := msg.model
	sameImageAttachments := maps.Equal(imageAttachments(m.attachments), imageAttachments(next.attachments))
	hasCurrentChanges := false
	for _, tab := range next.tabs {
		if tab.attachment == nil && tab.path != overallCommentsPath && !tab.outsideChanges {
			hasCurrentChanges = true
		}
	}
	for i := range next.tabs {
		tab := &next.tabs[i]
		tab.syntax = m.syntax
		tab.symbols = m.icons
		if previous, ok := old[tab.path]; ok {
			tab.markdownSourceView = previous.markdownSourceView && tab.markdownFile()
			changed := tabContentChanged(previous, *tab)
			tab.unread = previous.unread || changed
			if !changed {
				tab.markdownFilterState = previous.markdownFilterState
				if mermaidFilePath(tab.path) {
					tab.preview = previous.preview
					tab.preview.before.keepImage()
					tab.preview.after.keepImage()
				}
			}
			reuseImageRefs := !m.multiFile
			if tab.attachment != nil {
				reuseImageRefs = sameImageAttachments
			}
			if !changed && reuseImageRefs && previous.markdownImages != nil {
				tab.markdownImages = reloadMarkdownImages(previous.markdownImages)
				tab.markdownImagesPending = true
			}
			tab.cursorLine, tab.cursorSide = previous.markdownOrigin(previous.cursorLine).source, previous.cursorSide
			tab.cursorOnForm = previous.cursorOnForm && !changed
			tab.sidebarCursor = previous.sidebarCursor
			tab.contentOffset, tab.commentOffset = previous.contentOffset, previous.commentOffset
			delete(old, tab.path)
		} else {
			tab.unread = true
		}
	}
	for _, tab := range m.tabs {
		if tab.searchFile {
			if (tab.pinned || len(tab.state.Comments) != 0) && !slices.ContainsFunc(next.tabs, func(current FileTab) bool {
				return current.attachment == nil && m.sourcePath(current.path) == tab.path
			}) {
				next.tabs = append(next.tabs, tab)
			}
			continue
		}
		keepSnapshot := !hasCurrentChanges && tab.outsideChanges && tab.doc != nil
		if _, ok := old[tab.path]; ok && tab.state != nil && (len(tab.state.Comments) > 0 || keepSnapshot) {
			tab.unread = tab.unread || !tab.outsideChanges
			tab.outsideChanges = true
			if tab.roundDiff != nil {
				tab.leaveDiffSide()
				tab.roundDiff, tab.enteredRound = nil, false
				tab.setDisplayLines(tab.diff)
			}
			next.tabs = append(next.tabs, tab)
		}
	}
	next.session, next.syntax, next.icons = m.session, m.syntax, m.icons
	next.addHistoryTabs(false)
	oldTabs := m.tabs
	defer func() { cmd = tea.Batch(cmd, m.releaseRetiredMarkdownImages(oldTabs)) }()
	var storyImages imageDeletions
	for i := range m.story.tab.markdownImages {
		storyImages.drop(&m.story.tab.markdownImages[i].previewSide)
	}
	defer func() { cmd = tea.Batch(cmd, m.images.delete(&storyImages)) }()
	copyStoryImageState(&m.story.tab, &FileTab{})
	if m.story.document == nil || next.story.document == nil || m.story.document.Revision != next.story.document.Revision ||
		m.story.document.Path() != next.story.document.Path() {
		m.story.tab, m.story.viewer = FileTab{}, nil
	} else if m.story.tab.doc != nil {
		// The text can stay the same while a referenced image changes.
		// Give the reloaded previews a fresh identity for in-flight results.
		m.story.tab.doc = document.FromContent(m.story.tab.path, []byte(next.story.document.Content))
		m.story.tab.attachment = next.story.document
		if p := m.story.viewer; p != nil {
			p.tab().doc, p.tab().attachment = m.story.tab.doc, m.story.tab.attachment
		}
	}
	m.tabs, m.source, m.baseRef = next.tabs, next.source, next.baseRef
	m.documentSnapshot = next.documentSnapshot
	m.attachments = next.attachments
	m.sourceBacklinks = sourceBacklinks{}
	m.story.document = next.story.document
	m.orderTabsByTree()
	m.activeTab = 0
	for i := range m.tabs {
		if m.tabs[i].path == active {
			m.activeTab = i
		}
	}
	if m.session != nil {
		var docs []review.AttachedDocument
		for _, tab := range m.tabs {
			if tab.attachment != nil && !tab.attachment.Removed {
				docs = append(docs, *tab.attachment)
			}
		}
		if err := m.session.ReplaceDocuments(docs); err != nil {
			m.err = err
			return nil
		}
		if err := m.restoreRound(); err != nil {
			m.err = err
			return nil
		}
	}
	for i := range m.tabs {
		tab := &m.tabs[i]
		tab.state = &fileReview{Comments: m.sessionComments(tab.path)}
		if tab.doc != nil {
			tab.cursorLine = min(max(1, tab.cursorLine), max(1, tab.doc.LineCount()))
			tab.ensureHighlightCache()
		}
	}
	m.ensureOverallCommentsTab()
	if m.ignoreWhitespace {
		m.ignoreWhitespace = false
		m.toggleWhitespace()
	}
	m.restoreCursorThreads(threads)
	m.formViewed = nil
	m.viewAttention = nil
	defer func(release tea.Cmd) { cmd = tea.Batch(cmd, release) }(m.releaseCommentImages())
	m.fileTree.syncedTab = -1
	m.branch = msg.model.branch
	m.reload.fingerprint, m.reload.err = msg.fingerprint, nil
	if !msg.automatic {
		m.refreshGenerated(true)
	}
	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
	m.restoreFolderSelection()
	m.positionTabViewport(0)
	if active != "" {
		if len(m.tabs) == 0 || m.tab().path != active {
			return m.flashNotice("Review updated")
		}
		if tabContentChanged(previous, *m.tab()) {
			return m.flashNotice("Updated: " + m.tab().displayPath())
		}
	}
	return nil
}

// cursorThreadID returns the thread the tab's cursor rests on, if any.
func (m *AppModel) cursorThreadID(tab *FileTab) string {
	if !tab.cursorOnAnnotation || tab.state == nil {
		return ""
	}
	at := lineRef{line: tab.cursorLine, side: tab.cursorSide}
	index := 0
	for _, c := range m.visibleThreads(tab) {
		if commentLocation(tab, c) != at {
			continue
		}
		if index == tab.cursorAnnoIdx {
			return c.ID
		}
		index++
	}
	return ""
}

// restoreCursorThreads puts each tab's cursor back on the thread it rested
// on before a reload, wherever that thread now is.  A thread that is gone
// leaves the cursor on the source line.
func (m *AppModel) restoreCursorThreads(threads map[string]string) {
	for i := range m.tabs {
		tab := &m.tabs[i]
		id := threads[tab.path]
		if id == "" {
			continue
		}
		for _, target := range m.commentTargets(i) {
			if target.id == id {
				tab.cursorLine, tab.cursorSide = target.line, target.side
				tab.cursorOnAnnotation, tab.cursorOnForm, tab.cursorAnnoIdx = true, false, target.annoIdx
				break
			}
		}
	}
}

func (m AppModel) watchIndicator() string {
	if !m.CanWatch() || !m.reload.watch {
		return ""
	}
	return renderBarButton(m.icons.Label(icons.Watch, "Watch: on"), "")
}

func (m AppModel) renderReloadStatus() string {
	if m.reload.err != nil {
		return "Reload failed: " + headerLabel(m.reload.err.Error())
	}
	return ""
}

func tabContentChanged(before, after FileTab) bool {
	content := func(tab FileTab) string {
		if tab.doc == nil {
			return ""
		}
		return tab.originalMarkdownDocument().Content
	}
	return content(before) != content(after) || !reflect.DeepEqual(before.diff, after.diff) ||
		before.binaryRevision != after.binaryRevision || before.status != after.status || before.isBinary != after.isBinary || before.isDeleted != after.isDeleted ||
		before.outsideChanges != after.outsideChanges || before.oldPath != after.oldPath || before.textconv != after.textconv ||
		before.oldSymlink != after.oldSymlink || before.symlinkSide(false) != after.symlinkSide(false) || before.binaryTransition != after.binaryTransition
}

func (m *AppModel) reloadContentChanged(next *AppModel) bool {
	if m.multiFile && m.branch != "" && next.branch != m.branch {
		return true
	}
	if len(m.attachments) != len(next.attachments) {
		return true
	}
	for path, doc := range next.attachments {
		old, ok := m.attachments[path]
		if !ok || old.Revision != doc.Revision || old.Removed != doc.Removed {
			return true
		}
	}
	current := make(map[string]FileTab, len(m.tabs))
	for _, tab := range m.tabs {
		if (!tab.outsideChanges || tab.attachment != nil) && !tab.searchFile && tab.path != overallCommentsPath {
			current[tab.path] = tab
		}
	}
	for _, tab := range next.tabs {
		old, ok := current[tab.path]
		if !ok || tabContentChanged(old, tab) {
			return true
		}
		delete(current, tab.path)
	}
	return len(current) != 0
}

// Binary previews have no document text or line diff to compare.  Keep a cheap
// source revision without reading their contents on each reload.
func (m *AppModel) loadBinaryRevisions() {
	var paths []string
	for _, tab := range m.tabs {
		if tab.isBinary && tab.attachment == nil && !tab.isDeleted && !tab.outsideChanges {
			paths = append(paths, tab.path)
		}
	}
	if len(paths) == 0 {
		return
	}
	var revisions map[string]string
	var err error
	source := m.source
	if source == nil && m.staged {
		source = &gitpkg.ReviewSource{Scope: "staged"}
	}
	if source != nil && (source.Scope == "staged" || source.Scope == "range") {
		revisions, err = source.ObjectIDs(paths)
	} else {
		revisions = make(map[string]string, len(paths))
		for _, path := range paths {
			info, statErr := os.Stat(path)
			if os.IsNotExist(statErr) {
				revisions[path] = "missing"
				continue
			}
			if statErr != nil {
				err = statErr
				break
			}
			revisions[path] = fmt.Sprintf("%d:%d:%v", info.Size(), info.ModTime().UnixNano(), info.Mode())
		}
	}
	for i := range m.tabs {
		tab := &m.tabs[i]
		if !tab.isBinary || tab.attachment != nil || tab.isDeleted || tab.outsideChanges {
			continue
		}
		tab.binaryRevision = revisions[tab.path]
		if err != nil && tab.loadErr == nil {
			tab.loadErr = err
		}
	}
}

// addHistoryTabs keeps threads in the full review even when a file is absent
// from both range endpoints or has left the scope since the last round.
func (m *AppModel) addHistoryTabs(keepSnapshots bool) {
	if m.session == nil {
		return
	}
	present := make(map[string]bool, len(m.tabs))
	for _, tab := range m.tabs {
		present[review.NormalizePath(tab.path)] = true
	}
	for path, file := range m.session.CJ.Files {
		if present[path] || m.roundAttachmentPaths[path] {
			continue
		}
		snapshot, ok := m.session.CJ.RoundState.Files[path]
		if len(file.Comments) == 0 && !(keepSnapshots && ok && !snapshot.Partial && snapshot.Reference == "") {
			continue
		}
		if snapshot.Reference != "" {
			if scope := m.reviewSearchScope(); scope != nil {
				source := reviewSearchScope{root: scope.root}
				switch snapshot.Reference {
				case "worktree":
				case "index":
					source.index = true
				default:
					source.revision = snapshot.Reference
				}
				abs := m.sourcePath(path)
				doc := document.FromContent(abs, []byte(snapshot.Content))
				m.tabs = append(m.tabs, m.newReviewReference(abs, source, doc))
				continue
			}
		}
		tab := newFileTab(path, nil)
		tab.syntax, tab.symbols, tab.outsideChanges = m.syntax, m.icons, true
		tab.state = &fileReview{Comments: file.Comments}
		if ok && !snapshot.Partial {
			tab.doc = document.FromContent(path, []byte(snapshot.Content))
			tab.doc.Symlink = snapshot.Symlink
			tab.ensureHighlightCache()
		}
		m.tabs = append(m.tabs, tab)
	}
}
