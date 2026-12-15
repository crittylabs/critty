package tui

import (
	"context"
	"sort"
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/crittylabs/critty/v3/internal/rendercache"
)

type renderedKind uint8

const (
	renderedMath renderedKind = iota
	renderedMermaid
)

type fenceBounds struct{ start, end int }

var markdownFenceBounds = parser.NewContextKey()

// Retain positions from Goldmark's own fence parser, including whether a
// closing fence was consumed before a surrounding quote or list ended.
type locatedFenceParser struct{ parser.BlockParser }

func (p locatedFenceParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	_, segment := reader.PeekLine()
	start := segment.Start + max(0, pc.BlockOffset()-segment.Padding)
	node, state := p.BlockParser.Open(parent, reader, pc)
	if node != nil {
		bounds, _ := pc.Get(markdownFenceBounds).(map[ast.Node]fenceBounds)
		if bounds == nil {
			bounds = make(map[ast.Node]fenceBounds)
			pc.Set(markdownFenceBounds, bounds)
		}
		bounds[node] = fenceBounds{start: start}
	}
	return node, state
}

func (p locatedFenceParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	_, segment := reader.PeekLine()
	state := p.BlockParser.Continue(node, reader, pc)
	if state&parser.Close != 0 {
		fences := pc.Get(markdownFenceBounds).(map[ast.Node]fenceBounds)
		bounds := fences[node]
		source := reader.Source()
		bounds.end = segment.Start + len(strings.TrimRight(string(source[segment.Start:segment.Stop]), "\r\n"))
		fences[node] = bounds
	}
	return state
}

func markdownMermaidRefs(source string) []markdownImage {
	data := []byte(source)
	context := parser.NewContext()
	fenceParser := locatedFenceParser{parser.NewFencedCodeBlockParser()}
	root := parser.New(parser.WithBlockParsers(
		util.Prioritized[parser.BlockParser](fenceParser, 699),
		util.Prioritized[parser.BlockParser](obsidianCommentBlockParser{}, 898),
	)).Parse(data, parser.WithContext(context))
	fences, _ := context.Get(markdownFenceBounds).(map[ast.Node]fenceBounds)
	var refs []markdownImage
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		block, ok := n.(*ast.CodeBlock)
		if !ok {
			return ast.WalkContinue, nil
		}
		language, _ := block.Language(data)
		if block.CodeBlockKind != ast.CodeBlockKindFenced || language != "mermaid" || len(refs) >= 64 {
			return ast.WalkSkipChildren, nil
		}
		segments := block.Value.Segments()
		if len(segments) == 0 {
			return ast.WalkSkipChildren, nil
		}
		bounds := fences[block]
		start, end := bounds.start, bounds.end
		if end <= start || end > len(source) {
			return ast.WalkSkipChildren, nil
		}
		var body strings.Builder
		for _, segment := range segments {
			body.Write(segment.Bytes(data))
		}
		if body.Len() > 64<<10 || strings.TrimSpace(body.String()) == "" {
			return ast.WalkSkipChildren, nil
		}
		refs = append(refs, markdownImage{
			line:       strings.Count(source[:end], "\n") + 1,
			renderKind: renderedMermaid, renderBody: body.String(),
			renderFirst:  strings.Count(source[:start], "\n") + 1,
			renderColumn: start - strings.LastIndexByte(source[:start], '\n') - 1,
			renderStop:   end - strings.LastIndexByte(source[:end], '\n') - 1,
			renderSource: source[start:end],
		})
		return ast.WalkSkipChildren, nil
	})
	return refs
}

func (m AppModel) renderedRefs(source string, suggestionLexer chroma.Lexer) []markdownImage {
	var refs []markdownImage
	if m.mermaid.Available() {
		refs = append(refs, markdownMermaidRefs(source)...)
	}
	if m.math.Available() {
		refs = append(refs, markdownMathRefs(source, supportsMarkdownSuggestions(suggestionLexer, m.syntax))...)
	}

	sort.SliceStable(refs, func(i, j int) bool { return refs[i].line < refs[j].line })
	return refs[:min(64, len(refs))]
}

func (m AppModel) renderSource(ctx context.Context, kind renderedKind, body string, inline, dark, refresh bool) (rendercache.Image, error) {
	if kind == renderedMermaid {
		return m.mermaid.Render(ctx, body, dark, refresh)
	}
	return m.math.Render(ctx, body, inline, dark, refresh)
}
