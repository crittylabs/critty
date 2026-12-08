package review

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

type Verdict string

const (
	VerdictApprove Verdict = "approve"
	VerdictReject  Verdict = "reject"
	VerdictComment Verdict = "comment"
)

func (v Verdict) Valid() bool {
	return v == VerdictApprove || v == VerdictReject || v == VerdictComment
}

// SetSubmission records a round's decision and its optional review-level
// comment.  Reusing the comment ID makes failed saves safe to retry.
func (s *Session) SetSubmission(verdict Verdict, body, author string) {
	body = strings.TrimSpace(body)
	state := &s.CJ.RoundState
	state.Verdict = verdict
	for i := range s.CJ.ReviewComments {
		c := &s.CJ.ReviewComments[i]
		if c.ID != state.ReviewCommentID {
			continue
		}
		if body == "" {
			s.CJ.ReviewComments = append(s.CJ.ReviewComments[:i], s.CJ.ReviewComments[i+1:]...)
			state.ReviewCommentID = ""
			return
		}
		c.Body, c.UpdatedAt = body, Now()
		c.Resolved = verdict == VerdictApprove
		c.ResolvedRound = 0
		if c.Resolved {
			c.ResolvedRound = s.CJ.ReviewRound
		}
		return
	}
	if body == "" {
		return
	}
	s.AppendReviewComment(body, author, "")
	c := &s.CJ.ReviewComments[len(s.CJ.ReviewComments)-1]
	state.ReviewCommentID = c.ID
	c.Resolved = verdict == VerdictApprove
	if c.Resolved {
		c.ResolvedRound = s.CJ.ReviewRound
	}
}

func (s *Session) SubmissionComment() *Comment {
	for _, c := range s.CJ.ReviewComments {
		if c.ID == s.CJ.RoundState.ReviewCommentID {
			return &c
		}
	}
	return nil
}

// Submit validates the final review state before publishing the verdict or
// resolving any threads.  The validator sees the same comments as the agent.
func (s *Session) Submit(verdict Verdict, draft, author string, validate func(*Session) error) error {
	resolveAll := verdict == VerdictApprove && s.CJ.GitHub == nil
	var unresolved []ListedComment
	if resolveAll {
		unresolved = s.CJ.ListComments(true)
	}
	return s.Update(func(current *Session) error {
		if resolveAll && !reflect.DeepEqual(unresolved, current.CJ.ListComments(true)) {
			return fmt.Errorf("new feedback arrived while approving; review it before retrying")
		}
		// Disk-backed updates already work on a separately loaded state.
		var accepted bool
		if current.InMemory() && validate != nil {
			previous := current.CJ
			current.CJ.ReviewComments = slices.Clone(previous.ReviewComments)
			current.CJ.Files = maps.Clone(previous.Files)
			for path, file := range current.CJ.Files {
				file.Comments = slices.Clone(file.Comments)
				current.CJ.Files[path] = file
			}
			defer func() {
				if !accepted {
					current.CJ = previous
				}
			}()
		}
		current.SetSubmission(verdict, draft, author)
		current.CJ.RoundState.ReviewCommentDraft = draft
		if resolveAll {
			current.resolveAllForSubmission()
		}
		if validate != nil {
			if err := validate(current); err != nil {
				return err
			}
		}
		replies := []string{}
		for _, comment := range current.CJ.ListComments(false) {
			for _, reply := range comment.Replies {
				replies = append(replies, reply.ID)
			}
		}
		current.CJ.RoundState.SubmittedReplies = replies
		current.CJ.RoundState.Finished = true
		accepted = true
		return nil
	})
}

func (s *Session) resolveAllForSubmission() {
	now := Now()
	resolve := func(comments []Comment) {
		for i := range comments {
			if !comments[i].Resolved {
				comments[i].Resolved = true
				comments[i].ResolvedRound = s.CJ.ReviewRound
				comments[i].UpdatedAt = now
			}
		}
	}
	resolve(s.CJ.ReviewComments)
	for _, file := range s.CJ.Files {
		resolve(file.Comments)
	}
}
