package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownObsidianTags(t *testing.T) {
	t.Parallel()
	lines := []string{
		"# Heading with #here",
		"See #todo, (#work/next), #café, and #📚.",
		"Ignore #123, word#part, \\#literal, `#code`, [#label](https://example.org/#fragment) and https://example.org/#bare.",
		"_#italics_ and **#bold**",
	}
	source := parseMarkdownSource(lines, nil)
	for i, want := range [][]string{{"#here"}, {"#todo", "#work/next", "#café", "#📚"}, nil, {"#italics", "#bold"}} {
		line := &source.lines[i]
		var tags []string
		for _, token := range line.tokens {
			if token.style&markdownTag != 0 {
				tags = append(tags, token.text)
			}
		}
		if !slices.Equal(tags, want) {
			t.Fatalf("line %d tags = %q, want %q", i+1, tags, want)
		}
		raw := line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)
		if ansi.Strip(raw) != lines[i] {
			t.Fatalf("line %d source view = %q", i+1, ansi.Strip(raw))
		}
	}
	rendered := source.lines[3].render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
	if !strings.Contains(ansi.Strip(rendered), "#italics and #bold") {
		t.Fatalf("emphasis did not render around tags: %q", ansi.Strip(rendered))
	}
}
