package tui

import (
	"slices"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/text"

	"github.com/crittylabs/critty/v3/internal/icons"
)

// Use Minimal's case-sensitive status meanings. Unmapped markers remain text.
var markdownTaskStatuses = map[byte]struct {
	icon     icons.Kind
	fallback string
}{
	' ': {icons.Unchecked, "☐"},
	'x': {icons.Checked, "☑︎"},
	'X': {icons.Checked, "☑︎"},
	'/': {icons.CheckboxProgress, "◩"},
	'-': {icons.CheckboxCancelled, "⊟"},
	'>': {icons.ArrowRight, "→"},
	'<': {icons.Calendar, "◷"},
	'?': {icons.Question, "?"},
	'!': {icons.Warning, "!"},
	'*': {icons.Star, "★"},
	'"': {icons.Quote, "❞"},
	'l': {icons.Location, "⌖"},
	'b': {icons.Bookmark, "⚑"},
	'i': {icons.Info, "ⓘ"},
	'S': {icons.Cash, "$"},
	'I': {icons.Lightbulb, "✦"},
	'p': {icons.Plus, "+"},
	'c': {icons.Minus, "−"},
	'f': {icons.Flame, "※"},
	'k': {icons.Key, "⚿"},
	'w': {icons.Trophy, "♛"},
	'u': {icons.ArrowUp, "↑"},
	'd': {icons.ArrowDown, "↓"},
}

func (m *markdownSource) markTaskStatus(n ast.Node, segments []text.Segment, base int, offsets []int, edits [][]markdownEdit, row int) []text.Segment {
	item, ok := n.Parent().(*ast.ListItem)
	if !ok || item.FirstChild() != n {
		return segments
	}
	first := segments[0]
	offset := offsets[row]
	from, column := item.Pos()-offset, first.Start-offset
	line := &m.lines[base+row]
	if from < 0 || from >= column {
		return segments
	}
	marker := line.source[column:]
	if len(marker) < 3 || marker[0] != '[' || marker[2] != ']' || len(marker) > 3 && marker[3] != ' ' && marker[3] != '\t' {
		return segments
	}
	status, ok := markdownTaskStatuses[marker[1]]
	if !ok {
		return segments
	}
	line.taskStatus = status.icon
	to := column + 3
	body := to
	for body < len(line.source) && (line.source[body] == ' ' || line.source[body] == '\t') {
		body++
	}
	tokens := []markdownToken{{
		start: from, end: to, text: m.symbols.Glyph(status.icon, status.fallback),
		style: markdownTaskStatus | markdownAtomic,
	}}
	if body > to {
		tokens = append(tokens, markdownToken{start: to, end: body, text: line.source[to:body]})
	}
	edits[row] = append(edits[row], markdownEdit{from, body, tokens})
	line.wrapStart = body
	first.Start = offset + body
	if first.Start >= first.Stop {
		return segments[1:]
	}
	segments = slices.Clone(segments)
	segments[0] = first
	return segments
}
