package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/github"
	"github.com/crittylabs/critty/v2/internal/review"
)

const prDraftChangesID = "github-pr-draft-changes"

func refreshPR(ctx context.Context, client github.Client, key string) error {
	var pr github.PullRequest
	var transfer *prTransfer
	err := withPRSession(key, func(source *review.Session, patch *git.Patch) error {
		var err error
		pr, _, err = fetchPR(ctx, client, []string{source.CJ.GitHub.Ref.URL()})
		if err == nil {
			transfer, err = comparePRDrafts(source, patch, pr)
		}
		return err
	})
	if err != nil {
		return err
	}
	return openLoadedPR(pr, transfer)
}

type prTransfer struct {
	reuseAttachments bool
	source           *review.Session
	report           strings.Builder
	drafts           []review.ListedComment
	summary          string
}

func (t *prTransfer) document() review.AttachedDocument {
	return review.SnapshotDocument(prDraftChangesID, "DRAFT_CHANGES.md", t.report.String())
}

func (t *prTransfer) apply(s *review.Session) {
	for _, item := range t.drafts {
		if item.Path == nil {
			s.CJ.ReviewComments = append(s.CJ.ReviewComments, item.Comment)
		} else {
			path := *item.Path
			s.SetFileComments(path, "", append(s.FileComments(path), item.Comment))
		}
	}
	s.CJ.RoundState.ReviewCommentDraft = t.summary
}

func comparePRDrafts(source *review.Session, before *git.Patch, pr github.PullRequest) (*prTransfer, error) {
	old, next := source.CJ.GitHub, pr.Snapshot
	if old.Ref != next.Ref {
		return nil, fmt.Errorf("different GitHub PR")
	}
	if err := old.Version.Check(next.Version); !errors.Is(err, github.ErrRevisionChanged) {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("PR revision is unchanged; resume with critty sessions resume %s", source.Key)
	}
	t := &prTransfer{source: source}
	fmt.Fprintf(&t.report, "# Review updated PR drafts\n\nPrevious session: %s\n\n", source.Key)
	revision := func(label string, v github.Version) {
		writeDraftText(&t.report, fmt.Sprintf("%s: %s (%s) ... %s", label, v.BaseRefName, v.BaseTip(), v.HeadRefOID))
	}
	revision("Previous", old.Version)
	revision("Updated", next.Version)
	t.report.WriteString("Check carried drafts against the updated diff before submitting. Recreate any feedback marked for manual review. The previous session keeps the original drafts, private discussions, and local Viewed and resolution changes. Recheck Story references against the updated diff. Choose a new verdict after review.\n\n")
	state := source.CJ.RoundState
	if !state.Finished {
		if old.PendingReviewID != "" && state.ReviewCommentDraft != "" {
			t.manual("", "Compare the overall draft with the GitHub pending review", state.ReviewCommentDraft)
		} else {
			t.summary = state.ReviewCommentDraft
		}
	}
	posted := make(map[string]bool)
	for _, c := range pr.Comments {
		if c.User.Login == next.Version.Viewer {
			marker := prBodyMarker(c.Body)
			if end := strings.LastIndexByte(marker, ':'); end >= 0 {
				posted[marker[:end+1]] = true
			}
		}
	}
	sent := func(id string) bool {
		if old.SentComments[id] {
			return true
		}
		return posted[prReceiptPrefix(source.Key, "inline", id)] || posted[prReceiptPrefix(source.Key, "comment", id)]
	}
	for _, item := range source.CJ.ListComments(false) {
		path := ""
		if item.Path != nil {
			path = *item.Path
		}
		if item.AIOnly || source.CJ.LocalPRThread(path, item.Comment) {
			continue
		}
		if item.GitHubID != 0 || sent(item.ID) {
			if item.PendingEditBase != nil {
				t.manual(path, "Edited pending comment", item.Body)
			}
			for _, r := range item.Replies {
				if r.PendingEditBase != nil || (!r.ImportedFromGitHub() && !sent(r.ID)) {
					t.manual(path, fmt.Sprintf("Reply on thread %s", item.ID), r.Body)
				}
			}
			continue
		}
		if !state.Finished && item.ID == state.ReviewCommentID {
			continue
		}
		if item.Scope == "review" && state.Finished {
			t.manual(path, "Previous review summary", prThreadBody(item.Comment))
			continue
		}
		item.Replies = slices.Clone(item.Replies)
		item.ReviewRound = 1
		for i := range item.Replies {
			item.Replies[i].ReviewRound = 1
		}
		carried := item.Scope == "review"
		if item.Path != nil {
			updated := pr.Patch.File(path)
			if item.Scope == "file" {
				carried = updated != nil && item.CommitSHA == ""
			} else {
				carried = t.remapLine(&item.Comment, path, before.File(path), updated, next.Version.HeadRefOID)
			}
		}
		if carried {
			t.report.WriteString("Carried draft\n\n")
			if item.Scope == "file" {
				writeDraftText(&t.report, path)
			}
			writeDraftText(&t.report, prThreadBody(item.Comment))
			t.drafts = append(t.drafts, item)
		} else {
			t.manual(path, "No verified position in the updated diff", prThreadBody(item.Comment))
		}
	}
	if t.summary != "" {
		t.report.WriteString("Carried overall draft\n\n")
		writeDraftText(&t.report, t.summary)
	}
	fmt.Fprintf(&t.report, "Carried %d draft threads.\n", len(t.drafts))
	return t, nil
}

func (t *prTransfer) remapLine(c *review.Comment, path string, oldFile, newFile *git.PatchFile, head string) bool {
	oldLines := prAddressableLines(oldFile, c.Side)
	newLines := prAddressableLines(newFile, c.Side)
	anchor := prSpan(oldLines, c.StartLine, c.EndAt())
	text := strings.Join(anchor, "\n")
	side := "RIGHT"
	if c.Side == "old" {
		side = "LEFT"
	}
	fmt.Fprintf(&t.report, "## %s line %d\n\n", side, c.StartLine)
	writeDraftText(&t.report, path)
	t.report.WriteString("Previous selection\n\n")
	if len(anchor) > 0 {
		writeDraftText(&t.report, text)
	} else {
		writeDraftText(&t.report, c.Anchor)
	}

	pos := uniquePRSpan(newLines, anchor)
	pinnedElsewhere := c.CommitSHA != "" || c.HeadSHA != "" && c.HeadSHA != t.source.CJ.GitHub.Version.HeadRefOID
	if c.Drifted || pinnedElsewhere || pos == 0 || uniquePRSpan(oldLines, anchor) != c.StartLine || c.Anchor != "" && c.Anchor != text {
		if nearby, ok := newLines[c.StartLine]; ok {
			t.report.WriteString("Updated text at the old line number\n\n")
			writeDraftText(&t.report, nearby)
		}
		return false
	}
	c.StartLine, c.EndLine = pos, pos+len(anchor)-1
	c.AnchorStartLine, c.Anchor, c.HeadSHA = pos, text, head
	fmt.Fprintf(&t.report, "Same text in the updated diff at %s %d-%d.\n\n", side, c.StartLine, c.EndLine)
	return true
}

func (t *prTransfer) manual(path, label, body string) {
	fmt.Fprintf(&t.report, "Manual review: %s\n\n", label)
	if path != "" {
		writeDraftText(&t.report, path)
	}
	writeDraftText(&t.report, body)
}

func writeDraftText(b *strings.Builder, value string) {
	for line := range strings.SplitSeq(value, "\n") {
		fmt.Fprintf(b, "    %s\n", line)
	}
	b.WriteByte('\n')
}

func prAddressableLines(file *git.PatchFile, side string) map[int]string {
	if file == nil || file.Diff == nil {
		return nil
	}
	result := make(map[int]string)
	if side == "old" {
		for _, deleted := range file.Diff.DeletedAfter {
			for _, line := range deleted {
				result[line.OldLineNum] = line.Content
			}
		}
		return result
	}
	n := 0
	for line := range strings.SplitSeq(file.Content, "\n") {
		n++
		if (file.Known == nil || file.Known[n]) && (file.Diff.ChangedLines[n] || file.Diff.CommonLines[n] != 0) {
			result[n] = line
		}
	}
	return result
}

func prSpan(lines map[int]string, start, end int) []string {
	if start < 1 || end < start || end-start >= len(lines) {
		return nil
	}
	var result []string
	for i := 0; i <= end-start; i++ {
		text, ok := lines[start+i]
		if !ok {
			return nil
		}
		result = append(result, text)
	}
	return result
}

func uniquePRSpan(lines map[int]string, span []string) int {
	if len(span) == 0 || strings.TrimSpace(strings.Join(span, "\n")) == "" {
		return 0
	}
	match := 0
	for n, text := range lines {
		if text != span[0] {
			continue
		}
		if slices.Equal(prSpan(lines, n, n+len(span)-1), span) {
			if match != 0 {
				return 0
			}
			match = n
		}
	}
	return match
}
