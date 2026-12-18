package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

// The question has its own composer and checkpoint. Its anchor, unlike the
// cursor, stays fixed while switching from the PR draft to the question.
type aiQuestion struct {
	Anchor   review.Comment
	ThreadID string
	ItemID   string
}

const askAIFocus = -2

// The reviewer owns unpublished PR drafts, including ones written by the agent.
func (m *AppModel) canEditMessage(c review.Comment, r *review.Reply) bool {
	id, author, round, imported, pending := c.ID, c.Author, c.ReviewRound, c.GitHubID != 0, c.GitHubPending
	if r != nil {
		id, author, round, imported, pending = r.ID, r.Author, r.ReviewRound, r.ImportedFromGitHub(), r.GitHubPending
	}
	if m.isPRReview() && !m.session.CJ.LocalPRThread(m.tab().path, c) {
		return pending || !imported && !m.session.CJ.GitHub.SentComments[id]
	}
	return m.authoredThisRound(author, round)
}

func (m AppModel) canAskAI() bool {
	if !m.isPRReview() || m.readOnly || len(m.tabs) == 0 || m.tab().state == nil {
		return false
	}
	switch m.modal {
	case noModal:
		return m.focused == contentPane || (m.focused == commentPane && m.sidebarView == storyView && m.story.document != nil) || m.selectedCommentID() != ""
	case commentModal, fileCommentModal, replyModal, editModal:
		return m.tab().attachment == nil
	}
	return false
}

func (m *AppModel) beginAskAI() tea.Cmd {
	if !m.canAskAI() {
		return nil
	}
	if m.modal != noModal {
		offset := m.modalReferenceOffset
		defer func() { m.modalReferenceOffset = offset }()
	}
	if m.otherEditor != nil {
		active := m.captureEditorTab(m.modal, m.modalInitial)
		next := m.otherEditor
		m.restoreCommentTab(next)
		m.otherEditor = &active
		return nil
	}
	fromReview := m.modal == noModal
	id := m.selectedCommentID()
	replyID := ""
	if m.modal != noModal {
		id, replyID = m.editingID, m.editingReplyID
	} else if m.focused == commentPane && m.sidebarView == storyView && m.story.document != nil {
		m.openStoryComment(false)
		if m.modal != commentModal {
			return nil
		}
	} else if id == "" && m.tab().path != overallCommentsPath {
		cmd := m.beginLineComment(true)
		if m.modal != commentModal {
			return cmd
		}
	}
	t := m.tab()
	anchor := review.Comment{Scope: "file", CommitSHA: t.commitSHA, CommitBase: t.commitBase, Textconv: t.textconv}
	if t.path == overallCommentsPath {
		anchor.Scope = "review"
	}
	if m.modal == commentModal {
		start, end, side := m.lineCommentRange()
		anchor.Scope, anchor.StartLine, anchor.EndLine, anchor.Side = "line", start, end, side
		anchor.Anchor, anchor.AnchorStartLine = anchorText(t, side, start, end), start
		if q := m.commentQuote; q.quote != "" {
			anchor.Quote, anchor.QuoteOffset = q.quote, &q.offset
		}
	}
	var public *editorDraft
	if m.modal == noModal && id != "" {
		m.openCommentThread(id)
	} else if m.modal == noModal {
		m.openFileComment()
	}
	if m.tab().attachment == nil {
		active := m.captureEditorTab(m.modal, m.modalInitial)
		if m.privateEditor() && !fromReview {
			m.openPublicTab(id)
			m.otherEditor = &active
			return nil
		}
		if !m.privateEditor() {
			public = &active
		}
	}
	q := &aiQuestion{Anchor: anchor}
	if id != "" {
		c, _ := m.driftedComment(id)
		if c.ID == "" {
			return m.flashWarning("The selected thread is no longer available.")
		}
		q.Anchor = c.AtAnchor("", "", m.reviewRound())
		q.Anchor.ContextID, q.Anchor.ContextReplyID = id, replyID
		if m.session.CJ.LocalPRThread(t.path, c) {
			q.ThreadID = id
		} else {
			group := m.discussions(t)
			for _, related := range group.members[group.visibleID(id)] {
				if related.AIOnly && !related.Resolved {
					q.ThreadID = related.ID
					break
				}
			}
		}
	}
	if id == "" && public != nil {
		q.Anchor.ContextID = public.NewID
		// Reopening the source itself should find this round's unlinked question too.
		for _, c := range t.state.Comments {
			if c.AIOnly && c.ContextID == "" && !c.Resolved && c.Scope == anchor.Scope &&
				c.StartLine == anchor.StartLine && c.EndLine == anchor.EndLine && c.Side == anchor.Side &&
				c.CommitSHA == anchor.CommitSHA && c.CommitBase == anchor.CommitBase && c.Quote == anchor.Quote {
				if _, _, ok := m.editableQuestion(c); ok {
					q.ThreadID = c.ID
					public.ContextID = c.ID
					break
				}
			}
		}
	}
	m.editorDraft = nil
	m.openAIComposer(q)
	m.otherEditor = public
	if fromReview && public == nil && t.attachment == nil {
		ask := m.captureEditorTab(m.modal, m.modalInitial)
		m.openPublicTab(id)
		tab := m.captureEditorTab(m.modal, m.modalInitial)
		m.restoreCommentTab(&ask)
		m.otherEditor = &tab
	}
	if m.editorDraft == nil {
		d := m.captureEditorTab(m.modal, m.modalInitial)
		m.editorDraft = &d
	}
	return nil
}

func (m *AppModel) privateEditor() bool {
	if m.askAI != nil {
		return true
	}
	if m.editingID != "" {
		c, _ := m.driftedComment(m.editingID)
		return c.AIOnly
	}
	return false
}

func (m *AppModel) openPublicTab(id string) {
	m.editorDraft = nil
	c, _ := m.driftedComment(id)
	if m.askAI != nil {
		c = m.askAI.Anchor
		if id == "" {
			id = m.askAI.ThreadID
		}
	}
	m.askAI = nil
	g := m.discussions(m.tab())
	for _, related := range g.members[g.visibleID(id)] {
		if !related.AIOnly {
			m.openCommentThread(related.ID)
			return
		}
	}
	m.editingID, m.editingReplyID, m.modalInitial = "", "", ""
	m.modal, m.modalFocus = fileCommentModal, 0
	m.commentQuote = quotedSelection{}
	if c.StartLine > 0 {
		m.modal = commentModal
		m.commentQuote = quotedSelection{quote: c.Quote, first: c.StartLine, last: c.EndAt(), side: c.Side}
		if c.QuoteOffset != nil {
			m.commentQuote.offset = *c.QuoteOffset
		}
	}
	m.resetTextarea()
	m.modalTextarea.Placeholder = "Write a PR comment..."
	m.modalTextarea.Focus()
	d := m.captureEditorTab(m.modal, "")
	d.ContextID = id
	m.editorDraft = &d
}

func (m *AppModel) restoreCommentTab(d *editorDraft) {
	m.askAI, m.otherEditor = d.Ask, nil
	m.modal = fileCommentModal
	for modal, kind := range draftKinds {
		if kind == d.Kind {
			m.modal = modal
			break
		}
	}
	m.editingID, m.editingReplyID, m.modalInitial = d.CommentID, d.ReplyID, d.Initial
	m.modalFocus, m.modalReferenceOffset = 0, -1
	m.commentQuote = quotedSelection{quote: d.Quote, first: d.Start, last: d.End, side: d.Side, offset: d.QuoteOffset}
	m.resetTextarea()
	m.modalTextarea.Placeholder = "Write a PR comment..."
	if m.privateEditor() {
		m.modalTextarea.Placeholder = "Ask a private question..."
	}
	m.editorDraft = d
	m.setTextareaValueAt(d.Body, d.Line, d.Column)
	m.modalTextarea.Focus()
}

// Once an answer arrives the next question is a follow-up. Until then the
// reviewer can revise their own most recent question in this round in place.
func (m *AppModel) editableQuestion(c review.Comment) (string, string, bool) {
	if c.Resolved {
		return "", "", false
	}
	if n := len(c.Replies); n > 0 {
		r := c.Replies[n-1]
		return r.ID, r.Body, r.AskAI && m.authoredThisRound(r.Author, r.ReviewRound)
	}
	return c.ID, c.Body, c.AskAI && m.authoredThisRound(c.Author, c.ReviewRound)
}

func (m *AppModel) openAIComposer(q *aiQuestion) {
	initial := ""
	if q.ThreadID != "" {
		if c, _ := m.driftedComment(q.ThreadID); c.ID != "" {
			if id, body, ok := m.editableQuestion(c); ok && (q.ItemID == "" || q.ItemID == id) {
				q.ItemID, initial = id, body
			}
		}
	}
	if q.ItemID == "" {
		if q.ThreadID == "" {
			q.ItemID = review.RandomCommentID()
		} else {
			q.ItemID = review.RandomReplyID()
		}
	}
	m.askAI = q
	m.editingID, m.editingReplyID, m.modalInitial = "", "", initial
	m.modal, m.modalFocus = fileCommentModal, 0
	m.modalReferenceOffset = -1
	m.resetTextarea()
	m.modalTextarea.SetValue(initial)
	m.modalTextarea.Placeholder = "Ask a private question about this review..."
	m.modalTextarea.Focus()
}

func (m *AppModel) submitTextEditor() (tea.Model, tea.Cmd) {
	if m.otherEditor == nil && m.askAI == nil {
		m.modalSubmit()
		return m, nil
	}
	active := m.captureEditorTab(m.modal, m.modalInitial)
	other := m.otherEditor
	tabs := []*editorDraft{other, &active}
	// Validate both tabs before applying either. A single session save includes both messages.
	for _, tab := range tabs {
		if tab == nil || tab.Body == tab.Initial {
			continue
		}
		if strings.TrimSpace(tab.Body) == "" {
			return m, m.flashWarning("Use Delete to remove an existing message.")
		}
	}
	hasQuestion := false
	focusID := ""
	// Work on a copy so a retry after a failed save cannot append duplicate messages.
	t := m.tab()
	before := t.state.Comments
	t.state.Comments = slices.Clone(before)
	for i := range t.state.Comments {
		t.state.Comments[i].Replies = slices.Clone(before[i].Replies)
	}
	for _, tab := range tabs {
		if tab == nil || tab.Body == tab.Initial || tab.Ask != nil {
			continue
		}
		m.restoreCommentTab(tab)
		focusID, _, _ = m.applyTextComment(strings.TrimSpace(tab.Body))
		m.newFeedback = true
	}
	for _, tab := range tabs {
		if tab == nil || tab.Body == tab.Initial || tab.Ask == nil {
			continue
		}
		q := *tab.Ask
		if focusID != "" && q.Anchor.ContextID == focusID {
			for _, draft := range tabs {
				if draft != nil && draft.Kind == "reply" && draft.Ask == nil && draft.Body != draft.Initial {
					q.Anchor.ContextReplyID = draft.NewID
				}
			}
		}
		if q.Anchor.ContextID != "" && !slices.ContainsFunc(t.state.Comments, func(c review.Comment) bool { return c.ID == q.Anchor.ContextID }) {
			q.Anchor.ContextID = ""
		}
		if !m.storeAIQuestion(&q, strings.TrimSpace(tab.Body)) {
			t.state.Comments = before
			m.restoreCommentTab(&active)
			m.otherEditor = other
			return m, m.flashWarning("The AI thread is no longer available.")
		}
		hasQuestion = true
		if focusID == "" {
			focusID = q.ThreadID
			if focusID == "" {
				focusID = q.ItemID
			}
		}
	}
	m.restoreCommentTab(&active)
	m.otherEditor = other
	if focusID == "" && m.askAI != nil && active.Initial == "" {
		return m, m.flashWarning("Enter a question for the AI.")
	}
	if !m.persist() {
		t.state.Comments = before
		return m, nil
	}
	m.discardTextModal()
	m.tab().selecting = false
	m.rebuildContent()
	m.updateCommentSidebar()
	if focusID != "" {
		m.focusComment(m.activeTab, focusID)
	}
	if hasQuestion {
		return m, m.flashNotice("Question saved. Open Submit (q) to send questions to the AI.")
	}
	return m, nil
}

func (m *AppModel) storeAIQuestion(q *aiQuestion, body string) bool {
	t := m.tab()
	id := q.ThreadID
	if id == "" || id == q.ItemID {
		c := q.Anchor.AtAnchor(body, m.author, m.reviewRound())
		c.ID = q.ItemID
		c.AskAI = true
		c.AIOnly, c.ContextID, c.ContextReplyID = true, q.Anchor.ContextID, q.Anchor.ContextReplyID
		id = c.ID
		if i := slices.IndexFunc(t.state.Comments, func(c review.Comment) bool { return c.ID == id }); i >= 0 {
			t.state.Comments[i].Body = body
		} else {
			t.state.Comments = append(t.state.Comments, c)
		}
	} else {
		found := false
		for i := range t.state.Comments {
			c := &t.state.Comments[i]
			if c.ID != id {
				continue
			}
			now := review.Now()
			if j := slices.IndexFunc(c.Replies, func(r review.Reply) bool { return r.ID == q.ItemID }); j >= 0 {
				c.Replies[j].Body = body
			} else {
				c.Replies = append(c.Replies, review.Reply{ID: q.ItemID, AskAI: true, Author: m.author, Body: body, CreatedAt: now, ReviewRound: m.reviewRound()})
			}
			c.UpdatedAt, c.Resolved, c.ResolvedRound = now, false, 0
			found = true
			break
		}
		if !found {
			return false
		}
	}
	return true
}

func (m *AppModel) sendAIQuestions() (tea.Model, tea.Cmd) {
	m.session.CJ.RoundState.Verdict = m.publicVerdict()
	m.saveFinishDraft()
	state := &m.session.CJ.RoundState
	questions := m.session.CJ.UnansweredAIQuestions()
	if m.err != nil {
		return m, nil
	}
	if len(questions) == 0 {
		m.finishAIQuestions = 0
		m.modalFocus = m.defaultFinishFocus()
		return m, m.flashNotice("All questions have been answered.")
	}
	state.AIThread = questions[0].ThreadID
	if err := m.session.Save(); err != nil {
		m.err = err
	} else {
		m.err = m.session.SavePRDraft()
	}
	if m.err != nil {
		state.AIThread = ""
		return m, nil
	}
	m.prDraftExit = DraftAskedAI
	if m.finishCh != nil {
		m.finishCh <- FinishEvent{DraftExit: DraftAskedAI, AIQuestions: questions}
	}
	return m, tea.Quit
}

func (m *AppModel) aiQuestionContext() string {
	q := m.askAI
	context := headerLabel(m.tab().displayPath())
	if q.Anchor.StartLine > 0 {
		context += fmt.Sprintf(":%d", q.Anchor.StartLine)
	}
	if id := q.Anchor.ContextID; id != "" {
		c, _ := m.driftedComment(id)
		body := c.Body
		for _, r := range c.Replies {
			if r.ID == q.Anchor.ContextReplyID {
				body = r.Body
				break
			}
		}
		if body != "" {
			context += "\n" + ansi.Truncate(headerLabel(body), max(1, m.modalInnerWidth()-4), "…")
		}
	}
	return context
}

func aiThreadStyle() lipgloss.Style {
	pick := lipgloss.LightDark(terminalIsDark)
	return lipgloss.NewStyle().Foreground(pick(lipgloss.Color("#4E2887"), lipgloss.Color("#DFC5FF"))).Background(pick(lipgloss.Color("#EEE4FF"), lipgloss.Color("#362747")))
}

func (m *AppModel) commentEditorTitle(title string) string {
	if m.modal != formTextModal && m.isPRReview() && (m.askAI != nil || m.tab().attachment != nil || m.privateEditor()) {
		return "Ask AI · Local discussion"
	}
	return title
}

func (m *AppModel) commentTextareaStyles() textarea.Styles {
	styles := m.modalTextarea.Styles()
	if m.isTextModal() && m.canAskAI() && m.privateEditor() {
		styles.Focused.Prompt = styles.Focused.Prompt.Foreground(lipgloss.Magenta)
		styles.Blurred.Prompt = styles.Blurred.Prompt.Foreground(lipgloss.Magenta)
	}
	return styles
}

// Put the switch on the editor's top rail, below the scrollable quote.
func (m *AppModel) layoutCommentTextarea(before, body string, width int, regions *[]modalMouseRegion) (string, modalMouseRegion) {
	if !m.canAskAI() {
		return layoutModalTextarea(before, body, width)
	}
	before = lipgloss.Wrap(before, width, "")
	y := strings.Count(before, "\n")
	styles := m.commentTextareaStyles()
	editorStyle := styles.Focused
	if !m.modalTextarea.Focused() {
		editorStyle = styles.Blurred
	}
	rail := editorStyle.Prompt.Inherit(editorStyle.Base).Inline(true)
	row := rail.Render("┎")
	for i, label := range []string{"PR comment", "Ask AI"} {
		active := (i == 1) == m.privateEditor()
		style := inactiveTabStyle
		if active {
			style = activeTabStyle
		}
		tab := m.renderTabLabel(style, " "+label+" ")
		left := lipgloss.Width(row)
		if !active {
			*regions = append(*regions, modalMouseRegion{rect: mouseRect{left: left, right: min(width, left+lipgloss.Width(tab)), top: y, bottom: y + 1}, action: modalMouseAction{focus: askAIFocus}})
		}
		row += tab
	}
	guide := " " + m.renderModalButton(m.icons.Glyph(icons.SwitchTabs, "⇄"), "M-a", false) + " "
	left := lipgloss.Width(row)
	*regions = append(*regions, modalMouseRegion{rect: mouseRect{left: left, right: min(width, left+lipgloss.Width(guide)), top: y, bottom: y + 1}, action: modalMouseAction{focus: askAIFocus}})
	row += guide
	row = ansi.Truncate(row, width, "…")
	row += rail.Render(strings.Repeat("─", max(0, width-lipgloss.Width(row))))
	// The textarea prompt already draws the left rail.
	return layoutModalTextarea(before+row+"\n", body, width)
}
