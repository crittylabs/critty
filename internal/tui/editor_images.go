package tui

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/rivo/uniseg"
)

// editorImageDelay is the typing pause after which image references in the
// comment editor are re-read, so a reference being typed is not loaded on
// every keystroke.
const editorImageDelay = 400 * time.Millisecond

const maxEditorImages = 16

type editorImageRef struct {
	line int
	key  commentImageKey
}

// editorImageState tracks previews under image references in the comment
// editor.  value is the text the refs were read from; pending is the latest
// text awaiting the debounce.
type editorImageState struct {
	active  bool
	value   string
	pending string
	width   int
	refs    []editorImageRef
	seq     int
}

type editorImagesMsg struct{ seq int }

// editorModal returns the comment editor that is open or waits beneath a
// confirmation or the lightbox, or noModal.
func (m AppModel) editorModal() modalType {
	modal := m.modal
	switch modal {
	case discardChangesModal:
		modal = m.discardReturn
	case deleteConfirmModal:
		modal = m.deleteReturn
	case lightboxModal:
		modal = m.lightbox.returnTo
	}
	switch modal {
	case formTextModal:
		if _, item := m.editingFormItem(); item != nil && item.Type != "" {
			return noModal
		}
		return modal
	case commentModal, fileCommentModal, replyModal, editModal:
		return modal
	}
	return noModal
}

func (m AppModel) editorImagesActive() bool {
	return m.editorModal() != noModal && slices.ContainsFunc(m.editorImages.refs, func(ref editorImageRef) bool {
		return m.commentImages[ref.key] != nil
	})
}

// scheduleEditorImages reads image references when the editor opens and,
// after edits, once typing pauses.
func (m *AppModel) scheduleEditorImages() tea.Cmd {
	if !m.allowsProjectPath("") {
		return nil
	}
	if m.editorModal() == noModal {
		if m.editorImages.active {
			m.editorImages = editorImageState{}
		}
		return nil
	}
	value := m.modalTextarea.Value()
	if !m.editorImages.active {
		m.editorImages.active = true
		m.applyEditorImages(value)
		return nil
	}
	if m.editorImages.width != m.modalTextarea.Width() {
		m.applyEditorImages(m.editorImages.value)
	}
	if value == m.editorImages.value || value == m.editorImages.pending {
		return nil
	}
	m.editorImages.pending = value
	m.editorImages.seq++
	seq := m.editorImages.seq
	return tea.Tick(editorImageDelay, func(time.Time) tea.Msg { return editorImagesMsg{seq} })
}

func (m *AppModel) finishEditorImagesDelay(msg editorImagesMsg) {
	if msg.seq == m.editorImages.seq && m.editorImages.active && m.editorModal() != noModal {
		m.applyEditorImages(m.editorImages.pending)
	}
}

func (m *AppModel) applyEditorImages(value string) {
	s := &m.editorImages
	s.value, s.pending, s.width, s.refs = value, value, m.modalTextarea.Width(), nil
	remaining := maxEditorImages
	for _, ref := range markdownImageRefs(value) {
		if remaining == 0 {
			break
		}
		target, ok := m.commentImageTarget(ref.destination)
		if !ok {
			continue
		}
		key := commentImageKey{target: target, width: s.width}
		s.refs = append(s.refs, editorImageRef{line: ref.line, key: key})
		if m.canPreviewImage(target) {
			m.commentImageSide(key)
			remaining--
		}
	}
	for _, ref := range m.renderedRefs(value, m.editorSuggestionLexer()) {
		if remaining == 0 {
			break
		}
		key := commentImageKey{width: s.width, renderKind: ref.renderKind, renderBody: ref.renderBody, inline: ref.renderInline, dark: terminalIsDark, editor: true}
		s.refs = append(s.refs, editorImageRef{line: ref.line, key: key})
		m.commentImageSide(key)
		remaining--
	}
}

// editorImageBlocks returns the preview rows to insert after each wrapped
// text row, keyed by that row's index in the whole editor text.
func (m AppModel) editorImageBlocks() map[int][]string {
	s := m.editorImages
	if !s.active || !m.images.enabled || m.images.hidden || len(s.refs) == 0 {
		return nil
	}
	lineEnds := textareaLineEnds(m.modalTextarea)
	byLine := make(map[int][]imagePreviewBlock)
	for _, ref := range s.refs {
		side := m.commentImages[ref.key]
		block := imagePreviewBlock{remote: ref.key.target.url != "", allowed: m.canPreviewImage(ref.key.target), failed: side != nil && side.failed}
		if side != nil && !side.failed && side.image != nil && side.image.ready {
			var uri string
			if ref.key.renderBody == "" {
				uri = ref.key.target.uri()
			}
			block.content = side.image.linkedPlaceholder(uri)
		}
		if ref.key.renderBody == "" || block.content != "" {
			byLine[ref.line] = append(byLine[ref.line], block)
		}
	}
	blocks := make(map[int][]string)
	indent := strings.Repeat(" ", lipgloss.Width(m.modalTextarea.Prompt))
	for line, items := range byLine {
		if line < 1 || line > len(lineEnds) {
			continue
		}
		for _, row := range m.packImagePreviewBlocks(items, s.width) {
			for _, text := range strings.Split(row, "\n") {
				blocks[lineEnds[line-1]] = append(blocks[lineEnds[line-1]], indent+text)
			}
		}
	}
	return blocks
}

// editorView renders the editor with previews under the visible rows of
// their references, and returns each view row's text row, -1 for previews.
func (m AppModel) editorView() (string, []int) {
	m.modalTextarea.SetStyles(m.commentTextareaStyles())
	view := m.highlightEditor(m.modalTextarea.View())
	if s := &m.isearch; s.target == searchEditor && s.re != nil {
		rows := strings.Split(view, "\n")
		view = strings.Join(s.highlightLayoutRows(rows, s.editor.draftRow+m.modalTextarea.ScrollYOffset()), "\n")
	}
	blocks := m.editorImageBlocks()
	rows := strings.Split(view, "\n")
	if len(blocks) == 0 {
		textRows := make([]int, len(rows))
		for i := range rows {
			textRows[i] = i
		}
		return view, textRows
	}
	offset := m.modalTextarea.ScrollYOffset()
	var out []string
	var textRows []int
	for i, row := range rows {
		out = append(out, row)
		textRows = append(textRows, i)
		for _, block := range blocks[offset+i] {
			out = append(out, block)
			textRows = append(textRows, -1)
		}
	}
	return strings.Join(out, "\n"), textRows
}

// editorTextRow maps a row of the rendered editor to the visible text row
// it shows, or -1 for a preview row.
func (m AppModel) editorTextRow(viewRow int) int {
	_, textRows := m.editorView()
	if viewRow < 0 || viewRow >= len(textRows) {
		return viewRow
	}
	return textRows[viewRow]
}

// editorCursor returns the editor's terminal cursor, moved past preview
// rows inserted above it.
func (m AppModel) editorCursor() *tea.Cursor {
	cursor := m.modalTextarea.Cursor()
	if cursor == nil || m.editorModal() == noModal {
		return cursor
	}
	_, textRows := m.editorView()
	for i, row := range textRows {
		if row == cursor.Y {
			cursor.Y = i
			break
		}
	}
	return cursor
}

// textareaLineEnds returns, for each line of the text, the index of its last
// wrapped row in the editor.
func textareaLineEnds(ta textarea.Model) []int {
	width := ta.Width()
	ends := make([]int, 0, ta.LineCount())
	row := -1
	for _, line := range strings.Split(ta.Value(), "\n") {
		row += len(textareaWrap([]rune(line), width))
		ends = append(ends, row)
	}
	return ends
}

// textareaWrap mirrors the soft wrapping of charm.land/bubbles textarea so
// previews can be placed after the rows of a line.  Keep in step with the
// textarea's wrap function; textareaLineEnds is checked against the real
// textarea in tests.
func textareaWrap(runes []rune, width int) [][]rune {
	var (
		lines  = [][]rune{{}}
		word   = []rune{}
		row    int
		spaces int
	)
	spaceRunes := func(n int) []rune { return []rune(strings.Repeat(" ", n)) }
	for g := uniseg.NewGraphemes(string(runes)); g.Next(); {
		if cluster := g.Runes(); len(cluster) == 1 && unicode.IsSpace(cluster[0]) {
			spaces++
		} else {
			word = append(word, cluster...)
		}
		if spaces > 0 {
			if uniseg.StringWidth(string(lines[row]))+uniseg.StringWidth(string(word))+spaces > width {
				row++
				lines = append(lines, []rune{})
			}
			lines[row] = append(lines[row], word...)
			lines[row] = append(lines[row], spaceRunes(spaces)...)
			spaces = 0
			word = nil
		} else {
			if uniseg.StringWidth(string(word))+g.Width() > width {
				if len(lines[row]) > 0 {
					row++
					lines = append(lines, []rune{})
				}
				lines[row] = append(lines[row], word...)
				word = nil
			}
		}
	}
	lineWidth := uniseg.StringWidth(string(lines[row])) + uniseg.StringWidth(string(word)) + spaces
	if lineWidth > width {
		row++
		lines = append(lines, []rune{})
	}
	lines[row] = append(lines[row], word...)
	if lineWidth == width {
		// Bubbles keeps the whole final word on its row and puts only the
		// end-of-line cursor cell on the continuation.
		row++
		lines = append(lines, []rune{})
	}
	lines[row] = append(lines[row], spaceRunes(spaces+1)...)
	return lines
}

func (m AppModel) editorPreviewButtons() []modalButtonSpec {
	if m.editorModal() == noModal {
		return nil
	}
	state := "on"
	if m.images.hidden {
		state = "off"
	} else if !m.images.enabled {
		state = "N/A"
	}
	buttons := []modalButtonSpec{{rendered: m.renderModalButton("Images: "+state, "M-i", false), action: modalMouseAction{toggleImages: true}}}
	if m.commentSearchAvailable() {
		buttons = append(buttons, modalButtonSpec{rendered: m.renderModalButton("Search", "C-r", false), action: modalMouseAction{search: isearchStart}})
	}
	return buttons
}
