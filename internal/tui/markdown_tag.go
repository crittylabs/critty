package tui

import (
	"bytes"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

type markdownTagNode struct {
	ast.BaseInline
	start, end int
}

var markdownTagKind = ast.NewNodeKind("MarkdownTag")

func (n *markdownTagNode) Kind() ast.NodeKind        { return markdownTagKind }
func (n *markdownTagNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type markdownTagParser struct{}

func (markdownTagParser) Trigger() []byte { return []byte{'#'} }

func (markdownTagParser) Parse(_ ast.Node, reader text.Reader, context parser.Context) ast.Node {
	before := reader.PrecedingCharacter()
	if context.IsInLinkLabel() || !unicode.IsSpace(before) && !strings.ContainsRune("([{<\"'“‘*_~=", before) {
		return nil
	}
	line, segment := reader.PeekLine()
	end := len(line)
	for i, r := range string(line[1:]) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_-/", r) &&
			!(r > unicode.MaxASCII && unicode.In(r, unicode.M, unicode.So, unicode.Sk, unicode.Cf)) {
			end = i + 1
			break
		}
	}
	// Leave an enclosing emphasis delimiter for Goldmark.
	if delimiter := context.LastDelimiter(); delimiter != nil && delimiter.Char == '_' && delimiter.CanOpen {
		end = len(bytes.TrimRight(line[:end], "_"))
	}
	tag := bytes.TrimRight(line[1:end], "/")
	if len(tag) == 0 || tag[0] == '/' || bytes.Contains(tag, []byte("//")) ||
		bytes.IndexFunc(tag, func(r rune) bool { return r != '/' && !unicode.IsDigit(r) }) < 0 {
		return nil
	}
	length := len(tag) + 1
	node := &markdownTagNode{start: segment.Start, end: segment.Start + length}
	node.Init(node)
	reader.Advance(length)
	return node
}
