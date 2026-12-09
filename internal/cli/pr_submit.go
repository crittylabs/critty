package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/review"
)

type prSubmitOptions struct {
	Event   string
	Viewed  bool
	DryRun  bool
	ownPR   bool
	pending github.PendingReview
}

type prPost struct {
	ID         string `json:"-"`
	Path       string `json:"path,omitempty"`
	To         int64  `json:"reply_to,omitempty"`
	Body       string `json:"body"`
	commentIDs []string
}

type prDraft struct {
	PendingReview    string              `json:"pending_review,omitempty"`
	SaveDraft        bool                `json:"save_draft,omitempty"`
	PullRequest      string              `json:"pull_request"`
	Review           *github.ReviewDraft `json:"review,omitempty"`
	Edits            []prPendingEdit     `json:"pending_comment_edits,omitempty"`
	Posts            []prPost            `json:"comments_and_replies,omitempty"`
	Viewed           map[string]bool     `json:"viewed,omitempty"`
	Resolved         map[string]bool     `json:"resolved,omitempty"`
	reviewCommentIDs []string
	inlineCommentIDs []string
	reviewReceiptID  string
	localVerdict     review.Verdict
	ownPRComment     bool
}

func submitPR(cmd *cobra.Command, client github.Client, key string, opts prSubmitOptions) error {
	switch opts.Event {
	case "", "comment", "approve", "request-changes", "draft":
	default:
		return fmt.Errorf("unknown GitHub review event %q", opts.Event)
	}
	return withPRSession(key, func(s *review.Session, patch *git.Patch) error {
		return submitPRSession(cmd.Context(), client, s, patch, opts, cmd.OutOrStdout())
	})
}

func submitPRSession(ctx context.Context, client github.Client, s *review.Session, patch *git.Patch, opts prSubmitOptions, out io.Writer) error {
	snapshot := *s.CJ.GitHub
	author, pending, err := client.CheckReview(ctx, snapshot)
	if err != nil {
		return err
	}
	previous := snapshot.PendingReviewID
	recoverPending := previous != "" && previous != pending.ID && (opts.Event != "" || !opts.Viewed)
	if recoverPending {
		if pending.ID != "" || opts.Event == "draft" {
			return fmt.Errorf("your pending GitHub review changed; resume the session to refresh it")
		}
		pending.ID = previous
	}
	opts.pending = pending
	opts.ownPR = author != "" && strings.EqualFold(author, snapshot.Version.Viewer)
	draft, err := buildPRDraft(s, patch, opts)
	if err != nil {
		return err
	}
	if recoverPending {
		reviews, err := client.Reviews(ctx, snapshot.Ref)
		if err != nil {
			return err
		}
		marker, err := pendingReceipt(s.Key, draft)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(reviews, func(r github.Review) bool {
			return r.NodeID == previous && r.User.Login == snapshot.Version.Viewer && prBodyMarker(r.Body) == marker
		}) {
			return fmt.Errorf("your pending GitHub review changed; resume the session to refresh it")
		}
	}
	if opts.DryRun {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(draft)
	}
	recordSent := func(ids []string) error {
		if len(ids) == 0 {
			return nil
		}
		return s.Update(func(current *review.Session) error {
			if current.CJ.GitHub.SentComments == nil {
				current.CJ.GitHub.SentComments = make(map[string]bool)
			}
			for _, id := range ids {
				current.CJ.GitHub.SentComments[id] = true
			}
			return nil
		})
	}
	if draft.Review == nil && len(draft.Posts) == 0 && len(draft.Viewed) == 0 && len(draft.Resolved) == 0 {
		_, err := fmt.Fprintln(out, "No pending GitHub changes.")
		return err
	}
	if draft.ownPRComment {
		if _, err := fmt.Fprintln(out, "GitHub accepts comments only on your own pull request. Publishing the feedback as a comment review."); err != nil {
			return err
		}
	}
	if (draft.PendingReview != "" || draft.SaveDraft) && (draft.Review != nil || len(draft.Posts) != 0) {
		if !recoverPending {
			if err := syncPendingReview(ctx, client, s, draft, pending, out); err != nil {
				return err
			}
		} else if _, err := fmt.Fprintln(out, "Pending GitHub review was already submitted."); err != nil {
			return err
		}
		ids := slices.Clone(draft.reviewCommentIDs)
		for _, post := range draft.Posts {
			ids = append(ids, post.commentIDs...)
		}
		if err := recordSent(ids); err != nil {
			return err
		}
		if draft.SaveDraft {
			imported, err := refreshPRComments(ctx, client, s, patch)
			if err != nil {
				return fmt.Errorf("draft saved on GitHub; refreshing comments: %w", err)
			}
			_, err = fmt.Fprintln(out, imported)
			return err
		}
	} else if err := publishPRDraft(ctx, client, snapshot, s.Key, draft, recordSent, out); err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(draft.Viewed)) {
		viewed := draft.Viewed[path]
		if err := syncPRViewed(ctx, client, s, snapshot, path, viewed); err != nil {
			return err
		}
		state := "unviewed"
		if viewed {
			state = "viewed"
		}
		if _, err := fmt.Fprintf(out, "Marked %q as %s on GitHub.\n", path, state); err != nil {
			return err
		}
	}
	if len(draft.Resolved) > 0 {
		if err := syncPRResolutions(ctx, client, s, snapshot, draft.Resolved, out); err != nil {
			return err
		}
	}
	if !s.CJ.RoundState.Finished && (draft.Review != nil || len(draft.Posts) > 0) {
		if err := s.Submit(draft.localVerdict, s.CJ.RoundState.ReviewCommentDraft, snapshot.Version.Viewer, nil); err != nil {
			return fmt.Errorf("recording the submitted PR review: %w", err)
		}
	}
	_, err = fmt.Fprintf(out, "GitHub PR synchronized: %s\n", snapshot.Ref.URL())
	return err
}

func buildPRDraft(s *review.Session, patch *git.Patch, opts prSubmitOptions) (prDraft, error) {
	snapshot := s.CJ.GitHub
	draft := prDraft{PullRequest: snapshot.Ref.URL(), SaveDraft: opts.Event == "draft", PendingReview: opts.pending.ID}
	if !draft.SaveDraft {
		draft.Resolved = prResolutionChanges(s)
	}
	if s.CJ.ReviewRound > 1 {
		draft.reviewReceiptID = strconv.Itoa(s.CJ.ReviewRound)
	}
	if !draft.SaveDraft && (opts.Viewed || opts.Event == "") {
		draft.Viewed = s.CJ.GitHubViewedChanges()
	}
	if opts.Viewed && opts.Event == "" {
		return draft, nil
	}
	draft.Edits = pendingEdits(s)
	if len(draft.Edits) != 0 && draft.PendingReview == "" {
		return draft, fmt.Errorf("the pending review for your edited comments is no longer available")
	}
	verdict := s.CJ.RoundState.Verdict
	switch opts.Event {
	case "approve":
		verdict = review.VerdictApprove
	case "request-changes":
		verdict = review.VerdictReject
	case "draft", "comment":
		verdict = review.VerdictComment
	}
	if !verdict.Valid() {
		verdict = review.VerdictComment
	}
	draft.localVerdict = verdict
	if opts.ownPR && verdict != review.VerdictComment {
		draft.ownPRComment = true
		verdict = review.VerdictComment
	}
	event := strings.ToUpper(string(verdict))
	if verdict == review.VerdictReject {
		event = "REQUEST_CHANGES"
	}
	batch := github.ReviewDraft{CommitID: snapshot.Version.HeadRefOID, Event: event}
	var summaries []string
	state := s.CJ.RoundState
	for _, comment := range s.CJ.ReviewComments {
		if s.CJ.LocalPRThread("", comment) {
			continue
		}
		if !state.Finished && comment.ID == state.ReviewCommentID {
			continue
		}
		if comment.GitHubID == 0 && !s.CJ.SentInPriorPRRound(comment.ID, comment.ReviewRound) {
			if body := strings.TrimSpace(comment.Body); body != "" {
				summaries = append(summaries, body)
				draft.reviewCommentIDs = append(draft.reviewCommentIDs, comment.ID)
			}
		}
		draft.postsForReplies(s, comment)
	}
	if !state.Finished {
		if body := strings.TrimSpace(state.ReviewCommentDraft); body != "" {
			summaries = append(summaries, body)
		}
	}
	for _, path := range s.SortedFiles() {
		file := patch.File(path)
		for _, comment := range s.FileComments(path) {
			if s.CJ.LocalPRThread(path, comment) {
				continue
			}
			if comment.GitHubID == 0 && !s.CJ.SentInPriorPRRound(comment.ID, comment.ReviewRound) {
				if err := draft.addThread(file, path, comment, &batch, snapshot.Version.HeadRefOID); err != nil {
					return draft, err
				}
			}
			draft.postsForReplies(s, comment)
		}
	}
	batch.Body = strings.Join(summaries, "\n\n")
	if event == "REQUEST_CHANGES" && batch.Body == "" && strings.TrimSpace(opts.pending.Body) == "" {
		return draft, fmt.Errorf("add a review summary before requesting changes on GitHub")
	}
	if draft.SaveDraft {
		batch.Event = ""
	}
	if draft.PendingReview != "" || event != "COMMENT" || batch.Body != "" || len(batch.Comments) > 0 {
		draft.Review = &batch
	}
	if opts.Event != "" && !draft.SaveDraft && draft.Review == nil && len(draft.Posts) == 0 && len(draft.Resolved) == 0 {
		return draft, fmt.Errorf("the review has no GitHub comments or resolution changes to publish")
	}
	return draft, nil
}

func (d *prDraft) postsForReplies(s *review.Session, c review.Comment) {
	if c.GitHubID == 0 {
		return
	}
	for _, reply := range c.Replies {
		if !reply.ImportedFromGitHub() && !s.CJ.SentInPriorPRRound(reply.ID, reply.ReviewRound) && strings.TrimSpace(reply.Body) != "" {
			d.Posts = append(d.Posts, prPost{ID: reply.ID, To: c.GitHubID, Body: reply.Body, commentIDs: []string{reply.ID}})
		}
	}
}

func (d *prDraft) addThread(file *git.PatchFile, path string, c review.Comment, batch *github.ReviewDraft, head string) error {
	if file == nil {
		return fmt.Errorf("comment %s is outside the GitHub diff (%q)", c.ID, path)
	}
	body := prThreadBody(c)
	if strings.TrimSpace(body) == "" {
		return nil
	}
	if c.Scope == "file" {
		d.Posts = append(d.Posts, prPost{ID: c.ID, Path: path, Body: body, commentIDs: prThreadIDs(c)})
		return nil
	}
	if c.Drifted || c.CommitSHA != "" && c.CommitSHA != head || c.HeadSHA != "" && c.HeadSHA != head ||
		!prDiffContains(file.Diff, c.Side, c.StartLine, c.EndAt()) {
		return fmt.Errorf("comment %s has no valid GitHub diff position (%q:%d); move it or use a file comment", c.ID, path, c.StartLine)
	}
	side := "RIGHT"
	if c.Side == "old" {
		side = "LEFT"
	}
	inline := github.Inline{Path: path, Body: body, Line: c.EndAt(), Side: side}
	if c.StartLine < inline.Line {
		inline.StartLine, inline.StartSide = c.StartLine, side
	}
	batch.Comments = append(batch.Comments, inline)
	d.inlineCommentIDs = append(d.inlineCommentIDs, c.ID)
	d.reviewCommentIDs = append(d.reviewCommentIDs, prThreadIDs(c)...)
	return nil
}

// A local thread becomes one GitHub comment, including its local follow-ups.
func prThreadBody(c review.Comment) string {
	body := c.Body
	for _, reply := range c.Replies {
		if strings.TrimSpace(reply.Body) != "" {
			body += "\n\n" + reply.Body
		}
	}
	return body
}

func prThreadIDs(c review.Comment) []string {
	ids := []string{c.ID}
	for _, reply := range c.Replies {
		if strings.TrimSpace(reply.Body) != "" {
			ids = append(ids, reply.ID)
		}
	}
	return ids
}

func prDiffContains(diff *git.DiffInfo, side string, start, end int) bool {
	if diff == nil || start < 1 || end < start {
		return false
	}
	if side == "old" {
		oldLines := make(map[int]bool)
		for _, lines := range diff.DeletedAfter {
			for _, line := range lines {
				oldLines[line.OldLineNum] = true
			}
		}
		for line := start; line <= end; line++ {
			if !oldLines[line] {
				return false
			}
		}
		return true
	}
	for line := start; line <= end; line++ {
		if !diff.ChangedLines[line] && diff.CommonLines[line] == 0 {
			return false
		}
	}
	return true
}

const prMarker = "<!-- critty-pr:"

func prBodyMarker(body string) string {
	body = strings.TrimSpace(body)
	if i := strings.LastIndex(body, prMarker); i >= 0 && strings.HasSuffix(body, " -->") {
		return body[i:]
	}
	return ""
}

func prReceiptPrefix(key, kind, id string) string {
	return fmt.Sprintf("%s%s:%s:%x:", prMarker, key, kind, sha256.Sum256([]byte(id)))
}

func stripPRMarker(body string) string {
	if marker := prBodyMarker(body); marker != "" {
		return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(body), marker), "\n\n")
	}
	return body
}

// The stable key lets a retry find an operation that GitHub accepted even if
// the HTTP response was lost. The digest detects edits to a submitted draft.
func prReceipt(key, kind, id string, value any) (prefix, marker string, err error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", "", err
	}
	prefix = prReceiptPrefix(key, kind, id)
	return prefix, fmt.Sprintf("%s%x -->", prefix, sha256.Sum256(data)), nil
}

func prAlreadyPosted(bodies []string, key, kind, id string, value any) (string, bool, error) {
	prefix, marker, err := prReceipt(key, kind, id, value)
	if err != nil {
		return "", false, err
	}
	for _, body := range bodies {
		if strings.HasSuffix(strings.TrimSpace(body), marker) {
			return marker, true, nil
		}
		if strings.Contains(body, prefix) {
			return "", false, fmt.Errorf("this %s was already published with different content; open a new PR review to submit another draft", kind)
		}
	}
	return marker, false, nil
}

func withPRMarker(body, marker string) string {
	if body == "" {
		return marker
	}
	return body + "\n\n" + marker
}

func publishPRDraft(ctx context.Context, client github.Client, snapshot github.Snapshot, key string, draft prDraft, recordSent func([]string) error, out io.Writer) error {
	var batch *github.ReviewDraft
	if draft.Review != nil {
		reviews, err := client.Reviews(ctx, snapshot.Ref)
		if err != nil {
			return err
		}
		var bodies []string
		for _, item := range reviews {
			if item.User.Login == snapshot.Version.Viewer {
				bodies = append(bodies, item.Body)
			}
		}
		marker, sent, err := prAlreadyPosted(bodies, key, "review", draft.reviewReceiptID, draft.Review)
		if err != nil {
			return err
		}
		if !sent {
			copy := *draft.Review
			copy.Body = withPRMarker(copy.Body, marker)
			copy.Comments = slices.Clone(copy.Comments)
			for i := range copy.Comments {
				item := &copy.Comments[i]
				_, inlineMarker, err := prReceipt(key, "inline", draft.inlineCommentIDs[i], *item)
				if err != nil {
					return err
				}
				item.Body = withPRMarker(item.Body, inlineMarker)
			}
			batch = &copy
		} else {
			if err := recordSent(draft.reviewCommentIDs); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(out, "GitHub review was already posted (%s, %d inline comments).\n", draft.Review.Event, len(draft.Review.Comments)); err != nil {
				return err
			}
		}
	}
	var posts []prPost
	if len(draft.Posts) > 0 {
		comments, err := client.Comments(ctx, snapshot.Ref)
		if err != nil {
			return err
		}
		var bodies []string
		for _, item := range comments {
			if item.User.Login == snapshot.Version.Viewer {
				bodies = append(bodies, item.Body)
			}
		}
		for _, post := range draft.Posts {
			// The ID is local identity; the fingerprint also includes the target.
			marker, sent, err := prAlreadyPosted(bodies, key, "comment", post.ID, post)
			if err != nil {
				return err
			}
			if !sent {
				post.Body = withPRMarker(post.Body, marker)
				posts = append(posts, post)
			} else {
				if err := recordSent(post.commentIDs); err != nil {
					return err
				}
				if _, err := fmt.Fprintf(out, "Already posted %s.\n", post.target()); err != nil {
					return err
				}
			}
		}
	}
	if batch != nil {
		if err := client.Check(ctx, snapshot); err != nil {
			return err
		}
		if err := client.Submit(ctx, snapshot.Ref, *batch); err != nil {
			return fmt.Errorf("submitting GitHub review: %w", err)
		}
		if err := recordSent(draft.reviewCommentIDs); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "Posted GitHub review (%s, %d inline comments).\n", batch.Event, len(batch.Comments)); err != nil {
			return err
		}
	}
	for _, post := range posts {
		if err := client.Check(ctx, snapshot); err != nil {
			return err
		}
		if post.To != 0 {
			if err := client.Reply(ctx, snapshot.Ref, post.To, post.Body); err != nil {
				return fmt.Errorf("posting reply to GitHub comment %d: %w", post.To, err)
			}
		} else if err := client.FileComment(ctx, snapshot, post.Path, post.Body); err != nil {
			return fmt.Errorf("posting GitHub file comment on %q: %w", post.Path, err)
		}
		if err := recordSent(post.commentIDs); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "Posted %s.\n", post.target()); err != nil {
			return err
		}
	}
	return nil
}

func (p prPost) target() string {
	if p.To != 0 {
		return fmt.Sprintf("reply to GitHub comment %d", p.To)
	}
	return fmt.Sprintf("GitHub file comment on %q", p.Path)
}

func syncPRViewed(ctx context.Context, client github.Client, s *review.Session, snapshot github.Snapshot, path string, viewed bool) error {
	if err := client.Check(ctx, snapshot); err != nil {
		return err
	}
	if err := client.SetViewed(ctx, snapshot, path, viewed); err != nil {
		return err
	}
	if err := client.Check(ctx, snapshot); err != nil {
		return fmt.Errorf("Viewed changed on GitHub for %q, but its PR version could not be confirmed: %w", path, err)
	}
	return s.Update(func(current *review.Session) error {
		current.CJ.GitHub.Viewed[path] = viewed
		return nil
	})
}
