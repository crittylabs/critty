package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	gitpkg "github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestDocumentRoundScope(t *testing.T) {
	app := setupAppWithDoc(t, "# Plan\n\nInitial text\n")
	if app.canCompareRound(app.tab()) {
		t.Fatal("comparison available before submission")
	}
	if err := app.session.Submit(review.VerdictComment, "", "Tester", nil); err != nil {
		t.Fatal(err)
	}
	load := func(content string) AppModel {
		t.Helper()
		if err := os.WriteFile(app.filePath, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		next := NewApp(app.filePath, AppConfig{Session: app.session, NerdFonts: true})
		next, _ = updateApp(next, next.loadDocuments()())
		next, _ = updateApp(next, tea.WindowSizeMsg{Width: 130, Height: 32})
		if next.err != nil {
			t.Fatal(next.err)
		}
		return next
	}
	app = load("# Plan\n\nIntermediate text\n")
	app = load("# Plan\n\nUpdated text\n")
	_, layout := app.renderReviewScreen()
	if bar := ansi.Strip(app.renderReviewBar()); !strings.Contains(bar, "Diff: all ▾") {
		t.Fatalf("all scope in review bar: %s", bar)
	}
	assertRegionContainsRenderedText(t, app, layout.rect(buttonScope), "all ▾")
	revision, err := app.viewedRevision(app.tab())
	if err != nil {
		t.Fatal(err)
	}
	app = clickMouse(app, layout.rect(buttonScope).left, layout.rect(buttonScope).top)
	r, first := app.pickerBounds()
	app = clickMouse(app, r.left, r.top+1-first)
	if screen := ansi.Strip(app.View().Content); !strings.Contains(screen, " round ▾") || !strings.Contains(screen, "Initial text") || !strings.Contains(screen, "Updated text") || strings.Contains(screen, "Intermediate text") {
		t.Fatalf("round view:\n%s", screen)
	}
	rangeApp := app
	rangeApp.comparison.commits = []gitpkg.Commit{{ShortID: "abc1234", Subject: "First change"}}
	rangeApp = pressKey(rangeApp, 'D')
	menu, _ := rangeApp.pickerBounds()
	rows := strings.Split(rangeApp.View().Content, "\n")
	for i, scope := range rangeApp.diffScopes() {
		initial := terminalRowCells(rows[menu.top+i], 0)[menu.left+2]
		if initial.Content != scope[:1] || !sameColor(initial.Style.Bg, modalBtnNormalKey.GetBackground()) {
			t.Fatalf("missing shortcut highlight for %s", scope)
		}
	}
	rangeApp = pressKey(rangeApp, 'a')
	rangeApp = pressKey(pressKey(rangeApp, 'D'), 'r')
	if rangeApp.scopeName() != "round" || rangeApp.modal != noModal {
		t.Fatal("r did not confirm round scope")
	}
	rangeApp = pressKey(rangeApp, 'C')
	if rangeApp.modal != commitPickerModal {
		t.Fatal("C did not open the list from round scope")
	}
	rangeApp = pressKey(rangeApp, tea.KeyEsc)
	if rangeApp.scopeName() != "round" || !strings.Contains(ansi.Strip(rangeApp.View().Content), "Initial text") {
		t.Fatal("cancelling commit selection lost the round diff")
	}
	if got, err := app.viewedRevision(app.tab()); err != nil || got != revision {
		t.Fatalf("round scope changed viewed revision: %q, %v", got, err)
	}
	if err := os.WriteFile(app.filePath, []byte("# Plan\n\nUpdated text after reload\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reloadApp(t, &app)
	if screen := ansi.Strip(app.View().Content); !strings.Contains(screen, "Initial text") || !strings.Contains(screen, "after reload") {
		t.Fatalf("reloaded comparison:\n%s", screen)
	}
	revision, err = app.viewedRevision(app.tab())
	if err != nil {
		t.Fatal(err)
	}
	_, layout = app.renderReviewScreen()
	if layout.rect(buttonSplit).right != layout.rect(buttonWhitespaceMarker).left || layout.rect(buttonWhitespaceMarker).right != layout.rect(buttonScope).left {
		t.Fatal("expected layout, whitespace, then scope")
	}
	app = clickMouse(app, layout.rect(buttonWhitespaceMarker).right-1, layout.rect(buttonWhitespaceMarker).top)
	if !app.ignoreWhitespace || !strings.Contains(ansi.Strip(app.renderReviewBar()), "↹ round ▾") {
		t.Fatal("whitespace marker did not toggle before the scope")
	}
	app = clickMouse(app, layout.rect(buttonSplit).left, layout.rect(buttonSplit).top)
	if !app.alternateDiff(app.tab()) {
		t.Fatal("split layout unavailable")
	}
	if got, err := app.viewedRevision(app.tab()); err != nil || got != revision {
		t.Fatalf("viewed revision changed: %q, %v", got, err)
	}
	app.tab().cursorSide, app.tab().cursorLine = "old", 3
	app.openLineComment()
	if app.modal == commentModal {
		t.Fatal("comment anchored to a previous submission")
	}
	app = pressKey(pressKey(pressKey(app, 'D'), tea.KeyUp), tea.KeyEnter)
	if screen := ansi.Strip(app.View().Content); app.showRound || app.tab().cursorSide != "" || strings.Contains(screen, "Initial text") || !strings.Contains(screen, "Updated text") {
		t.Fatalf("all view:\n%s", screen)
	}
	app.icons = false
	_, layout = app.renderReviewScreen()
	assertRegionContainsRenderedText(t, app, layout.rect(buttonScope), "all ▾")
	if err := app.session.Submit(review.VerdictComment, "", "Tester", nil); err != nil {
		t.Fatal(err)
	}
	app = load("")
	app = pressKey(pressKey(pressKey(app, 'D'), tea.KeyDown), tea.KeyEnter)
	if screen := ansi.Strip(app.View().Content); !strings.Contains(screen, "Updated text") || strings.Contains(screen, "Initial text") {
		t.Fatalf("third round:\n%s", screen)
	}
}

func TestStagedRoundComparison(t *testing.T) {
	dir := newGitRepo(t)
	stage := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		runGitIn(t, dir, "add", "--", path)
	}
	stage("code.txt", "original\n")
	stage("later.txt", "stable\noriginal\n")
	runGitIn(t, dir, "commit", "-qm", "initial")
	stage("code.txt", "first staged\n")
	stage("dropped.txt", "first only\n")
	session, err := review.OpenCodeSessionWithArgs("", []string{"--staged"})
	if err != nil {
		t.Fatal(err)
	}
	source := gitpkg.ReviewSource{Scope: "staged"}
	attachment := review.AttachedDocument{ID: "notice", Source: "notice.md", Name: "notice.md", Content: "Preview"}
	oldStory := review.AttachedDocument{ID: "old", Source: "old.md", Name: "old.md", Story: true}
	load := func() AppModel {
		t.Helper()
		files, err := source.Files()
		if err != nil {
			t.Fatal(err)
		}
		m := NewCodeReviewApp(files, "HEAD", AppConfig{Session: session, Source: &source, Documents: []review.AttachedDocument{attachment, oldStory}})
		m, _ = updateApp(m, m.loadDocuments()())
		m, _ = updateApp(m, tea.WindowSizeMsg{Width: 140, Height: 35})
		if m.err != nil {
			t.Fatal(m.err)
		}
		return m
	}
	app := load()
	if err := session.Submit(review.VerdictComment, "", "Tester", nil); err != nil {
		t.Fatal(err)
	}
	stage("code.txt", "second staged\n")
	stage("later.txt", "stable\nnew change\n")
	oldStory.Removed = true
	runGitIn(t, dir, "restore", "--staged", "--", "dropped.txt")
	if err := os.WriteFile("code.txt", []byte("unstaged work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app = load()
	if got := app.roundDepartures; got != "Left the review since the last submission: dropped.txt" {
		t.Fatalf("departed files: %s", got)
	}
	for i := range app.tabs {
		if app.tabs[i].attachment != nil {
			app.selectTab(i)
			break
		}
	}
	_, layout := app.renderReviewScreen()
	assertRegionContainsRenderedText(t, app, layout.rect(buttonScope), "all ▾")
	app = clickMouse(app, layout.rect(buttonScope).left, layout.rect(buttonScope).top)
	r, first := app.pickerBounds()
	app = clickMouse(app, r.left, r.top+1-first)
	if app.tab().attachment != nil || !strings.Contains(ansi.Strip(app.renderReviewBar()), "staged") {
		t.Fatal("scope switch did not focus staged code")
	}
	for i := range app.tabs {
		tab := &app.tabs[i]
		switch tab.path {
		case "code.txt":
			app.selectTab(i)
			screen := ansi.Strip(app.View().Content)
			if !strings.Contains(screen, "first staged") || !strings.Contains(screen, "second staged") || strings.Contains(screen, "unstaged work") || !strings.Contains(screen, "dropped.txt") {
				t.Fatalf("staged round:\n%s", screen)
			}
			if ref := commentLocation(tab, review.Comment{Side: "old", StartLine: 1, EndLine: 1}); ref.line != 0 {
				t.Fatalf("original old-side comment mapped to round coordinates: %v", ref)
			}
		case "later.txt":
			if !tab.enteredRound || tab.changedLines[1] || !tab.changedLines[2] {
				t.Fatal("newly reviewed tracked file lost its Git patch")
			}
		}
	}
	app = pressKey(pressKey(pressKey(app, 'D'), tea.KeyUp), tea.KeyEnter)
	for i := range app.tabs {
		if tab := &app.tabs[i]; tab.path == "code.txt" {
			app.selectTab(i)
		}
	}
	if screen := ansi.Strip(app.View().Content); !strings.Contains(screen, "original") || strings.Contains(screen, "first staged") {
		t.Fatalf("all staged:\n%s", screen)
	}
}

func TestPartialPatchRoundScopeNotice(t *testing.T) {
	app := patchApp(t, "diff --git a/code.txt b/code.txt\n--- a/code.txt\n+++ b/code.txt\n@@ -5 +5 @@\n-old\n+new\n")
	if err := app.session.Submit(review.VerdictComment, "", "Tester", nil); err != nil {
		t.Fatal(err)
	}
	if err := app.restoreRound(); err != nil {
		t.Fatal(err)
	}
	app = pressKey(app, 'D')
	if app.showRound || !strings.Contains(ansi.Strip(app.renderFooter()), "Round comparison needs complete text.") {
		t.Fatalf("partial patch comparison: %s", ansi.Strip(app.renderFooter()))
	}
}
