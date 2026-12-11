package tui

import (
	"strconv"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"golang.org/x/net/html"
)

type markdownDetails struct {
	parent               *markdownDetails
	first, summary, last int
	label                string
	initiallyOpen        bool
}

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

func (m *markdownSource) collectDetails(root ast.Node, start, end int, lineAt func(int) int) {
	var sections map[int]*markdownDetails
	var visit func(ast.Node)
	visit = func(parent ast.Node) {
		var stack []*markdownDetails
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
				stack = append(stack, &markdownDetails{first: row, label: tag.label, initiallyOpen: tag.open})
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
					if sections == nil {
						sections = make(map[int]*markdownDetails)
					}
					sections[section.first] = section
				}
			}
		}
	}
	visit(root)
	if len(sections) == 0 {
		return
	}
	var section *markdownDetails
	for row := start + 1; row <= end; row++ {
		if next := sections[row]; next != nil {
			next.parent, section = section, next
		}
		m.lines[row-1].details = section
		if section != nil && row == section.last {
			section = section.parent
		}
	}
}

const disclosurePrefix = "critty://details?"

func detailsURI(line int, before bool) string {
	if before {
		line = -line
	}
	return disclosurePrefix + strconv.Itoa(line)
}

func detailsRef(uri string) (lineRef, bool) {
	raw, ok := strings.CutPrefix(uri, disclosurePrefix)
	if !ok {
		return lineRef{}, false
	}
	line, err := strconv.Atoi(raw)
	if err != nil || line == 0 {
		return lineRef{}, false
	}
	if line < 0 {
		return lineRef{line: -line, side: "old"}, true
	}
	return lineRef{line: line}, true
}

func (t *FileTab) detailsOpen(section *markdownDetails) bool {
	open, overridden := t.markdown.details[section]
	if overridden {
		return open
	}
	return section.initiallyOpen
}

func (t *FileTab) setDetailsOpen(section *markdownDetails, open bool) {
	if t.markdown.details == nil {
		t.markdown.details = make(map[*markdownDetails]bool)
	}
	t.markdown.details[section] = open
}

func (t *FileTab) toggleDetails(ref lineRef) bool {
	line := t.markdownParsedLine(ref.line, ref.side == "old")
	if line == nil || line.details == nil || line.details.first != ref.line {
		return false
	}
	t.setDetailsOpen(line.details, !t.detailsOpen(line.details))
	return true
}

func (t *FileTab) detailsLineHidden(ref lineRef, search bool) bool {
	line := t.markdownParsedLine(ref.line, ref.side == "old")
	if line == nil || line.details == nil {
		return false
	}
	section := line.details
	if ref.line == section.summary || ref.line == section.last {
		return true
	}
	if search {
		return false
	}
	if ref.line == section.first {
		section = section.parent
	}
	for ; section != nil; section = section.parent {
		if !t.detailsOpen(section) {
			return true
		}
	}
	return false
}

func (t *FileTab) revealCursorDetails() {
	line := t.markdownParsedLine(t.cursorLine, t.cursorSide == "old")
	if line == nil || line.details == nil {
		return
	}
	section := line.details
	if t.cursorLine == section.summary || t.cursorLine == section.last {
		t.cursorLine = section.first
		t.cursorOnAnnotation = false
	}
	if t.cursorLine == section.first {
		section = section.parent
	}
	for ; section != nil; section = section.parent {
		t.setDetailsOpen(section, true)
	}
}

func (m *AppModel) searchingDetails() bool {
	return m.isearch.active && m.isearch.target == searchFiles
}

func (m *AppModel) toggleMarkdownDetails(ref lineRef) bool {
	if len(m.tabs) == 0 || !m.tab().toggleDetails(ref) {
		return false
	}
	t := m.tab()
	if t.detailsLineHidden(lineRef{line: t.cursorLine, side: t.cursorSide}, false) {
		t.cursorLine, t.cursorSide = ref.line, ref.side
		t.cursorOnAnnotation, t.cursorOnForm, t.cursorAnnoIdx = false, false, 0
	}
	m.rebuildContent()
	m.scrollToCursor()
	return true
}
