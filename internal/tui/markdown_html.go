package tui

import (
	"image/color"
	"io"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/text"
	"golang.org/x/net/html"
)

func appendInlineHTMLSegments(segments []text.Segment, node ast.Node) []text.Segment {
	if raw, ok := node.(*ast.RawHTML); ok {
		if indices := raw.Value.Indices(); len(indices) != 0 {
			segments = append(segments, text.Segment{Start: indices[0].Start, Stop: indices[len(indices)-1].Stop})
		}
		return segments
	}
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		segments = appendInlineHTMLSegments(segments, child)
	}
	return segments
}

func indexMarkdownAnchor(anchors *map[string]int, key string, line int) {
	if key == "" {
		return
	}
	if *anchors == nil {
		*anchors = make(map[string]int)
	}
	if previous := (*anchors)[key]; previous == 0 || line < previous {
		(*anchors)[key] = line
	}
}

type markdownBookmarkSpan struct {
	row, start, end int
	label           string
}

func (m *markdownSource) indexHTMLAnchors(source string, sourceOffset func(int) int) {
	z := html.NewTokenizer(strings.NewReader(source))
	lineAt := func(offset int) int {
		return sort.Search(len(m.offsets), func(i int) bool { return m.offsets[i] > offset }) - 1
	}
	var anchor markdownBookmarkSpan
	offset := 0
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return
		}
		start := offset
		offset += len(z.Raw())
		if anchor.label != "" {
			switch kind {
			case html.EndTagToken:
				tag, _ := z.TagName()
				closeStart, closeEnd := sourceOffset(start), sourceOffset(offset-1)+1
				if string(tag) == "a" && anchor.end <= closeStart && lineAt(closeEnd-1) == anchor.row &&
					strings.TrimSpace(m.source[anchor.end:closeStart]) == "" {
					rowStart := m.offsets[anchor.row]
					m.htmlBookmarks = append(m.htmlBookmarks, markdownBookmarkSpan{
						row: anchor.row, start: anchor.start - rowStart,
						end: closeEnd - rowStart, label: anchor.label,
					})
				}
			case html.TextToken:
				if strings.TrimSpace(string(z.Raw())) == "" {
					continue
				}
			}
			anchor.label = ""
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag, more := z.TagName()
		isLink := string(tag) == "a"
		row := lineAt(sourceOffset(start))
		var id, name string
		var hasHref bool
		for more {
			key, value, next := z.TagAttr()
			more = next
			switch {
			case string(key) == "id":
				id = string(value)
				indexMarkdownAnchor(&m.anchors, id, row+1)
			case isLink && string(key) == "name":
				name = string(value)
				indexMarkdownAnchor(&m.namedAnchors, name, row+1)
			case isLink && string(key) == "href":
				hasHref = true
			}
		}
		if kind == html.StartTagToken && isLink && !hasHref {
			if id == "" {
				id = name
			}
			anchor = markdownBookmarkSpan{row: row, start: sourceOffset(start), end: sourceOffset(offset-1) + 1, label: id}
		}
	}
}

func markdownInlineHTMLTag(source string) (string, html.TokenType) {
	tokenizer := html.NewTokenizer(strings.NewReader(source))
	kind := tokenizer.Next()
	if kind != html.StartTagToken && kind != html.EndTagToken {
		return "", html.ErrorToken
	}
	tag := tokenizer.Token().Data
	if tokenizer.Next() != html.ErrorToken || tokenizer.Err() != io.EOF {
		return "", html.ErrorToken
	}
	return tag, kind
}

func markdownHTMLBreak(source string) bool {
	if len(source) < len("<br>") || !strings.EqualFold(source[:3], "<br") || strings.ContainsAny(source, "\r\n") {
		return false
	}
	switch source[3:] {
	case ">", "/>", " />":
		return true
	}
	t := html.NewTokenizer(strings.NewReader(source))
	if kind := t.Next(); kind != html.StartTagToken && kind != html.SelfClosingTagToken {
		return false
	}
	name, _ := t.TagName()
	return string(name) == "br" && len(t.Raw()) == len(source)
}

func markdownBreakToken(start, end int) markdownToken {
	return markdownToken{start: start, end: end, text: "\n", style: markdownHTML | markdownAtomic, syntax: chroma.NameTag}
}

// HTML token boundaries keep the lexer out of prose and raw-text elements
// such as scripts.  Keep the original bytes, including quotes and entities.
func markdownHTMLTokens(source string) []chroma.Token {
	tokenizer := html.NewTokenizer(strings.NewReader(source))
	var tokens []chroma.Token
	for offset := 0; offset < len(source); {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			return append(tokens, chroma.Token{Value: source[offset:]})
		}
		end := offset + len(tokenizer.Raw())
		raw := source[offset:end]
		offset = end
		switch kind {
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			tokens = append(tokens, markdownTagTokens(raw)...)
		case html.CommentToken:
			tokens = append(tokens, chroma.Token{Type: chroma.Comment, Value: raw})
		case html.DoctypeToken:
			tokens = append(tokens, chroma.Token{Type: chroma.CommentPreproc, Value: raw})
		default:
			tokens = append(tokens, chroma.Token{Value: raw})
		}
	}
	return tokens
}

func markdownTagTokens(raw string) []chroma.Token {
	iterator, err := lexers.Get("html").Tokenise(raw, chroma.WithEnsureLF(false))
	if err == nil {
		var tokens []chroma.Token
		rest := raw
		complete := scanTokens(iterator, func(token chroma.Token) bool {
			if token.Value == "" {
				return true
			}
			var ok bool
			rest, ok = strings.CutPrefix(rest, token.Value)
			if !ok {
				return false
			}
			switch token.Type {
			case chroma.NameTag, chroma.NameAttribute, chroma.LiteralString, chroma.Punctuation, chroma.Operator:
			default:
				token.Type = 0
			}
			tokens = append(tokens, token)
			return true
		})
		if complete && rest == "" {
			return tokens
		}
	}
	return []chroma.Token{{Value: raw}}
}

func markdownHTMLStyle(style lipgloss.Style, kind chroma.TokenType) lipgloss.Style {
	ld := lipgloss.LightDark(terminalIsDark)
	var foreground color.Color
	switch kind {
	case chroma.NameTag:
		foreground = ld(lipgloss.Color("#5C476D"), lipgloss.Color("#B7A6CB"))
	case chroma.NameAttribute:
		foreground = ld(lipgloss.Color("#405D70"), lipgloss.Color("#91ADBD"))
	case chroma.LiteralString:
		foreground = ld(lipgloss.Color("#495D37"), lipgloss.Color("#A9B894"))
	case chroma.Punctuation, chroma.Operator, chroma.Comment, chroma.CommentPreproc:
		foreground = ld(lipgloss.Color("#565A62"), lipgloss.Color("#99A4B0"))
	default:
		return style
	}
	return style.Foreground(tintedBackground(foreground, 85))
}

// A candidate still needs tokenization: comments, attributes, and raw-text
// elements can contain text that looks like a tag.
func containsHTMLTagPrefix(source, name string) bool {
	for {
		_, rest, ok := strings.Cut(source, "<")
		if !ok || len(rest) < len(name) {
			return false
		}
		if strings.EqualFold(rest[:len(name)], name) {
			return true
		}
		source = rest
	}
}

func markdownHTMLRange(node ast.Node) (start, end int) {
	switch n := node.(type) {
	case *ast.RawHTML:
		indices := n.Value.Indices()
		if len(indices) == 0 {
			return
		}
		start, end = indices[0].Start, indices[len(indices)-1].Stop
	case *ast.HTMLBlock:
		segments := n.Value.Segments()
		if len(segments) == 0 {
			return
		}
		start, end = segments[0].Start, segments[len(segments)-1].Stop
	default:
		return
	}
	return
}

func markdownHTMLReferences(node ast.Node, source, tag, attr string, add func(int, int, string)) {
	start, end := markdownHTMLRange(node)
	if start < 0 || end < start || end > len(source) {
		return
	}
	raw := source[start:end]
	if !containsHTMLTagPrefix(raw, tag) {
		return
	}
	z := html.NewTokenizer(strings.NewReader(raw))
	for offset := start; ; {
		kind := z.Next()
		if kind == html.ErrorToken {
			return
		}
		stop := offset + len(z.Raw())
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken && tag == "img" {
			if name, hasAttr := z.TagName(); string(name) == tag {
				for hasAttr {
					var key, value []byte
					key, value, hasAttr = z.TagAttr()
					if string(key) == attr {
						add(offset, stop, string(value))
						break
					}
				}
			}
		}
		offset = stop
	}
}
