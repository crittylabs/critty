package tui

import (
	"strings"

	"github.com/yuin/goldmark/v2/ast"
)

// A list item can own several ranges separated by nested items.
type markdownMark struct {
	first, last int // zero-based source rows
	list        bool
	body        string // parser-decoded code body, when selecting inside code
}

func (m *markdownSource) markMarkdownRows(first, last int, item *markdownMark, ownMark bool) *markdownMark {
	if item != nil {
		item.last = max(item.last, last)
		for i := first; i <= last; i++ {
			m.lines[i].listItem = item
		}
		if !ownMark {
			return item
		}
	}
	mark := &markdownMark{first: first, last: last}
	for i := first; i <= last; i++ {
		m.lines[i].mark = mark
	}
	return mark
}

func (m *markdownSource) fillListMarkGaps(item *markdownMark) {
	previous := item.first
	for row := item.first + 1; row <= item.last; row++ {
		line := &m.lines[row]
		if line.listItem == nil && strings.TrimSpace(line.source) == "" {
			continue
		}
		if line.listItem == item && m.lines[previous].listItem == item {
			for gap := previous + 1; gap < row; gap++ {
				m.lines[gap].listItem = item
			}
		}
		previous = row
	}
}

func (m *markdownSource) markMarkdownCode(node *ast.CodeBlock, data []byte, bounds fenceBounds, baseLine int, lineAt func(int) int, item *markdownMark) {
	segments := node.Value.Segments()
	fenced := node.CodeBlockKind == ast.CodeBlockKindFenced
	opening := baseLine + lineAt(node.Pos())
	closing := -1
	if bounds.end > 0 {
		closing = baseLine + lineAt(bounds.end-1)
	}
	first, last := opening+1, opening
	var body strings.Builder
	if len(segments) > 0 {
		first = baseLine + lineAt(segments[0].Start)
		last = baseLine + lineAt(segments[len(segments)-1].Start)
		for _, segment := range segments {
			body.Write(segment.Bytes(data))
		}
	}
	code := body.String()
	if fenced {
		end := max(last, closing)
		m.markMarkdownRows(opening, end, item, true)
		for row := opening; row <= end; row++ {
			m.lines[row].fenceOpening = opening + 1
		}
		m.lines[opening].copyCode = code
		if closing > opening {
			m.lines[opening].filterLanguage, _ = node.Language(data)
			m.lines[opening].filterClosing = closing + 1
		}
	}
	if first <= last {
		mark := m.markMarkdownRows(first, last, item, true)
		mark.body = code
	}
}

func (mark *markdownMark) contains(source *markdownSource, row int) bool {
	return row >= mark.first && row <= mark.last && (!mark.list || source.lines[row].listItem == mark)
}

func (mark *markdownMark) text(source *markdownSource) string {
	if mark.body != "" {
		return mark.body
	}
	if !mark.list {
		return source.source[source.offsets[mark.first] : source.offsets[mark.last]+len(source.lines[mark.last].source)]
	}
	var lines []string
	for row := mark.first; row <= mark.last; row++ {
		if mark.contains(source, row) {
			lines = append(lines, source.lines[row].source)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *markdownSource) markAt(row int) *markdownMark {
	if row < 0 || row >= len(m.lines) {
		return nil
	}
	line := &m.lines[row]
	if line.mark != nil {
		return line.mark
	}
	return line.listItem
}

func (t *FileTab) formattedMarkdownSource(before bool) *markdownSource {
	if t.markdown == nil || t.markdownSourceView {
		return nil
	}
	if before {
		return t.markdown.before
	}
	return t.markdown.after
}

func (t *FileTab) markdownBlockSelection() blockLineSelection {
	source := t.formattedMarkdownSource(t.cursorSide == "old")
	if source == nil {
		return blockLineSelection{}
	}
	mark := source.markAt(t.cursorLine - 1)
	if mark == nil || mark.text(source) == "" {
		return blockLineSelection{}
	}
	return blockLineSelection{doc: t.doc, line: t.cursorLine, first: mark.first + 1, last: mark.last + 1, mark: mark, source: source}
}
