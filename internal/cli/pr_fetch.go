package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/xdg"
)

// A snapshot ID selects the exact metadata and diff even after another fetch.
type prFetchResult struct {
	Snapshot string `json:"snapshot"`
	URL      string `json:"url"`
	Base     string `json:"base"`
	Head     string `json:"head"`
	GitDir   string `json:"git_dir"`
	Diff     string `json:"diff"`
	Metadata string `json:"metadata"`
}

func fetchPR(ctx context.Context, client github.Client, args []string) (github.PullRequest, prFetchResult, error) {
	return fetchPRWithProgress(ctx, client, args, os.Stderr)
}

func fetchPRWithProgress(ctx context.Context, client github.Client, args []string, progress io.Writer) (github.PullRequest, prFetchResult, error) {
	var result prFetchResult
	ref, err := client.Resolve(ctx, args)
	if err != nil {
		return github.PullRequest{}, result, err
	}
	fmt.Fprintf(progress, "Loading diff and metadata for %s...\n", ref.URL())
	pr, err := client.Load(ctx, ref)
	if err != nil {
		return pr, result, err
	}
	pr.Snapshot.Commits, err = client.Commits(ctx, pr.Snapshot)
	if err != nil {
		return pr, result, fmt.Errorf("loading PR commits: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return pr, result, err
	}
	store := prCommitStore(ctx, cwd, ref)
	fmt.Fprintf(progress, "Fetching %d PR commits into %s...\n", len(pr.Snapshot.Commits), store.Dir)
	if err := store.Prepare(ctx, append(slices.Clone(pr.Snapshot.Commits), git.Commit{ID: pr.Snapshot.Version.BaseRefOID})); err != nil {
		return pr, result, err
	}
	paths := make(map[string]bool)
	for _, file := range pr.Patch.Files {
		paths[file.Change.Path] = true
		if file.Change.OldPath != "" {
			paths[file.Change.OldPath] = true
		}
	}
	for _, revision := range []string{pr.Snapshot.Version.BaseRefOID, pr.Snapshot.Version.HeadRefOID} {
		if err := store.PrepareSources(ctx, revision, paths); err != nil {
			return pr, result, fmt.Errorf("loading PR source: %w", err)
		}
	}
	gitDir, err := store.GitDir(ctx)
	if err != nil {
		return pr, result, err
	}
	result, err = saveFetchedPR(pr, gitDir, args)
	return pr, result, err
}

func prCacheRoot() string { return filepath.Join(xdg.CacheHome(), "pr") }

func prSelector(args []string) (string, error) {
	if len(args) == 1 {
		if ref, err := github.ParseRef(args[0]); err == nil {
			return strings.ToLower(ref.URL()), nil
		}
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 || strconv.Itoa(n) != args[0] {
			return "", fmt.Errorf("expected a PR number, URL, or fetched snapshot ID")
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if len(args) == 1 {
		return cwd + "\x00" + os.Getenv("GH_REPO") + "\x00pr\x00" + args[0], nil
	}
	branch, err := git.CurrentBranch()
	if err != nil || branch == "HEAD" {
		return "", fmt.Errorf("specify a PR number or URL outside a branch")
	}
	return cwd + "\x00" + os.Getenv("GH_REPO") + "\x00branch\x00" + branch, nil
}

func prAlias(selector string) string {
	return filepath.Join(prCacheRoot(), fmt.Sprintf("latest-%x", sha256.Sum256([]byte(selector))))
}

func saveFetchedPR(pr github.PullRequest, gitDir string, args []string) (prFetchResult, error) {
	var result prFetchResult
	selector, err := prSelector(args)
	if err != nil {
		return result, err
	}
	meta, err := json.Marshal(pr)
	if err != nil {
		return result, err
	}
	id := prSnapshotID(meta, pr.Patch.Raw)
	root := prCacheRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return result, err
	}
	dir := filepath.Join(root, id)
	tmp, err := os.MkdirTemp(root, ".fetch-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tmp)
	if err := os.WriteFile(filepath.Join(tmp, "pr.json"), meta, 0o600); err != nil {
		return result, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "pr.diff"), []byte(pr.Patch.Raw), 0o600); err != nil {
		return result, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		// An identical snapshot may already have been published by another fetch.
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
			return result, err
		}
	}
	url := pr.Snapshot.Ref.URL()
	canonical := strings.ToLower(url)
	if err := writePRPointer(canonical, id); err != nil {
		return result, err
	}
	if selector != canonical {
		if err := writePRPointer(selector, canonical); err != nil {
			return result, err
		}
	}
	return prFetchResult{Snapshot: id, URL: url, Base: pr.Snapshot.Version.BaseRefOID, Head: pr.Snapshot.Version.HeadRefOID,
		GitDir: gitDir, Diff: filepath.Join(dir, "pr.diff"), Metadata: filepath.Join(dir, "pr.json")}, nil
}

func writePRPointer(key, value string) error {
	f, err := os.CreateTemp(prCacheRoot(), ".latest-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(value)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), prAlias(key))
}

func readPRPointer(key string) (string, error) {
	b, err := os.ReadFile(prAlias(key))
	if os.IsNotExist(err) {
		return "", fmt.Errorf("no cached PR for this selector; run critty pr fetch first")
	}
	return string(b), err
}

func prSnapshotID(meta []byte, diff string) string {
	hash := sha256.New()
	hash.Write(meta)
	hash.Write([]byte{0})
	io.WriteString(hash, diff)
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func validSnapshotID(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func loadFetchedPR(args []string) (github.PullRequest, error) {
	var pr github.PullRequest
	var id string
	if len(args) == 1 && validSnapshotID(args[0]) {
		id = strings.ToLower(args[0])
	} else {
		selector, err := prSelector(args)
		if err != nil {
			return pr, err
		}
		if _, err := github.ParseRef(selector); err != nil {
			selector, err = readPRPointer(selector)
			if err != nil {
				return pr, err
			}
		}
		id, err = readPRPointer(selector)
		if err != nil {
			return pr, err
		}
		if !validSnapshotID(id) {
			return pr, fmt.Errorf("invalid cached snapshot ID; run critty pr fetch again")
		}
	}
	dir := filepath.Join(prCacheRoot(), id)
	data, err := os.ReadFile(filepath.Join(dir, "pr.json"))
	if err != nil {
		return pr, fmt.Errorf("reading fetched PR (run critty pr fetch to refresh): %w", err)
	}
	if err := json.Unmarshal(data, &pr); err != nil {
		return pr, err
	}
	if ref, err := github.ParseRef(pr.Snapshot.Ref.URL()); err != nil || ref != pr.Snapshot.Ref {
		return pr, fmt.Errorf("invalid fetched PR reference")
	}
	f, err := os.Open(filepath.Join(dir, "pr.diff"))
	if err != nil {
		return pr, err
	}
	defer f.Close()
	pr.Patch, err = git.ParseRemotePatch(f)
	if err != nil {
		return pr, err
	}
	if prSnapshotID(data, pr.Patch.Raw) != id {
		return pr, fmt.Errorf("cached PR snapshot changed; run critty pr fetch again")
	}
	pr.Overview.Files = len(pr.Patch.Files)
	return pr, nil
}
