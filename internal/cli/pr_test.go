package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/review"
)

const prTestDiff = "diff --git a/note.txt b/note.txt\n--- a/note.txt\n+++ b/note.txt\n@@ -1,2 +1,2 @@\n-original\n+updated\n context\n"

func TestPRSubmissionRetryAndVersionCheck(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	session, err := review.NewSession("", review.SessionEntry{CWD: dir, Mode: "diff"})
	if err != nil {
		t.Fatal(err)
	}
	patch, err := git.ParseRemotePatch(strings.NewReader(prTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	if err := session.SaveDiff(patch); err != nil {
		t.Fatal(err)
	}
	ref := github.Ref{Owner: "example", Repo: "project", Number: 42}
	version := github.Version{ID: "PR_ID", HeadRefOID: "head", BaseRefOID: "base", BaseRefName: "main", State: "OPEN", Viewer: "reviewer"}
	var metadata github.Overview
	if err := json.Unmarshal([]byte(`{
		"title":"Update [notes]: #1", "body":"## Motivation\n\n- Keep this list.",
		"headRefName":"topic", "isDraft":true, "additions":1, "deletions":1,
		"reviewRequests":{"totalCount":2,"nodes":[{"requestedReviewer":{"slug":"docs","organization":{"login":"example"}}}]},
		"latestReviews":{"totalCount":1,"nodes":[{"author":{"login":"editor"},"state":"COMMENTED"}]},
		"commits":{"totalCount":1,"nodes":[{"commit":{"oid":"head","statusCheckRollup":{
			"state":"PENDING","contexts":{
				"nodes":[{"name":"Build: test","status":"COMPLETED","conclusion":"SKIPPED","permalink":"https://github.com/example/project/runs/1","isRequired":true},{"context":"Deploy","state":"PENDING","targetUrl":"https://example.org/status"}],
				"checkRunCountsByState":[{"state":"QUEUED","count":0},{"state":"SKIPPED","count":1}],
				"statusContextCountsByState":[{"state":"PENDING","count":1}]
			}
		}}}]}
	}`), &metadata); err != nil {
		t.Fatal(err)
	}
	metadata.Files = 1
	pr := github.PullRequest{
		Snapshot: github.Snapshot{Ref: ref, Version: version, Viewed: map[string]bool{"note.txt": true}},
		Overview: metadata,
	}
	overview, err := newPROverview(pr)
	if err != nil {
		t.Fatal(err)
	}
	ci, err := newCIOverview(pr)
	if err != nil {
		t.Fatal(err)
	}
	story := review.AttachedDocument{ID: "a_story", Source: "story.md", Name: "story.md", Content: "Private walkthrough", Story: true}
	if err := session.ReplaceDocuments([]review.AttachedDocument{overview, ci, story}); err != nil {
		t.Fatal(err)
	}
	if err := session.Update(func(s *review.Session) error {
		s.CJ.GitHub = &github.Snapshot{Ref: ref, Version: version, Viewed: map[string]bool{"note.txt": true}}
		s.SetFileComments(story.Path(), "", []review.Comment{{ID: "c_story", StartLine: 1, Body: "Expand this step."}})
		s.SetFileComments(overview.Path(), "", []review.Comment{{ID: "c_overview", StartLine: 1, Body: "Clarify the motivation."}})
		s.SetFileComments(ci.Path(), "", []review.Comment{{ID: "c_ci", StartLine: 2, Body: "Confirm the skipped check."}})
		legacyOverview := review.AttachedDocument{ID: prOverviewID, Name: "PR overview.md"}
		s.SetFileComments(legacyOverview.Path(), "", []review.Comment{{ID: "c_legacy", StartLine: 1, Body: "Add an example."}})
		s.CJ.RoundState.Finished = true
		importPRComments(s, patch, []github.Comment{
			{ID: 2, InReplyTo: 1, Body: "Imported reply"},
			{ID: 1, Path: "note.txt", Side: "LEFT", OriginalLine: 1, DiffHunk: "-original", Body: "Imported thread"},
		}, nil)
		c := s.FileComments("note.txt")
		if len(c) != 1 || !c[0].Drifted || c[0].Side != "old" || len(c[0].Replies) != 1 {
			t.Fatalf("unexpected imported thread: %+v", c)
		}
		c[0].Replies = append(c[0].Replies, review.Reply{ID: "rp_new", Body: "New reply"})
		s.SetFileComments("note.txt", "", append(c,
			review.Comment{ID: "c_ask", AIOnly: true, ContextID: "c_new", Body: "Private question", Replies: []review.Reply{{ID: "ai_answer", Body: "Private answer"}}},
			review.Comment{ID: "c_new", StartLine: 1, EndLine: 2, Body: "New range"},
			review.Comment{ID: "c_old", Side: "old", StartLine: 1, Body: "Deleted line"},
			review.Comment{ID: "c_file", Scope: "file", Body: "File comment"},
		))
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	_, restored, err := loadReviewSession(session.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.documents) != 3 || restored.documents[0].Name != review.GitHubOverviewName || !reflect.DeepEqual(restored.documents[1], ci) {
		t.Fatalf("restored document order = %+v", restored.documents)
	}
	var ciHeader ciFrontmatter
	if err := yaml.Unmarshal([]byte(ci.Content), &ciHeader); err != nil {
		t.Fatal(err)
	}
	wantCI := ciFrontmatter{URL: ref.URL() + "/checks", HeadSHA: "head", State: "pending", Checks: []ciCheck{
		{Name: "Build: test", State: "skipped", Required: true, URL: "https://github.com/example/project/runs/1"},
		{Name: "Deploy", State: "pending", URL: "https://example.org/status"},
	}}
	if !reflect.DeepEqual(ciHeader, wantCI) {
		t.Fatalf("got CI overview %+v, want %+v", ciHeader, wantCI)
	}
	doc := restored.documents[0]
	frontmatter, body, found := strings.Cut(strings.TrimPrefix(doc.Content, "---\n"), "\n---\n")
	if !found || !strings.HasPrefix(doc.Content, "---\n") {
		t.Fatal("overview has no YAML frontmatter")
	}
	var header prFrontmatter
	if err := yaml.Unmarshal([]byte(frontmatter), &header); err != nil {
		t.Fatal(err)
	}
	if doc.Name != "PR_OVERVIEW.md" || strings.Contains(frontmatter, "review_decision:") ||
		!strings.Contains(frontmatter, "changes: {files: 1, additions: 1, deletions: 1, commits: 1}") ||
		!strings.Contains(frontmatter, "checks: {state: pending, pending: 1, skipped: 1}") {
		t.Fatalf("unexpected overview name or format: %s\n%s", doc.Name, frontmatter)
	}
	var counts map[string]any
	if header.Checks.IsZero() {
		t.Fatal("overview is missing checks")
	}
	if err := header.Checks.Decode(&counts); err != nil {
		t.Fatal(err)
	}
	if want := (map[string]any{"state": "pending", "pending": 1, "skipped": 1}); !reflect.DeepEqual(counts, want) {
		t.Fatalf("got checks %+v, want %+v", counts, want)
	}
	header.Checks = yaml.Node{}
	wantHeader := prFrontmatter{
		URL: ref.URL(), Title: "Update [notes]: #1", Number: 42, State: "draft", Base: "main", Head: "topic", HeadSHA: "head",
		Changes:            prChanges{Files: 1, Additions: 1, Deletions: 1, Commits: 1},
		RequestedReviewers: []string{"@example/docs"}, MoreRequested: 1, LatestReviews: map[string]string{"@editor": "commented"},
	}
	if !reflect.DeepEqual(header, wantHeader) {
		t.Fatalf("got frontmatter %+v, want %+v", header, wantHeader)
	}
	if want := "\n# Update [notes]: #1\n\n## Motivation\n\n- Keep this list.\n"; body != want {
		t.Fatalf("got Markdown body %q, want %q", body, want)
	}

	var writes []string
	var reviews []github.Review
	comments := []github.Comment{
		{ID: 1, User: github.User{Login: "other"}, Body: "Imported thread"},
		{ID: 2, InReplyTo: 1, User: github.User{Login: "other"}, Body: "Imported reply"},
	}
	jsonResponse := func(value any) ([]byte, error) { return json.Marshal(value) }
	client := github.Client{Run: func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		if input == nil {
			switch args[3] {
			case "graphql":
				return jsonResponse(map[string]any{"data": map[string]any{
					"viewer":     map[string]string{"login": version.Viewer},
					"repository": map[string]any{"pullRequest": version},
				}})
			case "repos/example/project/pulls/42/reviews?per_page=100":
				return jsonResponse([][]github.Review{reviews})
			case "repos/example/project/pulls/42/comments?per_page=100":
				return jsonResponse([][]github.Comment{comments})
			}
		}
		switch args[3] {
		case "repos/example/project/pulls/42/reviews":
			writes = append(writes, "review")
			var batch github.ReviewDraft
			if err := json.Unmarshal(input, &batch); err != nil {
				t.Fatal(err)
			}
			for i := range batch.Comments {
				if !strings.HasPrefix(prBodyMarker(batch.Comments[i].Body), prReceiptPrefix(session.Key, "inline", []string{"c_new", "c_old"}[i])) {
					t.Fatalf("inline comment has no local identity marker: %+v", batch.Comments[i])
				}
				batch.Comments[i].Body = stripPRMarker(batch.Comments[i].Body)
			}
			if batch.CommitID != "head" || batch.Event != "COMMENT" || stripPRMarker(batch.Body) != "" ||
				!slices.Equal(batch.Comments, []github.Inline{
					{Path: "note.txt", Line: 2, Side: "RIGHT", StartLine: 1, StartSide: "RIGHT", Body: "New range"},
					{Path: "note.txt", Line: 1, Side: "LEFT", Body: "Deleted line"},
				}) {
				t.Fatalf("unexpected review: %+v", batch)
			}
			reviews = append(reviews, github.Review{Body: batch.Body, User: github.User{Login: version.Viewer}})
			return nil, errors.New("connection lost after GitHub received review")
		case "repos/example/project/pulls/42/comments/1/replies", "repos/example/project/pulls/42/comments":
			writes = append(writes, args[3])
			var post map[string]string
			if err := json.Unmarshal(input, &post); err != nil {
				t.Fatal(err)
			}
			comments = append(comments, github.Comment{Body: post["body"], User: github.User{Login: version.Viewer}})
			return []byte("{}"), nil
		case "graphql":
			writes = append(writes, "viewed")
			if !bytes.Contains(input, []byte("unmarkFileAsViewed")) || !bytes.Contains(input, []byte("note.txt")) {
				t.Fatalf("unexpected Viewed mutation: %s", input)
			}
			return []byte(`{"data":{"unmarkFileAsViewed":{"pullRequest":{"id":"PR_ID"}}}}`), nil
		default:
			return nil, fmt.Errorf("unexpected gh command: %q", args)
		}
	}}
	run := func(extra ...string) (string, error) {
		cmd := newPRCommand(client)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"submit", session.Key, "--event", "comment", "--viewed"}, extra...))
		err := cmd.Execute()
		return out.String(), err
	}
	if out, err := run("--dry-run"); err != nil || !strings.Contains(out, `"note.txt": false`) || len(writes) != 0 {
		t.Fatalf("dry-run: %s, %v, writes %v", out, err, writes)
	}
	readSent := func() map[string]bool {
		t.Helper()
		saved, _, err := loadReviewSession(session.Key)
		if err != nil {
			t.Fatal(err)
		}
		return saved.CJ.GitHub.SentComments
	}
	if len(readSent()) != 0 {
		t.Fatal("dry-run marked comments as sent")
	}

	for _, dimension := range []string{"head", "base", "base branch", "account"} {
		t.Run(dimension, func(t *testing.T) {
			original := version
			defer func() { version = original }()
			switch dimension {
			case "head":
				version.HeadRefOID = "updated"
			case "base":
				version.BaseRefOID = "updated"
			case "base branch":
				version.BaseRefName = "release"
			case "account":
				version.Viewer = "other"
			}
			if _, err := run(); err == nil || len(writes) != 0 {
				t.Fatalf("stale submission attempted writes %v, err %v", writes, err)
			}
		})
	}
	if err := publishFinishedPR(t.Context(), client, session, patch, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Fatalf("first attempt: %v", err)
	}
	out, err := run()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"GitHub review was already posted (COMMENT, 2 inline comments).",
		"Posted reply to GitHub comment 1.",
		"Posted GitHub file comment on \"note.txt\".",
		"Marked \"note.txt\" as unviewed on GitHub.",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("publication output lacks %q: %s", line, out)
		}
	}
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	sent := readSent()
	for _, id := range []string{"c_story", "c_overview", "c_ci", "c_legacy", "c_ask", "ai_answer"} {
		if sent[id] {
			t.Fatalf("private comment %s marked sent", id)
		}
	}
	for _, id := range []string{"c_new", "c_old", "c_file", "rp_new"} {
		if !sent[id] {
			t.Errorf("successful submission did not mark %s as sent", id)
		}
	}

	want := []string{"review", "repos/example/project/pulls/42/comments/1/replies", "repos/example/project/pulls/42/comments", "viewed"}
	if !slices.Equal(writes, want) {
		t.Fatalf("writes %v, want %v", writes, want)
	}
}

func TestPRThreadResolutionSync(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	session, err := review.NewSession("", review.SessionEntry{CWD: dir, Mode: "diff"})
	if err != nil {
		t.Fatal(err)
	}
	patch, err := git.ParseRemotePatch(strings.NewReader(prTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	if err := session.SaveDiff(patch); err != nil {
		t.Fatal(err)
	}
	ref := github.Ref{Owner: "example", Repo: "project", Number: 42}
	version := github.Version{ID: "PR_ID", HeadRefOID: "head", BaseRefOID: "base", BaseRefName: "main", State: "OPEN", Viewer: "reviewer"}
	resolved := map[string]bool{"T1": true, "T2": false}
	comments := []github.Comment{
		{ID: 1, NodeID: "N1", Path: "note.txt", Line: 1, Body: "Thread one"},
		{ID: 3, NodeID: "N2", Path: "note.txt", SubjectType: "file", Body: "Thread two"},
	}
	var writes []string
	client := github.Client{Run: func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		if input == nil && args[3] != "graphql" {
			return json.Marshal([][]github.Comment{comments})
		}
		if input == nil {
			pr := struct {
				github.Version
				ReviewThreads any `json:"reviewThreads,omitempty"`
			}{Version: version}
			paginated := slices.Contains(args, "--paginate")
			if paginated {
				nodes := []any{}
				for _, thread := range []struct{ id, node string }{{"T1", "N1"}, {"T2", "N2"}} {
					nodes = append(nodes, map[string]any{
						"id": thread.id, "isResolved": resolved[thread.id],
						"comments": map[string]any{"nodes": []map[string]string{{"id": thread.node}}},
					})
				}
				pr.ReviewThreads = map[string]any{"totalCount": len(nodes), "nodes": nodes}
			}
			result := map[string]any{"data": map[string]any{"viewer": map[string]string{"login": version.Viewer},
				"repository": map[string]any{"pullRequest": pr}}}
			if paginated {
				return json.Marshal([]any{result})
			}
			return json.Marshal(result)
		}
		var req struct {
			Query     string
			Variables struct{ Input struct{ ThreadID string } }
		}
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, err
		}
		id := req.Variables.Input.ThreadID
		action := "resolveReviewThread"
		if strings.Contains(req.Query, "unresolveReviewThread") {
			action = "unresolveReviewThread"
		}
		writes = append(writes, id+":"+action)
		resolved[id] = action == "resolveReviewThread"
		return json.Marshal(map[string]any{"data": map[string]any{action: map[string]any{
			"thread": map[string]any{"id": id, "isResolved": resolved[id]},
		}}})
	}}
	if err := session.Update(func(s *review.Session) error {
		s.CJ.GitHub = &github.Snapshot{Ref: ref, Version: version}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	refresh := func(want prImportSummary) {
		t.Helper()
		got, err := refreshPRComments(t.Context(), client, session, patch)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("import summary = %+v, want %+v, err %v", got, want, err)
		}
	}
	refresh(prImportSummary{threads: []int64{1, 3}, resolved: []int64{1}})
	if initial := session.FileComments("note.txt"); len(initial) != 2 || !initial[0].Resolved || initial[1].Resolved {
		t.Fatalf("initial resolution = %+v", initial)
	}
	if err := session.Update(func(s *review.Session) error {
		threads := s.FileComments("note.txt")
		threads[0].Resolved, threads[1].Resolved = false, true
		threads[0].Replies = []review.Reply{{ID: "rp_local", Body: "Draft reply"}}
		s.SetFileComments("note.txt", "", threads)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	comments = append(comments, github.Comment{ID: 2, InReplyTo: 1, Body: "New GitHub reply"})
	refresh(prImportSummary{replies: []int64{2}})
	refresh(prImportSummary{})
	threads := session.FileComments("note.txt")
	if len(threads) != 2 || threads[0].Resolved || !threads[1].Resolved ||
		len(threads[0].Replies) != 2 || threads[0].Replies[0].Body != "New GitHub reply" || threads[0].Replies[1].ID != "rp_local" {
		t.Fatalf("refreshed threads = %+v", threads)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := newPRCommand(client)
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"submit", session.Key}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	preview := run("--viewed", "--dry-run")
	if !strings.Contains(preview, `"T1": false`) || !strings.Contains(preview, `"T2": true`) || len(writes) > 0 {
		t.Fatalf("preview = %s, writes = %v", preview, writes)
	}
	if out := run("--viewed"); !strings.Contains(out, "Unresolved GitHub thread T1.") || !strings.Contains(out, "Resolved GitHub thread T2.") {
		t.Fatalf("resolution output = %s", out)
	}
	run("--viewed")
	if want := []string{"T1:unresolveReviewThread", "T2:resolveReviewThread"}; !slices.Equal(writes, want) {
		t.Fatalf("writes = %v, want %v", writes, want)
	}
	// Save a manually resolved thread and finish the PR review.
	saved, _, err := loadReviewSession(session.Key)
	if err != nil {
		t.Fatal(err)
	}
	if err := saved.Update(func(current *review.Session) error {
		threads := current.FileComments("note.txt")
		threads[0].Replies = threads[0].Replies[:1]
		threads[0].Resolved = true
		current.SetFileComments("note.txt", "", threads)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := saved.Submit(review.VerdictApprove, "", version.Viewer, nil); err != nil {
		t.Fatal(err)
	}
	if preview := run("--event", "comment", "--dry-run"); !strings.Contains(preview, `"T1": true`) {
		t.Fatalf("preview did not include the saved resolution: %s", preview)
	}
	run("--event", "comment")
	if want := []string{"T1:unresolveReviewThread", "T2:resolveReviewThread", "T1:resolveReviewThread"}; !slices.Equal(writes, want) {
		t.Fatalf("writes = %v, want %v", writes, want)
	}
}

func TestPRImportPreservesDistinctGitHubIDs(t *testing.T) {
	s := &review.Session{Key: "session", CJ: review.NewCritJSON()}
	s.CJ.GitHub = &github.Snapshot{Version: github.Version{Viewer: "reviewer"}}
	patch, err := git.ParseRemotePatch(strings.NewReader(prTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	s.SetFileComments("note.txt", "", []review.Comment{
		{ID: "c_local", StartLine: 1, Body: "Same text"},
	})
	viewer := github.User{Login: "reviewer"}
	marker := func(kind, id string) string { return prReceiptPrefix(s.Key, kind, id) + "digest -->" }
	remote := []github.Comment{
		{ID: 1, Path: "note.txt", Line: 1, User: viewer, Body: "Same text"},
		{ID: 2, Path: "note.txt", Line: 1, User: viewer, Body: withPRMarker("Same text", marker("inline", "c_local"))},
	}
	importPRComments(s, patch, remote, nil)
	comments := s.FileComments("note.txt")
	if len(comments) != 2 || comments[0].ID != "c_local" || comments[0].GitHubID != 2 || comments[1].GitHubID != 1 {
		t.Fatalf("distinct threads did not retain their GitHub IDs: %+v", comments)
	}
	comments[0].Replies = []review.Reply{{ID: "rp_local", Body: "Same reply"}}
	s.SetFileComments("note.txt", "", comments)
	remote[1].Body = "Edited on GitHub"
	remote = append(remote,
		github.Comment{ID: 3, InReplyTo: 2, User: viewer, Body: "Same reply"},
		github.Comment{ID: 4, InReplyTo: 2, User: viewer, Body: withPRMarker("Same reply", marker("comment", "rp_local"))},
	)
	importPRComments(s, patch, remote, nil)
	importPRComments(s, patch, remote, nil)
	comments = s.FileComments("note.txt")
	if len(comments) != 2 || comments[0].Body != "Edited on GitHub" {
		t.Fatalf("second import did not update the identified thread: %+v", comments)
	}
	replies := comments[0].Replies
	if len(replies) != 2 || replies[0].GitHubID != 3 || replies[1].ID != "rp_local" || replies[1].GitHubID != 4 {
		t.Fatalf("distinct replies did not retain their GitHub IDs: %+v", replies)
	}
}

func TestPRSubmitUsesSavedVerdict(t *testing.T) {
	for verdict, event := range map[review.Verdict]string{
		review.VerdictComment: "COMMENT", review.VerdictApprove: "APPROVE", review.VerdictReject: "REQUEST_CHANGES",
	} {
		t.Run(string(verdict), func(t *testing.T) {
			s := &review.Session{CJ: review.NewCritJSON()}
			s.CJ.GitHub = &github.Snapshot{}
			s.SetSubmission(verdict, "Review feedback", "reviewer")
			s.CJ.RoundState.Finished = true
			draft, err := buildPRDraft(s, nil, prSubmitOptions{})
			if err != nil || draft.Review == nil || draft.Review.Event != event || draft.Review.Body != "Review feedback" {
				t.Fatalf("saved verdict: draft %+v, err %v", draft.Review, err)
			}
			draft, err = buildPRDraft(s, nil, prSubmitOptions{Viewed: true})
			if err != nil || draft.Review != nil {
				t.Fatalf("Viewed sync should not publish a review: draft %+v, err %v", draft.Review, err)
			}
			draft, err = buildPRDraft(s, nil, prSubmitOptions{Event: "comment"})
			if err != nil || draft.Review == nil || draft.Review.Event != "COMMENT" {
				t.Fatalf("explicit verdict override: draft %+v, err %v", draft.Review, err)
			}
		})
	}
}

func TestPRSubmitSavedDraftWithoutFlags(t *testing.T) {
	s := &review.Session{CJ: review.NewCritJSON()}
	s.CJ.GitHub = &github.Snapshot{
		Version: github.Version{HeadRefOID: "head"},
		Viewed:  map[string]bool{"note.txt": false},
	}
	s.CJ.RoundState.Verdict = review.VerdictApprove
	s.CJ.RoundState.ReviewCommentDraft = "Saved review."
	s.CJ.RoundState.Viewed = map[string]string{"note.txt": s.CJ.GitHub.ViewedRevision()}
	draft, err := buildPRDraft(s, nil, prSubmitOptions{ownPR: true})
	if err != nil || draft.Review == nil || draft.Review.Event != "COMMENT" ||
		draft.Review.Body != "Saved review." || !draft.Viewed["note.txt"] || s.CJ.RoundState.Finished {
		t.Fatalf("saved PR draft = %+v, err %v", draft, err)
	}
}

func TestPRReviewShorthand(t *testing.T) {
	for _, target := range [][]string{nil, {"42"}, {"https://github.com/example/project/pull/42"}} {
		stop := errors.New("stop before loading the PR")
		run := func(args []string) [][]string {
			t.Helper()
			var calls [][]string
			client := github.Client{Run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
				calls = append(calls, args)
				if args[0] == "pr" {
					return []byte(`{"url":"https://github.com/example/project/pull/42"}`), nil
				}
				return nil, stop
			}}
			cmd := newPRCommand(client)
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			cmd.SetArgs(args)
			if err := cmd.Execute(); !errors.Is(err, stop) {
				t.Fatalf("%v: %v", args, err)
			}
			return calls
		}
		shorthand := run(append([]string{}, target...))
		explicit := run(append([]string{"review"}, target...))
		if !reflect.DeepEqual(shorthand, explicit) {
			t.Fatalf("%v: shorthand %v, explicit %v", target, shorthand, explicit)
		}
	}
}

func TestPRImportSummaryReportsBoundedIDs(t *testing.T) {
	summary := prImportSummary{threads: []int64{1, 2, 3, 4, 5}, replies: []int64{6}, reopened: []int64{2}}
	const want = "GitHub comments imported: 5 new threads (#1, #2, #3, #4, …), 1 new reply (#6), 0 resolved, 1 reopened (#2)."
	if got := summary.String(); got != want {
		t.Fatalf("import summary = %q, want %q", got, want)
	}
}

func TestPRMarkdownTitle(t *testing.T) {
	for _, tt := range []struct{ title, description, want string }{
		{"feat(core): update api_v2 (#42) [ABC-1]", "", "feat(core): update api_v2 (#42) [ABC-1]"},
		{"See [docs]", "[docs]: https://example.org", "See \\[docs]"},
		{"End ##", "", "End \\##"},
		{"Save ~$10 (ABC-1)", "", "Save ~$10 (ABC-1)"},
		{`Keep \* literally`, "", `Keep \\\* literally`},
	} {
		if got := prMarkdownText(tt.title, tt.description); got != tt.want {
			t.Errorf("heading for %q: got %q, want %q", tt.title, got, tt.want)
		}
	}
}
