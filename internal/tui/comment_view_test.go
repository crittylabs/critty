package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestCommentRangeGutters(t *testing.T) {
	app := setupParallelAppWithDoc(t, "one\ntwo\nthree\nfour\nfive\nsix\n")
	app.tab().state.Comments = []review.Comment{
		{ID: "open", StartLine: 1, EndLine: 3, Body: "Open"},
		{ID: "overlap", StartLine: 2, EndLine: 4, Body: "Overlap"},
		{ID: "done", StartLine: 4, EndLine: 6, Resolved: true, Body: "Done"},
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 32})
	app.rebuildContent()
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	for i, left := range []string{"  ", "  ", "💬", "💬", "  ", "  "} {
		row := rows[app.contentLayout.lineRanges[i+1].start]
		if got := ansi.Strip(ansi.Cut(row, 0, 2)); got != left {
			t.Errorf("line %d left gutter = %q, want %q", i+1, got, left)
		}
		right := []string{"┐", "┤", "💬", "💬", "│", "✅"}[i]
		end := app.contentViewport.Width()
		rail := ansi.Cut(row, end-2, end)
		if got := strings.TrimRight(ansi.Strip(rail), " "); got != right {
			t.Errorf("line %d right gutter = %q, want %q", i+1, got, right)
		}
		wantColor := textColors.green
		if i < 4 {
			wantColor = unreadDotStyle.GetForeground()
		}
		if got := sourceWordStyle(t, rail, right).Fg; !sameColor(got, quoteForeground(wantColor, nil)) {
			t.Errorf("line %d right gutter color = %v", i+1, got)
		}
	}
	if len(app.contentLayout.markers) != 3 {
		t.Fatalf("expected all three comment bubbles, got %+v", app.contentLayout.markers)
	}
}

func TestCommentBubblesWithoutLineNumbers(t *testing.T) {
	for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
		app := setupPrivateAppWithDoc(t, "source\nnext\n")
		app.icons, app.hideLineNumbers = symbols, true
		app.tab().state.Comments = []review.Comment{{ID: "open", StartLine: 1, Body: "Question"}}
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 24})
		firstRow := func() string {
			return ansi.Strip(strings.Split(app.contentViewport.GetContent(), "\n")[0])
		}
		bubble := symbols.CommentBubble()
		if row := firstRow(); !strings.HasPrefix(row, bubble+"source") || !strings.HasSuffix(row, bubble) {
			t.Fatalf("expected matching bubbles on both sides: %q", row)
		}
		x, y := contentScreenPoint(app, 0, 0)
		app = hoverMouse(app, x, y)
		if row := firstRow(); ansi.Cut(row, 2, 8) != "source" || ansi.StringWidth(row) != app.contentViewport.Width() {
			t.Fatalf("hover shifted the source: %q", row)
		}
	}
}

func TestResolvedThreadGuide(t *testing.T) {
	t.Parallel()
	for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
		app := setupPrivateAppWithDoc(t, "start\n[link](note.md)\n")
		app.icons = symbols
		app.tab().cursorLine = 1
		app.tab().state.Comments = []review.Comment{{
			ID: "done", StartLine: 1, EndLine: 2, Resolved: true, Drifted: true, Body: "Previous discussion",
		}}
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
		if strings.Contains(footerEchoText(app), "resolved thread") {
			t.Fatal("guide appeared before the thread")
		}
		app = pressKey(app, 'j')
		row := strings.Split(app.contentViewport.GetContent(), "\n")[app.contentLayout.markers[0].rect.top]
		if ansi.StringWidth(row) != app.contentViewport.Width() || !strings.HasSuffix(ansi.Strip(row), symbols.ResolvedComment()) {
			t.Fatalf("misplaced resolved marker: %q", row)
		}
		if got := footerEchoText(app); !strings.HasPrefix(got, "j view resolved thread · o ") {
			t.Fatalf("missing thread or link guide: %q", got)
		}
		app = clickMouse(app, 0, app.height-1)
		if app.selectedCommentID() != "done" || !strings.Contains(ansi.Strip(app.contentViewport.View()), "Previous discussion") {
			t.Fatal("clicking the j hint did not reveal the thread")
		}
		if got := footerEchoText(app); !strings.Contains(got, "r reopen") || strings.Contains(got, "j view") {
			t.Fatalf("focused thread guide: %q", got)
		}
	}
}

func TestResolvedThreadGuideFollowsNavigation(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "source\nnext\n")
	app.tab().cursorLine = 1
	app.tab().state.Comments = []review.Comment{{ID: "done", StartLine: 1, EndLine: 1, Resolved: true, Body: "Previous discussion"}}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := footerEchoText(app); got != "j view resolved thread" {
		t.Fatalf("source guide = %q", got)
	}
	app = pressKey(app, tea.KeyF7)
	if got := footerEchoText(app); strings.Contains(got, "resolved thread") {
		t.Fatalf("caret movement skips threads: %q", got)
	}
	app = pressKey(app, tea.KeyF7)
	app = pressKey(app, 'V')
	if got := footerEchoText(app); got != "j focus resolved thread" {
		t.Fatalf("reading view guide = %q", got)
	}
	app = pressKey(app, 'j')
	if app.selectedCommentID() != "done" || !strings.Contains(footerEchoText(app), "RET unfold") {
		t.Fatal("reading view should focus the marker and offer to unfold the thread")
	}
}

func TestResolvedMarkerClick(t *testing.T) {
	t.Parallel()
	for _, offset := range []int{2, 1} {
		app := setupPrivateAppWithDoc(t, "source\nnext\n")
		app.tab().state.Comments = []review.Comment{{ID: "done", StartLine: 1, EndLine: 1, Resolved: true, Body: "Previous discussion"}}
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
		_, top, right, _ := app.contentBounds()
		app = clickMouse(app, right-offset, top)
		if app.selectedCommentID() != "done" || !app.tab().state.Comments[0].Resolved {
			t.Fatalf("click at offset %d did not select the resolved thread", offset)
		}
	}
}

func TestCommentRoundsAndOriginalSource(t *testing.T) {
	app := setupParallelAppWithDoc(t, "current source\n")
	app.session.CJ.ReviewRound = 3
	posted := time.Date(2026, time.July, 1, 9, 5, 0, 0, time.UTC)
	replied := posted.Add(time.Hour)
	app.tab().state.Comments = []review.Comment{{
		ID: "thread", StartLine: 1, EndLine: 1, Author: "Reviewer", Body: "First feedback",
		Anchor: "\tsaved line", AnchorStartLine: 11,
		CreatedAt: posted.Format(time.RFC3339), ReviewRound: 1,
		Replies: []review.Reply{{ID: "reply", Author: "Agent", Body: "Follow-up", CreatedAt: replied.Format(time.RFC3339), ReviewRound: 2}},
	}}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 24})
	app.selectComment(0, app.commentTargets(0)[0])

	for label, content := range map[string]string{
		"Round 3": app.renderReviewBar(),
		"Reviewer on " + posted.Local().Format("2006-01-02 15:04") + " in Round 1": app.contentViewport.GetContent(),
		"Agent on " + replied.Local().Format("2006-01-02 15:04") + " in Round 2":   app.contentViewport.GetContent(),
	} {
		if !strings.Contains(ansi.Strip(content), label) {
			t.Errorf("missing %q", label)
		}
	}
	for _, content := range []string{app.contentViewport.GetContent(), app.commentViewport.GetContent()} {
		plain := ansi.Strip(content)
		original := strings.Index(plain, "▎   11     saved line")
		if original < 0 || strings.Index(plain, "First feedback") <= original {
			t.Fatalf("the original line should precede the comment body: %q", plain)
		}
		column := func(label string) int {
			for row := range strings.SplitSeq(plain, "\n") {
				if index := strings.Index(row, label); index >= 0 {
					return ansi.StringWidth(row[:index])
				}
			}
			t.Fatalf("missing %q", label)
			return 0
		}
		if want := column("▎"); column("First feedback") != want || column("Follow-up") != want {
			t.Fatalf("comment and reply bodies should align with the quote rail: %q", plain)
		}
		if !sameColor(sourceWordStyle(t, content, "Reviewer").Bg, threadHeaderStyle.GetBackground()) ||
			!sameColor(sourceWordStyle(t, content, "Agent").Bg, threadHeaderStyle.GetBackground()) ||
			sameColor(sourceWordStyle(t, content, "First feedback").Bg, threadHeaderStyle.GetBackground()) {
			t.Fatal("the thread background should highlight only the author and round rows")
		}
	}
	if plain := ansi.Strip(app.contentViewport.GetContent()); strings.Count(plain, "╯│") != 2 {
		t.Fatalf("the comment and reply should each close a frame inside the source annotation: %q", plain)
	}
	comment := app.tab().state.Comments[0]
	comment.ReviewRound = 3
	if got := app.originalSourceQuote(comment, 80); got != nil {
		t.Fatalf("same-round comment showed an original quote: %q", got)
	}
	comment.ReviewRound, comment.Anchor = 1, "current source"
	if got := app.originalSourceQuote(comment, 80); got != nil {
		t.Fatalf("unchanged line showed an original quote: %q", got)
	}
}

func TestOriginalSourceHighlightUsesMarkdownFenceAndMultilineContext(t *testing.T) {
	app := setupParallelAppWithDoc(t, "# Example\n\n```go\n/* message\n\tcurrent text\n\t*/\n\treturn 1\n```\n")
	app.session.CJ.ReviewRound = 2
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 24})
	comment := review.Comment{
		ID: "thread", StartLine: 5, EndLine: 7, Body: "First feedback",
		Anchor: "\treturn original\n\t*/\n\treturn 0", ReviewRound: 1,
	}
	app.tab().state.Comments = []review.Comment{comment}
	app.selectComment(0, app.commentTargets(0)[0])
	rows := app.originalSourceQuote(comment, 80)
	want := "▎    5     return original\n▎    6     */\n▎    7     return 0"
	if len(rows) != 3 || ansi.Strip(strings.Join(rows, "\n")) != want {
		t.Fatalf("the highlighted source differs from the saved snippet: %q", rows)
	}
	rendered := app.View().Content
	inside := sourceWordStyle(t, rendered, "return original").Fg
	outside := sourceWordStyle(t, rendered, "return 0").Fg
	if inside == nil || outside == nil || sameColor(inside, outside) {
		t.Fatalf("the lexer lost the surrounding Go block comment: %q", rows)
	}
}

func TestCommentFoldKeys(t *testing.T) {
	t.Parallel()
	for _, drifted := range []bool{false, true} {
		for _, resolved := range []bool{false, true} {
			for _, sidebar := range []bool{false, true} {
				t.Run(fmt.Sprintf("drifted=%t/resolved=%t/sidebar=%t", drifted, resolved, sidebar), func(t *testing.T) {
					app := setupPrivateAppWithDoc(t, "source\n")
					app.width, app.height = 120, 40
					app.recalculateLayout()
					app.tab().state.Comments = []review.Comment{{ID: "thread", StartLine: 1, EndLine: 1, Body: "thread body", Drifted: drifted, Resolved: resolved}}
					app.selectComment(0, app.commentTargets(0)[0])
					if sidebar {
						app.focused, app.sidebarView = commentPane, commentsView
						app.updateCommentSidebar()
					}
					for _, step := range []struct {
						key    rune
						folded bool
					}{{'h', true}, {tea.KeyLeft, true}, {'l', false}, {tea.KeyRight, false}, {tea.KeyLeft, true}, {tea.KeyEnter, false}} {
						app = pressKey(app, step.key)
						if app.modal != noModal || app.threadCollapsed("thread", resolved, drifted, true) != step.folded {
							t.Fatalf("key %d: modal=%v, folded=%t; want folded=%t", step.key, app.modal, app.threadCollapsed("thread", resolved, drifted, true), step.folded)
						}
						view := app.contentViewport.GetContent()
						if sidebar {
							view = app.commentViewport.GetContent()
						}
						if strings.Contains(ansi.Strip(view), "thread body") == step.folded {
							t.Fatalf("key %d: rendered body does not match fold state", step.key)
						}
					}
					app = pressKey(app, tea.KeyEnter)
					if app.modal == noModal || app.editingID != "thread" {
						t.Fatal("Enter on an unfolded comment did not open its window")
					}
					if app.tab().state.Comments[0].Resolved != resolved {
						t.Fatal("folding changed resolution")
					}
				})
			}
		}
	}
}

func TestCommentFoldKeysPrioritizeFoldingOverTableScroll(t *testing.T) {
	app := setupParallelAppWithDoc(t, "| First | Second |\n| --- | --- |\n| "+strings.Repeat("wide cell ", 30)+" | end |\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 60, Height: 35})
	app.tab().state.Comments = []review.Comment{{ID: "table", StartLine: 3, EndLine: 3, Body: "table feedback"}}
	app.selectComment(0, app.commentTargets(0)[0])
	app = pressKey(app, 'h')
	app = pressKey(app, 'l')
	if app.horizontalBlockAtLine(3).window.offset != 0 {
		t.Fatal("unfolding scrolled the table")
	}
	app = pressKey(app, 'l')
	offset := app.horizontalBlockAtLine(3).window.offset
	if offset == 0 {
		t.Fatal("right on an unfolded comment did not scroll the table")
	}
	app = pressKey(app, 'h')
	if app.horizontalBlockAtLine(3).window.offset != offset {
		t.Fatal("folding scrolled the table")
	}
	app = pressKey(app, 'h')
	if app.horizontalBlockAtLine(3).window.offset >= offset {
		t.Fatal("left on a folded comment did not scroll the table")
	}
}

func TestDriftedMouseRespectsKeyboardFolds(t *testing.T) {
	app := setupParallelAppWithDoc(t, "source\n")
	app.tab().state.Comments = []review.Comment{{ID: "thread", StartLine: 1, EndLine: 1, Body: "feedback", Drifted: true}}
	app.selectComment(0, app.commentTargets(0)[0])
	for _, key := range []rune{'h', 'l'} {
		app = pressKey(app, key)
		folded := app.threadCollapsed("thread", false, true, true)
		app.selectMarker([]string{"thread"})
		if app.threadCollapsed("thread", false, true, true) == folded || app.modal != noModal {
			t.Fatal("clicking the marker did not toggle the current keyboard fold state")
		}
	}
}

func TestCommentDisplayKeysInViewAndReview(t *testing.T) {
	t.Parallel()
	for _, width := range []int{18, 100} {
		for _, readOnly := range []bool{false, true} {
			t.Run(fmt.Sprintf("width=%d/readOnly=%t", width, readOnly), func(t *testing.T) {
				app := setupPrivateAppWithDoc(t, "source\n")
				app.readOnly = readOnly
				app.tab().state.Comments = []review.Comment{{ID: "resolved", StartLine: 1, EndLine: 1, Resolved: true, Body: "feedback"}}
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: width, Height: 40})
				originalWidth := app.contentViewport.Width()
				app = pressKey(app, 'O')
				if !app.openAll || app.viewMode {
					t.Fatal("O did not enable Open all")
				}
				app = pressKey(app, 'V')
				if !app.viewMode || !app.openAll || !app.commentCollapsed(false, false) {
					t.Fatal("View changed the saved expansion setting")
				}
				app = pressKey(app, 'V')
				if app.viewMode || !app.openAll {
					t.Fatal("V did not restore the previous expansion")
				}
				if readOnly || width != 100 {
					return
				}
				for _, opened := range []bool{false, true} {
					app.openAll = opened
					app.rebuildContent()
					app = pressKey(app, 'V')
					app = pressKey(app, 'O')
					if app.viewMode || !app.openAll || app.contentViewport.Width() != originalWidth || !strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "feedback") {
						t.Fatal("O did not leave View and open all comments")
					}
				}
				app = pressKey(app, 'O')
				if app.openAll || app.viewMode || strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "feedback") {
					t.Fatal("O did not return to default display")
				}
			})
		}
	}
}

func TestReadingViewRestoresExpansion(t *testing.T) {
	t.Parallel()
	for _, opened := range []bool{false, true} {
		for _, exit := range []string{"V", "s", "t", "reference"} {
			t.Run(fmt.Sprintf("opened=%t/exit=%s", opened, exit), func(t *testing.T) {
				app := setupPrivateAppWithDoc(t, "source\nnext\n")
				app.session.CJ.ReviewRound = 3
				app.tab().state.Comments = []review.Comment{
					{ID: "c_abcdef", StartLine: 1, EndLine: 1, Body: "open inline body"},
					{ID: "resolved", StartLine: 1, EndLine: 1, Resolved: true, ResolvedRound: 3, Body: "resolved inline body"},
					{ID: "file", Scope: "file", Body: "open file body"},
					{ID: "manual", StartLine: 2, EndLine: 2, Drifted: true, Body: "manually folded body"},
					{ID: "folded-inline", StartLine: 2, EndLine: 2, Body: "folded inline body"},
				}
				app.tab().expandedDrifted = map[string]bool{"manual": false}
				app.tab().foldedComments = map[string]bool{"folded-inline": true}
				app.openAll = opened
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 50})
				originalWidth := app.contentViewport.Width()
				app = pressKey(app, 'V')
				content := ansi.Strip(app.contentViewport.View())
				if !app.viewMode || app.openAll != opened || !app.commentCollapsed(false, false) || app.contentViewport.Width() <= originalWidth || app.commentPanelWidth() != 0 {
					t.Fatal("View did not widen the source and temporarily fold every comment")
				}
				if strings.Contains(content, "open inline body") || strings.Contains(content, "open file body") || strings.Contains(content, "resolved inline body") {
					t.Fatalf("wrong comments visible in View: %q", content)
				}
				for _, row := range app.contentLayout.rows {
					if row.annotation {
						t.Fatal("View retained a comment box instead of a bubble")
					}
				}
				ids := map[string]bool{}
				for _, marker := range app.contentLayout.markers {
					for _, id := range marker.ids {
						ids[id] = true
					}
				}
				for _, c := range app.tab().state.Comments {
					if !ids[c.ID] {
						t.Fatalf("View has no bubble for %s", c.ID)
					}
				}

				for _, target := range app.commentTargets(0) {
					if target.id == "c_abcdef" {
						app.selectComment(0, target)
					}
				}
				if !app.viewMode || strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "open inline body") {
					t.Fatal("focusing a comment unfolded it inside View")
				}
				if exit == "reference" {
					if !app.navigateCommentReference("critty://comment?id=c_abcdef") {
						t.Fatal("comment reference did not resolve")
					}
				} else {
					app = pressKey(app, []rune(exit)[0])
				}
				if app.viewMode || app.openAll != opened || app.contentViewport.Width() != originalWidth {
					t.Fatal("leaving View did not restore the previous display options")
				}
				app.tab().cursorOnAnnotation = false
				app.focused = contentPane
				app.rebuildContent()
				content = ansi.Strip(app.contentViewport.GetContent())
				if strings.Contains(content, "resolved inline body") != opened {
					t.Fatal("restored expansion preference is not reflected in inline comments")
				}
				if app.tab().expandedDrifted["manual"] || strings.Contains(content, "manually folded body") != opened {
					t.Fatal("Open all or View changed the saved individual expansion")
				}
				if !app.tab().foldedComments["folded-inline"] || strings.Contains(content, "folded inline body") {
					t.Fatal("View changed the manually folded inline comment")
				}
			})
		}
	}
}

func TestReadingViewKeepsDeletedCommentAnchors(t *testing.T) {
	t.Parallel()
	patch := "diff --git a/review.go b/review.go\n--- a/review.go\n+++ b/review.go\n@@ -10,3 +20,3 @@\n context\n-" + strings.Repeat("old ", 30) + "\n+new\n tail\n"
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("split=%t", split), func(t *testing.T) {
			app := patchApp(t, patch)
			app.split = split
			app.tab().state.Comments = []review.Comment{{ID: "old", StartLine: 11, EndLine: 11, Side: "old", Body: "deleted line comment"}}
			app = pressKey(app, 'V')
			if !app.viewMode || strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "deleted line comment") {
				t.Fatal("View did not fold the comment on a wrapped deleted line")
			}
			if _, ok := app.contentLayout.oldRanges[11]; !ok {
				t.Fatal("View lost the deleted-line anchor")
			}
			if len(app.contentLayout.markers) != 1 || app.contentLayout.markers[0].ids[0] != "old" {
				t.Fatal("View lost the deleted-line comment bubble")
			}
			for _, row := range app.contentLayout.rows {
				if row.annotation {
					t.Fatal("View retained a deleted-line comment box")
				}
			}
			app = pressKey(app, 'V')
			if !strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "deleted line comment") {
				t.Fatal("leaving View lost the deleted comment body")
			}
		})
	}
}

func TestResolveFoldsCurrentRoundAndOpenAllRestoresBody(t *testing.T) {
	t.Parallel()
	for _, drifted := range []bool{false, true} {
		t.Run(fmt.Sprintf("drifted=%t", drifted), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			app.width, app.height = 120, 40
			app.recalculateLayout()
			app.session.CJ.ReviewRound = 3
			app.tab().state.Comments = []review.Comment{{ID: "thread", StartLine: 1, EndLine: 1, Drifted: drifted, Body: "thread body"}}
			app.selectComment(0, app.commentTargets(0)[0])
			app.clickResolve("thread")
			app = finishCheckboxFeedback(app)
			if strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "thread body") {
				t.Fatal("current-round resolved body did not fold")
			}
			for _, opened := range []bool{true, false} {
				app = pressKey(app, 'O')
				visible := strings.Contains(ansi.Strip(app.contentViewport.GetContent()), "thread body")
				if app.openAll != opened || visible != opened {
					t.Fatal("Open all did not switch between full expansion and defaults")
				}
				comment := app.tab().state.Comments[0]
				if !comment.Resolved || comment.ResolvedRound != 3 {
					t.Fatal("display toggle changed the resolution data")
				}
			}
		})
	}
}
