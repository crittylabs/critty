package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/document"
	"github.com/crittylabs/critty/v2/internal/review"
)

const storyGutterWidth = 1

type storyReference struct {
	uri string
	row int
}

type storySidebar struct {
	document  *review.AttachedDocument
	tab       FileTab
	viewport  viewport.Model
	layout    renderedContentLayout
	refs      []storyReference
	cursor    int
	reference int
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
	line := story.sourceLine(story.cursor)
	// Give the document renderer its own viewport and tab state. The other
	// tabs are available for reference lookup while the diff stays in place.
	pane := AppModel{
		tabs: slices.Clone(m.tabs), activeTab: index, focused: commentPane,
		contentViewport: viewport.New(), hideLineNumbers: true, readOnly: true,
		session: m.session, attachments: m.attachments, icons: m.icons,
		maxWrapWidth: m.maxWrapWidth, remoteImages: m.remoteImages,
	}
	pane.tabs[index] = story.tab
	pane.contentViewport.SetWidth(width)
	pane.contentViewport.SetHeight(m.commentViewport.Height())
	pane.tab().ensureHighlightCache()
	pane.prepareRenderedDisplay()
	pane.rebuildDocumentContent()
	offset := story.viewport.YOffset()
	story.tab = *pane.tab()
	story.layout, story.viewport = pane.contentLayout, pane.contentViewport
	if len(story.layout.rows) > 0 && story.layout.rows[len(story.layout.rows)-1].endOfFile {
		story.layout.rows = story.layout.rows[:len(story.layout.rows)-1]
	}
	content := strings.TrimSuffix(pane.contentViewport.GetContent(), "\n")
	if len(story.layout.rows) < len(pane.contentLayout.rows) {
		content = strings.TrimSuffix(content, "\n")
	}
	story.viewport.SetContent(content)
	story.viewport.SetYOffset(offset)
	story.refs = nil
	for row, line := range uv.NewStyledString(content).Lines(ansi.GraphemeWidth) {
		var previous string
		for _, cell := range line {
			uri := cell.Link.URL
			if uri != "" && uri != previous {
				if _, ok := sourceLink(uri); ok {
					story.refs = append(story.refs, storyReference{uri: uri, row: row})
				}
			}
			previous = uri
		}
	}
	cursor := story.cursor
	if line > 0 && story.sourceLine(cursor) != line {
		if replacement, ok := story.layout.lineRanges[line]; ok {
			cursor = replacement.start
		}
	}
	story.setCursor(cursor)
	story.revealCursor()
}

func (story storySidebar) view(focused, writable bool) string {
	view := story.viewport.View()
	if !focused || len(story.layout.rows) == 0 {
		return view
	}
	row := story.cursor - story.viewport.YOffset()
	rows := strings.Split(view, "\n")
	if row >= 0 && row < len(rows) {
		if writable {
			rows[row] = "+" + ansi.Cut(rows[row], storyGutterWidth, ansi.StringWidth(rows[row]))
		}
		rows[row] = fillSourceBackground(rows[row], story.viewport.Width(), sourceLineBackground(true, false))
	}
	return strings.Join(rows, "\n")
}

func (m *AppModel) focusStoryReference(uri string) tea.Cmd {
	if location, ok := sourceLink(uri); ok {
		m.clearTextSelection()
		if m.focusSource(location) {
			return nil
		}
	}
	return m.flashNotice("Story reference is outside the current review")
}

func (story *storySidebar) sourceLine(row int) int {
	if row < 0 || row >= len(story.layout.rows) {
		return 0
	}
	return story.layout.rows[row].line
}

func (story *storySidebar) setCursor(row int) {
	story.cursor = max(0, min(row, len(story.layout.rows)-1))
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
		if story.tab.horizontalOffsets == nil {
			story.tab.horizontalOffsets = make(map[int]int)
		}
		story.tab.horizontalOffsets[table.startLine] = offset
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
	if m.focused != commentPane || m.sidebarView != storyView || !m.sidebarVisible() || story.document == nil {
		return nil, false
	}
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
		if story.reference >= 0 {
			return m.focusStoryReference(story.refs[story.reference].uri), true
		}
		m.openStoryComment(false)
	case msg.String() == "o" || msg.String() == "alt+o":
		if story.reference >= 0 {
			return m.focusStoryReference(story.refs[story.reference].uri), true
		}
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
	return nil, true
}
