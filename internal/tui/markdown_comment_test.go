package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownCommentsInViewAndSource(t *testing.T) {
	const content = "%%\nHidden first paragraph\n\nHidden second paragraph\n%%\n" +
		"Read %%inline note%% this.\n\n" +
		"<!-- Hidden HTML block -->\n" +
		"A <!-- inline HTML note --> B.\n\n" +
		"Code: `%%shown%%` and `<!-- shown -->`.\n"
	app := newViewNavigationApp(t, content)
	display := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	got := display()
	for _, text := range []string{"Hidden first", "Hidden second", "inline note", "Hidden HTML", "inline HTML"} {
		if strings.Contains(got, text) {
			t.Errorf("view contains hidden text %q: %q", text, got)
		}
	}
	for _, text := range []string{"Read  this.", "A  B.", "%%shown%%", "<!-- shown -->"} {
		if !strings.Contains(got, text) {
			t.Errorf("view omitted %q: %q", text, got)
		}
	}
	if app.tab().cursorLine != 6 {
		t.Errorf("cursor = %d, want first visible line", app.tab().cursorLine)
	}
	app.toggleMarkdownSource()
	if got := display(); !strings.Contains(got, "%%inline note%%") || !strings.Contains(got, "<!-- Hidden HTML block -->") {
		t.Errorf("source view: %q", got)
	}
}

func TestMarkdownCommentsStayMutedInReview(t *testing.T) {
	const text = "A %%**review note**%% and <!-- HTML note -->."
	line := &parseMarkdownSource([]string{text}, nil).lines[0]
	view := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
	runes, cells := renderedCells(view)
	if string(runes) != text {
		t.Fatalf("comment syntax changed in review: %q", runes)
	}
	for _, needle := range []string{"review note", "HTML note"} {
		index := strings.Index(text, needle)
		if !sameColor(cells[index].Fg, mdHrStyle.GetForeground()) {
			t.Errorf("review comment %q is not muted: %q", needle, view)
		}
	}
}

func TestObsidianCommentContainsCodeFence(t *testing.T) {
	const settings = "%% kanban:settings\n```\n{\"kanban-plugin\":\"board\"}\n```\n%%"
	const example = "~~~md\n%% literal example\n%%\n~~~"
	const inline = "%%hidden inline%% **Visible text**"
	app := newViewNavigationApp(t, "# Board\n\n"+inline+"\n\n"+example+"\n\n"+settings+"\n")
	display := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	rendered := display()
	if !strings.Contains(rendered, "%% literal example") || !strings.Contains(rendered, "Visible text") ||
		strings.Contains(rendered, "kanban") || strings.Contains(rendered, "hidden inline") {
		t.Fatalf("reading view = %q", rendered)
	}
	app.toggleMarkdownSource()
	if got := display(); !strings.Contains(got, "%% kanban:settings") || !strings.Contains(got, "{\"kanban-plugin\":\"board\"}") {
		t.Fatalf("source view = %q", got)
	}
}

func TestObsidianCommentsDoNotCreateReferences(t *testing.T) {
	const text = "A %%![Hidden](inline.png)\n$x$%% and ![Visible](shown.png).\n\n" +
		"%% Metadata\n![Hidden](block.png)\n\n```mermaid\ngraph LR\n```\n%%\n"
	images := markdownImageRefs(text)
	if len(images) != 1 || images[0].destination != "shown.png" {
		t.Fatalf("images in comment: %+v", images)
	}
	if got := markdownMermaidRefs(text); len(got) != 0 {
		t.Fatalf("Mermaid in comment: %+v", got)
	}
}

func TestUnclosedObsidianCommentLeavesMarkdownVisible(t *testing.T) {
	app := newViewNavigationApp(t, "%%\n\n# Heading\n\n**Bold** text.\n")
	if got := ansi.Strip(app.contentViewport.GetContent()); !strings.Contains(got, "Heading") ||
		!strings.Contains(got, "Bold text.") || !strings.Contains(got, "%%") {
		t.Fatalf("unclosed comment affected the document: %q", got)
	}
}

func TestMarkdownCommentsVisibleInReadOnlyDiff(t *testing.T) {
	const patch = "diff --git a/review.md b/review.md\n--- a/review.md\n+++ b/review.md\n" +
		"@@ -1,3 +1,3 @@\n Context\n-%%old note%%\n+<!-- new note -->\n Tail\n"
	app := patchApp(t, patch)
	app.readOnly = true
	app.rebuildContent()
	got := ansi.Strip(app.contentViewport.GetContent())
	if !strings.Contains(got, "%%old note%%") || !strings.Contains(got, "<!-- new note -->") {
		t.Fatalf("diff hides Markdown comments: %q", got)
	}
}
