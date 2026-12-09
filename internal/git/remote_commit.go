package git

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
)

// RemoteCommits fetches pinned commits into a Git directory without checkout.
type RemoteCommits struct {
	Dir string
	URL string
	// Standalone owns the no-checkout repository and may make it a shallow partial clone.
	Standalone bool

	mu sync.Mutex
}

// MatchingGitDir returns the current clone's common Git directory if any of
// its fetch remotes match the project.
func MatchingGitDir(ctx context.Context, dir string, matches func(string) bool) string {
	common, err := runRemoteGit(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	remotes, err := runRemoteGit(ctx, dir, "remote")
	if err != nil {
		return ""
	}
	for _, remote := range strings.Fields(remotes) {
		if address, err := runRemoteGit(ctx, dir, "remote", "get-url", remote); err == nil && matches(strings.TrimSpace(address)) {
			return strings.TrimSpace(common)
		}
	}
	return ""
}

// FullCommitID reports whether id is a full SHA-1 commit object ID.
func FullCommitID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 40 && err == nil
}

func (r *RemoteCommits) Prepare(ctx context.Context, commits []Commit) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fetchMissing(ctx, commits)
}

// PrepareSources materializes changed blobs in a partial clone so the walkthrough
// can read full source at the pinned revision without further network access.
func (r *RemoteCommits) PrepareSources(ctx context.Context, revision string, paths map[string]bool) error {
	if !FullCommitID(revision) {
		return fmt.Errorf("invalid PR source revision")
	}
	tree, err := runRemoteGit(ctx, r.Dir, "ls-tree", "-rz", revision)
	if err != nil {
		return err
	}
	var ids strings.Builder
	count := 0
	for entry := range strings.SplitSeq(tree, "\x00") {
		header, path, ok := strings.Cut(entry, "\t")
		if !ok || !paths[path] {
			continue
		}
		fields := strings.Fields(header)
		if len(fields) == 3 && fields[1] == "blob" {
			ids.WriteString(fields[2])
			ids.WriteByte('\n')
			count++
		}
	}
	if count == 0 {
		return nil
	}
	out, err := runRemoteGitInput(ctx, r.Dir, strings.NewReader(ids.String()), "cat-file", "--batch-check=%(objecttype)")
	if err != nil {
		return err
	}
	if strings.Count(out, "blob\n") != count {
		return fmt.Errorf("missing source blobs for PR revision %s", revision)
	}
	return nil
}

func commitRef(id string) string {
	return "refs/critty/commits/" + id
}

func (r *RemoteCommits) fetchMissing(ctx context.Context, commits []Commit) (err error) {
	if err := r.init(ctx); err != nil {
		return err
	}
	gitDir, err := r.GitDir(ctx)
	if err != nil {
		return err
	}
	lock := flock.New(filepath.Join(gitDir, "critty-fetch.lock"))
	if locked, err := lock.TryLockContext(ctx, 100*time.Millisecond); err != nil || !locked {
		if err != nil {
			return err
		}
		return fmt.Errorf("could not lock the PR commit store")
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	refs, err := runRemoteGit(ctx, r.Dir, "for-each-ref", "--format=%(refname)", "refs/critty/commits/")
	if err != nil {
		return err
	}
	have := make(map[string]bool)
	for _, ref := range strings.Fields(refs) {
		have[ref] = true
	}
	var missing []string
	for _, commit := range commits {
		if !FullCommitID(commit.ID) {
			return fmt.Errorf("invalid PR commit ID")
		}
		ref := commitRef(commit.ID)
		if !have[ref] {
			missing = append(missing, commit.ID+":"+ref)
			have[ref] = true
		}
	}
	for len(missing) != 0 {
		n := min(128, len(missing))
		args := []string{"fetch", "--no-tags", "--no-write-fetch-head"}
		if r.Standalone {
			args = append(args, "--depth=2", "--filter=blob:none", "origin")
		} else {
			args = append(args, r.URL)
		}
		if _, err := runRemoteGit(ctx, r.Dir, append(args, missing[:n]...)...); err != nil {
			return fmt.Errorf("fetching commits from GitHub: %w", err)
		}
		missing = missing[n:]
	}
	return nil
}

func (r *RemoteCommits) init(ctx context.Context) error {
	if _, err := os.Stat(r.Dir); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if !r.Standalone {
		return fmt.Errorf("local Git directory is unavailable: %s", r.Dir)
	}
	if err := os.MkdirAll(filepath.Dir(r.Dir), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(r.Dir), "pr-commits-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if _, err := runRemoteGit(ctx, dir, "clone", "--no-checkout", "--template=", "--single-branch", "--no-tags", "--depth=1", "--filter=blob:none", "--", r.URL, "."); err != nil {
		return err
	}
	if err := os.Rename(dir, r.Dir); err != nil {
		if info, statErr := os.Stat(filepath.Join(r.Dir, ".git", "HEAD")); statErr != nil || !info.Mode().IsRegular() {
			return err
		}
	}
	return nil
}

// View compares the fetched commit to its first parent, even when a merge
// commit has other parents or the local repository has a shallow boundary.
func (r *RemoteCommits) View(ctx context.Context, id string) (*Patch, CommitDetails, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var details CommitDetails
	if err := r.fetchMissing(ctx, []Commit{{ID: id}}); err != nil {
		return nil, details, err
	}
	ref := commitRef(id)
	out, err := runRemoteGit(ctx, r.Dir, "show", "-s", "--no-show-signature", "--format=%an <%ae>%x00%aI%x00%B", ref)
	if err != nil {
		return nil, details, err
	}
	fields := strings.SplitN(out, "\x00", 3)
	if len(fields) != 3 {
		return nil, details, fmt.Errorf("invalid commit metadata")
	}
	details.Author, details.Date, details.Message = fields[0], fields[1], strings.TrimRight(fields[2], "\n")
	object, err := runRemoteGit(ctx, r.Dir, "cat-file", "commit", ref)
	if err != nil {
		return nil, details, err
	}
	headers, _, _ := strings.Cut(object, "\n\n")
	var parent string
	for line := range strings.SplitSeq(headers, "\n") {
		if value, ok := strings.CutPrefix(line, "parent "); ok {
			parent = value
			break
		}
	}
	if parent == "" {
		out, err := runRemoteGit(ctx, r.Dir, "mktree")
		if err != nil {
			return nil, details, err
		}
		parent = strings.TrimSpace(out)
	} else if !r.Standalone {
		// A shallow user checkout may have the selected commit but not its parent.
		if _, err := runRemoteGit(ctx, r.Dir, "cat-file", "-e", parent+"^{commit}"); err != nil {
			if err := r.fetchMissing(ctx, []Commit{{ID: parent}}); err != nil {
				return nil, details, err
			}
		}
	}
	details.Parent = parent
	raw, err := runRemoteGit(ctx, r.Dir, "diff", "--no-color", "--no-ext-diff", "--no-textconv",
		"--no-indent-heuristic", "--src-prefix=a/", "--dst-prefix=b/",
		"--find-renames", "--binary", parent, ref, "--")
	if err != nil {
		return nil, details, err
	}
	patch, err := ParseRemotePatch(strings.NewReader(raw))
	if err != nil {
		return nil, details, err
	}
	for _, file := range patch.Files {
		deleted := 0
		for _, lines := range file.Diff.DeletedAfter {
			deleted += len(lines)
		}
		details.Files = append(details.Files, CommitFileStat{
			FileChange: file.Change, Added: len(file.Diff.ChangedLines), Deleted: deleted,
		})
	}
	return patch, details, nil
}

func runRemoteGit(ctx context.Context, dir string, args ...string) (string, error) {
	return runRemoteGitInput(ctx, dir, nil, args...)
}

func runRemoteGitInput(ctx context.Context, dir string, input io.Reader, args ...string) (string, error) {
	options := []string{"-c", "credential.https://github.com.helper=", "-c", "credential.https://github.com.helper=!gh auth git-credential"}
	cmd := exec.CommandContext(ctx, "git", append(options, args...)...)
	cmd.Dir = dir
	cmd.Stdin = input
	for _, value := range cmd.Environ() {
		key, _, _ := strings.Cut(value, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_SHALLOW_FILE", "GIT_NAMESPACE", "GIT_QUARANTINE_PATH",
			"GIT_PREFIX", "GIT_IMPLICIT_WORK_TREE", "GIT_TERMINAL_PROMPT":
		default:
			cmd.Env = append(cmd.Env, value)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
	}
	return string(output), err
}

// GitDir returns the object store for both current no-checkout clones and older bare caches.
func (r *RemoteCommits) GitDir(ctx context.Context) (string, error) {
	path, err := runRemoteGit(ctx, r.Dir, "rev-parse", "--absolute-git-dir")
	return strings.TrimSpace(path), err
}
