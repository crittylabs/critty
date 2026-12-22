package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v4/internal/config"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/nerdfont"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/tui"
)

var reviewDemo bool
var viewRequireTrust bool

var viewCmd = &cobra.Command{
	Use:     "view [file[:LINE[:COLUMN]] | directory]",
	Short:   "View changes or a document without reviewing or saving",
	Long:    "View Git changes, a document, a directory, a supplied diff, or attachments.  Use --launcher to choose a pane or window.  Otherwise, use the current terminal when available.  Without a terminal, try configured launchers, then mux and desktop-terminal.  A directory sets the root of Files and Search.  Use --focus PATH to expand a folder or open a file under that root.  Press C-x C-q to switch a directory view to a saved tree review.  When you open a file directly, Critty resolves symbolic links and starts Files at the target's parent directory's project root.  Git worktree directories without tracked files form independent projects, with markers recognized up to the first tracked ancestor.  Outside Git, Files falls back to your home directory or the filesystem root when no marker exists.  Follow local file and heading links, and use Back/Forward to restore reading positions.  Web links open in the browser; unsupported files offer to open externally.  " + documentPositionHelp,
	Args:    validateReviewInputArgs,
	PreRunE: validateScopeFlags,
	RunE:    func(_ *cobra.Command, args []string) error { return runReviewInput(args, true) },
}

func defaultFileView(args []string) bool {
	// --diff FILE leaves FILE positional because --diff also accepts stdin.
	return rootSession == "" && reviewDiff == "" && !reviewCode && len(args) > 0
}

// Resolve the file before loading project configuration or launching a child
// process, so the selected project and file agree even through a symlink.
func resolveViewFile(args []string) ([]string, error) {
	file, line, column, err := documentFocus(args)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if info, statErr := os.Lstat(abs); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return args, nil // a dangling or cyclic link can still be inspected
		}
		if os.IsNotExist(err) {
			return args, nil // preserve normal input validation errors
		}
		return nil, err
	}
	if path == abs {
		return args, nil
	}
	args = []string{path}
	if line > 0 {
		position := "+" + strconv.Itoa(line)
		if column > 0 {
			position += ":" + strconv.Itoa(column)
		}
		args = append(args, position)
	}
	return args, nil
}

func transientReview(cmd *cobra.Command, args []string) bool {
	return cmd == viewCmd || reviewDemo || cmd == rootCmd && defaultFileView(args)
}

func validateTransientFlags(cmd *cobra.Command) error {
	mode := "view"
	if reviewDemo {
		mode = "--demo"
	}
	if reviewDemo && cmd.Flags().Changed("launcher") {
		return fmt.Errorf("--demo cannot be combined with --launcher")
	}
	for _, name := range []string{"session", "task", "result", "summary", "terminal-request", "clear-attachments"} {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("%s cannot be combined with --%s", mode, name)
		}
	}
	return nil
}

// Transient modes share input validation but never create a review session.
func runTransientReview(cfg *config.Config, mode *reviewMode, args []string) (result error) {
	if err := resolveFocus(mode); err != nil {
		return err
	}
	applyRebootFocus(mode)
	pins, err := viewPins(mode)
	if err != nil {
		return err
	}
	// A pipe supplying a diff does not prevent using the controlling terminal.
	var tty *os.File
	if tui.InteractiveTerminal() {
		tty, err = openReviewTerminal()
	}
	if tty != nil {
		defer tty.Close()
	}
	if !reviewDemo && os.Getenv("CRITTY_VIEW_CHILD") != "1" && (len(reviewLauncherNames) > 0 || tty == nil) {
		mode.trustFlag = reviewTrustLaunchFlag(cfg)
		return launchView(mode, args, slices.Concat(reviewLauncherNames, cfg.Launchers))
	}
	if err != nil {
		return fmt.Errorf("this mode requires a foreground terminal: %w", err)
	}
	if tty == nil {
		return fmt.Errorf("this mode requires an interactive foreground terminal")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var browserPath, browserRoot, branch, gitProject string
	projectRoot := cfg.ProjectRoot
	if !mode.code() && !reviewDemo && (mode.docDirectory || len(mode.documents) == 0 || len(viewPinPaths) != 0) {
		var err error
		browserPath, err = filepath.Abs(mode.docPath)
		if err != nil {
			return err
		}
		browserRoot, _ = tui.FindFileBrowserRoot(browserPath, mode.docDirectory, cfg.RootMarkers)
		if mode.focusDir != "" {
			browserPath = mode.focusDir
		}
	}
	if gitRoot, _ := config.ProjectMarker(projectRoot, nil); gitRoot {
		gitProject = reviewGitProject(projectRoot)
		branch, _ = gitpkg.CurrentBranchAt(projectRoot)
	}
	project := reviewProjectName
	if !headerFlagSpecified("project") {
		project = gitProject
		if project == "" && projectRoot != "" {
			project = filepath.Base(projectRoot)
		}
	}
	appCfg := tui.AppConfig{
		MaxFrontmatterLines: configuredFrontmatterLines(cfg),

		MaxWrapWidth:     configuredWrapWidth(cfg),
		LineNumbers:      cfg.LineNumbers,
		SmartCase:        cfg.SmartCase,
		RootMarkers:      cfg.RootMarkers,
		Applications:     cfg.ApplicationBindings,
		Syntax:           cfg.SyntaxRules,
		NerdFonts:        nerdfont.Detect(cfg.NerdFonts).Supported,
		MathRaTeX:        cfg.MathRaTeX,
		MermaidMerman:    cfg.MermaidMerman,
		MermaidMmdr:      cfg.MermaidMmdr,
		MermaidFonts:     cfg.MermaidFonts,
		RemoteImageHosts: cfg.RemoteImageHosts,
		Branch:           branch,
		HideBranch:       headerFlagSpecified("topic") && reviewTopic == "",
		Context:          ctx,
		Watch:            reviewWatch,
		Documents:        slices.Concat(mode.documents, pins),
		Project:          project,
		GitProject:       gitProject,
		Topic:            reviewTopic,
		Version:          versionString(),
		ReadOnly:         !reviewDemo,
		SearchHistory:    searchHistoryStore(cfg.ProjectRoot, nil),
		Answers:          answersMode,
		Author:           cfg.Author,
		Split:            cfg.Split,
		Staged:           mode.staged,
		Source:           mode.source,
		Patch:            mode.patch,
		FocusPath:        mode.focusPath,
		FocusLine:        mode.focusLine,
		FocusColumn:      mode.focusColumn,
		RebootDefault:    defaultRebootExecutable,
		Reboot:           resolveRebootExecutable,

		RemoteImageCacheMaxBytes: cfg.RemoteImageCacheMaxBytes,
	}
	if reviewDemo {
		appCfg.Session = review.NewMemorySession()
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		appCfg.Session.Meta.CWD = cwd
		defer func() { result = errors.Join(result, appCfg.Session.Close()) }()
		if err := appCfg.Session.ReplaceDocuments(mode.documents); err != nil {
			return err
		}
	}
	if !mode.code() && !reviewDemo {
		appCfg.MarkdownFilters = cfg.MarkdownFilters
	}
	var model tui.AppModel
	switch {
	case mode.code():
		model = tui.NewCodeReviewApp(mode.files, mode.ref, appCfg)
	case browserPath != "":
		model = tui.NewFileBrowser(browserPath, browserRoot, mode.docDirectory, appCfg)
	default:
		model = tui.NewApp(mode.docPath, appCfg)
	}
	if reviewWatch && !model.CanWatch() {
		return fmt.Errorf("--watch requires a live document, Git scope, or file-backed attachment")
	}
	options := append([]tea.ProgramOption{tea.WithInput(tty), tea.WithOutput(tty)}, tmuxColorOptions(tty)...)
	withTrust := tui.WithProjectTrust
	if viewRequireTrust {
		withTrust = tui.WithRequiredProjectTrust
	}
	final, err := tea.NewProgram(withTrust(model, cfg.TrustRoot, cfg.MarkdownFilters), options...).Run()
	_, _ = io.WriteString(tty, tui.ReleaseImages(final))
	if reviewDemo {
		_, _ = io.WriteString(tty, tui.ProgramStatusClear())
	}
	if err != nil {
		return err
	}
	if reboot := requestedReboot(final); reboot.Executable != "" {
		cancel()
		if reviewDemo {
			if err := appCfg.Session.Close(); err != nil {
				return err
			}
		}
		return rebootViewer(cfg, mode, args, reboot)
	}
	if app, ok := final.(interface{ TreeReviewRequest() tui.TreeReviewStart }); ok {
		if start := app.TreeReviewRequest(); start.Root != "" {
			cancel()
			return withReviewDirectory(start.Root, nil, func([]string) error {
				oldFocus := reviewFocus
				reviewFocus = ""
				defer func() { reviewFocus = oldFocus }()
				return runTreeReview(&reviewMode{tree: true, docDirectory: true, docPath: ".",
					treePins: start.Pins, focusPath: start.Path, focusLine: start.Line, launch: &launchSummary{Launcher: "foreground"}})
			})
		}
	}
	return nil
}

func init() {
	rootCmd.AddCommand(viewCmd)
	viewCmd.Flags().StringVar(&reviewScope, "scope", "", "scope: all, staged, unstaged, COMMIT, A..B, or A...B (COMMIT compares with its first parent)")
	viewCmd.Flags().BoolVar(&reviewStaged, "staged", false, "view only changes staged in the index")
	viewCmd.Flags().BoolVar(&reviewUnstaged, "unstaged", false, "view unstaged and untracked changes")
	viewCmd.Flags().BoolVar(&viewRequireTrust, "require-trust", false, "open the viewer only for a trusted project")
	if err := viewCmd.Flags().MarkHidden("require-trust"); err != nil {
		panic(err)
	}
	addDiffFlag(viewCmd)
	addFocusFlag(viewCmd)
	addViewPinFlag(viewCmd)
	addWatchFlag(viewCmd)
	addHeaderFlags(viewCmd)
	addDocumentInputFlags(viewCmd)
	reviewCmd.Flags().BoolVar(&reviewDemo, "demo", false, "try a review in the current terminal without saving")
	if err := reviewCmd.Flags().MarkHidden("demo"); err != nil {
		panic(err)
	}
}
