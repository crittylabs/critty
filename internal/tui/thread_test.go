package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestThreadHeaderIconFollowsAuthor(t *testing.T) {
	for _, tt := range []struct {
		symbols icons.Set
		own     string
		other   string
	}{
		{icons.Nerd, "▐ Sam in Round 1─", "▐ Alex in Round 1─"},
		{icons.Plain, "▐✏️ Sam in Round 1▌ ─", "▐💬 Alex in Round 1▌ ─"},
	} {
		app := AppModel{author: "Sam", icons: tt.symbols}
		for _, authors := range [][2]string{{"Sam", "Alex"}, {"Alex", "Sam"}} {
			comment := review.Comment{Author: authors[0], Body: "Comment", ReviewRound: 1,
				Replies: []review.Reply{{Author: authors[1], Body: "Reply", ReviewRound: 1}}}
			layout := app.layoutThread(comment, 60, nil)
			want := [2]string{tt.own, tt.other}
			if authors[0] == "Alex" {
				want[0], want[1] = want[1], want[0]
			}
			for i, start := range layout.starts {
				if got := ansi.Strip(layout.lines[start]); !strings.HasPrefix(got, want[i]) {
					t.Errorf("header = %q, want the prefix %q", got, want[i])
				}
			}
		}
	}
}

func TestCommentThreadsRenderMarkdown(t *testing.T) {
	const body = "**Parent** and `code`\n*continued\nemphasis*"
	const reply = "**Reply** with `value`"
	for _, sidebar := range []bool{false, true} {
		t.Run(fmt.Sprintf("sidebar=%t", sidebar), func(t *testing.T) {
			app := setupAppWithDoc(t, "source\n")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 40})
			app.tab().state.Comments = []review.Comment{{ID: "thread", StartLine: 1, EndLine: 1, Author: "Reviewer", Body: body,
				Replies: []review.Reply{{ID: "reply", Author: "Agent", Body: reply}}}}
			app.selectComment(0, app.commentTargets(0)[0])
			if sidebar {
				app.focused, app.sidebarView = commentPane, commentsView
			}
			app.rebuildContent()
			app.updateCommentSidebar()
			view := app.contentViewport.GetContent()
			if sidebar {
				view = app.commentViewport.GetContent()
			}
			assertThreadMarkdown(t, view)
			app.openCommentThread("thread")
			assertThreadMarkdown(t, app.View().Content)
			comment := app.tab().state.Comments[0]
			if comment.Body != body || comment.Replies[0].Body != reply {
				t.Fatal("rendering changed saved Markdown")
			}
		})
	}
}

func assertThreadMarkdown(t *testing.T, view string) {
	t.Helper()
	plain := ansi.Strip(view)
	for _, source := range []string{"**Parent**", "**Reply**", "`code`", "`value`", "*continued", "emphasis*"} {
		if strings.Contains(plain, source) {
			t.Fatalf("Markdown source remains visible: %q", source)
		}
	}
	runes, styles := renderedCells(view)
	text := string(runes)
	for _, tc := range []struct {
		label string
		attr  uint8
	}{{"Parent", uv.AttrBold}, {"Reply", uv.AttrBold}, {"continued", uv.AttrItalic}, {"emphasis", uv.AttrItalic}} {
		start := strings.Index(text, tc.label)
		if start < 0 {
			t.Fatalf("label missing: %s", tc.label)
		}
		start = len([]rune(text[:start]))
		for i := start; i < start+len([]rune(tc.label)); i++ {
			if styles[i].Attrs&tc.attr == 0 {
				t.Fatalf("label %s lost Markdown style", tc.label)
			}
		}
	}
}

func TestCommentThreadRendersTables(t *testing.T) {
	const body = "| Step | Result |\n| --- | --- |\n| Build | Pass |"
	const reply = "| Check | Status |\n| --- | --- |\n| **Tests** | Pass |"
	app := setupAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 40})
	app.tab().state.Comments = []review.Comment{{ID: "thread", StartLine: 1, EndLine: 1, Author: "Reviewer", Body: body,
		Replies: []review.Reply{{ID: "reply", Author: "Agent", Body: reply}}}}
	app.selectComment(0, app.commentTargets(0)[0])
	app.rebuildContent()
	inline := app.contentViewport.GetContent()
	app.focused, app.sidebarView = commentPane, commentsView
	app.updateCommentSidebar()
	sidebar := app.commentViewport.GetContent()
	app.openCommentThread("thread")
	for _, view := range []struct{ name, content string }{
		{"inline", inline}, {"sidebar", sidebar}, {"dialog", app.View().Content},
	} {
		t.Run(view.name, func(t *testing.T) {
			plain := ansi.Strip(view.content)
			for _, row := range []string{"│ Step  │ Result │", "│───────┼────────│", "│ Build │ Pass   │", "│ Tests │ Pass   │"} {
				if !strings.Contains(plain, row) {
					t.Errorf("table row missing: %q", row)
				}
			}
		})
	}
}

func TestLatestCommentWrapsMarkdownTable(t *testing.T) {
	const body = "| Check | Notes |\n| --- | --- |\n| **Build** | 日本語 and [details](https://example.org) |"
	const width = 19
	app := AppModel{}
	view := app.renderLatestComment(review.Comment{Author: "Reviewer", Replies: []review.Reply{{Body: body}}}, width, 10)
	rows := strings.Split(ansi.Strip(view), "\n")
	if len(rows) < 5 || rows[0] != "anonymous:" {
		t.Fatalf("expected author followed by a wrapped table: %q", rows)
	}
	for _, row := range rows[1:] {
		if !strings.HasPrefix(row, "│") || !strings.HasSuffix(row, "│") || ansi.StringWidth(row) != ansi.StringWidth(rows[1]) || ansi.StringWidth(row) > width {
			t.Errorf("table row exceeds width or lost alignment: %q", row)
		}
	}
	if !strings.Contains(view, ansi.SetHyperlink("https://example.org")) || !strings.Contains(ansi.Strip(view), "日本語") {
		t.Errorf("wrapped table lost content: %q", view)
	}
}

func TestThreadInitialOffset(t *testing.T) {
	for _, tt := range []struct {
		name       string
		body       string
		replies    []review.Reply
		width      int
		height     int
		wantOffset int
	}{
		{name: "single long comment", body: strings.Repeat("parent\n", 20), width: 40, height: 10},
		{name: "two fit exactly", body: "parent", replies: []review.Reply{{Body: "latest"}}, width: 40, height: 6},
		{name: "two overflow by one", body: "parent", replies: []review.Reply{{Body: "latest"}}, width: 40, height: 5, wantOffset: 1},
		{name: "all three fit", body: "parent", replies: []review.Reply{{Body: "previous"}, {Body: "latest"}}, width: 40, height: 10},
		{name: "long predecessor tail", body: strings.Repeat("parent\n", 20), replies: []review.Reply{{Body: "latest"}}, width: 40, height: 10, wantOffset: 16},
		{name: "long latest starts at header", body: "parent", replies: []review.Reply{{Body: strings.Repeat("latest\n", 20)}}, width: 40, height: 10, wantOffset: 3},
		{name: "wrapped Japanese", body: strings.Repeat("日本語", 20), replies: []review.Reply{{Body: "latest"}}, width: 20, height: 5, wantOffset: 8},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := AppModel{}
			layout := app.layoutThread(review.Comment{Author: "Reviewer", Body: tt.body, Replies: tt.replies}, tt.width, nil)
			if got, want := layout.initialOffset(tt.height), tt.wantOffset; got != want {
				t.Fatalf("offset = %d, want %d; lines = %q", got, want, layout.lines)
			}
			for _, line := range layout.lines {
				if ansi.StringWidth(line) > tt.width {
					t.Errorf("line exceeds width %d: %q", tt.width, line)
				}
			}
		})
	}
}

func TestThreadViewportKeepsHistoryAndResetsForNewReply(t *testing.T) {
	app := setupAppWithDoc(t, "source\n")
	app.width, app.height = 120, 40
	app.recalculateLayout()
	key := threadViewKey{path: app.tab().path, id: "thread"}
	body := "old first\n" + strings.Repeat("past\n", 20) + "old last"
	replies := []review.Reply{{ID: "r1", Author: "Codex", Body: "latest first\n" + strings.Repeat("new\n", 20) + "latest last"}}
	app.session.CJ.ReviewRound = 2
	app.tab().state.Comments = []review.Comment{{ID: key.id, StartLine: 1, ReviewRound: 1, Anchor: "original source"}}
	if preview := app.renderThread(key, "Reviewer", body, replies, 40, false).text; !strings.Contains(preview, "latest first") {
		t.Fatalf("unfocused thread did not show the latest reply: %q", preview)
	}
	render := func() string { return ansi.Strip(app.renderThread(key, "Reviewer", body, replies, 40, true).text) }
	first := render()
	if !strings.Contains(first, "latest first") || strings.Contains(first, "latest last") || strings.Contains(first, "old first") {
		t.Fatalf("initial viewport = %q", first)
	}
	height := lipgloss.Height(first)
	scroll := app.threadScrolls[key]
	scroll.manual, scroll.offset = true, 0
	app.threadScrolls[key] = scroll
	if got := render(); !strings.Contains(got, "old first") || !strings.Contains(got, "original source") || lipgloss.Height(got) != height {
		t.Fatalf("history viewport = %q", got)
	}
	scroll.offset = scroll.maxOffset
	app.threadScrolls[key] = scroll
	if got := render(); !strings.Contains(got, "latest last") || lipgloss.Height(got) != height {
		t.Fatalf("bottom viewport = %q", got)
	}
	replies = append(replies, review.Reply{ID: "r2", Author: "Reviewer", Body: "newest short reply"})
	if got := render(); !strings.Contains(got, "newest short reply") || !strings.Contains(got, "latest last") || lipgloss.Height(got) != height {
		t.Fatalf("new reply viewport = %q", got)
	}
	rows := strings.Split(render(), "\n")
	if !strings.HasPrefix(rows[len(rows)-2], "│ newest short reply") || !strings.HasPrefix(rows[len(rows)-1], "╰") {
		t.Fatalf("the latest reply should end with its closing border: %q", rows)
	}
}

func TestUnfocusedSidebarThreadShrinksToLatestComment(t *testing.T) {
	app := setupAppWithDoc(t, "source\n")
	app.width, app.height = 120, 40
	app.recalculateLayout()
	key := threadViewKey{id: "thread", sidebar: true}
	body := strings.Repeat("history\n", 30)
	replies := []review.Reply{{Author: "Bob", Body: "short reply"}}
	for _, focused := range []bool{false, true, false} {
		view := app.renderThread(key, "Reviewer", body, replies, 40, focused).text
		if focused {
			scroll := app.threadScrolls[threadViewKey{path: app.tab().path, id: key.id, sidebar: true}]
			label := scrollRangeLabel(scroll.offset, scroll.height, scroll.height+scroll.maxOffset)
			if lipgloss.Height(view) != maxThreadLines+1 || !strings.HasSuffix(ansi.Strip(view), " "+label+" ─") {
				t.Fatalf("focused thread did not show its range on the footer rule: %q", view)
			}
		} else if got := ansi.Strip(view); got != "Bob: short reply" {
			t.Fatalf("unfocused thread = %q, want only the latest reply on one row", got)
		}
	}
	replies[0].Body = strings.Repeat("long reply\n", 30)
	if got := app.renderThread(key, "Reviewer", body, replies, 40, false).text; lipgloss.Height(got) > maxThreadLines+1 || !strings.Contains(got, "↓") {
		t.Fatalf("long unfocused reply = %q", got)
	}
}

func TestThreadScrollbarUsesBorderColorWithOrWithoutFocus(t *testing.T) {
	app := setupAppWithDoc(t, "source\n")
	app.width, app.height = 120, 40
	app.recalculateLayout()
	comment := review.Comment{ID: "thread", StartLine: 1, Body: strings.Repeat("history\n", 30),
		Replies: []review.Reply{{Author: "Reviewer", Body: "Short reply"}}}
	scrollbar := func(box string) (uv.Style, bool) {
		for row := range strings.SplitSeq(box, "\n") {
			if strings.HasSuffix(ansi.Strip(row), scrollThumbGlyph) {
				_, styles := renderedCells(row)
				return styles[len(styles)-1], true
			}
		}
		return uv.Style{}, false
	}
	for _, focused := range []bool{false, true} {
		box, _ := app.renderAnnotationBox(newAnnotation(comment), 60, focused)
		scroll := app.threadScrolls[threadViewKey{path: app.tab().path, id: comment.ID}]
		rows := strings.Split(strings.TrimSuffix(ansi.Strip(box), "\n"), "\n")
		label := scrollRangeLabel(scroll.offset, scroll.height, scroll.height+scroll.maxOffset)
		if len(rows) != scroll.height+2 || !strings.HasSuffix(rows[len(rows)-1], " "+label+" ─╯") {
			t.Fatalf("range must occupy the bottom border: %q", rows)
		}
		want := commentBorderColor
		if focused {
			want = commentFocusedBorderColor
		}
		style, ok := scrollbar(box)
		if !ok || !sameColor(style.Fg, want) {
			t.Fatalf("focused=%t: scrollbar foreground = %v, want %v", focused, style.Fg, want)
		}
	}
	comment.Body = "Short comment"
	box, _ := app.renderAnnotationBox(newAnnotation(comment), 60, false)
	if _, ok := scrollbar(box); ok {
		t.Fatal("a thread that fits has no scrollbar")
	}
}

func TestDriftedThreadFocusStartsAtLatestReply(t *testing.T) {
	for _, sidebar := range []bool{false, true} {
		app := setupAppWithDoc(t, "source\n")
		app.width, app.height = 120, 40
		app.recalculateLayout()
		c := review.Comment{ID: "drifted", StartLine: 1, EndLine: 1, Drifted: true,
			Quote: "original source", Body: strings.Repeat("history\n", 20),
			Replies: []review.Reply{{ID: "reply", Body: "latest reply"}}}
		app.tab().state.Comments = []review.Comment{c}
		key := threadViewKey{path: app.tab().path, id: c.ID, sidebar: sidebar}
		for _, focused := range []bool{false, true, false, true} {
			view := ansi.Strip(app.renderThread(key, c.Author, c.Body, c.Replies, 40, focused).text)
			if !strings.Contains(view, "latest reply") {
				t.Fatalf("sidebar=%v focused=%v: latest reply missing: %q", sidebar, focused, view)
			}
		}
		scroll := app.threadScrolls[key]
		scroll.manual, scroll.offset = true, 0
		app.threadScrolls[key] = scroll
		view := ansi.Strip(app.renderThread(key, c.Author, c.Body, c.Replies, 40, true).text)
		if !strings.Contains(view, "original source") {
			t.Fatalf("original quote is not accessible: %q", view)
		}
	}
}

func TestSidebarNavigationShowsExpandedThread(t *testing.T) {
	app := setupAppWithDoc(t, "source\n")
	app.width, app.height = 120, 24
	app.recalculateLayout()
	for i := range 8 {
		app.tabs[0].state.Comments = append(app.tabs[0].state.Comments, review.Comment{
			ID: string(rune('a' + i)), Scope: "file", Body: strings.Repeat("history\n", 20),
			Replies: []review.Reply{{Author: "Bob", Body: "short reply"}},
		})
	}
	app.focused = commentPane
	app.updateCommentSidebar()
	app = pressKey(app, 'G')
	if app.commentViewport.YOffset() == 0 {
		t.Fatal("selecting the final thread did not scroll it into view")
	}
	if got := ansi.Strip(app.commentViewport.View()); !strings.Contains(got, ">● File") || !strings.Contains(got, "short reply") {
		t.Fatalf("selected thread is not fully visible: %q", got)
	}
	app = pressKey(app, 'g')
	if app.commentViewport.YOffset() != 0 {
		t.Fatal("returning to the first thread did not restore the top of the sidebar")
	}
}

func TestThreadScrollingUsesSelectedSurface(t *testing.T) {
	for _, sidebar := range []bool{false, true} {
		t.Run(map[bool]string{false: "inline", true: "sidebar"}[sidebar], func(t *testing.T) {
			app := setupAppWithDoc(t, "source\n")
			app.width, app.height = 120, 40
			app.recalculateLayout()
			app.tabs[0].state.Comments = []review.Comment{{ID: "thread", StartLine: 1, Body: strings.Repeat("history\n", 20),
				Replies: []review.Reply{{ID: "reply", Body: "latest"}}}}
			app.tabs[0].cursorOnAnnotation = true
			app.tabs[0].cursorLine = 1
			if sidebar {
				app.focused = commentPane
			}
			app.rebuildContent()
			app.updateCommentSidebar()
			key := threadViewKey{path: app.tab().path, id: "thread", sidebar: sidebar}
			otherKey := threadViewKey{path: app.tab().path, id: "thread", sidebar: !sidebar}
			before, other := app.threadScrolls[key], app.threadScrolls[otherKey]
			updated, _ := app.Update(tea.KeyPressMsg{Code: tea.KeyPgUp, Mod: tea.ModCtrl})
			app = *updated.(*AppModel)
			if got := app.threadScrolls[key].offset; got != max(0, before.offset-before.height) {
				t.Fatalf("page-up offset = %d, before = %+v", got, before)
			}
			if app.threadScrolls[otherKey].offset != other.offset {
				t.Fatal("scrolling changed the other surface")
			}
			left, top, _, _ := app.contentBounds()
			x, y := left+gutterWidth+2, top+2
			if sidebar {
				left, top, _, _ = app.commentBounds()
				x, y = left+2, top+2
			}
			before = app.threadScrolls[key]
			app = wheelMouse(app, x, y, tea.MouseWheelUp)
			if got := app.threadScrolls[key].offset; got != max(0, before.offset-3) {
				t.Fatalf("wheel offset = %d, before = %+v", got, before)
			}
			if !sidebar {
				bar := app.contentLayout.actions[0].scrollbar
				app = clickMouse(app, left+bar.left, top+bar.bottom-1-app.contentViewport.YOffset())
				if got := app.threadScrolls[key].offset; got != before.maxOffset || app.modal != noModal {
					t.Fatalf("thread scrollbar offset = %d, want %d without opening the thread", got, before.maxOffset)
				}
			}
		})
	}
}

func TestResolvedThreadsExpandWhileFocused(t *testing.T) {
	for _, surface := range []string{"inline", "sidebar"} {
		for _, action := range []string{"keyboard", "click", "wheel"} {
			t.Run(surface+"/"+action, func(t *testing.T) {
				app := setupAppWithDoc(t, "source\n")
				app.width, app.height = 120, 40
				app.recalculateLayout()
				comment := review.Comment{ID: "resolved", StartLine: 1, EndLine: 1, Resolved: true,
					Body: strings.Repeat("history\n", 20), Replies: []review.Reply{{ID: "reply", Author: "Codex", Body: "latest reply"}}}
				if surface == "sidebar" {
					comment.Scope = "file"
				}
				app.tabs[0].state.Comments = []review.Comment{comment}
				app.tabs[0].cursorLine = 1
				app.rebuildContent()
				app.updateCommentSidebar()
				view := func() string {
					if surface == "sidebar" {
						return ansi.Strip(app.commentViewport.View())
					}
					return ansi.Strip(app.contentViewport.View())
				}
				resolvedLabel := "✅ Resolve"
				if surface == "sidebar" {
					resolvedLabel = "✅ Resolved"
				}
				if got := view(); strings.Contains(got, "latest reply") || !strings.Contains(got, resolvedLabel) {
					t.Fatalf("unfocused resolved thread = %q", got)
				}
				left, top, _, _ := app.contentBounds()
				x, y, key := left+gutterWidth+2, top+1, 'j'
				if surface == "sidebar" {
					left, top, _, _ = app.commentBounds()
					x, y, key = left+2, top, 's'
				}
				switch action {
				case "keyboard":
					app = pressKey(app, key)
				case "click":
					app = clickMouse(app, x, y)
				case "wheel":
					app = wheelMouse(app, x, y, tea.MouseWheelUp)
				}
				if got := view(); (!strings.Contains(got, "history") && !strings.Contains(got, "latest reply")) || !strings.Contains(got, resolvedLabel) {
					t.Fatalf("focused resolved thread = %q", got)
				}
				if !app.tab().state.Comments[0].Resolved {
					t.Fatal("expanding the thread changed its resolution")
				}
				app = pressKey(app, 's')
				if got := view(); strings.Contains(got, "history") || strings.Contains(got, "latest reply") {
					t.Fatalf("resolved thread did not collapse after losing focus: %q", got)
				}
			})
		}
	}
}

func TestResolveThreadAdvancesToUnresolved(t *testing.T) {
	for _, sidebar := range []bool{false, true} {
		t.Run(fmt.Sprintf("sidebar=%t", sidebar), func(t *testing.T) {
			app := newCommentNavigationTestApp()
			app.tabs[0].state.Comments[2].Resolved = true
			app.tabs[2].state.Comments[1].Resolved = true
			app.tabs[0].state.Comments = append(app.tabs[0].state.Comments,
				review.Comment{ID: "first-file", Scope: "file"})
			app.tabs[2].state.Comments = append(app.tabs[2].state.Comments,
				review.Comment{ID: "last-file-a", Scope: "file"},
				review.Comment{ID: "last-file-b", Scope: "file"})
			app.selectComment(0, app.commentTargets(0)[1])
			if sidebar {
				app.focused = commentPane
				app.tab().sidebarCursor = 1
				app.updateCommentSidebar()
			}
			for _, want := range []string{"first-b", "last-file-a", "last-file-b", "last-a", "first-file", ""} {
				previous := app.selectedCommentID()
				app = pressKey(app, 'R')
				if app.modal != noModal || app.selectedCommentID() != previous || app.checkboxFollowup == nil {
					t.Fatalf("resolved thread %q did not remain visible until the follow-up", previous)
				}
				app = finishCheckboxFeedback(app)
				targets := app.commentTargets(app.activeTab)
				current := app.currentCommentTarget(targets)
				if want == "" {
					if current >= 0 || app.focused != contentPane || app.unresolvedTotal() != 0 {
						t.Fatal("final resolution did not release focus with all threads resolved")
					}
					if app.modal != finishModal {
						t.Fatalf("final resolution opened modal %v, want the finish dialog", app.modal)
					}
				} else if app.modal != noModal || current < 0 || targets[current].id != want || targets[current].resolved {
					t.Fatalf("selected target %d in %+v (modal %v), want unresolved %s", current, targets, app.modal, want)
				}
			}
		})
	}
}

func TestResolveThreadReleasesFocus(t *testing.T) {
	for _, surface := range []string{"inline", "sidebar-line", "sidebar-file"} {
		t.Run(surface, func(t *testing.T) {
			app := setupAppWithDoc(t, "source\n")
			app.width, app.height = 120, 40
			app.recalculateLayout()
			comment := review.Comment{ID: "thread", StartLine: 1, EndLine: 1, Body: "thread body"}
			if surface == "sidebar-file" {
				comment.Scope = "file"
			}
			app.tab().state.Comments = []review.Comment{comment}
			app.tab().cursorLine = 1
			app.tab().cursorOnAnnotation = true
			app.focused = contentPane
			if surface != "inline" {
				app.focused = commentPane
			}
			app.rebuildContent()
			app.updateCommentSidebar()

			app = pressKey(app, 'R')

			if !app.tab().state.Comments[0].Resolved {
				t.Fatal("R did not resolve the thread")
			}
			if app.modal != noModal || !strings.Contains(ansi.Strip(app.View().Content), "✅ Resolve") {
				t.Fatal("the checked header did not appear before Submit")
			}
			app = finishCheckboxFeedback(app)
			if app.focused != contentPane || app.tab().cursorOnAnnotation {
				t.Fatal("resolved thread retained focus")
			}
			if app.modal != finishModal {
				t.Fatalf("resolving the last thread opened modal %v, want the finish dialog", app.modal)
			}
			app = pressKey(app, tea.KeyEscape)
			view := app.contentViewport.View()
			if surface == "sidebar-file" {
				view = app.commentViewport.View()
			}
			if strings.Contains(ansi.Strip(view), comment.Body) {
				t.Fatalf("thread resolved this round did not fold in default display: %q", view)
			}
		})
	}
}

func TestCommentDisplayShortcutsPreserveInput(t *testing.T) {
	for _, key := range []rune{'h', 'o', 'O', 'V'} {
		for _, modal := range []modalType{commentModal, fileCommentModal, replyModal, editModal, finishModal, discardChangesModal, deleteConfirmModal, helpModal} {
			app := setupAppWithDoc(t, "source\n")
			app.modal = modal
			app.modalTextarea.Focus()
			app, _ = updateApp(app, tea.KeyPressMsg{Code: key, Text: string(key)})
			if app.viewMode || app.openAll {
				t.Fatalf("modal %v: %c changed comment visibility", modal, key)
			}
			switch modal {
			case commentModal, fileCommentModal, replyModal, editModal, finishModal:
				if app.modalTextarea.Value() != string(key) {
					t.Fatalf("modal %v swallowed %c", modal, key)
				}
			case discardChangesModal, deleteConfirmModal:
				if key == 'h' && app.modalFocus != 1 {
					t.Fatalf("modal %v did not move button focus", modal)
				}
			}
		}
		app := newCommentNavigationTestApp()
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt})
		app, _ = updateApp(app, tea.KeyPressMsg{Code: key, Text: string(key)})
		if app.fileSelect.input.Value() != string(key) || app.viewMode || app.openAll {
			t.Fatalf("%c was intercepted in the file selector", key)
		}
	}
}

func TestResolvedThreadFocusWithVerticalMovement(t *testing.T) {
	for _, direction := range []rune{'j', 'k'} {
		for _, selecting := range []bool{false, true} {
			app := setupAppWithDoc(t, "one\ntwo\nthree\n")
			app.tabs[0].state.Comments = []review.Comment{{ID: "resolved", StartLine: 2, EndLine: 2, Body: "resolved body", Resolved: true}}
			app.tab().cursorLine = 2
			if direction == 'k' {
				app.tab().cursorLine = 3
			}
			if selecting {
				app = pressKey(app, 'v')
			}
			app = pressKey(app, direction)
			if app.tab().cursorOnAnnotation == selecting {
				t.Fatalf("direction %c, selecting %t: annotation focus = %t", direction, selecting, app.tab().cursorOnAnnotation)
			}
			if !selecting {
				app = pressKey(app, 'v')
				if app.tab().cursorOnAnnotation {
					t.Fatal("entering visual mode retained annotation focus")
				}
			}
		}
	}
}

func TestReplyModalStartsAtLatestHeaderAndKeepsFullLines(t *testing.T) {
	app := setupAppWithDoc(t, "context\n")
	app.width, app.height = 120, 50
	app.recalculateLayout()
	app.tabs[0].state.Comments = []review.Comment{{ID: "thread", Author: "Reviewer", StartLine: 1,
		Body: strings.Repeat("past\n", 30), Replies: []review.Reply{{ID: "reply", Author: "Codex", Body: "latest first\n" + strings.Repeat("latest\n", 30) + "latest last"}}}}
	app.openCommentThread("thread")
	background := lipgloss.NewStyle().Width(app.width).Height(app.height).Render("")
	rendered, regions := app.renderWithModalLayout(background)
	plain := ansi.Strip(rendered)
	if !strings.Contains(plain, "Codex") || !strings.Contains(plain, "latest first") || strings.Contains(plain, "latest last") {
		t.Fatalf("modal initial position = %q", plain)
	}
	for _, region := range regions {
		if region.action.scrollable {
			if height := region.rect.bottom - region.rect.top; height > 18 {
				t.Fatalf("reference height = %d, want at most 18 including borders", height)
			}
			app.modalReferenceOffset = region.action.scrollMaxOffset
		}
	}
	if got := ansi.Strip(app.renderWithModal(background)); !strings.Contains(got, "latest last") {
		t.Fatal("latest reply's final line is unreachable")
	}
	app.modalReferenceOffset = 0
	if got := ansi.Strip(app.renderWithModal(background)); !strings.Contains(got, "context") {
		t.Fatal("original code context is unreachable")
	}
	app.tabs[0].state.Comments[0].Replies[0].Body = "short final reply"
	app.modalReferenceOffset = -1
	rendered, regions = app.renderWithModalLayout(background)
	rows := strings.Split(ansi.Strip(rendered), "\n")
	for _, region := range regions {
		if region.action.scrollable && (!strings.Contains(rows[region.rect.bottom-3], "short final reply") || !strings.Contains(rows[region.rect.bottom-2], "╰─")) {
			t.Fatalf("the latest modal reply should end with its closing border: %q", rows[region.rect.top:region.rect.bottom])
		}
	}
}

func TestResolvedThreadsOpenWithEnter(t *testing.T) {
	for _, surface := range []string{"inline", "sidebar", "drifted", "drifted-sidebar"} {
		t.Run(surface, func(t *testing.T) {
			app := setupAppWithDoc(t, "source\n")
			app.width, app.height = 120, 40
			app.recalculateLayout()
			drifted := strings.HasPrefix(surface, "drifted")
			app.tab().state.Comments = []review.Comment{{ID: "resolved", StartLine: 1, EndLine: 1, Resolved: true, Drifted: drifted, Body: "resolved body", Author: "Agent"}}
			app.selectComment(0, app.commentTargets(0)[0])
			if strings.Contains(surface, "sidebar") {
				app.focused = commentPane
				app.updateCommentSidebar()
			}
			view := app.contentViewport.View()
			if strings.Contains(surface, "sidebar") {
				view = app.commentViewport.View()
			}
			if !strings.Contains(ansi.Strip(view), "resolved body") {
				t.Fatal("focused resolved body is not visible")
			}
			app = pressKey(app, tea.KeyEnter)
			if app.modal == noModal || app.editingID != "resolved" {
				t.Fatal("Enter did not open the resolved thread")
			}
			if !strings.Contains(ansi.Strip(app.View().Content), "resolved body") {
				t.Fatal("resolved body is not accessible in the editor")
			}
			if app.tab().expandedDrifted["resolved"] || !app.tab().state.Comments[0].Resolved {
				t.Fatal("opening changed expansion or resolution")
			}
		})
	}
}

func TestGitHubDraftThreadFrames(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "Text")
	app.session = &review.Session{CJ: review.NewCritJSON()}
	app.session.CJ.GitHub = &github.Snapshot{SentComments: map[string]bool{"sent-reply": true}}
	thread := review.Comment{ID: "new-root", Body: "New comment", Replies: []review.Reply{
		{ID: "new-reply", Body: "New reply"},
		{ID: "sent-reply", Body: "Published reply"},
		{ID: "github-reply-1", Body: "Imported reply"},
	}}
	layout := app.layoutThread(thread, 60, nil)
	for i, pending := range []bool{true, true, false, false} {
		if row := ansi.Strip(layout.lines[layout.starts[i]]); strings.Contains(row, "╌") != pending || strings.Contains(row, "● Pending") != pending {
			t.Errorf("row %d has wrong draft frame: %q", i, row)
		}
	}
	app.tab().state.Comments = []review.Comment{thread}
	box, _ := app.renderAnnotationBox(newAnnotation(thread), 60, false)
	if header, _, _ := strings.Cut(ansi.Strip(box), "\n"); !strings.Contains(header, "─") || strings.Contains(header, "╌") {
		t.Errorf("pending thread lost its solid outer frame: %q", header)
	}
	for _, published := range []review.Comment{
		{ID: "new-root", GitHubID: 1, Body: "Imported comment"},
		{ID: "sent-reply", Body: "Published comment"},
	} {
		layout := app.layoutThread(published, 60, nil)
		if row := ansi.Strip(layout.lines[0]); strings.Contains(row, "● Pending") || strings.Contains(row, "╌") {
			t.Errorf("published comment is marked pending: %q", row)
		}
	}
}

func TestLocalReviewPendingThreads(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "Text")
	app.session = &review.Session{CJ: review.NewCritJSON()}
	app.session.CJ.ReviewRound = 2
	thread := review.Comment{ID: "root", Author: "Sam", ReviewRound: 1, Body: "Comment",
		Replies: []review.Reply{{ID: "reply", Author: "Sam", ReviewRound: 2, Body: "Reply"}}}
	check := func(wantRoot, wantReply bool) {
		t.Helper()
		layout := app.layoutThread(thread, 60, nil)
		for i, want := range []bool{wantRoot, wantReply} {
			row := ansi.Strip(layout.lines[layout.starts[i]])
			if strings.Contains(row, "● Pending") != want || strings.Contains(row, "╌") != want {
				t.Errorf("comment %d pending = %v, got %q", i, want, row)
			}
		}
	}
	check(false, true)
	thread.ReviewRound = 2
	check(true, true)
	app.session.CJ.RoundState.Finished = true
	check(false, false)
}
