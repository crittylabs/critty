package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestMarkdownTaskStatusRendering(t *testing.T) {
	lines := []string{
		"- [/] **In progress**",
		"  - [i] Information",
		"  - [I] Idea",
		"> - [-] Cancelled",
		"",
		"- [z] Unmapped",
		"- [i](https://example.org)",
		"- A task-shaped marker [/] in text",
		"",
		"```md",
		"- [/] Code",
		"```",
		"",
		"- [i] This marker takes precedence over the reference",
		"",
		"[i]: https://example.org",
	}
	for _, tc := range []struct {
		name string
		font icons.Set
		want string
	}{
		{"plain", icons.Plain, "◩ In progress"},
		{"nerd", icons.Nerd, "\U000f0856  In progress"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := parseMarkdownWithSyntax(lines, nil, nil, tc.font)
			style := lipgloss.NewStyle()
			for i := range lines {
				line := &source.lines[i]
				raw := line.renderTokens(nil, style, style, nil, true)
				if ansi.Strip(raw) != lines[i] {
					t.Fatalf("line %d source view = %q, want %q", i+1, ansi.Strip(raw), lines[i])
				}
			}
			render := func(i int) string {
				return ansi.Strip(source.lines[i].render(nil, style, style, nil))
			}
			if got := render(0); got != tc.want {
				t.Fatalf("status row = %q, want %q", got, tc.want)
			}
			info := tc.font.Glyph(icons.Info, "ⓘ")
			idea := tc.font.Glyph(icons.Lightbulb, "✦")
			cancelled := tc.font.Glyph(icons.CheckboxCancelled, "⊟")
			for i, want := range map[int]string{1: "  " + info + " Information", 2: "  " + idea + " Idea", 3: cancelled + " Cancelled", 5: "[z] Unmapped", 6: "i", 7: "[/] in text", 10: "[/] Code", 13: info + " This marker"} {
				if got := render(i); !strings.Contains(got, want) {
					t.Fatalf("line %d = %q, missing %q", i+1, got, want)
				}
			}
			cancelledRow := source.lines[3].render(nil, style, style, nil)
			if sourceWordStyle(t, cancelledRow, "Cancelled").Attrs&uv.AttrStrikethrough == 0 {
				t.Fatal("cancelled task label has no strikethrough")
			}
			first := &source.lines[0]
			if got := first.wrapIndent; got != ansi.StringWidth(tc.font.Glyph(icons.CheckboxProgress, "◩")+" ") {
				t.Fatalf("continuation starts in column %d", got)
			}
			end := first.sourceOffset(len(tc.font.Glyph(icons.CheckboxProgress, "◩")), true)
			if got := first.source[:end]; got != "- [/]" {
				t.Fatalf("copying the mark selected %q", got)
			}
		})
	}
}

func TestMarkdownUnorderedListMarkers(t *testing.T) {
	lines := []string{"- First", "  * Nested", "> - Quoted", "", "+ Plus", "", "\\- Literal", "", "- [/] Task"}
	source := parseMarkdownSource(lines, nil)
	style := lipgloss.NewStyle()
	for i, want := range map[int]string{0: "· First", 1: "  · Nested", 2: "▎ · Quoted", 4: "+ Plus", 6: "- Literal", 8: "◩ Task"} {
		line := &source.lines[i]
		rendered := line.render(nil, style, style, nil)
		if got := ansi.Strip(rendered); got != want {
			t.Fatalf("line %d = %q, want %q", i+1, got, want)
		}
		if strings.Contains(want, "·") {
			glyphs, cells := renderedCells(rendered)
			for column, glyph := range glyphs {
				if glyph == '·' && !sameColor(cells[column].Fg, mdCheckboxOpen.GetForeground()) {
					t.Fatalf("line %d bullet color = %v", i+1, cells[column].Fg)
				}
			}
		}
		raw := line.renderTokens(nil, style, style, nil, true)
		if ansi.Strip(raw) != lines[i] {
			t.Fatalf("line %d source view = %q", i+1, ansi.Strip(raw))
		}
	}
}

func TestMarkdownOrderedListMarkers(t *testing.T) {
	lines := []string{"1. First", "   1) Nested", "> 10. Quoted", "", "1\\. Escaped", "2. continues", "", "> ***", "", "- ***"}
	source := parseMarkdownSource(lines, nil)
	source.lines[7].previewWidth, source.lines[9].previewWidth = 3, 3
	style := lipgloss.NewStyle()
	for i, tc := range map[int]struct{ plain, marker string }{
		0: {"1. First", "1."},
		1: {"   1) Nested", "1)"},
		2: {"▎ 10. Quoted", "10."},
		4: {"1. Escaped", ""},
		5: {"2. continues", ""},
		7: {"▎ ─", ""},
		9: {"· ─", ""},
	} {
		rendered := source.lines[i].render(nil, style, style, nil)
		if got := ansi.Strip(rendered); got != tc.plain {
			t.Fatalf("line %d = %q, want %q", i+1, got, tc.plain)
		}
		glyphs, cells := renderedCells(rendered)
		var marker strings.Builder
		for column, glyph := range glyphs {
			if glyph != '▎' && sameColor(cells[column].Fg, mdListMarkerStyle.GetForeground()) {
				marker.WriteRune(glyph)
			}
		}
		if got := strings.TrimSpace(marker.String()); got != tc.marker {
			t.Fatalf("line %d marker = %q, want %q", i+1, got, tc.marker)
		}
	}
}
