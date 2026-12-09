package github

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v3/internal/git"
)

func TestPRCommitsMatchSavedSnapshot(t *testing.T) {
	t.Parallel()
	base, old, head := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	snapshot := Snapshot{Ref: Ref{Owner: "example", Repo: "project", Number: 42},
		Version: Version{BaseRefOID: base, HeadRefOID: head}}
	page := func(commit, version, subject string, next bool) string {
		return fmt.Sprintf(`{"data":{"repository":{"pullRequest":{"baseRefOid":%q,"headRefOid":%q,"commits":{"totalCount":2,"pageInfo":{"hasNextPage":%t},"nodes":[{"commit":{"oid":%q,"abbreviatedOid":%q,"messageHeadline":%q}}]}}}}}`,
			base, version, next, commit, commit[:7], subject)
	}
	for _, tc := range []struct {
		name, secondHead string
	}{{"same head", head}, {"changed head", old}} {
		t.Run(tc.name, func(t *testing.T) {
			client := Client{Run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
				if !slices.Contains(args, "--paginate") || !slices.Contains(args, "--slurp") {
					t.Fatalf("missing pagination flags: %v", args)
				}
				return []byte("[" + page(old, head, "First", true) + "," + page(head, tc.secondHead, "Second", false) + "]"), nil
			}}
			got, err := client.Commits(t.Context(), snapshot)
			if tc.secondHead != head {
				if err == nil || !strings.Contains(err.Error(), "changed") {
					t.Fatalf("expected an error for a replaced PR head, got %v", err)
				}
				return
			}
			want := []git.Commit{{ID: head, ShortID: head[:7], Subject: "Second"}, {ID: old, ShortID: old[:7], Subject: "First"}}
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("commits = %+v, err = %v, want %+v", got, err, want)
			}
		})
	}
}

func TestMatchesGitRemote(t *testing.T) {
	ref := Ref{Owner: "example", Repo: "project"}
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"https://github.com/Example/Project.git", true},
		{"git@github.com:example/project.git", true},
		{"ssh://git@ssh.github.com:443/example/project.git", true},
		{"https://github.com/another/project.git", false},
		{"https://github.com.example.org/example/project", false},
		{"https://github.com/example/project/issues", false},
	} {
		if got := ref.MatchesGitRemote(tc.url); got != tc.want {
			t.Errorf("match %q = %t, want %t", tc.url, got, tc.want)
		}
	}
}
