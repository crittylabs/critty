package tui

import (
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

var markdownStrikethroughKind = ast.NewNodeKind("MarkdownStrikethrough")

type markdownStrikethroughNode struct {
	ast.BaseInline
	contentEnd, size int
}

func (n *markdownStrikethroughNode) Kind() ast.NodeKind        { return markdownStrikethroughKind }
func (n *markdownStrikethroughNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type markdownStrikethroughDelimiter struct {
	contentEnd int
}

func (*markdownStrikethroughDelimiter) IsDelimiter(c byte) bool { return c == '~' }

func (d *markdownStrikethroughDelimiter) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	if opener.Char != closer.Char || opener.Length != closer.Length {
		return false
	}
	d.contentEnd = closer.Value.Index().Start
	return true
}

func (d *markdownStrikethroughDelimiter) OnMatch(size int) ast.Node {
	n := &markdownStrikethroughNode{contentEnd: d.contentEnd, size: size}
	n.Init(n)
	return n
}

type markdownStrikethroughParser struct{}

func (markdownStrikethroughParser) Trigger() []byte { return []byte{'~'} }

func (markdownStrikethroughParser) Parse(_ ast.Node, reader text.Reader, context parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	before := reader.PrecedingCharacter()
	if before == '~' {
		return nil
	}
	size := 1
	if len(line) > 1 && line[1] == '~' {
		size++
		if len(line) > 2 && line[2] == '~' {
			return nil
		}
	}
	after := rune(' ')
	if len(line) > size {
		after, _ = utf8.DecodeRune(line[size:])
	}
	open := parser.IsLeftFlankingDelimiterRun(before, after)
	close := parser.IsRightFlankingDelimiterRun(before, after)
	if !open && !close {
		return nil
	}
	delimiter := parser.NewDelimiter(open, close, size, '~', &markdownStrikethroughDelimiter{})
	delimiter.Value = text.NewSingleLineValueFromIndex(text.NewIndex(segment.Start, segment.Start+size), reader.Decoder())
	reader.Advance(size)
	context.PushDelimiter(delimiter)
	return delimiter
}
