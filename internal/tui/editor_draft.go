package tui

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v2/internal/review"
)

// One editor can be open per review. Keep its unpublished text outside review.json.
type editorDraft struct {
	RoundDiff                 bool
	Verdict                   review.Verdict
	Kind, Path                string
	FirstCommit, LastCommit   string
	CommentID, ReplyID, NewID string
	Start, End                int
	Side, Anchor, Quote       string
	QuoteOffset               int
	Initial, Body             string
	Line, Column              int
}

var draftKinds = map[modalType]string{
	commentModal: "line", fileCommentModal: "file", replyModal: "reply", editModal: "edit", finishModal: "overall",
}

func (m *AppModel) draftPath() string {
	author := sha256.Sum256([]byte(m.author))
	return filepath.Join(m.session.Dir, review.DraftsDir, fmt.Sprintf("%d-%x.json", m.reviewRound(), author[:8]))
}

func (m *AppModel) hasDraftStorage() bool {
	return !m.readOnly && m.session != nil && m.session.Dir != "" && !m.session.InMemory()
}

func (m *AppModel) newEditorItemID(modal modalType) string {
	if d := m.editorDraft; d != nil && d.NewID != "" && d.Kind == draftKinds[modal] {
		return d.NewID
	}
	if modal == replyModal {
		return review.RandomReplyID()
	}
	return review.RandomCommentID()
}

const editorDraftInterval = 2 * time.Second

type editorDraftTick time.Time

func (m *AppModel) scheduleEditorDraft() tea.Cmd {
	if !m.hasDraftStorage() || (m.modal != finishModal && draftKinds[m.editorModal()] == "") {
		m.draftSaveAt = time.Time{}
		return nil
	}
	if !m.draftSaveAt.IsZero() {
		return nil
	}
	m.draftSaveAt = time.Now().Add(editorDraftInterval)
	tick := editorDraftTick(m.draftSaveAt)
	return tea.Tick(editorDraftInterval, func(time.Time) tea.Msg { return tick })
}

func (m *AppModel) autosaveEditor(tick editorDraftTick) tea.Cmd {
	if !m.draftSaveAt.Equal(time.Time(tick)) {
		return nil
	}
	m.draftSaveAt = time.Time{}
	if err := m.saveEditorDraft(); err != nil {
		m.clipboardStatus = err.Error()
	}
	return m.scheduleEditorDraft()
}

func (m *AppModel) saveEditorDraft() error {
	modal := m.editorModal()
	initial := m.modalInitial
	if m.modal == finishModal {
		modal, initial = finishModal, m.finishDraft
	}
	kind, ok := draftKinds[modal]
	if !ok || !m.hasDraftStorage() {
		return nil
	}
	snap := m.textareaSnapshot()
	if snap.value == initial {
		m.clearEditorDraft()
		return m.err
	}
	var d editorDraft
	if m.editorDraft != nil {
		d = *m.editorDraft
		if snap.value == d.Body && snap.line == d.Line && snap.col == d.Column && (modal != finishModal || d.Verdict == m.finishVerdict) {
			return nil
		}
	} else if modal == finishModal {
		d.Kind, d.Initial = kind, initial
	} else {
		d = editorDraft{Kind: kind, Path: m.tab().path, RoundDiff: m.showRound, CommentID: m.editingID, ReplyID: m.editingReplyID, Initial: m.modalInitial}
		if modal != editModal {
			d.NewID = m.newEditorItemID(modal)
		}
		if modal == commentModal {
			d.Start, d.End, d.Side = m.lineCommentRange()
			d.Anchor = anchorText(m.tab(), d.Side, d.Start, d.End)
			d.Quote, d.QuoteOffset = m.commentQuote.quote, m.commentQuote.offset
		}
		if c := m.comparison; c.active() {
			d.FirstCommit, d.LastCommit = c.commits[c.index].ID, c.commits[c.last].ID
		}
	}
	d.Body, d.Line, d.Column = snap.value, snap.line, snap.col
	if modal == finishModal {
		d.Verdict = m.finishVerdict
	}
	path := m.draftPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("saving editor draft: %w", err)
	}
	if err := review.WriteJSON(path, &d); err != nil {
		return fmt.Errorf("saving editor draft: %w", err)
	}
	m.editorDraft = &d
	return nil
}

func (m *AppModel) clearEditorDraft() {
	if m.editorDraft == nil {
		return
	}
	if err := os.Remove(m.draftPath()); err != nil && !os.IsNotExist(err) {
		m.err = fmt.Errorf("clearing editor draft: %w", err)
		return
	}
	m.editorDraft = nil
}

func (m *AppModel) resumeEditorDraft() tea.Cmd {
	if !m.hasDraftStorage() || m.modal != noModal {
		return nil
	}
	raw, err := os.ReadFile(m.draftPath())
	if os.IsNotExist(err) {
		return nil
	}
	var d editorDraft
	if err == nil {
		err = json.Unmarshal(raw, &d)
	}
	if err != nil {
		return m.keepUnmatchedDraft(err.Error())
	}
	m.initialFocus, m.previousReplyIDs = nil, nil
	if d.FirstCommit != "" {
		span := commitSpan{-1, -1}
		for i, c := range m.comparison.commits {
			if c.ID == d.FirstCommit {
				span.index = i
			}
			if c.ID == d.LastCommit {
				span.last = i
			}
		}
		if span.index < 0 || span.last < span.index {
			return m.keepUnmatchedDraft("the commit range changed")
		}
		cmd := m.selectCommitSpan(span)
		m.commitRequest.draft = &d
		return cmd
	}
	return m.reopenEditor(&d)
}

func (m *AppModel) keepUnmatchedDraft(reason string) tea.Cmd {
	path := m.draftPath()
	recovery := strings.TrimSuffix(path, ".json") + "-" + review.RandomCommentID() + ".json"
	if err := os.Rename(path, recovery); err != nil {
		m.err = fmt.Errorf("recovering editor draft: %w", err)
		return nil
	}
	return m.flashNotice(fmt.Sprintf("Draft kept at %s (%s)", recovery, headerLabel(reason)))
}

func (m *AppModel) reopenEditor(d *editorDraft) tea.Cmd {
	if d.Kind == "overall" {
		m.openFinishModal()
		m.modalFocus = finishText
		if d.Verdict.Valid() {
			m.finishVerdict = d.Verdict
		}
		return m.restoreEditorText(d)
	}
	index := m.tabIndexForPath(d.Path)
	if index < 0 || m.tabs[index].state == nil {
		return m.keepUnmatchedDraft("the file left the review")
	}
	t := &m.tabs[index]
	if !m.comparison.active() && m.showRound != d.RoundDiff {
		m.setRoundScope(d.RoundDiff)
	}
	for _, c := range t.state.Comments {
		// Saving feedback and deleting the private file are separate writes.
		if c.ID == d.NewID || slices.ContainsFunc(c.Replies, func(r review.Reply) bool { return r.ID == d.NewID }) {
			m.editorDraft = d
			m.clearEditorDraft()
			return nil
		}
	}
	m.selectTab(index)
	switch d.Kind {
	case "line":
		if !d.matchesLines(t) {
			return m.keepUnmatchedDraft("the selected lines changed")
		}
		t.cursorLine, t.cursorSide = d.End, d.Side
		t.selecting, t.selectAnchor, t.selectSide = d.Start != d.End, d.Start, d.Side
		m.openLineComment()
		m.commentQuote = quotedSelection{quote: d.Quote, side: d.Side, first: d.Start, last: d.End, offset: d.QuoteOffset}
	case "file":
		m.openFileComment()
	case "reply", "edit":
		m.focusComment(index, d.CommentID)
		m.openCommentThread(d.CommentID)
		// The file-comment shortcut always replies to the file thread, even when
		// Enter on that same thread would edit our most recent message.
		if d.Kind == "reply" && m.editingID == d.CommentID && m.modal == editModal {
			m.modal, m.editingReplyID, m.modalInitial = replyModal, "", ""
			m.modalTextarea.Placeholder = "Write a reply..."
		}
	}
	if d.Kind == "edit" && m.modal == editModal && m.editingReplyID == d.ReplyID && m.modalInitial == strings.TrimSpace(d.Body) {
		m.editorDraft = d
		m.discardTextModal()
		return nil
	}
	if kind, ok := draftKinds[m.modal]; !ok || kind != d.Kind || m.editingReplyID != d.ReplyID || m.modalInitial != d.Initial {
		m.discardTextModal()
		return m.keepUnmatchedDraft("the original editor target changed")
	}
	m.scrollToCursor()
	return m.restoreEditorText(d)
}

func (d *editorDraft) matchesLines(t *FileTab) bool {
	if d.Start < 1 || d.End < d.Start || d.End-d.Start != strings.Count(d.Anchor, "\n") {
		return false
	}
	target := review.Comment{EndLine: d.End, Side: d.Side, CommitSHA: t.commitSHA, CommitBase: t.commitBase}
	return commentLocation(t, target).line != 0 && anchorText(t, d.Side, d.Start, d.End) == d.Anchor
}

func (m *AppModel) restoreEditorText(d *editorDraft) tea.Cmd {
	m.editorDraft = d
	m.setTextareaValueAt(d.Body, d.Line, d.Column)
	return m.modalTextarea.Focus()
}
