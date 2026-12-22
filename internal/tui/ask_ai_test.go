package tui

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestAskAIFromSourceThreadAndEditor(t *testing.T) {
	t.Parallel()
	for _, surface := range []string{"source", "thread", "editor"} {
		t.Run(surface, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "one\ntwo\n")
			app.width, app.height = 100, 34
			app.recalculateLayout()
			app.focused = contentPane
			tab := app.tab()
			app.session.CJ.GitHub = &github.Snapshot{Viewed: map[string]bool{tab.path: false}}
			events := make(chan FinishEvent, 1)
			app.finishCh = events
			tab.cursorLine = 1
			if surface == "thread" {
				tab.state.Comments = []review.Comment{{ID: "public", GitHubID: 42, Body: "Already published", Scope: "line", StartLine: 1}}
				app.persist()
				tab.cursorOnAnnotation = true
				tab.cursorAnnoIdx = 0
			} else if surface == "editor" {
				app.openLineComment()
				app.modalTextarea.SetValue("Draft in progress")
			}
			app = pressAltKey(app, 'a')
			if app.askAI == nil || app.modalTextarea.Value() != "" {
				t.Fatal("missing separate question editor")
			}
			app.modalTextarea.SetValue("Why this line?")
			app, cmd := updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			if cmd == nil || app.modal != noModal || app.prDraftExit != "" || len(events) != 0 || app.err != nil {
				t.Fatalf("saving a question should return to the review: %v", app.err)
			}
			app.openFinishModal()
			if app.modalFocus != finishSendAI || app.finishAIQuestions != 1 {
				t.Fatal("Ask AI should be the default for an unanswered question")
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
			event := takeEvent(t, events)
			got := app.sessionComments(tab.path)
			if event.DraftExit != DraftAskedAI || len(event.AIQuestions) != 1 || len(got) == 0 || !got[0].AIOnly || got[0].ID != event.AIQuestions[0].ThreadID || got[0].Body != "Why this line?" || got[0].StartLine != 1 {
				t.Fatalf("unexpected question: %+v, %+v", event, got)
			}
			if surface != "source" && (len(got) != 2 || got[0].ContextID != got[1].ID || got[1].AIOnly) {
				t.Fatalf("lost public thread: %+v", got)
			}
			if surface == "editor" && got[1].Body != "Draft in progress" {
				t.Fatal("lost draft text")
			}
			if surface == "thread" && got[1].GitHubID != 42 {
				t.Fatal("changed published comment")
			}
			if err := app.session.AppendReply(got[0].ID, "Private answer", "Agent", "", false, tab.path); err != nil {
				t.Fatal(err)
			}
			app.refreshSavedComments()
			app.openFinishModal()
			if app.modalFocus != finishComment || app.finishAIQuestions != 0 {
				t.Fatal("an answered question still changes the submission default")
			}
			if surface != "source" && !strings.Contains(review.FormatCommentsText(app.session.CJ.ListComments(false), false), "[Local]") {
				t.Fatal("missing local label")
			}
		})
	}
}

func TestApproveShortcutWithUnansweredQuestion(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "source")
	app.session.CJ.GitHub = &github.Snapshot{}
	app.tab().state.Comments = []review.Comment{{ID: "q", AskAI: true, AIOnly: true, Body: "Question", Scope: "file"}}
	events := make(chan FinishEvent, 1)
	app.finishCh = events
	app.openFinishModal()
	app = pressKey(app, 'A')
	if app.modalFocus != finishApprove || app.finishVerdict != review.VerdictApprove || len(events) != 0 {
		t.Fatal("A should select Approve without sending anything")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if event := takeEvent(t, events); !event.Approved || len(event.AIQuestions) != 0 {
		t.Fatalf("expected an approval: %+v", event)
	}
}

func TestAttachmentCommentEditorQueuesQuestions(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "Story\n")
	app.tab().attachment = &review.AttachedDocument{Name: "Story.md"}
	app.session.CJ.GitHub = &github.Snapshot{}
	app.openLineComment()
	if app.canAskAI() || app.commentEditorTitle("Add Comment") != "Ask AI · Local discussion" {
		t.Fatal("attachment editor should identify the local discussion without a tab switch")
	}
	app.modalTextarea.SetValue("Why this change?")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	questions := app.session.CJ.UnansweredAIQuestions()
	if len(questions) != 1 || questions[0].ReplyID != "" {
		t.Fatalf("attachment question: %+v", questions)
	}
	id := questions[0].ThreadID
	if err := app.session.AppendReply(id, "An answer", "Agent", "", false, app.tab().path); err != nil {
		t.Fatal(err)
	}
	app.refreshSavedComments()
	app.modal, app.editingID = replyModal, id
	app.modalTextarea.SetValue("What about the other case?")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	questions = app.session.CJ.UnansweredAIQuestions()
	if len(questions) != 1 || questions[0].ThreadID != id || questions[0].ReplyID == "" {
		t.Fatalf("attachment follow-up: %+v", questions)
	}
}

func TestPREditorTabsShareThread(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "one\ntwo\n")
	app.width, app.height = 100, 36
	app.recalculateLayout()
	app.focused = contentPane
	tab := app.tab()
	app.session.CJ.GitHub = &github.Snapshot{Viewed: map[string]bool{tab.path: false}}
	tab.cursorLine = 1
	app.openLineComment()
	app = pressAltKey(app, 'a')
	app = pressAltKey(app, 'a')
	if err := app.saveEditorDraft(); err != nil {
		t.Fatal(err)
	}
	app.modalTextarea.SetValue("Public draft")
	tabPositions := func() [4]int {
		var regions []modalMouseRegion
		view, _ := app.layoutCommentTextarea("", "", 80, &regions)
		line, _, _ := strings.Cut(ansi.Strip(view), "\n")
		key := strings.Index(line, "M-a")
		if key <= strings.Index(line, "Ask AI") || !strings.Contains(line, "⇄ M-a") || strings.Count(line, "M-a") != 1 {
			t.Fatalf("misplaced switch guide: %s", line)
		}
		return [4]int{strings.Index(line, "PR comment"), strings.Index(line, "Ask AI"), key, strings.Index(line, "─")}
	}
	publicPositions := tabPositions()
	app = pressAltKey(app, 'a')
	if got := tabPositions(); got != publicPositions {
		t.Fatalf("tab labels or rail moved: %v -> %v", publicPositions, got)
	}
	background := strings.Repeat(strings.Repeat(" ", 100)+"\n", 36)
	view, _ := app.renderWithModalLayout(background)
	if line, tabs := strings.Index(view, "one"), strings.Index(view, "PR comment"); line < 0 || tabs <= line || !strings.Contains(view, "┃") {
		t.Fatal("missing source excerpt on Ask AI tab")
	}
	app.modalTextarea.SetValue("Private question?")
	clicked := false
	for _, region := range app.modalMouseRegions() {
		if region.action.focus == askAIFocus {
			model, _ := app.handleTextModalMouse(tea.Mouse{X: region.rect.left, Y: region.rect.top, Button: tea.MouseLeft})
			app = *model.(*AppModel)
			clicked = true
			break
		}
	}
	if !clicked {
		t.Fatal("missing clickable PR comment tab")
	}
	if app.privateEditor() || app.modalTextarea.Value() != "Public draft" || len(tab.state.Comments) != 0 {
		t.Fatal("switching tabs must retain unpublished text")
	}
	if err := app.saveEditorDraft(); err != nil {
		t.Fatal(err)
	}
	app.modal, app.otherEditor, app.editorDraft = noModal, nil, nil
	app.resumeEditorDraft()
	app = pressAltKey(app, 'a')
	if !app.privateEditor() || app.modalTextarea.Value() != "Private question?" {
		t.Fatal("lost the private tab during resume")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	qs := app.session.CJ.UnansweredAIQuestions()
	if len(qs) != 1 {
		t.Fatalf("questions: %+v", qs)
	}
	app = pressAltKey(app, 'a')
	if app.modalTextarea.Value() != "Private question?" {
		t.Fatal("reopening Ask AI should edit the pending question")
	}
	app.modalTextarea.SetValue("Revised question?")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if pending := app.session.CJ.UnansweredAIQuestions(); len(pending) != 1 || pending[0] != qs[0] {
		t.Fatalf("duplicate question: %+v", pending)
	}
	if err := app.session.AppendReply(qs[0].ThreadID, "Private answer", "Agent", "", false, tab.path); err != nil {
		t.Fatal(err)
	}
	app.refreshSavedComments()
	threads := app.visibleThreads(app.tab())
	if len(threads) != 1 || threads[0].Body != "Public draft" {
		t.Fatalf("threads: %+v", threads)
	}
	layout := app.layoutThread(threads[0], 85, nil)
	view = strings.Join(layout.lines, "\n")
	q, a, d := strings.Index(view, "Revised question?"), strings.Index(view, "Private answer"), strings.Index(view, "Public draft")
	if q < 0 || a <= q || d <= a {
		t.Fatalf("messages out of order: %s", view)
	}
	if len(app.annotationsAfterLine(1, "")) != 1 || len(app.commentTargets(app.activeTab)) != 1 {
		t.Fatal("multiple navigation targets for a single discussion")
	}
	checkCount := func(want string) {
		t.Helper()
		label := ansi.Strip(strings.Join(app.sidebarTabs(), ""))
		if len(app.tab().sidebarItems) != 1 || !strings.Contains(label, want) {
			t.Fatalf("expected one mixed thread and %q, got %d rows and %q", want, len(app.tab().sidebarItems), label)
		}
	}
	checkCount("Comments (1)")
	app.toggleResolve(threads[0].ID)
	checkCount("Comments (0)")
	app.toggleResolve(threads[0].ID)
	checkCount("Comments (1)")
}
