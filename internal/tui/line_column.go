package tui

import "unicode/utf8"

// lineColumn is a position inside the cursor line, as a byte offset in the
// line's source.  Incremental search, link navigation, and caret browsing
// leave one behind and start from the one they find, so that each continues
// where another stopped.  It holds only while the cursor stays on the line;
// on any other line the position is the start of the line.
type lineColumn struct {
	path   string
	ref    lineRef
	column int
}

// cursorColumn returns the position in the cursor line: the caret while
// caret browsing, else the remembered column, else the start of the line.
func (m *AppModel) cursorColumn() int {
	if len(m.tabs) == 0 {
		return 0
	}
	if p, ok := m.caretPoint(); ok && m.textSelection.active {
		return m.pointSourceColumn(p)
	}
	t := m.tab()
	if c := m.lineColumn; c.path == t.path && c.ref == (lineRef{line: t.cursorLine, side: t.cursorSide}) && !t.cursorOnAnnotation {
		return c.column
	}
	return 0
}

// forgetMovedColumn drops the remembered position once the cursor has left
// its line, so that coming back to the line starts at its beginning.
func (m *AppModel) forgetMovedColumn() {
	c := m.lineColumn
	if c.path == "" || len(m.tabs) == 0 {
		return
	}
	if t := m.tab(); t.path != c.path || c.ref != (lineRef{line: t.cursorLine, side: t.cursorSide}) || t.cursorOnAnnotation {
		m.lineColumn = lineColumn{}
	}
}

// rememberCaretColumn keeps the caret's position when a key is about to
// drop the caret, so that a search or `L` started by that key begins there.
func (m *AppModel) rememberCaretColumn() {
	if p, ok := m.caretPoint(); ok && m.textSelection.active && !m.hasTextSelection() {
		t := m.tab()
		m.lineColumn = lineColumn{path: t.path, ref: lineRef{line: t.cursorLine, side: t.cursorSide}, column: m.pointSourceColumn(p)}
	}
}

// restoreCaretColumn puts the caret back at the remembered position after a
// rebuild dropped it.
func (m *AppModel) restoreCaretColumn() {
	if len(m.tabs) == 0 || !m.caretMode {
		return
	}
	t := m.tab()
	if c := m.lineColumn; c.path == t.path && c.ref == (lineRef{line: t.cursorLine, side: t.cursorSide}) && !t.cursorOnAnnotation {
		m.setCursorColumn(c.column)
	}
}

// setCursorColumn remembers a position in the cursor line and, while caret
// browsing, moves the caret there.  The content must be current.
func (m *AppModel) setCursorColumn(column int) {
	t := m.tab()
	ref := lineRef{line: t.cursorLine, side: t.cursorSide}
	m.lineColumn = lineColumn{path: t.path, ref: ref, column: column}
	if !m.caretMode || m.focused != contentPane {
		return
	}
	if p, ok := m.columnPoint(ref, column); ok {
		m.textSelection = contentTextSelection{active: true, tab: m.activeTab, anchor: p, cursor: p, spans: m.contentLayout.textSpans}
		m.revealCaret()
	}
}

// lineSourceText returns a line's source text on either side of a diff.
func (t *FileTab) lineSourceText(ref lineRef) string {
	if ref.side == "old" {
		if t.markdown != nil && t.markdown.before != nil && ref.line > 0 && ref.line <= len(t.markdown.before.lines) {
			return t.markdown.before.lines[ref.line-1].source
		}
		return isearchLineSource(t, ref)
	}
	if t.doc == nil {
		return ""
	}
	return t.doc.LineAt(ref.line)
}

// isearchLineSource returns a deleted line's text as the search reads it.
func isearchLineSource(t *FileTab, ref lineRef) string {
	for _, dels := range t.deletedAfter {
		for _, del := range dels {
			if del.OldLineNum == ref.line {
				return del.Content
			}
		}
	}
	return ""
}

// formattedLine returns the Markdown line shown formatted at ref, or nil.
func (t *FileTab) formattedLine(ref lineRef) *markdownLine {
	if !t.isMarkdown || t.markdownSourceAt(ref.line, ref.side == "old") {
		return nil
	}
	t.ensureMarkdownCache()
	if t.markdown == nil {
		return nil
	}
	source := t.markdown.after
	if ref.side == "old" {
		source = t.markdown.before
	}
	if source == nil || ref.line <= 0 || ref.line > len(source.lines) {
		return nil
	}
	return &source.lines[ref.line-1]
}

// pointSourceColumn maps a caret position to a byte offset in its line's
// source.
func (m *AppModel) pointSourceColumn(p textPoint) int {
	spans := m.contentLayout.textSpans
	if p.span < 0 || p.span >= len(spans) {
		return 0
	}
	span := spans[p.span]
	offset := span.offset + min(p.offset, len(span.text))
	if span.literal && span.offset <= len(span.tableSource) {
		offset = span.offset + tableSourceOffset(span.tableSource[span.offset:], span.text, offset-span.offset, false)
	}
	t := m.tab()
	if line := t.formattedLine(span.ref); line != nil {
		if span.wikiEmbed || line.previewTokens != nil {
			return 0
		}
		return min(line.sourceOffset(offset, false), len(line.source))
	}
	if span.literal {
		return offset
	}
	return t.codeSwatches(span.source).sourceDisplayOffset(span.source, offset, t.symbols)
}

// columnPoint maps a byte offset in a line's source to the caret position
// that shows it.  An offset inside hidden markup moves to the next shown
// character, and one past the text to the end of the line.
func (m *AppModel) columnPoint(ref lineRef, column int) (textPoint, bool) {
	t := m.tab()
	spans := m.contentLayout.textSpans
	first, last := -1, -1
	for i, span := range spans {
		if span.ref == ref {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return textPoint{}, false
	}
	if column <= 0 {
		return textPoint{span: first}, true
	}
	raw := t.lineSourceText(ref)
	for c := column; c < len(raw); {
		_, size := utf8.DecodeRuneInString(raw[c:])
		for _, r := range sourceDisplayRanges(t, sourceTextRange{ref: ref, text: raw, start: c, end: c + size}) {
			for i := first; i <= last; i++ {
				span := spans[i]
				if span.ref != ref || span.source != raw {
					continue
				}
				from, to := r[0]-span.offset, r[1]-span.offset
				if span.literal {
					from, to = tableJumpRange(span, r[0], r[1])
				}
				if from >= 0 && from < to && from < len(span.text) {
					return textPoint{span: i, offset: from}, true
				}
			}
		}
		c += size
	}
	return textPoint{span: last, offset: len(spans[last].text)}, true
}

// searchTextOffset converts a byte offset in a line's source to one in the
// text incremental search reads, where tabs and control characters are
// written out.
func searchTextOffset(raw string, column int) int {
	return len(displaySourceText(raw[:min(max(column, 0), len(raw))]))
}

// sourceTextOffset is the inverse of searchTextOffset.
func sourceTextOffset(raw string, offset int) int {
	if len(displaySourceText(raw)) == len(raw) {
		return min(max(offset, 0), len(raw))
	}
	shown := 0
	for n, r := range raw {
		if shown >= offset {
			return n
		}
		shown += len(displaySourceText(string(r)))
	}
	return len(raw)
}
