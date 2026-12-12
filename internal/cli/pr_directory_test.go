package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/crittylabs/critty/v3/internal/github"
)

func TestGHQPRDirectoryChecksMatchingRemotes(t *testing.T) {
	oldLook, oldOutput := lookPath, commandOutput
	t.Cleanup(func() { lookPath, commandOutput = oldLook, oldOutput })
	cwd := t.TempDir()
	match := filepath.Join(cwd, "actual checkout")
	lookPath = func(name string) (string, error) {
		if name != "ghq" {
			t.Fatalf("unexpected executable %q", name)
		}
		return "/tools/ghq", nil
	}
	commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
		want := []string{"/tools/ghq", "list", "-p", "-e", "github.com/Example/Project"}
		if !slices.Equal(cmd.Args, want) || cmd.Dir != cwd {
			t.Fatalf("ghq = %v in %q", cmd.Args, cmd.Dir)
		}
		return []byte("relative\n" + filepath.Join(cwd, "stale") + "\n" + match + "\n"), nil
	}
	ref := github.Ref{Owner: "Example", Repo: "Project"}
	if got, clone := ghqPRCheckout(context.Background(), cwd, ref, func(path string) bool { return path == match }, true); got != match || clone {
		t.Fatalf("ghq checkout = %q (clone %v), want %q", got, clone, match)
	}
}

func TestGHQPRNewCheckoutUsesConfiguredRoot(t *testing.T) {
	oldLook, oldOutput := lookPath, commandOutput
	t.Cleanup(func() { lookPath, commandOutput = oldLook, oldOutput })
	cwd := t.TempDir()
	config := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	lookPath = func(string) (string, error) { return "/tools/ghq", nil }
	commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
		if cmd.Args[0] == "git" {
			return oldOutput(cmd)
		}
		switch cmd.Args[1] {
		case "list":
			return nil, nil
		case "root":
			return []byte(filepath.Join(cwd, "primary") + "\n"), nil
		default:
			t.Fatalf("unexpected ghq call %v", cmd.Args)
			return nil, nil
		}
	}
	ref := github.Ref{Owner: "Example", Repo: "Project"}
	matches := func(string) bool { return false }
	for _, tt := range []struct {
		name, config, envRoot, wantRoot string
	}{
		{"uses ghq primary root with no matching config", "", "", "primary"},
		{"uses common Git config", "[ghq]\nroot = common\n", "", "common"},
		{"uses most specific URL root",
			"[ghq]\nroot = common\n[ghq \"https://github.com/\"]\nroot = host\n[ghq \"https://github.com/Example/Project\"]\nroot = specific root\n", "", "specific root"},
		{"GHQ_ROOT overrides URL root", "[ghq \"https://github.com/Example/Project\"]\nroot = specific\n", "primary", "primary"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(config, []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GHQ_ROOT", tt.envRoot)
			path := filepath.Join(cwd, tt.wantRoot, "github.com", "Example", "Project")
			if got, clone := ghqPRCheckout(context.Background(), cwd, ref, matches, true); got != path || !clone {
				t.Fatalf("ghq destination = %q (clone %v), want %q", got, clone, path)
			}
		})
	}
	t.Setenv("GHQ_ROOT", "primary")
	path := filepath.Join(cwd, "primary", "github.com", "Example", "Project")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, clone := ghqPRCheckout(context.Background(), cwd, ref, matches, true); got != "" || clone {
		t.Fatalf("offered occupied checkout destination %q", got)
	}
}

func TestInPRDirectoryKeepsInvocationPaths(t *testing.T) {
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	dir := filepath.Join(cwd, "checkout")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldAttachments, oldStory, oldFocus := attachmentPaths, storyPath, reviewFocus
	t.Cleanup(func() { attachmentPaths, storyPath, reviewFocus = oldAttachments, oldStory, oldFocus })
	attachmentPaths, storyPath, reviewFocus = []string{"notes.md"}, "story.md", "notes.md:3"
	if err := inPRDirectory(cwd, dir, func() error {
		got, err := os.Getwd()
		if err != nil {
			return err
		}
		notes := filepath.Join(cwd, "notes.md")
		if got != dir || attachmentPaths[0] != notes || storyPath != filepath.Join(cwd, "story.md") || reviewFocus != notes+":3" {
			t.Fatalf("selected directory=%q attachments=%v story=%q focus=%q", got, attachmentPaths, storyPath, reviewFocus)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Getwd(); err != nil || got != cwd || attachmentPaths[0] != "notes.md" || storyPath != "story.md" || reviewFocus != "notes.md:3" {
		t.Fatalf("invocation context not restored: directory=%q err=%v", got, err)
	}
}
