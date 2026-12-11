package tui

import (
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

var (
	mathKind = ast.NewNodeKind("Math")
	// Image discovery uses the same parser to keep math contents literal.
	markdownReferenceParser = parser.New(
		parser.WithBlockParsers(util.Prioritized[parser.BlockParser](obsidianCommentBlockParser{}, 898)),
		parser.WithInlineParsers(
			util.Prioritized[parser.InlineParser](mathParser{}, 50),
			util.Prioritized[parser.InlineParser](markdownWikiLinkParser{}, 150),
			util.Prioritized[parser.InlineParser](obsidianCommentParser{}, 510)),
	)
)

type mathNode struct {
	ast.BaseInline
	start, end int
	formula    string
	inline     bool
}

func (n *mathNode) Kind() ast.NodeKind        { return mathKind }
func (n *mathNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type mathParser struct{}

func (mathParser) Trigger() []byte { return []byte{'$'} }

func (mathParser) Parse(_ ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	line, start := reader.PeekLine()
	if len(line) < 2 {
		return nil
	}
	delim := "$"
	if line[1] == '$' {
		delim = "$$"
	} else if line[1] == ' ' || line[1] == '\t' || line[1] == '\n' {
		return nil
	}
	row, pos := reader.Position()
	reader.Advance(len(delim))
	var body strings.Builder
	for body.Len() < 16<<10 {
		line, seg := reader.PeekLine()
		if len(line) == 0 {
			break
		}
		escaped, comment := false, false
		for i, c := range line {
			if c == '%' && !escaped {
				comment = true
			}
			if !escaped && !comment && strings.HasPrefix(string(line[i:]), delim) {
				if delim == "$" && (i == 0 && body.Len() == 0 || i > 0 && (line[i-1] == ' ' || line[i-1] == '\t' || line[i-1] == '$') || i+1 < len(line) && (line[i+1] == '$' || line[i+1] >= '0' && line[i+1] <= '9')) {
					reader.SetPosition(row, pos)
					return nil
				}
				body.Write(line[:i])
				if strings.TrimSpace(body.String()) == "" {
					break
				}
				reader.Advance(i + len(delim))
				return &mathNode{start: start.Start, end: seg.Start + i + len(delim), formula: strings.Trim(body.String(), "\r\n"), inline: delim == "$"}
			}
			if c == '\\' {
				escaped = !escaped
			} else {
				escaped = false
			}
		}
		if delim == "$" {
			break
		}
		body.Write(line)
		reader.AdvanceLine()
	}
	reader.SetPosition(row, pos)
	return nil
}

func markdownMathRefs(source string, markdownSuggestion bool) []markdownImage {
	mode := mathProse
	if markdownSuggestion {
		mode = mathMarkdownComment
	}
	var refs []markdownImage
	for _, node := range markdownMathSpans([]byte(source), mode) {
		// Anchor a multiline preview after its closing delimiter.
		first := strings.Count(source[:node.start], "\n") + 1
		column := node.start - strings.LastIndexByte(source[:node.start], '\n') - 1
		stop := node.end - strings.LastIndexByte(source[:node.end], '\n') - 1
		refs = append(refs, markdownImage{line: strings.Count(source[:node.end], "\n") + 1, renderBody: node.formula, renderInline: node.inline, renderBelow: node.below, renderFirst: first, renderColumn: column, renderStop: stop, renderSource: source[node.start:node.end]})
	}
	return refs
}

type mathSpan struct {
	start, end int
	formula    string
	inline     bool
	below      bool
}

type mathParseMode uint8

const (
	mathProse mathParseMode = iota
	mathMarkdownComment
	mathMarkdownExample
)

func markdownMathSpans(data []byte, mode mathParseMode) []mathSpan {
	root := markdownReferenceParser.Parse(data)
	var spans []mathSpan
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if len(spans) >= 64 {
			return ast.WalkStop, nil
		}
		switch node := n.(type) {
		case *mathNode:
			spans = append(spans, mathSpan{start: node.start, end: node.end, formula: node.formula, inline: node.inline, below: mode == mathMarkdownExample})
		case *ast.CodeBlock:
			if mode == mathMarkdownExample {
				return ast.WalkSkipChildren, nil
			}
			language, _ := node.Language(data)
			label, _, _ := strings.Cut(language, ":")
			var nestedMode mathParseMode
			switch {
			case strings.EqualFold(language, "md"), strings.EqualFold(language, "markdown"):
				nestedMode = mathMarkdownExample
			case mode == mathMarkdownComment && label == "suggestion":
				nestedMode = mathProse
			default:
				return ast.WalkSkipChildren, nil
			}
			projection := projectMarkdownSegments(data, node.Value.Segments())
			for _, span := range markdownMathSpans([]byte(projection.text), nestedMode) {
				if len(spans) >= 64 {
					break
				}
				span.start, span.end = projection.sourceOffset(span.start), projection.sourceOffset(span.end)
				spans = append(spans, span)
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return spans
}
