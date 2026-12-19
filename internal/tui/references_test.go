package tui

import (
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestStoryReferencesKeepWalkthroughBesideSource(t *testing.T) {
	t.Chdir(t.TempDir())
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Source: "/missing/story.md", Story: true,
		Content: "# Routing\n\n- @target.md L2:2\n- @target.md L3:2-4\n- [Outside](@target.md#L10)\n"}
	app := NewApp("target.md", AppConfig{MathRaTeX: "off", Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		body := "first\nsecond\nthird\n"
		if tab.attachment != nil {
			body = story.Content
		}
		tab.doc = document.FromContent(tab.path, []byte(body))
	}
	app.width, app.height = 80, 24
	app.recalculateLayout()
	app.rebuildContent()
	if app.sidebarView != storyView || len(app.story.refs) != 3 || app.tab().path != "target.md" {
		t.Fatalf("initial view = %v, refs = %+v, file = %s", app.sidebarView, app.story.refs, app.tab().path)
	}
	for _, tc := range []struct {
		symbols icons.Set
		title   string
	}{
		{icons.Plain, "📖 Story"},
		{icons.Nerd, " Story"},
	} {
		view := app
		view.icons = tc.symbols
		if label := ansi.Strip(view.sidebarTabs()[0]); !strings.Contains(label, tc.title) {
			t.Fatalf("Story tab = %q, want %q", label, tc.title)
		}
	}
	for _, k := range []tea.KeyPressMsg{{Code: 's'}, {Code: 'n'}, {Code: 'n'}, {Code: tea.KeyEnter}} {
		app, _ = updateApp(app, k)
	}
	if app.tab().cursorLine != 3 || app.sidebarView != storyView || app.focused != contentPane {
		t.Fatal("keyboard jump did not focus the referenced line beside the story")
	}
	if got := sourceJumpText(app.contentViewport.View()); got != "hir" {
		t.Fatalf("Story jump highlighted %q", got)
	}
	app.width = 56
	app.recalculateLayout()
	app.rebuildContent()
	uri := "critty://source?column=2&line=2&path=target.md"
	cells, _ := linkCells(app.story.viewport.View(), uri)
	if len(cells) == 0 {
		t.Fatal("resized story lost its source link")
	}
	left, top, _, _ := app.commentBounds()
	point := cells[0]
	app = clickMouse(app, left+paneHorizontalPadding+point.X, top+point.Y)
	if got := sourceJumpText(app.contentViewport.View()); got != "e" {
		t.Fatalf("clicked jump highlighted %q", got)
	}
	if app.tab().cursorLine != 2 || app.sidebarView != storyView || app.focused != contentPane {
		t.Fatal("click did not focus the referenced line beside the story")
	}
	cells, _ = linkCells(app.story.viewport.View(), "@target.md#L10")
	if len(cells) == 0 {
		t.Fatal("Story lost the out-of-range link")
	}
	point = cells[0]
	x, y := left+paneHorizontalPadding+point.X, top+point.Y
	app = pressMouse(app, x, y)
	app, cmd := updateApp(app, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if !strings.Contains(footerEchoText(app), "Story reference is outside the current review.") ||
		!slices.Contains(rawMessages(cmd), "\a") || app.tab().cursorLine != 2 {
		t.Fatalf("out-of-range Story link: line=%d error=%q", app.tab().cursorLine, app.locationError)
	}
}

func TestStoryLinksUseTheDestinationPane(t *testing.T) {
	story := review.AttachedDocument{
		ID: "a_story", Name: "story.md", Story: true,
		Content: "[Jump](#destination)\n\n" + strings.Repeat("Text\n\n", 20) +
			"## Destination\n[Other file](target.md#section)\n",
	}
	app := NewApp("target.md", AppConfig{Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		body := "# Target\n\n## Section\n"
		if tab.attachment != nil {
			body = story.Content
			app.activeTab = i
		}
		tab.doc = document.FromContent(tab.path, []byte(body))
	}
	app.width, app.height = 100, 24
	app.recalculateLayout()
	app.rebuildContent()
	contentPath, contentLine := app.tab().path, app.tab().cursorLine
	line := 43

	for _, method := range []string{"click", "keyboard"} {
		app.story.setCursor(0)
		app.story.revealCursor()
		if method == "click" {
			cells, _ := linkCells(app.story.viewport.View(), "#destination")
			if len(cells) == 0 {
				t.Fatal("Story has no clickable fragment link")
			}
			left, top, _, _ := app.commentBounds()
			app = clickMouse(app, left+paneHorizontalPadding+cells[0].X, top+cells[0].Y)
		} else {
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
		}
		if app.tab().path != contentPath || app.tab().cursorLine != contentLine ||
			app.focused != commentPane || app.sidebarView != storyView ||
			app.story.sourceLine(app.story.cursor) != line || app.story.viewport.YOffset() == 0 {
			t.Fatalf("%s did not jump only in Story: Story line %d, offset %d, content %s line %d, focus %v, error %q",
				method, app.story.sourceLine(app.story.cursor), app.story.viewport.YOffset(),
				app.tab().path, app.tab().cursorLine, app.focused, app.locationError)
		}
	}

	viewStory := func() string { return app.story.view(true, true) }
	if before, after := viewStory(), app.renderStoryJumpFlash(viewStory()); before == after ||
		sameColor(sourceWordStyle(t, before, "Destination").Bg, sourceWordStyle(t, after, "Destination").Bg) {
		t.Fatal("Story did not highlight the destination")
	}
	content := app.contentViewport.View()
	if app.renderSourceJumpFlash(content, app.contentViewport.Width()) != content {
		t.Fatal("Story jump highlighted the content pane")
	}
	app, _ = updateApp(app, sourceJumpFlashExpiredMsg(app.sourceFlash.generation))
	if app.renderStoryJumpFlash(viewStory()) != viewStory() {
		t.Fatal("Story highlight did not expire")
	}

	for _, step := range []struct {
		key  rune
		line int
	}{{'b', 1}, {'f', line}} {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: step.key, Mod: tea.ModAlt})
		if app.tab().path != contentPath || app.tab().cursorLine != contentLine ||
			app.focused != commentPane || app.story.sourceLine(app.story.cursor) != step.line {
			t.Fatalf("M-%c did not navigate Story history to line %d", step.key, step.line)
		}
		if step.key == 'b' && app.story.viewport.YOffset() != 0 {
			t.Fatal("M-b did not restore the Story viewport")
		}
	}

	_, layout := app.renderReviewScreen()
	if !layout.has(buttonBack) {
		t.Fatal("Story history has no Back button")
	}
	app = clickMouse(app, layout.rect(buttonBack).left, layout.rect(buttonBack).top)
	if app.focused != commentPane || app.story.sourceLine(app.story.cursor) != 1 {
		t.Fatal("Back button did not return to the Story link")
	}
	_, layout = app.renderReviewScreen()
	if !layout.has(buttonForward) {
		t.Fatal("Story history has no Forward button")
	}
	app = clickMouse(app, layout.rect(buttonForward).left, layout.rect(buttonForward).top)
	if app.focused != commentPane || app.story.sourceLine(app.story.cursor) != line {
		t.Fatal("Forward button did not return to the Story destination")
	}

	app.story.setCursor(app.story.layout.lineRanges[line+1].start)
	app.story.revealCursor()
	app = pressKey(app, 'o')
	if app.tab().path != "target.md" || app.tab().cursorLine != 3 || app.focused != contentPane || app.sidebarView != storyView {
		t.Fatalf("cross-file Story link did not switch the content tab: %s line %d, focus %v, error %q",
			app.tab().path, app.tab().cursorLine, app.focused, app.locationError)
	}
}

func TestSourceBacklinksOpenStoryAndCommentOrigins(t *testing.T) {
	story := review.AttachedDocument{
		ID: "a_story", Name: "story.md", Source: "/missing/story.md", Story: true,
		Content: "# Story\n\nRead @target.md L2:2-4.\n[Guide @target.md L3](https://example.org).\n",
	}
	app := NewApp("target.md", AppConfig{MathRaTeX: "off", Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		if tab.attachment != nil {
			tab.doc = document.FromContent(tab.path, []byte(story.Content))
		} else {
			tab.doc = document.FromContent(tab.path, []byte("first\nsecond\nthird\n"))
		}
	}
	tab := app.tab()
	tab.state.Comments = []review.Comment{{
		ID: "c_abcdef", StartLine: 1, Body: "Read @target.md L2.",
		Replies: []review.Reply{{ID: "rp_first", Body: "See @target.md L2 and @target.md L3."}},
	}}
	tab.cursorLine = 2
	app.width, app.height = 100, 26
	app.recalculateLayout()
	app.rebuildContent()

	row := app.contentLayout.lineRanges[2].start
	x, y := contentScreenPoint(app, app.diffContentWidth()-1, row)
	app = clickMouse(app, x, y)
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 {
		t.Fatalf("source backlink choices = %+v", app.linkChoices.rows)
	}
	menu, _, _ := app.referenceMenuContent(100, 10)
	if got := ansi.Strip(menu); !strings.Contains(got, "eco (C2-4)\n ↳ story.md L3") || !strings.Contains(got, "L2\n ↳ ") {
		t.Fatalf("backlink label = %q", got)
	}
	if got := app.linkChoices.rows[1].uri; got != commentNavigationURI("comment", "c_abcdef") {
		t.Fatalf("comment destination = %q", got)
	}
	app = pressKey(app, tea.KeyEnter)
	if app.tab().path != story.Path() || app.tab().cursorLine != 3 {
		t.Fatalf("backlink opened %s:%d", app.tab().path, app.tab().cursorLine)
	}
	if got := sourceJumpText(app.contentViewport.View()); got != "@target.md L2:2-4" {
		t.Fatalf("backlink highlighted %q", got)
	}
	app = pressAltKey(app, 'b')
	if app.tab().path != "target.md" || app.tab().cursorLine != 2 {
		t.Fatal("Back did not return to the referenced source")
	}
	row = app.contentLayout.lineRanges[3].start
	x, y = contentScreenPoint(app, app.diffContentWidth()-1, row)
	app = clickMouse(app, x, y)
	if app.selectedCommentID() != "c_abcdef" {
		t.Fatal("link in a reply did not open its thread directly")
	}
}

func TestStoryMarkdownAndLineComments(t *testing.T) {
	t.Chdir(t.TempDir())
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Story: true,
		Content: "# Routing\n\nA long **description** that wraps onto more than one row.\n\n" +
			"~~~go\npackage example\n~~~\n\n| Heading | Value |\n| --- | --- |\n| Example | `code` |\n"}
	app := NewApp("target.md", AppConfig{MathRaTeX: "off", Documents: []review.AttachedDocument{story}})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		if tab.attachment != nil {
			tab.doc = document.FromContent(tab.path, []byte(story.Content))
		} else {
			tab.doc = document.FromContent(tab.path, []byte("source\n"))
		}
	}
	app.width, app.height = 64, 24
	app.recalculateLayout()
	app.rebuildContent()
	view := app.story.viewport.View()
	heading := sourceWordStyle(t, view, "Routing")
	if !sameColor(heading.Fg, markdownHeadingStyle(1).GetForeground()) || heading.Attrs&uv.AttrBold == 0 {
		t.Fatalf("H1 style = %+v", heading)
	}
	if emphasis := sourceWordStyle(t, view, "description"); emphasis.Attrs&uv.AttrBold == 0 {
		t.Fatalf("inline emphasis style = %+v", emphasis)
	}
	// Compare the actual rendered output at the same width, including fence
	// decorations, syntax highlighting, tables and wrapped source lines.
	doc := app
	doc.activeTab = 0
	if doc.tab().path != story.Path() {
		t.Fatalf("expected the Story attachment, got %s", doc.tab().path)
	}
	doc.focused = commentPane
	doc.hideLineNumbers = true
	doc.contentViewport.SetWidth(app.story.viewport.Width())
	doc.rebuildContent()
	rows := strings.Split(doc.contentViewport.GetContent(), "\n")
	want := strings.Join(rows[:len(app.story.layout.rows)], "\n")
	if got := app.story.viewport.GetContent(); got != want {
		t.Fatalf("Story and attachment highlighting differ:\n%q\n%q", got, want)
	}
	if buttons := app.story.layout.codeCopyButtons; len(buttons) != 1 || buttons[0].body != "package example\n" {
		t.Fatalf("Story code copy buttons = %+v", buttons)
	}
	focus := app.focused
	app.focused, app.sidebarView = commentPane, storyView
	app.story.setCursor(app.story.layout.codeCopyButtons[0].rect.top)
	app, cmd := pressKeyCmd(app, 'o')
	assertCopiedText(t, app, cmd, "package example\n")
	app.focused = focus
	wrapped := app.story.layout.lineRanges[3].start + 1
	if app.story.sourceLine(wrapped) != 3 {
		t.Fatalf("expected line 3 to wrap, got line %d", app.story.sourceLine(wrapped))
	}
	left, top, _, _ := app.commentBounds()
	app = clickMouse(app, left+paneHorizontalPadding, top+wrapped)
	if app.modal != commentModal || app.tab().path != story.Path() || app.tab().cursorLine != 3 {
		t.Fatalf("comment target = %v, %s:%d", app.modal, app.tab().path, app.tab().cursorLine)
	}
	app.modalTextarea.SetValue("Clarify this description.")
	app.modalSubmit()
	if comments := app.tab().state.Comments; len(comments) != 1 || comments[0].StartLine != 3 || comments[0].Scope != "line" {
		t.Fatalf("Story comments = %+v", comments)
	}
	app.stepViewHistory(false)
	left, top, _, _ = app.commentBounds()
	app = clickMouse(app, left+paneHorizontalPadding+storyGutterWidth, top)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'c'})
	if app.modal != commentModal || app.tab().path != story.Path() || app.tab().cursorLine != 1 {
		t.Fatalf("keyboard comment target = %v, %s:%d", app.modal, app.tab().path, app.tab().cursorLine)
	}
}

func TestAttachmentReferences(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("target.md", []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body string
		path       string
	}{
		{name: "wrapped prose", body: strings.Repeat("日本語 é ", 4) + "@target.md L2 and c_abcdef"},
		{name: "inline comment ID", body: "See @target.md L2 and `c_abcdef`"},
		{name: "explicit link", body: "[c_abcdef](https://example.org) @target.md L2 and c_abcdef"},
		{name: "table", body: "| File | Comment |\n| --- | --- |\n| @target.md L2 | c_abcdef |"},
		{name: "form", body: "- [ ] Check @target.md L2 and `c_abcdef` <!-- form: id=check -->"},
		{name: "plain text", body: "See @target.md L2 and c_abcdef", path: "notes.txt"},
		{name: "reStructuredText", body: "See @target.md L2 and c_abcdef", path: "notes.rst"},
		{name: "Org", body: "See @target.md L2 and c_abcdef", path: "notes.org"},
		{name: "unknown format", body: "See @target.md L2 and c_abcdef", path: "notes.unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := formTestAppWithContent(t, tc.body+"\n")
			if tc.path != "" {
				app.tab().path = "attachments/a/" + tc.path
				app.tab().resetHighlightCache()
				app.tab().ensureHighlightCache()
			}
			app.tabs[1].doc = document.FromContent("target.md", []byte("one\ntwo\n"))
			app.tabs[1].state.Comments = []review.Comment{{ID: "c_abcdef", StartLine: 2, EndLine: 2, Body: "target", Resolved: true}}
			app.width, app.height = 65, 35
			app.recalculateLayout()
			app.rebuildContent()
			attachment := app.activeTab
			for _, uri := range []string{"critty://source?line=2&path=target.md", "critty://comment?id=c_abcdef"} {
				app.activeTab = attachment
				app.focused = contentPane
				app.rebuildContent()
				cells, _ := linkCells(app.contentViewport.GetContent(), uri)
				if len(cells) == 0 {
					t.Fatalf("no link cells for %s: %q", uri, app.contentViewport.GetContent())
				}
				left, top, _, _ := app.contentBounds()
				point := cells[len(cells)-1]
				app = clickMouse(app, left+point.X, top+point.Y)
				if app.activeTab != 1 || app.tab().cursorLine != 2 {
					t.Fatalf("did not navigate from %s: tab=%d line=%d modal=%v path=%s actual=%q", uri, app.activeTab, app.tab().cursorLine, app.modal, app.sourcePath("target.md"), app.referenceAt(left+point.X, top+point.Y))
				}
				if strings.Contains(uri, "comment") && app.selectedCommentID() != "c_abcdef" {
					t.Fatal("comment reference did not select the resolved thread")
				}
			}
			for _, openingKey := range []tea.KeyPressMsg{{Code: 'o', Text: "o"}, {Code: 'o', Mod: tea.ModAlt}} {
				app.activeTab = attachment
				app.tab().cursorLine = 1
				if tc.name == "table" {
					app.tab().cursorLine = 3
				}
				app.focused = contentPane
				app.rebuildContent()
				app, _ = updateApp(app, openingKey)
				if app.modal != referenceMenuModal || len(app.linkChoices.rows) < 2 {
					t.Fatalf("%s choices = %+v", openingKey.String(), app.linkChoices.rows)
				}
				app = pressKey(app, tea.KeyEnter)
				if app.activeTab != 1 || app.tab().cursorLine != 2 {
					t.Fatalf("%s did not reach the first reference on the line", openingKey.String())
				}
			}
		})
	}
}

func TestMarkdownCodeKeepsFileReferencesLiteral(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("target.md", []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const literal = "@target.md#L1"
	const active = "@target.md#L2"
	const literalURI = "critty://source?line=1&path=target.md"
	const activeURI = "critty://source?line=2&path=target.md"
	for _, tt := range []struct {
		name, body string
		codeLine   int
	}{
		{"inline", "`" + literal + "` and " + active, 1},
		{"fenced", "```text\n" + literal + "\n```\n\n" + active, 2},
		{"indented", "    " + literal + "\n\n" + active, 1},
		{"multiline span", "``begin\n" + literal + "``\n\n" + active, 2},
		{"form label", "- [ ] `" + literal + "` and " + active + " <!-- form: id=check -->", 1},
		{"multiline form label", "- [ ] ``begin\n      " + literal + "`` and " + active + " <!-- form: id=check -->", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, _ := formTestAppWithContent(t, tt.body+"\n")
			app.tabs[1].doc = document.FromContent("target.md", []byte("one\ntwo\n"))
			app.width, app.height = 90, 30
			app.recalculateLayout()
			checkLinks := func(rendered string) {
				t.Helper()
				literalCells, _ := linkCells(rendered, literalURI)
				activeCells, _ := linkCells(rendered, activeURI)
				if len(literalCells) != 0 || len(activeCells) == 0 || !strings.Contains(ansi.Strip(rendered), literal) {
					t.Fatalf("code link cells = %d, prose link cells = %d in %q", len(literalCells), len(activeCells), ansi.Strip(rendered))
				}
			}
			for _, source := range []bool{false, true} {
				app.tab().markdownSourceView = source
				app.rebuildContent()
				checkLinks(app.contentViewport.GetContent())
				for _, choice := range app.markdownDestinations(tt.codeLine, false) {
					if choice.uri == literalURI {
						t.Fatal("code appeared in the keyboard link menu")
					}
				}
			}
			checkLinks(app.renderCommentContent("Tester", tt.body, "", 90))
			backlinks := app.explicitBacklinks(&app.tabs[1])
			if len(backlinks[lineRef{line: 1}]) != 0 || len(backlinks[lineRef{line: 2}]) == 0 {
				t.Fatalf("incorrect backlinks: %+v", backlinks)
			}
		})
	}
}

func TestMarkdownSourceDestination(t *testing.T) {
	const destination = "@target.md#L2:2-3"
	for _, mouse := range []bool{false, true} {
		app, _ := formTestAppWithContent(t, "[`sample thread`]("+destination+")\n")
		app.tabs[1].doc = document.FromContent("target.md", []byte("one\ntwo\n"))
		if mouse {
			cells, _ := linkCells(app.contentViewport.GetContent(), destination)
			if len(cells) == 0 {
				t.Fatal("Markdown link label is not clickable")
			}
			left, top, _, _ := app.contentBounds()
			app = clickMouse(app, left+cells[0].X, top+cells[0].Y)
		} else {
			app = pressKey(app, 'o')
		}
		if app.tab().path != "target.md" || app.tab().cursorLine != 2 || app.modal != noModal {
			t.Fatalf("mouse=%v: path=%q line=%d modal=%v", mouse, app.tab().path, app.tab().cursorLine, app.modal)
		}
		if got := sourceJumpText(app.contentViewport.View()); got != "wo" {
			t.Fatalf("mouse=%v: highlighted %q", mouse, got)
		}
	}
}

func TestMissingMarkdownSourceDestination(t *testing.T) {
	app, _ := formTestAppWithContent(t, "[missing](@missing.md#L2)\n")
	app, cmd := pressKeyCmd(app, 'o')
	if !strings.Contains(ansi.Strip(app.View().Content), "File does not exist on disk.") {
		t.Fatalf("missing file error = %q", app.locationError)
	}
	if raws := rawMessages(cmd); !slices.Contains(raws, "\a") {
		t.Fatalf("missing file did not emit BEL: %q", raws)
	}
}

func TestReviewReferenceHistory(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("target.md", []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, reference := range []string{"@target.md L2", "c_abcdef"} {
		t.Run(reference, func(t *testing.T) {
			app, _ := formTestAppWithContent(t, strings.Repeat("Context\n", 30)+reference+"\n"+strings.Repeat("Context\n", 40))
			app.tabs[1].doc = document.FromContent("target.md", []byte("one\ntwo\n"))
			app.tabs[1].state.Comments = []review.Comment{{ID: "c_abcdef", StartLine: 2, EndLine: 2, Body: "Check this."}}
			attachment := app.activeTab
			app.tab().cursorLine = 31
			app.contentViewport.SetYOffset(20)
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
			if app.activeTab != 1 || app.tab().cursorLine != 2 {
				t.Fatal("reference did not reach its target")
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
			if app.activeTab != attachment || app.tab().cursorLine != 31 || app.contentViewport.YOffset() != 20 {
				t.Fatalf("Back lost the summary position: tab=%d line=%d offset=%d", app.activeTab, app.tab().cursorLine, app.contentViewport.YOffset())
			}
			// Navigation must retain current review data, including a moved thread.
			app.tabs[1].doc = document.FromContent("target.md", []byte("changed\none\ntwo\n"))
			app.tabs[1].state = &fileReview{Comments: []review.Comment{{ID: "c_abcdef", StartLine: 3, EndLine: 3, Body: "Updated.", Resolved: true}}}
			_, layout := app.renderReviewScreen()
			if !layout.has(buttonForward) {
				t.Fatal("Forward button missing")
			}
			app = clickMouse(app, layout.rect(buttonForward).left, layout.rect(buttonForward).top)
			if app.activeTab != 1 || app.tab().doc.Lines[0] != "changed" || !app.tab().state.Comments[0].Resolved {
				t.Fatal("Forward restored stale review data")
			}
			if reference == "c_abcdef" && (app.selectedCommentID() != "c_abcdef" || app.tab().cursorLine != 3) {
				t.Fatal("Forward did not restore the moved thread")
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
			if app.activeTab != attachment {
				t.Fatal("Alt+Left did not return to the summary")
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
			if app.activeTab != 1 {
				t.Fatal("Alt+f did not return to the target")
			}
			_, layout = app.renderReviewScreen()
			if !layout.has(buttonBack) {
				t.Fatal("Back button missing")
			}
			app = clickMouse(app, layout.rect(buttonBack).left, layout.rect(buttonBack).top)
			if app.activeTab != attachment {
				t.Fatal("Back click did not return to the summary")
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
			if len(app.browsing.forward) != 0 {
				t.Fatal("a new reference did not clear Forward history")
			}
		})
	}
}

func TestReviewReferenceHistorySameTabAndRemovedTarget(t *testing.T) {
	app, _ := formTestAppWithContent(t, "Summary\nDetails\n")
	path := app.tab().path
	app.focusSource(sourceLocation{path: path, line: 2})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	if app.tab().cursorLine != 1 {
		t.Fatal("Back did not restore the position before a same-tab jump")
	}
	if app.focusSource(sourceLocation{path: path, line: 99}) || len(app.browsing.forward) != 1 {
		t.Fatal("failed navigation changed history")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
	app.focusSource(sourceLocation{path: "target.md", line: 1})
	app.tabs = app.tabs[1:]
	app.activeTab = 0
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	if app.tab().path != "target.md" || len(app.browsing.back) != 0 {
		t.Fatal("Back restored a removed review tab")
	}
}

func TestAttachmentReferenceOutsideReview(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("other.go", []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app, _ := formTestAppWithContent(t, "@other.go L2\n")
	app.openReferenceAtCursor()
	if app.modal != openSourceModal || app.pendingLocation.path != "other.go" || app.pendingLocation.line != 2 {
		t.Fatal("reference outside the review did not offer the source editor")
	}
}

func TestSourceAttachmentKeepsHighlightingWithoutLinks(t *testing.T) {
	const source = "package main\nvar address = \"https://example.org\"\n// @target.md L2 c_abcdef https://example.org\n"
	app, _ := formTestAppWithContent(t, source)
	tab := app.tab()
	tab.path = "attachments/a/example.go"
	tab.attachment.Source = "/missing/example.go"
	tab.resetHighlightCache()
	tab.ensureHighlightCache()
	app.tabs[1].state.Comments = []review.Comment{{ID: "c_abcdef", StartLine: 2, Body: "target"}}
	app.rebuildContent()
	styled := documentDisplayLine(tab, 1, tab.doc.Lines[1])
	if styled == ansi.Strip(styled) || !strings.Contains(app.contentViewport.GetContent(), styled) {
		t.Fatal("source attachment lost syntax highlighting")
	}
	if spans := app.documentLinkSpans(3, false); len(spans) != 0 {
		t.Fatalf("source comment has reference links: %+v", spans)
	}
	for _, line := range []int{2, 3} {
		tab.cursorLine = line
		if cmd := app.openReferenceAtCursor(); cmd != nil || app.activeTab != 0 {
			t.Fatalf("source line %d activated a link", line)
		}
	}
}

func TestAttachmentReferenceSourceRanges(t *testing.T) {
	t.Chdir(t.TempDir())
	path := "日本 file_(x).go"
	if err := os.WriteFile(path, []byte("source\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ref := "@" + escapeReferencePath(path) + " L1"
	app, _ := formTestAppWithContent(t, "before "+ref+" after @missing.go c_000000\n")
	app.tab().markdownSourceView = true
	app.rebuildContent()
	spans := app.documentLinkSpans(1, false)
	if len(spans) != 1 {
		t.Fatalf("spans=%+v", spans)
	}
	location, ok := sourceLink(spans[0].uri)
	if !ok || location.path != path || location.line != 1 {
		t.Fatalf("location=%+v", location)
	}
	canvas := lipgloss.NewCanvas(100, 10)
	canvas.Compose(lipgloss.NewLayer(app.contentViewport.GetContent()))
	var label strings.Builder
	for y := range 10 {
		for x := range 100 {
			cell := canvas.CellAt(x, y)
			if cell != nil && cell.Link.URL != "" {
				if cell.Link.URL != spans[0].uri {
					t.Fatalf("unexpected link: %s", cell.Link.URL)
				}
				label.WriteString(cell.Content)
			}
		}
	}
	if label.String() != ref {
		t.Fatalf("linked text=%q, want %q", label.String(), ref)
	}
}

func TestCopyReferenceAndYank(t *testing.T) {
	app := setupAppWithDoc(t, "one\ntwo\n")
	app.tab().path = "dir/日本 file\\(x).go"
	app.tab().cursorLine = 2
	app = pressKey(app, '@')
	want := `@dir/日本\ file\\\(x\).go#L2`
	if len(app.killRing.entries) != 1 || app.killRing.entries[0] != want {
		t.Fatalf("ring = %#v, want %q", app.killRing.entries, want)
	}
	app.tab().state.Comments = []review.Comment{{ID: "c_abcdef", Scope: "file", Body: "thread"}}
	app.focused = commentPane
	app.updateCommentSidebar()
	app = pressKey(app, '@')
	app = pressKey(app, '@')
	if len(app.killRing.entries) != 3 || app.killRing.entries[0] != "c_abcdef" || app.killRing.entries[1] != "c_abcdef" {
		t.Fatalf("copies should be separate entries: %#v", app.killRing.entries)
	}
	app.modal = replyModal
	app.modalTextarea.Focus()
	editorControl(&app, 'y')
	if app.modalTextarea.Value() != "c_abcdef" {
		t.Fatalf("yank = %q", app.modalTextarea.Value())
	}
	editorMeta(&app, 'y')
	editorMeta(&app, 'y')
	if app.modalTextarea.Value() != want {
		t.Fatalf("rotated yank = %q", app.modalTextarea.Value())
	}
	before := len(app.killRing.entries)
	editorMeta(&app, 'w')
	if len(app.killRing.entries) != before {
		t.Fatal("copy shortcut ran inside editor")
	}
}

func TestCopySourceReferenceWithoutNewSideLine(t *testing.T) {
	for _, old := range []bool{false, true} {
		app := setupAppWithDoc(t, "one\n")
		app.tab().path = "file.go"
		app.tab().cursorLine = 0
		if old {
			app.tab().cursorLine, app.tab().cursorSide = 1, "old"
		}
		app = pressKey(app, '@')
		if app.killRing.entries[0] != "@file.go" {
			t.Fatalf("invalid new-side line copied: %q", app.killRing.entries[0])
		}
	}
}

func TestCommentReferenceNavigation(t *testing.T) {
	for _, scope := range []string{"line", "file"} {
		t.Run(scope, func(t *testing.T) {
			app := setupAppWithDoc(t, "source\n")
			second := setupAppWithDoc(t, "target\n")
			app.tabs = append(app.tabs, second.tabs[0])
			app.multiFile = true
			app.tabs[1].state.Comments = []review.Comment{{ID: "c_abcdef", Scope: scope, StartLine: 1, EndLine: 1, Body: "target", Resolved: true}}
			body := "see `c_abcdef` and c_000000 and xc_abcdef and c_abcdef0"
			rendered := app.linkReferences(body, nil)
			if ansi.Strip(rendered) != body || strings.Count(rendered, "critty://comment") != 1 {
				t.Fatalf("unexpected reference rendering: %q", rendered)
			}
			app.viewMode = true
			if !app.navigateCommentReference("critty://comment?id=c_abcdef") {
				t.Fatal("reference did not navigate")
			}
			if app.activeTab != 1 || app.viewMode || app.selectedCommentID() != "c_abcdef" || !app.tab().state.Comments[0].Resolved {
				t.Fatal("reference did not focus the resolved target")
			}
			app = pressKey(app, '@')
			if app.killRing.entries[0] != "c_abcdef" {
				t.Fatal("focused inline thread did not copy its ID")
			}
		})
	}
}

func TestRenderedCommentReferenceClick(t *testing.T) {
	app := setupAppWithDoc(t, strings.Repeat("line\n", 20))
	app.width, app.height = 100, 35
	app.recalculateLayout()
	app.tab().state.Comments = []review.Comment{
		{ID: "c_123456", StartLine: 1, EndLine: 1, Body: "source", Replies: []review.Reply{{Body: "see `c_abcdef`"}}},
		{ID: "c_abcdef", StartLine: 15, EndLine: 15, Body: "target", Resolved: true},
	}
	app.tab().cursorLine, app.tab().cursorOnAnnotation = 1, true
	app.rebuildContent()
	app.updateCommentSidebar()
	screen, _ := app.renderReviewScreen()
	canvas := lipgloss.NewCanvas(app.width, app.height)
	canvas.Compose(lipgloss.NewLayer(screen))
	for y := 0; y < app.height; y++ {
		for x := 0; x < app.contentViewport.Width(); x++ {
			cell := canvas.CellAt(x, y)
			if cell == nil {
				continue
			}
			u, err := url.Parse(cell.Link.URL)
			if err != nil || u.Host != "comment" {
				continue
			}
			app, cmd := clickMouseCmd(app, x, y)
			if cmd != nil || app.selectedCommentID() != "c_abcdef" {
				t.Fatal("rendered thread reference did not navigate")
			}
			return
		}
	}
	t.Fatal("thread reference was not rendered")
}

func TestAmbiguousCommentReference(t *testing.T) {
	app := setupAppWithDoc(t, "one\n")
	second := setupAppWithDoc(t, "two\n")
	app.tabs = append(app.tabs, second.tabs[0])
	for i := range app.tabs {
		app.tabs[i].state.Comments = []review.Comment{{ID: "c_abcdef", Scope: "file", Body: "same ID"}}
	}
	if app.linkReferences("c_abcdef", nil) != "c_abcdef" || app.navigateCommentReference("critty://comment?id=c_abcdef") {
		t.Fatal("ambiguous reference must not select an arbitrary thread")
	}
}

func TestFileReferenceSyntax(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, path := range []string{"file", "file.ext", "file#L40"} {
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewApp("file", AppConfig{})
	for _, tt := range []struct {
		body   string
		line   int
		linked bool
	}{
		{"@file", 0, true},
		{"@file.ext L40にある通り、...", 40, true},
		{"@file.ext#L40にある通り、...", 40, true},
		{`@file\#L40`, 0, true},
		{"@file L40-45", 40, true},
		{"text @file  L999999x", 999999, true},
		{"@file\nL40", 0, true},
		{"@file\tL40", 0, true},
		{"@file\u3000L40", 0, true},
		{"@file。", 0, true},
		{"参照。@file.ext L40", 40, true},
		{"→@file", 0, true},
		{"(@file)", 0, true},
		{`\@file`, 0, false},
		{"@file L0", 0, false},
		{"@file#L0", 0, false},
		{"@file L9999999999999999999999999999", 0, false},
		{"name@file.ext", 0, false},
		{"@missing L40", 0, false},
		{"@. L40", 0, false},
	} {
		t.Run(tt.body, func(t *testing.T) {
			rendered := app.linkReferences(tt.body, nil)
			if ansi.Strip(rendered) != tt.body {
				t.Fatalf("reference rendering changed text: %q", rendered)
			}
			canvas := lipgloss.NewCanvas(100, 5)
			canvas.Compose(lipgloss.NewLayer(rendered))
			var found bool
			for y := 0; y < 5; y++ {
				for x := 0; x < 100; x++ {
					cell := canvas.CellAt(x, y)
					if cell == nil {
						continue
					}
					location, ok := sourceLink(cell.Link.URL)
					if ok {
						found = true
						if location.line != tt.line {
							t.Fatalf("line = %d", location.line)
						}
					}
					if cell.Content == "に" || cell.Content == "-" {
						if cell.Link.URL != "" {
							t.Fatalf("suffix is linked: %q", cell.Content)
						}
					}
				}
			}
			if found != tt.linked {
				t.Fatalf("linked = %v, want %v", found, tt.linked)
			}
		})
	}
}

func TestRenderedReplyReferenceClick(t *testing.T) {
	app := setupAppWithDoc(t, strings.Repeat("line\n", 20))
	app.width, app.height = 100, 35
	app.recalculateLayout()
	app.tab().state.Comments = []review.Comment{{
		ID: "c_test", StartLine: 1, EndLine: 1, Author: "Tester", Body: "original",
		Replies: []review.Reply{{ID: "r_test", Author: "Codex", Body: "日本語 " + strings.Repeat("text ", 5) + "@" + app.tab().path + " L15に追加しました。"}},
	}}
	app.tab().cursorLine, app.tab().cursorOnAnnotation = 1, true
	app.rebuildContent()
	app.updateCommentSidebar()
	// The absolute path is intentionally long enough to wrap.
	screen, _ := app.renderReviewScreen()
	canvas := lipgloss.NewCanvas(app.width, app.height)
	canvas.Compose(lipgloss.NewLayer(screen))
	linkedRows := make(map[int]bool)
	var clickX, clickY int
	for y := 0; y < app.height; y++ {
		for x := 0; x < app.contentViewport.Width(); x++ {
			cell := canvas.CellAt(x, y)
			if cell == nil {
				continue
			}
			if location, ok := sourceLink(cell.Link.URL); ok && location.line == 15 {
				linkedRows[y] = true
				clickX, clickY = x, y
			}
		}
	}
	if len(linkedRows) < 2 {
		t.Fatalf("wrapped link spans %d rows", len(linkedRows))
	}
	app, cmd := clickMouseCmd(app, clickX, clickY)
	if cmd == nil || !app.sourceFlash.matches(app.tab()) || app.modal != noModal || app.tab().cursorLine != 15 || app.tab().cursorOnAnnotation {
		t.Fatal("click on wrapped reply reference did not navigate and flash the destination")
	}
	app.modal = helpModal
	_, cmd = updateApp(app, tea.MouseClickMsg{X: clickX, Y: clickY, Button: tea.MouseLeft})
	if cmd != nil {
		t.Fatal("background link activated under modal")
	}
}

func TestEscapedFileReferences(t *testing.T) {
	t.Chdir(t.TempDir())
	app := NewApp("file", AppConfig{})
	for _, tt := range []struct{ path, reference string }{
		{"my file.md", `@my\ file.md L40にある通り`},
		{`back\slash.go`, `@back\\slash.go L40-45`},
		{"file(@name).go", `@file\(\@name\).go L40`},
		{"日本.md", `@\日\本.md L40`},
		{"日本.md", `@日本.md L40`},
		{"__init__.py", `@\_\_init\_\_.py L40`},
		{"__init__.py", `@__init__.py L40`},
	} {
		t.Run(tt.path, func(t *testing.T) {
			if err := os.WriteFile(tt.path, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			rendered := app.linkReferences(tt.reference, nil)
			if ansi.Strip(rendered) != tt.reference {
				t.Fatal("display must preserve escapes as written")
			}
			canvas := lipgloss.NewCanvas(100, 1)
			canvas.Compose(lipgloss.NewLayer(rendered))
			cell := canvas.CellAt(0, 0)
			location, ok := sourceLink(cell.Link.URL)
			if !ok || location.path != tt.path || location.line != 40 {
				t.Fatalf("location = %#v, linked = %v", location, ok)
			}
		})
	}
	if err := os.WriteFile("prefix", []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"@prefix\\", "@prefix\\\nnext"} {
		if strings.Contains(app.linkReferences(body, nil), "critty://") {
			t.Fatal("incomplete escape linked a shorter filename")
		}
	}
}

func TestAttachmentNameReferences(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("sample.md", []byte("project\n"), 0600); err != nil {
		t.Fatal(err)
	}
	docs := []review.AttachedDocument{
		{ID: "a_summary", Source: "/scratch/r1/summary.md", Name: "summary.md", Content: "See @@sample.md#L2 and [two](@@r1/sample.md#L2), not @sample.md.\n"},
		{ID: "a_sample", Source: "/scratch/r1/sample.md", Name: "sample.md", Content: "one\ntwo\n"},
		{ID: "a_note1", Source: "/scratch/r1/note.md", Name: "note.md", Content: "x\n"},
		{ID: "a_note2", Source: "/scratch/r2/note.md", Name: "note.md", Content: "x\n"},
	}
	app := NewCodeReviewApp([]gitpkg.FileChange{{Path: "sample.md", Status: gitpkg.StatusModified}}, "HEAD", AppConfig{Documents: docs, Staged: true, Project: "project"})
	for _, tt := range []struct{ body, want string }{
		{"@@sample.md#L2", docs[1].Path()},
		{"(@@r1/sample.md)", docs[1].Path()},
		{"@@r2/note.md", docs[3].Path()},
		{"@sample.md", "sample.md"},
		{"@@note.md", ""},
		{"@@ample.md", ""},
		{"@@/sample.md", ""},
		{`\@@sample.md`, "sample.md"},
		{"@summary.md", ""},
	} {
		spans := app.referenceSpans(tt.body)
		if tt.want == "" {
			if len(spans) != 0 {
				t.Errorf("%s linked to %s", tt.body, spans[0].uri)
			}
			continue
		}
		if len(spans) != 1 {
			t.Errorf("%s did not become a link", tt.body)
			continue
		}
		if location, ok := sourceLink(spans[0].uri); !ok || location.path != tt.want {
			t.Errorf("%s: location = %#v, linked = %v", tt.body, location, ok)
		}
		if label := tt.body[spans[0].start:spans[0].end]; !strings.HasPrefix(label, "@") || strings.ContainsAny(label, "()") {
			t.Errorf("%s: link covers %q", tt.body, label)
		}
	}
	if location, ok := app.linkedSource("@@sample.md#L2"); !ok || location.path != docs[1].Path() || location.line != 2 {
		t.Fatalf("link destination = %#v, linked = %v", location, ok)
	}
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.doc, tab.state = document.FromContent(tab.path, []byte("project one\nproject two\n")), &fileReview{}
		if tab.attachment != nil {
			tab.doc = document.FromContent(tab.path, []byte(tab.attachment.Content))
		}
	}
	index := func(path string) int {
		return slices.IndexFunc(app.tabs, func(tab FileTab) bool { return tab.path == path })
	}
	// The changed project file and the attachment share a file name.
	for reference, want := range map[string]string{"@@sample.md#L2": docs[1].Path(), "@sample.md#L2": "sample.md"} {
		app.activeTab = index(docs[0].Path())
		spans := app.referenceSpans(reference)
		if len(spans) != 1 {
			t.Fatalf("%s did not become a link", reference)
		}
		if cmd, ok := app.activateReference(spans[0].uri); cmd != nil || !ok || app.tab().path != want || app.tab().cursorLine != 2 {
			t.Fatalf("%s opened %s line %d, want %s line 2", reference, app.tab().path, app.tab().cursorLine, want)
		}
	}
	app.activeTab = index(docs[0].Path())
	if cmd, ok := app.activateReference("@@sample.md#L2"); cmd != nil || !ok || app.tab().path != docs[1].Path() {
		t.Fatal("link destination did not open the attachment")
	}
	app.focused = contentPane
	app.activeTab = index(docs[1].Path())
	app.tab().selecting, app.tab().selectAnchor, app.tab().cursorLine = true, 1, 2
	app.copyReference()
	if got := app.killRing.current(); got != "@@sample.md#L1-L2" {
		t.Fatalf("copied attachment range = %q", got)
	}
	if location, ok := app.linkedSource(app.killRing.current()); !ok || location.path != docs[1].Path() || location.line != 1 || location.endLine != 2 {
		t.Fatalf("attachment range = %+v, valid %t", location, ok)
	}
	app.tab().selecting = false
	for path, want := range map[string]string{docs[1].Path(): "@@sample.md#L2", docs[3].Path(): "@@r2/note.md#L1"} {
		app.activeTab = index(path)
		app.tab().cursorLine = max(1, app.tab().cursorLine)
		app.copyReference()
		if notice := app.notice.text; !strings.HasSuffix(notice, ": "+want) {
			t.Errorf("copied %q, want %s", notice, want)
		}
	}
}

func TestEscapeReferencePath(t *testing.T) {
	for _, tt := range []struct{ path, want string }{
		{"dir/x_test.go", "dir/x_test.go"},
		{"__init__.py", `\_\_init\_\_.py`},
		{"src/_private/foo_.txt", `src/\_private/foo\_.txt`},
		{"my _file", `my\ \_file`},
		{"日本_語.md", "日本_語.md"},
		{"日本 語（1）.md", `日本\ 語\（1\）.md`},
		{"a*b`c[d].go", `a\*b\` + "`" + `c\[d\].go`},
		{"全角\u3000空白", `全角\` + "\u3000" + `空白`},
	} {
		if got := escapeReferencePath(tt.path); got != tt.want {
			t.Errorf("escape(%q) = %q, want %q", tt.path, got, tt.want)
		}
		if got := unescapeReferencePath(escapeReferencePath(tt.path)); got != tt.path {
			t.Errorf("round trip of %q = %q", tt.path, got)
		}
	}
}

func TestFileReferenceFollowedByProse(t *testing.T) {
	t.Chdir(t.TempDir())
	app := NewApp("file", AppConfig{})
	for _, path := range []string{"日本.md", "main.go"} {
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ body, path string }{
		{"@日本.mdを見て", "日本.md"},
		{"@main.goを参照。", "main.go"},
		{"@main.go L3の後", "main.go"},
		{"@main.goの L3", "main.go"},
		{"@missing.goを参照", ""},
	} {
		rendered := app.linkReferences(tt.body, nil)
		if ansi.Strip(rendered) != tt.body {
			t.Fatalf("rendering changed text: %q", rendered)
		}
		canvas := lipgloss.NewCanvas(40, 1)
		canvas.Compose(lipgloss.NewLayer(rendered))
		var linked string
		for x := 0; x < 40; x++ {
			cell := canvas.CellAt(x, 0)
			if cell == nil || cell.Link.URL == "" {
				continue
			}
			location, ok := sourceLink(cell.Link.URL)
			if !ok || location.path != tt.path {
				t.Fatalf("%q linked %#v", tt.body, location)
			}
			linked += cell.Content
		}
		want := ""
		if tt.path != "" {
			want = "@" + tt.path
			if strings.Contains(tt.body, " L3の") {
				want += " L3"
			}
		}
		if linked != want {
			t.Errorf("%q linked text = %q, want %q", tt.body, linked, want)
		}
	}
}

func sourceJumpText(content string) string {
	runes, styles := renderedCells(content)
	var text strings.Builder
	for i, r := range runes {
		if sameColor(styles[i].Bg, sourceJumpColumnStyle().GetBackground()) {
			text.WriteRune(r)
		}
	}
	return text.String()
}

func TestColumnReferenceSyntax(t *testing.T) {
	app := setupAppWithDoc(t, "source\n")
	path := app.tab().path
	for _, tc := range []struct {
		suffix, linked string
		start, end     int
	}{
		{" L30:20", " L30:20", 20, 20},
		{" L30:20-21を参照", " L30:20-21", 20, 21},
		{"#L30:20-21を参照", "#L30:20-21", 20, 21},
		{" L30-31", " L30", 0, 0},
		{" L30:0", "", 0, 0},
		{" L30:21-20", "", 0, 0},
		{" L30:20-9999999999999999999999999", "", 0, 0},
	} {
		label := "@" + escapeReferencePath(path) + tc.suffix
		spans := app.referenceSpans(label)
		if tc.linked == "" {
			if len(spans) != 0 {
				t.Errorf("%q unexpectedly linked", label)
			}
			continue
		}
		if len(spans) != 1 || label[spans[0].start:spans[0].end] != "@"+escapeReferencePath(path)+tc.linked {
			t.Fatalf("spans for %q = %+v", label, spans)
		}
		want := sourceLocation{path: path, line: 30, column: tc.start, endColumn: tc.end}
		if got, ok := sourceLink(spans[0].uri); !ok || got != want {
			t.Errorf("location for %q = %+v, want %+v", label, got, want)
		}
	}
}

func TestLineRangeReference(t *testing.T) {
	app := setupAppWithDoc(t, "first\nsecond\nthird\nfourth\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 25})
	path := app.tab().path
	reference := "@" + escapeReferencePath(path) + "#L2-L3"
	want := sourceLocation{path: path, line: 2, endLine: 3}
	for _, suffix := range []string{"", "を参照"} {
		spans := app.referenceSpans(reference + suffix)
		if len(spans) != 1 || spans[0].end != len(reference) {
			t.Fatalf("range reference spans = %+v", spans)
		}
		if got, ok := sourceLink(spans[0].uri); !ok || got != want {
			t.Fatalf("location = %+v, valid %t; want %+v", got, ok, want)
		}
		if got := app.linkDestinationLabel(spans[0].uri); !strings.HasSuffix(got, " L2-L3") {
			t.Fatalf("range destination = %q", got)
		}
	}
	if got, ok := sourceLink(reference); !ok || got != want {
		t.Fatalf("Markdown destination = %+v, valid %t", got, ok)
	}
	for _, suffix := range []string{"#L2-L1", "#L0-L3", "#L1-L9999999999999999999999999"} {
		if spans := app.referenceSpans("@" + escapeReferencePath(path) + suffix); len(spans) != 0 {
			t.Fatalf("invalid range %s linked: %+v", suffix, spans)
		}
	}
	if cmd, ok := app.activateReference(reference); cmd != nil || !ok || app.tab().cursorLine != 2 || app.sourceFlash.endLine != 3 {
		t.Fatalf("range jump: line %d, flash %+v, linked %t", app.tab().cursorLine, app.sourceFlash, ok)
	}
	left, top, _, _ := app.contentBounds()
	rows := strings.Split(app.View().Content, "\n")
	for line := 1; line <= 4; line++ {
		y := top + app.contentLayout.lineRanges[line].start - app.contentViewport.YOffset()
		cell := terminalRowCells(rows[y], 0)[left+app.contentLayout.gutter]
		if got := sameColor(cell.Style.Bg, app.sourceFlash.background()); got != (line >= 2 && line <= 3) {
			t.Fatalf("line %d jump flash = %t", line, got)
		}
	}
}

func TestColumnReferenceHighlightsRenderedText(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		line, start, end   int
		width, height      int
	}{
		{name: "graphemes and tab", source: "A界é\tEnd\n", want: "界é    ", line: 1, start: 2, end: 4},
		{name: "Markdown table", source: "| First | Second |\n| --- | --- |\n| alpha | **beta** |\n", want: "et", line: 3, start: 14, end: 15},
		{name: "horizontally scrolled table",
			source: strings.Repeat("| Wide cell ", 8) + "| Last |\n" + strings.Repeat("| --- ", 9) + "|\n" +
				strings.Repeat("| filler ", 8) + "| target |\n",
			want: "target", line: 3, start: 75, end: 80, width: 65, height: 15},
		{name: "Markdown emphasis", source: "A **bold** item.\n", want: "ol", line: 1, start: 6, end: 7},
		{name: "wrapped offscreen", source: strings.Repeat("prefix words ", 40) + "**target** " + strings.Repeat("suffix words ", 40) + "\n",
			want: "target", line: 1, start: 523, end: 528, width: 58, height: 12},
		{name: "end beyond line", source: "abc\n", want: "bc", line: 1, start: 2, end: 10},
		{name: "start beyond line", source: "abc\n", line: 1, start: 4, end: 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := formTestAppWithContent(t, tc.source)
			if tc.width > 0 {
				app.width, app.height = tc.width, tc.height
				app.recalculateLayout()
			}
			location := sourceLocation{path: app.tab().path, line: tc.line, column: tc.start, endColumn: tc.end}
			app.navigateSource(location)
			if app.tab().cursorLine != tc.line || app.textSelection.active || app.tab().selecting {
				t.Fatal("jump did not place the cursor, or started a selection")
			}
			if got := sourceJumpText(app.contentViewport.View()); got != tc.want {
				t.Fatalf("visible highlight = %q, want %q", got, tc.want)
			}
			if tc.name == "wrapped offscreen" {
				row := app.sourceJump.target.top - app.contentViewport.YOffset()
				if row != lineJumpRow(&app) {
					t.Fatalf("wrapped target appeared on pane row %d", row)
				}
			}
		})
	}
}

func TestColumnReferenceHighlightsNewSideInSplit(t *testing.T) {
	patch := "diff --git a/f.md b/f.md\n--- a/f.md\n+++ b/f.md\n@@ -1 +1 @@\n-A **old** item.\n+A **new** item.\n"
	app := patchApp(t, patch)
	app.split = true
	app.navigateSource(sourceLocation{path: app.tab().path, line: 1, column: 5, endColumn: 7})
	if got := sourceJumpText(app.contentViewport.View()); got != "new" {
		t.Fatalf("Split jump highlighted %q", got)
	}
}

func TestColumnReferenceHighlightLastsUntilLeavingLine(t *testing.T) {
	app, _ := formTestAppWithContent(t, "First line.\nSecond line.\n")
	app.navigateSource(sourceLocation{path: app.tab().path, line: 1, column: 1, endColumn: 5})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	if got := sourceJumpText(app.contentViewport.View()); got != "First" {
		t.Fatalf("resize changed highlight to %q", got)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'j'})
	if got := sourceJumpText(app.contentViewport.View()); got != "" || app.tab().cursorLine != 2 {
		t.Fatalf("moving down left highlight %q at line %d", got, app.tab().cursorLine)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'k'})
	if got := sourceJumpText(app.contentViewport.View()); got != "" || app.tab().cursorLine != 1 {
		t.Fatalf("returning restored highlight %q at line %d", got, app.tab().cursorLine)
	}
}
