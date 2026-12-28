package tui

import (
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/imageinfo"
)

const viewHistoryLimit = 64

type viewVisit struct {
	tab       FileTab
	folder    *folderVisit
	commentID string
}

type viewNavigation struct {
	back, forward []viewVisit
	request       uint64
	watchPath     string
	pendingPage   *viewFilePage
}

type viewLinkLoadedMsg struct {
	request       uint64
	path          string
	fragment      string
	location      *sourceLocation
	doc           *document.Document
	page          *viewFilePage
	imageInfo     imageinfo.Info
	imageRefs     *markdownImagesMsg
	unsupported   bool
	reload        bool
	force         bool
	editor        bool
	wiki          bool
	fromBrowser   bool
	preview       bool
	keepTreeFocus bool
	pinPaths      []string
	origin        *viewVisit
	err           error
}

func (m *AppModel) currentViewVisit() viewVisit {
	if m.folder.restoreVisit != nil {
		return *m.folder.restoreVisit
	}
	if p := m.folder.pane; p != nil {
		visit := p.currentFileVisit()
		visit.folder = &folderVisit{target: *m.folder.target, focus: m.focused}
		if i := m.folder.entryIndex(p.tab().cursorLine); i >= 0 {
			visit.folder.entryPath = m.folder.entries[i].path
		}
		return visit
	}
	return m.currentFileVisit()
}

func (m *AppModel) hasCurrentVisit() bool {
	return m.folder.pane != nil || m.folder.restoreVisit != nil || len(m.tabs) > 0
}

func (m *AppModel) rememberViewVisit() {
	if visit, ok := m.viewHistoryOrigin(); ok {
		m.browsing.back = appendViewVisit(m.browsing.back, visit)
	}
	m.browsing.forward = nil
}

func (m *AppModel) viewHistoryOrigin() (viewVisit, bool) {
	if m.browser != nil && m.browser.previewOrigin != nil {
		origin := *m.browser.previewOrigin
		m.browser.previewOrigin = nil
		return origin, origin.tab.path != "" || origin.folder != nil
	}
	if m.hasCurrentVisit() {
		return m.currentViewVisit(), true
	}
	return viewVisit{}, false
}

func (m *AppModel) currentFileVisit() viewVisit {
	m.saveTabViewport()
	tab := *m.tab()
	tab.horizontalOffsets = maps.Clone(tab.horizontalOffsets)
	tab.tableColumnWidths = maps.Clone(tab.tableColumnWidths)
	tab.tableRowRules = maps.Clone(tab.tableRowRules)
	if !m.readOnly {
		// Review history retains positions, not snapshots of editable data.
		return viewVisit{tab: FileTab{
			path: tab.path, cursorLine: tab.cursorLine, cursorSide: tab.cursorSide,
			cursorOnForm:  tab.cursorOnForm,
			contentOffset: tab.contentOffset, commentOffset: tab.commentOffset,
			horizontalOffsets: tab.horizontalOffsets,
		}, commentID: m.selectedCommentID()}
	}
	tab.preview.before.image, tab.preview.after.image = nil, nil
	tab.preview.before.attempted, tab.preview.after.attempted = false, false
	tab.preview.before.loading, tab.preview.after.loading = false, false
	tab.markdownImages = markdownImageLayout(tab.markdownImages)
	tab.markdownImagesPending, tab.previewBlocked = false, false
	return viewVisit{tab: tab}
}

func appendViewVisit[T any](history []T, visit T) []T {
	if len(history) == viewHistoryLimit {
		copy(history, history[1:])
		history = history[:len(history)-1]
	}
	return append(history, visit)
}

func (m *AppModel) followViewLink(destination string) (tea.Cmd, bool) {
	if _, ok := webImageURL(destination); ok {
		return m.openLink(destination, false), true
	}
	u, err := url.Parse(destination)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || (u.Path == "" && u.Fragment == "") {
		return nil, false
	}
	var path string
	if u.Path != "" {
		var ok bool
		path, ok = m.localLinkPath(destination, false)
		if !ok {
			return nil, false
		}
	} else {
		path = m.sourcePath(m.tab().path)
	}
	return m.followViewTarget(path, u.Fragment, false), true
}

func (m *AppModel) followViewTarget(path, fragment string, wiki bool) tea.Cmd {
	for i := range m.tabs {
		tab := &m.tabs[i]
		if m.tabMatchesSourcePath(tab, path) {
			line, ok := viewFragmentLine(tab, fragment, wiki)
			if !ok {
				return m.reportLocationError("Anchor not found: " + fragment)
			}
			m.rememberViewVisit()
			m.folder = folderPreview{}
			m.activateTab(i)
			m.browsing.request++
			m.refreshViewDocument(false)
			if fragment != "" {
				m.tab().cursorLine, m.tab().cursorSide = line, ""
				m.tab().cursorOnAnnotation, m.tab().cursorOnForm = false, false
				m.revealCursorJump(jumpToSection)
			}
			return m.restartViewWatch()
		}
	}
	if !viewableFile(path) {
		return m.reportLocationError("File does not exist on disk.")
	}
	return m.loadViewLink(viewLinkLoadedMsg{path: path, fragment: fragment, wiki: wiki})
}

func (m *AppModel) loadViewLink(msg viewLinkLoadedMsg) tea.Cmd {
	if !msg.reload {
		if !msg.preview && (m.folder.pane != nil || m.folder.restoreVisit != nil) {
			origin := m.currentViewVisit()
			msg.origin = &origin
		}
		m.browsing.request++
		m.reload.busy = false
	}
	msg.request = m.browsing.request
	focusLine := 0
	if msg.reload && (msg.force || msg.editor) && m.tab().doc != nil {
		focusLine = min(m.tab().markdownOrigin(m.tab().cursorLine).source, m.tab().originalMarkdownDocument().SourceLineCount())
		if msg.editor && m.tab().viewPage != nil {
			focusLine = m.tab().originalMarkdownDocument().SourceLineCount()
		}
	}
	focusLine = max(focusLine, m.treeReviewLastLine(msg.path))
	if msg.location != nil {
		focusLine = max(focusLine, msg.location.line)
	}
	showImages := m.images.enabled && !m.images.hidden
	measureImage := showImages && imagePath(msg.path) && m.images.cachedPreviewInfo(previewInfoKey{path: msg.path}).Width == 0
	view := *m
	return func() tea.Msg {
		if msg.fromBrowser && !viewableFile(msg.path) {
			msg.err = fmt.Errorf("not a regular file")
			return msg
		}
		msg.doc, msg.page, msg.unsupported, msg.err = readViewDocument(msg.path, focusLine)
		if measureImage && view.access.contains(msg.path) {
			msg.imageInfo = filePreviewSourceInfo(msg.doc)
		}
		if showImages && msg.doc != nil {
			tab := FileTab{path: msg.path, doc: msg.doc, syntax: view.syntax, viewDocument: true}
			if tab.markdownFile() {
				// Discover references before displaying the browser tab, so a
				// cached size can reserve space on its very first frame.
				preview := view
				preview.tabs, preview.activeTab = []FileTab{tab}, 0
				refs := preview.findMarkdownImages()().(markdownImagesMsg)
				msg.imageRefs = &refs
			}
		}
		return msg
	}
}

func (m *AppModel) finishViewLink(msg viewLinkLoadedMsg) tea.Cmd {
	if (!m.readOnly && !m.treeReview()) || msg.request != m.browsing.request {
		return nil
	}
	if msg.preview && (!m.fileTreeFocused() || m.fileTree.cursor >= len(m.fileTree.rows) ||
		m.fileTree.rows[m.fileTree.cursor].path != msg.path) {
		return nil
	}
	if msg.reload {
		if len(m.tabs) == 0 || m.tab().path != msg.path {
			return nil
		}
		m.reload.busy = false
		if !msg.force && !msg.editor && msg.page != nil && m.tab().viewPage != nil && sameViewFile(msg.page.file, m.tab().viewPage.file) {
			return nil
		}
		tab := m.tab()
		if msg.editor && msg.page != nil && tab.viewPage != nil && msg.doc != nil && tab.doc != nil && msg.doc.Hash == tab.originalMarkdownDocument().Hash {
			tab.viewPage = msg.page
			return nil
		}
		if (!msg.force || tab.hasLivePreviews()) && msg.doc != nil && tab.doc != nil && msg.doc.Hash == tab.originalMarkdownDocument().Hash && msg.doc.Symlink == tab.doc.Symlink &&
			msg.page == nil && tab.viewPage == nil {
			return nil
		}
	}
	if msg.err != nil {
		if msg.preview {
			return nil
		}
		if msg.fromBrowser {
			return m.reportBrowserFileError(msg.path, msg.err)
		}
		if !msg.reload {
			return m.reportLocationError("Cannot open file: " + msg.err.Error())
		}
		m.locationError = "Cannot open file: " + msg.err.Error()
		return nil
	}
	if msg.unsupported {
		if msg.preview {
			return nil
		}
		return m.openLocalApplication(msg.path, msg.path)
	}
	if msg.location != nil && msg.location.line > 0 && (msg.doc == nil || !msg.doc.HasLine(msg.location.line)) {
		return m.reportLocationError("Line is outside the current file.")
	}
	tab := m.newViewTab(msg.path, msg.doc)
	tab.viewPage = msg.page
	if msg.imageInfo.Width > 0 {
		tab.preview.after.info = msg.imageInfo
	}
	line, ok := viewFragmentLine(&tab, msg.fragment, msg.wiki)
	if !ok {
		return m.reportLocationError("Anchor not found: " + msg.fragment)
	}
	var old []FileTab
	if len(m.tabs) > 0 {
		old = []FileTab{*m.tab()}
		if msg.reload {
			origin := m.currentFileVisit()
			tab.markdownSourceView = origin.tab.markdownSourceView
			if origin.tab.doc != nil && origin.tab.originalMarkdownDocument().Hash == tab.doc.Hash && origin.tab.markdownProjection == nil && origin.tab.markdownImages != nil {
				tab.markdownImages = origin.tab.markdownImages
				tab.markdownImagesPending = true
			}
			tab.cursorLine = min(origin.tab.markdownOrigin(origin.tab.cursorLine).source, max(1, len(tab.doc.Lines)))
			tab.contentOffset, tab.commentOffset = origin.tab.contentOffset, origin.tab.commentOffset
		}
	}
	if !msg.reload && !msg.preview && !m.acceptBrowserPreview(msg.path) {
		if msg.origin != nil {
			m.browsing.back = appendViewVisit(m.browsing.back, *msg.origin)
		} else if m.hasCurrentVisit() {
			m.browsing.back = appendViewVisit(m.browsing.back, m.currentViewVisit())
		}
		m.browsing.forward = nil
	}
	if !msg.reload {
		m.folder = folderPreview{}
	}
	if refs := msg.imageRefs; refs != nil && refs.access == m.access && !tab.markdownImagesPending {
		m.restoreMarkdownPreviewInfo(tab.path, refs.images)
		tab.markdownImages, tab.markdownImagesPending, tab.previewBlocked = refs.images, true, refs.blocked
	}
	if msg.fragment != "" {
		tab.cursorLine = line
	}
	if m.browser != nil {
		old = m.installBrowserTab(tab)
		m.pinBrowserFiles(msg.pinPaths)
	} else if len(m.tabs) == 0 {
		m.tabs = []FileTab{tab}
	} else {
		m.tabs[m.activeTab] = tab
	}
	m.refreshViewDocument(!msg.reload)
	if msg.editor {
		m.remoteImages.Refresh()
	}
	if msg.force || msg.editor {
		m.refreshGenerated(true)
	}
	if msg.keepTreeFocus && m.sidebarVisible() {
		m.focused = commentPane
		m.renderFileTree()
	}
	if msg.fragment != "" {
		m.revealCursorJump(jumpToSection)
	}
	if msg.location != nil && msg.location.line > 0 {
		tab := m.tab()
		location := *msg.location
		location.line = tab.markdownDisplayLineAt(markdownLineOrigin{source: location.line})
		tab.cursorLine = max(1, location.line)
		if tab.doc.HasLine(location.line) {
			m.setSourceJump(tab, location)
		}
		m.rebuildContent()
		m.positionSourceJump(jumpToLine)
		m.extendSourceJumpFlash(location.endLine)
	}
	release := m.releaseRetiredMarkdownImages(old)
	if msg.reload {
		return release
	}
	return tea.Batch(release, m.restartViewWatch())
}

func (m *AppModel) newViewTab(path string, doc *document.Document) FileTab {
	tab := FileTab{path: path, syntax: m.syntax, symbols: m.icons, doc: doc, state: &fileReview{}, cursorLine: 1, viewDocument: true,
		isBinary: !isSymlink(path) && imagePath(path) && !strings.HasSuffix(strings.ToLower(path), ".svg")}
	if imagePath(path) || mermaidFilePath(path) {
		tab.preview.after.info = m.images.cachedPreviewInfo(previewInfoKey{path: path})
	}
	if !tab.isBinary {
		tab.ensureHighlightCache()
	}
	return tab
}

func (m *AppModel) stepViewHistory(forward bool) tea.Cmd {
	if m.storyFocused() {
		m.stepStoryHistory(forward)
		return nil
	}
	from, to := &m.browsing.back, &m.browsing.forward
	if forward {
		from, to = to, from
	}
	if len(*from) == 0 {
		return nil
	}
	visit := (*from)[len(*from)-1]
	(*from)[len(*from)-1] = viewVisit{}
	*from = (*from)[:len(*from)-1]
	if visit.folder != nil {
		target := m.folderHistoryTarget(visit.folder.target)
		if target == nil {
			return m.stepViewHistory(forward)
		}
		if origin, ok := m.viewHistoryOrigin(); ok {
			*to = appendViewVisit(*to, origin)
		}
		return m.restoreFolderHistory(target, visit)
	}
	index := -1
	for i := range m.tabs {
		if m.tabs[i].path == visit.tab.path {
			index = i
			break
		}
	}
	if !m.readOnly {
		if index < 0 {
			return m.stepViewHistory(forward)
		}
		if m.hasCurrentVisit() {
			*to = appendViewVisit(*to, m.currentViewVisit())
		}
		m.folder = folderPreview{}
		m.activateTab(index)
		tab := m.tab()
		tab.cursorLine, tab.cursorSide = visit.tab.cursorLine, visit.tab.cursorSide
		tab.cursorOnAnnotation, tab.cursorOnForm = false, visit.tab.cursorOnForm
		tab.contentOffset, tab.commentOffset = visit.tab.contentOffset, visit.tab.commentOffset
		tab.horizontalOffsets = visit.tab.horizontalOffsets
		if tab.doc != nil && tab.cursorSide == "" {
			tab.cursorLine = min(max(1, tab.cursorLine), max(1, tab.doc.LineCount()))
		}
		m.refreshViewDocument(false)
		if visit.commentID != "" {
			for _, target := range m.commentTargets(index) {
				if target.id == visit.commentID {
					m.selectComment(index, target)
					break
				}
			}
		}
		return nil
	}
	if origin, ok := m.viewHistoryOrigin(); ok {
		*to = appendViewVisit(*to, origin)
	}
	m.folder = folderPreview{}
	m.browsing.request++
	if m.browser != nil {
		old := m.installBrowserTab(visit.tab)
		m.refreshViewDocument(false)
		return tea.Batch(m.releaseRetiredMarkdownImages(old), m.restartViewWatch())
	}
	if index < 0 {
		index = m.activeTab
	}
	old := m.tabs[index]
	m.activateTab(index)
	m.tabs[index] = visit.tab
	m.refreshViewDocument(false)
	return tea.Batch(m.releaseRetiredMarkdownImages([]FileTab{old}), m.restartViewWatch())
}

func (m *AppModel) refreshViewDocument(top bool) {
	m.locationError = ""
	m.clearTextSelection()
	m.tab().selecting = false
	m.focused = contentPane
	m.paths = newPathDisplay()
	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
	step := 0
	if top {
		step = 1
	}
	m.positionTabViewport(step)
}

func (m *AppModel) restartViewWatch() tea.Cmd {
	m.browsing.watchPath = m.tab().path
	m.reload.request++
	m.reload.busy, m.reload.err = false, nil
	m.reload.pending, m.reload.editorPending, m.reload.dirty = false, false, false
	m.reload.epoch++
	if m.reload.watcher != nil {
		m.reload.watcher.Close()
		m.reload.watcher = nil
	}
	if m.reload.watch {
		return m.startWatch()
	}
	return nil
}

func (m *AppModel) syncViewWatch() tea.Cmd {
	if m.isearch.active && m.isearch.browser != nil {
		return nil
	}
	if (m.readOnly || m.treeReview()) && len(m.tabs) > 0 && m.tab().viewDocument && m.browsing.watchPath != "" && m.tab().path != m.browsing.watchPath {
		return m.restartViewWatch()
	}
	return nil
}

func (m AppModel) hasViewHistory(forward bool) bool {
	if m.storyFocused() {
		if forward {
			return len(m.story.forward) > 0
		}
		return len(m.story.back) > 0
	}
	if forward {
		return len(m.browsing.forward) > 0
	}
	return len(m.browsing.back) > 0
}

func (m AppModel) viewHistoryButton(forward bool) string {
	if !m.hasViewHistory(forward) {
		return ""
	}
	label := "Back"
	kind := icons.Back
	if forward {
		label = "Forward"
		kind = icons.Forward
	}
	return renderBarButton(m.icons.Label(kind, label), "")
}

func viewFragmentLine(tab *FileTab, fragment string, wiki bool) (int, bool) {
	if wiki {
		return wikiFragmentLine(tab, fragment)
	}
	return sourceFragmentLine(tab, fragment)
}

func sourceFragmentLine(tab *FileTab, fragment string) (int, bool) {
	if fragment == "" {
		return 0, true
	}
	tab.ensureHighlightCache()
	if tab.isMarkdown && tab.doc != nil {
		tab.ensureMarkdownCache()
		source := tab.markdown.after
		for _, target := range []string{fragment, strings.TrimPrefix(fragment, "user-content-")} {
			if line, ok := source.anchors[target]; ok {
				return line, true
			}
			if line, ok := source.namedAnchors[target]; ok {
				return line, true
			}
		}
	}
	line, err := strconv.Atoi(strings.TrimPrefix(fragment, "L"))
	if strings.HasPrefix(fragment, "L") && err == nil && tab.doc != nil && tab.doc.HasLine(line) {
		return line, true
	}
	return 0, false
}
