package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestMarkdownHTMLSpans(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, source, want string
		// sgr is an attribute both renderers must apply to the content.
		sgr string
	}{
		{"italic", "<i>x</i> <em>y</em> <var>n</var> <dfn>term</dfn>", "x y n term", "3"},
		{"bold", "<b>x</b> <strong>y</strong>", "x y", "1"},
		{"underline", "<u>x</u> <ins>y</ins>", "x y", "4"},
		{"strikethrough", "<s>x</s> <del>y</del> <strike>z</strike>", "x y z", "9"},
		{"mark", "<mark>x</mark>", "x", "38;2;242;166;90"},
		{"code", "<code>x :smile:</code> <samp>y</samp> <tt>z</tt>", "▍x :smile:▋ ▍y▋ ▍z▋", "93"},
		{"quote", "<q>x</q>", "“x”", ""},
		{"nested", "<b><i>x</i></b>", "x", "1;3"},
		{"Markdown inside", "<u>**x**</u>", "x", "1"},
		{"attributes", `<B class="</b>">x</B>`, "x", "1"},
		{"link", `<a href="notes.md">x</a>`, "x", "96"},
		{"named", `<a name="top">x</a>`, " #top x", ""},
		{"named link", `<a id="top" href="notes.md">x</a>`, " #top x", "96"},
		{"big", "<big>x</big>", "x", "48;2;53;60;71"},
		{"small", "<small>x</small>", "x", "90"},
		{"abbreviation", `<abbr title="World Wide Web">WWW</abbr>`, "WWW (World Wide Web)", "4"},
		{"timestamp", "<time>2026-12-16T09:30:00+09:00</time>", "2026-12-16T09:30:00+09:00", "36m"},
		{"timestamp without zone", `<time datetime="x">2026-12-16T09:30</time>`, "2026-12-16T09:30", "36m"},
		{"date only", "<time>2026-12-16</time>", "<time>2026-12-16</time>", ""},
		{"ruby", "<ruby>漢字<rp>(</rp><rt>かんじ</rt><rp>)</rp></ruby>", "漢字(かんじ)", "90"},
		{"crossed", "<b>x</i>y</b>", "x</i>y", "1"},
		{"unclosed", "<b>x", "<b>x", ""},
		{"closing only", "x</b>", "x</b>", ""},
		{"unstyled", "<cite>x</cite>", "<cite>x</cite>", ""},
		{"code span", "`<b>x</b>`", "▍<b>x</b>▋", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parsed := parseMarkdownSource([]string{tt.source}, nil)
			check := func(kind, rendered string) {
				t.Helper()
				plain := ansi.Strip(rendered)
				for _, edge := range []string{"▐", "▌"} {
					plain = strings.ReplaceAll(plain, edge, "")
				}
				if plain != tt.want {
					t.Errorf("%s = %q, want %q", kind, plain, tt.want)
				}
				if tt.sgr != "" && !strings.Contains(rendered, tt.sgr) {
					t.Errorf("%s lacks attribute %q: %q", kind, tt.sgr, rendered)
				}
			}
			check("document", parsed.lines[0].render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil))
			check("inline", highlightInlineReferences(tt.source, mdLinkStyle, mdCodeStyle, icons.Plain, nil))
		})
	}
}

func TestBigTextOnCursorLine(t *testing.T) {
	t.Parallel()
	parsed := parseMarkdownSource([]string{"a <big>x</big> z"}, nil)
	line := &parsed.lines[0]
	if !line.hasInlineCode() {
		t.Fatal("a line with shaded text must repaint its backgrounds under the cursor")
	}
	row := fillMarkdownCursor(line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil), 20)
	if !strings.Contains(row, bgToAnsi(focusedMarkdownShade())) {
		t.Fatalf("shaded text lacks its focused background: %q", row)
	}
}
