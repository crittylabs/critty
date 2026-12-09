package cli

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
)

func TestFetchedPRSelectorsAndPinnedStory(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	ref := github.Ref{Owner: "example", Repo: "project", Number: 42}
	raw := "diff --git a/note b/note\n--- a/note\n+++ b/note\n@@ -1 +1 @@\n-a\n+b\n"
	patch, err := git.ParseRemotePatch(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	pr := github.PullRequest{Snapshot: github.Snapshot{Ref: ref, Version: github.Version{HeadRefOID: "head", BaseRefOID: "base"}, Viewed: map[string]bool{"note": true}}, Patch: patch, Overview: github.Overview{Title: "First", Files: 1}}
	save := func() prFetchResult {
		t.Helper()
		r, err := saveFetchedPR(pr, "/repo.git", []string{"42"})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := save()
	if again := save(); again != first {
		t.Fatal("same fetch changed snapshot ID")
	}
	pr.Overview.Title = "Second"
	second := save()
	if first == second {
		t.Fatal("updated PR did not change snapshot ID")
	}
	for input, want := range map[string]string{"42": "Second", ref.URL(): "Second", first.Snapshot: "First"} {
		got, err := loadFetchedPR([]string{input})
		if err != nil || got.Overview.Title != want || got.Patch.Raw != raw || got.Overview.Files != 1 || !got.Snapshot.Viewed["note"] {
			t.Fatalf("loading %s: %+v, %v", input, got, err)
		}
	}
	if b, err := os.ReadFile(first.Diff); err != nil || string(b) != raw {
		t.Fatalf("diff: %q, %v", b, err)
	}
	for _, args := range [][]string{{"review", "13", "--no-fetch"}, {"13", "--no-fetch"}} {
		client := github.Client{Run: func(context.Context, []byte, ...string) ([]byte, error) {
			t.Fatal("cache miss contacted GitHub")
			return nil, nil
		}}
		cmd := newPRCommand(client)
		cmd.SetArgs(args)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "pr fetch") {
			t.Fatalf("%v: %v", args, err)
		}
	}
}
