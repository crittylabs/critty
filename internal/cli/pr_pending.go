package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"

	"github.com/crittylabs/critty/v2/internal/github"
	"github.com/crittylabs/critty/v2/internal/review"
)

type prPendingEdit struct {
	ID   int64  `json:"github_id"`
	Body string `json:"body"`
	base string
}

func pendingEdits(s *review.Session) []prPendingEdit {
	var edits []prPendingEdit
	for _, c := range s.CJ.ListComments(false) {
		if c.AIOnly {
			continue
		}
		if c.PendingEditBase != nil {
			edits = append(edits, prPendingEdit{c.GitHubID, c.Body, *c.PendingEditBase})
		}
		for _, r := range c.Replies {
			if r.PendingEditBase != nil {
				edits = append(edits, prPendingEdit{r.GitHubID, r.Body, *r.PendingEditBase})
			}
		}
	}
	return edits
}

// Match edits by GitHub ID and reject stale changes before making any writes.
func pendingEditTargets(edits []prPendingEdit, comments []github.Comment, importing bool) (map[int64]github.Comment, error) {
	targets := make(map[int64]github.Comment)
	if len(edits) == 0 {
		return targets, nil
	}
	for _, item := range comments {
		targets[item.ID] = item
	}
	for _, edit := range edits {
		item, ok := targets[edit.ID]
		if !ok || !item.Pending && !(importing && stripPRMarker(item.Body) == edit.Body) {
			return nil, fmt.Errorf("comment #%d is no longer pending on GitHub; your local edit has been kept", edit.ID)
		}
		if body := stripPRMarker(item.Body); body != edit.base && body != edit.Body {
			return nil, fmt.Errorf("pending comment #%d was edited both locally and on GitHub; your local edit has been kept", edit.ID)
		}
	}
	return targets, nil
}

// Sync every comment through the same pending review, including replies and
// file comments which the ordinary REST endpoints would publish immediately.
func syncPendingReview(ctx context.Context, client github.Client, s *review.Session, draft prDraft, pending github.PendingReview, out io.Writer) error {
	snapshot := *s.CJ.GitHub
	comments, threads, err := client.Discussion(ctx, snapshot, pending)
	if err != nil {
		return err
	}
	edits, err := pendingEditTargets(draft.Edits, comments, false)
	if err != nil {
		return err
	}
	var bodies []string
	targets := map[int64]string{}
	for _, item := range comments {
		if item.User.Login == snapshot.Version.Viewer {
			bodies = append(bodies, item.Body)
		}
		if item.InReplyTo == 0 {
			targets[item.ID] = threads[item.NodeID].ID
		}
	}
	type addition struct {
		item           github.Inline
		thread, target string
	}
	var queue []addition
	enqueue := func(kind, id string, value any, item github.Inline, thread, target string) error {
		marker, exists, err := prAlreadyPosted(bodies, s.Key, kind, id, value)
		if err != nil {
			return err
		}
		if !exists {
			item.Body = withPRMarker(item.Body, marker)
			queue = append(queue, addition{item, thread, target})
		}
		return nil
	}
	if draft.Review != nil {
		for i, item := range draft.Review.Comments {
			if err := enqueue("inline", draft.inlineCommentIDs[i], item, item, "", fmt.Sprintf("comment on %s:%d", item.Path, item.Line)); err != nil {
				return err
			}
		}
	}
	for _, post := range draft.Posts {
		thread := targets[post.To]
		if post.To != 0 && thread == "" {
			return fmt.Errorf("cannot locate GitHub thread for reply to #%d", post.To)
		}
		if err := enqueue("comment", post.ID, post, github.Inline{Path: post.Path, Body: post.Body}, thread, post.target()); err != nil {
			return err
		}
	}
	local := ""
	if draft.Review != nil {
		local = draft.Review.Body
	}
	if pending.ID == "" {
		if err := client.Check(ctx, snapshot); err != nil {
			return err
		}
		pending.ID, err = client.StartPending(ctx, snapshot)
		if err != nil {
			return err
		}
	}
	for _, edit := range draft.Edits {
		item := edits[edit.ID]
		if stripPRMarker(item.Body) == edit.Body {
			continue
		}
		if _, latest, err := client.CheckReview(ctx, snapshot); err != nil {
			return err
		} else if latest.ID != pending.ID {
			return fmt.Errorf("pending review changed before updating comment #%d", edit.ID)
		}
		body := edit.Body
		if marker := prBodyMarker(item.Body); marker != "" {
			body = withPRMarker(body, marker)
		}
		if err := client.EditPendingComment(ctx, item.NodeID, body); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "Updated pending GitHub comment #%d.\n", edit.ID); err != nil {
			return err
		}
	}
	for _, entry := range queue {
		if err := client.Check(ctx, snapshot); err != nil {
			return err
		}
		if err := client.AddPending(ctx, pending.ID, entry.item, entry.thread); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "Saved pending %s.\n", entry.target); err != nil {
			return err
		}
	}
	_, latest, err := client.CheckReview(ctx, snapshot)
	if err != nil {
		return err
	}
	if latest.ID != pending.ID {
		return fmt.Errorf("pending review changed while saving feedback; resume to refresh it")
	}
	body, err := pendingReviewBody(s.Key, latest.Body, local, draft.SaveDraft)
	if err != nil {
		return err
	}
	if draft.SaveDraft {
		if body != latest.Body {
			if err := client.FinishPending(ctx, pending.ID, "", body); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintf(out, "GitHub review %s is pending (%d new comments or replies).\n", pending.ID, len(queue))
		return err
	}
	marker, err := pendingReceipt(s.Key, draft)
	if err != nil {
		return err
	}
	if err := client.FinishPending(ctx, pending.ID, draft.Review.Event, withPRMarker(body, marker)); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Submitted pending GitHub review %s (%s).\n", pending.ID, draft.Review.Event)
	return err
}

// Keep the viewer's original summary and edits outside our saved section.
// The digest detects competing edits to the same section across sessions.
func pendingReviewBody(key, remote, local string, draft bool) (string, error) {
	prefix := "<!-- critty-draft:" + key + ":"
	closeMark := "<!-- /critty-draft:" + key + " -->"
	before, rest, found := strings.Cut(remote, prefix)
	if !found && local == "" {
		return remote, nil
	}
	after := ""
	if found {
		digest, block, opened := strings.Cut(rest, " -->")
		saved, suffix, closed := strings.Cut(block, closeMark)
		if !opened || !closed {
			return "", fmt.Errorf("the saved summary markers changed on GitHub")
		}
		after = suffix
		saved = strings.TrimSpace(saved)
		if fmt.Sprintf("%x", sha256.Sum256([]byte(saved))) != digest {
			if fmt.Sprintf("%x", sha256.Sum256([]byte(local))) != digest && local != saved {
				return "", fmt.Errorf("the review summary was edited both locally and on GitHub")
			}
			local = saved
		}
	}
	var parts []string
	if before = strings.TrimSpace(before); before != "" {
		parts = append(parts, before)
	}
	if local != "" {
		if draft {
			local = fmt.Sprintf("%s%x -->\n\n%s\n\n%s", prefix, sha256.Sum256([]byte(local)), local, closeMark)
		}
		parts = append(parts, local)
	}
	if after = strings.TrimSpace(after); after != "" {
		parts = append(parts, after)
	}
	return strings.Join(parts, "\n\n"), nil
}

func pendingReceipt(key string, draft prDraft) (string, error) {
	_, marker, err := prReceipt(key, "review", draft.reviewReceiptID, struct {
		Review *github.ReviewDraft
		Posts  []prPost
		Edits  []prPendingEdit `json:",omitempty"`
	}{draft.Review, draft.Posts, draft.Edits})
	return marker, err
}
