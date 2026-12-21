package tui

import (
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/icons"
)

// Text spans exclude gutters, annotations, images and split-diff padding.
type contentTextSpan struct {
	row, left, column   int
	panelInset          int
	ref                 lineRef
	text                string
	offset              int
	source              string
	tableSource         string
	tableContinuation   bool
	tableCell           int // one-based table column, zero outside a cell
	tableTextWidth      int // display width of the cell fragment, excluding padding and borders
	literal             bool
	mapped              bool
	wikiEmbed           bool
	atomic              bool
	hanging             int
	wrapsAtFence        bool
	compactFrontmatter  bool
	right               int
	clipLeft, clipRight int
}

type textPoint struct{ span, offset int }

type contentTextSelection struct {
	active, dragging bool
	marking, hasGoal bool
	wholeCell        bool
	retained         *document.Document // source of a selection retained across panel switches
	goalX            int
	tab              int
	anchor, cursor   textPoint
	spans            []contentTextSpan
	link             string
	target           contentMouseTarget
}

func (l *renderedContentLayout) appendSourceBlock(b *strings.Builder, block string, target contentMouseTarget, hanging ...int) {
	l.appendWrappedSourceBlock(b, block, target, 0, hanging...)
}

// Append the wrap mark after measuring the selectable text.
func (l *renderedContentLayout) appendWrappedSourceBlock(b *strings.Builder, block string, target contentMouseTarget, wrapWidth int, hanging ...int) {
	before := len(l.textSpans)
	l.addTextSpan(len(l.rows), 0, 0, block, target)
	if len(hanging) > 0 && len(l.textSpans) > before {
		l.textSpans[len(l.textSpans)-1].hanging = hanging[0]
	}
	if wrapWidth > 0 {
		block = markSourceWrap(block, wrapWidth)
	}
	l.appendBlock(b, block, target)
}

// appendSourceRow records one unwrapped source row whose plain text is
// already known, skipping the ANSI passes that recover it from the block.
func (l *renderedContentLayout) appendSourceRow(b *strings.Builder, block, plain string, target contentMouseTarget) {
	if plain == "" || target.line <= 0 || target.annotation {
		l.appendSourceBlock(b, block, target)
		return
	}
	l.textSpans = append(l.textSpans, contentTextSpan{row: len(l.rows), left: l.gutter + target.panelInset, panelInset: target.panelInset,
		ref: lineRef{line: target.line, side: target.side}, text: plain})
	l.appendBlock(b, block, target)
}

func (l *renderedContentLayout) addTextSpan(row, left, column int, text string, target contentMouseTarget) {
	if target.line <= 0 || target.annotation || text == "" {
		return
	}
	gutter := l.gutter + target.panelInset
	l.textSpans = append(l.textSpans, contentTextSpan{
		row: row, left: left + gutter, column: column, panelInset: target.panelInset,
		ref:  lineRef{line: target.line, side: target.side},
		text: plainAfterColumns(text, gutter),
	})
}

// plainAfterColumns returns text without styling and without its first n
// columns.  Walking the few leading graphemes of the plain text avoids
// measuring and cutting the whole styled row.
func plainAfterColumns(text string, n int) string {
	plain := ansi.Strip(text)
	columns, rest, state := 0, plain, -1
	for columns < n && rest != "" {
		var cluster string
		cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
		columns += ansi.StringWidth(cluster)
	}
	if columns == max(n, 0) {
		return rest
	}
	// A wide character straddles the boundary, or the text is shorter.
	return ansi.Strip(ansi.Cut(text, n, ansi.StringWidth(text)))
}

// Snap a terminal column to a complete grapheme, including wide characters.
func textColumnOffset(text string, column int) int {
	return len(ansi.Truncate(text, max(0, column), ""))
}

func (m *AppModel) startTextSelection(mouse tea.Mouse) {
	left, top, _, _ := m.contentBounds()
	x, row := mouse.X-left, mouse.Y-top+m.contentViewport.YOffset()
	if selection := m.contentLayout.textSelectionAt(m.activeTab, x, row, m.contentViewport.Width()); selection.active {
		m.textSelection = selection
		m.tab().selecting = false
	}
}

func (layout renderedContentLayout) textSelectionAt(tab, x, row, width int) contentTextSelection {
	if layout.hasQuoteGutter(x, row) {
		return contentTextSelection{}
	}
	for i, span := range layout.textSpans {
		if span.row != row {
			continue
		}
		right := width
		if row >= 0 && row < len(layout.columns) && span.column == 0 && layout.columns[row].split > 0 {
			right = layout.columns[row].split
		}
		if span.right > 0 {
			right = span.right
		}
		left := span.left
		if span.clipRight > 0 {
			right = span.left + ansi.StringWidth(span.text)
			left, right = max(left, span.clipLeft), min(right, span.clipRight)
		}
		if x >= left && x < right {
			point := textPoint{i, textColumnOffset(span.text, x-span.left)}
			return contentTextSelection{active: true, dragging: true, tab: tab,
				anchor: point, cursor: point, spans: slices.Clone(layout.textSpans)}
		}
	}
	return contentTextSelection{}
}

func (m *AppModel) updateTextSelection(mouse tea.Mouse, autoScroll bool) {
	left, top, _, bottom := m.contentBounds()
	if autoScroll && mouse.Y <= top {
		m.contentViewport.ScrollUp(1)
	} else if autoScroll && mouse.Y >= bottom-1 {
		m.contentViewport.ScrollDown(1)
	}
	row := min(max(mouse.Y, top), bottom-1) - top + m.contentViewport.YOffset()
	m.extendTextSelection(mouse.X-left, row)
}

func (m *AppModel) extendTextSelection(x, row int) {
	hadText := m.hasTextSelection()
	previous := m.textSelection.cursor
	m.textSelection.extend(x, row)
	if hadText != m.hasTextSelection() {
		m.recalculateLayout()
	} else if previous == m.textSelection.cursor {
		return
	} else if layout := &m.contentLayout; layout.selectionBase != "" {
		content := paintTextSelection(layout.selectionBase, m.textSelection, 0, layout.textSpans)
		m.renderSourceDecorations(content, layout.selectionWidth)
		return
	}
	m.rebuildContent()
}

func (s *contentTextSelection) extend(x, row int) {
	column := s.spans[s.anchor.span].column
	best := -1
	bestRow, bestColumn := int(^uint(0)>>1), int(^uint(0)>>1)
	for i, span := range s.spans {
		if span.column != column {
			continue
		}
		distance := span.row - row
		if distance < 0 {
			distance = -distance
		}
		if distance > bestRow {
			continue
		}
		right := span.right
		if right <= 0 {
			right = span.left + ansi.StringWidth(span.text)
		}
		left := span.left
		if span.clipRight > 0 {
			left, right = max(left, span.clipLeft), min(right, span.clipRight)
			if left >= right {
				continue
			}
		}
		horizontal := max(left-x, x-right, 0)
		if distance < bestRow || distance == bestRow && horizontal < bestColumn {
			best, bestRow, bestColumn = i, distance, horizontal
		}
	}
	if best >= 0 {
		span := s.spans[best]
		x := x - span.left
		if span.row < row {
			x = ansi.StringWidth(span.text)
		} else if span.row > row {
			x = 0
		}
		s.cursor = textPoint{best, textColumnOffset(span.text, x)}
	}
}

func (s contentTextSelection) bounds() (textPoint, textPoint) {
	a, b := s.anchor, s.cursor
	if a.span > b.span || a.span == b.span && a.offset > b.offset {
		a, b = b, a
	}
	if a != b {
		if s.spans[a.span].atomic {
			a.offset = 0
		}
		if s.spans[b.span].atomic {
			b.offset = len(s.spans[b.span].text)
		}
	}
	return a, b
}

func (m *AppModel) hasTextSelection() bool {
	s := m.textSelection
	return s.tab == m.activeTab && s.hasText()
}

func (s contentTextSelection) hasText() bool {
	return s.active && s.anchor != s.cursor
}

func (s *contentTextSelection) retainForPanelSwitch(doc *document.Document) {
	if s.hasText() {
		s.retained = doc
	}
}

func (m *AppModel) hasSelectedSourceText() bool {
	return m.hasTextSelection() || m.story.selection.hasText()
}

type selectedSourceRange struct {
	first, last contentTextSpan
	start, end  int
	raw         bool
}

func (m *AppModel) selectedSourceRanges() ([]selectedSourceRange, map[lineRef]string) {
	s := m.textSelection
	if !s.active || s.tab != m.activeTab {
		return nil, nil
	}
	a, b := s.bounds()
	if a == b {
		return nil, nil
	}
	if s.wholeCell {
		first, last := s.spans[a.span], s.spans[b.span]
		tab := m.tab()
		if line := tab.formattedLine(first.ref); line != nil && first.tableCell > 0 && first.tableCell <= len(line.cells) {
			cell := line.cells[first.tableCell-1]
			offset := tab.markdown.after.offsets[first.ref.line-1]
			return []selectedSourceRange{{first, last, offset + cell[0], offset + cell[1], true}}, nil
		}
		return nil, nil
	}
	column := s.spans[a.span].column
	var ranges []selectedSourceRange
	rawLines := make(map[lineRef]string)
	for i := a.span; i <= b.span; i++ {
		span := s.spans[i]
		if span.column != column {
			continue
		}
		rawLines[span.ref] = span.source
		start, end := span.offset, span.offset+len(span.text)
		if i == a.span {
			start += a.offset
		}
		if i == b.span {
			end = span.offset + b.offset
		}
		if span.literal {
			start = span.offset + tableSourceOffset(span.tableSource[span.offset:], span.text, start-span.offset, false)
			end = span.offset + tableSourceOffset(span.tableSource[span.offset:], span.text, end-span.offset, true)
		}
		raw := false
		if m.tab().isMarkdown && !m.tab().markdownSourceAt(span.ref.line, span.ref.side == "old") {
			m.tab().ensureMarkdownCache()
			source := m.tab().markdown.after
			if span.ref.side == "old" {
				source = m.tab().markdown.before
			}
			if source != nil && span.ref.line > 0 && span.ref.line <= len(source.lines) {
				line := &source.lines[span.ref.line-1]
				if span.wikiEmbed {
					start, end = 0, len(line.source)
				} else if line.previewTokens != nil {
					var found bool
					start, end, found = line.previewSourceRange(start, end)
					if !found {
						continue
					}
				} else {
					start, end = line.sourceOffset(start, false), line.sourceOffset(end, true)
				}
				start += source.offsets[span.ref.line-1]
				end += source.offsets[span.ref.line-1]
				raw = true
			}
		}
		if !raw && !span.literal {
			t := m.tab()
			swatches := t.codeSwatches(span.source)
			start = swatches.sourceDisplayOffset(span.source, start, t.symbols)
			end = swatches.sourceDisplayOffset(span.source, end, t.symbols)
		}
		first, last := span, span
		if raw {
			source := m.tab().markdown.after
			if span.ref.side == "old" {
				source = m.tab().markdown.before
			}
			first.ref.line = max(1, sort.Search(len(source.offsets), func(i int) bool { return source.offsets[i] > start }))
			last.ref.line = max(first.ref.line, sort.Search(len(source.offsets), func(i int) bool { return source.offsets[i] >= end }))
		}
		if len(ranges) > 0 {
			previous := &ranges[len(ranges)-1]
			// Merge overlapping previews, but keep disjoint rows of a sorted table in display order.
			if previous.raw && raw && previous.last.ref.side == span.ref.side &&
				end >= previous.start && first.ref.line <= previous.last.ref.line+1 {
				previous.start, previous.end = min(previous.start, start), max(previous.end, end)
				previous.last = last
				continue
			}
			if !previous.raw && !raw && (previous.last.ref == span.ref || previous.last.ref.side == span.ref.side && previous.last.ref.line+1 == span.ref.line) {
				previous.last, previous.end = span, end
				continue
			}
		}
		ranges = append(ranges, selectedSourceRange{first, last, start, end, raw})
	}
	return ranges, rawLines
}

func (m *AppModel) selectedText() string {
	ranges, rawLines := m.selectedSourceRanges()
	var result strings.Builder
	for i, r := range ranges {
		if i > 0 {
			result.WriteByte('\n')
		}
		if m.tab().isMarkdown && !m.tab().markdownSourceAt(r.first.ref.line, r.first.ref.side == "old") {
			m.tab().ensureMarkdownCache()
			source := m.tab().markdown.after
			if r.first.ref.side == "old" {
				source = m.tab().markdown.before
			}
			if source != nil && r.first.ref.line > 0 && r.last.ref.line <= len(source.lines) {
				if r.raw {
					result.WriteString(source.copySourceRange(r.start, r.end))
					continue
				}
				start, end := r.start, r.end
				start = source.lines[r.first.ref.line-1].sourceOffset(start, false)
				end = source.lines[r.last.ref.line-1].sourceOffset(end, true)
				result.WriteString(source.copySourceRange(source.offsets[r.first.ref.line-1]+start, source.offsets[r.last.ref.line-1]+end))
				continue
			}
		}
		for line := r.first.ref.line; line <= r.last.ref.line; line++ {
			raw := rawLines[lineRef{line: line, side: r.first.ref.side}]
			start, end := 0, len(raw)
			if line == r.first.ref.line {
				start = rawTextOffset(raw, raw, r.start, false)
			}
			if line == r.last.ref.line {
				end = rawTextOffset(raw, raw, r.end, true)
			}
			if line > r.first.ref.line {
				result.WriteByte('\n')
			}
			result.WriteString(raw[start:end])
		}
	}
	return result.String()
}

func (m *AppModel) clearTextSelection() {
	hadText := m.hasTextSelection()
	m.textSelection = contentTextSelection{}
	if hadText {
		m.recalculateLayout()
	}
	m.rebuildContent()
}

func (m *AppModel) rangeSelecting() bool {
	if m.isearch.active {
		return false
	}
	if m.modal != noModal {
		if editor := m.focusedLineEditor(); editor != nil {
			return editor.Focused() && editor.hasSelection()
		}
		return m.isTextModal() && m.modalTextarea.Focused() && (m.editorMark || m.modalTextarea.HasSelection())
	}
	if m.focused == commitPane {
		return m.comparison.lineSelecting || m.comparison.selection.hasText()
	}
	return m.story.selection.hasText() || m.textSelection.marking || m.hasTextSelection() ||
		len(m.tabs) > 0 && m.tab().selecting
}

func (m *AppModel) cancelRangeSelection() {
	if m.modal != noModal {
		if editor := m.focusedLineEditor(); editor != nil {
			editor.clearSelection()
		} else {
			m.editorMark = false
			m.editorDragging = false
			m.modalTextarea.ClearSelection()
		}
		return
	}
	if m.focused == commitPane {
		m.clearCommitSelection()
		return
	}
	if m.story.viewer != nil {
		m.clearStoryTextSelection()
	} else {
		m.story.selection = contentTextSelection{}
	}
	if m.caretMode && m.textSelection.active && m.textSelection.retained == nil {
		m.textSelection.anchor = m.textSelection.cursor
		m.textSelection.marking = false
		m.textSelection.dragging = false
	} else {
		m.textSelection = contentTextSelection{}
	}
	m.lineDrag = mouseLineDrag{}
	if len(m.tabs) > 0 {
		m.tab().selecting = false
		m.tab().blockSelection = blockLineSelection{}
	}
	m.rebuildContent()
}

func (m *AppModel) selectionNotice(msg tea.Msg, before bool, noticeBefore uint64) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg, tea.PasteMsg:
	default:
		return nil
	}
	if m.notice.generation != noticeBefore || m.locationError != "" || m.clipboardStatus != "" {
		return nil
	}
	after := m.rangeSelecting()
	switch {
	case !before && after:
		return m.setFooterNotice("Selection started", false)
	case before && !after:
		return m.setFooterNotice("Selection cleared", false)
	default:
		return nil
	}
}

func (m *AppModel) copySelectedText() tea.Cmd {
	if m.story.viewer != nil && m.story.selection.hasText() {
		return m.copyStoryViewerSelection()
	}
	var text string
	if m.story.selection.hasText() {
		selection := m.story.selectionModel()
		text = selection.selectedText()
	} else {
		text = m.selectedText()
	}
	if text == "" {
		return nil
	}
	m.flashSelectedText()
	if m.caretMode && m.hasTextSelection() && m.textSelection.retained == nil {
		m.textSelection.anchor = m.textSelection.cursor
		m.textSelection.marking = false
	} else {
		m.textSelection = contentTextSelection{}
	}
	m.story.selection = contentTextSelection{}
	m.recalculateLayout()
	m.rebuildContent()
	m.locationError = copiedTextNotice
	return m.copyText(text)
}

const copiedTextNotice = "Copied text to kill ring and system clipboard"

// copyText puts text on the kill ring and the system clipboard.
func (m *AppModel) copyText(text string) tea.Cmd {
	m.killRing.interrupt()
	m.killRing.add(text, false)
	m.killRing.interrupt()
	return tea.SetClipboard(text)
}

// copyLineEditorSelection copies the selected text of a single-line input.
func (m *AppModel) copyLineEditorSelection(editor *lineEditor) tea.Cmd {
	text := editor.selectedText()
	if text == "" {
		return nil
	}
	editor.clearSelection()
	m.recalculateLayout()
	m.locationError = copiedTextNotice
	return m.copyText(text)
}

// modalSelectedText returns the text selected in the open dialog's focused
// input: a single-line field or the comment editor.
func (m *AppModel) modalSelectedText() string {
	if editor := m.focusedLineEditor(); editor != nil {
		return editor.selectedText()
	}
	if m.isTextModal() && m.modalTextarea.Focused() {
		return m.modalTextarea.SelectedText()
	}
	return ""
}

// copyModalSelection copies the open dialog's selection and clears it.
func (m *AppModel) copyModalSelection() tea.Cmd {
	if editor := m.focusedLineEditor(); editor != nil {
		return m.copyLineEditorSelection(editor)
	}
	m.editorMark = false
	text := m.modalSelectedText()
	if text == "" {
		return nil
	}
	m.modalTextarea.ClearSelection()
	m.clipboardStatus = copiedTextNotice
	return m.copyText(text)
}

// focusedLineEditor returns the single-line input receiving keys, if any.
func (m *AppModel) focusedLineEditor() *lineEditor {
	if m.projectSearchFocused() {
		return m.search.editor()
	}
	switch {
	case m.modal == gotoLineModal:
		return &m.lineInput
	case m.modal == fileSelectModal:
		return &m.fileSelect.input
	case (m.modal == noModal || m.isearch.target.modalSearch()) && m.isearch.active && m.isearch.editing:
		return &m.isearchInput
	}
	return nil
}

// lineEditorColumns returns the screen column where the focused input's
// text starts and its width.
func (m *AppModel) lineEditorColumns() (left, width int, ok bool) {
	if m.projectSearchFocused() {
		layout := m.projectLayout()
		return layout.left, layout.width, true
	}
	switch {
	case m.modal == gotoLineModal || m.modal == fileSelectModal:
		prompt := gotoLinePrompt
		if m.modal == fileSelectModal {
			prompt = fileSelectPrompt
		}
		for _, region := range m.modalMouseRegions() {
			if region.action.lineInput {
				left, width = lineEditorColumns(prompt, region.rect)
				return left, width, true
			}
		}
		return 0, 0, false
	case m.isearch.active && m.isearch.editing:
		left, width = m.isearchEditColumns()
		if m.isearch.target.modalSearch() {
			for _, region := range m.modalMouseRegions() {
				if region.action.search == isearchInput {
					return left + region.rect.left, width, true
				}
			}
			return 0, 0, false
		}
		return left, width, true
	}
	return 0, 0, false
}

// lineEditorColumns returns where an input's text starts within its region
// and the width left after the prompt.
func lineEditorColumns(prompt string, rect mouseRect) (left, width int) {
	promptWidth := lipgloss.Width(prompt)
	return rect.left + promptWidth, max(1, rect.right-rect.left-promptWidth)
}

// lineEditorCursor returns the terminal cursor of an input relative to its
// region, or nil when it is not focused.
func lineEditorCursor(editor lineEditor, prompt string, rect mouseRect) *tea.Cursor {
	_, width := lineEditorColumns(prompt, rect)
	c := editor.cursor(width)
	if c != nil {
		c.X += lipgloss.Width(prompt)
	}
	return c
}

func (m AppModel) copyTextButton() string {
	return renderFooterAction(m.icons.Label(icons.Copy, "Copy text"))
}

// Wrapping can omit spaces between words. Keep those spaces when copying
// across two displayed rows of the same source line.
func (m *AppModel) prepareTextSpans() {
	tab := m.tab()
	if tab.markdown != nil {
		m.contentLayout.textSpans = slices.DeleteFunc(m.contentLayout.textSpans, func(span contentTextSpan) bool {
			return tab.panelBar(span.ref) != nil
		})
	}
	type flow struct {
		text   string
		source string
		offset int
		atomic bool
	}
	type flowKey struct {
		ref    lineRef
		column int
	}
	flows := make(map[flowKey]*flow)
	oldLines := make(map[int]string)
	for _, lines := range m.tab().deletedAfter {
		for _, line := range lines {
			oldLines[line.OldLineNum] = line.Content
		}
	}
	for i := range m.contentLayout.textSpans {
		span := &m.contentLayout.textSpans[i]
		if span.mapped {
			continue
		}
		if span.hanging > 0 {
			span.text = plainAfterColumns(span.text, span.hanging)
			span.left += span.hanging
			span.hanging = 0
		}
		key := flowKey{span.ref, span.column}
		f := flows[key]
		if f == nil {
			value := span.source
			t := m.tab()
			if value == "" {
				if span.ref.side == "old" {
					value = oldLines[span.ref.line]
				} else if t.doc != nil && t.doc.HasLine(span.ref.line) {
					value = t.doc.Lines[span.ref.line-1]
				}
			}
			raw := value
			atomic := false
			if t.isMarkdown && !t.markdownSourceAt(span.ref.line, span.ref.side == "old") {
				display, plain, _, measured := t.markdownDisplayLineInfo(span.ref.line, span.ref.side == "old", value, nil, nil)
				value = plain
				if !measured {
					value = ansi.Strip(display)
				}
				if t.markdown != nil {
					source := t.markdown.after
					if span.ref.side == "old" {
						source = t.markdown.before
					}
					if source != nil && span.ref.line > 0 && span.ref.line <= len(source.lines) {
						atomic = source.lines[span.ref.line-1].thematicBreak
					}
				}
			} else if colors := t.codeSwatches(raw); len(colors) > 0 {
				value = colors.plain(raw, t.symbols)
			} else if plain, _, ok := t.displayLineInfo(span.ref.line - 1); ok && span.ref.side != "old" && span.source == "" {
				value = plain
			} else {
				value = displaySourceText(value)
			}
			f = &flow{text: value, source: raw, atomic: atomic}
			flows[key] = f
		}
		if span.literal {
			span.offset = f.offset
			span.tableSource = f.text
			f.offset += tableSourceOffset(f.text[f.offset:], span.text, len(span.text), true)
		} else if offset := strings.Index(f.text[f.offset:], span.text); offset >= 0 {
			span.offset = f.offset + offset
			f.offset += offset + len(span.text)
		}
		span.source = f.source
		span.atomic = f.atomic
	}
}

func (m *AppModel) decorateTextSelection(content string) string {
	m.prepareTextSpans()
	s := m.textSelection
	if !s.active {
		return content
	}
	if s.tab != m.activeTab || s.retained != nil && s.retained != m.tab().doc || s.retained == nil && !slices.EqualFunc(s.spans, m.contentLayout.textSpans, func(a, b contentTextSpan) bool {
		a.row, a.left, a.right = b.row, b.left, b.right
		a.clipLeft, a.clipRight = b.clipLeft, b.clipRight
		return a == b
	}) {
		m.textSelection = contentTextSelection{}
		m.recalculateLayout()
		return content
	}
	if s.retained == nil {
		s.spans = slices.Clone(m.contentLayout.textSpans)
		m.textSelection.spans = s.spans
	}
	return paintTextSelection(content, s, 0, m.contentLayout.textSpans)
}

func (s contentTextSelection) visibleRects(visible []contentTextSpan) []mouseRect {
	if !s.hasText() {
		return nil
	}
	a, b := s.bounds()
	column := s.spans[a.span].column
	type spanKey struct {
		ref            lineRef
		column, offset int
		text           string
	}
	var visibleBySource map[spanKey]contentTextSpan
	if s.retained != nil {
		visibleBySource = make(map[spanKey]contentTextSpan, len(visible))
		for _, span := range visible {
			visibleBySource[spanKey{span.ref, span.column, span.offset, span.text}] = span
		}
	}
	var rects []mouseRect
	for i := a.span; i <= b.span; i++ {
		span := s.spans[i]
		if span.column != column {
			continue
		}
		if s.retained != nil {
			current, ok := visibleBySource[spanKey{span.ref, span.column, span.offset, span.text}]
			if !ok {
				continue
			}
			span = current
		}
		start, end := 0, len(span.text)
		if i == a.span {
			start = a.offset
		}
		if i == b.span {
			end = b.offset
		}
		x, y := span.left+ansi.StringWidth(span.text[:start]), span.left+ansi.StringWidth(span.text[:end])
		if s.wholeCell {
			x = span.left + 1
			if strings.HasSuffix(span.text, "│") {
				y--
			}
		} else if span.tableContinuation {
			// The leading border is repeated on continuation rows for display.
			x = max(x, span.left+1)
		}
		if span.clipRight > 0 {
			x, y = max(x, span.clipLeft), min(y, span.clipRight)
		}
		if x >= y {
			continue
		}
		rects = append(rects, mouseRect{left: x, right: y, top: span.row, bottom: span.row + 1})
	}
	return rects
}

func paintTextSelection(content string, s contentTextSelection, offset int, visible []contentTextSpan) string {
	if !s.hasText() {
		return content
	}
	rows := strings.Split(content, "\n")
	for _, rect := range s.visibleRects(visible) {
		x, y := rect.left, rect.right
		rowIndex := rect.top - offset
		if rowIndex < 0 || rowIndex >= len(rows) {
			continue
		}
		row := rows[rowIndex]
		selected := paintInlineColors(textSelectionBg, ansi.Cut(row, x, y), inlineColorOptions{
			override: true, adjustContrast: true,
		})
		rows[rowIndex] = ansi.Cut(row, 0, x) + selected + ansi.Cut(row, y, lipgloss.Width(row))
	}
	return strings.Join(rows, "\n")
}
