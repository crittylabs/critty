package tui

import (
	"iter"
	"slices"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

func (m *markdownSource) markParagraphWrapping(n ast.Node, segments []text.Segment, base int, offsets []int, lineAt func(int) int) {
	container := false
	for parent := n.Parent(); parent != nil; parent = parent.Parent() {
		switch parent.(type) {
		case *ast.ListItem, *ast.Blockquote:
			container = true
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
		for _, token := range line.tokens {
			plain.WriteString(token.displayText())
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

// Byte ranges in the rendered line, including the padding around inline code.
type codeSpan struct{ start, end int }

// hasInlineCode also covers shaded text, whose background needs the same
// care on the cursor line.
func (line *markdownLine) hasInlineCode() bool {
	return line != nil && slices.ContainsFunc(line.displayTokens(), func(t markdownToken) bool { return t.style&(markdownCodePadding|markdownShaded) != 0 })
}

func (line *markdownLine) inlineCodeSpans() []codeSpan {
	if !line.hasInlineCode() {
		return nil
	}
	var spans []codeSpan
	var offset int
	inside := false
	for _, token := range line.displayTokens() {
		end := offset + len(token.displayText())
		if offset == end {
			continue
		}
		if token.style&markdownCode == 0 {
			inside = false
		} else if inside {
			spans[len(spans)-1].end = end
			inside = token.style&markdownCodePadding == 0
		} else {
			spans = append(spans, codeSpan{offset, end})
			inside = true
		}
		offset = end
	}
	return spans
}

// offset locates the first rendered byte within the parsed Markdown line.
type proseLayout struct {
	spans  []codeSpan
	offset int
}

// Yield each breakable segment and the number of trailing spaces it can drop.
func (layout proseLayout) segments(plain string, width int) iter.Seq2[string, int] {
	return func(yield func(string, int) bool) {
		pos := 0
		prose := func(end int) bool {
			state := -1
			for pos < end {
				segment, _, _, next := uniseg.FirstLineSegmentInString(plain[pos:end], state)
				if !yield(segment, len(segment)-len(strings.TrimRight(segment, " "))) {
					return false
				}
				pos += len(segment)
				state = next
			}
			return true
		}
		for i, span := range layout.spans {
			start, end := span.start-layout.offset, span.end-layout.offset
			if start < pos || end > len(plain) || ansi.StringWidth(plain[start:end]) > width {
				continue
			}
			if !prose(start) {
				return
			}
			pos = end
			limit := len(plain)
			if i+1 < len(layout.spans) {
				limit = min(limit, layout.spans[i+1].start-layout.offset)
			}
			for pos < limit && plain[pos] == ' ' {
				pos++
			}
			if !yield(plain[start:pos], pos-end) {
				return
			}
		}
		prose(len(plain))
	}
}

func wrapTextRows(content string, width int) []string {
	return (proseLayout{}).rows(content, width)
}

func (layout proseLayout) rows(content string, width int) []string {
	if !strings.ContainsRune(content, '\n') && ansi.StringWidth(content) <= width {
		return []string{content}
	}
	if width <= 0 {
		return strings.Split(content, "\n")
	}
	var rows []string
	for _, cells := range uv.NewStyledString(content).Lines(ansi.GraphemeWidth) {
		var plain strings.Builder
		for _, cell := range cells {
			plain.WriteString(cell.Content)
		}
		rows = append(rows, layout.wrapUnicodeLine(cells, plain.String(), width)...)
		layout.offset += plain.Len() + 1
	}
	if strings.HasSuffix(content, "\n") || len(rows) == 0 {
		rows = append(rows, "")
	}
	return rows
}

func (layout proseLayout) wrapUnicodeLine(cells uv.Line, plain string, width int) []string {
	// Match Unicode break opportunities (byte offsets) to whole styled cells.
	var rows []string
	var rowStart, used, pos, bytePos, boundary int
	emit := func(end int) {
		rows = append(rows, cells[rowStart:end].Render())
		rowStart, used = end, 0
	}
	// carried marks a row that so far holds only the space of the wrap
	// before it.
	carried := false
	for segment, trailingSpaces := range layout.segments(plain, width) {
		boundary += len(segment)
		start, segmentWidth := pos, 0
		for bytePos < boundary {
			segmentWidth += cells[pos].Width
			bytePos += len(cells[pos].Content)
			pos++
		}
		wordWidth := segmentWidth - trailingSpaces
		if carried && used+wordWidth > width {
			// The word needs the whole row, so the space gives way.
			rowStart, used = start, 0
		}
		carried = false
		if used+segmentWidth <= width {
			used += segmentWidth
			continue
		}
		// A word fits at the right edge even when its following spaces do not.
		if used > 0 && used+wordWidth > width && (wordWidth <= width || !hasOversizedWord(segment, width)) {
			emit(start)
		}
		// A single unbreakable segment can be wider than the pane.
		for i := start; i < pos; i++ {
			if used > 0 && used+cells[i].Width > width {
				emit(i)
				if i >= pos-trailingSpaces && trailingSpaces < pos-start {
					rowStart = pos
					// A full row cannot show the space its wrap consumed, so
					// the next row starts with it.
					if i == pos-trailingSpaces && pos < len(cells) {
						rowStart, used, carried = pos-1, cells[pos-1].Width, true
					}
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

// markdownWrap remembers the rows of the last wrapped rendering of a line.
// Rebuilds repeat the same content and width for every unchanged line.
type markdownWrap struct {
	content       string
	width, prefix int
	indent        int
	preview       bool
	rows          []string
}

func (line *markdownLine) wrapRows(content string, width, initialPrefix int) []string {
	if line == nil {
		return line.computeWrapRows(content, width, initialPrefix)
	}
	key := markdownWrap{content: content, width: width, prefix: initialPrefix, indent: line.wrapIndent, preview: line.previewTokens != nil}
	if cached := &line.wrapped; cached.rows != nil && cached.width == key.width && cached.prefix == key.prefix &&
		cached.indent == key.indent && cached.preview == key.preview && cached.content == key.content {
		return slices.Clone(cached.rows)
	}
	key.rows = line.computeWrapRows(content, width, initialPrefix)
	line.wrapped = key
	return slices.Clone(key.rows)
}

func (line *markdownLine) computeWrapRows(content string, width, initialPrefix int) []string {
	if line != nil && line.setextRule != nil {
		rule := line.setextRule
		body := ansi.Strip(ansi.Cut(content, initialPrefix, ansi.StringWidth(content)))
		start := min(len(body), line.displayOffset(rule.start))
		prefix := initialPrefix + ansi.StringWidth(body[:start])
		columns := min(width, prefix+rule.width(max(1, width-initialPrefix)))
		return []string{ansi.Truncate(content, columns, "")}
	}
	if line != nil && line.codeBlock {
		return wrapTextRows(content, width)
	}
	indent := line.continuationWidth(width - initialPrefix)
	if indent > 0 {
		indent += initialPrefix
	}
	if !strings.ContainsRune(content, '\n') && ansi.StringWidth(content) <= width {
		return []string{content}
	}
	layout := proseLayout{spans: line.inlineCodeSpans()}
	if len(layout.spans) > 0 && initialPrefix > 0 {
		layout.offset = -len(ansi.Strip(ansi.Cut(content, 0, initialPrefix)))
	}
	return layout.indentedRows(content, width, indent, func(prefix string) string {
		return strings.Repeat(" ", initialPrefix) + markdownContinuationPrefix(ansi.Cut(prefix, initialPrefix, indent))
	})
}

func (layout proseLayout) indentedRows(content string, width, indent int, continuationPrefix func(string) string) []string {
	if indent == 0 || width-indent < 2 {
		return layout.rows(content, width)
	}
	if !strings.ContainsRune(content, '\n') && ansi.StringWidth(content) <= width {
		return []string{content}
	}
	prefix := ansi.Cut(content, 0, indent)
	body := ansi.Cut(content, indent, ansi.StringWidth(content))
	layout.offset += len(ansi.Strip(prefix))
	rows := layout.rows(body, width-indent)
	rows[0] = prefix + rows[0]
	continuation := continuationPrefix(prefix)
	for row := 1; row < len(rows); row++ {
		rows[row] = continuation + rows[row]
	}
	return rows
}

func (t *FileTab) markdownParsedLine(line int, before bool) *markdownLine {
	if t.markdownSourceAt(line, before) {
		return nil
	}
	return t.markdownSourceLine(line, before)
}

func (t *FileTab) markdownSourceLine(line int, before bool) *markdownLine {
	if t.markdown == nil {
		return nil
	}
	source := t.markdown.after
	if before {
		source = t.markdown.before
	}
	if source == nil || line <= 0 || line > len(source.lines) {
		return nil
	}
	return &source.lines[line-1]
}

func (t *FileTab) markdownWrapRows(line int, before bool, content string, width int, decorate func(string) (string, bool)) []string {
	if decorate != nil {
		content, _ = decorate(content)
	}
	if t.markdownSourceAt(line, before) {
		return hardwrapStyledRows(content, width)
	}
	if indent := t.markdownFenceIndent(line, before, width); indent > 0 {
		return wrapFenceCode(content, width, indent)
	}
	return t.markdownParsedLine(line, before).wrapRows(content, t.markdownCodeWrapWidth(line, before, width), 0)
}

func (t *FileTab) markdownFenceIndent(line int, before bool, width int) int {
	parsed := t.markdownParsedLine(line, before)
	if parsed == nil || parsed.fenceOpening == 0 || parsed.fenceEdge.width != 0 || parsed.previewTokens != nil {
		return 0
	}
	if opening := t.markdownParsedLine(parsed.fenceOpening, before); opening != nil {
		indent := opening.fenceInset() + 1
		if width-indent >= 3 {
			return indent
		}
	}
	return 0
}

// Reserve one column for ↩ on nonfinal rows and one for ↪ on continuation
// rows.  Keep styled graphemes and spaces intact as the source wraps.
func wrapFenceCode(content string, width, indent int) []string {
	remaining := ansi.StringWidth(content)
	if remaining <= width {
		return []string{content}
	}
	cells := uv.NewStyledString(content).Lines(ansi.GraphemeWidth)[0]
	prefix := markdownContinuationPrefix(ansi.Cut(content, 0, indent-1)) + " "
	var rows []string
	lead := ""
	for remaining > width {
		end, columns := 0, 0
		for end < len(cells) && columns+cells[end].Width < width {
			columns += cells[end].Width
			end++
		}
		if end == 0 {
			end, columns = 1, cells[0].Width
		}
		rows = append(rows, lead+cells[:end].Render())
		remaining -= columns
		cells = cells[end:]
		if lead == "" {
			width -= indent
			lead = prefix
		}
	}
	return append(rows, lead+cells.Render())
}

func (t *FileTab) markdownHanging(line int, before bool, row, width int) int {
	if row == 0 {
		return 0
	}
	if indent := t.markdownFenceIndent(line, before, width); indent > 0 {
		return indent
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
