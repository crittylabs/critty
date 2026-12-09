package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestPendingPRReviewRoundTrip(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, err := review.NewSession("", review.SessionEntry{CWD: t.TempDir(), Mode: "diff"})
	if err != nil {
		t.Fatal(err)
	}
	patch, err := git.ParseRemotePatch(strings.NewReader(prTestDiff))
	if err != nil {
		t.Fatal(err)
	}
	version := github.Version{ID: "PR", Viewer: "viewer", State: "OPEN", HeadRefOID: "head", BaseRefOID: "base", BaseRefName: "main"}
	s.CJ.GitHub = &github.Snapshot{Version: version, Ref: github.Ref{Owner: "example", Repo: "project", Number: 1}, Viewed: map[string]bool{"note.txt": false}}
	s.CJ.RoundState.ReviewCommentDraft = "Summary"
	s.SetFileComments("note.txt", "", []review.Comment{
		{ID: "line", StartLine: 1, EndLine: 2, Body: "Line"},
		{ID: "file", Scope: "file", Body: "File"},
		{ID: "root", GitHubID: 1, GitHubThreadID: "thread1", Body: "Published", Replies: []review.Reply{{ID: "reply", Body: "Reply"}}},
		{ID: "private", AIOnly: true, Body: "Private question"},
	})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	var published []github.Review
	var pending github.PendingReview
	var nodes []map[string]any
	var actions []string
	lostReply := false
	client := github.Client{Run: func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		if args[3] != "graphql" {
			if strings.HasSuffix(args[3], "/reviews?per_page=100") {
				return json.Marshal([][]github.Review{published})
			}
			if !strings.HasSuffix(args[3], "/comments?per_page=100") || input != nil {
				t.Fatalf("unexpected REST request %v", args)
			}
			return []byte(`[[{"id":1,"node_id":"n1","body":"Published","path":"note.txt","line":1}]]`), nil
		}
		if input == nil {
			if strings.Contains(args[5], "node(id:") {
				if !slices.Contains(args, "--paginate") {
					t.Fatal("pending comments not paginated")
				}
				return json.Marshal([]any{map[string]any{"data": map[string]any{"node": map[string]any{"id": pending.ID, "state": "PENDING", "comments": map[string]any{"totalCount": len(nodes), "nodes": nodes}}}}})
			}
			var pendingList []github.PendingReview
			if pending.ID != "" {
				pendingList = append(pendingList, pending)
			}
			threads := []any{}
			addThread := func(id string, subject string) {
				threads = append(threads, map[string]any{"id": "thread" + strings.TrimPrefix(id, "n"), "subjectType": subject, "diffSide": "RIGHT", "comments": map[string]any{"nodes": []any{map[string]string{"id": id}}}})
			}
			addThread("n1", "LINE")
			for _, n := range nodes {
				if n["replyTo"] == nil {
					addThread(n["id"].(string), n["subject"].(string))
				}
			}
			pr := struct {
				github.Version
				PendingReviews, ReviewThreads any
			}{version, map[string]any{"nodes": pendingList}, map[string]any{"nodes": threads, "totalCount": len(threads)}}
			response := map[string]any{"data": map[string]any{"viewer": map[string]string{"login": "viewer"}, "repository": map[string]any{"pullRequest": pr}}}
			if slices.Contains(args, "--paginate") {
				return json.Marshal([]any{response})
			}
			return json.Marshal(response)
		}
		var request struct {
			Query     string
			Variables struct{ Input map[string]any }
		}
		if err := json.Unmarshal(input, &request); err != nil {
			t.Fatal(err)
		}
		fields := request.Variables.Input
		if bytes.Contains(input, []byte("Private question")) {
			t.Fatal("sent private comment")
		}
		action := ""
		field := "pullRequestReview"
		id := "rev"
		for _, op := range []string{"addPullRequestReview", "addPullRequestReviewThread", "addPullRequestReviewThreadReply", "updatePullRequestReview", "updatePullRequestReviewComment", "submitPullRequestReview"} {
			if strings.Contains(request.Query, op+"(input:") {
				action = op
				break
			}
		}
		actions = append(actions, action)
		if action != "addPullRequestReview" && action != "updatePullRequestReviewComment" && fields["pullRequestReviewId"] != pending.ID {
			t.Fatalf("wrong review target %v", fields)
		}
		switch action {
		case "addPullRequestReview":
			if pending.ID != "" || fields["event"] != nil || fields["commitOID"] != "head" {
				t.Fatalf("unexpected create %v", fields)
			}
			pending = github.PendingReview{ID: id, Author: github.User{Login: "viewer"}}
		case "addPullRequestReviewThread", "addPullRequestReviewThreadReply":
			db := len(nodes) + 2
			id = fmt.Sprintf("n%d", db)
			n := map[string]any{"id": id, "fullDatabaseId": fmt.Sprint(db), "author": map[string]string{"login": "viewer"}, "body": fields["body"], "path": "note.txt", "line": fields["line"], "startLine": fields["startLine"], "subject": "LINE"}
			field = "thread"
			if fields["subjectType"] == "FILE" {
				n["subject"] = "FILE"
			} else if action == "addPullRequestReviewThreadReply" {
				if fields["pullRequestReviewThreadId"] != "thread1" {
					t.Fatalf("wrong thread %v", fields)
				}
				field = "comment"
				n["replyTo"] = map[string]string{"fullDatabaseId": "1"}
			} else if fields["line"] != 2.0 || fields["startLine"] != 1.0 || fields["side"] != "RIGHT" {
				t.Fatalf("wrong range %v", fields)
			}
			nodes = append(nodes, n)
			if !lostReply && action == "addPullRequestReviewThreadReply" {
				lostReply = true
				return nil, errors.New("lost response")
			}
		case "updatePullRequestReviewComment":
			field = "pullRequestReviewComment"
			id = fields["pullRequestReviewCommentId"].(string)
			i := slices.IndexFunc(nodes, func(n map[string]any) bool { return n["id"] == id })
			if i < 0 || pending.ID == "" {
				t.Fatalf("unexpected edit to %s", id)
			}
			nodes[i]["body"] = fields["body"]
		case "updatePullRequestReview":
			pending.Body = fields["body"].(string)
		case "submitPullRequestReview":
			if fields["event"] != "COMMENT" || stripPRMarker(fields["body"].(string)) != "Summary" {
				t.Fatalf("wrong final review %v", fields)
			}
			published = append(published, github.Review{NodeID: pending.ID, User: pending.Author, Body: fields["body"].(string)})
			pending = github.PendingReview{}
			return nil, errors.New("lost submission response")
		default:
			t.Fatalf("unexpected mutation %s", request.Query)
		}
		return json.Marshal(map[string]any{"data": map[string]any{action: map[string]any{field: map[string]string{"id": id}}}})
	}}
	var out bytes.Buffer
	save := func() error {
		return submitPRSession(t.Context(), client, s, patch, prSubmitOptions{Event: "draft"}, &out)
	}
	if err := save(); err == nil || !strings.Contains(err.Error(), "lost response") {
		t.Fatalf("first save: %v", err)
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if s.CJ.RoundState.Finished || len(nodes) != 3 || pending.ID == "" {
		t.Fatalf("did not leave a single pending review: %v", actions)
	}
	for range 2 {
		if _, err := refreshPRComments(t.Context(), client, s, patch); err != nil {
			t.Fatal(err)
		}
	}
	cs := s.FileComments("note.txt")
	if len(cs) != 4 || cs[0].GitHubID == 0 || !cs[0].GitHubPending || !cs[1].GitHubPending || cs[1].Scope != "file" || len(cs[2].Replies) != 1 || !cs[2].Replies[0].GitHubPending || cs[2].Replies[0].GitHubID == 0 {
		t.Fatalf("unexpected imported comments: %+v", cs)
	}
	writes := len(actions)
	if err := save(); err != nil || len(actions) != writes {
		t.Fatalf("save again: %v, %v", err, actions)
	}
	edit := func(id, body string) {
		t.Helper()
		if err := s.Update(func(current *review.Session) error {
			_, err := current.WritePRDraft(id, body, "Agent", true)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	edit("line", "Edited line")
	edit("reply", "Edited reply")
	original := nodes[0]["body"].(string)
	nodes[0]["body"] = "Edited in browser"
	if err := save(); err == nil || !strings.Contains(err.Error(), "both locally and on GitHub") || len(actions) != writes {
		t.Fatalf("did not preserve conflicting changes: %v", err)
	}
	nodes[0]["body"] = original
	if _, err := refreshPRComments(t.Context(), client, s, patch); err != nil {
		t.Fatal(err)
	}
	var preview bytes.Buffer
	if err := submitPRSession(t.Context(), client, s, patch, prSubmitOptions{Event: "draft", DryRun: true}, &preview); err != nil {
		t.Fatal(err)
	}
	var d prDraft
	if err := json.Unmarshal(preview.Bytes(), &d); err != nil || len(d.Edits) != 2 || d.Edits[0].Body != "Edited line" || d.Edits[1].Body != "Edited reply" {
		t.Fatalf("unexpected edit preview: %s, %v", preview.String(), err)
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(actions[writes:], []string{"updatePullRequestReviewComment", "updatePullRequestReviewComment"}) || len(nodes) != 3 || stripPRMarker(nodes[0]["body"].(string)) != "Edited line" || prBodyMarker(nodes[0]["body"].(string)) != prBodyMarker(original) || len(pendingEdits(s)) != 0 {
		t.Fatalf("did not edit the existing comments: %v", actions)
	}
	writes = len(actions)
	edit("reply", "Final reply")
	submit := func() error {
		return submitPRSession(t.Context(), client, s, patch, prSubmitOptions{Event: "comment"}, &out)
	}
	if err := submit(); err == nil || !strings.Contains(err.Error(), "lost submission response") {
		t.Fatalf("first submit: %v", err)
	}
	if err := submit(); err != nil {
		t.Fatal(err)
	}
	if !s.CJ.RoundState.Finished || !slices.Equal(actions[writes:], []string{"updatePullRequestReviewComment", "submitPullRequestReview"}) {
		t.Fatalf("final submit: %v", actions)
	}
}

func TestPendingReviewBodyPreservesRemoteEdits(t *testing.T) {
	saved, err := pendingReviewBody("session", "From GitHub", "Local feedback", true)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(saved, "Local feedback", "Edited in GitHub", 1) + "\n\nAfter the draft"
	body, err := pendingReviewBody("session", edited, "Local feedback", false)
	if err != nil || body != "From GitHub\n\nEdited in GitHub\n\nAfter the draft" {
		t.Fatalf("merged body %q, %v", body, err)
	}
	if _, err := pendingReviewBody("session", edited, "Changed locally", false); err == nil {
		t.Fatal("overwrote competing edits")
	}
}
