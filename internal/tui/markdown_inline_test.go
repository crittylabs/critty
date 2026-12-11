package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestInlineMarkdownParser(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		source, text, uri string
	}{
		{"", "", ""},
		{"   ", "   ", ""},
		{" plain \t ", " plain \t ", ""},
		{"**bold**  ", "bold  ", ""},
		{"`code`  ", "▍code▋  ", ""},
		{"before ` code ` after", "before ▍code▋ after", ""},
		{"`  code  `", "▍ code ▋", ""},
		{"`   `", "▍   ▋", ""},
		{"`a\nb`", "▍a b▋", ""},
		{"[label](https://example.org)  ", "label ↗  ", "https://example.org"},
		{"**bold `literal ** stars` end**", "bold ▍literal ** stars▋ end", ""},
		{"``a ` b``", "▍a ` b▋", ""},
		{"[**label**](https://example.org/a_(b))", "label ↗", "https://example.org/a_(b)"},
		{"- **[label](https://example.org)-compatible workflow**: commands", "- label ↗-compatible workflow: commands", "https://example.org"},
		{"[label][ref]\n\n[ref]: https://example.org/ref", "label ↗", "https://example.org/ref"},
		{"[label][ref]", "[label][ref]", ""},
		{"https://example.org/plain.", "https://example.org/plain ↗.", "https://example.org/plain"},
		{"`https://example.org/code`", "▍https://example.org/code▋", ""},
	} {
		t.Run(tc.source, func(t *testing.T) {
			t.Parallel()
			got := highlightInlineReferences(tc.source, mdLinkStyle, mdCodeStyle, icons.Plain, nil)
			if text := ansi.Strip(got); text != tc.text {
				t.Fatalf("text = %q, want %q; raw=%q", text, tc.text, got)
			}
			if tc.uri != "" {
				if !strings.Contains(got, ansi.SetHyperlink(tc.uri)) {
					t.Fatalf("missing hyperlink %q in %q", tc.uri, got)
				}
			} else if strings.Contains(got, "\x1b]8;") {
				t.Fatalf("unexpected hyperlink in %q", got)
			}
		})
	}
}

func TestMarkdownPreservesImageLinks(t *testing.T) {
	t.Parallel()
	const source = "![picture](https://example.org/a**b**.png)"
	uri := imageTarget{url: "https://example.org/a**b**.png"}.uri()
	doc := parseMarkdownSource([]string{source}, nil)
	for name, got := range map[string]string{
		"document": doc.lines[0].render(nil, lipgloss.Style{}, lipgloss.Style{}, []linkSpan{{start: 0, end: len(source), uri: uri}}),
		"inline":   highlightInlineReferences(linkedText(uri, source), mdLinkStyle, mdCodeStyle, icons.Plain, nil),
	} {
		if !strings.Contains(got, ansi.SetHyperlink(uri)) || !strings.Contains(ansi.Strip(got), "picture") {
			t.Errorf("%s image target or label changed: %q", name, got)
		}
	}
}
