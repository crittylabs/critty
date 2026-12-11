package tui

import (
	"image/color"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

type markdownHighlightColor uint8

const (
	highlightNone markdownHighlightColor = iota
	highlightDefault
	highlightYellow
	highlightRed
	highlightOrange
	highlightGreen
	highlightBlue
	highlightPurple
)

var markdownHighlightKind = ast.NewNodeKind("Highlight")

type markdownHighlightNode struct {
	ast.BaseInline
	contentStart, contentEnd int
	color                    markdownHighlightColor
}

func (n *markdownHighlightNode) Kind() ast.NodeKind        { return markdownHighlightKind }
func (n *markdownHighlightNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

// Strip the color marker from the first text node while preserving its source
// position for copying the highlight and switching to Source view.
func (n *markdownHighlightNode) stripMarker() {
	first, ok := n.FirstChild().(*ast.Text)
	if !ok {
		return
	}
	i := first.Value.Index()
	if i.Start != n.Pos()+2 || i.Start == n.contentStart || i.Stop < n.contentStart {
		return
	}
	if i.Stop == n.contentStart && !first.SoftLineBreak() && !first.HardLineBreak() {
		n.RemoveChild(first)
		return
	}
	first.Value = text.NewSingleLineValueFromIndex(text.NewIndex(n.contentStart, i.Stop), text.NewDecoder())
}

type markdownHighlightDelimiter struct {
	contentStart, contentEnd int
	color                    markdownHighlightColor
}

func (*markdownHighlightDelimiter) IsDelimiter(c byte) bool { return c == '=' }

func (d *markdownHighlightDelimiter) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	end := closer.Value.Index().Start
	if opener.Char != closer.Char || end <= d.contentStart {
		return false
	}
	d.contentEnd = end
	return true
}

func (d *markdownHighlightDelimiter) OnMatch(int) ast.Node {
	n := &markdownHighlightNode{contentStart: d.contentStart, contentEnd: d.contentEnd, color: d.color}
	n.Init(n)
	return n
}

type markdownHighlightParser struct{}

func (markdownHighlightParser) Trigger() []byte { return []byte{'='} }

func (markdownHighlightParser) Parse(_ ast.Node, reader text.Reader, context parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	before := reader.PrecedingCharacter()
	if len(line) < 2 || line[1] != '=' || before == '=' || len(line) > 2 && line[2] == '=' {
		return nil
	}
	after := rune(' ')
	if len(line) > 2 {
		after, _ = utf8.DecodeRune(line[2:])
	}
	canOpen := parser.IsLeftFlankingDelimiterRun(before, after)
	canClose := parser.IsRightFlankingDelimiterRun(before, after)
	if !canOpen && !canClose {
		return nil
	}
	shade, markerSize := markdownHighlightMarker(after)
	delimiter := &markdownHighlightDelimiter{contentStart: segment.Start + 2 + markerSize, color: shade}
	node := parser.NewDelimiter(canOpen, canClose, 2, '=', delimiter)
	node.Value = text.NewSingleLineValueFromIndex(text.NewIndex(segment.Start, segment.Start+2), reader.Decoder())
	reader.Advance(2)
	context.PushDelimiter(node)
	return node
}

func markdownHighlightMarker(marker rune) (markdownHighlightColor, int) {
	switch marker {
	case '🟡':
		return highlightYellow, utf8.RuneLen(marker)
	case '🔴':
		return highlightRed, utf8.RuneLen(marker)
	case '🟠':
		return highlightOrange, utf8.RuneLen(marker)
	case '🟢':
		return highlightGreen, utf8.RuneLen(marker)
	case '🔵':
		return highlightBlue, utf8.RuneLen(marker)
	case '🟣':
		return highlightPurple, utf8.RuneLen(marker)
	default:
		return highlightDefault, 0
	}
}

func (c markdownHighlightColor) background(dark bool) color.Color {
	// Match the light and dark fills in the reference Obsidian screenshots.
	palette := [...]struct{ light, dark string }{
		highlightDefault: {"#FCEDB5", "#746833"},
		highlightYellow:  {"#ECDCC4", "#565A3E"},
		highlightRed:     {"#F9C5C9", "#612E33"},
		highlightOrange:  {"#F5D3BB", "#594430"},
		highlightGreen:   {"#C4E9CB", "#2B553D"},
		highlightBlue:    {"#BCD3F5", "#1C3C68"},
		highlightPurple:  {"#DBD2F6", "#463F68"},
	}
	shade := palette[c]
	return lipgloss.LightDark(dark)(lipgloss.Color(shade.light), lipgloss.Color(shade.dark))
}
