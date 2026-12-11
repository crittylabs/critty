package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
)

type markdownFootnote struct {
	start, end int
	number     int
}

type markdownReferences struct {
	context   parser.Context
	footnotes map[string]*markdownFootnote
}

func collectMarkdownReferences(root ast.Node, data []byte, context parser.Context) markdownReferences {
	// The preview parses projected paragraphs with their own source offsets.
	refs := markdownReferences{context: parser.NewContext()}
	var visit func(ast.Node)
	visit = func(n ast.Node) {
		if def, ok := n.(*extast.FootnoteDefinition); ok {
			if refs.footnotes == nil {
				refs.footnotes = make(map[string]*markdownFootnote)
			}
			label := def.Label.Str(data)
			if refs.footnotes[label] == nil {
				original := extension.ContextFootnotes(context).FindByLabel(def.Label.Bytes(data))
				extension.ContextFootnotes(refs.context).AddDefinition(original)
				i := def.Label.Index()
				refs.footnotes[label] = &markdownFootnote{start: i.Start - 2, end: i.Stop + 2}
			}
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
	}
	visit(root)
	return refs
}

func markdownFootnoteReferenceToken(start, end, number int, uri string) markdownToken {
	digits := [...]rune{'⁰', '¹', '²', '³', '⁴', '⁵', '⁶', '⁷', '⁸', '⁹'}
	label := strings.Map(func(digit rune) rune { return digits[digit-'0'] }, strconv.Itoa(number))
	return markdownToken{start: start, end: end, text: label,
		style: markdownAtomic | markdownLink, uri: uri}
}

func markdownFootnoteDefinitionToken(start, end, number int) markdownToken {
	return markdownToken{start: start, end: end, text: "[" + strconv.Itoa(number) + "]:",
		style: markdownAtomic | markdownDelimiter}
}

const footnoteLinkPrefix = "critty://footnote/"

func markdownFootnoteURI(line int) string {
	return footnoteLinkPrefix + strconv.Itoa(line)
}

func markdownFootnoteLine(uri string) int {
	if line, ok := strings.CutPrefix(uri, footnoteLinkPrefix); ok {
		n, err := strconv.Atoi(line)
		if err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func (m *AppModel) followMarkdownFootnote(line int) tea.Cmd {
	if m.readOnly {
		cmd, _ := m.followViewLink("#L" + strconv.Itoa(line))
		return cmd
	}
	tab := m.tab()
	ref := lineRef{line: line}
	if tab.cursorSide == "old" {
		ref.side = "old"
		if _, visible := m.contentLayout.oldRanges[line]; !visible {
			if diff := tab.displayDiff(); diff != nil {
				for after, before := range diff.CommonLines {
					if before == line {
						ref = lineRef{line: after}
						break
					}
				}
			}
		}
	}
	if _, visible := m.contentRenderedRange(ref.side, ref.line, ref.line); !visible {
		return m.reportLocationError("Footnote definition is unavailable.")
	}
	m.sourceJump = sourceJumpHighlight{}
	m.focusSourceRef(m.activeTab, ref)
	return nil
}
