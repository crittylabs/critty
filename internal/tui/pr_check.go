package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/review"
)

type prCheckAction int

const (
	prCheckReload prCheckAction = iota
	prCheckSubmit
	prCheckPending
)

type prCheckState struct {
	interval     time.Duration
	check        func(context.Context, bool) (string, error)
	cancel       context.CancelFunc
	generation   uint64
	problem      string
	watchProblem string
	changed      bool
	loading      bool
	polling      bool
}

type prCheckedMsg struct {
	generation uint64
	action     prCheckAction
	verdict    review.Verdict
	snapshot   string
	err        error
}

func (m *AppModel) beginPRCheck(action prCheckAction, verdict review.Verdict) (tea.Model, tea.Cmd) {
	if m.prCheck.cancel != nil {
		return m, nil
	}
	ctx := m.reload.context
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	m.prCheck.cancel = cancel
	load := action == prCheckReload && m.prCheck.changed
	m.prCheck.loading = load
	m.prCheck.problem = ""
	m.prCheck.watchProblem = ""
	m.prCheck.generation++
	result := prCheckedMsg{generation: m.prCheck.generation, action: action, verdict: verdict}
	check := m.prCheck.check
	return m, func() tea.Msg {
		result.snapshot, result.err = check(ctx, load)
		return result
	}
}

func (m *AppModel) cancelPRCheck() {
	m.prCheck.cancel()
	m.prCheck.cancel = nil
	m.prCheck.loading = false
	m.prCheck.generation++
}

func (m *AppModel) finishPRCheck(msg prCheckedMsg) (tea.Model, tea.Cmd) {
	if m.prCheck.cancel == nil || msg.generation != m.prCheck.generation {
		return m, nil
	}
	m.cancelPRCheck()
	if msg.err != nil {
		// Return to the diff with the summary saved so reload is immediately available.
		if m.modal == finishModal {
			m.closeFinishModal()
		}
		if errors.Is(msg.err, github.ErrRevisionChanged) {
			m.prCheck.changed = true
		} else {
			m.prCheck.problem = msg.err.Error()
		}
		return m, nil
	}
	m.prCheck.changed = false
	switch msg.action {
	case prCheckSubmit:
		return m.submitCheckedReview(msg.verdict)
	case prCheckPending:
		return m.exitWithPRDraft(prSavePending)
	}
	if msg.snapshot == "" {
		cmd := m.requestReload(true)
		return m, tea.Batch(cmd, m.flashNotice("PR head and base are up to date"))
	}
	if !m.persist() {
		return m, nil
	}
	if err := m.session.SavePRDraft(); err != nil {
		m.prCheck.problem = err.Error()
		return m, nil
	}
	m.prDraftExit = DraftReloaded
	m.finishCh <- FinishEvent{DraftExit: DraftReloaded, PRSnapshot: msg.snapshot, PRWatch: m.reload.watch}
	return m, tea.Quit
}

type prWatchTick uint64
type prWatchResult struct {
	epoch, generation uint64
	err               error
}

func (m AppModel) schedulePRWatch(epoch uint64) tea.Cmd {
	return tea.Tick(m.prCheck.interval, func(time.Time) tea.Msg { return prWatchTick(epoch) })
}

func (m AppModel) startInputWatches() tea.Cmd {
	var sources tea.Cmd
	if m.canWatchSources() {
		sources = m.startWatch()
	}
	if m.prCheck.check == nil {
		return sources
	}
	return tea.Batch(sources, m.schedulePRWatch(m.reload.epoch))
}

func (m *AppModel) pollPR(tick prWatchTick) tea.Cmd {
	epoch := uint64(tick)
	if !m.reload.watch || epoch != m.reload.epoch || m.prCheck.check == nil {
		return nil
	}
	if m.prCheck.cancel != nil {
		return m.schedulePRWatch(epoch)
	}
	m.prCheck.polling = true
	check, generation, ctx := m.prCheck.check, m.prCheck.generation, m.reload.context
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		_, err := check(ctx, false)
		return prWatchResult{epoch, generation, err}
	}
}
