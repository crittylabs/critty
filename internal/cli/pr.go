package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v2/internal/config"
	"github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/github"
	"github.com/crittylabs/critty/v2/internal/ipc"
	"github.com/crittylabs/critty/v2/internal/review"
)

func newPRCommand(client github.Client) *cobra.Command {
	open := &cobra.Command{
		Use:   "review [number | URL]",
		Short: "Review a GitHub pull request in the terminal",
		Long: "Open a saved review of a github.com pull request using the account authenticated in gh. " +
			"With no argument, use the PR for the current branch. A PR URL works outside a checkout. " +
			"Critty loads the diff, commits, PR and CI overviews, review comments, replies, and Viewed marks. " +
			"Choose Exit in the TUI submission dialog to save a draft for later or discard your changes. " +
			"Submit publishes the review and saved changes to GitHub. Use critty pr submit SESSION to publish a saved draft from the CLI.",
		PreRunE: validateScopeFlags,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return openPR(cmd.Context(), client, args)
		},
	}

	shorthand := *open
	shorthand.Use = "pr [number | URL]"
	shorthand.Long += "\n\ncritty pr [number | URL] is shorthand for critty pr review [number | URL]."

	for _, cmd := range []*cobra.Command{open, &shorthand} {
		addDocumentInputFlags(cmd)
		addFocusFlag(cmd)
	}

	var opts prSubmitOptions
	submit := &cobra.Command{
		Use:   "submit SESSION",
		Short: "Publish a saved GitHub review or sync Viewed and Resolve states",
		Long: "Publish the verdict and feedback saved by the TUI, along with saved Viewed and resolution changes. Use --event to override the saved verdict, or --viewed to sync Viewed marks and thread resolutions without publishing a review. " +
			"Use --dry-run to inspect the outgoing changes. " +
			"If the PR head or base changed, open a new review and check the saved draft against the new diff.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return submitPR(cmd, client, args[0], opts)
		},
	}
	submit.Flags().StringVar(&opts.Event, "event", "", "override the saved review verdict: comment, approve, or request-changes")
	submit.Flags().BoolVar(&opts.Viewed, "viewed", false, "sync local changes to GitHub's Viewed marks")
	submit.Flags().BoolVar(&opts.DryRun, "dry-run", false, "show outgoing changes without publishing")
	shorthand.AddCommand(open, submit)
	return &shorthand
}

func init() {
	cmd := newPRCommand(github.NewClient())
	addHeaderFlags(cmd)
	for _, child := range cmd.Commands() {
		if child.Name() == "review" {
			addHeaderFlags(child)
		}
	}
	rootCmd.AddCommand(cmd)
}

func openPR(ctx context.Context, client github.Client, args []string) error {
	fmt.Fprintln(os.Stderr, "Resolving GitHub pull request...")
	ref, err := client.Resolve(ctx, args)
	if err != nil {
		return err
	}
	cfg, err := config.LoadCurrent()
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Loading diff and metadata for %s...\n", ref.URL())
	pr, err := client.Load(ctx, ref)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Loading the PR commit list...")
	pr.Snapshot.Commits, err = client.Commits(ctx, pr.Snapshot)
	if err != nil {
		return fmt.Errorf("loading PR commits: %w", err)
	}
	overview, err := newPROverview(pr)
	if err != nil {
		return err
	}
	ci, err := newCIOverview(pr)
	if err != nil {
		return err
	}
	mode := &reviewMode{
		patch: pr.Patch, files: pr.Patch.Changes(), newPR: true,
		documents: []review.AttachedDocument{overview, ci}, replaceDocuments: true,
	}
	if err := prepareDocuments(mode); err != nil {
		return err
	}
	if err := resolveFocus(mode); err != nil {
		return err
	}
	if err := mode.validateTarget(); err != nil {
		return err
	}
	sess, err := openReviewSession(cfg, mode)
	if err != nil {
		return err
	}
	store := prCommitStore(ctx, sess, ref)
	fmt.Fprintf(os.Stderr, "Fetching %d PR commits into %s...\n", len(pr.Snapshot.Commits), store.Dir)
	if err := store.Prepare(ctx, pr.Snapshot.Commits); err != nil {
		return errors.Join(err, sess.Clear())
	}
	project := ref.Owner + "/" + ref.Repo
	topic := fmt.Sprintf("PR #%d", ref.Number)
	sess.Meta.Project, sess.Meta.Topic = &project, &topic
	var imported prImportSummary
	if err := sess.Update(func(s *review.Session) error {
		s.CJ.GitHub = &pr.Snapshot
		s.CJ.RoundState.Viewed = make(map[string]string)
		for path, viewed := range pr.Snapshot.Viewed {
			if viewed {
				s.CJ.RoundState.Viewed[path] = pr.Snapshot.ViewedRevision()
			}
		}
		imported = importPRComments(s, pr.Patch, pr.Comments, pr.Threads)
		return nil
	}); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, imported)
	return runReviewFlow(cfg, sess, mode)
}

func prCommitStore(ctx context.Context, sess *review.Session, ref github.Ref) *git.RemoteCommits {
	workdir := sess.Meta.WorkingDirectory()
	store := &git.RemoteCommits{URL: fmt.Sprintf("https://github.com/%s/%s.git", ref.Owner, ref.Repo)}
	store.Dir = git.MatchingGitDir(ctx, workdir, ref.MatchesGitRemote)
	if store.Dir == "" {
		store.Dir = filepath.Join(workdir, ".critty", "pr-commits", strings.ToLower(ref.Owner), strings.ToLower(ref.Repo)+".git")
		store.Standalone = true
	}
	return store
}

func withPRSession(key string, fn func(*review.Session, *git.Patch) error) (result error) {
	if !review.ValidSessionKey(key) {
		return fmt.Errorf("invalid session ID %q", key)
	}
	entry, err := review.ReadSessionEntry(key)
	if err != nil {
		return err
	}
	sess, err := review.OpenSessionFromEntry(*entry)
	if err != nil {
		return err
	}
	if sess.CJ.GitHub == nil {
		return fmt.Errorf("review %s is not a GitHub PR session", key)
	}
	lock := flock.New(filepath.Join(sess.Dir, "run.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return fmt.Errorf("review %s is active; finish or stop it before syncing with GitHub", key)
	}
	defer func() { result = errors.Join(result, lock.Unlock()) }()
	if ipc.Alive(review.SocketPathFor(key)) {
		return fmt.Errorf("review %s is still active", key)
	}
	sess, err = review.OpenSessionFromEntry(*entry)
	if err != nil {
		return err
	}
	if sess.CJ.GitHub == nil || entry.Mode != "diff" {
		return fmt.Errorf("review %s no longer has a GitHub PR snapshot", key)
	}
	snapshot := sess.CJ.GitHub
	if ref, err := github.ParseRef(snapshot.Ref.URL()); err != nil || ref != snapshot.Ref {
		return fmt.Errorf("review %s has an invalid GitHub PR reference", key)
	}
	patch, err := git.LoadPatch(sess.DiffPath())
	if err != nil {
		return err
	}
	return fn(sess, patch)
}
