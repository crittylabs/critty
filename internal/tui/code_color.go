package tui

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/syntax"
)

var cssDeclarationPrefix = regexp.MustCompile(`^[ \t]*[-a-zA-Z][a-zA-Z0-9_-]*[ \t]*:`)

var codeColorPattern = regexp.MustCompile(`(?i)#[0-9a-f]{3,6}|(?:rgb|hsl)\([^()\r\n]{1,64}\)`)

type codeColorSpan struct {
	start, end int
	swatch     markdownColorSwatch
	badge      bool
}

type codeColors []codeColorSpan

func scanCodeColors(raw string, lexer chroma.Lexer) codeColors {
	if !strings.ContainsAny(raw, "#(") {
		return nil
	}
	var spans codeColors
	for _, bounds := range codeColorPattern.FindAllStringIndex(raw, -1) {
		start, end := bounds[0], bounds[1]
		if codeColorNeighbor(utf8.DecodeLastRuneInString(raw[:start])) || codeColorNeighbor(utf8.DecodeRuneInString(raw[end:])) {
			continue
		}
		if swatch := parseCodeColor(raw[start:end]); swatch != 0 {
			quoted := start > 0 && end < len(raw) && raw[start-1] == raw[end] && strings.ContainsRune("\"'`", rune(raw[end]))
			spans = append(spans, codeColorSpan{start: start, end: end, swatch: swatch, badge: quoted || raw[start] != '#'})
		}
	}
	if len(spans) == 0 || lexer == nil {
		return spans
	}
	input, offset := raw, 0
	switch lexer.Config().Name {
	case "CSS", "SCSS", "Less":
		// A source row may be a declaration from inside a rule. Give the
		// lexer the surrounding rule so it can distinguish values from IDs.
		if cssDeclarationPrefix.MatchString(raw) && !strings.Contains(raw, "{") {
			const prefix = "x { "
			input, offset = prefix+raw+" }", -len(prefix)
		}
	}
	tokens, err := syntax.Tokenise(lexer, input)
	if err != nil {
		return spans
	}
	index := 0
	scanTokens(tokens, func(token chroma.Token) bool {
		end := offset + len(token.Value)
		for index < len(spans) && spans[index].start < end {
			span := &spans[index]
			switch {
			case token.Type.InCategory(chroma.Comment):
				span.badge = false
			case token.Type == chroma.LiteralNumberHex && span.start == offset && span.end <= end:
				span.badge = true
			}
			index++
		}
		offset = end
		return index < len(spans)
	})
	return spans
}

func codeColorNeighbor(r rune, _ int) bool {
	return r == '#' || r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

func (span codeColorSpan) edges(symbols icons.Set) (string, string) {
	if span.badge {
		return symbols.Edge(icons.PillLeft), symbols.Edge(icons.PillRight)
	}
	return markdownColorDot, ""
}

// Swatch markers are painted as single glyphs in their own SGR runs.
func isSwatchMarker(text string) bool {
	if text == "" || text[0] < utf8.RuneSelf {
		return false
	}
	_, size := utf8.DecodeRuneInString(text)
	if size < len(text) && text[size] != '\x1b' {
		return false
	}
	switch text[:size] {
	case markdownColorDot, icons.Nerd.Edge(icons.PillLeft), icons.Nerd.Edge(icons.PillRight),
		icons.Plain.Edge(icons.PillLeft), icons.Plain.Edge(icons.PillRight):
		return true
	}
	return false
}

func codeColorStyle(style lipgloss.Style, swatch markdownColorSwatch, fill bool) lipgloss.Style {
	color := swatch.color()
	if fill {
		luma := relativeLuminance(color)
		ink := lipgloss.Color("#000000")
		if contrastRatio(1, luma) > contrastRatio(0, luma) {
			ink = lipgloss.Color("#FFFFFF")
		}
		return style.Foreground(ink).Background(color)
	}
	return style.Foreground(color).UnsetBackground().Bold(false).Strikethrough(false)
}

func (spans codeColors) render(raw, styled string, symbols icons.Set) string {
	var b strings.Builder
	column := 0
	for _, span := range spans {
		start := ansi.StringWidth(displaySourceText(raw[:span.start]))
		end := start + span.end - span.start
		left, right := span.edges(symbols)
		b.WriteString(ansi.Cut(styled, column, start))
		edge := codeColorStyle(lipgloss.NewStyle(), span.swatch, false)
		b.WriteString(edge.Render(left))
		if span.badge {
			fill := codeColorStyle(lipgloss.NewStyle(), span.swatch, true)
			b.WriteString(fill.Render(raw[span.start:span.end]))
		} else {
			b.WriteString(ansi.Cut(styled, start, end))
		}
		b.WriteString(edge.Render(right))
		column = end
	}
	b.WriteString(ansi.Cut(styled, column, ansi.StringWidth(styled)))
	return b.String()
}

func (spans codeColors) plain(raw string, symbols icons.Set) string {
	var b strings.Builder
	from := 0
	for _, span := range spans {
		left, right := span.edges(symbols)
		b.WriteString(displaySourceText(raw[from:span.start]))
		b.WriteString(left)
		b.WriteString(raw[span.start:span.end])
		b.WriteString(right)
		from = span.end
	}
	b.WriteString(displaySourceText(raw[from:]))
	return b.String()
}

// displayRanges locates an original byte range after the presentation-only
// edges have been inserted. The endpoints exclude an edge at the boundary.
func (spans codeColors) displayRange(raw string, from, to int, symbols icons.Set) [2]int {
	start, end := len(displaySourceText(raw[:from])), len(displaySourceText(raw[:to]))
	for _, span := range spans {
		left, right := span.edges(symbols)
		if span.start <= from {
			start += len(left)
		}
		if span.start < to {
			end += len(left)
		}
		if span.end <= from {
			start += len(right)
		}
		if span.end < to {
			end += len(right)
		}
	}
	return [2]int{start, end}
}

func (spans codeColors) sourceDisplayOffset(raw string, offset int, symbols icons.Set) int {
	removed := 0
	for _, span := range spans {
		left, right := span.edges(symbols)
		start := len(displaySourceText(raw[:span.start])) + removed
		if offset <= start {
			break
		}
		removed += min(len(left), offset-start)
		end := start + len(left) + span.end - span.start
		if offset <= end {
			break
		}
		removed += min(len(right), offset-end)
	}
	return offset - removed
}

func (t *FileTab) codeSwatches(raw string) codeColors {
	if !t.isCode || !strings.ContainsAny(raw, "#(") {
		return nil
	}
	if spans, found := t.colorSwatches[raw]; found {
		return spans
	}
	spans := scanCodeColors(raw, t.lexer)
	if t.colorSwatches == nil {
		t.colorSwatches = make(map[string]codeColors)
	}
	t.colorSwatches[raw] = spans
	return spans
}

func (m *AppModel) sourceLineDecorator(t *FileTab, ref lineRef, raw string) func(string) (string, bool) {
	search := m.isearchDecorator(ref)
	if t.symlinkSide(ref.side == "old") && raw != "" {
		uri := m.symlinkDestination(t, ref)
		return func(styled string) (string, bool) {
			styled = paintInlineColors(symlinkTargetStyle(), styled, inlineColorOptions{underline: uri != ""})
			styled = linkedText(uri, styled)
			if search != nil {
				return search(styled)
			}
			return styled, false
		}
	}
	swatches := t.codeSwatches(raw)
	if len(swatches) == 0 {
		return search
	}
	return func(styled string) (string, bool) {
		styled = swatches.render(raw, styled, t.symbols)
		if search != nil {
			return search(styled)
		}
		return styled, false
	}
}

func (line *markdownLine) markCodeColors(base int, spans codeColors, symbols icons.Set) {
	for _, span := range spans {
		start, end := base+span.start, base+span.end
		left, right := span.edges(symbols)
		if !span.badge {
			line.replaceTokenRange(start, start, left, 0, 0)
			for i := range line.tokens {
				token := &line.tokens[i]
				if token.start == start && token.end == start && token.decoration == openingDecoration && token.text == left {
					token.swatch = span.swatch
					break
				}
			}
			continue
		}
		line.replaceTokenRange(start, end, line.source[start:end], markdownColorBadge, 0)
		for i := range line.tokens {
			token := line.tokens[i]
			if token.start != start || token.end != end || token.style&markdownColorBadge == 0 {
				continue
			}
			token.swatch = span.swatch
			edges := []markdownToken{
				{start: start, end: start, text: left, swatch: span.swatch, decoration: openingDecoration},
				token,
				{start: end, end: end, text: right, swatch: span.swatch, decoration: closingDecoration},
			}
			line.tokens = slices.Replace(line.tokens, i, i+1, edges...)
			break
		}
	}
}
