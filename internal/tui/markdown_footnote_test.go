package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownFootnoteRendering(t *testing.T) {
	t.Parallel()
	lines := []string{
		"Text[^second] and **more[^first]** and again[^second].",
		"",
		`Code ` + "`[^first]`" + `, escaped \[^first], undefined[^missing].`,
		"",
		"[^first]: First **note**.",
		"    Continued *here*.",
		"",
		"[^second]: Second note.",
	}
	source := parseMarkdownSource(lines, nil)
	for row, want := range map[int]string{
		0: "Text¹ and more² and again¹.",
		2: "Code ▍[^first]▋, escaped [^first], undefined[^missing].",
		4: "[2]: First note.",
		5: "    Continued here.",
		7: "[1]: Second note.",
	} {
		line := &source.lines[row]
		rendered := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
		if got := ansi.Strip(rendered); got != want {
			t.Fatalf("line %d = %q, want %q", row+1, got, want)
		}
		raw := line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)
		if ansi.Strip(raw) != lines[row] {
			t.Fatalf("raw line %d = %q, want %q", row+1, raw, lines[row])
		}
	}
}

func TestMarkdownFootnoteMultiDigitReference(t *testing.T) {
	token := markdownFootnoteReferenceToken(0, 6, 10, "")
	if token.text != "¹⁰" {
		t.Fatalf("footnote 10 renders as %q", token.text)
	}
}

func TestMarkdownFootnoteNavigation(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		app := newViewNavigationApp(t, "A footnote[^note].\n\n"+strings.Repeat("Text\n\n", 30)+"[^note]: Its definition.\n")
		target := 63
		if mouse {
			cells, _ := linkCells(app.contentViewport.GetContent(), markdownFootnoteURI(target))
			if len(cells) == 0 {
				t.Fatal("footnote reference has no clickable cells")
			}
			left, top, _, _ := app.contentBounds()
			app = clickMouse(app, left+cells[0].X, top+cells[0].Y)
		} else {
			app = pressKey(app, 'o')
		}
		if app.tab().cursorLine != target || app.contentViewport.YOffset() == 0 {
			t.Fatalf("mouse=%t, cursor = %d, offset = %d", mouse, app.tab().cursorLine, app.contentViewport.YOffset())
		}
		app.stepViewHistory(false)
		if app.tab().cursorLine != 1 {
			t.Fatalf("mouse=%t, Back moved to %d", mouse, app.tab().cursorLine)
		}
	}
}

func TestMarkdownFootnoteFromDeletedLine(t *testing.T) {
	app := patchApp(t, "diff --git a/f.md b/f.md\n--- a/f.md\n+++ b/f.md\n"+
		"@@ -1,4 +1,3 @@\n-Removed[^note].\n Kept.\n \n [^note]: Its definition.\n")
	app.tab().cursorLine, app.tab().cursorSide = 1, "old"
	app = pressKey(app, 'o')
	if app.tab().cursorLine != 3 || app.tab().cursorSide != "" {
		t.Fatalf("common definition selected at %s:%d", app.tab().cursorSide, app.tab().cursorLine)
	}
}
