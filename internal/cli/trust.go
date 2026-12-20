package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/tui"
)

var reviewTrusted, reviewUntrusted bool
var reviewTrustRoot string

func requestedReviewTrust() config.TrustStatus {
	if reviewTrusted {
		return config.Trusted
	}
	if reviewUntrusted {
		return config.Untrusted
	}
	return config.Unknown
}

func validateReviewTrustFlags(cmd *cobra.Command) error {
	if reviewTrusted && reviewUntrusted {
		return fmt.Errorf("--trusted and --untrusted are mutually exclusive")
	}
	if requestedReviewTrust() == config.Unknown {
		return nil
	}
	switch cmd {
	case rootCmd, viewCmd, reviewCmd, planCmd, resumeCmd, tuiCmd:
		return nil
	}
	if cmd.Name() == "pr" || cmd.Parent() != nil && cmd.Parent().Name() == "pr" && (cmd.Name() == "review" || cmd.Name() == "refresh") {
		return nil
	}
	return fmt.Errorf("--trusted and --untrusted require a viewer or review")
}

// Apply the command-line decision only to the initial project.  Later project
// loads in this process use their own effective trust, including UI changes.
func loadReviewProject(load func(config.TrustStatus) (*config.Config, error)) (*config.Config, error) {
	status := config.Unknown
	if reviewTrustRoot == "" {
		status = requestedReviewTrust()
	}
	cfg, err := load(status)
	if err == nil && status != config.Unknown {
		reviewTrustRoot = cfg.TrustRoot
	}
	return cfg, err
}

func loadCurrentReviewConfig() (*config.Config, error) {
	return loadReviewProject(config.LoadCurrentWithTrust)
}

func loadDirectoryReviewConfig(dir string) (*config.Config, error) {
	return loadReviewProject(func(status config.TrustStatus) (*config.Config, error) {
		return config.LoadForDirectoryWithTrust(dir, status)
	})
}

// The launcher's TUI process is part of the explicitly requested invocation.
// Pass the flag only for the project to which it was originally applied.
func reviewTrustLaunchFlag(cfg *config.Config) string {
	if reviewTrustRoot == "" || reviewTrustRoot != cfg.TrustRoot {
		return ""
	}
	switch requestedReviewTrust() {
	case config.Trusted:
		return "--trusted"
	case config.Untrusted:
		return "--untrusted"
	}
	return ""
}

func init() {
	var show, reset bool
	trust := &cobra.Command{
		Use:   "trust [DIR]",
		Short: "Choose whether to trust a project or show its status",
		Long: `Choose whether to trust the project containing DIR (default: current
directory).  The decision is saved for the physical project root.
Use --show to check its status or critty untrust [DIR] to revoke trust.

With trust_codex, trust_claude or trust_mise enabled, Critty can inherit
trust from the corresponding tool unless you saved a Critty decision.
Use --reset to remove that decision and return to automatic detection.
This never changes the other tools' settings.
Reopen existing viewers and reviews after changing this decision.`,
	}
	trust.Flags().BoolVar(&show, "show", false, "show the trust status without changing it")
	trust.Flags().BoolVar(&reset, "reset", false, "forget the saved Critty decision for this project")
	trust.MarkFlagsMutuallyExclusive("show", "reset")
	untrust := &cobra.Command{
		Use:   "untrust [DIR]",
		Short: "Mark the project containing DIR or the current directory as untrusted",
	}
	run := func(cmd *cobra.Command, args []string) error {
		dir := "."
		if len(args) > 0 {
			dir = args[0]
			info, err := os.Stat(dir)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return fmt.Errorf("not a directory: %s", dir)
			}
		}
		root, err := config.LoadTrustRoot(dir)
		if err != nil {
			return err
		}
		decision := config.Unknown
		switch {
		case reset:
			if err := config.ResetProjectTrust(root); err != nil {
				return err
			}
		case cmd == untrust:
			decision = config.Untrusted
		case !show:
			tty, err := openReviewTerminal()
			if err != nil {
				return fmt.Errorf("trust requires an interactive terminal: %w", err)
			}
			defer tty.Close()
			cfg, err := config.Load("")
			if err != nil {
				return err
			}
			decision, err = tui.ChooseProjectTrust(cmd.Context(), tty, root, cfg, tmuxColorOptions(tty)...)
			if err != nil {
				return err
			}
		}
		if decision != config.Unknown {
			if err := config.SetProjectTrust(root, decision); err != nil {
				return err
			}
		}
		status, err := config.LookupProjectTrust(root)
		if err != nil {
			return err
		}
		if status.ProbeError != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "critty:", status.ProbeError)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), formatProjectTrust(status, root))
		return err
	}
	for _, cmd := range []*cobra.Command{trust, untrust} {
		cmd.Args = cobra.MaximumNArgs(1)
		cmd.ValidArgsFunction = cobra.FixedCompletions(nil, cobra.ShellCompDirectiveFilterDirs)
		cmd.RunE = run
	}
	rootCmd.AddCommand(trust, untrust)
}

func formatProjectTrust(decision config.TrustDecision, root string) string {
	line := fmt.Sprintf("%s: %q", decision.Status, root)
	if decision.Source != "" {
		line += " (" + decision.Source + ")"
	}
	return line
}
