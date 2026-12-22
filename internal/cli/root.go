package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/crittylabs/critty/v4/internal/ipc"
	"github.com/crittylabs/critty/v4/internal/migration"
	"github.com/crittylabs/critty/v4/internal/review"
)

var rootSession string
var maxFrontmatterLines int
var maxFrontmatterLinesFlag *pflag.Flag
var maxWrapWidth int
var maxWrapWidthFlag *pflag.Flag

var rootCmd = &cobra.Command{
	Use:     "critty [file[:LINE[:COLUMN]] | directory]",
	Version: versionString(),
	Short:   "Review code, make choices, and approve actions with your coding agent",
	Long: "Critty is a terminal UI for reviewing code and documents, making choices, " +
		"and approving actions with your coding agent. " +
		"Leave inline feedback, choose between alternatives, and authorize specific actions, " +
		"with or without a code diff. " +
		"It provides an interactive TUI for humans and scriptable CLI commands for agents.\n\n" +
		"Run `critty` to review the current git changes, `critty --staged` to review only the index, " +
		"`critty <file>` to view a document and browse its parent, `critty <directory>` to browse files, `critty review <file>` to review a document, " +
		"or `critty sessions resume <id>` to resume a saved review.  Use `critty view` for a read-only view without saving a session.  Use --launcher to open the viewer in a separate pane or window.\n\n" + documentPositionHelp,
	Args:              validateReviewInputArgs,
	ValidArgsFunction: completeRootFiles,
	SilenceUsage:      true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(viewPinPaths) != 0 && !defaultFileView(args) {
			return fmt.Errorf("--pin requires a file or directory browser")
		}
		if rootSession != "" {
			if reviewStaged || reviewUnstaged || reviewScope != "" {
				return fmt.Errorf("--session cannot be combined with --staged, --unstaged, or --scope")
			}
			return resumeReview(rootSession, args)
		}
		if defaultFileView(args) {
			return runReviewInput(args, true)
		}
		return runReview(args)
	},
}

func completeRootFiles(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		if len(args) == 1 && plusDocumentPosition(args[0]) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	// When no command matches, let the shell handle paths, quoting, and directories.
	commandNames := make(map[string]bool)
	matchingCommand := false
	for _, sub := range cmd.Commands() {
		commandNames[sub.Name()] = true
		for _, alias := range sub.Aliases {
			commandNames[alias] = true
		}
		if (sub.IsAvailableCommand() || sub.Name() == "help") && strings.HasPrefix(sub.Name(), toComplete) {
			matchingCommand = true
		}
	}
	if !matchingCommand {
		return nil, cobra.ShellCompDirectiveDefault
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		return nil, cobra.ShellCompDirectiveKeepOrder
	}
	var files []cobra.Completion
	directive := cobra.ShellCompDirectiveKeepOrder | cobra.ShellCompDirectiveNoFileComp
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasPrefix(name, toComplete) || strings.ContainsAny(name, "\t\r\n") {
			continue
		}
		directory := entry.IsDir()
		if entry.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(name)
			directory = err == nil && info.IsDir()
		}
		if directory {
			name += "/"
			// Keep directory candidates open for the next path component.
			directive |= cobra.ShellCompDirectiveNoSpace
		} else if commandNames[name] {
			name = "./" + name
		}
		files = append(files, name)
	}
	// Cobra appends these after its command candidates; preserve that order.
	return files, directive
}

// reconnectSession restores a saved review in its original working directory.
func reconnectSession(key string) error {
	sess, mode, err := loadReviewSession(key)
	if err != nil {
		return err
	}
	cfg, err := loadReviewConfig(mode)
	if err != nil {
		return err
	}
	if ipc.Alive(review.SocketPathFor(key)) {
		return fmt.Errorf("review %s is already active", key)
	}
	if rebootForeground {
		mode.launch = &launchSummary{Launcher: "foreground"}
		applyRebootFocus(mode)
	}
	return runReviewFlow(cfg, sess, mode)
}

func Execute() int {
	rebootOrigin = captureRebootOrigin(os.Args[0])
	preRun := rootCmd.PersistentPreRunE
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if err := validateReviewTrustFlags(cmd); err != nil {
			return err
		}
		reviewWatchExplicit = cmd.Flags().Changed("watch")
		if maxWrapWidth < 0 {
			return fmt.Errorf("--max-wrap-width must be nonnegative")
		}
		if transientReview(cmd, args) {
			if err := validateTransientFlags(cmd); err != nil {
				return err
			}
			if err := os.Setenv("GIT_OPTIONAL_LOCKS", "0"); err != nil {
				return err
			}
		} else if cmd.Name() != "doctor" && cmd.Name() != "trust" && cmd.Name() != "untrust" {
			if err := runStartupMigration(); err != nil {
				return err
			}
		}
		if preRun != nil {
			return preRun(cmd, args)
		}
		return nil
	}
	defer func() { rootCmd.PersistentPreRunE = preRun }()
	if err := rootCmd.Execute(); err != nil {
		return 1
	}
	return 0
}

func runStartupMigration() error {
	project, err := os.Getwd()
	if err != nil {
		return err
	}
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		project = strings.TrimSpace(string(out))
	}
	if err := migration.Run(project, os.Stderr); err != nil {
		return err
	}
	return nil
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&reviewTrusted, "trusted", false, "trust the opening project for this invocation")
	rootCmd.PersistentFlags().BoolVar(&reviewUntrusted, "untrusted", false, "restrict the opening project for this invocation")
	rootCmd.MarkFlagsMutuallyExclusive("trusted", "untrusted")
	rootCmd.PersistentFlags().IntVar(&maxFrontmatterLines, "max-frontmatter-lines", 5, "maximum compact Markdown frontmatter body lines (0 or negative: unlimited)")
	maxFrontmatterLinesFlag = rootCmd.PersistentFlags().Lookup("max-frontmatter-lines")
	rootCmd.PersistentFlags().IntVar(&maxWrapWidth, "max-wrap-width", 0, "maximum document text wrapping width in columns, excluding the gutter (0: unlimited)")
	maxWrapWidthFlag = rootCmd.PersistentFlags().Lookup("max-wrap-width")
	rootCmd.PreRunE = validateScopeFlags
	rootCmd.Flags().StringVar(&reviewScope, "scope", "", "review scope: all (default), staged, unstaged, COMMIT, A..B, or A...B (omitted B means HEAD; COMMIT compares with its first parent)")
	rootCmd.Flags().StringVar(&rootSession, "session", "", "resume a saved review session by ID")
	rootCmd.Flags().BoolVar(&reviewStaged, "staged", false, "review only changes staged in the index (alias for --scope=staged)")
	rootCmd.Flags().BoolVar(&reviewUnstaged, "unstaged", false, "review unstaged and untracked changes (alias for --scope=unstaged)")
	addDiffFlag(rootCmd)
	addFocusFlag(rootCmd)
	addViewPinFlag(rootCmd)
	addWatchFlag(rootCmd)
	addHeaderFlags(rootCmd)
	addAttachmentFlags(rootCmd)
}
