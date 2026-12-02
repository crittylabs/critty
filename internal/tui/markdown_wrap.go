package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

func (m *markdownSource) markParagraphWrapping(n ast.Node, segments []text.Segment, base int, offsets []int, lineAt func(int) int) {
	container := false
	list := false
	quoted := false
	for parent := n.Parent(); parent != nil; parent = parent.Parent() {
		switch parent.(type) {
		case *ast.ListItem:
			container, list = true, true
		case *ast.Blockquote:
			container = true
			quoted = true
		}
	}
	if !container {
		return
	}
	for _, segment := range segments {
		row := lineAt(segment.Start)
		line := &m.lines[base+row]
		if len(line.cells) > 0 {
			continue
		}
		line.wrapStart = segment.Start - offsets[row]
		body := line.source[line.wrapStart:]
		if list && !quoted && (strings.HasPrefix(body, "[ ] ") || strings.HasPrefix(body, "[x] ") || strings.HasPrefix(body, "[X] ")) {
			line.wrapStart += 4
			line.wrapExtra = -4 // A rendered checkbox replaces the list and task markers.
		}
	}
}

func (m *markdownSource) applyQuotePrefixes(root ast.Node, data []byte, context parser.Context, base int, offsets []int, lineAt func(int) int, incomplete bool) {
	quotes, _ := context.Get(calloutQuotes).(map[ast.Node][]quotePrefix)
	var visit func(ast.Node)
	visit = func(n ast.Node) {
		prefixes := quotes[n]
		if incomplete && len(prefixes) > 0 && (base > 0 && lineAt(prefixes[0].start) == 0 || lineAt(prefixes[len(prefixes)-1].start) == len(offsets)-1) {
			prefixes = nil
		}
		for _, prefix := range prefixes {
			row := lineAt(prefix.start)
			line := &m.lines[base+row]
			raw := string(data[prefix.start:prefix.end])
			indent := raw[:strings.IndexByte(raw, '>')]
			line.replaceTokenRange(prefix.start-offsets[row], prefix.end-offsets[row], indent+"▎ ", markdownQuoteBar, 0)
			line.quoted = true
			line.wrapStart = max(line.wrapStart, prefix.end-offsets[row])
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
	}
	visit(root)
}

func (m *markdownSource) prepareWrapping() {
	for i := range m.lines {
		line := &m.lines[i]
		if line.wrapStart < 0 || len(line.cells) > 0 {
			continue
		}
		end := line.displayOffset(line.wrapStart)
		var plain strings.Builder
		for token := range line.tokens {
			plain.WriteString(line.displayTokenText(token))
		}
		prefix := plain.String()[:min(end, plain.Len())]
		line.wrapIndent = max(0, ansi.StringWidth(prefix)+line.wrapExtra)
	}
}

// Only quote bars repeat. List markers, checkbox glyphs and title icons become
// spaces, retaining their column widths without duplicating source content.
func markdownContinuationPrefix(prefix string) string {
	var result strings.Builder
	column := 0
	for _, r := range ansi.Strip(prefix) {
		width := ansi.StringWidth(string(r))
		if r == '▎' {
			result.WriteString(ansi.Cut(prefix, column, column+width))
		} else {
			result.WriteString(strings.Repeat(" ", width))
		}
		column += width
	}
	return result.String()
}

func (line *markdownLine) continuationWidth(width int) int {
	if line == nil || line.previewTokens != nil || width-line.wrapIndent < 2 {
		return 0
	}
	return line.wrapIndent
}

// wrapProseRows fits Unicode line break opportunities to terminal cells.
// Styles and links are restored on each row independently.
func wrapProseRows(content string, width int) []string {
	if !strings.ContainsRune(content, '\n') && ansi.StringWidth(content) <= width {
		return []string{content}
	}
	if width <= 0 {
		return strings.Split(lipgloss.Wrap(content, width, ""), "\n")
	}
	var rows []string
	for _, cells := range uv.NewStyledString(content).Lines(ansi.GraphemeWidth) {
		rows = append(rows, wrapUnicodeLine(cells, width)...)
	}
	if strings.HasSuffix(content, "\n") || len(rows) == 0 {
		rows = append(rows, "")
	}
	return rows
}

func wrapUnicodeLine(cells uv.Line, width int) []string {
	// Match Unicode break opportunities (byte offsets) to whole styled cells.
	var plain strings.Builder
	for _, cell := range cells {
		plain.WriteString(cell.Content)
	}
	var rows []string
	var rowStart, used, pos, bytePos, boundary int
	emit := func(end int) {
		rows = append(rows, cells[rowStart:end].Render())
		rowStart, used = end, 0
	}
	rest, state := plain.String(), -1
	for len(rest) > 0 {
		var segment string
		segment, rest, _, state = uniseg.FirstLineSegmentInString(rest, state)
		boundary += len(segment)
		start, segmentWidth := pos, 0
		for bytePos < boundary {
			segmentWidth += cells[pos].Width
			bytePos += len(cells[pos].Content)
			pos++
		}
		if used+segmentWidth <= width {
			used += segmentWidth
			continue
		}
		// A word fits at the right edge even when its following spaces do not.
		trailingSpaces := len(segment) - len(strings.TrimRight(segment, " "))
		wordWidth := segmentWidth - trailingSpaces
		if used > 0 && used+wordWidth > width && (wordWidth <= width || !hasOversizedWord(segment, width)) {
			emit(start)
		}
		// A single unbreakable segment can be wider than the pane.
		for i := start; i < pos; i++ {
			if used > 0 && used+cells[i].Width > width {
				emit(i)
				if i >= pos-trailingSpaces && trailingSpaces < pos-start {
					rowStart = pos
					break
				}
			}
			used += cells[i].Width
		}
	}
	if rowStart < len(cells) || len(rows) == 0 {
		emit(len(cells))
	}
	return rows
}

// Punctuation and control decorations can make a segment wider than the
// pane even when its word fits. Keep that word off a partly occupied row.
func hasOversizedWord(segment string, width int) bool {
	state := -1
	for len(segment) > 0 {
		var word string
		word, segment, state = uniseg.FirstWordInString(segment, state)
		if ansi.StringWidth(word) > width {
			return true
		}
	}
	return false
}

func (line *markdownLine) wrapRows(content string, width, initialPrefix int) []string {
	if line != nil && line.codeBlock {
		return strings.Split(lipgloss.Wrap(content, width, ""), "\n")
	}
	indent := line.continuationWidth(width - initialPrefix)
	if indent > 0 {
		indent += initialPrefix
	}
	return wrapIndentedRows(content, width, indent, func(prefix string) string {
		return strings.Repeat(" ", initialPrefix) + markdownContinuationPrefix(ansi.Cut(prefix, initialPrefix, indent))
	})
}

func wrapIndentedRows(content string, width, indent int, continuationPrefix func(string) string) []string {
	if indent == 0 || width-indent < 2 {
		return wrapProseRows(content, width)
	}
	if !strings.ContainsRune(content, '\n') && ansi.StringWidth(content) <= width {
		return []string{content}
	}
	prefix := ansi.Cut(content, 0, indent)
	body := ansi.Cut(content, indent, ansi.StringWidth(content))
	rows := wrapProseRows(body, width-indent)
	rows[0] = prefix + rows[0]
	continuation := continuationPrefix(prefix)
	for row := 1; row < len(rows); row++ {
		rows[row] = continuation + rows[row]
	}
	return rows
}

func (t *FileTab) markdownParsedLine(line int, before bool) *markdownLine {
	source := t.formattedMarkdownSource(before)
	if source == nil || line <= 0 || line > len(source.lines) {
		return nil
	}
	return &source.lines[line-1]
}

func (t *FileTab) markdownWrapRows(line int, before bool, content string, width int, decorate func(string) (string, bool)) []string {
	if decorate != nil {
		content, _ = decorate(content)
	}
	if t.markdownSourceView {
		return hardwrapStyledRows(content, width)
	}
	return t.markdownParsedLine(line, before).wrapRows(content, t.markdownCodeWrapWidth(line, before, width), 0)
}

func (t *FileTab) markdownHanging(line int, before bool, row, width int) int {
	if row == 0 {
		return 0
	}
	return t.markdownParsedLine(line, before).continuationWidth(t.markdownCodeWrapWidth(line, before, width))
}

func hardwrapStyledRows(content string, width int) []string {
	if ansi.StringWidth(content) <= width {
		return []string{content}
	}
	lines := uv.NewStyledString(ansi.Hardwrap(content, width, true)).Lines(ansi.GraphemeWidth)
	rows := make([]string, len(lines))
	for i, line := range lines {
		rows[i] = line.Render()
	}
	return rows
}
