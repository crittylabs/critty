package tui

import (
	"slices"

	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func (line *markdownLine) markBookmark(start, end int, label string, symbols icons.Set) {
	literal := line.literal
	line.replaceTokenRange(start, end, " "+label+" ", markdownBookmark, 0)
	line.literal = literal
	for i, token := range line.tokens {
		if token.start != start || token.end != end || token.style&markdownBookmark == 0 {
			continue
		}
		line.tokens = slices.Replace(line.tokens, i, i+1,
			markdownToken{start: start, end: start, text: symbols.Edge(icons.TabLeft), style: markdownBookmark, decoration: openingDecoration},
			token,
			markdownToken{start: end, end: end, text: symbols.Glyph(icons.BookmarkEnd, "▌"), style: markdownBookmark, decoration: closingDecoration},
		)
		return
	}
}

func markdownBookmarkStyle(decoration markdownDecoration) lipgloss.Style {
	pick := lipgloss.LightDark(terminalIsDark)
	fill := pick(lipgloss.Color("#EEF1F4"), lipgloss.Color("#303640"))
	style := lipgloss.NewStyle()
	if decoration != noDecoration {
		return style.Foreground(fill)
	}
	ink := pick(lipgloss.Color("#5F6873"), lipgloss.Color("#A5ADB8"))
	return style.Foreground(ink).Background(fill)
}
