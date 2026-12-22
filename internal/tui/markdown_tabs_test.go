package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestMarkdownTabPanels(t *testing.T) {
	t.Parallel()
	for _, sample := range []struct {
		name, source, raw                              string
		bar, first, defaultTab, firstBody, defaultBody int
	}{
		{"Obsidian", "~~~tabs\n--- First\nAlpha **bold**\n\n```text\n--- Not a tab\n```\n\n--- Second (default)\nBeta\n~~~\nAfter\n", "~~~tabs", 1, 2, 9, 3, 10},
		{"R Markdown", "## Results {.tabset}\n\n### First\n\nAlpha **bold**\n\n### Second {.active}\n\nBeta\n\n## {-}\nAfter\n", "{.tabset}", 3, 3, 7, 5, 9},
	} {
		t.Run(sample.name, func(t *testing.T) {
			app := newViewNavigationApp(t, sample.source)
			display := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
			checkFrame := func(body string, active int) {
				t.Helper()
				var top, framedBody, bottom, after int
				for row, line := range strings.Split(display(), "\n") {
					y := row + 1
					switch {
					case strings.Contains(line, "First") && strings.Contains(line, "╭") && strings.HasSuffix(line, "╮"):
						top = y
					case strings.Contains(line, body) && strings.Count(line, "│") >= 2:
						framedBody = y
					case strings.Contains(line, "╰") && strings.HasSuffix(line, "╯"):
						bottom = y
					case strings.Contains(line, "After"):
						after = y
					}
				}
				if top == 0 || !(top < framedBody && framedBody < bottom && bottom < after) {
					t.Fatalf("frame did not enclose %q: %q", body, display())
				}
				row := strings.Split(app.contentViewport.GetContent(), "\n")[top-1]
				cells := terminalRowCells(row, 0)
				firstEnd, secondStart := -1, -1
				for x, cell := range cells {
					switch cell.Link.URL {
					case panelTabURI(sample.bar, 0, false):
						firstEnd = x + 1
					case panelTabURI(sample.bar, 1, false):
						if secondStart < 0 {
							secondStart = x
						}
					}
				}
				if firstEnd < 0 || secondStart != firstEnd {
					t.Fatalf("tab cells are not adjacent: first ends at %d, second starts at %d", firstEnd, secondStart)
				}
				for _, cell := range cells {
					if cell.Link.URL == panelTabURI(sample.bar, active, false) && strings.Contains("FS", cell.Content) && cell.Content != "" {
						if !sameColor(cell.Style.Bg, markdownActiveTabStyle.GetBackground()) ||
							!sameColor(cell.Style.Fg, markdownActiveTabStyle.GetForeground()) {
							t.Fatalf("active tab colors = %v on %v", cell.Style.Fg, cell.Style.Bg)
						}
						return
					}
				}
				t.Fatal("missing active tab label")
			}
			panel := app.tab().panelBar(lineRef{line: sample.defaultTab})
			if panel == nil || len(panel.tabs) != 2 {
				t.Fatalf("tab bar = %+v, display = %q", panel, display())
			}
			if got := display(); !strings.Contains(got, "Beta") || strings.Contains(got, "Alpha") ||
				!strings.Contains(got, "After") || strings.Contains(got, sample.raw) || strings.Contains(got, "{-}") {
				t.Fatalf("default panel: %q", got)
			}
			checkFrame("Beta", 1)
			cells, _ := linkCells(app.contentViewport.GetContent(), panelTabURI(sample.bar, 0, false))
			if len(cells) == 0 {
				t.Fatal("first panel has no clickable cells")
			}
			x, y, _, _ := app.contentBounds()
			app.tab().cursorLine = sample.defaultTab
			app = pressKey(app, 'v')
			for range sample.defaultBody - sample.defaultTab {
				app = pressKey(app, tea.KeyDown)
			}
			checkRange := func() {
				t.Helper()
				if first, last := app.selectionRange(); !app.tab().selecting || first != sample.defaultTab || last != sample.defaultBody {
					t.Fatalf("source selection = %d–%d, want %d–%d", first, last, sample.defaultTab, sample.defaultBody)
				}
			}
			checkRange()
			app = clickMouse(app, x+cells[0].X, y+cells[0].Y-app.contentViewport.YOffset())
			if got := display(); !strings.Contains(got, "Alpha bold") || strings.Contains(got, "Beta") ||
				app.tab().cursorLine != sample.first {
				t.Fatalf("clicked panel: %q", got)
			}
			checkRange()
			checkFrame("Alpha bold", 0)
			if sample.name == "Obsidian" {
				var codeEdges int
				for _, row := range strings.Split(display(), "\n") {
					if (strings.Contains(row, "│╭") && strings.HasSuffix(row, "╮│")) ||
						(strings.Contains(row, "│╰") && strings.HasSuffix(row, "╯│")) {
						codeEdges++
					}
				}
				if codeEdges != 2 {
					t.Fatalf("code frame is not inset from both rails:\n%s", display())
				}
				if len(app.contentLayout.codeCopyButtons) != 1 {
					t.Fatal("framed code lost its copy control")
				}
			}
			app = pressKey(app, tea.KeyRight)
			if got := display(); !strings.Contains(got, "Beta") || strings.Contains(got, "Alpha") ||
				app.tab().cursorLine != sample.defaultTab {
				t.Fatalf("keyboard panel: %q", got)
			}
			checkRange()
			app = ctrlKey(app, 'g')
			app.startISearch(false)
			app.isearchAppend("Alpha")
			if !app.isearch.found || app.tab().cursorLine != sample.firstBody {
				t.Fatalf("hidden source line was not searchable: %+v", app.isearch.match)
			}
			app.exitISearch(false)
			if got := display(); !strings.Contains(got, "Alpha bold") || strings.Contains(got, "Beta") {
				t.Fatalf("search did not reveal the selected panel: %q", got)
			}
			app.toggleMarkdownSource()
			if got := display(); !strings.Contains(got, sample.raw) || !strings.Contains(got, "Alpha **bold**") || !strings.Contains(got, "Beta") {
				t.Fatalf("raw source: %q", got)
			}
			if strings.Contains(display(), "╭") || strings.Contains(display(), "╰") {
				t.Fatal("source view retained the panel frame")
			}
		})
	}
}

func TestCaretSelectionSurvivesMarkdownTabSwitch(t *testing.T) {
	app := newViewNavigationApp(t, "~~~tabs\n--- First\nAlpha body.\n\n--- Second\nBeta body.\n~~~\n")
	app.tab().cursorLine = 3
	app = pressKey(app, tea.KeyF7)
	app = pressKey(app, 'v')
	for range 3 {
		app = pressKey(app, tea.KeyRight)
	}
	for _, index := range []int{1, 0} {
		cells, _ := linkCells(app.contentViewport.GetContent(), panelTabURI(1, index, false))
		if len(cells) == 0 {
			t.Fatalf("tab %d has no click target", index)
		}
		x, y, _, _ := app.contentBounds()
		app = clickMouse(app, x+cells[0].X, y+cells[0].Y-app.contentViewport.YOffset())
		if got := app.selectedText(); got != "Alp" {
			t.Fatalf("selection after switching to tab %d = %q, want Alp", index, got)
		}
	}
	for _, span := range app.contentLayout.textSpans {
		if span.ref.line != 3 {
			continue
		}
		line := strings.Split(app.contentViewport.GetContent(), "\n")[span.row]
		cells := terminalRowCells(line, 0)
		if !sameColor(cells[span.left].Style.Bg, textSelectionBg.GetBackground()) {
			t.Fatal("returning to the first panel did not restore its selection highlight")
		}
		return
	}
	t.Fatal("missing first panel after switching back")
}

func TestStoryMarkdownTabs(t *testing.T) {
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Story: true,
		Content: "~~~tabs\n--- First\nStory one.\n\n--- Second\nStory two.\n~~~\n"}
	app := NewApp("target.md", AppConfig{Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		body := "source\n"
		if tab.attachment != nil {
			body = story.Content
		}
		tab.doc = document.FromContent(tab.path, []byte(body))
	}
	app.width, app.height = 100, 24
	app.recalculateLayout()
	app.rebuildContent()
	cells, _ := linkCells(app.story.viewport.View(), panelTabURI(1, 1, false))
	if len(cells) == 0 {
		t.Fatal("Story has no clickable tab")
	}
	left, top, _, _ := app.commentBounds()
	for _, span := range app.story.layout.textSpans {
		if span.ref.line == 3 {
			x, y := left+paneHorizontalPadding+span.left, top+span.row
			app = pressMouse(app, x, y)
			app = moveMouse(app, x+5, y)
			app = releaseMouse(app, x+5, y)
			break
		}
	}
	app = clickMouse(app, left+paneHorizontalPadding+cells[0].X, top+cells[0].Y)
	display := func() string { return ansi.Strip(app.story.viewport.GetContent()) }
	if got := display(); !strings.Contains(got, "Story two.") || strings.Contains(got, "Story one.") {
		t.Fatalf("clicked story panel: %q", got)
	}
	selection := app.story.selectionModel()
	if got := selection.selectedText(); got != "Story" {
		t.Fatalf("selected story text while hidden = %q, want Story", got)
	}
	app = pressKey(app, tea.KeyLeft)
	if got := display(); !strings.Contains(got, "Story one.") || strings.Contains(got, "Story two.") {
		t.Fatalf("keyboard story panel: %q", got)
	}
}

func TestMarkdownTabFenceNeedsClosingAndMarker(t *testing.T) {
	for _, raw := range []string{"~~~tabs\n--- One\nUnclosed", "~~~tabs\nExample syntax\n~~~"} {
		src := parseMarkdownSource(strings.Split(raw, "\n"), nil)
		if src.lines[0].panel != nil {
			t.Fatalf("non-panel fence parsed as tabs: %q", raw)
		}
	}
}

func TestMarkdownTabPanelsInSplitDiff(t *testing.T) {
	raw := "diff --git a/f.md b/f.md\n--- a/f.md\n+++ b/f.md\n" +
		"@@ -1,7 +1,7 @@\n ~~~tabs\n --- One\n-Old body.\n+New body.\n --- Two\n Other body.\n ~~~\n After\n"
	app := patchApp(t, raw)
	app.split = true
	app.rebuildContent()
	var tops, bottoms int
	for _, row := range strings.Split(ansi.Strip(app.contentViewport.GetContent()), "\n") {
		if strings.Contains(row, "One") && strings.Contains(row, "Two") {
			tops += strings.Count(row, "╭")
		}
		bottoms += strings.Count(row, "╰")
	}
	if tops != 2 || bottoms != 2 {
		t.Fatalf("split diff did not frame both panels:\n%s", ansi.Strip(app.contentViewport.GetContent()))
	}
}

func TestMarkdownTabPanelBoundsCodeBackgroundAndKeepsFullCursor(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		app := newViewNavigationApp(t, "~~~tabs\n--- First\n```text\nBody\n```\n--- Second\nOther\n~~~\n")
		app.focused = contentPane
		app.tab().cursorLine = 2
		app.rebuildContent()
		row := app.contentLayout.lineRanges[4].start
		width := app.contentViewport.Width()
		cells := terminalRowCells(strings.Split(app.contentViewport.GetContent(), "\n")[row], width)
		left := app.sourceGutterWidth() - 1
		for _, x := range []int{left, width - 1} {
			if cells[x].Content != "│" || sameColor(cells[x].Style.Bg, codeBlockBackground()) {
				t.Fatalf("dark=%t: code background spilled onto outer rail at %d", dark, x)
			}
		}
		for _, x := range []int{left + 1, width - 2} {
			if cells[x].Content != "│" || !sameColor(cells[x].Style.Bg, codeBlockBackground()) {
				t.Fatalf("dark=%t: code background is missing from inner rail at %d", dark, x)
			}
		}
		app.tab().cursorLine = 4
		app.rebuildContent()
		cells = terminalRowCells(strings.Split(app.contentViewport.GetContent(), "\n")[row], width)
		for _, x := range []int{left, width - 1} {
			if !sameColor(cells[x].Style.Bg, buttonBackground) {
				t.Fatalf("dark=%t: cursor background does not reach outer rail at %d", dark, x)
			}
		}
	}
}

func TestMarkdownNestedTabsets(t *testing.T) {
	source := "## Outer {#outer .tabset}\n\n### Group A {.active}\n\n" +
		"#### Inner {.tabset}\n\n##### One\n\nNested one.\n\n##### Two {#two}\n\nNested two.\n\n" +
		"### Group B\n\nOther group.\n"
	app := newViewNavigationApp(t, source)
	if !markdownPath("sample.Rmd") {
		t.Fatal("R Markdown files must use Markdown rendering")
	}
	tabs := app.tab()
	if tabs.markdown.after.anchors["outer"] != 1 || tabs.markdown.after.anchors["two"] != 11 {
		t.Fatalf("explicit heading anchors = %v", tabs.markdown.after.anchors)
	}
	display := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	if got := display(); !strings.Contains(got, "Nested one.") || strings.Contains(got, "Nested two.") || strings.Contains(got, "Other group.") {
		t.Fatalf("initial nested panel: %q", got)
	}
	if got := display(); !strings.Contains(got, "│╭") || !strings.Contains(got, "╮│") ||
		!strings.Contains(got, "│╰") || !strings.Contains(got, "╯│") {
		t.Fatalf("nested panel did not get its own inset frame: %q", got)
	}
	app.tab().cursorLine = 13
	app.rebuildContent()
	if got := display(); !strings.Contains(got, "Nested two.") || strings.Contains(got, "Nested one.") {
		t.Fatalf("source jump did not reveal the nested panel: %q", got)
	}
	app.tab().cursorLine = 3
	app = pressKey(app, tea.KeyRight)
	if got := display(); strings.Contains(got, "Nested two.") || !strings.Contains(got, "Other group.") {
		t.Fatalf("closed parent left nested content visible: %q", got)
	}
}
