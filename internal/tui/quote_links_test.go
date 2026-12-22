package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestQuotedCommentLinksToExactOccurrence(t *testing.T) {
	app := setupParallelAppWithDoc(t, "😀 **repeat** and **repeat**.\n")
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	span := app.contentLayout.textSpans[0]
	start := strings.LastIndex(span.text, "repeat")
	x, y := contentScreenPoint(app, span.left+ansi.StringWidth(span.text[:start]), span.row)
	app = pressMouse(app, x, y)
	app = releaseMouse(app, x+len("repeat"), y)
	_, layout := app.renderReviewScreen()
	if !layout.has(buttonQuoteComment) {
		t.Fatal("no comment button for selected text")
	}
	app = clickMouse(app, layout.rect(buttonQuoteComment).left, layout.rect(buttonQuoteComment).top)
	if app.modal != commentModal {
		t.Fatal("selection did not open the comment editor")
	}
	app.modalTextarea.SetValue("Second instance.")
	app.modalSubmit()
	if len(app.tab().state.Comments) != 1 {
		t.Fatal("quote comment was not saved")
	}
	comment := app.tab().state.Comments[0]
	if comment.Quote != "repeat" || comment.QuoteOffset == nil || *comment.QuoteOffset != 20 {
		t.Fatalf("saved quote = %#v", comment)
	}
	if saved := app.session.CJ.Files[app.tab().path].Comments; len(saved) != 1 || saved[0].Quote != comment.Quote {
		t.Fatalf("review JSON has no saved quote: %+v", saved)
	}
	screen, _ := app.renderReviewScreen()
	points, _ := linkCells(screen, commentNavigationURI("quote", comment.ID))
	if len(points) == 0 {
		t.Fatal("comment line label has no link to the quote")
	}
	app = clickMouse(app, points[0].X, points[0].Y)
	if app.tab().cursorOnAnnotation || app.sourceJump.quoteID != comment.ID {
		t.Fatal("quote link did not focus the selected occurrence")
	}
	if got := sourceJumpText(app.contentViewport.View()); got != "repeat" {
		t.Fatalf("jump highlighted %q", got)
	}

	screen, _ = app.renderReviewScreen()
	points, _ = linkCells(screen, commentNavigationURI("comment", comment.ID))
	// The first comment widens the gutter.  Measure the link in the new layout.
	span = app.contentLayout.textSpans[0]
	x, y = contentScreenPoint(app, span.left+ansi.StringWidth(span.text[:start]), span.row)
	gutterX, _ := contentScreenPoint(app, app.diffContentWidth()-1, span.row)
	if len(points) != 1+len("repeat") || points[0].X != x || points[0].Y != y ||
		points[len(points)-1].X != gutterX || points[len(points)-1].Y != y {
		t.Fatalf("backlink cells = %v, want selection starting at (%d,%d)", points, x, y)
	}
	app = clickMouse(app, x, y)
	if got := app.selectedCommentID(); got != comment.ID {
		t.Fatalf("backlink selected %q, want %q", got, comment.ID)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o'})
	if app.tab().cursorOnAnnotation || app.sourceJump.quoteID != comment.ID {
		t.Fatal("keyboard navigation did not return to the quote")
	}
}

func TestQuotedCommentInSplitCanCoverMultipleOldLines(t *testing.T) {
	patch := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1,2 +1,2 @@\n-before first\n-second after\n+later first\n+second final\n"
	app := patchApp(t, patch)
	app.split = true
	app.rebuildContent()
	var old []contentTextSpan
	for _, span := range app.contentLayout.textSpans {
		if span.ref.side == "old" {
			old = append(old, span)
		}
	}
	if len(old) != 2 {
		t.Fatalf("expected two old rows, got %v", old)
	}
	x, y := contentScreenPoint(app, old[0].left+len("before "), old[0].row)
	app = pressMouse(app, x, y)
	x, y = contentScreenPoint(app, old[1].left+len("second"), old[1].row)
	app = releaseMouse(app, x, y)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	app.modalTextarea.SetValue("Both old lines.")
	app.modalSubmit()
	if len(app.tab().state.Comments) != 1 {
		t.Fatal("multi-line quote was not saved")
	}
	comment := app.tab().state.Comments[0]
	if comment.Quote != "first\nsecond" || comment.StartLine != 1 || comment.EndAt() != 2 || comment.Side != "old" {
		t.Fatalf("quote = %+v", comment)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o'})
	if app.tab().cursorSide != "old" || app.tab().cursorLine != 1 || app.sourceJump.quoteID != comment.ID {
		t.Fatal("old-side quote did not return to its first line")
	}
	if got := sourceJumpText(app.contentViewport.View()); got != "firstsecond" {
		t.Fatalf("highlighted %q", got)
	}
	for _, span := range old {
		columns := app.contentLayout.columns[span.row]
		x, y := contentScreenPoint(app, columns.split-1, span.row)
		if got := app.referenceAt(x, y); got != quotedThreadsURI([]string{comment.ID}) {
			t.Fatalf("old line %d gutter link = %q", span.ref.line, got)
		}
		x, y = contentScreenPoint(app, app.contentViewport.Width()-1, span.row)
		if got := app.referenceAt(x, y); got != "" {
			t.Fatalf("opposite gutter has link %q", got)
		}
	}
}

func TestUnmatchedQuoteLeavesOriginalContext(t *testing.T) {
	app := setupParallelAppWithDoc(t, "New spelling.\n")
	comment := review.Comment{ID: "c_abcdef", StartLine: 1, EndLine: 1, Anchor: "Old spelling.", Quote: "Old", Body: "Check this."}
	app.tab().state.Comments = []review.Comment{comment}
	app.width, app.height = 100, 24
	app.recalculateLayout()
	app.rebuildContent()
	app.updateCommentSidebar()
	if !commentDrifted(app.tab(), comment) || app.navigateQuotedSource(comment.ID) {
		t.Fatal("missing quote did not drift")
	}
	if got := driftedContext(comment); !strings.Contains(got, "> Old") {
		t.Fatalf("original quote missing: %s", got)
	}
}

func TestStoryQuoteBacklinkOpensAttachmentThread(t *testing.T) {
	opened := stubOpener(t, false)
	const line = "A **key phrase**. @target.md L1:1-4 [Guide](https://example.org/guide)"
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Story: true, Content: "# Story\n\n" + line + "\n"}
	app := NewApp("target.md", AppConfig{MathRaTeX: "off", Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		if tab.attachment != nil {
			tab.doc = document.FromContent(tab.path, []byte(story.Content))
			tab.state.Comments = []review.Comment{{
				ID: "c_abcdef", StartLine: 3, EndLine: 3, Quote: "key phrase", Anchor: line,
				Body: "Clarify this phrase.",
			}}
		} else {
			tab.doc = document.FromContent(tab.path, []byte("Target source.\n"))
		}
	}
	app.width, app.height = 100, 28
	app.recalculateLayout()
	app.rebuildContent()
	if len(app.story.refs) < 2 || app.story.refs[0].uri != commentNavigationURI("comment", "c_abcdef") {
		t.Fatalf("Story references = %+v", app.story.refs)
	}
	left, top, _, _ := app.commentBounds()
	app.focused = commentPane
	app.story.setCursor(app.story.refs[0].row)
	app = pressAltKey(app, 'o')
	want := []string{
		"key phrase (C5-14)\n ↳ Clarify this phrase.",
		"@target.md L1:1-4 (C19-35)\n ↳ target.md L1:1-4",
		"Guide (C38-42)\n ↳ https://example.org/guide ↗",
	}
	if len(app.linkChoices.rows) != len(want) {
		t.Fatalf("links on Story line = %+v", app.linkChoices.rows)
	}
	menu, _, _ := app.referenceMenuContent(100, 10)
	for _, label := range want {
		if !strings.Contains(ansi.Strip(menu), label) {
			t.Fatalf("menu = %q, missing %q", ansi.Strip(menu), label)
		}
	}
	app = pressKey(app, tea.KeyDown)
	menu, _, _ = app.referenceMenuContent(100, 10)
	assertReferenceMenuReverse(t, menu, "target.md L1:1-4", "")
	app = pressKey(app, tea.KeyDown)
	menu, _, _ = app.referenceMenuContent(100, 10)
	assertReferenceMenuReverse(t, menu, "https://example.org/guide", " ↗")
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if status := openStatus(cmd); status != "Opened https://example.org/guide" || len(*opened) != 1 {
		t.Fatalf("Markdown link did not open: %q, %v", status, *opened)
	}
	points, _ := linkCells(app.story.view(true, true), app.story.refs[0].uri)
	if len(points) != 1+len("key phrase") || points[len(points)-1].X != app.story.viewport.Width()-1 {
		t.Fatalf("focused Story quote and its gutter link = %v", points)
	}
	gutter := points[len(points)-1]
	app = clickMouse(app, left+paneHorizontalPadding+gutter.X, top+gutter.Y)
	if app.tab().path != story.Path() || app.selectedCommentID() != "c_abcdef" {
		t.Fatal("Story did not navigate to the saved comment")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o'})
	if app.sourceJump.quoteID != "c_abcdef" || sourceJumpText(app.contentViewport.View()) != "key phrase" {
		t.Fatal("Story comment did not navigate back to the quote")
	}
}

func assertReferenceMenuReverse(t *testing.T, menu, target, suffix string) {
	t.Helper()
	want := " ↳ " + target + suffix
	for _, line := range uv.NewStyledString(menu).Lines(ansi.GraphemeWidth) {
		if ansi.Strip(line.Render()) != want {
			continue
		}
		start := len([]rune(" ↳ "))
		for i, cell := range line {
			reverse := cell.Style.Attrs&uv.AttrReverse != 0
			if reverse != (i >= start && i < start+len(target)) {
				t.Fatalf("unexpected reverse attribute at cell %d of %q", i, want)
			}
		}
		return
	}
	t.Fatalf("menu has no row %q", want)
}

func TestOverlappingQuotesOfferOnlyThreadsAtPointer(t *testing.T) {
	t.Parallel()
	const source = "First phrase, another word. [Guide](https://example.org/guide)"
	app := setupPrivateAppWithDoc(t, source+"\n")
	app.tab().state.Comments = []review.Comment{
		{ID: "c_aaaaaa", StartLine: 1, Anchor: source, Quote: "First phrase", Author: "First", Body: "Whole phrase."},
		{ID: "c_bbbbbb", StartLine: 1, Anchor: source, Quote: "phrase", Author: "Second", Body: "One word."},
		{ID: "c_cccccc", StartLine: 1, Anchor: source, Quote: "another", Body: "A separate quote."},
	}
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	app.updateCommentSidebar()
	app.focused, app.tab().cursorLine = contentPane, 1
	app = pressAltKey(app, 'o')
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 4 ||
		app.linkChoices.rows[3].uri != "https://example.org/guide" {
		t.Fatalf("links at cursor = %+v", app.linkChoices.rows)
	}
	app = pressKey(app, tea.KeyEscape)
	screen, _ := app.renderReviewScreen()
	uri := quotedThreadsURI([]string{"c_aaaaaa", "c_bbbbbb"})
	points, _ := linkCells(screen, uri)
	gutterX, gutterY := contentScreenPoint(app, app.diffContentWidth()-1, app.contentLayout.lineRanges[1].start)
	if len(points) > 0 && points[len(points)-1].X == gutterX {
		points = points[:len(points)-1]
	}
	if len(points) != len("phrase") {
		t.Fatalf("overlap link cells = %v", points)
	}
	x, y := points[0].X, points[0].Y
	app = clickMouse(app, x, y)
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 {
		t.Fatalf("overlap candidates = %+v", app.linkChoices.rows)
	}
	app = pressKey(app, tea.KeyDown)
	app = pressKey(app, tea.KeyEnter)
	if got := app.selectedCommentID(); got != "c_bbbbbb" {
		t.Fatalf("chose %q", got)
	}

	app = pressKey(app, 'o')
	screen, _ = app.renderReviewScreen()
	points, _ = linkCells(screen, uri)
	if len(points) == 0 {
		t.Fatal("no overlap link after return to source")
	}
	app = clickMouse(app, points[0].X, points[0].Y)
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 {
		t.Fatal("previous jump bypassed the chooser")
	}
	app = pressKey(app, tea.KeyEscape)
	app = pressAltKey(app, 'b')
	if got := app.selectedCommentID(); got != "c_bbbbbb" {
		t.Fatalf("Back restored %q, want previous thread", got)
	}
	app = pressKey(app, 'o')
	gutterX, gutterY = contentScreenPoint(app, app.diffContentWidth()-1, app.contentLayout.lineRanges[1].start)
	app = clickMouse(app, gutterX, gutterY)
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 3 {
		t.Fatalf("gutter candidates = %+v", app.linkChoices.rows)
	}
}

func TestReferenceMenuGroupsDestinationsAndSkipsHeadings(t *testing.T) {
	app := AppModel{}
	app.openDestinationList(referenceMenu{title: "Links", rows: []referenceChoice{
		{uri: "https://example.org/1", label: `Guide (C1-5)`, destination: "First"},
		{uri: "https://example.org/3", label: "L2", destination: "Other"},
		{uri: "https://example.org/2", label: `Guide (C1-5)`, destination: "Second"},
	}})
	menu, regions, _ := app.referenceMenuContent(60, 10)
	if got := ansi.Strip(menu); !strings.Contains(got, "▎ Guide (C1-5)\n ↳ First ↗\n ↳ Second ↗\nL2\n ↳ Other ↗") {
		t.Fatalf("grouped menu = %q", got)
	}
	lines := strings.Split(ansi.Strip(menu), "\n")
	var destinations []string
	for _, region := range regions {
		if region.action.pick {
			destinations = append(destinations, lines[region.rect.top])
		}
	}
	if len(destinations) != 3 || !strings.Contains(destinations[0], "First") ||
		!strings.Contains(destinations[1], "Second") || !strings.Contains(destinations[2], "Other") {
		t.Fatalf("mouse regions should cover only destinations: %q", destinations)
	}
	app.linkChoices.move(1)
	if got := app.linkChoices.rows[app.linkChoices.selected].destination; got != "Second" {
		t.Fatalf("keyboard selection = %q, want Second", got)
	}
}

func TestStoryTextSelectionCreatesQuotedComment(t *testing.T) {
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Story: true, Content: "# Story\n\nA **key phrase**.\n"}
	app := NewApp("target.md", AppConfig{MathRaTeX: "off", Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		if tab.attachment != nil {
			tab.doc = document.FromContent(tab.path, []byte(story.Content))
		} else {
			tab.doc = document.FromContent(tab.path, []byte("Target source.\n"))
		}
	}
	app.width, app.height = 100, 28
	app.recalculateLayout()
	app.rebuildContent()
	for _, span := range app.story.layout.textSpans {
		if span.ref.line != 3 {
			continue
		}
		left, top, _, _ := app.commentBounds()
		x := left + paneHorizontalPadding + span.left + len("A ")
		y := top + span.row - app.story.viewport.YOffset()
		app = pressMouse(app, x, y)
		app = releaseMouse(app, x+len("key phrase"), y)
		break
	}
	app = pressKey(app, tea.KeyEnter)
	if app.modal != commentModal || app.commentQuote.quote != "key phrase" || app.tab().path != story.Path() {
		t.Fatalf("Story selection opened modal %v at %s with quote %#v", app.modal, app.tab().path, app.commentQuote)
	}
	app.modalTextarea.SetValue("Clarify the phrase.")
	app.modalSubmit()
	if comments := app.tab().state.Comments; len(comments) != 1 || comments[0].Quote != "key phrase" || comments[0].StartLine != 3 {
		t.Fatalf("Story comments = %+v", comments)
	}
}
