package tui

import (
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"golang.org/x/net/html"
)

type detailsTag struct {
	ast.BaseBlock
	tag, label string
	open       bool
}

var kindDetailsTag = ast.NewNodeKind("DetailsTag")

func (n *detailsTag) Kind() ast.NodeKind        { return kindDetailsTag }
func (n *detailsTag) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

// Parse the tags as single-line blocks so Goldmark can parse the body as
// Markdown, including blank lines, without matching tags inside code fences.
type detailsTagParser struct{}

func (detailsTagParser) Trigger() []byte { return []byte{'<'} }
func (detailsTagParser) Open(_ ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, _ := r.PeekLine()
	raw := strings.TrimSpace(string(line[pc.BlockOffset():]))
	if !strings.HasPrefix(raw, "<") {
		return nil, parser.NoChildren
	}
	tokens := html.NewTokenizer(strings.NewReader(raw))
	kind := tokens.Next()
	tag := tokens.Token()
	node := &detailsTag{}
	switch {
	case kind == html.EndTagToken && tag.Data == "details":
		node.tag = "/details"
	case kind == html.StartTagToken && tag.Data == "details":
		node.tag = "details"
		for _, attr := range tag.Attr {
			if attr.Key == "open" {
				node.open = true
			}
		}
		// Accept a summary directly after the opening tag on the same line.
		if rest := strings.TrimSpace(raw[len(tokens.Raw()):]); rest != "" {
			node.label = detailsSummary(rest)
			if node.label == "" {
				return nil, parser.NoChildren
			}
		}
	case kind == html.StartTagToken && tag.Data == "summary":
		node.tag, node.label = "summary", detailsSummary(raw)
		if node.label == "" {
			return nil, parser.NoChildren
		}
	default:
		return nil, parser.NoChildren
	}
	if node.tag == "/details" && strings.TrimSpace(raw[len(tokens.Raw()):]) != "" {
		return nil, parser.NoChildren
	}
	node.Init(node)
	r.AdvanceToEOL()
	return node, parser.NoChildren
}

func (detailsTagParser) Continue(ast.Node, text.Reader, parser.Context) parser.State {
	return parser.Close
}

func (detailsTagParser) Close(ast.Node, text.Reader, parser.Context) {}
func (detailsTagParser) CanInterruptParagraph() bool                 { return true }
func (detailsTagParser) CanAcceptIndentedLine() bool                 { return false }

func detailsSummary(raw string) string {
	tokens := html.NewTokenizer(strings.NewReader(raw))
	if tokens.Next() != html.StartTagToken || tokens.Token().Data != "summary" {
		return ""
	}
	var label strings.Builder
	consumed := len(tokens.Raw())
	for {
		kind := tokens.Next()
		consumed += len(tokens.Raw())
		switch kind {
		case html.ErrorToken:
			return ""
		case html.TextToken:
			label.Write(tokens.Text())
		case html.EndTagToken:
			if tokens.Token().Data == "summary" {
				if strings.TrimSpace(raw[consumed:]) != "" {
					return ""
				}
				if title := strings.TrimSpace(label.String()); title != "" {
					return title
				}
				return "Details"
			}
		}
	}
}

func collectDetails(root ast.Node, start int, lineAt func(int) int, sections map[int]*markdownFold) {
	var visit func(ast.Node)
	visit = func(parent ast.Node) {
		var stack []*markdownFold
		for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
			tag, ok := n.(*detailsTag)
			if !ok {
				if n.HasChildren() {
					visit(n)
				}
				continue
			}
			row := start + lineAt(tag.Pos()) + 1
			switch tag.tag {
			case "details":
				stack = append(stack, &markdownFold{first: row, label: tag.label, initiallyOpen: tag.open})
			case "summary":
				if len(stack) > 0 {
					section := stack[len(stack)-1]
					if prev, ok := n.PreviousSibling().(*detailsTag); ok && prev.tag == "details" && section.label == "" {
						section.label, section.summary = tag.label, row
					}
				}
			case "/details":
				if len(stack) > 0 {
					section := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					section.last = row
					if section.label == "" {
						section.label = "Details"
					}
					sections[section.first] = section
				}
			}
		}
	}
	visit(root)
}
