package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestCopyMarkdownSource(t *testing.T) {
	for _, tt := range []struct {
		name, source, want             string
		startLine, start, endLine, end int
	}{
		{"list prefix", "- item", "- item", 1, 0, 1, len("· item")},
		{"code", "before `word` after", "`word`", 1, len("before ▍"), 1, len("before ▍word")},
		{"code prefix", "`long word`", "`long`", 1, len("▍"), 1, len("▍long")},
		{"multiple ticks", "`` `word` ``", "`` `word` ``", 1, len("▍"), 1, len("▍`word`")},
		{"strong", "before **bold** after", "**bold**", 1, 7, 1, 11},
		{"strong prefix", "**bold text**", "**bold**", 1, 0, 1, 4},
		{"strikethrough prefix", "~~draft text~~", "~~draft~~", 1, 0, 1, 5},
		{"multiline strikethrough", "~first\nsecond~", "~first\nsec~", 1, 0, 2, 3},
		{"nested prefix", "***bold text***", "***bold***", 1, 0, 1, 4},
		{"strong middle", "**bold text** after", "ol", 1, 1, 1, 3},
		{"strong suffix", "**bold text** after", "text after", 1, 5, 1, 15},
		{"strong trailing space", "**bold text**", "**bold** ", 1, 0, 1, 5},
		{"nested link prefix", "[**long label**](https://example.org)", "[**long**](https://example.org)", 1, 0, 1, 4},
		{"autolink prefix", "<https://example.org/page>", "[https](<https://example.org/page>)", 1, 0, 1, 5},
		{"autolink middle", "<https://example.org/page>", "[example](<https://example.org/page>)", 1, 8, 1, 15},
		{"autolink whole", "<https://example.org/page>", "<https://example.org/page>", 1, 0, 1, 24},
		{"bare URL middle", "https://example.org/page", "[example](<https://example.org/page>)", 1, 8, 1, 15},
		{"link", "before [label](https://example.org/a_(b) \"title\") after", "[label](https://example.org/a_(b) \"title\")", 1, 7, 1, 12},
		{"link prefix", "[long label](https://example.org/a_(b))", "[long](https://example.org/a_(b))", 1, 0, 1, 4},
		{"link middle", "[long label](<https://example.org/a> 'title')", "[ong](<https://example.org/a> 'title')", 1, 1, 1, 4},
		{"multiline emphasis", "**first\nsecond**", "**first\nsecond**", 1, 0, 2, 6},
		{"multiline prefix", "**first\nsecond**", "**first\nsec**", 1, 0, 2, 3},
		{"multiline code", "`first\nsecond`", "`first\nsecond`", 1, len("▍"), 2, 6},
		{"entity", "a &amp; b", "&amp;", 1, 2, 1, 7},
		{"escape", "a \\* b", "\\*", 1, 2, 1, 3},
		{"tab", "a\tb", "\t", 1, 1, 1, 5},
		{"empty link label", "[](https://example.org/path)", "[example](<https://example.org/path>)", 1, 8, 1, 15},
		{"fence prefix", "```go\nfirst\nsecond\n```", "```go\nfirst\n```", 1, 0, 2, 5},
		{"closed fence", "```go\nfirst\n```", "```go\nfirst\n```", 1, 0, 3, 3},
		{"fence body", "```go\nfirst\nsecond\n```", "first", 2, 0, 2, 5},
		{"quoted fence", "> ```go\n> first\n> second\n> ```", "> ```go\n> first\n> ```", 1, 0, 2, len("▎ first")},
		{"empty quoted fence", "> ```\n> ```", "> ```\n> ```", 1, 0, 2, len("▎ ```")},
		{"fence opener only", "```go\nbody\n```", "```go\n```", 1, 0, 1, len("``` go")},
		{"fence inside literal body", "````md\n```go\nbody\n````", "```go\nbody", 2, 0, 3, 4},
		{"unclosed fence", "~~~go\nfirst", "~~~go\nfirst\n~~~", 1, 0, 2, 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := parseMarkdownSource(strings.Split(tt.source, "\n"), nil)
			start := source.offsets[tt.startLine-1] + source.lines[tt.startLine-1].sourceOffset(tt.start, false)
			end := source.offsets[tt.endLine-1] + source.lines[tt.endLine-1].sourceOffset(tt.end, true)
			if got := source.copySourceRange(start, end); got != tt.want {
				t.Fatalf("copied = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExternalLinkMarkSourceMapping(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ source, selected, want string }{
		{"[Site](https://example.org) after", "Site ↗", "[Site](https://example.org)"},
		{"[Site](https://example.org) after", "↗", ""},
		{"![Image](https://example.org/chart.png) after", "!Image ☁\uFE0E", "![Image](https://example.org/chart.png)"},
		{"![Image](https://example.org/chart.png) after", "☁\uFE0E", ""},
		{"[Site](https://example.org) after", "after", "after"},
		{"<https://example.org>", "https://example.org ↗", "<https://example.org>"},
		{"https://example.org", "↗", ""},
	} {
		t.Run(tc.source+"/"+tc.selected, func(t *testing.T) {
			parsed := parseMarkdownSource([]string{tc.source}, nil)
			line := &parsed.lines[0]
			plain := ansi.Strip(line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil))
			start := strings.Index(plain, tc.selected)
			if start < 0 {
				t.Fatalf("selection missing from %q", plain)
			}
			a, b := line.sourceOffset(start, false), line.sourceOffset(start+len(tc.selected), true)
			if got := parsed.copySourceRange(a, b); got != tc.want {
				t.Fatalf("copy=%q, want %q", got, tc.want)
			}
			if tc.selected == "after" {
				from := strings.Index(tc.source, "after")
				if got := plain[line.displayOffset(from):line.displayOffset(from+len("after"))]; got != "after" {
					t.Fatalf("search mapping=%q", got)
				}
			}
		})
	}
}
