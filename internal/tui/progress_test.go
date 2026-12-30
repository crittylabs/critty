package tui

import (
	"fmt"
	"slices"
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

func progressTestApp(t *testing.T, complete bool) AppModel {
	t.Helper()
	app, _ := formTestAppWithContent(t, "- [ ] First check <!-- form: id=first required -->\n- [ ] Second check <!-- form: id=second required -->\n- [ ] Small <!-- form: id=required-choice value=small required -->\n- [ ] Large <!-- form: id=required-choice value=large required -->\n- [ ] Consent <!-- form: id=consent consent -->\n- [ ] Extra <!-- form: id=extra -->\n- [ ] Left <!-- form: id=optional-choice value=left -->\n- [ ] Right <!-- form: id=optional-choice value=right -->\n")
	app.tabs[0].state.Comments = []review.Comment{
		{ID: "done", Scope: "file", Body: "Completed", Resolved: true},
		{ID: "pending", StartLine: 3, EndLine: 3, Body: "Pending", Resolved: complete},
	}
	app.toggleForm(1)
	if complete {
		for _, line := range []int{2, 4, 5, 6, 8} {
			app.toggleForm(line)
		}
	}
	app.recalculateLayout()
	return app
}

func TestSubmitProgressCountersFocusAndNavigate(t *testing.T) {
	t.Parallel()
	for _, complete := range []bool{false, true} {
		for index, kind := range []progressKind{progressThreads, progressRequiredChecks, progressRequiredChoices, progressOptionalChecks, progressOptionalChoices} {
			t.Run(fmt.Sprintf("complete=%t/kind=%d", complete, kind), func(t *testing.T) {
				app := progressTestApp(t, complete)
				app.icons = icons.Set(complete)
				app.activeTab = 1
				app.openFinishModal()
				app.modalTextarea.SetValue("Keep this overall draft.")
				app.modalFocus = app.finishVerdictFocus()
				for range index + 1 {
					app = pressKey(app, tea.KeyTab)
				}
				if app.modalFocus != finishProgressStart+int(kind) || app.modalTextarea.Focused() {
					t.Fatal("Tab did not focus the requested progress counter")
				}
				app, cmd := pressKeyCmd(app, tea.KeyEnter)
				if isQuit(cmd) || app.modal != noModal || app.activeTab != 0 || app.finishDraft != "Keep this overall draft." {
					t.Fatal("progress navigation submitted or lost the draft")
				}
				if kind == progressThreads {
					want := "pending"
					if complete {
						want = "done"
					}
					if app.selectedCommentID() != want {
						t.Fatalf("thread target = %s, want %s", app.selectedCommentID(), want)
					}
				} else {
					want := map[progressKind]int{progressRequiredChecks: 2, progressRequiredChoices: 3, progressOptionalChecks: 5, progressOptionalChoices: 7}[kind]
					if complete && kind == progressRequiredChecks {
						want = 1
					}
					if app.tab().cursorLine != want || !app.tab().cursorOnForm {
						t.Fatalf("form target = %d, want %d", app.tab().cursorLine, want)
					}
				}
			})
		}
	}
}

func TestProgressCounterUsesSameFillOnLabelAndEdges(t *testing.T) {
	app := AppModel{icons: icons.Nerd}
	runes, styles := renderedCells(app.renderProgressCount(progressCount{kind: progressThreads, total: 1}, true))
	if len(styles) < 3 {
		t.Fatalf("progress counter has %d cells", len(styles))
	}
	label := styles[1]
	if label.Attrs&uv.AttrBold == 0 || label.Attrs&uv.AttrReverse != 0 {
		t.Fatal("counter label should be bold with an explicit background")
	}
	for i, cell := range styles[1 : len(styles)-1] {
		if cell.Underline == 0 || !sameColor(cell.UnderlineColor, label.Fg) {
			t.Errorf("underline on %q has inconsistent styling: %+v", runes[i+1], cell)
		}
	}
	for _, edge := range []uv.Style{styles[0], styles[len(styles)-1]} {
		if !sameColor(edge.Fg, label.Bg) || edge.Attrs&(uv.AttrBold|uv.AttrReverse) != 0 {
			t.Errorf("counter edge style %+v does not match the label's fill", edge)
		}
	}
}

func TestProgressCounterSpacing(t *testing.T) {
	app := progressTestApp(t, false)
	for _, tc := range []struct {
		symbols   icons.Set
		separator string
	}{{icons.Plain, "▌▐"}, {icons.Nerd, " "}} {
		app.icons = tc.symbols
		row, _ := app.layoutProgressCounts(0, 0, -1)
		labels := strings.Split(ansi.Strip(row), tc.separator)
		if len(labels) != len(app.progressCounts()) {
			t.Fatalf("unexpected spacing between counters: %q", ansi.Strip(row))
		}
		for _, label := range labels {
			if strings.HasSuffix(strings.TrimSuffix(label, tc.symbols.Edge(icons.PillRight)), " ") {
				t.Fatalf("unexpected padding after icon: %q", label)
			}
		}
	}
	app.width, app.icons = 150, icons.Nerd
	header, layout := app.renderHeaderLayout()
	rect := layout.progressRegions[0].rect
	row := strings.Split(header, "\n")[rect.top]
	runes, styles := renderedCells(ansi.Cut(row, rect.left-2, rect.left+1))
	if len(runes) != 3 || string(runes[1:]) != " " || !sameColor(styles[1].Bg, styles[2].Bg) || sameColor(styles[0].Bg, styles[1].Bg) {
		t.Fatalf("missing header gap between the line position and the first counter: %q", string(runes))
	}
}

func TestProgressCounterMouseRegionsSurviveWrappingAndResize(t *testing.T) {
	sizes := []tea.WindowSizeMsg{{Width: 110, Height: 30}, {Width: 40, Height: 16}, {Width: 80, Height: 24}}
	kinds := []progressKind{progressThreads, progressRequiredChecks, progressRequiredChoices, progressOptionalChecks, progressOptionalChoices}
	// Pairwise: every pair of kind, size, color scheme, and modal values occurs.
	for k, kind := range kinds {
		for i, size := range sizes {
			dark, modal := (k+i)%2 == 0, (k/2+i)%2 == 1
			initAdaptiveStyles(dark)
			app := progressTestApp(t, false)
			app.icons = icons.Set((k+i/2)%2 == 0)
			app.activeTab = 1
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
			if modal {
				app.openFinishModal()
				app.modalTextarea.SetValue("Mouse navigation draft.")
			} else {
				app.tab().selecting = true
				app.tab().selectAnchor, app.tab().cursorLine = 1, 2
			}
			app, _ = updateApp(app, size)
			var rect mouseRect
			found := false
			if modal {
				for _, region := range app.modalMouseRegions() {
					if !region.action.dialog && !region.action.close && region.action.focus == finishProgressStart+int(kind) {
						rect, found = region.rect, true
					}
				}
			} else {
				_, layout := app.renderReviewScreen()
				for _, region := range layout.progressRegions {
					if region.kind == kind {
						rect, found = region.rect, true
					}
					if region.rect.bottom > app.headerHeight() {
						t.Fatal("header counter overlaps the content tabs")
					}
				}
			}
			if !found || rect.left < 0 || rect.right > app.width || rect.top < 0 || rect.bottom > app.height {
				t.Fatalf("counter %d unreachable in %v, modal=%t: %+v", kind, size, modal, rect)
			}
			for _, count := range app.progressCounts() {
				if count.kind == kind {
					row := strings.Split(app.View().Content, "\n")[rect.top]
					if text := ansi.Strip(ansi.Cut(row, rect.left, rect.right)); text != ansi.Strip(app.renderProgressCount(count, false)) {
						t.Fatalf("counter mouse region contains %q, want %q", text, ansi.Strip(app.renderProgressCount(count, false)))
					}
				}
			}
			app, cmd := clickMouseCmd(app, rect.right-1, rect.top)
			if isQuit(cmd) || app.modal != noModal || app.activeTab != 0 {
				t.Fatal("clicking a progress counter did not navigate")
			}
			if modal && app.finishDraft != "Mouse navigation draft." {
				t.Fatal("clicking a counter discarded the overall draft")
			}
			app = pressKey(app, tea.KeyTab)
			if app.activeTab != 1 {
				t.Fatal("header counters intercepted file-tab navigation")
			}
		}
	}
	initAdaptiveStyles(true)
}

func TestProgressIncludesOverallThreadsOnce(t *testing.T) {
	app := progressTestApp(t, true)
	app.session.CJ.ReviewComments = []review.Comment{{ID: "overall", Scope: "review", Body: "Overall", Resolved: false}}
	if !app.jumpToProgress(progressThreads) || app.selectedCommentID() != "overall" || app.tab().path != overallCommentsPath {
		t.Fatal("thread counter did not navigate to the unresolved overall thread")
	}
	for _, count := range app.progressCounts() {
		if count.kind == progressThreads && (count.complete != 2 || count.total != 3) {
			t.Fatalf("overall threads counted twice: %+v", count)
		}
	}
}

func TestEmptyProgressDoesNotDismissSubmit(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	app.openFinishModal()
	if app.jumpToProgress(progressThreads) || app.modal != finishModal {
		t.Fatal("empty counter dismissed Submit")
	}
	for _, pr := range []bool{false, true} {
		if pr {
			app.session.CJ.GitHub = &github.Snapshot{}
		}
		header, layout := app.renderHeaderLayout()
		submit, _ := app.finishModalContent(80)
		if len(layout.progressRegions) != 0 || strings.Contains(ansi.Strip(header), "0/0") || strings.Contains(ansi.Strip(submit), "0/0") {
			t.Fatalf("PR=%t: empty counters in header or Submit", pr)
		}
	}
}

func TestHeaderProgressPositionDoesNotDependOnPathLength(t *testing.T) {
	t.Parallel()
	for _, width := range []int{40, 80, 110} {
		app := progressTestApp(t, false)
		app.width = width
		app.tabs[0].attachment.Source = "a.md"
		_, shortHeader := app.renderHeaderLayout()
		short := shortHeader.progressRegions
		app.tabs[0].attachment.Source = strings.Repeat("long-directory/", 12) + "review.md"
		_, longHeader := app.renderHeaderLayout()
		long := longHeader.progressRegions
		if len(short) != len(long) || len(short) == 0 {
			t.Fatal("path length changed the counter layout")
		}
		for i := range short {
			if short[i] != long[i] {
				t.Fatalf("width %d: path length moved counter %d", width, i)
			}
			if i == len(short)-1 || short[i+1].rect.top != short[i].rect.top {
				if short[i].rect.right != width {
					t.Fatalf("width %d: right edge = %d", width, short[i].rect.right)
				}
			}
		}
	}
}

func TestUnansweredFormsCountersNavigate(t *testing.T) {
	t.Parallel()
	for _, mouse := range []bool{false, true} {
		app := progressTestApp(t, false)
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 110, Height: 30})
		app.openFinishModal()
		app.modalTextarea.SetValue("Keep this draft.")
		app.finishVerdict = review.VerdictApprove
		app.doFinish()
		content, _ := app.finishFormsContent(70)
		plain := ansi.Strip(content)
		if strings.Index(plain, "Required items") >= strings.Index(plain, "Review r") || strings.Index(plain, "Cancel esc") >= strings.Index(plain, "1/2") {
			t.Fatalf("unexpected confirmation order: %s", plain)
		}
		if mouse {
			for _, region := range app.modalMouseRegions() {
				if region.action.focus == finishProgressStart+int(progressRequiredChecks) && !region.action.dialog && !region.action.close {
					app, _ = clickMouseCmd(app, region.rect.left, region.rect.top)
					break
				}
			}
		} else {
			app = pressKey(app, tea.KeyTab)
			app = pressKey(app, tea.KeyTab)
			app = pressKey(app, tea.KeyEnter)
		}
		if app.modal != noModal || app.tab().cursorLine != 2 || !app.tab().cursorOnForm || app.finishDraft != "Keep this draft." {
			t.Fatal("confirmation counter did not navigate while preserving the draft")
		}
	}
}

func TestResolveConfirmationCountersNavigateWithoutApproving(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		width int
		mouse bool
	}{{40, false}, {40, true}, {110, true}} {
		for index, kind := range []progressKind{progressThreads, progressRequiredChecks, progressRequiredChoices, progressOptionalChecks, progressOptionalChoices} {
			// Exercise all counters in the wrapped dialog. The outer counters
			// also cover the ends of the unwrapped mouse layout.
			if tc.width == 110 && kind != progressThreads && kind != progressOptionalChoices {
				continue
			}
			app := progressTestApp(t, false)
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: tc.width, Height: 24})
			app.toggleForm(2)
			app.toggleForm(3)
			app.openFinishModal()
			app.modalTextarea.SetValue("Keep resolve confirmation draft.")
			app.finishVerdict = review.VerdictApprove
			app.doFinish()
			if app.modal != finishResolveModal {
				t.Fatal("approval did not open Resolve All")
			}
			if tc.mouse {
				for _, region := range app.modalMouseRegions() {
					if !region.action.dialog && !region.action.close && region.action.focus == finishProgressStart+int(kind) {
						app, _ = clickMouseCmd(app, region.rect.left, region.rect.top)
						break
					}
				}
			} else {
				for range index + 1 {
					app = pressKey(app, tea.KeyTab)
				}
				app = pressKey(app, tea.KeyEnter)
			}
			if app.modal != noModal || app.finishDraft != "Keep resolve confirmation draft." || app.session.CJ.RoundState.Finished || app.unresolvedTotal() != 1 {
				t.Fatalf("width=%d mouse=%t kind=%d: counter submitted, resolved, or lost draft", tc.width, tc.mouse, kind)
			}
		}
	}
}

func TestTabFormIndicatorsTrackPendingAndCompletedForms(t *testing.T) {
	for _, dark := range []bool{true, false} {
		initAdaptiveStyles(dark)
		app := progressTestApp(t, false)
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 40, Height: 16})
		if row := app.renderTabBar(); lipgloss.Width(row) > app.contentPaneWidth() || !strings.Contains(ansi.Strip(row), "☐○☐○") {
			t.Fatalf("small terminal lost the indicators or overflowed: %q", row)
		}
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 110, Height: 30})
		for _, step := range []struct {
			lines []int
			want  string
		}{
			{want: "☐○☐○"},
			{lines: []int{2}, want: "○☐○"},
			{lines: []int{3}, want: "☐○"},
			{lines: []int{5, 6}, want: "○"},
			{lines: []int{7}, want: "☑●"},
			{lines: []int{7}, want: "○"},
			{lines: []int{8}, want: "☑●"},
		} {
			for _, line := range step.lines {
				app.toggleForm(line)
			}
			indicators := app.tabFormIndicators()
			if got := ansi.Strip(indicators[0].fit(-1)); got != step.want || indicators[1].fit(-1) != "" {
				t.Fatalf("indicators = %q, want %q on the form tab only", indicators, step.want)
			}
			label := strings.TrimSuffix(ansi.Strip(app.renderTabWidth(app.tabLabels(), 0, 0)), app.icons.Edge(icons.TabRight))
			want := "💬" + step.want + "✅"
			if !strings.HasSuffix(label, want) {
				t.Fatalf("indicators are not at the title's right end: %q", label)
			}
			row := strings.Split(ansi.Strip(app.fileTree.viewport.GetContent()), "\n")[app.fileTree.cursor]
			if !strings.Contains(row, "form.md") || !strings.HasSuffix(row, want) || ansi.StringWidth(row) != app.fileTree.viewport.Width() {
				t.Fatalf("expected %q at the right edge of the form row: %q", want, row)
			}
			if step.want == "☑●" {
				for _, surface := range []string{app.renderTabBar(), app.fileTree.viewport.GetContent()} {
					runes, styles := renderedCells(surface)
					for _, mark := range "☑●" {
						i := slices.Index(runes, mark)
						if i < 0 || !sameColor(styles[i].Fg, progressColors.complete) {
							t.Fatalf("missing green %c on form surface: %q", mark, surface)
						}
					}
				}
			}
		}
		app.toggleResolve("pending")
		for _, surface := range []string{app.renderTabBar(), app.fileTree.viewport.GetContent()} {
			plain := ansi.Strip(surface)
			if !strings.Contains(plain, "☑●✅") || strings.Contains(plain, "💬") {
				t.Fatalf("expected only the resolved thread mark beside the completed form: %q", plain)
			}
		}
		app.icons = icons.Nerd
		app.toggleResolve("pending")
		for _, surface := range []string{app.renderTabBar(), app.fileTree.viewport.GetContent()} {
			plain := ansi.Strip(surface)
			if !strings.Contains(plain, app.icons.Glyph(icons.Comment, "")) || !strings.Contains(plain, app.icons.Glyph(icons.CommentResolved, "")) {
				t.Fatalf("reopened thread should appear alongside the resolved thread: %q", plain)
			}
		}
	}
	initAdaptiveStyles(true)
}

func TestPRThreadProgressCountsAndTargets(t *testing.T) {
	app, _ := newFinishTestApp(t, []review.Comment{
		{ID: "draft", Scope: "file"},
		{ID: "github", GitHubID: 8, Scope: "file", Resolved: true},
		{ID: "asked", AskAI: true, AIOnly: true, Scope: "file", ContextID: "github"},
	})
	app.session.CJ.GitHub = &github.Snapshot{Viewed: map[string]bool{"test.go": false}}
	attachment := newFileTab("attachments/story.md", nil)
	attachment.state = &fileReview{Comments: []review.Comment{
		{ID: "note", Scope: "file"},
		{ID: "answered", Scope: "file", AskAI: true, AIOnly: true, Replies: []review.Reply{{ID: "answer", Body: "Answer"}}},
	}}
	app.tabs = append(app.tabs, attachment)
	marks := app.tabIndicators()
	for _, tc := range []struct {
		width        int
		source, note string
	}{{-1, "🗨︎", "💬🗨︎"}, {1, "🗨︎", "…"}} {
		if ansi.Strip(marks[0].fit(tc.width)) != tc.source || ansi.Strip(marks[1].fit(tc.width)) != tc.note {
			t.Fatalf("width %d: source and attachment marks %v", tc.width, marks)
		}
	}
	counts := app.progressCounts()
	if len(counts) != 2 || counts[0] != (progressCount{progressThreads, 1, 1}) || counts[1] != (progressCount{progressAskAI, 1, 2}) {
		t.Fatalf("counts: %+v", counts)
	}
	for _, kind := range []progressKind{progressAskAI, progressThreads} {
		tab, target, ok := app.firstProgressTarget(kind)
		if !ok || tab != 0 || target.id != "github" {
			t.Fatalf("counter %v target: %d, %+v", kind, tab, target)
		}
	}
}

func TestPRFileIndicators(t *testing.T) {
	app := progressTestApp(t, true)
	tab := &app.tabs[1]
	app.session.CJ.GitHub = &github.Snapshot{Viewed: map[string]bool{tab.path: false}}
	app.syncFileTree()
	rowIndex := slices.Index(treeRowPaths(app), tab.path)
	if rowIndex < 0 {
		t.Fatal("missing test file in Files")
	}
	ask := review.Comment{ID: "ask", AIOnly: true, AskAI: true, Replies: []review.Reply{{Body: "Answer"}}}
	resolved := ask
	resolved.Resolved = true
	for _, tc := range []struct {
		name          string
		comments      []review.Comment
		bubble, check bool
	}{
		{"answered but open", []review.Comment{ask}, true, false},
		{"resolved private question", []review.Comment{resolved}, false, true},
		{"linked draft", []review.Comment{resolved, {ID: "draft", ContextID: "ask"}}, true, false},
		{"resolved PR with private question", []review.Comment{{ID: "pr", GitHubID: 1, Resolved: true}, {ID: "local", AIOnly: true, AskAI: true, Resolved: true, ContextID: "pr"}}, true, false},
		{"independent discussions", []review.Comment{resolved, {ID: "pr", GitHubID: 2}}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tab.state = &fileReview{Comments: tc.comments}
			for _, font := range []icons.Set{icons.Plain, icons.Nerd} {
				app.icons = font
				bubble := font.Glyph(icons.LocalDiscussion, "🗨︎")
				check := font.Glyph(icons.Check, "✓")
				for _, viewed := range []bool{false, true} {
					app.session.CJ.RoundState.Viewed = nil
					if viewed {
						app.session.CJ.RoundState.Viewed = map[string]string{tab.path: "reviewed"}
					}
					for _, width := range []int{lipgloss.Width(bubble), 32} {
						app.fileTree.viewport.SetWidth(width)
						app.renderFileTree()
						row := strings.Split(app.fileTree.viewport.GetContent(), "\n")[rowIndex]
						title := app.renderTabWidth(app.tabLabels(), 1, width)
						for _, surface := range []string{row, title} {
							plain := ansi.Strip(surface)
							for _, mark := range []struct {
								glyph string
								show  bool
							}{{bubble, tc.bubble}, {check, tc.check && (!tc.bubble || width == 32)}} {
								glyph := strings.TrimSpace(mark.glyph)
								if lipgloss.Width(surface) > width || strings.Contains(plain, glyph) != mark.show {
									t.Fatalf("nerd=%t viewed=%t width=%d: %q in %q, want %t", font, viewed, width, glyph, plain, mark.show)
								}
								if mark.show && !sameColor(sourceWordStyle(t, surface, glyph).Fg, aiThreadStyle().GetForeground()) {
									t.Fatalf("expected purple %q in %q", glyph, surface)
								}
							}
						}
					}
				}
			}
		})
	}
}
