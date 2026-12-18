package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestSubmitTitleMatchesFrame(t *testing.T) {
	t.Parallel()
	app, _ := formTestApp(t)
	app.openFinishModal()
	for _, verdict := range []review.Verdict{review.VerdictApprove, review.VerdictComment, review.VerdictReject} {
		app.finishVerdict = verdict
		rendered, layout := app.renderReviewScreen()
		for _, region := range layout.modalRegions {
			if !region.action.dialog {
				continue
			}
			row := strings.Split(rendered, "\n")[region.rect.top]
			cells := terminalRowCells(row, 0)
			title := strings.Index(ansi.Strip(row), "Submit review")
			if title < 0 {
				t.Fatalf("%s: no Submit title in top frame", verdict)
			}
			x := ansi.StringWidth(ansi.Strip(row)[:title])
			if !sameColor(cells[x].Style.Fg, cells[region.rect.left].Style.Fg) {
				t.Fatalf("%s: title color %v differs from frame color %v",
					verdict, cells[x].Style.Fg, cells[region.rect.left].Style.Fg)
			}
		}
	}
}

func TestSubmitPendingNotices(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"required", "threads", "optional", "optional-and-threads", "complete"} {
		app, _ := formTestApp(t)
		if state != "required" {
			app.toggleForm(2)
		}
		if state == "threads" || state == "complete" {
			app.toggleForm(3)
			app.toggleForm(5)
		}
		if state == "threads" || state == "optional-and-threads" {
			app.tab().state.Comments = []review.Comment{testComment()}
		}
		for _, verdict := range []review.Verdict{review.VerdictReject, review.VerdictComment} {
			app.finishVerdict = verdict
			if notice := app.finishNotices(70); notice != "" {
				t.Fatalf("%s: %s shows pending-item notices: %s", state, verdict, notice)
			}
		}
		app.finishVerdict = review.VerdictApprove
		notice := ansi.Strip(app.finishNotices(70))
		if strings.Contains(notice, "Required items") != (state == "required") || strings.Contains(notice, "Unresolved threads") != (state == "threads" || state == "optional-and-threads") || strings.Contains(notice, "Optional items") != (state == "required" || state == "optional" || state == "optional-and-threads") {
			t.Fatalf("%s: unexpected notices: %s", state, notice)
		}
	}
}

func TestFinishPendingSummary(t *testing.T) {
	t.Parallel()
	app, _ := formTestApp(t)
	app.tab().state.Comments = []review.Comment{testComment()}
	app.forms.Documents[0].Items[1].Required = true
	app.forms.Documents[0].Items[2].Required = true
	app.openFinishModal()
	content, _ := app.finishModalContent(70)
	plain := strings.Join(strings.Fields(ansi.Strip(content)), " ")
	const status = "▐0/1 💬▌▐0/1 ☐▌▐0/1 ○▌▐0/1 ☐▌"
	if !strings.Contains(plain, status) || strings.Index(plain, status) > strings.Index(plain, "Abort q") {
		t.Fatalf("progress counters are not above the buttons: %s", plain)
	}
	app.closeFinishModal()
	app.tab().cursorLine = 2
	app.toggleForm(2)
	app.toggleForm(4)
	app.toggleForm(5)
	app.toggleResolve(testComment().ID)
	if status, _ := app.layoutProgressCounts(70, 0, -1); ansi.Strip(status) != "▐1/1 💬▌▐1/1 ☑▌▐1/1 ●▌▐1/1 ☑▌" {
		t.Fatalf("completed counts or marks are wrong: %s", status)
	}
	app.forms.Documents[0].Items[1].Required = false
	app.forms.Documents[0].Items[2].Required = false
	if status, _ := app.layoutProgressCounts(90, 0, -1); ansi.Strip(status) != "▐1/1 💬▌▐1/1 ☑▌▐1/1 ☑▌▐1/1 ●▌" {
		t.Fatalf("optional choice counted alternatives instead of groups: %s", status)
	}
	app.forms.Documents[0].Items[3].Required = true
	app.toggleForm(5)
	if status, _ := app.layoutProgressCounts(90, 0, -1); ansi.Strip(status) != "▐1/1 💬▌▐1/2 ☐▌▐1/1 ●▌" {
		t.Fatalf("partially completed checkboxes used a completed mark: %s", status)
	}
}

func TestFinishFormsReviewAndCancelPreserveDraft(t *testing.T) {
	t.Parallel()
	for _, cancel := range []bool{false, true} {
		app, ch := formTestApp(t)
		app.activeTab = 1
		app.openFinishModal()
		app.modalTextarea.SetValue("Keep this overall comment.")
		app.finishVerdict = review.VerdictApprove
		_, cmd := app.doFinish()
		if isQuit(cmd) || app.modal != finishFormsModal || app.modalFocus != finishReviewForms {
			t.Fatal("approval did not default to reviewing pending forms")
		}
		key := tea.KeyEnter
		if cancel {
			key = tea.KeyEscape
		}
		app, cmd = pressKeyCmd(app, key)
		if isQuit(cmd) || app.finishDraft != "Keep this overall comment." || app.session.CJ.RoundState.ReviewCommentDraft != app.finishDraft {
			t.Fatal("pending-form action lost the draft or submitted")
		}
		if cancel {
			if app.modal != finishModal || app.finishVerdict != review.VerdictApprove || app.modalTextarea.Value() != app.finishDraft {
				t.Fatal("Cancel did not return to Submit with the decision and draft")
			}
		} else if app.modal != noModal || app.activeTab != 0 || app.tab().cursorLine != 2 || !app.tab().cursorOnForm {
			t.Fatal("Review did not jump to the first pending item across tabs")
		}
		select {
		case <-ch:
			t.Fatal("review/cancel emitted submission")
		default:
		}
		if err := app.SaveUnsubmittedDraft(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFinishUnviewedFormsByVerdict(t *testing.T) {
	t.Parallel()
	content := "# Form\n" + strings.Repeat("filler\n", 40) + "- [ ] Extra <!-- form: id=extra -->\n"
	for _, verdict := range []review.Verdict{review.VerdictApprove, review.VerdictComment, review.VerdictReject} {
		actions := []rune{'s', 'r'}
		if verdict != review.VerdictApprove {
			actions = []rune{'s'}
		}
		for _, action := range actions {
			t.Run(fmt.Sprintf("%s/%c", verdict, action), func(t *testing.T) {
				document := content
				if verdict != review.VerdictApprove {
					document += "- [ ] Confirm <!-- form: id=confirm required -->\n"
				}
				app, ch := formTestAppWithContent(t, document)
				if verdict != review.VerdictApprove {
					app.tab().state.Comments = []review.Comment{testComment()}
				}
				app.openFinishModal()
				app.modalTextarea.SetValue("Keep this overall comment.")
				app.finishVerdict = verdict
				_, cmd := app.doFinish()
				if verdict != review.VerdictApprove {
					if !isQuit(cmd) {
						t.Fatalf("feedback submission asked for confirmation: modal %v, err %v", app.modal, app.err)
					}
					event := takeEvent(t, ch)
					if event.Approved || event.Result.Verdict != verdict || len(event.Result.Consents) != 0 || app.session.CJ.RoundState.ReviewCommentDraft != "Keep this overall comment." {
						t.Fatalf("unexpected feedback submission: %+v", event)
					}
					return
				}
				if isQuit(cmd) || app.modal != finishFormsModal || !strings.Contains(ansi.Strip(app.View().Content), "not been viewed") {
					t.Fatal("unviewed optional item did not ask for confirmation")
				}
				app, cmd = pressKeyCmd(app, action)
				if action == 'r' {
					if isQuit(cmd) || app.modal != noModal || app.tab().cursorLine != 42 || len(app.unviewedForms()) != 0 {
						t.Fatal("Review did not show the unviewed item")
					}
					app.openFinishModal()
					app.finishVerdict = verdict
					_, cmd = app.doFinish()
				}
				if !isQuit(cmd) {
					t.Fatalf("submission did not continue: modal %v, err %v", app.modal, app.err)
				}
				event := takeEvent(t, ch)
				if event.Approved != (verdict == review.VerdictApprove) || app.session.CJ.RoundState.ReviewCommentDraft != "Keep this overall comment." {
					t.Fatalf("unexpected submission: %+v", event)
				}
			})
		}
	}
}

func TestApproveWithUnansweredOptionalForms(t *testing.T) {
	t.Parallel()
	for _, unresolved := range []bool{false, true} {
		app, ch := formTestApp(t)
		app.toggleForm(2)
		if unresolved {
			app.tab().state.Comments = []review.Comment{testComment()}
		}
		app.openFinishModal()
		app.modalTextarea.SetValue("Approve with optional answers empty.")
		app.finishVerdict = review.VerdictApprove
		if notice := app.optionalFormsNotice(70); !strings.Contains(ansi.Strip(notice), "You can still approve") || notice == ansi.Strip(notice) {
			t.Fatal("optional items lack a colored notice")
		}
		_, cmd := app.doFinish()
		if unresolved {
			if app.modal != finishResolveModal {
				t.Fatal("optional items bypassed thread confirmation")
			}
			app, cmd = pressKeyCmd(app, 'y')
		}
		if !isQuit(cmd) {
			t.Fatalf("optional items blocked approval: %v", app.err)
		}
		event := takeEvent(t, ch)
		if !event.Approved || event.Result.Consents["a"]["publish"] || event.Result.Documents[0].Answers["size"].Value != "" {
			t.Fatal("approval changed optional answers or granted consent")
		}
	}
}

func TestFinishFormsCannotProceedPastRequiredItems(t *testing.T) {
	t.Parallel()
	app, ch := formTestApp(t)
	app.openFinishModal()
	app.finishVerdict = review.VerdictApprove
	_, cmd := app.doFinish()
	if isQuit(cmd) || app.modal != finishFormsModal || app.modalFocus != finishReviewForms {
		t.Fatal("approval bypassed required items")
	}
	app.modalFocus = finishCancelForms
	app, cmd = pressKeyCmd(app, tea.KeyEnter)
	if isQuit(cmd) || app.modal != finishModal || app.session.CJ.RoundState.Finished {
		t.Fatal("Cancel submitted unanswered required items")
	}
	select {
	case <-ch:
		t.Fatal("unanswered required item emitted approval")
	default:
	}
}

func TestFinishPendingDialogsFitSmallTerminals(t *testing.T) {
	for _, tc := range []struct {
		dark, required, nerd bool
		width, height        int
	}{
		{true, true, false, 40, 12}, {false, false, false, 40, 12},
		{true, false, false, 54, 14}, {false, true, false, 54, 14},
		{true, true, false, 80, 24}, {false, false, false, 80, 24},
		{true, true, true, 40, 12}, {false, false, true, 54, 14},
	} {
		initAdaptiveStyles(tc.dark)
		app, _ := formTestAppWithContent(t, "- [ ] Confirm <!-- form: id=confirm required -->\n- [ ] Required choice <!-- form: id=required-choice value=chosen required -->\n- [ ] Optional choice <!-- form: id=optional-choice value=chosen -->\n- [ ] Consent <!-- form: id=publish consent -->\n- [ ] Optional checkbox <!-- form: id=extra -->\n")
		app.width, app.height = tc.width, tc.height
		app.icons = icons.Set(tc.nerd)
		app.tab().state.Comments = []review.Comment{testComment()}
		if !tc.required {
			app.toggleForm(1)
			app.toggleForm(2)
		}
		app.openFinishModal()
		for _, modal := range []modalType{finishModal, finishFormsModal} {
			app.modal = modal
			for _, region := range app.modalMouseRegions() {
				if region.action.dialog || region.action.textarea || region.action.scrollable {
					continue
				}
				if region.rect.top < 0 || region.rect.bottom > app.height || region.rect.right > app.width {
					t.Fatalf("modal %v has unreachable control in %+v: %+v", modal, tc, region)
				}
			}
		}
	}
	initAdaptiveStyles(true)
}

func TestFinishModalConfirmation(t *testing.T) {
	resolved := testComment()
	resolved.Resolved = true
	for _, tt := range []struct {
		name                  string
		comments              []review.Comment
		newFeedback, approved bool
	}{
		{name: "no comments", approved: true},
		{name: "resolved comments", comments: []review.Comment{resolved}, approved: true},
		{name: "existing unresolved feedback", comments: []review.Comment{testComment()}, approved: true},
		{name: "new feedback", comments: []review.Comment{testComment()}, newFeedback: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, ch := newFinishTestApp(t, tt.comments)
			app.newFeedback = tt.newFeedback
			app, cmd := pressKeyCmd(app, 'q')
			if isQuit(cmd) || app.modal != finishModal {
				t.Fatal("q did not open the Submit dialog")
			}
			wantFocus := finishComment
			wantVerdict := review.VerdictComment
			if tt.approved {
				wantVerdict = review.VerdictApprove
				wantFocus = finishApprove
			}
			if app.finishVerdict != wantVerdict {
				t.Fatalf("default verdict = %s, want %s", app.finishVerdict, wantVerdict)
			}
			if app.modalFocus != wantFocus || app.modalTextarea.Focused() {
				t.Fatalf("default focus = %d, want %d, input focused = %t", app.modalFocus, wantFocus, app.modalTextarea.Focused())
			}
			app, cmd = pressKeyCmd(app, tea.KeyEnter)
			if app.modal == finishResolveModal {
				app, cmd = pressKeyCmd(app, 'y')
			}
			if !isQuit(cmd) || app.modal != noModal {
				t.Fatal("confirmation did not close the modal and quit")
			}
			if event := takeEvent(t, ch); event.Approved != tt.approved {
				t.Errorf("approved = %t, want %t", event.Approved, tt.approved)
			}
		})
	}
}

func TestFinishModalBackReturnsToReview(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		app, ch := newFinishTestApp(t, []review.Comment{testComment()})
		app.width, app.height = 80, 24
		app.recalculateLayout()
		app = pressKey(app, 'q')
		var cmd tea.Cmd
		if mouse {
			rect := finishRegion(t, app, finishBack)
			assertRegionContainsRenderedText(t, app, rect, "Back ESC")
			app = clickMouse(app, rect.left, rect.top)
		} else {
			app, cmd = pressKeyCmd(app, tea.KeyEscape)
		}
		if isQuit(cmd) || app.modal != noModal {
			t.Fatalf("mouse %t: Back did not return to the review: modal %v", mouse, app.modal)
		}
		select {
		case <-ch:
			t.Fatalf("mouse %t: Back emitted a finish event", mouse)
		default:
		}
	}
}

func finishRegion(t *testing.T, app AppModel, focus int) mouseRect {
	t.Helper()
	for _, region := range app.modalMouseRegions() {
		if region.action.focus == focus && !region.action.dialog && !region.action.close && !region.action.textarea && !region.action.scrollable {
			return region.rect
		}
	}
	t.Fatalf("modal action %d not found", focus)
	return mouseRect{}
}

func TestMouseClickFinishModalConfirmActions(t *testing.T) {
	for _, tt := range []struct {
		name        string
		comments    []review.Comment
		newFeedback bool
		label       string
		focus       int
		approved    bool
	}{
		{name: "approve", label: "Approve", focus: finishApprove, approved: true},
		{name: "reject", label: "Reject", focus: finishReject},
		{name: "resolve all and approve", comments: []review.Comment{testComment()}, label: "Approve", focus: finishApprove, approved: true},
		{name: "comment", comments: []review.Comment{testComment()}, newFeedback: true, label: "Comment", focus: finishComment},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, ch := newFinishTestApp(t, tt.comments)
			app.newFeedback = tt.newFeedback
			app.width, app.height = 80, 24
			app.recalculateLayout()
			app = pressKey(app, 'q')
			rect := finishRegion(t, app, tt.focus)
			assertRegionContainsRenderedText(t, app, rect, tt.label)
			app, cmd := clickMouseCmd(app, rect.left, rect.top)
			if isQuit(cmd) || app.modal != finishModal {
				t.Fatal("radio selection submitted review")
			}
			select {
			case <-ch:
				t.Fatal("radio selection emitted a result")
			default:
			}
			rect = finishRegion(t, app, finishSubmit)
			app, cmd = clickMouseCmd(app, rect.right-1, rect.top)
			if app.modal == finishResolveModal {
				rect = finishRegion(t, app, 0)
				assertRegionContainsRenderedText(t, app, rect, "Resolve All")
				app.modalOpenedAt = time.Now().Add(-modalClickGuard)
				app, cmd = clickMouseCmd(app, rect.right-1, rect.top)
			}
			if !isQuit(cmd) || app.modal != noModal {
				t.Fatalf("finish action did not quit: modal %v", app.modal)
			}
			if event := takeEvent(t, ch); event.Approved != tt.approved {
				t.Errorf("approved = %t, want %t", event.Approved, tt.approved)
			}
		})
	}
}

func TestFinishModal_ExplicitApprovalResolvesAll(t *testing.T) {
	comment := testComment()
	app, ch := newFinishTestApp(t, []review.Comment{comment})
	app.session.CJ.ReviewComments = []review.Comment{{
		ID: "r_test01", Body: "overall feedback", CreatedAt: review.Now(),
	}}
	app, _ = pressKeyCmd(app, 'q')
	app.width = 80
	app.height = 24

	app = pressKey(app, 'a')
	app, cmd := pressKeyCmd(app, tea.KeyEnter)
	if app.modal != finishResolveModal || isQuit(cmd) {
		t.Fatal("approval did not request resolve-all confirmation")
	}
	app, cmd = pressKeyCmd(app, 'y')

	if !isQuit(cmd) {
		t.Fatal("expected approval to quit")
	}
	if ev := takeEvent(t, ch); !ev.Approved {
		t.Error("expected approved finish event")
	}
	if !app.tabs[0].state.Comments[0].Resolved {
		t.Error("expected file comment resolved")
	}
	if !app.session.CJ.ReviewComments[0].Resolved {
		t.Error("expected review comment resolved")
	}
	if got := app.tabs[0].state.Comments[0].ResolvedRound; got != 1 {
		t.Errorf("resolved round = %d, want 1", got)
	}
}

func TestExplicitSubmissionOutcomes(t *testing.T) {
	for _, verdict := range []review.Verdict{review.VerdictApprove, review.VerdictReject, review.VerdictComment} {
		for _, body := range []string{"", "Overall feedback.\nAnother line."} {
			t.Run(string(verdict)+"/"+body, func(t *testing.T) {
				app, ch := newFinishTestApp(t, []review.Comment{testComment()})
				app.newFeedback = true
				app.openFinishModal()
				app.modalTextarea.SetValue(body)
				_, cmd := app.submitReview(verdict)
				if !isQuit(cmd) {
					t.Fatalf("submission failed: %v", app.err)
				}
				if takeEvent(t, ch).Approved != (verdict == review.VerdictApprove) {
					t.Fatal("incorrect approval")
				}
				saved, err := review.OpenSession("", app.session.Key)
				if err != nil {
					t.Fatal(err)
				}
				if !saved.CJ.RoundState.Finished || saved.CJ.RoundState.Verdict != verdict {
					t.Fatalf("incorrect saved submission: %+v", saved.CJ.RoundState)
				}
				comment := saved.SubmissionComment()
				if body == "" {
					if comment != nil {
						t.Fatal("empty comment was created")
					}
				} else if comment == nil || comment.Body != body || comment.Scope != "review" || comment.Resolved != (verdict == review.VerdictApprove) {
					t.Fatalf("wrong overall comment: %+v", comment)
				}
			})
		}
	}
}

func TestSubmissionDraftAndAbort(t *testing.T) {
	app, ch := newFinishTestApp(t, nil)
	app.openFinishModal()
	app.modalTextarea.SetValue("Unsubmitted draft.")
	app.closeFinishModal()
	if len(app.session.CJ.ReviewComments) != 0 {
		t.Fatal("draft was submitted")
	}
	app.openFinishModal()
	if app.modalTextarea.Value() != "Unsubmitted draft." {
		t.Fatal("draft was lost")
	}
	_, cmd := app.requestFinishAbort()
	if isQuit(cmd) || app.modal != finishAbortModal {
		t.Fatal("abort did not request confirmation")
	}
	_, cmd = pressKeyCmd(app, 'y')
	if !isQuit(cmd) || app.session.CJ.RoundState.Finished {
		t.Fatal("abort submitted the review")
	}
	select {
	case <-ch:
		t.Fatal("abort emitted a submission")
	default:
	}
}

func TestSubmissionUnicodeInputAndLayout(t *testing.T) {
	for _, size := range [][2]int{{100, 24}, {60, 16}, {40, 12}} {
		app, _ := newFinishTestApp(t, nil)
		app.width, app.height = size[0], size[1]
		app.openFinishModal()
		rect := modalTextareaRect(t, app)
		app = clickMouse(app, rect.left, rect.top)
		app, _ = updateApp(app, tea.PasteMsg{Content: "日本語e\u0301\n" + strings.Repeat("長文", 30)})
		view := app.View()
		if view.Cursor == nil || !rect.contains(tea.Mouse{X: view.Cursor.X, Y: view.Cursor.Y}) {
			t.Fatalf("cursor outside textarea: %+v %+v", view.Cursor, rect)
		}
		if strings.Count(view.Content, "\n")+1 > size[1] {
			t.Fatalf("dialog exceeds terminal: %v", size)
		}
		for _, region := range app.modalMouseRegions() {
			if region.action.focus >= finishApprove && !region.action.dialog && !region.action.close && !region.action.scrollable {
				if region.rect.top < 0 || region.rect.bottom > size[1] {
					t.Fatalf("button unreachable: %+v in %v", region, size)
				}
			}
		}
		before := app.modalTextarea.Value()
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 'q', Text: "q"})
		if app.modalTextarea.Value() != before+"q" {
			t.Fatal("input shortcut swallowed q")
		}
	}
}

func TestExplicitApprovalRequiresConfirmations(t *testing.T) {
	t.Parallel()
	app, ch := formTestApp(t)
	app.openFinishModal()
	app.modalTextarea.SetValue("Approval comment")
	_, cmd := app.submitReview(review.VerdictApprove)
	if isQuit(cmd) || app.session.CJ.RoundState.Finished {
		t.Fatal("approved missing confirmations")
	}
	select {
	case <-ch:
		t.Fatal("approval event emitted")
	default:
	}
	app.modalTextarea.SetValue("Please complete the required confirmations.")
	_, cmd = app.submitReview(review.VerdictReject)
	if !isQuit(cmd) {
		t.Fatalf("reject failed: %v", app.err)
	}
	ev := takeEvent(t, ch)
	if ev.Approved || ev.Result.Verdict != review.VerdictReject || ev.Result.ReviewComment == nil || len(ev.Result.Consents) != 0 {
		t.Fatalf("wrong result: %+v", ev.Result)
	}
}

func TestResolveAllConfirmationCanBeDeclined(t *testing.T) {
	app, ch := newFinishTestApp(t, []review.Comment{testComment()})
	app.width, app.height = 80, 24
	app.openFinishModal()
	app.modalTextarea.SetValue("Preserved draft.")
	for _, cancel := range []rune{'n', tea.KeyEscape} {
		_, cmd := app.doFinish()
		if isQuit(cmd) || app.modal != finishResolveModal {
			t.Fatal("missing resolve-all confirmation")
		}
		app, cmd = pressKeyCmd(app, cancel)
		if isQuit(cmd) || app.modal != finishModal || app.modalTextarea.Value() != "Preserved draft." {
			t.Fatalf("declining with %q did not return with the draft", cancel)
		}
		if app.tab().state.Comments[0].Resolved || app.session.CJ.RoundState.Finished || len(app.session.CJ.ReviewComments) != 0 {
			t.Fatal("declining resolved or submitted feedback")
		}
		select {
		case <-ch:
			t.Fatal("declining emitted a finish event")
		default:
		}
	}
	_, cmd := app.doFinish()
	if isQuit(cmd) || app.modal != finishResolveModal {
		t.Fatal("retry skipped confirmation")
	}
	app, cmd = pressKeyCmd(app, 'y')
	if !isQuit(cmd) || !takeEvent(t, ch).Approved || !app.tab().state.Comments[0].Resolved {
		t.Fatal("confirmation did not resolve and approve")
	}
}

func TestDefaultVerdictConsidersOnlyUnresolvedFeedback(t *testing.T) {
	for _, scenario := range []string{"untouched", "resolve and unresolve", "resolved new comment", "new unresolved comment", "new reply", "edited comment"} {
		t.Run(scenario, func(t *testing.T) {
			old := testComment()
			old.Author = "Tester"
			app, _ := newFinishTestApp(t, []review.Comment{old})
			want := review.VerdictApprove
			switch scenario {
			case "resolve and unresolve":
				app.toggleResolve(old.ID)
				app.toggleResolve(old.ID)
			case "resolved new comment", "new unresolved comment":
				fresh := review.Comment{ID: "c_fresh", Author: app.author, Body: "New feedback.", ReviewRound: app.reviewRound(), Resolved: scenario == "resolved new comment"}
				app.tab().state.Comments = append(app.tab().state.Comments, fresh)
				app.noteFinishFeedback(app.tab().path, fresh.ID)
				app.newFeedback = true
				if !fresh.Resolved {
					want = review.VerdictComment
				}
			case "new reply":
				app.tab().state.Comments[0].Replies = []review.Reply{{ID: "rp_new", Author: app.author, Body: "More feedback.", ReviewRound: app.reviewRound()}}
				want = review.VerdictComment
			case "edited comment":
				app.modal, app.editingID = editModal, old.ID
				app.modalInitial = old.Body
				app.modalTextarea.SetValue("Changed feedback.")
				app.modalSubmit()
				want = review.VerdictComment
			}
			if got := app.defaultFinishVerdict(); got != want {
				t.Fatalf("default = %s, want %s", got, want)
			}
		})
	}
}

func TestResolveAllConfirmationFitsAndBackWorksByMouse(t *testing.T) {
	app, ch := newFinishTestApp(t, []review.Comment{testComment()})
	app.width, app.height = 40, 12
	app.openFinishModal()
	app.doFinish()
	if app.modal != finishResolveModal {
		t.Fatal("missing confirmation")
	}
	for _, region := range app.modalMouseRegions() {
		if region.action.dialog || region.action.close {
			continue
		}
		if region.rect.top < 0 || region.rect.bottom > app.height {
			t.Fatalf("unreachable confirmation action: %+v", region)
		}
		if region.action.focus == 1 {
			app = clickMouse(app, region.rect.left, region.rect.top)
			break
		}
	}
	if app.modal != finishModal {
		t.Fatal("Back did not return to Submit")
	}
	select {
	case <-ch:
		t.Fatal("Back emitted approval")
	default:
	}
}

func TestFinishAbortDeclineKeepsReviewOpen(t *testing.T) {
	app, ch := newFinishTestApp(t, []review.Comment{testComment()})
	app.openFinishModal()
	app.modalTextarea.SetValue("Preserve this draft.")
	for _, key := range []rune{'n', tea.KeyEscape, tea.KeyEnter, 'q'} {
		var cmd tea.Cmd
		app, cmd = pressKeyCmd(app, 'q')
		if isQuit(cmd) || app.modal != finishAbortModal {
			t.Fatal("abort did not ask")
		}
		app, cmd = pressKeyCmd(app, key)
		if isQuit(cmd) || app.modal != finishModal || app.modalTextarea.Value() != "Preserve this draft." || app.tab().state.Comments[0].Resolved || app.session.CJ.RoundState.Finished {
			t.Fatalf("declining abort with %q changed the review", key)
		}
		select {
		case <-ch:
			t.Fatal("declining abort emitted submission")
		default:
		}
	}
}

func TestFinishAbortConfirmationMouseAndSmallTerminal(t *testing.T) {
	app, ch := newFinishTestApp(t, nil)
	app.width, app.height = 40, 12
	app.openFinishModal()
	app.requestFinishAbort()
	found := false
	for _, region := range app.modalMouseRegions() {
		if region.action.close || region.action.dialog {
			continue
		}
		if region.rect.top < 0 || region.rect.bottom > app.height {
			t.Fatal("unreachable abort action")
		}
		if region.action.focus == 0 {
			_, cmd := clickMouseCmd(app, region.rect.right-1, region.rect.top)
			if !isQuit(cmd) || app.session.CJ.RoundState.Finished {
				t.Fatal("Abort click submitted or did not quit")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("Abort button missing")
	}
	select {
	case <-ch:
		t.Fatal("abort emitted submission")
	default:
	}
}

func TestFinishOverallHistoryStartsAtLatestComment(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	app.width, app.height = 80, 30
	app.session.CJ.ReviewComments = []review.Comment{
		{ID: "r_first", Scope: "review", Body: strings.Repeat("Older feedback.\n", 20)},
		{ID: "r_latest", Scope: "review", Body: "Latest overall feedback.\n" + strings.Repeat("More latest feedback.\n", 20)},
	}
	app.openFinishModal()
	content, regions := app.finishModalContent(50)
	if !strings.Contains(content, "Latest overall feedback.") {
		t.Fatal("latest overall feedback not visible on opening")
	}
	plain := ansi.Strip(content)
	previous := -1
	for _, text := range []string{"Latest overall feedback.", "Overall comment (optional)", "Approve", "0/2 💬", "Back"} {
		position := strings.Index(plain, text)
		if position <= previous {
			t.Fatalf("%q is missing or out of order: %s", text, plain)
		}
		previous = position
	}
	for _, region := range regions {
		if region.action.scrollable && (region.action.scrollOffset == 0 || region.action.scrollOffset == region.action.scrollMaxOffset) {
			t.Fatal("history did not start at the latest comment")
		}
	}
	app.scrollFinishReference(-1)
	if app.modalReferenceOffset < 0 {
		t.Fatal("history did not scroll from actual initial offset")
	}
}

func TestFinishCtrlSReturnsToSelectedVerdict(t *testing.T) {
	app, ch := newFinishTestApp(t, nil)
	app.openFinishModal()
	for _, focus := range []int{finishApprove, finishReject, finishComment, finishSubmit, finishBack, finishAbort} {
		app.modalFocus = focus
		var cmd tea.Cmd
		app, cmd = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		if isQuit(cmd) || app.modal != finishModal || app.modalFocus != focus {
			t.Fatal("C-s acted outside the overall editor")
		}
	}
	app.modalFocus = finishApprove
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if app.modalFocus != finishText || !app.modalTextarea.Focused() {
		t.Fatal("Shift+Tab did not focus the overall editor")
	}
	app, _ = updateApp(app, tea.PasteMsg{Content: "Overall summary"})
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if isQuit(cmd) || app.modal != finishModal || app.modalFocus != finishComment || app.modalTextarea.Focused() || app.modalTextarea.Value() != "Overall summary" || app.session.CJ.RoundState.ReviewCommentDraft != "Overall summary" {
		t.Fatal("C-s did not save the draft and focus Comment without sending")
	}
	select {
	case <-ch:
		t.Fatal("C-s emitted submission")
	default:
	}
	_, cmd = pressKeyCmd(app, tea.KeyEnter)
	if !isQuit(cmd) || takeEvent(t, ch).Approved || app.session.CJ.RoundState.Verdict != review.VerdictComment {
		t.Fatal("Enter did not send the automatic Comment verdict after C-s")
	}
}

func TestFinishVerdictGroupNavigation(t *testing.T) {
	app, ch := newFinishTestApp(t, nil)
	for _, initial := range []review.Verdict{review.VerdictApprove, review.VerdictComment} {
		if initial == review.VerdictComment {
			app.tab().state.Comments = []review.Comment{{ID: "new", Author: app.author, Body: "Feedback", ReviewRound: app.reviewRound()}}
		}
		app.openFinishModal()
		if app.finishVerdict != initial || app.modalFocus != app.finishVerdictFocus() {
			t.Fatalf("initial focus does not match the default verdict %s", initial)
		}
	}
	content, _ := app.finishChoices(80, 0)
	plain := ansi.Strip(content)
	if strings.Index(plain, "Approve") > strings.Index(plain, "Comment") || strings.Index(plain, "Comment") > strings.Index(plain, "Reject") {
		t.Fatalf("wrong choice order: %s", plain)
	}
	for _, step := range []struct {
		key     rune
		verdict review.Verdict
	}{
		{'a', review.VerdictApprove},
		{tea.KeyRight, review.VerdictComment},
		{tea.KeyRight, review.VerdictReject},
		{tea.KeyRight, review.VerdictApprove},
		{tea.KeyLeft, review.VerdictReject},
		{tea.KeyLeft, review.VerdictComment},
		{tea.KeyLeft, review.VerdictApprove},
		{'c', review.VerdictComment},
		{'r', review.VerdictReject},
		{'A', review.VerdictApprove},
		{'R', review.VerdictReject},
		{'C', review.VerdictComment},
	} {
		var cmd tea.Cmd
		app, cmd = pressKeyCmd(app, step.key)
		if isQuit(cmd) || app.modal != finishModal {
			t.Fatal("selection submitted the review")
		}
		if app.finishVerdict != step.verdict || app.modalFocus != app.finishVerdictFocus() {
			t.Fatalf("key %d: verdict = %s, focus = %d", step.key, app.finishVerdict, app.modalFocus)
		}
		// Check the round trip to the editor once for each verdict.
		if step.key != 'a' && step.key != 'c' && step.key != 'r' {
			continue
		}
		for _, key := range []tea.KeyPressMsg{{Code: tea.KeyTab, Mod: tea.ModShift}, {Code: tea.KeyUp}} {
			app, _ = updateApp(app, key)
			if app.modalFocus != finishText || !app.modalTextarea.Focused() {
				t.Fatal("Shift+Tab/Up did not focus the editor")
			}
			app = pressKey(app, tea.KeyTab)
			if app.modalFocus != app.finishVerdictFocus() || app.modalTextarea.Focused() {
				t.Fatal("Tab did not return to the selected verdict")
			}
		}
	}
	select {
	case <-ch:
		t.Fatal("navigation submitted the review")
	default:
	}
	app.modalFocus = finishReject
	app, cmd := pressKeyCmd(app, ' ')
	if isQuit(cmd) || app.finishVerdict != review.VerdictReject {
		t.Fatal("Space did not select the focused radio")
	}
	app, cmd = pressKeyCmd(app, tea.KeyEnter)
	if !isQuit(cmd) || takeEvent(t, ch).Approved || app.session.CJ.RoundState.Verdict != review.VerdictReject {
		t.Fatal("Enter did not submit the selected verdict")
	}
}

func TestFinishButtonsUpFocusesVerdict(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	app.openFinishModal()
	app.modalTextarea.SetValue("Preserved draft")
	for _, focus := range []int{finishSubmit, finishBack, finishAbort} {
		app.modalFocus = focus
		app = pressKey(app, tea.KeyUp)
		if app.modalFocus != app.finishVerdictFocus() || app.modalTextarea.Focused() || app.modalTextarea.Value() != "Preserved draft" {
			t.Fatalf("Up from %d did not focus the verdict or preserve the draft", focus)
		}
	}
}

func TestFinishInputAutoCommentPreservesExplicitChoices(t *testing.T) {
	for _, scenario := range []string{"first character", "paste", "reject", "approve again", "existing draft", "delete"} {
		app, _ := newFinishTestApp(t, nil)
		if scenario == "existing draft" {
			app.session.CJ.RoundState.ReviewCommentDraft = "Existing draft"
		}
		app.openFinishModal()
		if scenario == "reject" {
			app.finishVerdict = review.VerdictReject
		}
		app.modalFocus = finishText
		app.modalTextarea.Focus()
		if scenario == "paste" {
			app, _ = updateApp(app, tea.PasteMsg{Content: "Pasted overall feedback"})
		} else {
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'x', Text: "x"})
		}
		want := review.VerdictComment
		if scenario == "reject" {
			want = review.VerdictReject
		}
		if scenario == "existing draft" {
			want = review.VerdictApprove
		}
		if scenario == "approve again" || scenario == "delete" {
			app.finishVerdict = review.VerdictApprove
			if scenario == "delete" {
				app = pressKey(app, tea.KeyBackspace)
			} else {
				app, _ = updateApp(app, tea.KeyPressMsg{Code: 'y', Text: "y"})
			}
			want = review.VerdictApprove
		}
		if app.finishVerdict != want {
			t.Fatalf("%s: verdict after input = %s, want %s", scenario, app.finishVerdict, want)
		}
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		if app.finishVerdict != want || app.modalFocus != app.finishVerdictFocus() || app.modalTextarea.Focused() {
			t.Fatalf("%s: C-s did not return to the selected verdict", scenario)
		}
	}
}

func TestAnswerModeSubmitLabel(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	app.answerMode = true
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app = pressKey(app, 'q')
	if app.modal != finishModal || app.finishVerdict != review.VerdictComment {
		t.Fatalf("answer rounds should default to Confirm answers: %v %v", app.modal, app.finishVerdict)
	}
	if view := ansi.Strip(app.View().Content); !strings.Contains(view, "● Confirm answers") || strings.Contains(view, "● Comment") || strings.Contains(view, "○ Comment") {
		t.Fatalf("label: %q", view)
	}
	app = pressKey(app, 'a')
	app = pressKey(app, 'c')
	if app.finishVerdict != review.VerdictComment {
		t.Fatal("c did not select Confirm answers")
	}
}

func TestPRSubmitWithOpenThreads(t *testing.T) {
	comment := testComment()
	comment.GitHubID = 42
	app, ch := newFinishTestApp(t, []review.Comment{comment})
	saved := app.session
	if err := saved.Update(func(s *review.Session) error {
		s.CJ.GitHub = &github.Snapshot{}
		s.SetFileComments(app.tab().path, "modified", []review.Comment{comment})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	draft, err := saved.StartPRDraft()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := draft.ClosePRDraft(); err != nil {
			t.Error(err)
		}
	})
	app.session = draft
	app.openFinishModal()
	app.selectFinishVerdict(finishApprove)
	rect := finishRegion(t, app, finishSubmit)
	app, cmd := clickMouseCmd(app, rect.left, rect.top)
	if !isQuit(cmd) || app.err != nil || !takeEvent(t, ch).Approved {
		t.Fatalf("PR approval did not finish: %v", app.err)
	}
	threads := saved.FileComments(app.tab().path)
	if len(threads) != 1 || threads[0].Resolved {
		t.Fatalf("saved thread state = %+v", threads)
	}
}

func TestPRReviewRequiresSelectingApproval(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	app.session.CJ.GitHub = &github.Snapshot{}
	app.session.CJ.RoundState.Verdict = review.VerdictApprove
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.openFinishModal()
	if app.finishVerdict != review.VerdictComment || app.modalFocus != finishComment ||
		!strings.Contains(ansi.Strip(app.View().Content), "Request Changes") {
		t.Fatalf("PR verdict %q, focus %d, UI %q", app.finishVerdict, app.modalFocus, ansi.Strip(app.View().Content))
	}
	app = pressKey(app, tea.KeyLeft)
	if app.modalFocus != finishApprove || app.finishVerdict != review.VerdictComment {
		t.Fatal("focusing Approve changed the verdict")
	}
	app, cmd := pressKeyCmd(app, tea.KeyEnter)
	if isQuit(cmd) || app.finishVerdict != review.VerdictApprove {
		t.Fatal("selecting Approve should select the verdict without submitting")
	}
}

func TestPRSubmissionPreviewListsChanges(t *testing.T) {
	comment := testComment()
	comment.Body = "Private inline text"
	remote := review.Comment{
		ID: "remote", Scope: "file", Body: "Existing thread",
		GitHubID: 42, GitHubThreadID: "thread", GitHubResolved: new(bool), Resolved: true,
		Replies: []review.Reply{{ID: "reply", Body: "Private reply text"}},
	}
	app, _ := newFinishTestApp(t, []review.Comment{comment, remote})
	snapshot := &github.Snapshot{Viewed: map[string]bool{"test.go": false}}
	app.session.CJ.GitHub = snapshot
	app.session.CJ.RoundState.Viewed = map[string]string{"test.go": snapshot.ViewedRevision()}
	app.width, app.height = 100, 40
	app.openFinishModal()
	content, _ := app.finishModalContent(88)
	plain := ansi.Strip(content)
	for _, want := range []string{"Changes to submit", "Comment · test.go:", "Reply · test.go (file)", "Resolve · test.go (file)", "Mark viewed · test.go"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("missing %q in %s", want, plain)
		}
	}
	for _, unwanted := range []string{comment.Body, remote.Body, remote.Replies[0].Body, "Resolve all"} {
		if strings.Contains(plain, unwanted) {
			t.Fatalf("unexpected %q in %s", unwanted, plain)
		}
	}
}

func TestEditImportedPendingMessage(t *testing.T) {
	c := testComment()
	c.Author, c.GitHubID, c.GitHubPending = "viewer", 12, true
	c.Replies = []review.Reply{{ID: "earlier", GitHubID: 13, GitHubPending: true, Author: "viewer", Body: "Earlier"}, {ID: "last", GitHubID: 14, Body: "Published"}}
	app, _ := newFinishTestApp(t, []review.Comment{c})
	app.session.CJ.GitHub = &github.Snapshot{Viewed: map[string]bool{"test.go": false}, SentComments: map[string]bool{c.ID: true, "earlier": true}}
	app.session.SetFileComments("test.go", "", []review.Comment{c})
	app.openCommentThread(c.ID)
	if app.modal != editModal || app.editingReplyID != "" || app.modalInitial != c.Body {
		t.Fatal("could not edit pending root")
	}
	items := app.submissionItems("", false)
	if len(items) != 2 || items[1].replyID != "earlier" {
		t.Fatalf("pending messages: %+v", items)
	}
	app.jumpToSubmissionItem(items[1])
	if app.modal != editModal || app.modalInitial != "Earlier" || app.editingReplyID != "earlier" {
		t.Fatal("could not select pending reply")
	}
	app.applyTextComment("Updated")
	r := app.tab().state.Comments[0].Replies[0]
	if r.GitHubID != 13 || r.PendingEditBase == nil || *r.PendingEditBase != "Earlier" || r.Body != "Updated" {
		t.Fatalf("edited reply: %+v", r)
	}
}
