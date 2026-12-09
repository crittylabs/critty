package github

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestLoadPRSnapshot(t *testing.T) {
	const filePage = `{"data":{"viewer":{"login":"reviewer"},"repository":{"pullRequest":{
		"title":"Add a file","body":"## Summary\n\nAdds a file.","author":{"login":"contributor"},"headRefName":"topic","isDraft":true,"additions":1,"deletions":0,
		"id":"PR_ID","headRefOid":"head","baseRefOid":"base","baseRefName":"main","baseRef":{"target":{"oid":"base-tip"}},"state":"OPEN",
		"files":{"totalCount":1,"pageInfo":{"hasNextPage":false},"nodes":[
			{"path":"new.txt","viewerViewedState":"VIEWED","additions":1,"deletions":0}
		]}
	}}}}`
	const diff = "diff --git a/new.txt b/new.txt\nnew file mode 100644\n--- /dev/null\n+++ b/new.txt\n@@ -0,0 +1 @@\n+new line\n"
	for _, tc := range []struct {
		name, page, final, wantError string
	}{
		{name: "matching snapshot", page: filePage, final: filePage},
		{name: "truncated diff", page: strings.Replace(filePage, `"viewerViewedState":"VIEWED","additions":1`, `"viewerViewedState":"VIEWED","additions":2`, 1), final: filePage, wantError: "incomplete diff"},
		{name: "incomplete pagination", page: strings.Replace(filePage, `"totalCount":1`, `"totalCount":2`, 1), final: filePage, wantError: "incomplete list"},
		{name: "head changes during load", page: filePage, final: strings.Replace(filePage, `"head"`, `"other"`, 1), wantError: "PR changed"},
		{name: "base branch advances with pinned diff", page: filePage, final: strings.Replace(filePage, `"base-tip"`, `"other"`, 1), wantError: "PR changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := Client{Run: func(_ context.Context, input []byte, args ...string) ([]byte, error) {
				if input != nil {
					t.Fatal("unexpected request body on read")
				}
				switch args[0] {
				case "pr":
					return []byte(diff), nil
				case "api":
					switch args[3] {
					case "graphql":
						if strings.Contains(args[5], "reviewThreads") {
							threadPage := strings.Replace(filePage, `"files":`, `"reviewThreads":{"totalCount":1,"pageInfo":{"hasNextPage":false},"nodes":[{"id":"THREAD","isResolved":true,"comments":{"nodes":[{"id":"NODE"}]}}]},"files":`, 1)
							return []byte("[" + threadPage + "]"), nil
						}
						if strings.Contains(args[5], "files(first:") {
							return []byte(tc.page), nil
						}
						return []byte(tc.final), nil
					case "repos/example/project/pulls/1/comments?per_page=100":
						return []byte(`[[{"id":1,"node_id":"NODE","body":"thread"}],[{"id":2,"in_reply_to_id":1,"body":"reply"}]]`), nil
					}
				}
				return nil, fmt.Errorf("unexpected gh arguments: %q", args)
			}}
			pr, err := client.Load(t.Context(), Ref{Owner: "example", Repo: "project", Number: 1})
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("got %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !pr.Snapshot.Viewed["new.txt"] || pr.Patch.File("new.txt").Content != "new line\n" ||
				len(pr.Comments) != 2 || pr.Comments[1].InReplyTo != 1 ||
				pr.Threads[pr.Comments[0].NodeID].ID != "THREAD" || !pr.Threads[pr.Comments[0].NodeID].IsResolved {
				t.Fatal("snapshot did not preserve the diff, Viewed mark, and thread")
			}
			if want := (Overview{Title: "Add a file", Body: "## Summary\n\nAdds a file.", Author: User{Login: "contributor"}, HeadRefName: "topic", IsDraft: true, Additions: 1, Files: 1}); !reflect.DeepEqual(pr.Overview, want) {
				t.Fatalf("got overview %+v, want %+v", pr.Overview, want)
			}
		})
	}
}

func TestFilesFollowTheirOwnCursor(t *testing.T) {
	const first = `{"data":{"viewer":{"login":"viewer"},"repository":{"pullRequest":{
		"id":"pr","headRefOid":"head","baseRefOid":"base","state":"OPEN",
		"commits":{"nodes":[{"commit":{"oid":"head","statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":true,"endCursor":"checks-next"}}}}}]},
		"files":{"totalCount":2,"pageInfo":{"hasNextPage":true,"endCursor":"files-next"},"nodes":[{"path":"a","viewerViewedState":"VIEWED"}]}
	}}}}`
	const last = `{"data":{"viewer":{"login":"viewer"},"repository":{"pullRequest":{
		"id":"pr","headRefOid":"head","baseRefOid":"base","state":"OPEN",
		"files":{"totalCount":2,"nodes":[{"path":"b","additions":3}]}
	}}}}`
	for _, tc := range []struct{ name, second, wantError string }{
		{"independent cursors", last, ""},
		{"repeated cursor", first, "invalid changed files cursor"},
		{"revision changed between pages", strings.Replace(last, `"head"`, `"new"`, 1), "PR changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := Client{Run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
				calls++
				if slices.Contains(args, "--paginate") {
					t.Fatal("the CLI cannot select between the file and CI cursors")
				}
				if calls == 1 {
					return []byte(first), nil
				}
				if calls != 2 || !slices.Contains(args, "cursor=files-next") || !strings.Contains(args[5], "after: $cursor") {
					t.Fatalf("unexpected continuation request: %q", args)
				}
				return []byte(tc.second), nil
			}}
			snapshot, overview, files, err := client.files(t.Context(), Ref{Owner: "example", Repo: "project", Number: 1})
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("got %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if overview.Files != 2 || !snapshot.Viewed["a"] || files["b"].Additions != 3 ||
				overview.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts.PageInfo.EndCursor != "checks-next" {
				t.Fatal("file pagination lost changed files or the initial CI cursor")
			}
		})
	}
}

func TestCompleteChecksUsesSavedHead(t *testing.T) {
	pr := PullRequest{Snapshot: Snapshot{Ref: Ref{Owner: "example", Repo: "project", Number: 42}, Version: Version{HeadRefOID: "saved"}}}
	checks := &CheckSummary{}
	checks.Contexts.TotalCount = 2
	checks.Contexts.Nodes = []Check{{ID: "C1", Name: "Build"}}
	checks.Contexts.PageInfo.HasNextPage = true
	checks.Contexts.PageInfo.EndCursor = "page-end"
	var head PRCommit
	head.Commit.OID = "saved"
	head.Commit.StatusCheckRollup = checks
	pr.Overview.Commits.Nodes = []PRCommit{head}
	client := Client{Run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		got := strings.Join(args, " ")
		for _, parameter := range []string{"head=saved", "cursor=page-end", "number=42"} {
			if !strings.Contains(got, parameter) {
				t.Fatalf("missing %s in %s", parameter, got)
			}
		}
		return []byte(`{"data":{"repository":{"object":{"statusCheckRollup":{"contexts":{"nodes":[{"id":"C2","context":"Deploy","state":"SUCCESS"}]}}}}}}`), nil
	}}
	if err := client.completeChecks(t.Context(), pr); err != nil {
		t.Fatal(err)
	}
	want := []Check{{ID: "C1", Name: "Build"}, {ID: "C2", Context: "Deploy", State: "SUCCESS"}}
	if !reflect.DeepEqual(checks.Contexts.Nodes, want) {
		t.Fatalf("checks = %+v, want %+v", checks.Contexts.Nodes, want)
	}
}
