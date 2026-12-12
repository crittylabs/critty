package tui

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

var obsidianCommentKind = ast.NewNodeKind("ObsidianComment")

type obsidianComment struct {
	ast.BaseInline
	start, end int
}

func (*obsidianComment) Kind() ast.NodeKind          { return obsidianCommentKind }
func (n *obsidianComment) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type obsidianCommentParser struct{}

func (obsidianCommentParser) Trigger() []byte { return []byte{'%'} }

func (obsidianCommentParser) Parse(_ ast.Node, r text.Reader, _ parser.Context) ast.Node {
	line, start := r.PeekLine()
	if !bytes.HasPrefix(line, []byte("%%")) {
		return nil
	}
	row, position := r.Position()
	from := 2
	for len(line) > 0 {
		if close := bytes.Index(line[from:], []byte("%%")); close >= 0 {
			_, segment := r.Position()
			length := from + close + 2
			comment := &obsidianComment{start: start.Start, end: segment.Start + length}
			comment.Init(comment)
			r.Advance(length)
			return comment
		}
		r.AdvanceLine()
		line, _ = r.PeekLine()
		from = 0
	}
	r.SetPosition(row, position)
	return nil
}

var obsidianCommentBlockKind = ast.NewNodeKind("ObsidianCommentBlock")

type obsidianCommentBlock struct {
	ast.BaseBlock
	segments []text.Segment
	closed   bool
}

func (*obsidianCommentBlock) Kind() ast.NodeKind          { return obsidianCommentBlockKind }
func (n *obsidianCommentBlock) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type obsidianCommentBlockParser struct{}

func (obsidianCommentBlockParser) Trigger() []byte { return []byte{'%'} }

func (obsidianCommentBlockParser) Open(_ ast.Node, r text.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, segment := r.PeekLine()
	// Text can follow the opening delimiter. A pair on the same line
	// belongs to the inline parser.
	tail, startsComment := bytes.CutPrefix(bytes.TrimSpace(line), []byte("%%"))
	if !startsComment || bytes.Contains(tail, []byte("%%")) || !obsidianCommentBlockHasClose(r.Source()[segment.Stop:]) {
		return nil, parser.NoChildren
	}
	block := &obsidianCommentBlock{segments: []text.Segment{segment}}
	block.Init(block)
	r.AdvanceToEOL()
	return block, parser.NoChildren
}

func obsidianCommentBlockHasClose(source []byte) bool {
	for line := range bytes.Lines(source) {
		line = bytes.TrimSpace(line)
		for len(line) > 0 && line[0] == '>' {
			line = bytes.TrimSpace(line[1:])
		}
		if bytes.Equal(line, []byte("%%")) {
			return true
		}
	}
	return false
}

func (obsidianCommentBlockParser) Continue(n ast.Node, r text.Reader, _ parser.Context) parser.State {
	block := n.(*obsidianCommentBlock)
	if block.closed {
		return parser.Close
	}
	line, segment := r.PeekLine()
	block.segments = append(block.segments, segment)
	block.closed = bytes.Equal(bytes.TrimSpace(line), []byte("%%"))
	r.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

func (obsidianCommentBlockParser) Close(ast.Node, text.Reader, parser.Context) {}
func (obsidianCommentBlockParser) CanInterruptParagraph() bool                 { return false }
func (obsidianCommentBlockParser) CanAcceptIndentedLine() bool                 { return false }

func (m *AppModel) hidesMarkdownComments(t *FileTab) bool {
	return m.readOnly && !t.markdownSourceView && t.displayDiff() == nil && !m.splitPatchDocument(t) && !m.searchingFoldedText()
}

func (line *markdownLine) hideComments() {
	tokens := line.displayTokens()
	if !slices.ContainsFunc(tokens, func(token markdownToken) bool { return token.style&markdownComment != 0 }) {
		return
	}
	line.previewTokens = slices.DeleteFunc(slices.Clone(tokens), func(token markdownToken) bool {
		return token.style&markdownComment != 0
	})
	line.commentHidden = !slices.ContainsFunc(line.previewTokens, func(token markdownToken) bool {
		return token.style&(markdownQuoteBar|markdownCalloutBar) == 0 && strings.TrimSpace(token.text) != ""
	})
}

func (t *FileTab) markdownCommentLineHidden(line int) bool {
	parsed := t.markdownParsedLine(line, false)
	return parsed != nil && parsed.commentHidden
}

func (t *FileTab) moveOffHiddenMarkdownComment() {
	if t.cursorSide != "" || !t.markdownCommentLineHidden(t.cursorLine) {
		return
	}
	line := t.cursorLine
	for line <= t.doc.LineCount() && t.markdownCommentLineHidden(line) {
		line++
	}
	if line > t.doc.LineCount() {
		line = t.cursorLine - 1
		for line > 0 && t.markdownCommentLineHidden(line) {
			line--
		}
	}
	t.cursorLine = line
}
