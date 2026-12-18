package tui

import (
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/util"

	"github.com/crittylabs/critty/v4/internal/icons"
)

const (
	inlineCodeOpenBlock  = "▍"
	inlineCodeCloseBlock = "▋"
)

func focusedInlineCodeBackground() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#EFEFEF"), lipgloss.Color("#2B2B2B"))
}

// Both edges use the foreground for the part that touches the code.
func isInlineCodeEdge(text string, style uv.Style) bool {
	if style.Fg == nil {
		return false
	}
	if style.Attrs&uv.AttrReverse != 0 {
		return strings.HasPrefix(text, inlineCodeOpenBlock)
	}
	return strings.HasPrefix(text, inlineCodeCloseBlock)
}

func inlineCodeEdgeStyle(style lipgloss.Style, opening bool) lipgloss.Style {
	// Reverse the opening block to color the right 5/8 with the code background.
	// Keep bold foreground brightening from changing the fill on either edge.
	return style.Foreground(style.GetBackground()).UnsetBackground().Bold(false).Reverse(opening)
}

// Formatted prose hides backslash escapes. Keep entity spellings available in
// review text, where literal examples and their source offsets matter.
func markdownPunctuation(raw string) string {
	i := strings.IndexByte(raw, '\\')
	if i < 0 {
		return raw
	}
	var b strings.Builder
	b.WriteString(raw[:i])
	for ; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) && util.IsPunct(raw[i+1]) {
			i++
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

func highlightInlineReferences(line string, linkStyle, codeStyle lipgloss.Style, symbols icons.Set, references func(text string, offset int, inCode bool) string) string {
	if strings.TrimSpace(line) == "" {
		return line
	}
	// Keep list markers and other block syntax in this inline-only input.
	const prefix = "x "
	// Markdown discards trailing spaces, but diff fragments must join without
	// changing the source text between highlighted words.
	content := strings.TrimRight(line, " \t")
	suffix := line[len(content):]
	source := []byte(prefix + content)
	root := inlineHighlightParser.Parse(source)
	groupKeyboardNodes(root, source)
	groupMarkdownScripts(root, source)
	groupHTMLSpans(root, source)
	var render func(ast.Node, lipgloss.Style) string
	linkDepth := 0
	keyboardDepth := 0
	decorate := func(text string, offset int, inCode bool) string {
		if references != nil && linkDepth == 0 {
			return references(text, offset-len(prefix), inCode)
		}
		return text
	}
	children := func(n ast.Node, style lipgloss.Style) string {
		var b strings.Builder
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			b.WriteString(render(child, style))
		}
		return b.String()
	}
	render = func(n ast.Node, style lipgloss.Style) string {
		if keyboardDepth > 0 {
			style = keyboardStyle().Inherit(style)
		}
		switch n := n.(type) {
		case *keyboardNode:
			if containsKeyboard(n) {
				return children(n, style)
			}
			if n.FirstChild() == nil {
				return ""
			}
			keyStyle := keyboardStyle().Inherit(style)
			keyboardDepth++
			label := children(n, keyStyle)
			keyboardDepth--
			bracketStyle := keyStyle.Foreground(keyboardBracketColor())
			return bracketStyle.Render(keyboardOpenBracket) + label + bracketStyle.Render(keyboardCloseBracket)
		case *htmlSpanNode:
			switch n.style() {
			case markdownItalic:
				style = mdItalicStyle.Inherit(style)
			case markdownBold:
				style = mdBoldStyle.Inherit(style)
			case markdownBold | markdownShaded:
				style = mdBoldStyle.Inherit(style).Background(markdownShade())
			case markdownUnderline:
				style = style.Underline(true)
			case markdownStrikethrough:
				style = style.Strikethrough(true)
			case markdownMarked:
				style = style.Foreground(markdownMarkColor())
			case markdownCode:
				code := codeStyle.Inherit(style)
				return inlineCodeEdgeStyle(code, true).Render(inlineCodeOpenBlock) + children(n, code) +
					inlineCodeEdgeStyle(code, false).Render(inlineCodeCloseBlock)
			case markdownFaint:
				style = style.Foreground(subtle)
			}
			switch n.tag {
			case "rp":
				return ""
			case "rt":
				return style.Render("(") + children(n, style) + style.Render(")")
			case "abbr":
				label := children(n, style)
				if n.title != "" {
					label += style.Underline(false).Foreground(subtle).Render(" (" + n.title + ")")
				}
				return label
			case "time":
				const dateLen = len(time.DateOnly)
				value := string(source[n.contentStart:n.contentEnd])
				zone := isoTimeZone(value)
				digits, marker := style.Foreground(textColors.cyan), style.Foreground(measurementAccentStyle.GetForeground())
				return digits.Render(value[:dateLen]) + marker.Render(value[dateLen:dateLen+1]) +
					digits.Render(value[dateLen+1:zone]) + marker.Render(value[zone:])
			case "q":
				return style.Render(htmlQuoteOpen) + children(n, style) + style.Render(htmlQuoteClose)
			case "a":
				var bookmark string
				if n.anchor != "" {
					bookmark = markdownBookmarkStyle(noDecoration).Render(" #" + n.anchor + " ")
				}
				if n.href == "" {
					return bookmark + children(n, style)
				}
				linkDepth++
				label := children(n, linkStyle.Inherit(style))
				linkDepth--
				return bookmark + linkedText(n.href, label+linkStyle.Inherit(style).Render(externalLinkSuffix(n.href, symbols)))
			}
			return children(n, style)
		case *markdownScriptNode:
			return style.Render(n.text)
		case *mathNode:
			return style.Render(string(source[n.start:n.end]))
		case *ast.Text:
			text := markdownPunctuation(n.Value.Str(source))
			if keyboardDepth > 0 {
				text = n.Value.Value(source)
			}
			if n.SoftLineBreak() || n.HardLineBreak() {
				text += "\n"
			}
			return style.Render(decorate(text, n.Value.Index().Start, false))
		case *ast.CodeSpan:
			code := codeStyle.Inherit(style)
			open := inlineCodeEdgeStyle(code, true).Render(inlineCodeOpenBlock)
			if color := markdownCodeColor(n, source); color != 0 {
				open = code.UnsetBackground().Foreground(color.color()).Bold(false).Strikethrough(false).Render(markdownColorDot)
			}
			return open +
				code.Render(decorate(n.Value.Value(source), len(prefix), true)) +
				inlineCodeEdgeStyle(code, false).Render(inlineCodeCloseBlock)
		case *ast.Strong:
			return children(n, mdBoldStyle.Inherit(style))
		case *ast.Emphasis:
			return children(n, mdItalicStyle.Inherit(style))
		case *markdownStrikethroughNode:
			return children(n, style.Strikethrough(true))
		case *ast.Link:
			linkDepth++
			label := children(n, linkStyle.Inherit(style))
			linkDepth--
			if !markdownHasLabel(n, source) {
				label = linkStyle.Inherit(style).Render(n.Destination.Str(source))
			}
			uri := n.Destination.Str(source)
			return linkedText(uri, label+linkStyle.Inherit(style).Render(externalLinkSuffix(uri, symbols)))
		case *ast.AutoLink:
			uri := n.Destination.Str(source)
			return linkedText(uri, linkStyle.Inherit(style).Render(n.Label.Str(source)+externalLinkSuffix(uri, symbols)))
		case *ast.Image:
			// Previewable images get lightbox links from the image renderer.
			uri := n.Destination.Str(source)
			marker := symbols.Glyph(icons.MarkdownImage, "!")
			imageStyle := linkStyle.Inherit(style)
			var suffix string
			if _, remote := webImageURL(uri); remote {
				suffix = imageStyle.Render(remoteImageMark(symbols, false, nil))
			}
			if !markdownHasLabel(n, source) {
				return linkedText(uri, marker+imageStyle.Render(uri)+suffix)
			}
			return linkedText(uri, marker+children(n, imageStyle)+suffix)
		case *ast.RawHTML:
			raw := n.Value.Str(source)
			if markdownHTMLBreak(raw) {
				return "\n"
			}
			var b strings.Builder
			for _, token := range markdownHTMLTokens(raw) {
				b.WriteString(markdownHTMLStyle(style, token.Type).Render(token.Value))
			}
			return b.String()
		}
		return children(n, style)
	}
	return strings.TrimPrefix(render(root, lipgloss.NewStyle()), prefix) + suffix
}

func externalLinkSuffix(uri string, symbols icons.Set) string {
	if _, ok := webImageURL(uri); ok {
		return " " + symbols.Glyph(icons.LinkExternal, "↗")
	}
	return ""
}

func markdownHasLabel(n ast.Node, source []byte) bool {
	switch n := n.(type) {
	case *mathNode:
		return strings.TrimSpace(n.formula) != ""
	case *ast.Text:
		return strings.TrimSpace(n.Value.Str(source)) != ""
	case *ast.CodeSpan:
		return strings.TrimSpace(n.Value.Str(source)) != ""
	case *ast.RawHTML:
		return strings.TrimSpace(n.Value.Str(source)) != ""
	}
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if markdownHasLabel(child, source) {
			return true
		}
	}
	return false
}
