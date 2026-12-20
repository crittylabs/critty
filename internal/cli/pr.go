package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/ipc"
	"github.com/crittylabs/critty/v4/internal/review"
)

func newPRCommand(client github.Client) *cobra.Command {
	var noFetch bool
	open := &cobra.Command{
		Use:   "review [number | URL | snapshot]",
		Short: "Review a GitHub pull request in the terminal",
		Long: "Open a saved review of a github.com pull request using the account authenticated in gh. " +
			"With no argument, use the PR for the current branch. A PR URL works outside a checkout. " +
			"If the current directory has no matching Git remote, the terminal asks where to review. Use the current directory or choose another with Tab completion. When ghq is available, Critty offers an existing or new checkout. " +
			"Critty loads the diff, commits, PR and CI overviews, review comments, replies, and Viewed marks. " +
			"Choose Exit in the TUI submission dialog to save a draft for later or discard your changes. " +
			"Choose Pending to save a draft on GitHub. A final verdict publishes the review and saved changes to GitHub. Use critty pr submit SESSION to publish a saved draft from the CLI.",
		PreRunE: validateScopeFlags,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return openPR(cmd.Context(), client, args, noFetch)
		},
	}

	shorthand := *open
	shorthand.Use = "pr [number | URL | snapshot]"
	shorthand.Long += "\n\ncritty pr [number | URL] is shorthand for critty pr review [number | URL]."

	for _, cmd := range []*cobra.Command{open, &shorthand} {
		addDocumentInputFlags(cmd)
		addFocusFlag(cmd)
		addTerminalRequestFlag(cmd)
		addWatchFlag(cmd)
		cmd.Flags().BoolVar(&noFetch, "no-fetch", false, "Open a previously fetched PR or snapshot ID without contacting GitHub")
	}

	var opts prSubmitOptions
	submit := &cobra.Command{
		Use:   "submit SESSION",
		Short: "Publish a saved GitHub review or sync Viewed and Resolve states",
		Long: "Publish the verdict and feedback saved by the TUI, along with saved Viewed and resolution changes. Use --event to override the saved verdict, or --viewed to sync Viewed marks and thread resolutions without publishing a review. " +
			"Use --dry-run to inspect the outgoing changes. " +
			"If the head or base changed, use critty pr refresh SESSION to compare drafts with the new diff.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return submitPR(cmd, client, args[0], opts)
		},
	}
	submit.Flags().StringVar(&opts.Event, "event", "", "override the saved review verdict: comment, approve, request-changes, or draft")
	submit.Flags().BoolVar(&opts.Viewed, "viewed", false, "sync local changes to GitHub's Viewed marks")
	submit.Flags().BoolVar(&opts.DryRun, "dry-run", false, "show outgoing changes without publishing")
	fetch := &cobra.Command{
		Use:   "fetch [number | URL]",
		Short: "Fetch a PR and its source for review without opening the TUI",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, result, err := fetchPR(cmd.Context(), client, args)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
		},
	}
	refresh := &cobra.Command{
		Use:   "refresh SESSION",
		Short: "Open the updated PR and compare saved drafts with its new diff",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return refreshPR(cmd.Context(), client, args[0])
		},
	}
	addDocumentInputFlags(refresh)
	addFocusFlag(refresh)
	addTerminalRequestFlag(refresh)
	addWatchFlag(refresh)
	shorthand.AddCommand(open, fetch, submit, refresh)
	return &shorthand
}

func init() {
	cmd := newPRCommand(github.NewClient())
	addHeaderFlags(cmd)
	for _, child := range cmd.Commands() {
		if child.Name() == "review" || child.Name() == "refresh" {
			addHeaderFlags(child)
		}
	}
	rootCmd.AddCommand(cmd)
}

func openPR(ctx context.Context, client github.Client, args []string, noFetch bool) error {
	open := func() error {
		var err error
		var pr github.PullRequest
		if noFetch {
			pr, err = loadFetchedPR(args)
		} else {
			pr, _, err = fetchPR(ctx, client, args)
		}
		if err != nil {
			return err
		}
		return openLoadedPR(pr, nil)
	}
	if len(args) != 1 {
		return open()
	}
	ref, err := github.ParseRef(args[0])
	if err != nil {
		return open()
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	dir, err := choosePRDirectory(ctx, cwd, ref, !noFetch)
	if err != nil || dir == "" {
		return err
	}
	return inPRDirectory(cwd, dir, open)
}

func openLoadedPR(pr github.PullRequest, transfer *prTransfer) error {
	cfg, err := loadCurrentReviewConfig()
	if err != nil {
		return err
	}
	sess, mode, err := createPRSession(cfg, pr, transfer)
	if err != nil {
		return err
	}
	return runReviewFlow(cfg, sess, mode)
}

func createPRSession(cfg *config.Config, pr github.PullRequest, transfer *prTransfer) (*review.Session, *reviewMode, error) {
	ref := pr.Snapshot.Ref
	overview, err := newPROverview(pr)
	if err != nil {
		return nil, nil, err
	}
	ci, err := newCIOverview(pr)
	if err != nil {
		return nil, nil, err
	}
	mode := &reviewMode{
		patch: pr.Patch, files: pr.Patch.Changes(), newPR: true,
		documents: []review.AttachedDocument{overview, ci}, replaceDocuments: true,
	}
	if transfer != nil {
		saved, err := transfer.source.LoadDocuments()
		if err != nil {
			return nil, nil, err
		}
		for _, doc := range saved.Documents {
			if !doc.Removed && doc.ID != prOverviewID && doc.ID != ciOverviewID && doc.ID != prDraftChangesID {
				mode.documents = append(mode.documents, doc)
			}
		}
		mode.documentsPrepared = transfer.reuseAttachments
	}
	if err := prepareDocuments(mode); err != nil {
		return nil, nil, err
	}
	if transfer != nil {
		report := transfer.document()
		mode.documents = append([]review.AttachedDocument{report}, mode.documents...)
		mode.focusPath = report.Path()
	}
	if err := resolveFocus(mode); err != nil {
		return nil, nil, err
	}
	if err := mode.validateTarget(); err != nil {
		return nil, nil, err
	}
	sess, err := openReviewSession(cfg, mode)
	if err != nil {
		return nil, nil, err
	}
	project := ref.Owner + "/" + ref.Repo
	topic := fmt.Sprintf("PR #%d", ref.Number)
	sess.Meta.Project, sess.Meta.Topic = &project, &topic
	if transfer != nil {
		if err := transfer.source.CopyPRAttachmentsTo(sess); err != nil {
			return nil, nil, errors.Join(err, sess.Clear())
		}
	}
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
		if transfer != nil {
			transfer.apply(s)
		}
		return nil
	}); err != nil {
		return nil, nil, errors.Join(err, sess.Clear())
	}
	fmt.Fprintln(os.Stderr, imported)
	return sess, mode, nil
}

func prCommitStore(ctx context.Context, workdir string, ref github.Ref) *git.RemoteCommits {
	store := &git.RemoteCommits{URL: prRepositoryURL(ref)}
	store.Dir = git.MatchingGitDir(ctx, workdir, ref.MatchesGitRemote)
	if store.Dir == "" {
		store.Dir = filepath.Join(workdir, prCommitCachePath(ref))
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
