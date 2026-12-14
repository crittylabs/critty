package tui

import (
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	"github.com/charmbracelet/x/ansi"
)

type editorSearchIndex struct {
	draftStart int // first draft entry in the search index
	draftRow   int // first wrapped draft row, after the reference pane
	column     int // byte offset of the original draft cursor
	preview    *textarea.Model
}

func (m AppModel) commentSearchAvailable() bool {
	switch m.modal {
	case commentModal, fileCommentModal, editModal, replyModal:
		return true
	}
	return false
}

func (m AppModel) editorThreadID() string {
	if q := m.askAI; q != nil {
		if q.ThreadID != "" {
			return q.ThreadID
		}
		return q.Anchor.ContextID
	}
	return m.editingID
}

func (m AppModel) layoutEditorActions(buttons []modalButtonSpec, width, top int) (string, []modalMouseRegion) {
	if m.isearch.target == searchEditor {
		return m.modalSearchFooter(width, top)
	}
	return layoutModalActions(append(buttons, m.editorPreviewButtons()...), width, top)
}

func (m AppModel) editorSearchSeparatorPrefix(prefix string) string {
	if m.isearch.target == searchEditor && strings.HasSuffix(prefix, "\n\n") {
		return strings.TrimSuffix(prefix, "\n")
	}
	return prefix
}

func (m *AppModel) startEditorSearch() {
	m.isearch = isearchState{isearchOptions: m.isearch.isearchOptions, active: true, target: searchEditor, originTab: -1}
	m.indexEditorSearch()
}

func (m *AppModel) indexEditorSearch() {
	s := &m.isearch
	layout := &searchLayout{}
	index := editorSearchIndex{}
	edited := m.editingReplyID
	if m.modal == editModal && edited == "" {
		edited = m.editingID
	}
	if m.askAI != nil {
		edited = m.askAI.ItemID
	}
	if id := m.editorThreadID(); id != "" {
		if c, _ := m.driftedComment(id); c.ID != "" {
			earlier := map[string]bool{}
			for _, msg := range m.threadMessages(c, "") {
				id := msg.c.ID
				if msg.r != nil {
					id = msg.r.ID
				}
				if id == edited {
					break
				}
				earlier[id] = true
			}
			_, thread, top := m.editorReference(m.modalInnerWidth())
			index.draftRow = top + len(thread.lines)
			for i, id := range thread.ids {
				if !earlier[id] {
					continue
				}
				end := len(thread.lines)
				if i+1 < len(thread.starts) {
					end = thread.starts[i+1]
				}
				for row := thread.starts[i] + 1; row < end-1; row++ {
					plain := ansi.Strip(thread.lines[row])
					// A framed message has a border and one padding cell on each side.
					body := strings.TrimRight(ansi.Cut(plain, 1+threadPadding, max(1+threadPadding, ansi.StringWidth(plain)-1-threadPadding)), " ")
					if body == "" {
						continue
					}
					start := len(ansi.Cut(plain, 0, 1+threadPadding))
					entry := searchLayoutEntry{text: body}
					entry.mapRow(body, 0, top+row, start)
					layout.entries = append(layout.entries, entry)
				}
			}
		}
	}
	index.draftStart = len(layout.entries)
	// Search uses its own textarea viewport. Previews cannot change the saved
	// cursor, selection, or scroll position of the underlying draft.
	preview := newModalTextarea()
	preview.CharLimit = 0
	preview.Prompt = m.modalTextarea.Prompt
	preview.SetWidth(m.modalTextarea.Width())
	preview.SetHeight(m.modalTextarea.Height())
	preview.Focus()
	preview.SetValue(m.modalTextarea.Value())
	index.preview = &preview
	row := index.draftRow
	for line := range strings.SplitSeq(m.modalTextarea.Value(), "\n") {
		entry := searchLayoutEntry{text: line}
		pos := 0
		for _, runes := range textareaWrap([]rune(line), m.modalTextarea.Width()) {
			pos = entry.mapRow(string(runes), pos, row, len(m.modalTextarea.Prompt))
			row++
		}
		layout.entries = append(layout.entries, entry)
	}
	line := index.draftStart + m.modalTextarea.Line()
	runes := []rune(layout.entries[line].text)
	index.column = len(string(runes[:min(m.modalTextarea.Column(), len(runes))]))
	s.origin.line = line + 1
	s.editor, s.layout = index, layout
	m.isearchFromOrigin()
}

func (m *AppModel) editorMatchPosition() (int, int) {
	s := &m.isearch
	entry := s.match.ref.line - 1
	return entry - s.editor.draftStart, utf8.RuneCountInString(s.layout.entries[entry].text[:s.match.start])
}

func (m *AppModel) positionEditorPreview() {
	line, col := m.editorMatchPosition()
	setTextareaCursorAt(m.isearch.editor.preview, line, col)
}

func (m *AppModel) keepEditorMatch() {
	if m.isearch.match.ref.line <= m.isearch.editor.draftStart {
		m.modalReferenceOffset = m.isearch.match.index
		return
	}
	line, col := m.editorMatchPosition()
	m.modalTextarea.ClearSelection()
	setTextareaCursorAt(&m.modalTextarea, line, col)
	m.modalFocus = 0
	m.modalTextarea.Focus()
}
