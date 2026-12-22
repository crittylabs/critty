package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/history"
	"github.com/crittylabs/critty/v4/internal/ipc"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/tui"
)

var reviewCode bool
var reviewStaged bool
var reviewUnstaged bool
var reviewDiff string
var reviewNull bool
var reviewScope string
var reviewTree bool
var reviewPins []string

// The following function variables allow tests to replace shell interactions
// without actually shelling out.
var runCommand = func(cmd *exec.Cmd) error {
	return cmd.Run()
}

var lookPath = exec.LookPath

var commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
	return cmd.Output()
}

var parentProcessID = os.Getppid

var inspectProcess = inspectParentProcess

var resolveExec = func() (string, error) {
	return resolveExecutable()
}

var reviewWatch, reviewWatchExplicit bool

func addWatchFlag(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&reviewWatch, "watch", false, "watch review sources for changes (PR default: pr_watch)")
}

var reviewCmd = &cobra.Command{
	Use:   "review [file[:LINE[:COLUMN]]]",
	Short: "Review Git changes, a document, or a directory tree",
	Long: `Open a review and block until the human finishes it.

With no file argument, reviews Git changes across the entire worktree (multi-file mode).
Git reviews apply diff.<driver>.textconv only for driver names or glob patterns
enabled in Critty's textconv_drivers setting.  Review lines then refer to the
converted UTF-8 text.
With a file argument, reviews that document in the project containing its parent directory.  ` + documentPositionHelp + `
With --diff[=FILE], reads a Git unified diff from a file or stdin (-), without
requiring a repository.  A file argument after --diff is also accepted.
With --null, reviews only attachments without requiring a repository.
Use --tree DIR to browse the live files in the specified directory and discuss them with AI.
Project markers and Git tracking determine its configuration and trust.
Use critty view for a read-only view without saving.

Inside a supported multiplexer the TUI opens in a dedicated pane or tab.
Outside a multiplexer it opens a new desktop terminal window when one is
available, and otherwise runs in the current terminal. Use --launcher to
change the order or select another launcher, such as mux or
custom:EXECUTABLE; see its flag help for the full list. This command blocks
until the reviewer approves or finishes with comments, printing the
resulting agent prompt on stdout and "approved: true|false" on stderr.`,
	Args: validateReviewInputArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runReview(args)
	},
}

// reviewMode describes what is being reviewed.
type reviewMode struct {
	documents         []review.AttachedDocument
	replaceDocuments  bool
	documentsPrepared bool
	docPath           string // non-empty for a document, browser, or plan
	docDirectory      bool
	tree              bool
	treePins          []string
	documentSnapshot  *review.SnapshotFile // fallback when the live document is unavailable
	historyFiles      map[string]review.SnapshotFile
	expectedBranch    string
	workspaceChanged  bool
	ref               string // diff base for code mode
	files             []git.FileChange
	staged            bool
	planSlug          string // non-empty for plan mode
	planFile          string // original plan path ("" when read from stdin)
	planContent       []byte // replacement plan input, saved after acquiring the run lock
	patch             *git.Patch
	sessionKey        string // exact saved session opened by the TUI
	viewScript        string // temporary entry point for a sessionless viewer
	trustFlag         string // explicit trust option for the launcher process
	source            *git.ReviewSource
	focusPath         string
	focusDir          string
	focusLine         int
	focusColumn       int
	terminal          reviewMultiplexerContext
	launch            *launchSummary
	newPR             bool
}

func (m *reviewMode) code() bool { return m.docPath == "" }

func (m *reviewMode) plan() bool { return m.planSlug != "" }

func (m *reviewMode) promptMode() string {
	if m.code() {
		return "diff"
	}
	return "files"
}

func (m *reviewMode) internalMode() string {
	switch {
	case m.tree:
		return "tree"
	case m.patch != nil:
		return "diff"
	case m.plan():
		return "plan"
	case m.code():
		return "git"
	default:
		return "files"
	}
}

// persistedCLIArgs returns the code-review scope arguments recorded in
// review.json.  BaseRef carries the resolved diff base; CliArgs distinguishes
// staged reviews, whose base is also HEAD, from full working-tree reviews.
func (m *reviewMode) persistedCLIArgs() []string {
	if !m.code() {
		return nil
	}
	if m.patch != nil {
		if len(m.patch.Files) == 0 {
			return []string{"--null"}
		}
		return []string{"--diff"}
	}
	if m.source != nil {
		if m.source.Scope == "range" {
			return []string{"--scope", m.source.Range}
		}
		return []string{"--scope", m.source.Scope}
	}
	if m.staged {
		return []string{"--staged"}
	}
	return nil
}

func runReview(args []string) error {
	return runReviewInput(args, false)
}

func runReviewInput(args []string, viewOnly bool) error {
	if !reviewTree && !reviewNull && reviewDiff == "" && (len(args) == 0 || reviewCode) {
		if root, err := git.WorktreeRoot(""); err == nil {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			if !sameSessionDirectory(cwd, root) {
				return withGitReviewDirectory(root, args, func(args []string) error {
					return runReviewInput(args, viewOnly)
				})
			}
		}
	}
	if reviewTree {
		if len(args) != 1 {
			return fmt.Errorf("--tree requires one directory")
		}
		if reviewDiff != "" || reviewScope != "" || reviewCode || reviewStaged || reviewUnstaged || reviewNull || reviewDemo {
			return fmt.Errorf("--tree requires a live directory and cannot be combined with a diff, scope, or demo")
		}
		mode := &reviewMode{tree: true, docDirectory: true, docPath: args[0]}
		for _, pin := range reviewPins {
			path, err := resolveBrowserPin(mode.docPath, pin)
			if err != nil {
				return err
			}
			if !slices.Contains(mode.treePins, path) {
				mode.treePins = append(mode.treePins, path)
			}
		}
		if err := prepareDocuments(mode); err != nil {
			return err
		}
		if err := resolveFocus(mode); err != nil {
			return err
		}
		oldFocus := reviewFocus
		reviewFocus = ""
		defer func() { reviewFocus = oldFocus }()
		return withReviewDirectory(args[0], nil, func([]string) error {
			mode.docPath = "."
			return runTreeReview(mode)
		})
	}
	if len(reviewPins) != 0 {
		return fmt.Errorf("--pin requires --tree")
	}
	if viewOnly && len(args) > 0 && !reviewCode && !reviewNull && reviewDiff == "" {
		var err error
		args, err = resolveViewFile(args)
		if err != nil {
			return err
		}
	}
	mode, err := resolveReviewMode(args)
	if err != nil {
		return err
	}
	if err := prepareDocuments(mode); err != nil {
		return err
	}
	if err := mode.validateTarget(); err != nil {
		return err
	}
	if mode.docDirectory && !viewOnly {
		return fmt.Errorf("pass a directory to the file viewer")
	}
	if mode.docDirectory && storyPath != "" {
		return fmt.Errorf("--story cannot be combined with a directory")
	}
	if err := validateWatchMode(mode); err != nil {
		return err
	}
	cfg, err := loadReviewConfig(mode)
	if err != nil {
		return err
	}

	if reviewDemo || viewOnly {
		return runTransientReview(cfg, mode, args)
	}

	sess, err := openReviewSession(cfg, mode)
	if err != nil {
		return err
	}

	return runReviewFlow(cfg, sess, mode)
}

func runTreeReview(mode *reviewMode) error {
	info, err := os.Stat(mode.docPath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("--tree requires a directory")
	}
	cfg, err := loadReviewConfig(mode)
	if err != nil {
		return err
	}
	if err := prepareDocuments(mode); err != nil {
		return err
	}
	sess, err := openReviewSession(cfg, mode)
	if err != nil {
		return err
	}
	return runReviewFlow(cfg, sess, mode)
}

// Documents and live directory reviews belong to the project containing the
// input. Git diff and plan reviews keep their invocation project.
func loadReviewConfig(mode *reviewMode) (*config.Config, error) {
	if mode.code() && (mode.patch == nil || len(mode.patch.Files) != 0) {
		return loadCurrentReviewConfig()
	}
	if mode.plan() || mode.code() {
		return loadDirectoryReviewConfig(".")
	}
	dir := mode.docPath
	if !mode.docDirectory {
		dir = filepath.Dir(dir)
	}
	return loadDirectoryReviewConfig(dir)
}

func validateWatchMode(mode *reviewMode) error {
	if !reviewWatch || mode.patch == nil && !mode.plan() && (mode.source == nil || mode.source.Scope != "range") {
		return nil
	}
	for _, d := range mode.documents {
		if !d.Removed && d.Source != "" {
			return nil
		}
	}
	return fmt.Errorf("--watch requires a live document, Git scope, or file-backed attachment")
}

type prReloadRequest struct {
	snapshot string
	watch    bool
}

func (r *prReloadRequest) Error() string { return "reload updated GitHub PR" }

func runReviewFlow(cfg *config.Config, sess *review.Session, mode *reviewMode) error {
	mode.trustFlag = reviewTrustLaunchFlag(cfg)
	for {
		err := runOneReview(cfg, sess, mode)
		request, ok := err.(*prReloadRequest)
		if !ok {
			return err
		}
		pr, err := loadFetchedPR([]string{request.snapshot})
		if err != nil {
			return err
		}
		var transfer *prTransfer
		err = withPRSession(sess.Key, func(source *review.Session, patch *git.Patch) error {
			var err error
			transfer, err = comparePRDrafts(source, patch, pr)
			return err
		})
		if err != nil {
			return err
		}
		// A focus supplied for the previous diff may no longer exist.
		transfer.reuseAttachments = true
		reviewFocus = ""
		reviewWatch, reviewWatchExplicit = request.watch, true
		terminal, launch := mode.terminal, mode.launch
		sess, mode, err = createPRSession(cfg, pr, transfer)
		if err != nil {
			return err
		}
		mode.terminal, mode.launch = terminal, launch
	}
}

func runOneReview(cfg *config.Config, sess *review.Session, mode *reviewMode) (result error) {
	if err := prepareDocuments(mode); err != nil {
		return err
	}
	if err := mode.validateTarget(); err != nil {
		return err
	}
	if sess.CJ.GitHub == nil {
		if err := validateWatchMode(mode); err != nil {
			return err
		}
	}
	if err := validateResultPath(mode, sess); err != nil {
		return err
	}
	if err := validateSummaryPath(mode, sess); err != nil {
		return err
	}
	if err := resolveFocus(mode); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(sess.Dir, "run.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return fmt.Errorf("review %s is already active", sess.Key)
	}
	defer func() {
		if err := lock.Unlock(); err != nil {
			fmt.Fprintf(os.Stderr, "critty: releasing review lock: %v\n", err)
		}
	}()
	fmt.Fprintf(os.Stderr, "Review session: %s\n", sess.Key)
	sock := review.SocketPathFor(sess.Key)
	if ipc.Alive(sock) {
		return fmt.Errorf("review %s is already active; stop it before resuming", sess.Key)
	}
	if sess.CJ.GitHub != nil && !mode.newPR {
		if imported, err := refreshPRComments(context.Background(), github.NewClient(), sess, mode.patch); err != nil {
			fmt.Fprintf(os.Stderr, "critty: warning: could not refresh GitHub review comments: %v\n", err)
		} else {
			fmt.Fprintln(os.Stderr, imported)
		}
	}
	applyHeaderFlags(sess)
	if err := saveReviewMode(sess, mode); err != nil {
		return err
	}
	store := history.New(sess.Meta.CWD)
	if reviewTask != "" {
		if err := store.Add(reviewTask, sess.Key); err != nil {
			return fmt.Errorf("review %s was saved but could not join task %s: %w; retry with history add before resuming this review", sess.Key, reviewTask, err)
		}
	}
	cfg, err = taskReviewConfig(cfg, sess)
	if err != nil {
		return err
	}

	warnHistory(os.Stderr, sess.Meta.CWD, cfg.History)
	for _, problem := range checkFinishPrompts(cfg.TrustRoot, sess, mode) {
		fmt.Fprintf(os.Stderr, "critty: warning: %v\n", problem)
	}

	var launcher *reviewLauncher
	if mode.launch == nil {
		var foreground bool
		launcher, foreground, err = resolveReviewLauncher(slices.Concat(reviewLauncherNames, cfg.Launchers), mode)
		if err != nil && !foreground {
			return err
		}
	} else if mode.launch.Launcher != "foreground" {
		// Reuse the resolved terminal. A terminal marker can only be consumed once.
		launcher, err = selectReviewLauncher([]string{mode.launch.Launcher}, mode.terminal, mode)
		if err != nil {
			return err
		}
	}
	if launcher != nil {
		launch, err := launcher.open(mode)
		if err != nil {
			return fmt.Errorf("launcher %s open: %w", launcher.name, err)
		}
		defer launch.restoreFocus()
		defer func() {
			if err := launch.close(); err != nil {
				result = errors.Join(result, err)
			}
		}()
		if err := ipc.WaitAlive(sock, 15*time.Second); err != nil {
			return fmt.Errorf("launcher %s startup: %w", launcher.name, err)
		}
		fmt.Fprintf(os.Stderr, "launcher: %s\n", launcher.name)
		mode.launch.Launcher = launcher.name
		return runReviewCycle(cfg, sess, sock, mode)
	}

	if tui.InteractiveTerminal() && (term.IsTerminal(int(os.Stdin.Fd())) || mode.patch != nil || mode.tree) {
		fmt.Fprintln(os.Stderr, "launcher: foreground")
		mode.launch.Launcher = "foreground"
		payload, err := runTUISession(cfg, sess, mode, false)
		if err != nil {
			return err
		}
		if payload == nil {
			fmt.Fprintln(os.Stderr, "approved: false")
			return fmt.Errorf("review ended without finishing")
		}
		return finishReviewFlow(cfg, sess, mode, payload)
	}

	return withCodexWrapperHint(fmt.Errorf("%w; no terminal to open the TUI in; run inside a supported multiplexer, or have the reviewer run `critty%s` in a terminal", err, reviewArgSuffix(mode)))
}

func reviewArgSuffix(mode *reviewMode) string {
	if mode.tree {
		return " review --tree " + shellEscape(mode.docPath)
	}
	if mode.source != nil {
		args := mode.persistedCLIArgs()
		return " " + args[0] + " " + shellEscape(args[1])
	}
	if mode.code() {
		if mode.staged {
			return " --staged"
		}
		return ""
	}
	return " " + shellEscape(mode.docPath)
}

// resolveReviewMode classifies the arguments and, for code mode, detects
// the changed files up front so failures surface before any TUI spawns.
func resolveReviewMode(args []string) (*reviewMode, error) {
	if reviewNull {
		if reviewDiff != "" || reviewScope != "" || reviewStaged || reviewUnstaged || reviewCode || len(args) > 0 {
			return nil, fmt.Errorf("--null cannot be combined with --diff, --scope, --code, --staged, --unstaged, or a file argument")
		}
		return &reviewMode{patch: &git.Patch{}}, nil
	}
	if reviewDiff != "" {
		if reviewScope != "" || reviewStaged || reviewUnstaged || reviewCode {
			return nil, fmt.Errorf("--diff cannot be combined with --scope, --code, --staged, or --unstaged")
		}
		input := reviewDiff
		if len(args) > 0 {
			if input != "-" || len(args) > 1 {
				return nil, fmt.Errorf("--diff accepts only one input file")
			}
			input = args[0]
		}
		patch, err := readDiff(input)
		if err != nil {
			return nil, err
		}
		return &reviewMode{patch: patch, files: patch.Changes()}, nil
	}
	if (reviewStaged || reviewUnstaged || reviewScope != "") && len(args) > 0 {
		return nil, fmt.Errorf("--scope, --staged, and --unstaged are only valid for code review")
	}
	if len(args) > 0 && !reviewCode {
		filePath, line, column, err := documentFocus(args)
		if err != nil {
			return nil, err
		}
		directory, err := validateDocumentPath(filePath, line)
		if err != nil {
			return nil, err
		}
		mode := &reviewMode{docPath: filePath, docDirectory: directory}
		if line > 0 {
			mode.focusPath, mode.focusLine, mode.focusColumn = filePath, line, column
		}
		return mode, nil
	}

	if !git.IsGitRepo() {
		return nil, fmt.Errorf("code review requires a git repository (pass a file argument to review a document)")
	}

	return resolveCodeScope()
}

func (m *reviewMode) validateTarget() error {
	if m.patch == nil || len(m.files) > 0 {
		return nil
	}
	for _, d := range m.documents {
		if !d.Removed {
			return nil
		}
	}
	return fmt.Errorf("empty diff requires --attachment")
}

func openReviewSession(cfg *config.Config, mode *reviewMode) (*review.Session, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	args := mode.persistedCLIArgs()
	if !mode.code() {
		args = []string{review.NormalizePath(mode.docPath)}
	}
	branch, _ := git.CurrentBranch()
	sess, err := review.NewSession(cfg.Output, review.SessionEntry{CWD: cwd, Branch: branch, Args: args, Mode: mode.internalMode()})
	if err != nil {
		return nil, err
	}
	if err := saveReviewMode(sess, mode); err != nil {
		return nil, err
	}
	return sess, nil
}

func saveReviewMode(sess *review.Session, mode *reviewMode) error {
	if mode.source != nil && mode.source.Scope == "range" {
		sess.Meta.HeadRef = mode.source.Head
	}
	if sess.Meta.GitCommonDir == "" {
		sess.Meta.GitCommonDir = reviewGitCommonDir(sess.Meta.CWD)
	}
	mode.sessionKey = sess.Key
	if mode.replaceDocuments {
		if err := sess.ReplaceDocuments(mode.documents); err != nil {
			return err
		}
		mode.replaceDocuments = false
	}
	if answersMode || noAnswersMode {
		if err := sess.SetAnswerMode(answersMode); err != nil {
			return err
		}
	}
	if mode.planContent != nil {
		if _, err := review.SavePlanVersionAt(filepath.Dir(mode.docPath), mode.planContent); err != nil {
			return err
		}
		mode.planContent = nil
	}
	if mode.patch != nil {
		if err := sess.SaveDiff(mode.patch); err != nil {
			return err
		}
	}
	return sess.Update(func(s *review.Session) error {
		if len(mode.treePins) != 0 {
			s.CJ.RoundState.TreePins = nil
			for _, path := range mode.treePins {
				s.CJ.RoundState.TreePins = append(s.CJ.RoundState.TreePins, review.NormalizePath(path))
			}
		}
		if mode.source != nil && (mode.workspaceChanged && mode.source.Scope != "range" || s.CJ.BaseRef != "" && mode.ref != s.CJ.BaseRef) {
			for path, file := range s.CJ.Files {
				for i := range file.Comments {
					if file.Comments[i].Side == "old" {
						file.Comments[i].Drifted = true
					}
				}
				s.CJ.Files[path] = file
			}
		}
		s.CJ.BaseRef = mode.ref
		s.CJ.CliArgs = s.Meta.Args
		s.CJ.Branch = s.Meta.Branch
		if mode.plan() {
			s.CJ.CliArgs = []string{"plan", "--name", mode.planSlug, mode.planFile}
		}
		for _, f := range mode.files {
			s.SetFileComments(f.Path, f.ReviewStatus(), s.FileComments(f.Path))
		}
		return nil
	})
}

// runReviewCycle blocks on the session socket until the reviewer finishes,
// then prints the agent-facing result and applies approval cleanup.
func runReviewCycle(cfg *config.Config, sess *review.Session, sock string, mode *reviewMode) error {
	payload, err := ipc.ReviewCycle(sock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "approved: false")
		return err
	}
	if payload.CleanupOnApprove != nil {
		updated := *cfg
		updated.CleanupOnApprove = *payload.CleanupOnApprove
		cfg = &updated
	}
	return finishReviewFlow(cfg, sess, mode, payload)
}

func finishReviewFlow(cfg *config.Config, sess *review.Session, mode *reviewMode, payload *ipc.FinishPayload) error {
	switch tui.DraftExit(payload.Type) {
	case tui.DraftReloaded:
		if sess.CJ.GitHub == nil || !validSnapshotID(payload.PRSnapshot) {
			return fmt.Errorf("invalid PR reload result")
		}
		return &prReloadRequest{snapshot: payload.PRSnapshot, watch: payload.PRWatch}
	case tui.DraftAskedAI:
		var batch strings.Builder
		for _, q := range payload.AIQuestions {
			fmt.Fprintf(&batch, "Ask AI: %s", q.ThreadID)
			if q.ReplyID != "" {
				fmt.Fprintf(&batch, " (reply %s)", q.ReplyID)
			}
			batch.WriteByte('\n')
		}
		_, err := fmt.Fprintf(os.Stderr, "%sReview session: %s\nRead the queued messages with `critty comments --session %s --json --all`. Answer each question in its local thread, then resume with `critty sessions resume %s`.\napproved: false\n", batch.String(), sess.Key, sess.Key, sess.Key)
		return err
	case tui.DraftSavePending:
		saved, err := review.OpenSessionAt(sess.Key, sess.Dir)
		if err == nil {
			err = submitPRSession(context.Background(), github.NewClient(), saved, mode.patch, prSubmitOptions{Event: "draft"}, os.Stderr)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Review session: %s\napproved: false\n", sess.Key)
			return fmt.Errorf("local PR draft saved; retry with `critty pr submit %s --event draft`: %w", sess.Key, err)
		}
		fallthrough
	case tui.DraftSaved:
		_, err := fmt.Fprintf(os.Stderr, "PR draft saved. Resume with `critty sessions resume %s`.\nReview session: %s\napproved: false\n", sess.Key, sess.Key)
		return err
	case tui.DraftDiscarded:
		if mode.newPR {
			if err := sess.DiscardInitialPR(); err != nil {
				return fmt.Errorf("discarding new PR review: %w", err)
			}
		}
		_, err := fmt.Fprint(os.Stderr, "PR review changes discarded.\napproved: false\n")
		return err
	}
	if sess.CJ.GitHub != nil {
		if err := publishFinishedPR(context.Background(), github.NewClient(), sess, mode.patch, os.Stderr); err != nil {
			fmt.Fprintf(os.Stderr, "Review session: %s\napproved: false\n", sess.Key)
			return fmt.Errorf("GitHub submission failed; local review saved. Retry with `critty pr submit %s`: %w", sess.Key, err)
		}
	}
	if mode.tree {
		if err := validateSummaryPath(mode, sess); err != nil {
			return err
		}
		if err := validateResultPath(mode, sess); err != nil {
			return err
		}
	}
	if err := printFinish(payload, sess, mode.launch); err != nil {
		return err
	}
	if payload.Approved && !mode.tree {
		cleanupOnApprove(cfg, sess)
	}
	return nil
}

func treeContinuation(key string) string {
	return "Prompt your AI with this to continue: /critty-tree-review " + key
}

// The launching process still holds the session's run lock while publishing.
func publishFinishedPR(ctx context.Context, client github.Client, sess *review.Session, patch *git.Patch, out io.Writer) error {
	saved, err := review.OpenSessionAt(sess.Key, sess.Dir)
	if err != nil {
		return err
	}
	if saved.CJ.GitHub == nil || !saved.CJ.RoundState.Finished {
		return fmt.Errorf("the completed GitHub review could not be loaded")
	}
	return submitPRSession(ctx, client, saved, patch, prSubmitOptions{}, out)
}

// printFinish writes the agent contract: the rendered prompt on stdout and
// the approval verdict on stderr.
func printFinish(payload *ipc.FinishPayload, sess *review.Session, launch *launchSummary) error {
	if resultPath != "" {
		if payload.Result == nil {
			return fmt.Errorf("--result requires an interactive attachment form")
		}
		mode := &reviewMode{}
		for _, d := range payload.Result.Documents {
			mode.documents = append(mode.documents, d.AttachedDocument)
		}
		for path := range payload.Result.Input.Files {
			mode.files = append(mode.files, git.FileChange{Path: path})
		}
		if err := validateResultPath(mode, sess); err != nil {
			return err
		}
		if err := review.WriteJSON(resultPath, payload.Result); err != nil {
			return fmt.Errorf("saving form result: %w", err)
		}
	}
	if summaryPath != "" {
		if err := writeFinishSummary(payload, sess, launch); err != nil {
			return fmt.Errorf("saving finish summary: %w", err)
		}
	}
	// The GitHub operations are reported by the publisher. Keep full feedback
	// available in the saved session and the optional structured summary.
	if payload.Prompt != "" && (sess.CJ.GitHub == nil || payload.Result != nil) {
		if _, err := fmt.Fprintln(os.Stdout, payload.Prompt); err != nil {
			return err
		}
	}
	if sess.CJ.GitHub != nil {
		if _, err := fmt.Fprintf(os.Stderr, "Review session: %s\n", sess.Key); err != nil {
			return err
		}
	}
	if payload.Verdict.Valid() {
		if _, err := fmt.Fprintf(os.Stderr, "verdict: %s\n", payload.Verdict); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(os.Stderr, "approved: %t\n", payload.Approved)
	return err
}

func cleanupOnApprove(cfg *config.Config, sess *review.Session) {
	if !cfg.CleanupOnApprove || sess.CJ.GitHub != nil || sess.HasAttachments() {
		return
	}
	forms, err := sess.LoadForms()
	if err != nil || forms.HasForms() {
		return
	}
	if err := sess.Clear(); err != nil {
		fmt.Fprintf(os.Stderr, "critty: warning: could not clean up review: %v\n", err)
	}
}

// buildTUICommand builds the shell command that runs the TUI inside a pane
// of host, the multiplexer named in the TUI's top bar.
func buildTUICommand(mode *reviewMode, host string) (string, error) {
	crittyBin, err := resolveExec()
	if err != nil {
		return "", fmt.Errorf("resolving critty binary path: %w", err)
	}

	// Multiplexer panes inherit their host's environment, not necessarily the
	// caller's, so pass through the variables that locate review state.
	// Codex tool calls may set NO_COLOR for plain-text output. Clear it in
	// launched reviews even when inherited from the multiplexer server.
	envPrefix := "env -u NO_COLOR CRITTY_HOST=" + shellEscape(host)
	if rebootOrigin != "" {
		envPrefix += " " + rebootOriginEnv + "=" + shellEscape(rebootOrigin)
	}
	for _, name := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		if val := os.Getenv(name); val != "" {
			envPrefix += " " + name + "=" + shellEscape(val)
		}
	}

	for _, entry := range config.AgentTrustEnvironment() {
		name, value, _ := strings.Cut(entry, "=")
		envPrefix += " " + name + "=" + shellEscape(value)
	}

	if mode.viewScript != "" {
		return envPrefix + " /bin/sh " + shellEscape(mode.viewScript) + " " + shellEscape(crittyBin), nil
	}
	if mode.sessionKey == "" {
		return "", fmt.Errorf("missing review session ID")
	}
	command := fmt.Sprintf("%s %s _tui --session %s", envPrefix, shellEscape(crittyBin), shellEscape(mode.sessionKey))
	if mode.trustFlag != "" {
		command += " " + mode.trustFlag
	}
	if maxFrontmatterLinesFlag.Changed {
		command += " --max-frontmatter-lines " + strconv.Itoa(maxFrontmatterLines)
	}
	if maxWrapWidthFlag.Changed {
		command += " --max-wrap-width " + strconv.Itoa(maxWrapWidth)
	}
	if reviewWatch {
		command += " --watch"
	} else if reviewWatchExplicit {
		command += " --watch=false"
	}
	if mode.focusPath != "" {
		command += " --focus-file " + shellEscape(mode.focusPath)
		if mode.focusLine > 0 {
			command += " --focus-line " + strconv.Itoa(mode.focusLine)
		}
		if mode.focusColumn > 0 {
			command += " --focus-column " + strconv.Itoa(mode.focusColumn)
		}
	} else if mode.tree && mode.focusDir != "" {
		command += " --focus-file " + shellEscape(mode.focusDir)
	}
	return command, nil
}

// resolveExecutable returns the absolute path to the currently running binary.
func resolveExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// shellEscape escapes a string for safe embedding in a POSIX shell command.
func shellEscape(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func init() {
	reviewCmd.PreRunE = validateScopeFlags
	reviewCmd.Flags().StringVar(&reviewScope, "scope", "", "review scope: all (default), staged, unstaged, COMMIT, A..B, or A...B (omitted B means HEAD; COMMIT compares with its first parent)")
	rootCmd.AddCommand(reviewCmd)
	reviewCmd.Flags().BoolVar(&reviewCode, "code", false, "review code changes (default when no file argument is given)")
	reviewCmd.Flags().BoolVar(&reviewTree, "tree", false, "discuss files in a directory using its live tree")
	reviewCmd.Flags().StringArrayVar(&reviewPins, "pin", nil, "pin a live file in a tree review (repeatable)")
	addDiffFlag(reviewCmd)
	addFocusFlag(reviewCmd)
	addWatchFlag(reviewCmd)
	addHeaderFlags(reviewCmd)
	addAttachmentFlags(reviewCmd)
	reviewCmd.Flags().BoolVar(&reviewStaged, "staged", false, "review only changes staged in the index (alias for --scope=staged)")
	reviewCmd.Flags().BoolVar(&reviewUnstaged, "unstaged", false, "review unstaged and untracked changes (alias for --scope=unstaged)")

	// Deprecated no-ops: blocking on a tmux split pane is now the default.
	var deprecatedDetach, deprecatedWait bool
	reviewCmd.Flags().BoolVar(&deprecatedDetach, "detach", false, "deprecated: no-op")
	reviewCmd.Flags().BoolVar(&deprecatedWait, "wait", false, "deprecated: no-op")
	for _, name := range []string{"detach", "wait"} {
		if err := reviewCmd.Flags().MarkHidden(name); err != nil {
			panic(err)
		}
	}
}

func configuredWrapWidth(cfg *config.Config) int {
	if maxWrapWidthFlag.Changed {
		return maxWrapWidth
	}
	return cfg.MaxWrapWidth
}

func configuredFrontmatterLines(cfg *config.Config) *int {
	if maxFrontmatterLinesFlag.Changed {
		return &maxFrontmatterLines
	}
	return &cfg.MaxFrontmatterLines
}
