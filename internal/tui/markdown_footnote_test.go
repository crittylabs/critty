package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/review"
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
		4: "[2]: First note. ↩",
		5: "    Continued here.",
		7: "[1]: Second note. ↩",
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
	t.Parallel()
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
		if mouse {
			cells, _ := linkCells(app.contentViewport.GetContent(), markdownFootnoteURI(target)+"/back")
			if len(cells) != 1 {
				t.Fatalf("return link covers %d cells, want just the arrow", len(cells))
			}
			left, top, _, _ := app.contentBounds()
			app = clickMouse(app, left+cells[0].X, top+cells[0].Y-app.contentViewport.YOffset())
		} else {
			app = pressKey(app, 'o')
		}
		if app.tab().cursorLine != 1 || app.sourceJump.start != len("A footnote") {
			t.Fatalf("mouse=%t, return moved to %d, highlight %+v", mouse, app.tab().cursorLine, app.sourceJump)
		}
		app.stepViewHistory(false)
		if app.tab().cursorLine != target {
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
	app = pressKey(app, 'o')
	if app.tab().cursorLine != 1 || app.tab().cursorSide != "old" || app.sourceJump.start != len("Removed") {
		t.Fatalf("return landed at %s:%d, highlight %+v", app.tab().cursorSide, app.tab().cursorLine, app.sourceJump)
	}
}

func TestMarkdownFootnoteReturnsToFollowedReference(t *testing.T) {
	t.Parallel()
	app := newViewNavigationApp(t, "One[^note] and two[^note].\n\n[^note]: Its definition.\n")
	line := app.tab().markdown.after.lines[0]
	var refs []markdownToken
	for _, token := range line.tokens {
		if markdownFootnoteLine(token.uri) == 3 {
			refs = append(refs, token)
		}
	}
	if len(refs) != 2 || refs[0].uri == refs[1].uri {
		t.Fatalf("want two distinct destinations, got %+v", refs)
	}

	app.tab().cursorLine = 3
	app = pressKey(app, 'o')
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 {
		t.Fatalf("direct arrival should list both references, got %+v", app.linkChoices)
	}
	app.chooseReference(0)
	if app.sourceJump.start != refs[0].start || app.sourceJump.end != refs[0].end {
		t.Fatalf("first choice highlight = %+v", app.sourceJump)
	}
	cells, _ := linkCells(app.contentViewport.GetContent(), refs[1].uri)
	if len(cells) == 0 {
		t.Fatal("second reference has no clickable cells")
	}
	left, top, _, _ := app.contentBounds()
	app = clickMouse(app, left+cells[0].X, top+cells[0].Y)
	app = pressKey(app, 'o')
	if app.tab().cursorLine != 1 || app.sourceJump.start != refs[1].start || app.sourceJump.end != refs[1].end {
		t.Fatalf("return at line %d, highlight %+v, want second reference", app.tab().cursorLine, app.sourceJump)
	}

	cells, _ = linkCells(app.contentViewport.GetContent(), refs[1].uri)
	app = clickMouse(app, left+cells[0].X, top+cells[0].Y)
	app = pressKey(app, 'k')
	app = pressKey(app, 'j')
	app = pressKey(app, 'o')
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 {
		t.Fatalf("moving away and back should list both references, got %+v", app.linkChoices)
	}
}

func TestStoryMarkdownFootnoteReturn(t *testing.T) {
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Story: true,
		Content: "First[^note].\n\nSecond[^note].\n\n[^note]: Definition.\n"}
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
	app.width, app.height = 80, 24
	app.recalculateLayout()
	app.rebuildContent()

	left, top, _, _ := app.commentBounds()
	cells, _ := linkCells(app.story.viewport.View(), markdownFootnoteURI(5)+"/3/")
	if len(cells) == 0 {
		t.Fatal("Story has no clickable second footnote reference")
	}
	app = clickMouse(app, left+paneHorizontalPadding+cells[0].X, top+cells[0].Y)
	if row := app.story.sourceLine(app.story.cursor); row != 5 {
		t.Fatalf("Story forward link went to line %d", row)
	}
	app = pressKey(app, 'o')
	if row := app.story.sourceLine(app.story.cursor); row != 3 || app.tab().path != "target.md" {
		t.Fatalf("Story return went to line %d with %s as the active file", row, app.tab().path)
	}
	for range 2 {
		app = pressKey(app, 'j')
	}
	app = pressKey(app, 'o')
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 {
		t.Fatalf("direct Story arrival should list both references, got %+v", app.linkChoices)
	}
	app.chooseReference(0)
	if row := app.story.sourceLine(app.story.cursor); row != 1 {
		t.Fatalf("Story choice went to line %d", row)
	}
}
