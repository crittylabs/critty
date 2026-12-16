package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/review"
	"github.com/crittylabs/critty/v3/internal/searchhistory"
)

const isearchDoc = "alpha\nbeta\nalphabet\ngamma\nalpha\n"

func ctrlKey(app AppModel, code rune) AppModel {
	app, _ = updateApp(app, tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl})
	return app
}

func typeSearch(app AppModel, text string) AppModel {
	for _, r := range text {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return app
}

func newISearchApp(t *testing.T, cursorLine int) AppModel {
	t.Helper()
	app := setupPrivateAppWithDoc(t, isearchDoc)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().cursorLine = cursorLine
	return app
}

func assertCursor(t *testing.T, app AppModel, want int) {
	t.Helper()
	if got := app.tab().cursorLine; got != want {
		t.Fatalf("cursor line = %d, want %d", got, want)
	}
}

func TestISearchSmartCase(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		query, text string
		want        bool
	}{
		{"alpha", "ALPHA", true},
		{"Alpha", "alpha", false},
		{"Alpha", "Alpha", true},
		{`\w+`, "ALPHA", true},
		{`\W`, "x", false},
	} {
		re, err := isearchOptions{}.compile(tt.query)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(re.findAll(tt.text)) > 0; got != tt.want {
			t.Errorf("%q matches %q = %v, want %v", tt.query, tt.text, got, tt.want)
		}
	}
}

func TestISearchEditsSearchAgainFromOrigin(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 2)
	app = ctrlKey(app, 's')
	if !app.isearch.active {
		t.Fatal("ctrl+s did not start the search")
	}
	app = typeSearch(app, "a")
	assertCursor(t, app, 2) // "beta" on the origin line
	app = typeSearch(app, "l")
	assertCursor(t, app, 3)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyBackspace})
	assertCursor(t, app, 2)
	if app.isearch.query != "a" {
		t.Fatalf("query = %q, want %q", app.isearch.query, "a")
	}
}

func TestISearchMovesWithPaneFocus(t *testing.T) {
	app := outlineTestApp(t, "# First\n\n## needle\n\nsecond needle\n")
	app.tab().cursorLine = 1
	app = ctrlKey(app, 'x')
	app = pressKey(app, tea.KeyRight)
	if !app.fileTreeFocused() {
		t.Fatal("C-x Right did not move from Contents to Files")
	}
	app = ctrlKey(app, 's')
	app = typeSearch(app, "NEEDLE")
	app = typeSearch(pressAltKey(app, 's'), "i")
	check := func(target isearchTarget, found bool) {
		t.Helper()
		s := app.isearch
		if !s.active || s.target != target || s.query != "NEEDLE" || !s.caseFold || s.found != found {
			t.Fatalf("search for %s: active %t, target %s, query %q, case fold %t, found %t",
				target.paneLabel(), s.active, s.target.paneLabel(), s.query, s.caseFold, s.found)
		}
		if prompt := ansi.Strip(app.renderFooter()); !strings.Contains(prompt, " in "+target.paneLabel()+": ") {
			t.Fatalf("search prompt = %q", prompt)
		}
	}
	check(searchFileTree, false)
	label := app.isearchPromptLabel(12)
	if ansi.Strip(label) != "Files: " {
		t.Fatalf("narrow search prompt = %q", ansi.Strip(label))
	}
	if style := sourceWordStyle(t, label, "Files"); !sameColor(style.Fg, keyLabelStyle().GetForeground()) {
		t.Fatalf("search target foreground = %v", style.Fg)
	}

	app = pressKey(ctrlKey(app, 'x'), tea.KeyDown)
	check(searchOutline, true)
	assertCursor(t, app, 1)
	app = pressKey(ctrlKey(app, 'x'), tea.KeyLeft)
	check(searchFiles, true)
	assertCursor(t, app, 3)
	left, top, _, _ := app.commentBounds()
	app = clickMouse(app, left+2, top)
	check(searchFileTree, false)
	app = clickMouse(app, left+2, top+app.fileTree.viewport.Height()+1)
	check(searchOutline, true)
	if len(app.searchHistory.entries) != 0 {
		t.Fatal("cycling panes saved an unfinished search")
	}
	app = pressKey(app, tea.KeyEnter)
	assertCursor(t, app, 3)
}

func TestISearchStepsFailsAndWraps(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 2)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "alpha")
	assertCursor(t, app, 3)
	app = ctrlKey(app, 's')
	assertCursor(t, app, 5)
	app = ctrlKey(app, 's')
	assertCursor(t, app, 5)
	if !app.isearch.failing || !strings.Contains(ansi.Strip(app.renderFooter()), "Failing regexp I-search in Contents: alpha") {
		t.Fatalf("stepping past the last match did not fail: %q", ansi.Strip(app.renderFooter()))
	}
	app = ctrlKey(app, 's')
	assertCursor(t, app, 1)
	if prompt := ansi.Strip(app.renderFooter()); !strings.Contains(prompt, "Wrapped regexp I-search in Contents: alpha") || !strings.Contains(prompt, "(1/3)") {
		t.Fatalf("wrapped prompt = %q", ansi.Strip(app.renderFooter()))
	}
	app = ctrlKey(app, 'r')
	assertCursor(t, app, 1)
	if !app.isearch.failing {
		t.Fatal("stepping back from the first match did not fail")
	}
	app = ctrlKey(app, 'r')
	assertCursor(t, app, 5)
	app = ctrlKey(app, 'r')
	assertCursor(t, app, 3)
}

// A line the cursor has just moved to is searched from its start, so a
// backward search leaves its text out.
func TestISearchBackwardStartsBeforeOriginLine(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 4)
	app = ctrlKey(app, 'r')
	app = typeSearch(app, "a")
	assertCursor(t, app, 3) // not "gamma" on the origin line
	app = typeSearch(app, "lp")
	assertCursor(t, app, 3)
	if !strings.Contains(ansi.Strip(app.renderFooter()), "Regexp I-search backward in Contents: alp") {
		t.Fatalf("prompt = %q", ansi.Strip(app.renderFooter()))
	}
}

func TestISearchExitKeepsOrRestoresPosition(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 2)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "gamma")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.isearch.active {
		t.Fatal("enter did not leave the search")
	}
	assertCursor(t, app, 4)

	app = ctrlKey(app, 's')
	app = typeSearch(app, "alpha")
	assertCursor(t, app, 5)
	app = ctrlKey(app, 'g')
	if app.isearch.active {
		t.Fatal("ctrl+g did not leave the search")
	}
	assertCursor(t, app, 4)

	app = ctrlKey(app, 'r')
	app = ctrlKey(app, 'r')
	if app.isearch.query != "alpha" {
		t.Fatalf("repeated ctrl+r resumed %q, want the last query", app.isearch.query)
	}
	assertCursor(t, app, 3)
	app = ctrlKey(app, 'c')
	if app.isearch.active {
		t.Fatal("ctrl+c did not leave the search")
	}
	assertCursor(t, app, 4)

	app = ctrlKey(app, 'r')
	app = typeSearch(app, "beta")
	assertCursor(t, app, 2)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.isearch.active {
		t.Fatal("esc did not leave the search")
	}
	assertCursor(t, app, 4)
}

func TestISearchOtherKeyLeavesAndActs(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "gamma")
	app = pressKey(app, tea.KeyDown)
	if app.isearch.active {
		t.Fatal("down did not leave the search")
	}
	assertCursor(t, app, 5)
}

func TestISearchInvalidRegexpKeepsPosition(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "beta(")
	assertCursor(t, app, 2)
	if prompt := ansi.Strip(app.renderFooter()); !strings.Contains(prompt, "[incomplete input]") {
		t.Fatalf("prompt = %q", prompt)
	}
	app = typeSearch(app, ")")
	assertCursor(t, app, 2)
}

func TestISearchHighlightsMatches(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "alpha")
	content := app.contentViewport.View()
	if !strings.Contains(content, isearchCurrentStyle.Render("alpha")) {
		t.Fatalf("current match is not highlighted: %q", content)
	}
	if strings.Count(content, isearchMatchStyle.Render("alpha")) != 2 {
		t.Fatal("other matches are not highlighted")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if content := app.contentViewport.View(); strings.Contains(content, isearchMatchStyle.Render("alpha")) {
		t.Fatal("highlights remain after leaving the search")
	}
}

func TestISearchHighlightsHiddenMarkdown(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, source, query string
		want                []string
	}{
		{"link destination", "[label](https://hidden.example/path)", "hidden", []string{"label"}},
		{"link title", "[label](https://example.org \"hidden title\")", "hidden", []string{"label"}},
		{"bold delimiter", "**bold**", `\*\*`, []string{"bold"}},
		{"code delimiter", "`code`", "`", []string{"code"}},
		{"multiline label", "[first\nsecond](https://hidden.example)", "hidden", []string{"first", "second"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, tt.source)
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			app = ctrlKey(app, 's')
			app = typeSearch(app, tt.query)
			if !app.isearch.found {
				t.Fatal("source match not found")
			}
			for _, want := range tt.want {
				assertISearchHighlight(t, app.contentViewport.GetContent(), want, true)
			}
		})
	}
}

func TestISearchHiddenMatchInTable(t *testing.T) {
	t.Parallel()
	const content = "| Link | Notes |\n| --- | --- |\n| [label](https://example.org/needle) | needle and **bold** |"
	for _, width := range []int{100, 45, 20} {
		app := setupPrivateAppWithDoc(t, content)
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: width, Height: 30})
		app = ctrlKey(app, 's')
		app = typeSearch(app, "needle")
		if app.isearch.count != 2 {
			t.Fatalf("width=%d: count = %d, want 2", width, app.isearch.count)
		}
		assertISearchHighlight(t, app.contentViewport.GetContent(), "label", true)
		app = ctrlKey(app, 's')
		assertISearchHighlight(t, app.contentViewport.GetContent(), "needle", true)
	}
}

func TestISearchHiddenLinkInFormLabel(t *testing.T) {
	t.Parallel()
	app, _ := formTestAppWithContent(t, "- [ ] See [label](https://example.org/hidden) <!-- form: id=check -->")
	app = ctrlKey(app, 's')
	app = typeSearch(app, "hidden")
	assertISearchHighlight(t, app.contentViewport.GetContent(), "label", true)
}

func TestISearchHiddenMatchKeepsSourceOrder(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "[label](https://example.org/needle) needle")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app = ctrlKey(app, 's')
	app = typeSearch(app, "needle")
	if app.isearch.count != 2 {
		t.Fatalf("count = %d, want 2", app.isearch.count)
	}
	assertISearchHighlight(t, app.contentViewport.GetContent(), "label", true)
	assertISearchHighlight(t, app.contentViewport.GetContent(), "needle", false)
	app = ctrlKey(app, 's')
	assertISearchHighlight(t, app.contentViewport.GetContent(), "label", false)
	assertISearchHighlight(t, app.contentViewport.GetContent(), "needle", true)
}

func TestISearchHiddenMatchPreservesLinkAndFormatting(t *testing.T) {
	t.Parallel()
	const uri = "https://example.org/hidden"
	app := setupPrivateAppWithDoc(t, "[**日本語 é**]("+uri+")")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app = ctrlKey(app, 's')
	app = typeSearch(app, "hidden")
	content := app.contentViewport.GetContent()
	assertISearchHighlight(t, content, "日本語 é", true)
	count := 0
	for _, row := range uv.NewStyledString(content).Lines(ansi.GraphemeWidth) {
		for _, cell := range row {
			if cell.Link.URL == uri {
				count++
				if cell.Content != "↗" && strings.TrimSpace(cell.Content) != "" && cell.Style.Attrs&uv.AttrBold == 0 {
					t.Fatal("highlighted link lost bold formatting")
				}
			}
		}
	}
	if count == 0 {
		t.Fatal("highlighted label lost its hyperlink")
	}
}

func TestISearchHiddenMatchOnOldDiffSide(t *testing.T) {
	t.Parallel()
	const patch = "diff --git a/review.md b/review.md\n--- a/review.md\n+++ b/review.md\n@@ -1 +1 @@\n-[old label](https://example.org/hidden)\n+[new label](https://example.org/visible)\n"
	for _, split := range []bool{false, true} {
		app := patchApp(t, patch)
		app.tab().doc.Known = nil
		app.split = split
		app = ctrlKey(app, 's')
		app = typeSearch(app, "hidden")
		if app.isearch.match.ref.side != "old" {
			t.Fatalf("split=%t: match is not on the old side: %+v", split, app.isearch.match)
		}
		assertISearchHighlight(t, app.contentViewport.GetContent(), "old label", true)
	}
}

func assertISearchHighlight(t *testing.T, content, text string, current bool) {
	t.Helper()
	runes, styles := renderedCells(content)
	plain := string(runes)
	start := strings.Index(plain, text)
	if start < 0 {
		t.Fatalf("highlighted text %q missing from %q", text, plain)
	}
	first := len([]rune(plain[:start]))
	want := isearchMatchStyle.GetBackground()
	if current {
		want = isearchCurrentStyle.GetBackground()
	}
	for i := first; i < first+len([]rune(text)); i++ {
		if !sameColor(styles[i].Bg, want) {
			t.Fatalf("%q has no search highlight at %d: %q", text, i-first, content)
		}
	}
}

func TestHighlightISearchKeepsSurroundingStyles(t *testing.T) {
	t.Parallel()
	styled := "\x1b[31mfoo bar baz\x1b[0m"
	re, err := compileSearch("bar|baz")
	if err != nil {
		t.Fatal(err)
	}
	out, ok := highlightISearch(styled, re.findAll(ansi.Strip(styled)), 1)
	if !ok {
		t.Fatal("no match reported")
	}
	if ansi.Strip(out) != "foo bar baz" {
		t.Fatalf("text changed: %q", ansi.Strip(out))
	}
	assertISearchHighlight(t, out, "bar", false)
	assertISearchHighlight(t, out, "baz", true)
	if !strings.HasPrefix(out, "\x1b[31mfoo ") {
		t.Fatalf("leading style lost: %q", out)
	}
}

func TestISearchSlashAndQuestionMarkStartSearches(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 3)
	app = pressKey(app, '/')
	if !app.isearch.active || !app.isearch.forward {
		t.Fatal("/ did not start a forward search")
	}
	app = typeSearch(app, "alpha")
	assertCursor(t, app, 3)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})

	app = pressKey(app, '?')
	if !app.isearch.active || app.isearch.forward {
		t.Fatal("? did not start a backward search")
	}
	if app.modal == helpModal {
		t.Fatal("? opened help")
	}
	// An empty query resumes the last one.  The forward search stopped
	// after its match, so the backward one finds that match again.
	app = ctrlKey(app, 'r')
	assertCursor(t, app, 3)
	app = typeSearch(app, "/?")
	if app.isearch.query != "alpha/?" {
		t.Fatalf("/ and ? in a search were not typed: %q", app.isearch.query)
	}
}

func TestISearchToggles(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	prompt := func() string { return ansi.Strip(app.renderFooter()) }

	app = pressAltKey(app, 's')
	if !strings.Contains(prompt(), "[M-s:") {
		t.Fatalf("M-s did not show its menu: %q", prompt())
	}
	app = typeSearch(app, "r")
	if app.isearch.mode != isearchLiteral || app.isearch.query != "" || !strings.HasPrefix(prompt(), "I-search in Contents: ") {
		t.Fatalf("M-s r did not turn off regexp mode: %q", prompt())
	}
	app = typeSearch(app, "a.p")
	if app.isearch.found {
		t.Fatal("literal search matched a regexp")
	}

	app = pressAltKey(app, 's')
	app = typeSearch(app, "w")
	if app.isearch.mode != isearchWord || !strings.HasPrefix(prompt(), "Failing word I-search in Contents: a.p") {
		t.Fatalf("M-s w did not turn on word mode: %q", prompt())
	}
	app = pressAltKey(app, 's')
	app = typeSearch(app, "r")
	if app.isearch.mode != isearchRegexp || !app.isearch.found || !strings.HasPrefix(prompt(), "Regexp I-search in Contents: a.p") {
		t.Fatalf("M-s r did not switch word mode to regexp mode: %q", prompt())
	}

	app = typeSearch(app, "H")
	if !strings.HasPrefix(prompt(), "Failing case-sensitive regexp I-search in Contents: a.pH") {
		t.Fatalf("an uppercase letter did not make the search case sensitive: %q", prompt())
	}
	app = pressAltKey(app, 's')
	app = typeSearch(app, "c")
	if !app.isearch.found || !strings.HasPrefix(prompt(), "Case-insensitive regexp I-search in Contents: a.pH") {
		t.Fatalf("M-s c did not fold case: %q", prompt())
	}

	app = typeSearch(pressAltKey(app, 's'), "w")
	app = ctrlKey(app, 'g')
	app = ctrlKey(app, 's')
	if app.isearch.caseFold || app.isearch.mode != isearchRegexp {
		t.Fatal("a new search should use regular expressions and smart case")
	}
}

func TestISearchWordMode(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		query, text string
		want        bool
	}{
		{"alpha", "alphabet", true}, // the last word may be incomplete
		{"alpha ", "alphabet", false},
		{"alpha ", "alpha bet", true},
		{"foo bar", "foo, bar", true},
		{"foo bar", "xfoo bar", false},
		{"a.b", "a-b", true},
		{"!!", "!!", false},
		{"検索", "検索する", true},
		{"検索 ", "検索する", false},
		{"検索 ", "検索、する", true},
		{"検索", "全文検索", false},
		{"検索 語", "検索・語", true},
		{"検索 語", "検索別語", false},
		{"cafe\u0301 ", "cafe\u0301!", true},
		{"cafe ", "cafe\u0301!", false},
		{"é ", "é!", true},
		{"foo ", "éfoo!", false},
		{"foo bar", "xfoo bar foo bar", true},
		{"foo foo", "xfoo foo foo", true},
	} {
		re, err := isearchOptions{mode: isearchWord}.compile(tt.query)
		if err != nil {
			t.Fatal(err)
		}
		s := isearchState{isearchOptions: isearchOptions{mode: isearchWord}, query: tt.query, re: re}
		if got := len(s.findMatches(tt.text)) > 0; got != tt.want {
			t.Errorf("word %q matches %q = %v, want %v", tt.query, tt.text, got, tt.want)
		}
	}
}

func TestISearchUnicodeWordHighlights(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "全文検索\n検索、検索する\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().cursorLine = 1
	app.isearch.mode = isearchWord
	app = ctrlKey(app, 's')
	app = typeSearch(app, "検索 ")
	if app.isearch.count != 1 || app.isearch.match.start != 0 || app.isearch.match.end != len("検索") {
		t.Fatalf("count=%d match=%+v", app.isearch.count, app.isearch.match)
	}
	assertCursor(t, app, 2)
	decorate := app.isearchDecorator(lineRef{line: 2})
	text, found := decorate("検索、検索する")
	if !found || !strings.Contains(text, isearchCurrentStyle.Render("検索")) || strings.Contains(text, isearchMatchStyle.Render("検索")) {
		t.Fatalf("word highlights disagree with matches: %q", text)
	}
}

func clickISearchAction(t *testing.T, app AppModel, action isearchMouseAction) AppModel {
	t.Helper()
	_, layout := app.renderReviewScreen()
	for _, region := range layout.isearchRegions {
		if region.action == action {
			return clickMouse(app, region.rect.left, region.rect.top)
		}
	}
	t.Fatalf("search action %d is not visible at width %d: %q", action, app.width, ansi.Strip(app.renderFooter()))
	return app
}

func TestISearchMouseControls(t *testing.T) {
	t.Parallel()
	for _, width := range []int{18, 100} {
		app := newISearchApp(t, 1)
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: width, Height: 40})
		height := app.contentViewport.Height()
		app = pressKey(app, '/')
		if !app.isearch.active {
			t.Fatal("Search did not start incremental search")
		}
		if app.contentViewport.Height() != height {
			t.Fatalf("starting search changed the pane height at width %d", width)
		}
		_, layout := app.renderReviewScreen()
		_, _, _, bottom := app.contentBounds()
		want := []isearchMouseAction{isearchCancel, isearchCaseFold, isearchEdit, isearchPrevious, isearchNext, isearchFiles, isearchKeep}
		for i, action := range want {
			if i >= len(layout.isearchRegions) || layout.isearchRegions[i].action != action || layout.isearchRegions[i].rect.top != bottom {
				t.Fatalf("width %d, expected action %v at %d on the bottom border, got %+v", width, action, bottom, layout.isearchRegions)
			}
		}
		first, last := layout.isearchRegions[0].rect, layout.isearchRegions[len(want)-1].rect
		if difference := first.left - (app.contentPaneWidth() - last.right); difference < -1 || difference > 1 {
			t.Fatalf("width %d, controls are not centered: %+v to %+v", width, first, last)
		}
		app = typeSearch(app, "alpha")
		app = clickISearchAction(t, app, isearchCaseFold)
		app = clickISearchAction(t, app, isearchFiles)
		if !app.isearch.caseFold || app.isearch.allFiles {
			t.Fatal("search option buttons did not toggle their modes")
		}
		app = pressAltKey(app, 's')
		app = typeSearch(app, "i")
		if app.isearch.caseFold {
			t.Fatal("M-s i did not restore smart case")
		}
		app = clickISearchAction(t, app, isearchNext)
		assertCursor(t, app, 3)
		app = clickISearchAction(t, app, isearchPrevious)
		assertCursor(t, app, 1)
		app = clickISearchAction(t, app, isearchNext)
		app = clickISearchAction(t, app, isearchInput)
		if !app.isearch.active {
			t.Fatal("clicking the query exited search")
		}
		app = clickISearchAction(t, app, isearchKeep)
		assertCursor(t, app, 3)
		if app.isearch.active {
			t.Fatal("Keep did not end search")
		}
		app = pressKey(app, '/')
		app = typeSearch(app, "beta")
		app = clickISearchAction(t, app, isearchCancel)
		assertCursor(t, app, 3)
		if app.isearch.active {
			t.Fatal("Cancel did not end search")
		}
	}
}

func TestISearchMouseControlsAfterResize(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "alpha")
	for _, width := range []int{100, 18, 40, 100} {
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: width, Height: 12})
		_, layout := app.renderReviewScreen()
		for _, region := range layout.isearchRegions {
			if region.rect.left < 0 || region.rect.right > width || region.rect.top < 0 || region.rect.bottom > app.height {
				t.Fatalf("width %d: control outside terminal: %+v", width, region)
			}
		}
		app = clickISearchAction(t, app, isearchNext)
		if !app.isearch.active || app.isearch.query != "alpha" {
			t.Fatal("resized Next control exited or changed the search")
		}
	}
}

func TestISearchCapturesFollowingText(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "intro\nsee foo.Bar_baz qux\nfoo.bar_baz\n検索する機能\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().cursorLine = 1
	app = ctrlKey(app, 's')
	app = ctrlKey(app, 'd') // no current match: ignored
	app = ctrlKey(app, 'w')
	if app.isearch.query != "" {
		t.Fatalf("capture without a match changed the query to %q", app.isearch.query)
	}

	app = typeSearch(app, "foo")
	assertCursor(t, app, 2)
	app = ctrlKey(app, 'd')
	if app.isearch.query != `foo\.` {
		t.Fatalf("ctrl+d captured %q, want an escaped dot", app.isearch.query)
	}
	app = ctrlKey(app, 'w')
	if app.isearch.query != `foo\.bar_baz` {
		t.Fatalf("ctrl+w captured %q, want the lowercased word", app.isearch.query)
	}
	assertCursor(t, app, 2) // still on the match the capture extended
	app = ctrlKey(app, 'w')
	if app.isearch.query != `foo\.bar_baz ` {
		t.Fatalf("ctrl+w on a space captured %q, want one character", app.isearch.query)
	}

	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyBackspace})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if app.isearch.query != `foo\.` {
		t.Fatalf("backspace removed %q, want whole captured units", app.isearch.query)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyBackspace})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if app.isearch.query != "fo" {
		t.Fatalf("backspace on typed text left %q, want one character removed", app.isearch.query)
	}

	app = ctrlKey(app, 'g')
	app = ctrlKey(app, 's')
	app = typeSearch(app, "検")
	app = ctrlKey(app, 'w')
	app = ctrlKey(app, 'w')
	if app.isearch.query != "検索す" {
		t.Fatalf("ctrl+w on kanji and kana captured %q, want one character each", app.isearch.query)
	}
}

func TestNextWord(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ in, want string }{
		{"bar_baz qux", "bar_baz"},
		{"Ünïcode9 x", "Ünïcode9"},
		{" x", " "},
		{".x", "."},
		{"機能", "機"},
		{"カタカナ", "カ"},
	} {
		if got := nextWord(tt.in); got != tt.want {
			t.Errorf("nextWord(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func assertTabCursor(t *testing.T, app AppModel, tab, line int) {
	t.Helper()
	if app.activeTab != tab || app.tab().cursorLine != line {
		t.Fatalf("at tab %d line %d, want tab %d line %d", app.activeTab, app.tab().cursorLine, tab, line)
	}
}

func TestISearchAcrossFiles(t *testing.T) {
	t.Parallel()
	app := newCommentNavigationTestApp()
	app.width = 120
	prompt := func() string { return ansi.Strip(app.renderFooter()) }

	app = ctrlKey(app, 's')
	app = typeSearch(app, "three")
	assertTabCursor(t, app, 0, 3)
	if p := prompt(); !strings.HasPrefix(p, "Regexp multi-file I-search in Contents: three") || !strings.Contains(p, "(1/3, file 1/3)") {
		t.Fatalf("prompt = %q", p)
	}
	app = ctrlKey(app, 's')
	assertTabCursor(t, app, 1, 3)
	app = ctrlKey(app, 's')
	assertTabCursor(t, app, 2, 3)
	if p := prompt(); !strings.Contains(p, "(3/3, file 3/3)") {
		t.Fatalf("prompt = %q", p)
	}
	app = ctrlKey(app, 's')
	assertTabCursor(t, app, 2, 3)
	if !app.isearch.failing {
		t.Fatal("stepping past the last file did not fail")
	}
	app = ctrlKey(app, 's')
	assertTabCursor(t, app, 0, 3)
	app = ctrlKey(app, 'r')
	app = ctrlKey(app, 'r')
	assertTabCursor(t, app, 2, 3)
	app = ctrlKey(app, 'r')
	assertTabCursor(t, app, 1, 3)

	// Turning the mode off searches the origin file again; backward from its
	// first line, the search fails there.
	app = pressAltKey(app, 's')
	app = typeSearch(app, "m")
	assertTabCursor(t, app, 0, 1)
	if p := prompt(); !strings.HasPrefix(p, "Failing regexp I-search backward in Contents: three") || !strings.Contains(p, "(0/1)") {
		t.Fatalf("prompt = %q", p)
	}
	app = ctrlKey(app, 's')
	assertTabCursor(t, app, 0, 3)

	app = pressAltKey(app, 's')
	app = typeSearch(app, "m")
	app = ctrlKey(app, 's')
	assertTabCursor(t, app, 1, 3)
	app = ctrlKey(app, 'g')
	assertTabCursor(t, app, 0, 1)
	if !app.isearch.allFiles {
		t.Fatal("multi-file mode did not persist")
	}
}

func TestISearchAcrossFilesStartsInLaterFile(t *testing.T) {
	t.Parallel()
	app := newCommentNavigationTestApp()
	app.tab().cursorLine = 4
	app = ctrlKey(app, 's')
	app = typeSearch(app, "two")
	assertTabCursor(t, app, 1, 2)
	app = ctrlKey(app, 'g')
	app = ctrlKey(app, 'r')
	app = typeSearch(app, "four")
	assertTabCursor(t, app, 0, 4) // the origin line itself
}

func TestISearchSelectionStaysInFile(t *testing.T) {
	t.Parallel()
	app := newCommentNavigationTestApp()
	app.width = 120
	app = pressKey(app, 'v')
	app = ctrlKey(app, 's')
	app = typeSearch(app, "four")
	assertTabCursor(t, app, 0, 4)
	app = ctrlKey(app, 's')
	assertTabCursor(t, app, 0, 4)
	if p := ansi.Strip(app.renderFooter()); strings.Contains(p, "multi-file") {
		t.Fatalf("a selection searched other files: %q", p)
	}
}

func TestISearchPasteAndYank(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"terminal", "kill-ring"} {
		for _, tt := range []struct {
			name, input, want string
		}{
			{"Japanese", "検索🙂", "検索🙂"},
			{"regexp", "alpha|beta", "alpha|beta"},
			{"multiline", "one\r\ntwo\tthree\rfour", "one two three four"},
			{"controls", "\x1b[31malpha\x1b[0m\x00", "alpha"},
			{"empty", "", ""},
		} {
			t.Run(source+"/"+tt.name, func(t *testing.T) {
				app := newISearchApp(t, 1)
				app = ctrlKey(app, 's')
				app = typeSearch(app, "a")
				if source == "terminal" {
					app, _ = updateApp(app, tea.PasteMsg{Content: tt.input})
				} else {
					if tt.input != "" {
						app.killRing.entries = []string{tt.input, "older"}
					}
					app = ctrlKey(app, 'y')
				}
				if !app.isearch.active || app.isearch.query != "a"+tt.want {
					t.Fatalf("active=%v query=%q, want %q", app.isearch.active, app.isearch.query, "a"+tt.want)
				}
				if tt.want != "" {
					app = ctrlKey(app, 'h')
					if app.isearch.query != "a" {
						t.Fatalf("backspace left %q, want the query before paste", app.isearch.query)
					}
				}
			})
		}
	}
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "beta"})
	assertCursor(t, app, 2)
	app = ctrlKey(app, 'g')
	assertCursor(t, app, 1)
	if app.View().Cursor != nil {
		t.Fatal("terminal cursor remains after cancelling search")
	}
}

func TestISearchTerminalCursor(t *testing.T) {
	t.Parallel()
	for _, query := range []string{"", "検索", "e\u0301🙂", strings.Repeat("日本語", 20)} {
		app := newISearchApp(t, 1)
		app = ctrlKey(app, 's')
		app = typeSearch(app, query)
		for _, width := range []int{18, 40, 100} {
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: width, Height: 30})
			view := app.View()
			cursor := view.Cursor
			if cursor == nil || cursor.X < 0 || cursor.X >= width || cursor.Y < 0 || cursor.Y >= 30 {
				t.Fatalf("query=%q width=%d cursor=%+v", query, width, cursor)
			}
			rows := strings.Split(ansi.Strip(view.Content), "\n")
			prompt := rows[cursor.Y]
			if cell := ansi.Cut(prompt, cursor.X, cursor.X+1); cell != " " {
				t.Fatalf("cursor at %d,%d covers %q in %q", cursor.X, cursor.Y, cell, prompt)
			}
			if query != "" {
				_, n := utf8.DecodeLastRuneInString(query)
				if before := ansi.Cut(prompt, 0, cursor.X); !strings.HasSuffix(before, query[len(query)-n:]) {
					t.Fatalf("input end missing before cursor: %q", before)
				}
			}
		}
	}
}

func TestISearchYanksCommentEditorKill(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = pressKey(app, tea.KeyEnter)
	if app.modal != commentModal {
		t.Fatalf("modal=%v, want comment editor", app.modal)
	}
	app, _ = updateApp(app, tea.PasteMsg{Content: "beta"})
	app = ctrlKey(app, 'a')
	app = ctrlKey(app, 'k')
	app = pressKey(app, tea.KeyEscape)
	if app.modal != noModal {
		t.Fatalf("modal=%v after cancelling empty comment", app.modal)
	}
	app = ctrlKey(app, 's')
	app = ctrlKey(app, 'y')
	if app.isearch.query != "beta" || !app.isearch.active {
		t.Fatalf("query=%q active=%v", app.isearch.query, app.isearch.active)
	}
	assertCursor(t, app, 2)
	app = ctrlKey(app, 'y')
	if app.isearch.query != "betabeta" || len(app.killRing.entries) != 1 || app.killRing.entries[0] != "beta" {
		t.Fatalf("query=%q ring=%v after repeated yank", app.isearch.query, app.killRing.entries)
	}
}

func altKey(app AppModel, code rune) AppModel {
	app, _ = updateApp(app, tea.KeyPressMsg{Code: code, Mod: tea.ModAlt})
	return app
}

func TestISearchRecallsProjectHistory(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app.searchHistory.entries = []searchhistory.Entry{
		{Query: "gamma", Mode: "literal", CaseFold: true},
		{Query: "alpha", Mode: "word"},
	}
	app = ctrlKey(app, 's')
	app = typeSearch(app, "be")
	app = altKey(app, 'p')
	if s := app.isearch; s.query != "alpha" || s.mode != isearchWord || s.caseFold {
		t.Fatalf("M-p recalled %q mode %v caseFold %v", s.query, s.mode, s.caseFold)
	}
	assertCursor(t, app, 1)
	app = altKey(app, 'p')
	if s := app.isearch; s.query != "gamma" || s.mode != isearchLiteral || !s.caseFold {
		t.Fatalf("second M-p recalled %q mode %v caseFold %v", s.query, s.mode, s.caseFold)
	}
	assertCursor(t, app, 4)
	app = altKey(app, 'p')
	if app.isearch.query != "alpha" {
		t.Fatalf("M-p past the oldest entry recalled %q, want wrap to the newest", app.isearch.query)
	}
	app = altKey(app, 'n')
	if app.isearch.query != "gamma" {
		t.Fatalf("M-n after wrapping recalled %q", app.isearch.query)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if app.isearch.query != "alpha" {
		t.Fatalf("backspace restored %q, want the query before the last recall", app.isearch.query)
	}
}

func TestISearchSavesAndRestoresProjectHistory(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	store := &searchhistory.Store{Path: filepath.Join(t.TempDir(), "history.json"), Project: "git:/repo/.git"}
	app.searchHistory = newISearchHistory(AppConfig{SearchHistory: store, Session: app.session})
	app = ctrlKey(app, 's')
	app = altKey(app, 's')
	app = typeSearch(app, "w")
	app = altKey(app, 's')
	app = typeSearch(app, "i")
	app = typeSearch(app, "beta")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	app = ctrlKey(app, 's')
	app = typeSearch(app, "gamma")
	app = ctrlKey(app, 'g')
	want := []searchhistory.Entry{{Query: "beta", Mode: "word", CaseFold: true}, {Query: "gamma", Mode: "regexp"}}
	saved, err := store.Load()
	if err != nil || len(saved) != 2 || saved[0] != want[0] || saved[1] != want[1] {
		t.Fatalf("saved = %+v, %v", saved, err)
	}

	restarted := setupPrivateAppWithDoc(t, isearchDoc)
	restarted.searchHistory = newISearchHistory(AppConfig{SearchHistory: store})
	restarted, _ = updateApp(restarted, tea.WindowSizeMsg{Width: 100, Height: 30})
	restarted = ctrlKey(restarted, 's')
	restarted = ctrlKey(restarted, 's')
	if s := restarted.isearch; s.query != "gamma" || s.mode != isearchRegexp || s.caseFold {
		t.Fatalf("C-s C-s recalled %q mode %v caseFold %v", s.query, s.mode, s.caseFold)
	}
	assertCursor(t, restarted, 4)
	restarted = altKey(restarted, 'p')
	if s := restarted.isearch; s.query != "beta" || s.mode != isearchWord || !s.caseFold {
		t.Fatalf("M-p recalled %q mode %v caseFold %v", s.query, s.mode, s.caseFold)
	}
}

func TestISearchDemoKeepsHistoryInMemory(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app.session = review.NewMemorySession()
	store := &searchhistory.Store{Path: filepath.Join(t.TempDir(), "history.json"), Project: "git:/repo/.git"}
	app.searchHistory = newISearchHistory(AppConfig{SearchHistory: store, Session: app.session})
	app = ctrlKey(app, 's')
	app = typeSearch(app, "beta")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if saved, err := store.Load(); err != nil || saved != nil {
		t.Fatalf("demo saved %+v, %v", saved, err)
	}
	if len(app.searchHistory.entries) != 1 || app.searchHistory.entries[0].Query != "beta" {
		t.Fatalf("ring = %+v", app.searchHistory.entries)
	}
}

func TestISearchEditorResumesWithEditedQuery(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "bet")
	assertCursor(t, app, 2)
	app = altKey(app, 'e')
	if !app.isearch.editing || app.isearchInput.Value() != "bet" {
		t.Fatalf("M-e did not open the editor with the query: editing %v, value %q", app.isearch.editing, app.isearchInput.Value())
	}
	if prompt := ansi.Strip(app.renderFooter()); !strings.Contains(prompt, "Edit regexp I-search in Contents: bet") || strings.Contains(prompt, "\n") {
		t.Fatalf("editor footer = %q", prompt)
	}
	app = ctrlKey(app, 'a')
	app = typeSearch(app, "alpha")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.isearch.editing || app.isearch.query != "alphabet" {
		t.Fatalf("enter left editing %v with query %q", app.isearch.editing, app.isearch.query)
	}
	assertCursor(t, app, 3)
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if app.isearch.query != "bet" {
		t.Fatalf("backspace restored %q, want the query before editing", app.isearch.query)
	}
	assertCursor(t, app, 2)
}

func TestISearchEditorCancelKillRingAndRepeat(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "alpha")
	assertCursor(t, app, 1)
	app = altKey(app, 'e')
	app = typeSearch(app, "x")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.isearch.editing || app.isearch.query != "alpha" {
		t.Fatalf("esc left editing %v with query %q", app.isearch.editing, app.isearch.query)
	}

	app = altKey(app, 'e')
	app = ctrlKey(app, 'a')
	app = ctrlKey(app, 'k')
	if app.isearchInput.Value() != "" || app.killRing.current() != "alpha" {
		t.Fatalf("C-k left %q with kill ring %q", app.isearchInput.Value(), app.killRing.current())
	}
	app = ctrlKey(app, 'y')
	if app.isearchInput.Value() != "alpha" || app.isearchInput.Position() != 5 {
		t.Fatalf("C-y gave %q at %d", app.isearchInput.Value(), app.isearchInput.Position())
	}
	app = ctrlKey(app, 's')
	if app.isearch.editing || app.isearch.query != "alpha" {
		t.Fatalf("C-s left editing %v with query %q", app.isearch.editing, app.isearch.query)
	}
	assertCursor(t, app, 3) // unchanged query steps to the next match
}

func TestISearchEditorRecallsHistoryAndTracksWideCursor(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app.searchHistory.entries = []searchhistory.Entry{{Query: "gamma", Mode: "literal"}}
	app = ctrlKey(app, 's')
	app = typeSearch(app, "日本")
	app = altKey(app, 'e')
	prompt, x := app.isearchPrompt()
	if x != ansi.StringWidth(prompt) {
		t.Fatalf("cursor x = %d, want the prompt end %d", x, ansi.StringWidth(prompt))
	}
	app = ctrlKey(app, 'b')
	if _, moved := app.isearchPrompt(); moved != x-2 {
		t.Fatalf("cursor x after C-b = %d, want %d", moved, x-2)
	}
	left, width := app.isearchEditColumns()
	if got := app.isearchInput.indexAt(x-1-left, width); got != 1 {
		t.Fatalf("click between the wide characters mapped to index %d, want 1", got)
	}
	app = altKey(app, 'p')
	if s := app.isearch; app.isearchInput.Value() != "gamma" || s.mode != isearchLiteral {
		t.Fatalf("M-p in the editor gave %q mode %v", app.isearchInput.Value(), s.mode)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.isearch.query != "gamma" {
		t.Fatalf("query = %q", app.isearch.query)
	}
	assertCursor(t, app, 4)
}

func TestISearchExitAppliesPendingEdit(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app = ctrlKey(app, 's')
	app = typeSearch(app, "bet")
	app = altKey(app, 'e')
	app = typeSearch(app, "a")
	app, _ = updateApp(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: 2, Y: 2})
	if app.isearch.active || app.isearch.editing {
		t.Fatalf("clicking the content left active %v editing %v", app.isearch.active, app.isearch.editing)
	}
	if len(app.searchHistory.entries) != 1 || app.searchHistory.entries[0].Query != "beta" {
		t.Fatalf("ring = %+v, want the edited query recorded", app.searchHistory.entries)
	}
}

func TestISearchBacktrackingSyntaxAndTimeout(t *testing.T) {
	re, err := isearchOptions{}.compile(`([a-z])\1(?=c)`)
	if err != nil {
		t.Fatal(err)
	}
	if got := re.findAll("xaab aac"); len(got) != 1 || got[0][0] != 5 || got[0][1] != 7 {
		t.Fatalf("backreference with lookahead matched %v, want [[5 7]]", got)
	}

	defer func(previous time.Duration) { isearchMatchTimeout = previous }(isearchMatchTimeout)
	isearchMatchTimeout = time.Millisecond
	app := setupPrivateAppWithDoc(t, strings.Repeat("a", 40)+"c\nbeta\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app = ctrlKey(app, 's')
	app.isearchPaste(`(a+)+b`)
	if !app.isearch.re.timedOut.Load() || app.isearch.found {
		t.Fatalf("catastrophic pattern: timedOut %v found %v", app.isearch.re.timedOut.Load(), app.isearch.found)
	}
	if footer := ansi.Strip(app.renderFooter()); !strings.Contains(footer, "[match timed out]") {
		t.Fatalf("footer = %q", footer)
	}
	app = ctrlKey(app, 'g')
	app = ctrlKey(app, 's')
	app = typeSearch(app, "beta")
	assertCursor(t, app, 2) // a fresh query searches again
}

func TestSidebarISearchFilesAndOutline(t *testing.T) {
	app := newFileTreeTestApp(strings.Repeat("long", 16) + "-target.md")
	app = pressKey(app, 's')
	origin := app.tab().path
	app = typeSearch(pressKey(app, '/'), "target")
	if app.isearch.target != searchFileTree || app.isearch.count != 1 || app.tab().path != origin ||
		!strings.Contains(ansi.Strip(app.fileTree.viewport.View()), "target") {
		t.Fatalf("file hit missing or changed source during search: %s", app.fileTree.viewport.View())
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.tab().path == origin || !strings.HasSuffix(app.tab().path, "-target.md") || app.focused != commentPane {
		t.Fatal("accepting the file hit did not open it in place")
	}

	app = outlineTestApp(t, "# Root\nneedle in body\n## Needle one\n## Needle two\n")
	app.focusOutline()
	originLine := app.tab().cursorLine
	app = typeSearch(ctrlKey(app, 's'), "needle")
	if app.isearch.target != searchOutline || app.isearch.count != 2 {
		t.Fatalf("outline matches = %d", app.isearch.count)
	}
	app = ctrlKey(app, 's')
	app = ctrlKey(app, 'r')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.tab().cursorLine != originLine || !app.outline.focused {
		t.Fatalf("cancel moved the source from %d to %d or left the outline (focused=%v)", originLine, app.tab().cursorLine, app.outline.focused)
	}
	app = typeSearch(pressKey(app, '/'), "two")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	assertCursor(t, app, 4)
}

func TestSidebarISearchCommentsIncludesEarlierReplies(t *testing.T) {
	app := newCommentNavigationTestApp()
	app.focused = commentPane
	thread := &app.tabs[0].state.Comments[2]
	thread.Body = strings.Repeat("More context.\n", 15)
	thread.Replies = []review.Reply{{ID: "reply-a", Author: "Reader", Body: "An older needle."}, {ID: "reply-b", Body: "Latest reply."}}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 140, Height: 32})
	app = typeSearch(ctrlKey(app, 's'), "older needle")
	if app.isearch.target != searchComments || app.isearch.count != 1 || !strings.Contains(ansi.Strip(app.commentSidebarView()), "older needle") {
		t.Fatalf("missing reply match: %s", ansi.Strip(app.commentSidebarView()))
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.tab().sidebarCursor != 2 || app.tab().cursorLine != 4 || !strings.Contains(ansi.Strip(app.commentViewport.View()), "older needle") {
		t.Fatalf("did not keep matching thread and reply: %s", ansi.Strip(app.commentViewport.View()))
	}
}

func TestCommentEditorISearch(t *testing.T) {
	app := newISearchApp(t, 1)
	app.modal = fileCommentModal
	app.modalTextarea.Focus()
	app.modalTextarea.SetValue("Unsaved draft")
	app = typeSearch(ctrlKey(app, 'r'), "draft")
	if !app.isearch.found || app.isearch.count != 1 || app.modalTextarea.Value() != "Unsaved draft" {
		t.Fatal("new comment should find text in the unsaved draft")
	}
	_, layout := app.renderReviewScreen()
	var draftBottom, separator, prompt int
	for _, region := range layout.modalRegions {
		switch {
		case region.action.textarea:
			draftBottom = region.rect.bottom
		case region.action.search == isearchCancel:
			separator = region.rect.top
		case region.action.search == isearchInput:
			prompt = region.rect.top
		}
	}
	if separator != draftBottom || prompt != separator+1 {
		t.Fatalf("draft ends at %d, controls at %d, prompt at %d", draftBottom, separator, prompt)
	}
	app = pressKey(app, tea.KeyEscape)
	app.modal = replyModal
	app.editingID = "root"
	app.tab().state.Comments = []review.Comment{{ID: "root", Body: "First match\n" + strings.Repeat("More context.\n", 25), Replies: []review.Reply{{ID: "prior", Body: "Earlier match"}}}}
	app.modalReferenceOffset = 6
	const draft = "ø match /?"
	app.modalTextarea.Focus()
	app.modalTextarea.SetValue(draft)
	app = typeSearch(ctrlKey(app, 'r'), "match")
	if !app.isearch.found || app.isearch.position != 3 || app.isearch.count != 3 {
		t.Fatalf("draft position = %d/%d", app.isearch.position, app.isearch.count)
	}
	app = ctrlKey(app, 'r')
	if app.isearch.position != 2 {
		t.Fatal("expected previous reply")
	}
	app = ctrlKey(app, 's')
	if app.modal != replyModal || app.isearch.position != 3 {
		t.Fatal("C-s should step forward in search")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.isearch.active || app.modalTextarea.Column() != 2 || app.modalTextarea.Value() != draft {
		t.Fatal("did not keep the UTF-8 draft match")
	}
	app = ctrlKey(app, 'r')
	app, _ = updateApp(app, tea.PasteMsg{Content: "Earlier"})
	if app.isearch.position != 1 || !strings.Contains(ansi.Strip(app.View().Content), "Earlier match") {
		t.Fatal("did not find pasted query")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.modal != replyModal || app.modalTextarea.Column() != 2 || app.modalTextarea.Value() != draft || app.modalReferenceOffset != 6 {
		t.Fatal("cancel changed the draft or reference position")
	}
	app = typeSearch(ctrlKey(app, 'r'), "Earlier")
	matchRow := app.isearch.match.index
	app = pressKey(app, tea.KeyEnter)
	if app.modalReferenceOffset != matchRow || app.modalTextarea.Column() != 2 {
		t.Fatal("keeping an earlier match should preserve its scroll position and the draft cursor")
	}
	app = ctrlKey(app, 's')
	replies := app.tab().state.Comments[0].Replies
	if app.modal != noModal || len(replies) != 2 || replies[1].Body != draft {
		t.Fatalf("C-s after search did not save the reply: %+v", replies)
	}
}
