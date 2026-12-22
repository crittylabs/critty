package tui

import (
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownReferenceDefinitions(t *testing.T) {
	t.Parallel()
	const destination = "https://example.org/guide"
	lines := []string{
		"Read [the guide][Guide], [Guide][], and [Guide].",
		"",
		"[guide]:",
		"  <" + destination + ">",
		`  "Guide title"`,
		"",
		"[missing] and `[Guide]`",
	}
	source := parseMarkdownSource(lines, nil)
	body := source.lines[0].render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
	if got := ansi.Strip(body); got != "Read the guide ↗, Guide ↗, and Guide ↗." {
		t.Fatalf("references render as %q", got)
	}
	cells, _ := linkCells(body, destination)
	if len(cells) != ansi.StringWidth("the guide ↗Guide ↗Guide ↗") {
		t.Fatalf("reference links cover %d cells", len(cells))
	}
	for i := 2; i <= 4; i++ {
		line := source.lines[i]
		rendered := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
		if ansi.Strip(rendered) != lines[i] {
			t.Fatalf("definition line %d = %q", i+1, rendered)
		}
		for _, cell := range uv.NewStyledString(rendered).Lines(ansi.GraphemeWidth)[0] {
			if !sameColor(cell.Style.Fg, mdHrStyle.GetForeground()) {
				t.Fatalf("definition line %d lost its muted color", i+1)
			}
			if (cell.Link.URL == destination) != (cell.Style.Underline != 0) {
				t.Fatalf("definition line %d underlined the wrong cell: %+v", i+1, cell)
			}
		}
		cells, _ := linkCells(rendered, destination)
		if (i == 3 && len(cells) != len(destination)) || (i != 3 && len(cells) != 0) {
			t.Fatalf("definition line %d links %d cells", i+1, len(cells))
		}
	}
	raw := source.lines[0].renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)
	if ansi.Strip(raw) != lines[0] || len(source.lines[6].diffLinks) != 0 {
		t.Fatalf("raw reference = %q, unexpected links = %v", raw, source.lines[6].diffLinks)
	}
}

func TestMarkdownLinkDefinitionNavigation(t *testing.T) {
	t.Parallel()
	for _, mouse := range []bool{false, true} {
		app := newViewNavigationApp(t, "Read [the guide][guide].\n\n[guide]: #details\n\n## Details\n")
		if mouse {
			cells, _ := linkCells(app.contentViewport.GetContent(), "#details")
			if len(cells) == 0 {
				t.Fatal("reference definition has no clickable URL")
			}
			point := cells[len(cells)-1]
			left, top, _, _ := app.contentBounds()
			app = clickMouse(app, left+point.X, top+point.Y)
		} else {
			app.tab().cursorLine = 3
			app = pressKey(app, 'o')
		}
		if app.tab().cursorLine != 5 {
			t.Fatalf("mouse=%t, cursor = %d, want 5", mouse, app.tab().cursorLine)
		}
	}
}
