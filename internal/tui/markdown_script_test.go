package tui

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestMarkdownSubscriptAndSuperscript(t *testing.T) {
	for _, test := range []struct{ input, formatted string }{
		{"H<sub>2</sub>O and x<sup>2</sup>.", "H₂O and x²."},
		{"SO<sub>4</sub><SUP>2-</SUP>", "SO₄²⁻"},
		{"(**x<sup>(+1)</sup>**)", "(x⁽⁺¹⁾)"},
		{"Value<sub>&#50;</sub>.", "Value₂."},
		{"Text <sup>TM</sup> and <sub>2</sup>.", "Text <sup>TM</sup> and <sub>2</sup>."},
		{"Missing <sub>2", "Missing <sub>2"},
	} {
		t.Run(test.input, func(t *testing.T) {
			source := parseMarkdownSource([]string{test.input}, nil)
			line := &source.lines[0]
			for _, rendered := range []string{
				line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil),
				highlightInlineReferences(test.input, mdLinkStyle, mdCodeStyle, icons.Plain, nil),
			} {
				if got := ansi.Strip(rendered); got != test.formatted {
					t.Errorf("formatted = %q, want %q", got, test.formatted)
				}
			}
			if got := ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)); got != test.input {
				t.Errorf("source view = %q, want %q", got, test.input)
			}
		})
	}
}

func TestMarkdownScriptsPreserveSourceForCopy(t *testing.T) {
	const input = "H<sub>2</sub>O"
	parsed := parseMarkdownSource([]string{input}, nil)
	line := &parsed.lines[0]
	start := line.sourceOffset(len("H"), false)
	end := line.sourceOffset(len("H₂"), true)
	if got := parsed.copySourceRange(start, end); got != "<sub>2</sub>" {
		t.Fatalf("copied = %q", got)
	}
}

func TestMarkdownScriptsInsideCodeStayLiteral(t *testing.T) {
	const source = "`x<sup>2</sup>`"
	line := &parseMarkdownSource([]string{source}, nil).lines[0]
	if got := ansi.Strip(line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)); got != "▍x<sup>2</sup>▋" {
		t.Fatalf("code span = %q", got)
	}
}
