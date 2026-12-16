package tui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
)

type markdownFootnote struct {
	start, end int
	number     int
	origins    []footnoteOrigin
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

type footnoteOrigin struct {
	lineRef
	start, end int
}

func markdownFootnoteURI(line int) string {
	return footnoteLinkPrefix + strconv.Itoa(line)
}

func (origin footnoteOrigin) uri(definition int) string {
	return markdownFootnoteURI(definition) + "/" + strconv.Itoa(origin.line) +
		"/" + strconv.Itoa(origin.start) + "/" + strconv.Itoa(origin.end)
}

func markdownFootnoteLine(uri string) int {
	if target, ok := strings.CutPrefix(uri, footnoteLinkPrefix); ok {
		line, _, _ := strings.Cut(target, "/")
		n, err := strconv.Atoi(line)
		if err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func footnoteReturnLink(uri string) bool {
	return strings.HasSuffix(uri, "/back")
}

func footnoteOriginFromURI(uri string) footnoteOrigin {
	parts := strings.Split(strings.TrimPrefix(uri, footnoteLinkPrefix), "/")
	if len(parts) != 4 {
		return footnoteOrigin{}
	}
	line, lineErr := strconv.Atoi(parts[1])
	start, startErr := strconv.Atoi(parts[2])
	end, endErr := strconv.Atoi(parts[3])
	if lineErr != nil || startErr != nil || endErr != nil || line <= 0 || start < 0 || end <= start {
		return footnoteOrigin{}
	}
	return footnoteOrigin{lineRef: lineRef{line: line}, start: start, end: end}
}

func (m *markdownSource) addFootnoteReturn(line int) {
	if line <= 0 || line > len(m.lines) {
		return
	}
	l := &m.lines[line-1]
	pos := len(l.source)
	l.tokens = append(l.tokens,
		markdownToken{start: pos, end: pos, text: " ", decoration: closingDecoration},
		markdownToken{start: pos, end: pos, text: "↩", uri: markdownFootnoteURI(line) + "/back",
			style: markdownLink, decoration: closingDecoration},
	)
}

type footnoteVisit struct {
	definition lineRef
	origin     footnoteOrigin
}

func (cache *markdownCache) leaveFootnote(ref lineRef) {
	if cache != nil && cache.footnoteVisit.definition != ref {
		cache.footnoteVisit = footnoteVisit{}
	}
}

func footnoteChoiceOrigin(uri string) (footnoteOrigin, bool) {
	if target, ok := strings.CutSuffix(uri, "/pick"); ok {
		return footnoteOriginFromURI(target), true
	}
	if target, ok := strings.CutSuffix(uri, "/pick-old"); ok {
		origin := footnoteOriginFromURI(target)
		origin.side = "old"
		return origin, true
	}
	return footnoteOrigin{}, false
}

func (m *AppModel) openFootnoteReferences(cache *markdownCache, definition lineRef, story bool) tea.Cmd {
	menu := referenceMenu{title: "Footnote references", story: story}
	add := func(source *markdownSource, line int, before bool) {
		for _, origin := range source.footnoteRefs[line] {
			suffix := "/pick"
			location := ""
			if before {
				if _, visible := m.contentLayout.oldRanges[origin.line]; !visible {
					continue
				}
				suffix = "/pick-old"
				location = "Old "
			}
			raw := source.lines[origin.line-1].source
			first := uniseg.GraphemeClusterCount(raw[:origin.start]) + 1
			last := uniseg.GraphemeClusterCount(raw[:origin.end])
			menu.rows = append(menu.rows, referenceChoice{
				uri:         origin.uri(definition.line) + suffix,
				label:       headerLabel(strings.TrimSpace(raw)),
				destination: location + referenceRangeLabel(origin.line, first, origin.line, last),
			})
		}
	}
	if definition.side != "old" {
		add(cache.after, definition.line, false)
		if cache.before != nil {
			add(cache.before, cache.diff.CommonLines[definition.line], true)
		}
	} else if cache.before != nil {
		add(cache.before, definition.line, true)
	}
	if cmd, ok := m.openDestinationList(menu); ok {
		return cmd
	}
	return m.reportLocationError("Footnote reference is unavailable.")
}

func (m *AppModel) followMarkdownFootnote(uri string, line int) tea.Cmd {
	tab := m.tab()
	cache := tab.markdown
	if cache == nil {
		return m.reportLocationError("Footnote is unavailable.")
	}
	ref := lineRef{line: line}
	if tab.cursorSide == "old" {
		ref.side = "old"
	}
	if origin, picked := footnoteChoiceOrigin(uri); picked {
		return m.focusFootnoteOrigin(cache, origin)
	}
	if footnoteReturnLink(uri) {
		if visit := cache.footnoteVisit; visit.definition == ref && visit.origin.line > 0 {
			cache.footnoteVisit = footnoteVisit{}
			return m.focusFootnoteOrigin(cache, visit.origin)
		}
		return m.openFootnoteReferences(cache, ref, false)
	}
	origin := footnoteOriginFromURI(uri)
	origin.side = ref.side
	if ref.side == "old" {
		if _, visible := m.contentLayout.oldRanges[line]; !visible && cache.diff != nil {
			for after, before := range cache.diff.CommonLines {
				if before == line {
					ref = lineRef{line: after}
					break
				}
			}
		}
	}
	if _, visible := m.contentRenderedRange(ref.side, ref.line, ref.line); !visible &&
		(ref.side == "old" || tab.doc == nil || !tab.doc.HasLine(ref.line)) {
		return m.reportLocationError("Footnote definition is unavailable.")
	}
	m.sourceJump = sourceJumpHighlight{}
	m.focusSourceRef(m.activeTab, ref, jumpToLine)
	cache.footnoteVisit = footnoteVisit{definition: ref, origin: origin}
	return nil
}

func (m *AppModel) focusFootnoteOrigin(cache *markdownCache, origin footnoteOrigin) tea.Cmd {
	source := cache.after
	if origin.side == "old" {
		source = cache.before
	}
	if source == nil || origin.line <= 0 || origin.line > len(source.lines) || origin.end > len(source.lines[origin.line-1].source) {
		return m.reportLocationError("Footnote reference is unavailable.")
	}
	if _, visible := m.contentRenderedRange(origin.side, origin.line, origin.line); !visible && origin.side == "old" {
		return m.reportLocationError("Footnote reference is unavailable.")
	}
	m.sourceJump = sourceJumpHighlight{
		path: m.tab().path, side: origin.side, line: origin.line, text: source.lines[origin.line-1].source,
		start: origin.start, end: origin.end,
	}
	m.focusSourceRef(m.activeTab, origin.lineRef, jumpToLine)
	return nil
}

func (note *markdownFootnote) sortedOrigins() []footnoteOrigin {
	slices.SortFunc(note.origins, func(a, b footnoteOrigin) int {
		return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.start, b.start))
	})
	return note.origins
}
