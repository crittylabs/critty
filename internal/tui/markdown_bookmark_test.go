package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestMarkdownBookmarks(t *testing.T) {
	lines := []string{
		"Body ^block",
		"",
		"<a ID='details&amp;actions'></a>",
		"<a name=legacy></a>",
		"",
		"> Read <a id=inline> </a>this.",
		"> Keep <a id=with-text>visible text</a>.",
		"> Keep <a id=linked href='#inline'></a>.",
		"",
		"`<a id=example></a>` and `^example`",
		"",
		"<!-- <a id=hidden></a> -->",
	}
	for _, mode := range []struct {
		symbols     icons.Set
		left, right string
	}{
		{icons.Plain, "▐", "▌"},
		{icons.Nerd, "", ""},
	} {
		source := parseMarkdownWithSyntax(lines, nil, nil, mode.symbols)
		bookmark := func(label string) string { return mode.left + " " + label + " " + mode.right }
		for i, want := range map[int]string{
			0: "Body " + bookmark("^block"),
			2: bookmark("#details&actions"),
			3: bookmark("#legacy"),
			5: "▎ Read " + bookmark("#inline") + "this.",
			6: "▎ Keep " + bookmark("#with-text") + "visible text.",
			7: "▎ Keep " + bookmark("#linked") + ".",
		} {
			line := &source.lines[i]
			if got := ansi.Strip(line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)); got != want {
				t.Errorf("formatted line %d = %q, want %q", i+1, got, want)
			}
			if got := ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)); got != lines[i] {
				t.Errorf("source line %d = %q, want %q", i+1, got, lines[i])
			}
		}
		for _, i := range []int{9, 11} {
			if got := source.lines[i].render(nil, lipgloss.Style{}, lipgloss.Style{}, nil); strings.Contains(got, mode.right) {
				t.Errorf("line %d gained a bookmark: %q", i+1, got)
			}
		}
		if source.anchors["details&actions"] != 3 || source.namedAnchors["legacy"] != 4 ||
			source.anchors["inline"] != 6 || source.lines[0].wikiBlock != "block" {
			t.Fatal("bookmark navigation changed")
		}
	}
}
