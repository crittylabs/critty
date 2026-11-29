package tui

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark/v2/ast"
	"golang.org/x/net/html"
)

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
		case html.CommentToken, html.DoctypeToken:
			tokens = append(tokens, chroma.Token{Type: chroma.Comment, Value: raw})
		default:
			tokens = append(tokens, chroma.Token{Value: raw})
		}
	}
	return tokens
}

func markdownTagTokens(raw string) []chroma.Token {
	iterator, err := lexers.Get("html").Tokenise(&chroma.TokeniseOptions{State: "root", EnsureLF: false}, raw)
	if err == nil {
		tokens := slices.DeleteFunc(iterator.Tokens(), func(token chroma.Token) bool { return token.Value == "" })
		rest := raw
		for i := range tokens {
			token := &tokens[i]
			var ok bool
			rest, ok = strings.CutPrefix(rest, token.Value)
			if !ok {
				return []chroma.Token{{Value: raw}}
			}
			switch token.Type {
			case chroma.NameTag, chroma.NameAttribute, chroma.LiteralString, chroma.Punctuation, chroma.Operator:
			default:
				token.Type = 0
			}
		}
		if rest == "" {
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
	case chroma.Punctuation, chroma.Operator, chroma.Comment:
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

func markdownHTMLReferences(node ast.Node, source, tag, attr string, add func(int, int, string)) {
	var start, end int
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
