package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownDetailsDisplay(t *testing.T) {
	source := "Before\n<details>\n<summary>More &amp; notes</summary>\n\nA **bold** body.\n\n<details open><summary>Nested</summary>\nNested text\n</details>\n</details>\nAfter"
	app := newViewNavigationApp(t, source+"\n")
	display := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	if got := display(); !strings.Contains(got, "More & notes ›") || strings.Contains(got, "bold") || strings.Contains(got, "Nested") {
		t.Fatalf("closed section: %q", got)
	}
	if got := app.visualLines(app.tab()); slices.Contains(got, lineRef{line: 5}) || !slices.Contains(got, lineRef{line: 11}) {
		t.Fatalf("closed section navigation: %v", got)
	}
	app.tab().cursorLine = 2
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := display(); !strings.Contains(got, "More & notes ⌄") || !strings.Contains(got, "A bold body.") || !strings.Contains(got, "Nested ⌄") || !strings.Contains(got, "Nested text") {
		t.Fatalf("opened section: %q", got)
	}
	cells, _ := linkCells(app.contentViewport.GetContent(), detailsURI(2, false))
	if len(cells) == 0 {
		t.Fatal("summary has no clickable cells")
	}
	left, top, _, _ := app.contentBounds()
	app = clickMouse(app, left+cells[0].X, top+cells[0].Y)
	if got := display(); !strings.Contains(got, "More & notes ›") || strings.Contains(got, "Nested text") {
		t.Fatalf("clicked section: %q", got)
	}
	app.startISearch(true)
	app.isearchAppend("Nested text")
	if !app.isearch.found || app.tab().cursorLine != 8 {
		t.Fatalf("search did not find folded content: %+v", app.isearch.match)
	}
	app.exitISearch(false)
	if got := display(); !strings.Contains(got, "More & notes ⌄") || !strings.Contains(got, "Nested text") {
		t.Fatalf("search result remained folded: %q", got)
	}
	app.toggleMarkdownSource()
	if got := display(); !strings.Contains(got, "<summary>More &amp; notes</summary>") || !strings.Contains(got, "</details>") {
		t.Fatalf("source view: %q", got)
	}
}

func TestMarkdownDetailsIgnoresFencesAndUnpairedTags(t *testing.T) {
	source := parseMarkdownSource(strings.Split("<details>\n```\n</details>\n```\n<details>\nStill visible", "\n"), nil)
	for i, line := range source.lines {
		if line.details != nil {
			t.Fatalf("line %d incorrectly folded", i+1)
		}
	}
}

func TestMarkdownDetailsInSplitDiff(t *testing.T) {
	app := patchApp(t, "diff --git a/f.md b/f.md\n--- a/f.md\n+++ b/f.md\n"+
		"@@ -1,4 +1,4 @@\n <details><summary>Changes</summary>\n-Old body\n+New body\n </details>\n After\n")
	app.toggleSplit()
	app.rebuildContent()
	display := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	if got := display(); !strings.Contains(got, "Changes ›") || strings.Contains(got, "Old body") || strings.Contains(got, "New body") {
		t.Fatalf("closed split sections: %q", got)
	}
	if !app.toggleMarkdownDetails(lineRef{line: 1, side: "old"}) {
		t.Fatal("cannot open the before section")
	}
	if got := display(); !strings.Contains(got, "Old body") || strings.Contains(got, "New body") {
		t.Fatalf("opened before section: %q", got)
	}
	if !app.toggleMarkdownDetails(lineRef{line: 1}) || !strings.Contains(display(), "New body") {
		t.Fatalf("cannot open the after section: %q", display())
	}
}
