package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestRefreshPRTransfersOnlyVerifiedDrafts(t *testing.T) {
	parse := func(raw string) *git.Patch {
		t.Helper()
		p, err := git.ParseRemotePatch(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	before := parse(prTestDiff)
	after := parse(strings.Replace(prTestDiff, "@@ -1,2 +1,2 @@", "@@ -8,2 +9,2 @@", 1))
	source := &review.Session{Key: "previous", CJ: review.NewCritJSON()}
	version := github.Version{ID: "pr", Viewer: "reviewer", HeadRefOID: "head", BaseRefOID: "base", BaseRefName: "main", State: "OPEN"}
	source.CJ.GitHub = &github.Snapshot{Version: version, SentComments: map[string]bool{"sent": true}}
	source.CJ.RoundState = review.RoundState{Verdict: review.VerdictApprove, ReviewCommentDraft: "overall"}
	source.SetFileComments("note.txt", "", []review.Comment{
		{ID: "right", StartLine: 1, EndLine: 2, Body: "right side", Anchor: "updated\ncontext"},
		{ID: "left", StartLine: 1, Side: "old", Body: "old side", Anchor: "original"},
		{ID: "file", Scope: "file", Body: "per file"},
		{ID: "mismatch", StartLine: 2, Anchor: "different text", Body: "check manually"},
		{ID: "private", StartLine: 1, AIOnly: true, Body: "private words"},
		{ID: "sent", StartLine: 1, Body: "already published"},
		{ID: "remote", GitHubID: 123, Replies: []review.Reply{{ID: "reply", Body: "manual reply"}}},
	})
	pr := github.PullRequest{Snapshot: github.Snapshot{Version: version}, Patch: after}
	pr.Snapshot.Version.BaseRefName = "next"
	tr, err := comparePRDrafts(source, before, pr)
	if err != nil {
		t.Fatal(err)
	}
	target := &review.Session{CJ: review.NewCritJSON()}
	target.CJ.GitHub = &pr.Snapshot
	tr.apply(target)
	draft, err := buildPRDraft(target, after, prSubmitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Review == nil || draft.Review.Event != "COMMENT" || draft.Review.Body != "overall" || len(draft.Review.Comments) != 2 || len(draft.Posts) != 1 {
		t.Fatalf("outgoing draft: %+v", draft)
	}
	for _, c := range draft.Review.Comments {
		if !(c.Side == "RIGHT" && c.StartLine == 9 && c.Line == 10 || c.Side == "LEFT" && c.Line == 8) {
			t.Fatalf("wrong position: %+v", c)
		}
	}
	report := tr.document().Content
	if !strings.Contains(report, "manual reply") || !strings.Contains(report, "check manually") || strings.Contains(report, "private words") || strings.Contains(report, "already published") || source.FileComments("note.txt")[0].StartLine != 1 {
		t.Fatalf("unexpected report: %s", report)
	}
	for _, mutate := range []func(*github.Version){
		func(v *github.Version) { *v = version }, func(v *github.Version) { v.Viewer = "other" }, func(v *github.Version) { v.State = "CLOSED" }, func(v *github.Version) { v.ID = "another" },
	} {
		bad := pr
		mutate(&bad.Snapshot.Version)
		if _, err := comparePRDrafts(source, before, bad); err == nil {
			t.Fatalf("accepted invalid refresh: %+v", bad.Snapshot.Version)
		}
	}
}

func TestPRDraftAnchorUsesPinnedDiff(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("note.txt", []byte("different checkout\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &review.Session{Dir: t.TempDir(), CJ: review.NewCritJSON()}
	s.CJ.GitHub = &github.Snapshot{}
	patch, err := git.ParseRemotePatch(strings.NewReader(prTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDiff(patch); err != nil {
		t.Fatal(err)
	}
	s.AppendLineComment("note.txt", 1, 1, "draft", "reviewer", "")
	if got := s.FileComments("note.txt")[0].Anchor; got != "updated" {
		t.Fatalf("anchor = %q", got)
	}
}

func TestPRSpanRequiresUniqueContiguousKnownLines(t *testing.T) {
	lines := map[int]string{2: "a", 3: "b", 4: "a", 6: "b", 7: " "}
	if uniquePRSpan(lines, []string{"a"}) != 0 || uniquePRSpan(lines, []string{"a", "b"}) != 2 || uniquePRSpan(lines, []string{"a", "", "b"}) != 0 || uniquePRSpan(lines, []string{" "}) != 0 {
		t.Fatal("accepted an ambiguous, missing or blank anchor")
	}
}
