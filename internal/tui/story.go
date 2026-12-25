package tui

import (
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/review"
)

const storyGutterWidth = 1

type storyReference struct {
	uri string
	row int
}

type storyVisit struct {
	line, wrappedRow, screenRow int
}

type storySidebar struct {
	frontmatterFocused bool

	document      *review.AttachedDocument
	tab           FileTab
	viewport      viewport.Model
	selection     contentTextSelection
	layout        renderedContentLayout
	refs          []storyReference
	links         []storyReference
	cursor        int
	reference     int
	back, forward []storyVisit
	viewer        *AppModel // embedded document viewer while navigating or searching text
	lineColumn    lineColumn
}

func (m *AppModel) selectStoryStartFile() {
	if m.story.document == nil {
		return
	}
	for index, tab := range m.tabs {
		if tab.attachment == nil && tab.path != overallCommentsPath {
			m.activeTab = index
			return
		}
	}
}

func (m *AppModel) layoutStory() {
	story := &m.story
	if story.document == nil || !m.sidebarVisible() {
		return
	}
	width := m.commentViewport.Width()
	if width <= storyGutterWidth {
		return
	}
	index := slices.IndexFunc(m.tabs, func(tab FileTab) bool { return tab.path == story.document.Path() })
	if index < 0 {
		return
	}
	if story.tab.doc == nil {
		story.tab = newFileTab(story.document.Path(), nil)
		story.tab.doc = document.FromContent(story.tab.path, []byte(story.document.Content))
		story.tab.attachment = story.document
		story.tab.syntax, story.tab.symbols = m.syntax, m.icons
	}
	if p := story.viewer; p != nil {
		if m.storyViewerActive() {
			m.syncEmbeddedImageDisplay(p)
			copyStoryImageState(p.tab(), &story.tab)
			p.width, p.height = m.width, m.height
			p.contentViewport.SetWidth(width)
			p.contentViewport.SetHeight(m.commentViewport.Height())
			p.focused = commentPane
			if m.storyFocused() {
				p.focused = contentPane
			}
			p.rebuildContent()
			m.syncStoryViewer()
			return
		}
		m.syncStoryViewer()
		return
	}
	line := story.sourceLine(story.cursor)
	// Give the document renderer its own viewport and tab state. The other
	// tabs are available for reference lookup while the diff stays in place.
	pane := AppModel{
		access: m.access, rootMarkers: m.rootMarkers,
		tabs: slices.Clone(m.tabs), activeTab: index, focused: commentPane,
		contentViewport: viewport.New(), hideLineNumbers: true, readOnly: true,
		session: m.session, attachments: m.attachments, icons: m.icons,
		maxWrapWidth: m.maxWrapWidth, maxFrontmatterLines: m.maxFrontmatterLines, remoteImages: m.remoteImages,
	}
	if m.tableResize != nil && m.tableResize.area == tableStory {
		pane.tableResize = m.tableResize
	}
	pane.tabs[index] = story.tab
	m.syncEmbeddedImageDisplay(&pane)
	pane.contentViewport.SetWidth(width)
	pane.contentViewport.SetHeight(m.commentViewport.Height())
	pane.tab().ensureHighlightCache()
	pane.prepareRenderedDisplay()
	story.frontmatterFocused = m.storyFrontmatterFocused(line)
	if story.frontmatterFocused {
		pane.frontmatterCursor = line
	}
	pane.rebuildDocumentContent()
	m.setStoryRendering(&pane, index, line, story.viewport.YOffset(), false)
}

func (m *AppModel) setStoryRendering(pane *AppModel, index, line, offset int, interactive bool) {
	story := &m.story
	var selectedURI string
	if interactive && story.reference >= 0 && story.reference < len(story.refs) {
		selectedURI = story.refs[story.reference].uri
	}
	width := pane.contentViewport.Width()
	story.tab = *pane.tab()
	content := pane.contentViewport.GetContent()
	if state := m.tabs[index].state; state != nil {
		content = pane.decorateCommentQuotes(content, width, state.Comments, m.explicitBacklinks(&m.tabs[index]))
	}
	story.layout, story.viewport = pane.contentLayout, pane.contentViewport
	if interactive {
		story.selection = pane.textSelection
		story.selection.tab = 0
	} else if retained := story.selection.retained; retained != nil && retained != story.tab.doc ||
		retained == nil && story.selection.active && !slices.Equal(story.selection.spans, story.layout.textSpans) {
		story.selection = contentTextSelection{}
	}
	if len(story.layout.rows) > 0 && story.layout.rows[len(story.layout.rows)-1].endOfFile {
		story.layout.rows = story.layout.rows[:len(story.layout.rows)-1]
	}
	content = strings.TrimSuffix(content, "\n")
	if len(story.layout.rows) < len(pane.contentLayout.rows) {
		content = strings.TrimSuffix(content, "\n")
	}
	story.viewport.SetContent(content)
	story.viewport.SetYOffset(offset)
	story.refs = nil
	story.links = nil
	for row, line := range uv.NewStyledString(content).Lines(ansi.GraphemeWidth) {
		start, x := len(story.links), 0
		var previous string
		for _, cell := range line {
			uri := cell.Link.URL
			if uri != "" && uri != previous {
				if story.layout.hasQuoteGutter(x, row) &&
					slices.ContainsFunc(story.links[start:], func(ref storyReference) bool { return ref.uri == uri }) {
					break
				}
				ref := storyReference{uri: uri, row: row}
				story.links = append(story.links, ref)
				if _, ok := sourceLink(uri); ok || strings.HasPrefix(uri, "#") || commentNavigationID(uri, "comment") != "" || len(quotedThreadIDs(uri)) > 0 {
					story.refs = append(story.refs, ref)
				}
			}
			previous = uri
			x += cell.Width
		}
	}
	cursor := story.cursor
	if interactive {
		if p, ok := pane.caretPoint(); ok {
			cursor = pane.contentLayout.textSpans[p.span].row
		} else if r, ok := story.layout.lineRanges[line]; ok {
			cursor = r.start
		}
		story.setCursor(cursor)
		if selectedURI != "" {
			if i := slices.IndexFunc(story.refs, func(ref storyReference) bool { return ref.row == story.cursor && ref.uri == selectedURI }); i >= 0 {
				story.reference = i
			}
		}
		story.lineColumn = pane.lineColumn
		return
	}
	if line > 0 && story.sourceLine(cursor) != line {
		if replacement, ok := story.layout.lineRanges[line]; ok {
			cursor = replacement.start
		}
	}
	story.setCursor(cursor)
	story.revealCursor()
}

func (story storySidebar) view(focused, writable bool) string {
	view := paintTextSelection(story.viewport.View(), story.selection, story.viewport.YOffset(), story.layout.textSpans)
	if !focused || len(story.layout.rows) == 0 {
		return view
	}
	row := story.cursor - story.viewport.YOffset()
	rows := strings.Split(view, "\n")
	if row >= 0 && row < len(rows) {
		if writable {
			rows[row] = "+" + ansi.Cut(rows[row], storyGutterWidth, ansi.StringWidth(rows[row]))
		}
		if story.tab.markdownParsedLine(story.sourceLine(story.cursor), false).hasInlineCode() {
			rows[row] = fillMarkdownCursor(rows[row], story.viewport.Width())
		} else {
			rows[row] = fillSourceBackground(rows[row], story.viewport.Width(), sourceLineBackground(true, false))
		}
	}
	return strings.Join(rows, "\n")
}

func (story *storySidebar) selectionModel() AppModel {
	return AppModel{tabs: []FileTab{story.tab}, textSelection: story.selection}
}

func (m *AppModel) clearStoryTextSelection() {
	hadText := m.story.selection.hasText()
	m.story.selection = contentTextSelection{}
	if p := m.story.viewer; p != nil {
		if p.caretMode && p.textSelection.active && p.textSelection.retained == nil {
			p.textSelection.anchor = p.textSelection.cursor
			p.textSelection.marking, p.textSelection.dragging, p.textSelection.wholeCell = false, false, false
			m.story.selection = p.textSelection
			m.story.selection.tab = 0
			if hadText {
				p.rebuildContent()
			}
		} else {
			p.clearTextSelection()
		}
	}
	if hadText {
		m.recalculateLayout()
	}
}

func (m *AppModel) openStoryQuotedComment() {
	selection := m.story.selectionModel()
	quote := selection.quoteSelection()
	m.clearStoryTextSelection()
	if quote.quote != "" {
		if row, ok := m.story.layout.lineRanges[quote.first]; ok {
			m.story.setCursor(row.start)
		}
	}
	m.openStoryComment(false)
	if m.modal == commentModal {
		m.commentQuote = quote
	}
}

func (m *AppModel) updateStoryTextSelection(mouse tea.Mouse, autoScroll bool) {
	story := &m.story
	s := &story.selection
	hadText := s.hasText()
	left, top, _, bottom := m.commentBounds()
	if autoScroll && mouse.Y <= top {
		story.viewport.ScrollUp(1)
	} else if autoScroll && mouse.Y >= bottom-1 {
		story.viewport.ScrollDown(1)
	}
	row := min(max(mouse.Y, top), bottom-1) - top + story.viewport.YOffset()
	s.extend(mouse.X-left-paneHorizontalPadding, row)
	m.syncStoryMouseSelection()
	if hadText != s.hasText() {
		m.recalculateLayout()
	}
}

func (m *AppModel) focusStoryReference(uri string) tea.Cmd {
	if target, ok := imageLink(uri); ok {
		target = markdownImageTarget(m.story.tab.markdownImages, target)
		target.story = true
		var siblings []imageTarget
		for _, ref := range m.story.tab.markdownImages {
			if ref.line == target.line && ref.renderBody == "" && !ref.remoteVideo {
				sibling := ref.target()
				sibling.story = true
				siblings = append(siblings, sibling)
			}
		}
		return m.openImageWithSiblings(target, siblings)
	}
	if strings.HasPrefix(uri, panelTabPrefix) && m.story.tab.activatePanelTab(uri) {
		m.focused = commentPane
		m.story.selection.retainForPanelSwitch(m.story.tab.doc)
		m.layoutStory()
		return nil
	}
	if ref, ok := foldRef(uri); ok && m.story.tab.toggleFold(ref) {
		m.layoutStory()
		return nil
	}
	if link, ok := wikiLinkFromURI(uri); ok {
		return m.followWikiLink(link, true)
	}
	if line := markdownFootnoteLine(uri); line > 0 {
		story := &m.story
		if story.tab.markdown == nil {
			return m.reportLocationError("Footnote is unavailable.")
		}
		definition := lineRef{line: line}
		cache := story.tab.markdown
		if origin, picked := footnoteChoiceOrigin(uri); picked {
			return m.focusStoryFootnoteOrigin(origin, line)
		}
		if footnoteReturnLink(uri) {
			if visit := cache.footnoteVisit; visit.definition == definition && visit.origin.line > 0 {
				cache.footnoteVisit = footnoteVisit{}
				return m.focusStoryFootnoteOrigin(visit.origin, line)
			}
			return m.openFootnoteReferences(cache, definition, true)
		}
		if m.focusStoryLine(line) {
			cache.footnoteVisit = footnoteVisit{definition: definition, origin: footnoteOriginFromURI(uri)}
			return nil
		}
		return m.reportLocationError("Footnote definition is unavailable.")
	}
	if m.navigateCommentReference(uri) || m.followQuotedThreads(quotedThreadIDs(uri)) {
		return nil
	}
	if location, ok := m.linkedSource(uri); ok {
		m.clearTextSelection()
		if m.focusSource(location) {
			return nil
		}
		if cmd, ok := m.openTreeReviewLocation(location); ok {
			return cmd
		}
		return m.reportLocationError("Story reference is outside the current review.")
	}
	if u, err := url.Parse(uri); err == nil && u.Scheme == "" && u.Host == "" && u.Opaque == "" {
		story := &m.story
		origin := story.document.Source
		if u.Path != "" && !filepath.IsAbs(u.Path) {
			base := m.sourcePath("")
			if origin != "" {
				base = filepath.Dir(m.sourcePath(origin))
			}
			u.Path = filepath.Join(base, filepath.FromSlash(u.Path))
			u.RawPath = ""
			uri = u.String()
		}
		if u.Fragment != "" && (u.Path == "" || origin != "" && m.sourcePath(origin) == filepath.Clean(u.Path)) {
			if line, ok := sourceFragmentLine(&story.tab, u.Fragment); ok && m.focusStoryLine(line) {
				return nil
			}
			return m.reportLocationError("Anchor not found: " + u.Fragment)
		}
	}
	cmd, _ := m.activateReference(uri)
	return cmd
}

func (m *AppModel) focusStoryLine(line int) bool {
	rows, ok := m.storyRowsForLine(line)
	if ok {
		m.jumpToStoryRow(rows.start)
	}
	return ok
}

func (m *AppModel) storyRowsForLine(line int) (renderedRange, bool) {
	story := &m.story
	if story.tab.foldLineHidden(lineRef{line: line}, false) {
		story.tab.cursorLine = line
		story.tab.revealCursorFolds()
		line = story.tab.cursorLine
		m.layoutStory()
	}
	rows, ok := story.layout.lineRanges[line]
	return rows, ok
}

func (m *AppModel) jumpToStoryRow(row int) {
	story := &m.story
	if visit := story.currentVisit(); visit.line > 0 && row != story.cursor {
		story.back = appendViewVisit(story.back, visit)
		story.forward = nil
	}
	m.moveStoryToRow(row, story.viewport.Height()/3)
}

func (m *AppModel) moveStoryToRow(row, screenRow int) {
	story := &m.story
	m.locationError = ""
	m.focused = commentPane
	story.setCursor(row)
	story.viewport.SetYOffset(story.cursor - screenRow)
	story.revealCursor()
	m.moveStoryViewerToCursor()
	m.sourceFlash.start(story.tab.path, story.sourceLine(story.cursor), true)
}

func (story *storySidebar) currentVisit() storyVisit {
	line := story.sourceLine(story.cursor)
	return storyVisit{line: line, wrappedRow: story.cursor - story.layout.lineRanges[line].start,
		screenRow: story.cursor - story.viewport.YOffset()}
}

func (m *AppModel) stepStoryHistory(forward bool) {
	story := &m.story
	from, to := &story.back, &story.forward
	if forward {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	visit := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	current := story.currentVisit()
	if rows, ok := m.storyRowsForLine(visit.line); ok {
		if current.line > 0 {
			*to = appendViewVisit(*to, current)
		}
		m.moveStoryToRow(min(rows.start+visit.wrappedRow, rows.end-1), visit.screenRow)
	}
}

func (m *AppModel) focusStoryFootnoteOrigin(origin footnoteOrigin, definition int) tea.Cmd {
	story := &m.story
	if story.tab.foldLineHidden(origin.lineRef, false) {
		story.tab.cursorLine = origin.line
		story.tab.revealCursorFolds()
		m.layoutStory()
	}
	target := origin.uri(definition)
	for _, link := range story.links {
		if link.uri == target {
			m.jumpToStoryRow(link.row)
			return nil
		}
	}
	return m.reportLocationError("Footnote reference is unavailable.")
}

func (story *storySidebar) sourceLine(row int) int {
	if row < 0 || row >= len(story.layout.rows) {
		return 0
	}
	return story.layout.rows[row].line
}

func (story *storySidebar) setCursor(row int) {
	previous := story.sourceLine(story.cursor)
	story.cursor = max(0, min(row, len(story.layout.rows)-1))
	if previous != story.sourceLine(story.cursor) {
		story.lineColumn = lineColumn{}
	}
	story.tab.markdown.leaveFootnote(lineRef{line: story.sourceLine(story.cursor)})
	story.reference = -1
	for i, ref := range story.refs {
		if ref.row == story.cursor {
			story.reference = i
			break
		}
	}
}

func (story *storySidebar) revealCursor() {
	if story.cursor < story.viewport.YOffset() {
		story.viewport.SetYOffset(story.cursor)
	} else if story.cursor >= story.viewport.YOffset()+story.viewport.Height() {
		story.viewport.SetYOffset(story.cursor - story.viewport.Height() + 1)
	}
}

func (story *storySidebar) scroll(rows int) {
	story.viewport.SetYOffset(story.viewport.YOffset() + rows)
	if p := story.viewer; p != nil {
		p.contentViewport.SetYOffset(story.viewport.YOffset())
		return
	}
	top := story.viewport.YOffset()
	cursor := max(top, min(story.cursor, top+story.viewport.Height()-1))
	if cursor != story.cursor {
		story.setCursor(cursor)
	}
}

func (m *AppModel) scrollStoryTable(line, direction int, atEdge bool, x int) bool {
	story := &m.story
	table := story.layout.horizontalBlockAtLine(line)
	if table == nil || table.window.maxOffset() == 0 {
		return false
	}
	if atEdge {
		switch x {
		case table.left - 1:
			direction = -1
		case table.left + table.window.width:
			direction = 1
		default:
			return false
		}
	}
	offset := table.window.clamp(table.window.offset + direction*max(1, table.window.width/2))
	if offset != table.window.offset {
		if p := story.viewer; p != nil {
			p.tab().setHorizontalOffset(table.startLine, offset)
		} else {
			story.tab.setHorizontalOffset(table.startLine, offset)
		}
		m.layoutStory()
	}
	return true
}

func (story *storySidebar) moveReference(step int) {
	if len(story.refs) == 0 {
		return
	}
	index := story.reference
	if index < 0 {
		for index+1 < len(story.refs) && story.refs[index+1].row < story.cursor {
			index++
		}
		if step < 0 {
			index++
		}
	}
	story.reference = (index + step + len(story.refs)) % len(story.refs)
	story.cursor = story.refs[story.reference].row
	story.tab.markdown.leaveFootnote(lineRef{line: story.sourceLine(story.cursor)})
	story.revealCursor()
}

func (m *AppModel) openStoryComment(file bool) {
	story := &m.story
	if m.readOnly {
		return
	}
	line := story.sourceLine(story.cursor)
	if line == 0 && !file {
		return
	}
	if file {
		line = 0
	}
	if m.focusSource(sourceLocation{path: story.document.Path(), line: line}) {
		if file {
			m.openFileComment()
		} else {
			m.openLineComment()
		}
	}
}

func (m *AppModel) handleStoryKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	story := &m.story
	if !m.storyFocused() {
		return nil, false
	}
	previous := story.cursor
	switch {
	case key.Matches(msg, keys.Up):
		story.setCursor(story.cursor - 1)
	case key.Matches(msg, keys.Down):
		story.setCursor(story.cursor + 1)
	case key.Matches(msg, keys.PageUp):
		story.scroll(-max(1, story.viewport.Height()-2))
	case key.Matches(msg, keys.PageDown):
		story.scroll(max(1, story.viewport.Height()-2))
	case key.Matches(msg, keys.Top):
		story.setCursor(0)
	case key.Matches(msg, keys.Bottom):
		story.setCursor(len(story.layout.rows) - 1)
	case key.Matches(msg, keys.HorizontalLeft):
		m.scrollStoryTable(story.sourceLine(story.cursor), -1, false, 0)
	case key.Matches(msg, keys.HorizontalRight):
		m.scrollStoryTable(story.sourceLine(story.cursor), 1, false, 0)
	case key.Matches(msg, keys.NextChange):
		story.moveReference(1)
	case key.Matches(msg, keys.PrevChange):
		story.moveReference(-1)
	case key.Matches(msg, keys.Confirm):
		if story.tab.toggleFold(lineRef{line: story.sourceLine(story.cursor)}) {
			m.layoutStory()
			return nil, true
		}
		if story.reference >= 0 {
			ref := story.refs[story.reference]
			m.flashReferenceChoice(referenceChoice{uri: ref.uri}, true)
			return m.focusStoryReference(ref.uri), true
		}
		m.openStoryComment(false)
	case msg.String() == "o" || msg.String() == "alt+o":
		line := story.sourceLine(story.cursor)
		var choices, outgoing []referenceChoice
		if line > 0 {
			copy := *m
			if index := slices.IndexFunc(m.tabs, func(tab FileTab) bool { return tab.path == story.tab.path }); index >= 0 {
				copy.activeTab = index
				if copy.tab().doc != nil {
					outgoing = copy.markdownDestinations(line, false)
				}
			}
		}
		for _, ref := range story.links {
			if story.sourceLine(ref.row) == line {
				start := len(choices)
				for _, choice := range outgoing {
					if choice.uri == ref.uri {
						choices = append(choices, choice)
					}
				}
				if len(choices) == start {
					choices = append(choices, referenceChoice{uri: ref.uri})
				}
			}
		}
		if copy, ok := story.tab.markdownCodeChoice(line, false); ok {
			choices = append(choices, copy)
		}
		cmd, _ := m.openLineDestinations(choices, true)
		return cmd, true
	case key.Matches(msg, keys.FileComment):
		m.openStoryComment(true)
	case msg.String() == "c":
		m.openStoryComment(false)
	case key.Matches(msg, keys.Cancel):
		m.focused = contentPane
		m.rebuildContent()
	default:
		return nil, false
	}
	story.revealCursor()
	if story.cursor != previous {
		m.moveStoryViewerToCursor()
	}
	return nil, true
}

func (m AppModel) storyFocused() bool {
	return m.focused == commentPane && m.sidebarView == storyView && m.sidebarVisible() && m.story.document != nil
}

func (m *AppModel) storyFrontmatterFocused(line int) bool {
	return m.storyFocused() && m.story.tab.markdown != nil && m.story.tab.markdown.after != nil &&
		line > 1 && line < m.story.tab.markdown.after.frontmatterEnd
}

func (m *AppModel) syncStoryFrontmatter() {
	story := &m.story
	if m.sidebarVisible() && story.document != nil && story.frontmatterFocused != m.storyFrontmatterFocused(story.sourceLine(story.cursor)) {
		m.layoutStory()
	}
}
