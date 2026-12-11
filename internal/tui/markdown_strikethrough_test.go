package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestMarkdownStrikethrough(t *testing.T) {
	input := "Keep ~~**old**~~ and ~draft~. Mismatch ~~x~ and ~~~keep~~~."
	want := "Keep old and draft. Mismatch ~~x~ and ~~~keep~~~."
	source := parseMarkdownSource([]string{input}, nil)
	line := &source.lines[0]
	for _, got := range []string{
		line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil),
		highlightInlineReferences(input, mdLinkStyle, mdCodeStyle, icons.Plain, nil),
	} {
		runes, styles := renderedCells(got)
		if string(runes) != want {
			t.Fatalf("formatted = %q, want %q", runes, want)
		}
		for i, style := range styles {
			struck := i >= 5 && i < 8 || i >= 13 && i < 18
			if (style.Attrs&uv.AttrStrikethrough != 0) != struck {
				t.Fatalf("unexpected strikethrough at %d in %q", i, got)
			}
		}
		if styles[5].Attrs&uv.AttrBold == 0 {
			t.Fatalf("bold inside strikethrough disappeared: %q", got)
		}
	}
	if raw := ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)); raw != input {
		t.Fatalf("source view = %q", raw)
	}
}

func TestStrikethroughSkipsCodeAndBlankLines(t *testing.T) {
	source := parseMarkdownSource(strings.Split("`~~code~~` and \\~literal~\n\n~~first\n\nlast~~", "\n"), nil)
	for i, line := range source.lines {
		for _, token := range line.tokens {
			if token.style&markdownStrikethrough != 0 {
				t.Fatalf("line %d gained a strikethrough", i+1)
			}
		}
	}
}
