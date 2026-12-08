package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/github"
	"github.com/crittylabs/critty/v2/internal/review"
)

type prImportSummary struct {
	threads, replies, resolved, reopened []int64
	pending                              []int64
}

func (s prImportSummary) String() string {
	text := fmt.Sprintf("GitHub comments imported: %s, %s, %s, %s.",
		formatPRImport(s.threads, "new thread", "new threads"),
		formatPRImport(s.replies, "new reply", "new replies"),
		formatPRImport(s.resolved, "resolved", "resolved"),
		formatPRImport(s.reopened, "reopened", "reopened"))
	if len(s.pending) > 0 {
		text += " " + formatPRImport(s.pending, "pending comment", "pending comments") + "."
	}
	return text
}

func formatPRImport(ids []int64, singular, plural string) string {
	label := plural
	if len(ids) == 1 {
		label = singular
	}
	summary := fmt.Sprintf("%d %s", len(ids), label)
	if len(ids) == 0 {
		return summary
	}
	const limit = 4
	var items []string
	for _, id := range ids[:min(limit, len(ids))] {
		items = append(items, "#"+strconv.FormatInt(id, 10))
	}
	if len(ids) > limit {
		items = append(items, "…")
	}
	return summary + " (" + strings.Join(items, ", ") + ")"
}

func refreshPRComments(ctx context.Context, client github.Client, s *review.Session, patch *git.Patch) (prImportSummary, error) {
	snapshot := *s.CJ.GitHub
	_, pending, err := client.CheckReview(ctx, snapshot)
	if err != nil {
		return prImportSummary{}, err
	}
	comments, threads, err := client.Discussion(ctx, snapshot, pending)
	if err != nil {
		return prImportSummary{}, err
	}
	var legacyReviews []github.Review
	if pendingLegacyPRComment(s) != "" {
		legacyReviews, err = client.Reviews(ctx, snapshot.Ref)
		if err != nil {
			return prImportSummary{}, err
		}
	}
	var summary prImportSummary
	err = s.Update(func(current *review.Session) error {
		if _, err := pendingEditTargets(pendingEdits(current), comments, true); err != nil {
			return err
		}
		current.CJ.GitHub.PendingReviewID = pending.ID
		legacy := legacyPRCommentID(current, comments, legacyReviews)
		summary = mergePRComments(current, patch, comments, threads, legacy)
		return nil
	})
	return summary, err
}

func importPRComments(s *review.Session, patch *git.Patch, remote []github.Comment, threads map[string]github.ReviewThread) prImportSummary {
	return mergePRComments(s, patch, remote, threads, nil)
}

func mergePRComments(s *review.Session, patch *git.Patch, remote []github.Comment, threads map[string]github.ReviewThread, legacy map[int64]string) prImportSummary {
	var summary prImportSummary
	replies := make(map[int64][]github.Comment)
	for _, item := range remote {
		if item.InReplyTo != 0 {
			replies[item.InReplyTo] = append(replies[item.InReplyTo], item)
		}
	}
	// GitHub removes a pending root when its author discards the draft. Keep
	// local replies to a removed root available for recovery.
	present := make(map[int64]bool, len(remote))
	for _, item := range remote {
		present[item.ID] = true
	}
	prune := func(comments []review.Comment) []review.Comment {
		return slices.DeleteFunc(comments, func(c review.Comment) bool {
			return c.GitHubPending && !present[c.GitHubID] && !slices.ContainsFunc(c.Replies, func(r review.Reply) bool { return !r.ImportedFromGitHub() })
		})
	}
	s.CJ.ReviewComments = prune(s.CJ.ReviewComments)
	for path, file := range s.CJ.Files {
		file.Comments = prune(file.Comments)
		s.CJ.Files[path] = file
	}
	for _, item := range remote {
		if item.InReplyTo != 0 || item.ID == 0 {
			continue
		}
		end, start := item.Line, item.StartLine
		drifted := end == 0 && item.SubjectType != "file"
		if drifted {
			end, start = item.OriginalLine, item.OriginalStartLine
		}
		if start == 0 {
			start = end
		}
		comment := review.Comment{
			ID: fmt.Sprintf("github-%d", item.ID), GitHubID: item.ID,
			Body: stripPRMarker(item.Body), StartLine: start, EndLine: end,
			Author: item.User.Login, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
			Drifted: drifted, GitHubPending: item.Pending,
		}
		if thread, ok := threads[item.NodeID]; ok {
			comment.GitHubThreadID = thread.ID
			comment.Resolved = thread.IsResolved
			comment.GitHubResolved = &thread.IsResolved
		}
		if item.Side == "LEFT" {
			comment.Side = "old"
		}
		if item.SubjectType == "file" {
			comment.Scope = "file"
		}
		if file := patch.File(item.Path); file != nil {
			if drifted {
				comment.Anchor = item.DiffHunk
			}
			comments := mergePRComment(s, s.FileComments(item.Path), comment, replies[item.ID], prBodyMarker(item.Body), legacy[item.ID], &summary)
			s.SetFileComments(item.Path, file.Change.ReviewStatus(), comments)
			continue
		}
		comment.Scope = "review"
		if comment.GitHubPending {
			comment.Anchor = fmt.Sprintf("GitHub thread on %q\n%s", item.Path, item.DiffHunk)
		} else {
			comment.Body = fmt.Sprintf("GitHub thread on %q\n\n%s", item.Path, comment.Body)
			if item.DiffHunk != "" {
				comment.Body += "\n\n> " + strings.ReplaceAll(item.DiffHunk, "\n", "\n> ")
			}
		}
		s.CJ.ReviewComments = mergePRComment(s, s.CJ.ReviewComments, comment, replies[item.ID], prBodyMarker(item.Body), legacy[item.ID], &summary)
	}
	return summary
}

func mergePRComment(s *review.Session, comments []review.Comment, incoming review.Comment, replies []github.Comment, marker, legacyID string, summary *prImportSummary) []review.Comment {
	index := slices.IndexFunc(comments, func(c review.Comment) bool { return c.GitHubID == incoming.GitHubID })
	if index < 0 && incoming.Author == s.CJ.GitHub.Version.Viewer {
		index = slices.IndexFunc(comments, func(c review.Comment) bool {
			return c.ID != "" && c.GitHubID == 0 && (c.ID == legacyID ||
				strings.HasPrefix(marker, prReceiptPrefix(s.Key, "inline", c.ID)) ||
				strings.HasPrefix(marker, prReceiptPrefix(s.Key, "comment", c.ID)))
		})
	}
	var oldReplies []review.Reply
	var bundledReplies, previouslyResolved bool
	if index < 0 {
		summary.threads = append(summary.threads, incoming.GitHubID)
		if incoming.GitHubPending {
			summary.pending = append(summary.pending, incoming.GitHubID)
		}
	}
	if index >= 0 {
		old := comments[index]
		if old.PendingEditBase != nil && incoming.GitHubPending {
			incoming.SetBody(old.Body)
		}
		previouslyResolved = old.Resolved
		incoming.ID, incoming.ReviewRound = old.ID, old.ReviewRound
		incoming.ContextID, incoming.ContextReplyID = old.ContextID, old.ContextReplyID
		incoming.CarriedForward = old.CarriedForward
		switch {
		case incoming.GitHubResolved == nil:
			incoming.GitHubThreadID, incoming.GitHubResolved = old.GitHubThreadID, old.GitHubResolved
			incoming.Resolved, incoming.ResolvedRound = old.Resolved, old.ResolvedRound
		case old.GitHubResolved != nil && old.Resolved != *old.GitHubResolved,
			old.GitHubResolved == nil && old.ResolvedRound != 0:
			incoming.Resolved, incoming.ResolvedRound = old.Resolved, old.ResolvedRound
		}
		oldReplies, bundledReplies = old.Replies, old.GitHubID == 0
	}
	if incoming.Resolved && !previouslyResolved {
		summary.resolved = append(summary.resolved, incoming.GitHubID)
	} else if previouslyResolved && !incoming.Resolved {
		summary.reopened = append(summary.reopened, incoming.GitHubID)
	}
	matched := make(map[string]bool)
	for _, item := range replies {
		reply := review.Reply{
			ID: fmt.Sprintf("github-reply-%d", item.ID), GitHubID: item.ID, GitHubPending: item.Pending,
			Author: item.User.Login, Body: stripPRMarker(item.Body), CreatedAt: item.CreatedAt,
		}
		published := prBodyMarker(item.Body)
		newReply := true
		for _, old := range oldReplies {
			if old.GitHubID == item.ID || old.ID == reply.ID ||
				item.User.Login == s.CJ.GitHub.Version.Viewer &&
					strings.HasPrefix(published, prReceiptPrefix(s.Key, "comment", old.ID)) {
				if old.PendingEditBase != nil && reply.GitHubPending {
					reply.SetBody(old.Body)
				}
				reply.ID, reply.ReviewRound = old.ID, old.ReviewRound
				matched[old.ID] = true
				newReply = !old.ImportedFromGitHub()
				break
			}
		}
		if newReply {
			summary.replies = append(summary.replies, item.ID)
			if item.Pending {
				summary.pending = append(summary.pending, item.ID)
			}
		}
		incoming.Replies = append(incoming.Replies, reply)
	}
	for _, reply := range oldReplies {
		if !reply.ImportedFromGitHub() && !matched[reply.ID] && !(bundledReplies && s.CJ.GitHub.SentComments[reply.ID]) {
			incoming.Replies = append(incoming.Replies, reply)
		}
	}
	if index >= 0 {
		comments[index] = incoming
		return comments
	}
	return append(comments, incoming)
}

// Older Critty versions only marked the enclosing review. Reconnect that
// review's comment when its receipt and both sides identify exactly one item.
func pendingLegacyPRComment(s *review.Session) string {
	id := ""
	for _, c := range s.CJ.ListComments(false) {
		if c.GitHubID != 0 || c.Scope != "line" || !s.CJ.GitHub.SentComments[c.ID] {
			continue
		}
		if id != "" {
			return ""
		}
		id = c.ID
	}
	return id
}

func legacyPRCommentID(s *review.Session, remote []github.Comment, reviews []github.Review) map[int64]string {
	id := pendingLegacyPRComment(s)
	if id == "" {
		return nil
	}
	viewer := s.CJ.GitHub.Version.Viewer
	var knownReviewID int64
	for _, r := range reviews {
		if r.ID != 0 && r.User.Login == viewer && strings.HasPrefix(prBodyMarker(r.Body), prReceiptPrefix(s.Key, "review", "")) {
			if knownReviewID != 0 {
				return nil
			}
			knownReviewID = r.ID
		}
	}
	var candidate int64
	for _, c := range remote {
		if knownReviewID == 0 || c.ReviewID != knownReviewID || c.InReplyTo != 0 || c.User.Login != viewer {
			continue
		}
		if candidate != 0 || prBodyMarker(c.Body) != "" {
			return nil
		}
		candidate = c.ID
	}
	if candidate == 0 {
		return nil
	}
	return map[int64]string{candidate: id}
}

func prResolutionChanges(s *review.Session) map[string]bool {
	changes := make(map[string]bool)
	for _, c := range s.CJ.ListComments(false) {
		if !c.AIOnly && c.GitHubResolutionChanged() {
			changes[c.GitHubThreadID] = c.Resolved
		}
	}
	return changes
}

func syncPRResolutions(ctx context.Context, client github.Client, s *review.Session, snapshot github.Snapshot, changes map[string]bool, out io.Writer) error {
	threads, err := client.ReviewThreads(ctx, snapshot)
	if err != nil {
		return err
	}
	current := make(map[string]bool, len(threads))
	for _, thread := range threads {
		current[thread.ID] = thread.IsResolved
	}
	for _, id := range slices.Sorted(maps.Keys(changes)) {
		resolved := changes[id]
		before, ok := current[id]
		if !ok {
			return fmt.Errorf("GitHub review thread %s is no longer available", id)
		}
		if before != resolved {
			if err := client.Check(ctx, snapshot); err != nil {
				return err
			}
			if err := client.SetThreadResolved(ctx, id, resolved); err != nil {
				return err
			}
		}
		if err := s.Update(func(current *review.Session) error {
			update := func(comments []review.Comment) {
				for i := range comments {
					if comments[i].GitHubThreadID == id {
						comments[i].GitHubResolved = &resolved
					}
				}
			}
			update(current.CJ.ReviewComments)
			for _, file := range current.CJ.Files {
				update(file.Comments)
			}
			return nil
		}); err != nil {
			return err
		}
		action := "Unresolved"
		if resolved {
			action = "Resolved"
		}
		if before == resolved {
			action = "Already " + strings.ToLower(action)
		}
		if _, err := fmt.Fprintf(out, "%s GitHub thread %s.\n", action, id); err != nil {
			return err
		}
	}
	return nil
}
