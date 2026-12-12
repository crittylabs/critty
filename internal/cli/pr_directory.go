package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/tui"
)

func choosePRDirectory(ctx context.Context, cwd string, ref github.Ref, allowClone bool) (string, error) {
	matches := func(dir string) bool {
		return git.MatchingGitDir(ctx, dir, ref.MatchesGitRemote) != ""
	}
	if !tui.InteractiveTerminal() || matches(cwd) {
		return cwd, nil
	}
	tty, err := openReviewTerminal()
	if err != nil {
		// Scripted launches can open a review in a separate terminal.
		return cwd, nil
	}
	checkout, clone := ghqPRCheckout(ctx, cwd, ref, matches, allowClone)
	directory, clone, err := tui.ChoosePRDirectory(ctx, tty, tui.PRDirectoryOptions{
		Directory: cwd, Repository: ref.Owner + "/" + ref.Repo,
		Checkout: checkout, Clone: clone, Matches: matches,
	}, tmuxColorOptions(tty)...)
	if err := errors.Join(err, tty.Close()); err != nil {
		return "", err
	}
	if clone && !matches(directory) {
		cmd := exec.CommandContext(ctx, "git", "clone", "--", ghqPRURL(ref), directory)
		cmd.Dir, cmd.Stdout, cmd.Stderr = cwd, os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("cloning PR repository into %q: %w", directory, err)
		}
	}
	return directory, nil
}

func ghqPRCheckout(ctx context.Context, cwd string, ref github.Ref, matches func(string) bool, allowClone bool) (directory string, clone bool) {
	bin, err := lookPath("ghq")
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rel := "github.com/" + ref.Owner + "/" + ref.Repo
	run := func(bin string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir, cmd.WaitDelay = cwd, time.Second
		return commandOutput(cmd)
	}
	queries := []string{rel}
	if lower := strings.ToLower(rel); lower != rel {
		queries = append(queries, lower)
	}
	for _, query := range queries {
		out, err := run(bin, "list", "-p", "-e", query)
		if err != nil {
			return "", false
		}
		for line := range strings.SplitSeq(string(out), "\n") {
			dir := strings.TrimSuffix(line, "\r")
			if filepath.IsAbs(dir) && matches(dir) {
				return dir, false
			}
		}
	}
	if !allowClone {
		return "", false
	}
	var root string
	// ghq get looks up URL-specific roots only when GHQ_ROOT is unset.
	if os.Getenv("GHQ_ROOT") == "" {
		out, err := run("git", "config", "--null", "--path", "--get-urlmatch", "ghq.root", ghqPRURL(ref))
		var exit *exec.ExitError
		switch {
		case err == nil:
			root = strings.TrimSuffix(string(out), "\x00")
		case !errors.As(err, &exit) || exit.ExitCode() != 1:
			return "", false
		}
	}
	if root == "" {
		out, err := run(bin, "root")
		if err != nil {
			return "", false
		}
		root = strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r")
	}
	if root == "" || strings.ContainsAny(root, "\x00\r\n") {
		return "", false
	}
	if !filepath.IsAbs(root) {
		root = filepath.Join(cwd, root)
	}
	dir := filepath.Join(root, filepath.FromSlash(rel))
	_, err = os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return dir, true
	}
	if err == nil && matches(dir) {
		return dir, false
	}
	return "", false
}

func ghqPRURL(ref github.Ref) string {
	return strings.TrimSuffix(prRepositoryURL(ref), ".git")
}

func prRepositoryURL(ref github.Ref) string {
	return fmt.Sprintf("https://github.com/%s/%s.git", ref.Owner, ref.Repo)
}

func prCommitCachePath(ref github.Ref) string {
	return filepath.Join(".critty", "pr-commits", strings.ToLower(ref.Owner), strings.ToLower(ref.Repo)+".git")
}

// PR file arguments belong to the invocation directory even when the review
// itself uses a different workspace.
func inPRDirectory(cwd, dir string, open func() error) (err error) {
	if cwd == dir {
		return open()
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	attachments, story, focus := attachmentPaths, storyPath, reviewFocus
	defer func() {
		attachmentPaths, storyPath, reviewFocus = attachments, story, focus
		err = errors.Join(err, os.Chdir(cwd))
	}()
	atInvocation := func(path string) string {
		if path == "" || filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(cwd, path)
	}
	attachmentPaths = make([]string, len(attachments))
	for i, path := range attachments {
		attachmentPaths[i] = atInvocation(path)
	}
	storyPath = atInvocation(story)
	focusPath, _, _, focusErr := parseFocus(focus)
	for _, path := range append([]string{storyPath}, attachmentPaths...) {
		if path == "" {
			continue
		}
		if atInvocation(focus) == path {
			reviewFocus = path
			break
		}
		if focusErr == nil && atInvocation(focusPath) == path {
			reviewFocus = path + strings.TrimPrefix(focus, focusPath)
			break
		}
	}
	return open()
}
