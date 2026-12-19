package tui

import (
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/alecthomas/chroma/v3"
	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
	"golang.org/x/net/html"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/syntax"
)

type markdownStyle uint32

type markdownDecoration uint8

const (
	noDecoration markdownDecoration = iota
	openingDecoration
	closingDecoration
	remoteImageDecoration
	localImageDecoration
)

const (
	markdownBold markdownStyle = 1 << iota
	markdownItalic
	markdownCode
	markdownLink
	markdownCodePadding
	markdownRendered
	markdownDelimiter
	markdownKeyboard
	markdownFenceLanguage
	markdownFenceAttribute
	markdownCalloutTitle
	markdownCalloutBar
	markdownAtomic
	markdownQuoteBar
	markdownHTML
	markdownHeadingMarker
	markdownFoldToggle
	markdownBookmark
	markdownStrikethrough
	markdownComment
	markdownColorBadge
	markdownTag
	markdownTaskStatus
	markdownListMarker
	markdownTimeMarker
	markdownUnderline
	markdownMarked
	markdownFaint
	markdownTimestamp
	markdownShaded
)

// Tokens retain source byte ranges so word-diff colors can be applied after
// parsing, without interpreting each changed fragment as separate Markdown.
type markdownToken struct {
	start, end int
	text       string
	style      markdownStyle
	highlight  markdownHighlightColor
	swatch     markdownColorSwatch
	uri        string
	sourceEnd  int
	syntax     chroma.TokenType
	decoration markdownDecoration
	callout    calloutKind
	yamlState  string
}

type markdownLine struct {
	fold             *markdownFold
	panel            *markdownPanel
	panelDelimiter   bool
	source           string
	headingLevel     int
	headingEdge      *markdownLine
	headingTail      bool
	setextRule       *markdownSetextRule
	tokens           []markdownToken
	frontmatter      bool
	frontmatterLinks []linkSpan
	diffLinks        []linkSpan
	changedLinks     []linkSpan
	cells            [][2]int
	tableRow         bool
	tableHeader      bool
	tableSep         bool
	thematicBreak    bool
	ruleStart        int
	literal          bool
	codeBlock        bool
	wikiBlock        string
	wikiEmbeds       []wikiLink
	quoted           bool
	calloutBody      bool
	taskStatus       icons.Kind
	wrapStart        int
	wrapExtra        int
	wrapIndent       int
	previewTokens    []markdownToken
	previewHidden    bool
	previewFirst     int // first source line of a rendered range (zero for ordinary lines)
	commentHidden    bool
	previewMap       []previewDisplaySpan
	previewBands     []previewDisplayBand
	previewWidth     int
	previewScroll    *horizontalBlockViewport

	markdownSuggestion bool
	mark, listItem     *markdownMark
	copyCode           string
	filterLanguage     string
	filterClosing      int
	fenceEdge          markdownFenceEdge
	fenceOpening       int
	// plainRender caches the rendering without word-diff segments, and
	// inlineRender the one for the segments it was last rendered with.
	plainRender, inlineRender markdownRender
	wrapped                   markdownWrap
	shade                     headingShade
}

type markdownEdit struct {
	start, end int
	tokens     []markdownToken
}

type markdownSource struct {
	frontmatterEnd    int
	frontmatterMarker int
	imageMarkLines    []int
	previewBlocks     map[int][]string

	lines           []markdownLine
	source          string
	offsets         []int
	markup          []markdownMarkup
	fences          []markdownFence
	panels          []*markdownPanel
	headings        []outlineSymbol
	headingText     []string
	anchors         map[string]int
	namedAnchors    map[string]int
	htmlBookmarks   []markdownBookmarkSpan
	suggestionLexer chroma.Lexer
	fenceLexers     map[string]chroma.Lexer
	syntax          *syntax.Rules
	symbols         icons.Set
	hasCodeBlocks   bool
	footnoteLinks   bool
	footnoteRefs    map[int][]footnoteOrigin
}

func parseMarkdownSource(lines []string, known map[int]bool, suggestion ...chroma.Lexer) *markdownSource {
	return parseMarkdownWithSyntax(lines, known, nil, icons.Plain, suggestion...)
}

func parseMarkdownWithSyntax(lines []string, known map[int]bool, rules *syntax.Rules, symbols icons.Set, suggestion ...chroma.Lexer) *markdownSource {
	return parseMarkdownContent(lines, known, rules, symbols, true, suggestion...)
}

func parseMarkdownContent(lines []string, known map[int]bool, rules *syntax.Rules, symbols icons.Set, footnoteLinks bool, suggestion ...chroma.Lexer) *markdownSource {
	return parseMarkdownSections(lines, known, rules, symbols, footnoteLinks, true, nil, suggestion...)
}

func parseMarkdownSections(lines []string, known map[int]bool, rules *syntax.Rules, symbols icons.Set, footnoteLinks, frontmatter bool, splits []int, suggestion ...chroma.Lexer) *markdownSource {
	result := &markdownSource{syntax: rules, symbols: symbols, footnoteLinks: footnoteLinks, lines: make([]markdownLine, len(lines)), source: strings.Join(lines, "\n"), offsets: make([]int, len(lines))}
	if len(suggestion) > 0 {
		result.suggestionLexer = suggestion[0]
	}
	for i, line := range lines {
		if i > 0 {
			result.offsets[i] = result.offsets[i-1] + len(lines[i-1]) + 1
		}
		result.lines[i] = markdownLine{source: line, literal: true, wrapStart: -1,
			tokens: []markdownToken{{end: len(line), text: line}}}
	}
	start := 0
	if frontmatter {
		start = result.parseFrontmatter(known)
	}
	for start < len(lines) {
		if known != nil && !known[start+1] {
			start++
			continue
		}
		for len(splits) > 0 && splits[0] <= start {
			splits = splits[1:]
		}
		end := start + 1
		for end < len(lines) && (len(splits) == 0 || end < splits[0]) && (known == nil || known[end+1]) {
			end++
		}
		result.parseRun(start, end, known != nil)
		start = end
	}
	result.fenceLexers = nil
	for _, mark := range result.htmlBookmarks {
		result.lines[mark.row].markBookmark(mark.start, mark.end, "#"+mark.label, symbols)
	}
	result.htmlBookmarks = nil
	for i := range result.lines {
		result.lines[i].styleWikiBlock(symbols)
	}
	result.prepareWrapping()
	ids := parser.NewIDs(parser.WithIDGenerator(markdownHeadingIDs{}))
	for i, heading := range result.headings {
		id := string(ids.Generate([]byte(result.headingText[i]), ast.KindHeading))
		indexMarkdownAnchor(&result.anchors, id, heading.line)
	}
	result.headingText = nil
	for line := range result.footnoteRefs {
		result.addFootnoteReturn(line)
	}
	return result
}

func (m *markdownSource) parseRun(start, end int, incomplete bool) {
	base := m.offsets[start]
	source := m.source[base : m.offsets[end-1]+len(m.lines[end-1].source)]
	offsets := make([]int, end-start)
	for i := range offsets {
		offsets[i] = m.offsets[start+i] - base
	}
	data := []byte(source)
	context := parser.NewContext()
	root := markdownBlockParser.Parse(data, parser.WithContext(context))
	edits := make([][]markdownEdit, len(offsets))
	var setextRules []markdownSetextRule
	lineAt := func(offset int) int {
		return max(0, sort.Search(len(offsets), func(i int) bool { return offsets[i] > offset })-1)
	}
	var panels []*markdownPanel
	if strings.Contains(source, "tabs") {
		panels = m.projectPanelFences(data, root, context, offsets, start, lineAt)
		if len(panels) > 0 {
			context = parser.NewContext()
			root = markdownBlockParser.Parse(data, parser.WithContext(context))
		}
	}
	if strings.Contains(source, ".tabset") {
		tabsets := m.projectTabsetHeadings(data, root, panels, start, end, lineAt, func(from, to int) {
			row := lineAt(from)
			edits[row] = append(edits[row], markdownEdit{start: from - offsets[row], end: to - offsets[row]})
		})
		panels = append(panels, tabsets...)
		if len(tabsets) > 0 {
			context = parser.NewContext()
			root = markdownBlockParser.Parse(data, parser.WithContext(context))
		}
	}
	m.assignPanels(panels)
	folds := make(map[int]*markdownFold)
	collectDetails(root, start, lineAt, folds)
	refs := collectMarkdownReferences(root, data, context)
	for _, def := range context.LinkDefinitions() {
		// Reference destinations must own their bytes in the projected parse.
		refs.context.AddLinkDefinition(parser.NewLinkDefinition(def.Label(), def.Destination(), def.Title()))
	}
	fences, _ := context.Get(markdownFenceBounds).(map[ast.Node]fenceBounds)
	var visit func(ast.Node, *markdownMark)
	visit = func(n ast.Node, item *markdownMark) {
		var currentItem *markdownMark
		mark := func(first, last int, ownMark bool) {
			m.markMarkdownRows(start+first, start+last, item, ownMark)
		}
		switch n.(type) {
		case *ast.LinkReferenceDefinition:
			def := n.(*ast.LinkReferenceDefinition)
			destination := def.Destination.Index()
			destinationRow := lineAt(destination.Start)
			last := destination.Stop
			if title := def.Title.Indices(); len(title) > 0 {
				last = max(last, title[len(title)-1].Stop)
			}
			for row := lineAt(def.Pos()); row <= lineAt(last); row++ {
				raw := m.lines[start+row].source
				from := max(0, def.Pos()-offsets[row])
				token := markdownToken{start: from, end: len(raw), text: raw[from:], style: markdownDelimiter}
				tokens := []markdownToken{token}
				if row == destinationRow && destination.Start < destination.Stop {
					tokens = linkedMarkdownTokens(tokens, []linkSpan{{
						start: destination.Start - offsets[row], end: destination.Stop - offsets[row],
						uri: def.Destination.Str(data),
					}})
				}
				edits[row] = append(edits[row], markdownEdit{from, len(raw), tokens})
			}
		case *ast.ListItem:
			row := start + lineAt(n.Pos())
			currentItem = &markdownMark{first: row, last: row, list: true}
			item = currentItem
			m.lines[row].listItem = item
		case *extast.TableHeader, *extast.TableRow:
			m.lines[start+lineAt(n.Pos())].tableRow = true
		case *ast.Paragraph, *ast.Heading, *extast.TableCell:
			heading, isHeading := n.(*ast.Heading)
			if isHeading {
				m.headingText = append(m.headingText, outlineHeadingText(heading, data))
				m.headings = append(m.headings, outlineSymbol{outlineHeading: outlineHeading{
					line: start + lineAt(heading.Pos()) + 1, level: heading.Level,
					label: outlineHeadingLabel(heading, data),
				}, kind: icons.Heading})
			}
			segments := n.(ast.BlockNode).Source()
			if len(segments) == 0 {
				if isHeading {
					row := lineAt(heading.Pos())
					m.lines[start+row].headingLevel = heading.Level
					if heading.HeadingKind == ast.HeadingKindATX {
						addATXHeadingEdit(heading, row, offsets, edits)
						if !m.lines[start+row].panelDelimiter {
							m.markHeadingTail(start+row, heading.Level, end)
						}
					}
					mark(row, row, true)
				}
				return
			}
			first, last := lineAt(segments[0].Start), lineAt(segments[len(segments)-1].Stop-1)
			_, tableCell := n.(*extast.TableCell)
			switch {
			case isHeading:
				headingLast := last
				if heading.HeadingKind == ast.HeadingKindSetext {
					headingLast = min(last+1, len(offsets)-1)
				}
				mark(first, headingLast, true)
			case n.Kind() == ast.KindParagraph:
				mark(first, last, false)
			}
			// A patch edge may cut through an enclosing block. A recognized table
			// already has its header and delimiter, and cells end with the row.
			if incomplete && (first == 0 && start > 0 || last == len(offsets)-1 && !tableCell) {
				return
			}
			if isHeading {
				for i := first; i <= last; i++ {
					m.lines[start+i].headingLevel = heading.Level
				}
				if heading.HeadingKind == ast.HeadingKindATX {
					addATXHeadingEdit(heading, first, offsets, edits)
					if !m.lines[start+last].panelDelimiter {
						m.markHeadingTail(start+last, heading.Level, end)
					}
				} else if heading.HeadingKind == ast.HeadingKindSetext && last+1 < len(offsets) {
					rule := markdownSetextRule{line: &m.lines[start+last+1], level: heading.Level}
					for _, segment := range segments {
						row := lineAt(segment.Start)
						rule.title = append(rule.title, markdownHeadingLine{
							line: &m.lines[start+row], start: segment.Start - offsets[row], end: segment.Stop - offsets[row],
						})
					}
					setextRules = append(setextRules, rule)
				}
			}
			if tableCell {
				m.lines[start+first].cells = append(m.lines[start+first].cells, [2]int{segments[0].Start - offsets[first], segments[len(segments)-1].Stop - offsets[first]})
				if n.PreviousSibling() == nil {
					mark(first, first, false)
				}
				_, header := n.Parent().(*extast.TableHeader)
				m.lines[start+first].tableHeader = header
				if header && first+1 < len(offsets) {
					m.lines[start+first+1].tableSep = true
					if n.PreviousSibling() == nil {
						mark(first+1, first+1, false)
					}
				}
			}
			m.markParagraphWrapping(n, segments, start, offsets, lineAt)
			if n.Kind() == ast.KindParagraph {
				segments = m.markTaskStatus(n, segments, start, offsets, edits, first)
			}
			if len(segments) > 0 {
				m.parseBlock(data, segments, offsets, start, edits, lineAt, refs)
			}
			return
		case *ast.CodeBlock:
			if block := n.(*ast.CodeBlock); block.CodeBlockKind == ast.CodeBlockKindFenced && (!incomplete || start == 0 || lineAt(block.Pos()) > 0) {
				info := m.codeFenceInfo(block, data)
				bounds := fences[block]
				if fence := m.addCodeFence(block, source, base); fence != nil {
					info.start, info.end = info.start+base, info.end+base
					closingEnd := 0
					if bounds.end > 0 {
						closingEnd = base + bounds.end
					}
					m.styleCodeFence(*fence, info, closingEnd)
					m.markCodeRows(fence.start, fence.end)
				}
				if !incomplete || bounds.end > 0 {
					m.markMarkdownCode(block, data, bounds, start, lineAt, item)
				}
				m.highlightCodeBlock(block, data, base, info)
			} else if block.CodeBlockKind == ast.CodeBlockKindIndented && !incomplete {
				segments := block.Value.Segments()
				if len(segments) > 0 {
					m.markCodeRows(base+segments[0].Start, base+segments[len(segments)-1].Stop)
					m.markMarkdownCode(block, data, fenceBounds{}, start, lineAt, item)
				}
			}
			return
		case *obsidianCommentBlock:
			block := n.(*obsidianCommentBlock)
			if block.closed {
				for _, segment := range block.segments {
					row := lineAt(segment.Start)
					line := &m.lines[start+row]
					from := segment.Start - offsets[row]
					to := min(len(line.source), segment.Stop-offsets[row])
					edits[row] = append(edits[row], markdownEdit{from, to, []markdownToken{{
						start: from, end: to, text: line.source[from:to], style: markdownComment,
					}}})
				}
			}
			return
		case *ast.HTMLBlock:
			segments := n.(*ast.HTMLBlock).Value.Segments()
			if len(segments) == 0 {
				return
			}
			first, last := lineAt(segments[0].Start), lineAt(segments[len(segments)-1].Stop-1)
			mark(first, last, false)
			if incomplete && (first == 0 && start > 0 || last == len(offsets)-1) {
				return
			}
			projection := projectMarkdownSegments(data, segments)
			m.indexHTMLAnchors(projection.text, func(offset int) int {
				return base + projection.sourceOffset(offset)
			})
			if raw := strings.TrimSpace(projection.text); first == last && markdownHTMLBreak(raw) {
				from := projection.sourceOffset(strings.Index(projection.text, raw)) - offsets[first]
				to := from + len(raw)
				edits[first] = append(edits[first], markdownEdit{from, to, []markdownToken{markdownBreakToken(from, to)}})
				return
			}
			m.highlightSyntaxSegments(projection, base, chroma.Literator(markdownHTMLTokens(projection.text)...), markdownHTML)
			return
		case *ast.ThematicBreak:
			row := lineAt(n.Pos())
			mark(row, row, true)
			if incomplete && (row == 0 && start > 0 || row == len(offsets)-1) {
				return
			}
			line := &m.lines[start+row]
			line.thematicBreak = true
			line.ruleStart = max(0, n.Pos()-offsets[row])
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child, item)
		}
		if currentItem != nil {
			m.fillListMarkGaps(currentItem)
			m.markListMarker(n, start, offsets, edits, lineAt(n.Pos()))
		}
	}
	visit(root, nil)
	for _, note := range refs.footnotes {
		if note.number == 0 {
			continue
		}
		row := lineAt(note.start)
		from, to := note.start-offsets[row], note.end-offsets[row]
		if len(note.origins) > 0 {
			if m.footnoteRefs == nil {
				m.footnoteRefs = make(map[int][]footnoteOrigin)
			}
			m.footnoteRefs[start+row+1] = note.sortedOrigins()
		}
		token := markdownFootnoteDefinitionToken(from, to, note.number)
		edits[row] = append(edits[row], markdownEdit{from, to, []markdownToken{token}})
	}
	for i, replacements := range edits {
		if len(replacements) == 0 {
			continue
		}
		line := &m.lines[start+i]
		sort.SliceStable(replacements, func(i, j int) bool { return replacements[i].start < replacements[j].start })
		line.tokens = nil
		pos := 0
		for _, edit := range replacements {
			if edit.start < pos {
				continue
			}
			line.tokens = append(line.tokens, markdownToken{start: pos, end: edit.start, text: line.source[pos:edit.start]})
			line.tokens = append(line.tokens, edit.tokens...)
			pos = edit.end
		}
		line.tokens = append(line.tokens, markdownToken{start: pos, end: len(line.source), text: line.source[pos:]})
		if slices.ContainsFunc(line.tokens, func(token markdownToken) bool {
			return token.decoration == remoteImageDecoration || token.decoration == localImageDecoration
		}) {
			m.imageMarkLines = append(m.imageMarkLines, start+i)
		}
		line.literal = false
	}
	m.applyQuotePrefixes(root, data, context, start, offsets, lineAt, incomplete)
	m.applyCallouts(root, data, context, start, offsets, lineAt, incomplete, folds)
	m.assignFolds(folds, start, end)
	for i := range setextRules {
		setextRules[i].apply()
	}
}

// Bullets become a glyph; ordered markers keep their text.
func (m *markdownSource) markListMarker(n ast.Node, base int, offsets []int, edits [][]markdownEdit, row int) {
	list, ok := n.Parent().(*ast.List)
	if !ok {
		return
	}
	column := n.Pos() - offsets[row]
	line := &m.lines[base+row]
	if column < 0 || column >= len(line.source) {
		return
	}
	end := column + 1
	token := markdownToken{start: column, text: line.source[column:end], style: markdownListMarker | markdownAtomic}
	if list.IsOrdered() {
		digits := len(line.source[column:]) - len(strings.TrimLeft(line.source[column:], "0123456789"))
		if digits == 0 || column+digits == len(line.source) {
			return
		}
		end = column + digits + 1
		token.text, token.style = line.source[column:end], markdownListMarker
	} else if token.text == "-" || token.text == "*" {
		token.text = "·"
	}
	token.end = end
	for _, edit := range edits[row] {
		if edit.start < end && edit.end > column {
			return
		}
	}
	edits[row] = append(edits[row], markdownEdit{column, end, []markdownToken{token}})
}

// Heading anchors retain Unicode text and use numbered suffixes for duplicates.
type markdownHeadingIDs struct{}

func (markdownHeadingIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	return []byte(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.IsMark(r), r == '-', r == '_':
			return unicode.ToLower(r)
		case r == ' ':
			return '-'
		default:
			return -1
		}
	}, string(value)))
}

type projectedMarkdownParagraph struct{ parser.BlockParser }

func (projectedMarkdownParagraph) Trigger() []byte { return []byte{'['} }

func (m *markdownSource) parseBlock(data []byte, segments []text.Segment, offsets []int, base int, edits [][]markdownEdit, lineAt func(int) int, refs markdownReferences) {
	projection := projectMarkdownSegments(data, segments)
	input := []byte(projection.text)
	output := make(map[int][]markdownToken)
	highlight := highlightNone
	var literalTags map[string]int
	appendToken := func(row int, token markdownToken) {
		token.highlight = highlight
		output[row] = append(output[row], token)
	}
	recordLink := func(span markdownMarkup, uri string) {
		from, to := projection.sourceOffset(span.start), projection.sourceOffset(span.end)
		if to <= from {
			return
		}
		for row := lineAt(from); row <= lineAt(to-1); row++ {
			line, offset := &m.lines[base+row], offsets[row]
			line.diffLinks = append(line.diffLinks, linkSpan{
				start: max(0, from-offset), end: min(len(line.source), to-offset), uri: uri,
			})
		}
	}
	emitSyntax := func(from, to int, value string, style markdownStyle, uri string, kind chroma.TokenType) {
		for from < to {
			p := projection.spanAt(from)
			stop := min(to, p.end)
			if stop <= from {
				break
			}
			global := p.source + from - p.local
			line := lineAt(global)
			column := global - offsets[line]
			part := string(input[from:stop])
			if value != "" && to-from == len(value) {
				part = value[:stop-from]
			}
			part = strings.TrimSuffix(part, "\n")
			if part != "" {
				end := column + len(part)
				if style&markdownKeyboard != 0 && style&markdownCode == 0 {
					part = string(text.NewDecoder().Decode([]byte(part)))
				}
				appendToken(line, markdownToken{start: column, end: end, text: part, style: style, uri: uri, syntax: kind, sourceEnd: min(column+stop-from, len(m.lines[base+line].source))})
			}
			if value != "" && len(value) >= stop-from {
				value = value[stop-from:]
			}
			from = stop
		}
	}
	emit := func(from, to int, value string, style markdownStyle, uri string) {
		emitSyntax(from, to, value, style, uri, 0)
	}
	emitCodeEdge := func(offset int, glyph string, style markdownStyle, uri string, swatch markdownColorSwatch) {
		global := projection.sourceOffset(offset)
		row := lineAt(global)
		column := global - offsets[row]
		appendToken(row, markdownToken{
			start: column, end: column + 1, text: glyph, style: style | markdownCodePadding | markdownAtomic, uri: uri, swatch: swatch,
		})
	}
	ranges := make(map[ast.Node]markdownMarkup)
	var render func(ast.Node, markdownStyle, string)
	decorate := func(offset int, value string, style markdownStyle, uri string, kind markdownDecoration) {
		global := projection.sourceOffset(offset)
		row := lineAt(global)
		column := global - offsets[row]
		appendToken(row, markdownToken{start: column, end: column, text: value, style: style, uri: uri, decoration: kind})
	}
	render = func(n ast.Node, style markdownStyle, uri string) {
		switch node := n.(type) {
		case *markdownTagNode:
			emit(node.start, node.end, "", style|markdownTag, uri)
			return
		case *wikiLinkNode:
			uri := node.uri()
			recordLink(node.span, uri)
			if node.embed {
				from := projection.sourceOffset(node.span.start)
				row := lineAt(from)
				if !imagePath(node.link.path) {
					m.lines[base+row].wikiEmbeds = append(m.lines[base+row].wikiEmbeds, node.link)
				}
				appendToken(row, markdownToken{start: from - offsets[row],
					end: projection.sourceOffset(node.span.end) - offsets[row], text: string(input[node.span.start:node.span.end]),
					style: style | markdownLink | markdownAtomic, uri: uri})
				return
			}
			emit(node.span.contentStart, node.span.contentEnd, "", style|markdownLink, uri)
			return
		case *markdownHighlightNode:
			outer := highlight
			highlight = node.color
			for child := node.FirstChild(); child != nil; child = child.NextSibling() {
				render(child, style, uri)
			}
			highlight = outer
			return
		case *keyboardNode:
			if containsKeyboard(node) {
				break
			}
			if node.FirstChild() == nil {
				return
			}
			style |= markdownKeyboard
			decorate(node.contentStart, keyboardOpenBracket, style, uri, openingDecoration)
			for child := node.FirstChild(); child != nil; child = child.NextSibling() {
				render(child, style, uri)
			}
			decorate(node.contentEnd, keyboardCloseBracket, style, uri, closingDecoration)
			return
		case *htmlSpanNode:
			// A tag is replaced by one token only when it sits on one row.
			tagToken := func(from, to int, token markdownToken) {
				global := projection.sourceOffset(from)
				row := lineAt(global)
				if last := projection.sourceOffset(to-1) + 1; lineAt(last-1) == row {
					token.start, token.end = global-offsets[row], last-offsets[row]
					token.style |= markdownAtomic
					appendToken(row, token)
				}
			}
			style |= node.style()
			switch {
			case node.style() == markdownCode:
				if literalTags == nil {
					literalTags = make(map[string]int)
				}
				literalTags[node.tag]++
				tagToken(node.start, node.contentStart, markdownToken{text: inlineCodeOpenBlock, style: style | markdownCodePadding, uri: uri})
				for child := node.FirstChild(); child != nil; child = child.NextSibling() {
					render(child, style, uri)
				}
				tagToken(node.contentEnd, node.end, markdownToken{text: inlineCodeCloseBlock, style: style | markdownCodePadding, uri: uri})
				if literalTags[node.tag]--; literalTags[node.tag] == 0 {
					delete(literalTags, node.tag)
				}
				return
			case node.tag == "q":
				decorate(node.contentStart, htmlQuoteOpen, style, uri, openingDecoration)
				for child := node.FirstChild(); child != nil; child = child.NextSibling() {
					render(child, style, uri)
				}
				decorate(node.contentEnd, htmlQuoteClose, style, uri, closingDecoration)
				return
			case node.tag == "rp":
				return
			case node.tag == "rt":
				decorate(node.contentStart, "(", style, uri, openingDecoration)
				for child := node.FirstChild(); child != nil; child = child.NextSibling() {
					render(child, style, uri)
				}
				decorate(node.contentEnd, ")", style, uri, closingDecoration)
				return
			case node.tag == "abbr":
				for child := node.FirstChild(); child != nil; child = child.NextSibling() {
					render(child, style, uri)
				}
				if node.title != "" {
					decorate(node.contentEnd, " ("+node.title+")", style&^markdownUnderline|markdownFaint, uri, closingDecoration)
				}
				return
			case node.tag == "time":
				const dateLen = len(time.DateOnly)
				from, to := node.contentStart, node.contentEnd
				zone := from + isoTimeZone(string(input[from:to]))
				emit(from, from+dateLen, "", style, uri)
				emit(from+dateLen, from+dateLen+1, "", style|markdownTimeMarker, uri)
				emit(from+dateLen+1, zone, "", style, uri)
				emit(zone, to, "", style|markdownTimeMarker, uri)
				return
			case node.tag == "a":
				if node.anchor != "" {
					decorate(node.start, m.symbols.Edge(icons.TabLeft), markdownBookmark, "", openingDecoration)
					tagToken(node.start, node.contentStart, markdownToken{text: " #" + node.anchor + " ", style: markdownBookmark})
					decorate(node.contentStart, m.symbols.Glyph(icons.BookmarkEnd, "▌"), markdownBookmark, "", closingDecoration)
				}
				if node.href == "" {
					break
				}
				uri = node.href
				recordLink(ranges[node], uri)
				style |= markdownLink
				for child := node.FirstChild(); child != nil; child = child.NextSibling() {
					render(child, style, uri)
				}
				if suffix := externalLinkSuffix(uri, m.symbols); suffix != "" {
					decorate(node.contentEnd, suffix, style, uri, closingDecoration)
				}
				return
			}
		case *mathNode:
			emit(node.start, node.end, "", style, uri)
			return
		case *extast.FootnoteReference:
			note := refs.footnotes[node.Label.Str(input)]
			i := node.Label.Index()
			from, to := projection.sourceOffset(i.Start-2), projection.sourceOffset(i.Stop+1)
			row := lineAt(from)
			note.number = node.Index
			start, end := from-offsets[row], to-offsets[row]
			destination := ""
			if m.footnoteLinks && start >= 0 && start < end && end <= len(m.lines[base+row].source) {
				origin := footnoteOrigin{lineRef: lineRef{line: base + row + 1}, start: start, end: end}
				note.origins = append(note.origins, origin)
				destination = origin.uri(base + lineAt(note.start) + 1)
			}
			token := markdownFootnoteReferenceToken(start, end, node.Index, destination)
			token.style |= style
			appendToken(row, token)
			return
		case *ast.Text:
			i := node.Value.Index()
			if style&markdownKeyboard != 0 {
				emit(i.Start, i.Stop, "", style, uri)
				return
			}
			// Preserve individual source ranges for word diffs and selections.
			prose := len(literalTags) == 0 && style&markdownLink == 0
			start := i.Start
			for j := start; j < i.Stop; {
				var replacement string
				end := j + 1
				switch {
				case input[j] == '\\' && end < i.Stop && util.IsPunct(input[end]):
					replacement, end = string(input[end:end+1]), end+1
				case input[j] == ':' && prose && end < i.Stop:
					if glyph, stop := markdownEmojiAt(projection.text, j, i.Stop); glyph != "" {
						replacement, end = glyph, stop
					}
				}
				if replacement != "" {
					emit(start, j, "", style, uri)
					from := projection.sourceOffset(j)
					row := lineAt(from)
					appendToken(row, markdownToken{start: from - offsets[row], end: from - offsets[row] + end - j,
						text: replacement, style: style | markdownAtomic, uri: uri})
					start = end
				}
				j = end
			}
			emit(start, i.Stop, "", style, uri)
			return
		case *ast.CodeSpan:
			indices := node.Value.Indices()
			if len(indices) == 0 {
				return
			}
			style |= markdownCode
			first, last := indices[0], indices[len(indices)-1]
			open := inlineCodeOpenBlock
			swatch := markdownCodeColor(node, input)
			if swatch != 0 {
				open = markdownColorDot
			}
			emitCodeEdge(first.Start-1, open, style, uri, swatch)
			if first.Start < last.Stop && input[first.Start] == ' ' && input[last.Stop-1] == ' ' && strings.Trim(string(input[first.Start:last.Stop]), " \n") != "" {
				indices = slices.Clone(indices)
				indices[0].Start++
				indices[len(indices)-1].Stop--
			}
			for _, index := range indices {
				emit(index.Start, index.Stop, "", style, uri)
			}
			emitCodeEdge(last.Stop, inlineCodeCloseBlock, style, uri, 0)
			return
		case *ast.Strong:
			style |= markdownBold
		case *ast.Emphasis:
			style |= markdownItalic
		case *markdownStrikethroughNode:
			style |= markdownStrikethrough
		case *ast.Link, *ast.Image:
			var destination text.SingleLineValue
			switch node := n.(type) {
			case *ast.Link:
				destination = node.Destination
			case *ast.Image:
				destination = node.Destination
			}
			uri = destination.Str(input)
			var suffix string
			decoration := closingDecoration
			if _, image := node.(*ast.Image); image {
				global := projection.sourceOffset(node.Pos())
				row := lineAt(global)
				column := global - offsets[row]
				decoration = localImageDecoration
				_, remote := webImageURL(uri)
				if remote {
					suffix = remoteImageMark(m.symbols, false, nil)
					decoration = remoteImageDecoration
				}
				appendToken(row, markdownToken{
					start: column, end: column + 1, text: m.symbols.Glyph(icons.MarkdownImage, "!"),
					style: style | markdownAtomic, uri: uri,
				})
			} else {
				if span, ok := ranges[node]; ok {
					recordLink(span, uri)
				}
				suffix = externalLinkSuffix(uri, m.symbols)
			}
			style |= markdownLink
			hasSuffix := suffix != "" || decoration == localImageDecoration
			if !markdownHasLabel(node, input) {
				i := destination.Index()
				if i.Start >= 0 && i.Stop <= len(input) {
					emit(i.Start, i.Stop, uri, style, uri)
					if hasSuffix {
						decorate(i.Stop, suffix, style, uri, decoration)
					}
				}
				return
			}
			for child := node.FirstChild(); child != nil; child = child.NextSibling() {
				render(child, style, uri)
			}
			if hasSuffix {
				if r, ok := ranges[node]; ok {
					decorate(r.contentEnd, suffix, style, uri, decoration)
				}
			}
			return
		case *ast.AutoLink:
			i := node.Label.Index()
			uri = node.Destination.Str(input)
			if span, ok := ranges[node]; ok {
				recordLink(span, uri)
			}
			emit(i.Start, i.Stop, node.Label.Str(input), style|markdownLink, uri)
			if suffix := externalLinkSuffix(uri, m.symbols); suffix != "" {
				decorate(i.Stop, suffix, style|markdownLink, uri, closingDecoration)
			}
			return
		case *markdownScriptNode:
			from, to := projection.sourceOffset(node.start), projection.sourceOffset(node.end-1)+1
			row := lineAt(from)
			appendToken(row, markdownToken{start: from - offsets[row], end: to - offsets[row],
				text: node.text, style: style | markdownAtomic, uri: uri})
			return
		case *obsidianComment:
			emit(node.start, node.end, "", markdownComment, "")
			return
		case *ast.RawHTML:
			if indices := node.Value.Indices(); len(indices) > 0 {
				from, to := indices[0].Start, indices[len(indices)-1].Stop
				raw := string(input[from:to])
				name, kind := markdownInlineHTMLTag(raw)
				switch name {
				case "code", "pre", "kbd", "samp", "tt", "script", "style":
					if kind == html.StartTagToken {
						if literalTags == nil {
							literalTags = make(map[string]int)
						}
						literalTags[name]++
					} else if literalTags[name] > 1 {
						literalTags[name]--
					} else {
						delete(literalTags, name)
					}
				}
				if markdownHTMLBreak(raw) {
					global := projection.sourceOffset(from)
					row := lineAt(global)
					column := global - offsets[row]
					appendToken(row, markdownBreakToken(column, column+len(raw)))
					return
				}
				for _, token := range markdownHTMLTokens(raw) {
					to := from + len(token.Value)
					htmlStyle := style | markdownHTML
					if token.Type == chroma.Comment {
						htmlStyle |= markdownComment
					}
					emitSyntax(from, to, "", htmlStyle, uri, token.Type)
					from = to
				}
			}
			return
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			render(child, style, uri)
		}
	}
	context := refs.context
	context.Set(markdownSourceRanges, ranges)
	root := markdownInlineParser.Parse(input, parser.WithContext(context))
	// Keep the tokenizer's raw-text state across inline HTML nodes.
	if segments := appendInlineHTMLSegments(nil, root); len(segments) != 0 {
		raw := projectMarkdownSegments(input, segments)
		m.indexHTMLAnchors(raw.text, func(offset int) int {
			return m.offsets[base] + projection.sourceOffset(raw.sourceOffset(offset))
		})
	}
	groupKeyboardNodes(root, input)
	groupMarkdownScripts(root, input)
	groupHTMLSpans(root, input)
	collectMarkdownMarkup(root, input, ranges)
	project := func(offset int) int {
		return m.offsets[base] + projection.sourceOffset(offset)
	}
	for _, r := range ranges {
		r.start, r.contentStart, r.contentEnd, r.end = project(r.start), project(r.contentStart), project(r.contentEnd), project(r.end)
		m.markup = append(m.markup, r)
	}
	render(root, 0, "")
	for _, seg := range segments {
		line := lineAt(seg.Start)
		from := seg.Start - offsets[line]
		to := min(seg.Stop-offsets[line], len(m.lines[base+line].source))
		to = from + len(strings.TrimRight(m.lines[base+line].source[from:to], " \t\r"))
		edits[line] = append(edits[line], markdownEdit{from, to, output[line]})
	}
}
