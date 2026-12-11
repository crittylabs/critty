package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
)

func TestObsidianMarkdownHighlight(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			initAdaptiveStyles(dark)
			const raw = "==default== ==🟡yellow== ==🔴red== ==🟠orange== ==🟢green== ==🔵blue== ==🟣purple=="
			parsed := parseMarkdownSource([]string{raw}, nil)
			line := &parsed.lines[0]
			view := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
			if got := ansi.Strip(view); got != "default yellow red orange green blue purple" {
				t.Fatalf("formatted line = %q", got)
			}
			if got := ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)); got != raw {
				t.Fatalf("Source view = %q", got)
			}
			colors := []markdownHighlightColor{highlightDefault, highlightYellow, highlightRed, highlightOrange, highlightGreen, highlightBlue, highlightPurple}
			word := 0
			for _, cell := range uv.NewStyledString(view).Lines(ansi.GraphemeWidth)[0] {
				if cell.Content == " " {
					word++
					continue
				}
				if cell.Style.Fg == nil || !sameColor(cell.Style.Bg, colors[word].background(dark)) ||
					contrastRatio(relativeLuminance(cell.Style.Fg), relativeLuminance(cell.Style.Bg)) < diffTextContrast {
					t.Fatalf("unreadable highlight at word %d: %+v", word, cell)
				}
			}
		})
	}
}

func TestObsidianMarkdownHighlightComposition(t *testing.T) {
	t.Parallel()
	const uri = "https://example.org/guide"
	lines := []string{
		"# ==🔴**Result**==",
		"",
		"==🔵Read [the guide](" + uri + ")",
		"and *continue*==.",
		"",
		"Escaped \\==text==, literal `==code==`, and a == b.",
		"===extra equals=== or ==unmatched",
	}
	parsed := parseMarkdownSource(lines, nil)
	if len(parsed.headings) != 1 || parsed.headings[0].label != "Result" || parsed.anchors["result"] != 1 {
		t.Fatalf("heading and anchors = %+v, %v", parsed.headings, parsed.anchors)
	}
	for row, want := range map[int]string{
		0: "█ Result",
		2: "Read the guide ↗",
		3: "and continue.",
		5: "Escaped ==text==, literal ▍==code==▋, and a == b.",
		6: "===extra equals=== or ==unmatched",
	} {
		view := parsed.lines[row].render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
		if got := ansi.Strip(view); got != want {
			t.Fatalf("row %d = %q, want %q", row+1, got, want)
		}
		if row == 2 {
			if cells, _ := linkCells(view, uri); len(cells) == 0 {
				t.Fatal("link lost inside highlight")
			}
		}
	}
	a := parsed.offsets[2] + len("==🔵")
	b := parsed.offsets[3] + len("and *continue*")
	if got := parsed.copySourceRange(a, b); got != lines[2]+"\n"+strings.TrimSuffix(lines[3], ".") {
		t.Fatalf("copied highlight = %q", got)
	}
}

func TestObsidianMarkdownHighlightWordDiff(t *testing.T) {
	t.Parallel()
	parsed := parseMarkdownSource([]string{"==🟢Keep changed=="}, nil)
	inline := []gitpkg.InlineSegment{{Content: "==🟢Keep "}, {Content: "changed", Changed: true}, {Content: "=="}}
	view := parsed.lines[0].render(inline, diffCommonTextBg, diffAddedTextBg, nil)
	cells := uv.NewStyledString(view).Lines(ansi.GraphemeWidth)[0]
	if !sameColor(cells[0].Style.Bg, highlightGreen.background(terminalIsDark)) ||
		!sameColor(cells[len(cells)-1].Style.Bg, diffAddedTextBg.GetBackground()) {
		t.Fatalf("word diff or highlight background missing: %q", view)
	}
}
