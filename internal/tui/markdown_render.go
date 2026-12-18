package tui

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

type markdownRender struct {
	text, plain string
	width       int
	dark, set   bool
	source      bool
	palette     uint64
	foreground  string
	with        markdownInlineKey
}

func (line *markdownLine) cacheSlot(key markdownInlineKey) *markdownRender {
	if key.n == 0 {
		return &line.plainRender
	}
	return &line.inlineRender
}

// markdownInlineKey identifies a word-diff segment slice by its backing
// array, which diff information keeps stable while a tab is displayed.
type markdownInlineKey struct {
	first *gitpkg.InlineSegment
	n     int
}

func inlineKey(inline []gitpkg.InlineSegment) markdownInlineKey {
	if len(inline) == 0 {
		return markdownInlineKey{}
	}
	return markdownInlineKey{&inline[0], len(inline)}
}

func markdownTokenStyle(token markdownToken, quoted bool, foreground color.Color) lipgloss.Style {
	if token.yamlState != "" {
		state := yamlStateStyle(token.yamlState)
		if token.decoration != noDecoration {
			return lipgloss.NewStyle().Foreground(state.GetBackground())
		}
		return state
	}
	style := lipgloss.NewStyle()
	if foreground != nil && token.syntax == 0 {
		style = style.Foreground(foreground)
	}
	if token.style&markdownTimestamp != 0 {
		style = style.Foreground(textColors.cyan)
	}
	if token.style&markdownTimeMarker != 0 {
		style = style.Foreground(measurementAccentStyle.GetForeground())
	}
	if quoted && token.style&markdownQuoteBar == 0 {
		style = style.Italic(true)
	}
	if token.style&markdownQuoteBar != 0 {
		style = mdBlockquoteBar.Inherit(style)
	}
	if token.style&markdownCalloutTitle != 0 {
		style = style.Background(calloutTitleBackground(token.callout)).Bold(true)
	}
	if token.syntax != 0 && token.style&markdownHTML == 0 {
		entry := codeHighlightStyle().Get(token.syntax)
		if entry.Colour.IsSet() {
			style = style.Foreground(lipgloss.Color(entry.Colour.String()))
		}
		style = style.Bold(entry.Bold == chroma.Yes).Italic(entry.Italic == chroma.Yes).Underline(entry.Underline == chroma.Yes)
	}
	if token.style&markdownDelimiter != 0 {
		style = mdHrStyle.Inherit(style)
	}
	if token.style&markdownFenceLanguage != 0 {
		style = mdFenceLanguageStyle.Inherit(style)
	}
	if token.style&markdownFenceAttribute != 0 {
		style = mdFenceAttributeStyle.Inherit(style)
	}
	if token.style&markdownBold != 0 {
		style = markdownEmphasis(mdBoldStyle, foreground).Inherit(style)
	}
	if token.style&markdownItalic != 0 {
		style = markdownEmphasis(mdItalicStyle, foreground).Inherit(style)
	}
	if token.style&markdownStrikethrough != 0 {
		style = style.Strikethrough(true)
	}
	if token.style&markdownUnderline != 0 {
		style = style.Underline(true)
	}
	if token.style&markdownFaint != 0 {
		style = style.Foreground(subtle)
	}
	if token.style&markdownShaded != 0 {
		style = style.Background(markdownShade())
	}
	if token.style&markdownMarked != 0 {
		style = style.Foreground(markdownMarkColor())
	}
	if token.callout != 0 {
		style = style.Foreground(calloutColor(token.callout))
	}
	if token.style&markdownLink != 0 {
		if token.style&markdownDelimiter != 0 {
			style = style.Underline(true)
		} else {
			style = mdLinkStyle.Inherit(style)
		}
	}
	if token.style&markdownCode != 0 {
		style = mdCodeStyle.Inherit(style)
	}
	if token.style&markdownKeyboard != 0 {
		style = keyboardStyle().Inherit(style)
		if token.decoration != noDecoration && (token.text == keyboardOpenBracket || token.text == keyboardCloseBracket) {
			style = style.Foreground(keyboardBracketColor())
		}
	}
	if token.style&markdownHTML != 0 {
		style = markdownHTMLStyle(style, token.syntax)
	}
	if token.style&markdownComment != 0 {
		return mdHrStyle.Inherit(style)
	}
	if token.style&markdownBookmark != 0 {
		return markdownBookmarkStyle(token.decoration)
	}
	if token.style&markdownTag != 0 {
		pick := lipgloss.LightDark(terminalIsDark)
		style = style.
			Foreground(pick(lipgloss.Color("#4D5D78"), lipgloss.Color("#B5C2DB"))).
			Background(pick(lipgloss.Color("#E9EEF6"), lipgloss.Color("#293448")))
	}
	if token.style&markdownFoldToggle != 0 {
		style = style.Foreground(disclosureStyle.GetForeground())
	}
	if token.style&markdownListMarker != 0 {
		style = mdListMarkerStyle.Inherit(style)
		if token.text == "·" {
			style = style.Foreground(mdCheckboxOpen.GetForeground())
		}
	}
	return style
}

func markdownEmphasis(style lipgloss.Style, foreground color.Color) lipgloss.Style {
	if foreground != nil {
		return style.UnsetForeground()
	}
	return style
}

func (line *markdownLine) render(inline []gitpkg.InlineSegment, base, changed lipgloss.Style, links []linkSpan) string {
	if line.thematicBreak {
		prefix := line.rulePrefix()
		width := max(1, line.previewWidth-ansi.StringWidth(prefix))
		style := mdHrStyle
		if len(inline) > 0 {
			background := base.GetBackground()
			for _, segment := range inline {
				if segment.Changed {
					background = changed.GetBackground()
					break
				}
			}
			style = style.Background(background)
		}
		return prefix + style.Render(strings.Repeat("─", width))
	}
	if line.previewTokens != nil {
		return line.renderPreview(inline, base, changed, links)
	}
	return line.renderTokens(inline, base, changed, links, false)
}

// rulePrefix renders the list and quote markers before a thematic break.
func (line *markdownLine) rulePrefix() string {
	prefix := markdownLine{literal: true, source: line.source}
	for _, token := range line.tokens {
		switch {
		case token.end <= line.ruleStart:
			prefix.tokens = append(prefix.tokens, token)
		case token.start < line.ruleStart && len(token.text) == token.end-token.start:
			token.text, token.end = token.text[:line.ruleStart-token.start], line.ruleStart
			prefix.tokens = append(prefix.tokens, token)
		}
	}
	return prefix.renderTokens(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil, false)
}

func (line *markdownLine) renderTokens(inline []gitpkg.InlineSegment, base, changed lipgloss.Style, links []linkSpan, source bool) string {
	return line.renderTokensWithEmbeds(inline, base, changed, links, source, nil)
}

func (line *markdownLine) renderTokensWithEmbeds(inline []gitpkg.InlineSegment, base, changed lipgloss.Style, links []linkSpan, source bool, embeds map[string]string) string {
	key := inlineKey(inline)
	headingStyle := markdownHeadingStyle(line.headingLevel)
	foreground := base.GetForeground()
	if line.markdownSuggestion || line.headingLevel > 0 {
		foreground = nil
	}
	foregroundKey := fgToAnsi(foreground)
	cacheable := len(links) == 0 && line.previewTokens == nil && len(embeds) == 0
	slot := line.cacheSlot(key)
	if cacheable && slot.set && slot.source == source && slot.dark == terminalIsDark && slot.palette == markdownPaletteRevision && slot.foreground == foregroundKey && slot.with == key {
		return slot.text
	}
	tokens := line.displayTokens()
	if source {
		tokens = line.sourceTokens()
	}
	var b strings.Builder
	segmentIndex, segmentStart := 0, 0
	diff := len(inline) > 0
	for _, token := range linkedMarkdownTokens(tokens, links) {
		if text, ok := embeds[token.uri]; ok {
			b.WriteString(text)
			continue
		}
		if token.text == "" {
			continue
		}
		if token.style&markdownRendered != 0 {
			b.WriteString(token.text)
			continue
		}
		style := markdownTokenStyle(token, line.quoted && !line.calloutBody && !line.codeBlock, foreground)
		if !source {
			if token.style&markdownTaskStatus != 0 {
				glyphStyle := mdCheckboxOpen
				if line.taskStatus == icons.Checked {
					glyphStyle = mdCheckboxDone
				}
				style = glyphStyle.Inherit(style).Italic(false)
			} else if (line.taskStatus == icons.Checked || line.taskStatus == icons.CheckboxCancelled) && token.start >= line.wrapStart {
				style = mdCheckboxDoneText.Inherit(style)
			}
		}
		if !source && line.headingLevel > 0 && token.style&(markdownBookmark|markdownComment|markdownTag) == 0 {
			ink := headingStyle.GetForeground()
			switch {
			case token.style&markdownKeyboard != 0:
				ink = style.GetForeground()
			case token.style&markdownHeadingMarker != 0:
				ink = headingMarkerColor(line.headingLevel)
			}
			style = style.Foreground(ink).Bold(style.GetBold() || headingStyle.GetBold())
		}
		if token.highlight != highlightNone {
			fill := token.highlight.background(terminalIsDark)
			ink := style.GetForeground()
			if _, unset := ink.(lipgloss.NoColor); ink == nil || unset {
				ink = lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#202124"), lipgloss.Color("#F1F3F5"))
			}
			style = style.Foreground(readableDiffForeground(ink, fill)).Background(fill)
		}
		uri := token.uri
		write := func(value string, isChanged bool) {
			background := base
			if isChanged {
				background = changed
			}
			tokenStyle := style
			edge := !source && token.style&markdownCodePadding != 0 && token.swatch == 0
			if edge {
				if isChanged {
					tokenStyle = tokenStyle.Background(background.GetBackground())
				}
				tokenStyle = inlineCodeEdgeStyle(tokenStyle, value == inlineCodeOpenBlock)
			} else if diff || isChanged {
				bg := tokenStyle.GetBackground()
				if isChanged || token.highlight == highlightNone && (source || token.style&(markdownCode|markdownKeyboard|markdownBookmark|markdownTag) == 0 && token.yamlState == "") {
					bg = background.GetBackground()
				}
				tokenStyle = tokenStyle.Background(bg)
				if fg := tokenStyle.GetForeground(); fg != nil {
					tokenStyle = tokenStyle.Foreground(readableDiffForeground(fg, bg))
				}
			}
			if token.swatch != 0 {
				tokenStyle = codeColorStyle(tokenStyle, token.swatch, token.style&markdownColorBadge != 0 && token.decoration == noDecoration)
			}
			value = tokenStyle.Render(displaySourceText(value))
			if diff || isChanged {
				value = inlineBackground(background, value)
			}
			b.WriteString(linkedText(uri, value))
		}
		if !source && token.style&markdownLink != 0 && line.linkChanged(token) {
			write(token.text, true)
			continue
		}
		if len(inline) == 0 || token.decoration != noDecoration {
			write(token.text, false)
			continue
		}
		if token.style&markdownAtomic != 0 {
			isChanged := false
			offset := 0
			for _, segment := range inline {
				end := offset + len(segment.Content)
				if segment.Changed && offset < token.end && end > token.start {
					isChanged = true
					break
				}
				offset = end
			}
			write(token.text, isChanged)
			continue
		}
		for segmentIndex < len(inline) && segmentStart+len(inline[segmentIndex].Content) <= token.start {
			segmentStart += len(inline[segmentIndex].Content)
			segmentIndex++
		}
		offset := segmentStart
		for i := segmentIndex; i < len(inline) && offset < token.end; i++ {
			segment := inline[i]
			end := offset + len(segment.Content)
			from, to := max(offset, token.start), min(end, token.end)
			if from < to {
				value := token.text
				if len(value) == token.end-token.start {
					value = value[from-token.start : to-token.start]
				}
				write(value, segment.Changed)
			}
			offset = end
		}
	}
	result := b.String()
	if source && line.headingLevel > 0 {
		result = headingStyle.Render(result)
	}
	if cacheable {
		*slot = markdownRender{text: result, plain: ansi.Strip(result), width: ansi.StringWidth(result), dark: terminalIsDark, palette: markdownPaletteRevision, foreground: foregroundKey, set: true, with: key, source: source}
	}
	return result
}

// Split unchanged source tokens at link boundaries before applying styles.
// Parser replacements (entities and escapes) retain their source range.
func linkedMarkdownTokens(tokens []markdownToken, links []linkSpan) []markdownToken {
	if len(links) == 0 {
		return tokens
	}
	var result []markdownToken
	for _, token := range tokens {
		if token.decoration != noDecoration {
			result = append(result, token)
			continue
		}
		cuts := []int{token.start, token.end}
		if len(token.text) == token.end-token.start {
			for _, link := range links {
				for _, boundary := range []int{link.start, link.end} {
					if boundary > token.start && boundary < token.end {
						cuts = append(cuts, boundary)
					}
				}
			}
		}
		slices.Sort(cuts)
		cuts = slices.Compact(cuts)
		for i := 1; i < len(cuts); i++ {
			part := token
			part.start, part.end = cuts[i-1], cuts[i]
			if len(token.text) == token.end-token.start {
				part.text = token.text[part.start-token.start : part.end-token.start]
			}
			for _, link := range links {
				if part.start >= link.start && part.end <= link.end {
					// Keep explicit Markdown destinations; image previews still
					// replace their outer link as before.
					if part.uri == "" || strings.HasPrefix(link.uri, "critty://image?") {
						part.uri = link.uri
						part.style |= markdownLink
					}
				}
			}
			result = append(result, part)
		}
	}
	return result
}
