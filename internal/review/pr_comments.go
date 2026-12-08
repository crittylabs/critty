package review

import (
	"fmt"
	"slices"
	"strings"
)

// AIQuestionRef identifies one queued message, including follow-ups on the same thread.
type AIQuestionRef struct {
	ThreadID string `json:"thread_id"`
	ReplyID  string `json:"reply_id,omitempty"`
}

// UnansweredAIQuestions lists explicit asks after the last ordinary reply in
// each open local thread. Sending a question does not count as an answer.
func (cj *CritJSON) UnansweredAIQuestions() []AIQuestionRef {
	if cj.GitHub == nil {
		return nil
	}
	var questions []AIQuestionRef
	for _, c := range cj.ListComments(true) {
		if !c.AIOnly {
			continue
		}
		start := len(c.Replies)
		for start > 0 && c.Replies[start-1].AskAI {
			start--
		}
		// Older PR sessions already marked private source threads as AI-only.
		source := c.Path == nil
		if c.Path != nil {
			_, source = cj.GitHub.Viewed[*c.Path]
		}
		if start == 0 && (c.AskAI || source) {
			questions = append(questions, AIQuestionRef{ThreadID: c.ID})
		}
		for _, r := range c.Replies[start:] {
			questions = append(questions, AIQuestionRef{ThreadID: c.ID, ReplyID: r.ID})
		}
	}
	return questions
}

// AtAnchor creates a separate thread at this location, without copying the
// original conversation, resolution, or GitHub identity.
func (c Comment) AtAnchor(body, author string, round int) Comment {
	now := Now()
	return Comment{
		ID: RandomCommentID(), Body: body, Author: author, ReviewRound: round, CreatedAt: now, UpdatedAt: now,
		Scope: c.Scope, StartLine: c.StartLine, EndLine: c.EndLine, Side: c.Side,
		Anchor: c.Anchor, AnchorStartLine: c.AnchorStartLine, Quote: c.Quote, QuoteOffset: c.QuoteOffset,
		Drifted: c.Drifted, CommitSHA: c.CommitSHA, CommitBase: c.CommitBase, HeadSHA: c.HeadSHA, Textconv: c.Textconv,
	}
}

// WritePRDraft creates a publishable draft from a private question or updates
// an existing unsent comment or reply in place. Run inside Session.Update.
func (s *Session) WritePRDraft(id, body, author string, edit bool) (string, error) {
	if s.CJ.GitHub == nil {
		return "", fmt.Errorf("expected a GitHub PR session")
	}
	if strings.TrimSpace(body) == "" {
		return "", fmt.Errorf("draft body is required")
	}
	for _, item := range s.CJ.ListComments(false) {
		reply := -1
		if item.ID != id {
			if !edit {
				continue
			}
			reply = slices.IndexFunc(item.Replies, func(r Reply) bool { return r.ID == id })
			if reply < 0 {
				continue
			}
		}
		path := ""
		comments := s.CJ.ReviewComments
		if item.Path != nil {
			path = *item.Path
			comments = s.FileComments(path)
		}
		if edit {
			if item.AIOnly || s.CJ.GitHub.SentComments[id] {
				return "", fmt.Errorf("%s is not an unsent PR draft", id)
			}
			i := slices.IndexFunc(comments, func(c Comment) bool { return c.ID == item.ID })
			c := &comments[i]
			if reply >= 0 {
				if c.Replies[reply].ImportedFromGitHub() {
					return "", fmt.Errorf("%s is already published", id)
				}
				c.Replies[reply].Body = body
			} else {
				if c.GitHubID != 0 {
					return "", fmt.Errorf("%s is already published", id)
				}
				c.Body = body
			}
			c.UpdatedAt = Now()
			return id, nil
		}
		if !item.AIOnly {
			return "", fmt.Errorf("%s is not an AI discussion", id)
		}
		if path != "" && !s.IsGitHubFile(path) {
			return "", fmt.Errorf("select a PR diff location or add an overall comment")
		}
		draft := item.Comment.AtAnchor(body, author, s.CJ.ReviewRound)
		draft.ContextID = item.ID
		comments = append(comments, draft)
		if path == "" {
			s.CJ.ReviewComments = comments
		} else {
			s.SetFileComments(path, "", comments)
		}
		return draft.ID, nil
	}
	return "", &CommentNotFoundError{ID: id}
}
