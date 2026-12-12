package syntax

import (
	"io"
	"iter"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v3"
	"go.yaml.in/yaml/v4"
)

type yamlHighlightSpan struct {
	start, end int
	kind       chroma.TokenType
}

func highlightYAMLFlow(source string, tokens iter.Seq[chroma.Token]) iter.Seq[chroma.Token] {
	if !strings.ContainsAny(source, "{[") {
		return tokens
	}
	lines := []int{0}
	for i := range source {
		if source[i] == '\n' {
			lines = append(lines, i+1)
		}
	}
	var spans []yamlHighlightSpan
	decoder := yaml.NewDecoder(strings.NewReader(source))
	for {
		var doc yaml.Node
		if err := decoder.Decode(&doc); err != nil {
			if err != io.EOF {
				return tokens
			}
			break
		}
		appendYAMLFlowSpans(&doc, source, lines, false, &spans)
	}
	if len(spans) == 0 {
		return tokens
	}
	slices.SortFunc(spans, func(a, b yamlHighlightSpan) int { return a.start - b.start })

	return func(yield func(chroma.Token) bool) {
		offset, through, index := 0, 0, 0
		for token := range tokens {
			end := offset + len(token.Value)
			pos := max(offset, through)
			for pos < end && index < len(spans) {
				span := spans[index]
				if span.start >= end {
					break
				}
				if pos < span.start && !yield(chroma.Token{Type: token.Type, Value: token.Value[pos-offset : span.start-offset]}) {
					return
				}
				for _, part := range yamlDateTokens(chroma.Token{Type: span.kind, Value: source[span.start:span.end]}) {
					if !yield(part) {
						return
					}
				}
				pos, through = span.end, span.end
				index++
			}
			if pos < end && !yield(chroma.Token{Type: token.Type, Value: token.Value[pos-offset:]}) {
				return
			}
			offset = end
		}
	}
}

func appendYAMLFlowSpans(node *yaml.Node, source string, lines []int, value bool, spans *[]yamlHighlightSpan) {
	if value && node.Kind == yaml.ScalarNode && node.Line > 0 && node.Line <= len(lines) {
		start := lines[node.Line-1]
		for column := 1; column < node.Column && start < len(source); column++ {
			_, width := utf8.DecodeRuneInString(source[start:])
			start += width
		}
		if start < len(source) {
			end, kind := yamlFlowScalar(node, source[start:])
			if end > 0 {
				*spans = append(*spans, yamlHighlightSpan{start, start + end, kind})
			}
		}
	}
	for i, child := range node.Content {
		inFlow := node.Style&yaml.FlowStyle != 0
		value := inFlow && (node.Kind == yaml.SequenceNode || node.Kind == yaml.MappingNode && i%2 == 1)
		appendYAMLFlowSpans(child, source, lines, value, spans)
	}
}

func yamlFlowScalar(node *yaml.Node, source string) (int, chroma.TokenType) {
	switch node.Style {
	case yaml.SingleQuotedStyle, yaml.DoubleQuotedStyle:
		if source[0] == '\'' || source[0] == '"' {
			return yamlQuoteEnd(source), chroma.LiteralString
		}
	case 0:
		if !strings.HasPrefix(source, node.Value) {
			return 0, 0
		}
		switch node.Tag {
		case "!!int", "!!float":
			return len(node.Value), chroma.LiteralNumber
		case "!!bool", "!!null":
			return len(node.Value), chroma.KeywordConstant
		case "!!timestamp":
			return len(node.Value), chroma.LiteralDate
		case "!!str":
			return len(node.Value), chroma.Literal
		}
	}
	return 0, 0
}

// The YAML parser has already validated the scalar. Locate the closing quote
// in its original spelling so escapes and multiline strings keep their bytes.
func yamlQuoteEnd(source string) int {
	quote := source[0]
	for i := 1; i < len(source); i++ {
		switch {
		case quote == '"' && source[i] == '\\':
			i++
		case source[i] == quote:
			if quote == '\'' && i+1 < len(source) && source[i+1] == quote {
				i++
				continue
			}
			return i + 1
		}
	}
	return 0
}
