package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RevisionFiles identifies the two immutable trees behind a displayed diff.
type RevisionFiles struct {
	Directory, Base, Head string
}

// Checkout writes one regular file to a private worktree and index.  The
// caller releases the checkout when the viewer closes.
func (r RevisionFiles) Checkout(ctx context.Context, path string, before bool) (string, func(), error) {
	revision := r.Head
	if before {
		revision = r.Base
	}
	if !FullCommitID(revision) || !filepath.IsLocal(path) || filepath.Clean(path) != path {
		return "", nil, fmt.Errorf("invalid revision file %q", path)
	}
	store := RemoteCommits{Dir: r.Directory}
	dir, err := store.GitDir(ctx)
	if err != nil {
		return "", nil, err
	}
	entry, err := runRemoteGit(ctx, dir, "--literal-pathspecs", "ls-tree", "-z", revision, "--", path)
	if err != nil {
		return "", nil, err
	}
	if !strings.HasPrefix(entry, "100644 blob ") && !strings.HasPrefix(entry, "100755 blob ") {
		return "", nil, fmt.Errorf("%s is not a regular file at %.12s", path, revision)
	}
	root, err := os.MkdirTemp("", "critty-source-")
	if err != nil {
		return "", nil, err
	}
	work := filepath.Join(root, "tree")
	if _, err := runRemoteGit(ctx, dir, "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "--detach", "--no-checkout", work, revision); err != nil {
		os.RemoveAll(root)
		return "", nil, err
	}
	cleanup := func() {
		runRemoteGit(context.Background(), dir, "worktree", "remove", "--force", work)
		os.RemoveAll(root)
	}
	if _, err := runRemoteGit(ctx, work, "--literal-pathspecs", "restore", "--source=HEAD", "--worktree", "--", path); err != nil {
		cleanup()
		return "", nil, err
	}
	return filepath.Join(work, path), cleanup, nil
}
