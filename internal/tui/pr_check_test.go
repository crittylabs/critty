package tui

import (
	"context"

	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestPRCheckKeepsSummaryAndReloadsOnRequest(t *testing.T) {
	app, events := newFinishTestApp(t, nil)
	app.session.CJ.GitHub = &github.Snapshot{}
	draft, err := app.session.StartPRDraft()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := draft.ClosePRDraft(); err != nil {
			t.Error(err)
		}
	})
	app.session = draft
	app.prCheck.check = func(_ context.Context, reload bool) (string, error) {
		if reload {
			return "updated-snapshot", nil
		}
		return "", github.ErrRevisionChanged
	}
	app.openFinishModal()
	app.modalTextarea.SetValue("keep this")
	model, cmd := app.submitReview(review.VerdictApprove)
	if cmd == nil || len(events) != 0 {
		t.Fatal("submitted before checking")
	}
	app = *model.(*AppModel)
	if echo, _, _, _ := app.footerEcho(); !strings.Contains(echo, "Checking GitHub PR") {
		t.Fatal(echo)
	}
	model, _ = app.updateMessage(cmd())
	app = *model.(*AppModel)
	if app.modal != noModal || !app.prCheck.changed || draft.CJ.RoundState.ReviewCommentDraft != "keep this" || len(events) != 0 || draft.CJ.RoundState.Finished {
		t.Fatal("stale submit lost the draft or closed the review")
	}
	app.reload.watch = true
	model, cmd = app.handleKeyPress(tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt})
	app = *model.(*AppModel)
	if echo, _, _, _ := app.footerEcho(); !strings.Contains(echo, "Reloading GitHub PR") {
		t.Fatal(echo)
	}
	_, quit := app.updateMessage(cmd())
	event := takeEvent(t, events)
	if !isQuit(quit) || event.DraftExit != DraftReloaded || !event.PRWatch || event.PRSnapshot != "updated-snapshot" || event.Approved {
		t.Fatalf("wrong reload result: %+v", event)
	}
}

func TestPRWatchReportsWithoutInterruptingEditing(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	app.modal = commentModal
	app.modalTextarea.SetValue("typing")
	app.reload.watch = true
	app.prCheck.check = func(_ context.Context, reload bool) (string, error) {
		if reload {
			t.Fatal("watch requested a reload")
		}
		return "", github.ErrRevisionChanged
	}
	cmd := app.pollPR(prWatchTick(app.reload.epoch))
	result := cmd()
	model, next := app.updateMessage(result)
	app = model.(AppModel)
	if next == nil || app.prCheck.cancel != nil || !app.prCheck.changed || app.prCheck.polling || app.modal != commentModal || app.modalTextarea.Value() != "typing" {
		t.Fatal("watch interrupted editing")
	}
	app.toggleWatch()
	model, next = app.updateMessage(result)
	if next != nil || model.(AppModel).prCheck.watchProblem != "" || app.pollPR(0) != nil {
		t.Fatal("disabled watch accepted stale result")
	}
}

func TestManualPRCheckPromptsBeforeLoading(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	var loads int
	app.prCheck.check = func(_ context.Context, load bool) (string, error) {
		if load {
			loads++
			return "", nil
		}
		return "", github.ErrRevisionChanged
	}
	key := tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt}
	model, cmd := app.handleKeyPress(key)
	app = *model.(*AppModel)
	model, _ = app.updateMessage(cmd())
	app = *model.(*AppModel)
	if echo, _, _, _ := app.footerEcho(); !strings.Contains(echo, "Reload?") || !app.showPRReload() || loads != 0 {
		t.Fatalf("confirmation: %q, loads %d", echo, loads)
	}
	model, cmd = app.handleKeyPress(key)
	app = *model.(*AppModel)
	result := cmd()
	if loads != 1 || !app.prCheck.loading {
		t.Fatal("explicit confirmation did not start reload")
	}
	app.cancelPRCheck()
	model, _ = app.updateMessage(result)
	if !model.(*AppModel).prCheck.changed {
		t.Fatal("cancelled reload hid the pending update")
	}
}
