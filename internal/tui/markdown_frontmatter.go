package tui

import (
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"

	"github.com/crittylabs/critty/v2/internal/syntax"
)

// Only a complete block at the document start is frontmatter.  Patch gaps
// cannot establish its boundary, so leave those runs to the Markdown parser.
func (m *markdownSource) parseFrontmatter(known map[int]bool) int {
	if len(m.lines) == 0 || strings.TrimRight(strings.TrimPrefix(m.lines[0].source, "\ufeff"), " \t\r") != "---" {
		return 0
	}
	end := 0
	for i, line := range m.lines {
		if known != nil && !known[i+1] {
			return 0
		}
		marker := strings.TrimRight(line.source, " \t\r")
		if i > 0 && (marker == "---" || marker == "...") {
			end = i + 1
			break
		}
	}
	if end == 0 {
		return 0
	}
	m.markMarkdownRows(0, end-1, nil, true)
	for i := range end {
		m.lines[i].fenceOpening = 1
	}
	if end > 2 {
		mark := m.markMarkdownRows(1, end-2, nil, true)
		mark.body = m.source[m.offsets[1]:m.offsets[end-1]]
		m.lines[0].copyCode = mark.body
	}
	for _, i := range []int{0, end - 1} {
		line := &m.lines[i]
		line.tokens = []markdownToken{{end: len(line.source), text: line.source, style: markdownDelimiter}}
		line.fenceEdge = markdownFenceEdge{start: len(line.source) - len(strings.TrimPrefix(line.source, "\ufeff")), width: 3, opening: i == 0}
	}
	m.lines[0].fenceEdge.label = "frontmatter"
	stop := m.offsets[end-1] + len(m.lines[end-1].source)
	iterator, err := syntax.Tokenise(lexers.Get("yaml"), m.source[:stop])
	if err != nil {
		return end
	}
	tokens := make([][]markdownToken, end)
	row, column := 0, 0
	ok := scanTokens(iterator, func(token chroma.Token) bool {
		for i, part := range strings.Split(token.Value, "\n") {
			if i > 0 {
				row++
				column = 0
			}
			if row >= end || !strings.HasPrefix(m.lines[row].source[column:], part) {
				return false
			}
			kind := token.Type
			if kind == chroma.Error {
				kind = chroma.Text
			}
			if part != "" {
				tokens[row] = append(tokens[row], markdownToken{start: column, end: column + len(part), text: part, syntax: kind})
				column += len(part)
			}
		}
		return true
	})
	if !ok || row != end-1 || column != len(m.lines[row].source) {
		return end
	}
	for i := 1; i < end-1; i++ {
		m.lines[i].tokens = tokens[i]
	}
	return end
}
