package tui

import (
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/text"
	"golang.org/x/net/html"
)

var markdownScriptKind = ast.NewNodeKind("MarkdownScript")

type markdownScriptNode struct {
	ast.BaseInline
	start, end int
	text       string
}

func (n *markdownScriptNode) Kind() ast.NodeKind        { return markdownScriptKind }
func (n *markdownScriptNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

// Convert a subscript or superscript only when the whole label has a
// Unicode equivalent. Leave unsupported labels and their HTML visible.
func groupMarkdownScripts(parent ast.Node, source []byte) {
	for n := parent.FirstChild(); n != nil; {
		next := n.NextSibling()
		open, ok := n.(*ast.RawHTML)
		if !ok {
			groupMarkdownScripts(n, source)
			n = next
			continue
		}
		name, kind := markdownScriptTag(open, source)
		if kind != html.StartTagToken {
			n = next
			continue
		}
		last := next
		for last != nil && last.Kind() == ast.KindText {
			last = last.NextSibling()
		}
		close, ok := last.(*ast.RawHTML)
		if !ok || close == next {
			n = next
			continue
		}
		closeName, closeKind := markdownScriptTag(close, source)
		if closeKind != html.EndTagToken || closeName != name {
			n = next
			continue
		}
		a, b := open.Value.Indices(), close.Value.Indices()
		raw := source[a[len(a)-1].Stop:b[0].Start]
		label := markdownScriptText(text.NewDecoder().Decode(raw), name)
		if label == "" {
			n = next
			continue
		}
		script := &markdownScriptNode{start: a[0].Start, end: b[len(b)-1].Stop, text: label}
		script.Init(script)
		parent.InsertBefore(open, script)
		next = close.NextSibling()
		for child := ast.Node(open); child != next; {
			following := child.NextSibling()
			parent.RemoveChild(child)
			child = following
		}
		n = next
	}
}

func markdownScriptTag(node *ast.RawHTML, source []byte) (string, html.TokenType) {
	raw := node.Value.Str(source)
	prefix := strings.TrimPrefix(strings.TrimPrefix(raw, "<"), "/")
	if len(prefix) < 3 || !(strings.EqualFold(prefix[:3], "sup") || strings.EqualFold(prefix[:3], "sub")) {
		return "", html.ErrorToken
	}
	name, kind := markdownInlineHTMLTag(raw)
	if name != "sub" && name != "sup" {
		return "", html.ErrorToken
	}
	return name, kind
}

func markdownScriptText(source []byte, tag string) string {
	const digitsAndSigns = "0123456789+-=()"
	values := []rune("₀₁₂₃₄₅₆₇₈₉₊₋₌₍₎")
	if tag == "sup" {
		values = []rune("⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾")
	}
	var b strings.Builder
	for _, char := range source {
		column := strings.IndexByte(digitsAndSigns, char)
		if column < 0 {
			return ""
		}
		b.WriteRune(values[column])
	}
	return b.String()
}
