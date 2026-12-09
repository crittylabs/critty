package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteCommitsFetchAndViewWithoutCheckout(t *testing.T) {
	t.Parallel()
	remoteDir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = remoteDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "example")
	run("config", "user.name", "Test Author")
	run("config", "user.email", "author@example.org")
	run("config", "uploadpack.allowFilter", "true")
	addCommit := func(text, message string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(remoteDir, "notes.txt"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		run("add", "notes.txt")
		run("commit", "-m", message)
		return run("rev-parse", "HEAD")
	}
	base := addCommit("First\n", "Initial note")
	head := addCommit("Second\n", "Update note")
	cache := &RemoteCommits{Dir: filepath.Join(t.TempDir(), "commits.git"), URL: "file://" + remoteDir, Standalone: true}
	t.Run("read fetched source offline", func(t *testing.T) {
		store := &RemoteCommits{Dir: filepath.Join(t.TempDir(), "source.git"), URL: cache.URL, Standalone: true}
		if err := store.Prepare(t.Context(), []Commit{{ID: head}, {ID: base}}); err != nil {
			t.Fatal(err)
		}
		for _, rev := range []string{base, head} {
			if err := store.PrepareSources(t.Context(), rev, map[string]bool{"notes.txt": true}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := runRemoteGit(t.Context(), store.Dir, "config", "remote.origin.url", "file:///missing"); err != nil {
			t.Fatal(err)
		}
		for rev, want := range map[string]string{base: "First\n", head: "Second\n"} {
			if got, err := runRemoteGit(t.Context(), store.Dir, "show", rev+":notes.txt"); err != nil || got != want {
				t.Fatalf("source: %q, %v", got, err)
			}
		}
	})
	t.Run("no-checkout clone", func(t *testing.T) {
		checkRemoteCommit(t, cache, head, base)
		if got, err := runRemoteGit(t.Context(), cache.Dir, "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(got) != "true" {
			t.Fatalf("PR clone working tree: %q, %v", got, err)
		}
		if _, err := os.Stat(filepath.Join(cache.Dir, "notes.txt")); !os.IsNotExist(err) {
			t.Fatalf("a working file was checked out: %v", err)
		}
	})
	t.Run("checkout only the selected file and revision", func(t *testing.T) {
		if err := cache.Prepare(t.Context(), []Commit{{ID: head}, {ID: base}}); err != nil {
			t.Fatal(err)
		}
		files := RevisionFiles{Directory: cache.Dir, Base: base, Head: head}
		for _, tc := range []struct {
			before            bool
			revision, content string
		}{
			{true, base, "First\n"}, {false, head, "Second\n"},
		} {
			file, cleanup, err := files.Checkout(t.Context(), "notes.txt", tc.before)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cleanup)
			content, err := os.ReadFile(file)
			if err != nil || string(content) != tc.content {
				t.Fatalf("checked out %q, %v", content, err)
			}
			got, err := runRemoteGit(t.Context(), filepath.Dir(file), "rev-parse", "HEAD")
			if err != nil || strings.TrimSpace(got) != tc.revision {
				t.Fatalf("HEAD = %q, %v", got, err)
			}
		}
	})
	t.Run("matching shallow clone", func(t *testing.T) {
		clone := t.TempDir()
		run("clone", "--depth=1", "--branch", "example", cache.URL, clone)
		common := MatchingGitDir(t.Context(), clone, func(url string) bool { return url == cache.URL })
		if common == "" {
			t.Fatal("did not find matching clone")
		}
		existing := &RemoteCommits{Dir: common, URL: cache.URL}
		checkRemoteCommit(t, existing, head, base)
		for _, args := range [][]string{{"symbolic-ref", "--short", "HEAD"}, {"status", "--porcelain"}} {
			got, err := runRemoteGit(t.Context(), clone, args...)
			want := ""
			if args[0] == "symbolic-ref" {
				want = "example"
			}
			if err != nil || strings.TrimSpace(got) != want {
				t.Fatalf("existing checkout changed: %v = %q, %v", args, got, err)
			}
		}
	})
}

func checkRemoteCommit(t *testing.T, cache *RemoteCommits, head, base string) {
	t.Helper()
	if err := cache.Prepare(t.Context(), []Commit{{ID: head}, {ID: base}}); err != nil {
		t.Fatal(err)
	}
	patch, details, err := cache.View(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	if details.Message != "Update note" || len(details.Files) != 1 ||
		details.Files[0].Added != 1 || details.Files[0].Deleted != 1 {
		t.Fatalf("unexpected commit details: %+v", details)
	}
	if file := patch.File("notes.txt"); file == nil || file.Content != "Second" || !file.Known[1] {
		t.Fatalf("unexpected commit patch: %+v", file)
	}
}
