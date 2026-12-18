package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v3/internal/config"
	"github.com/crittylabs/critty/v3/internal/tui"
)

func init() {
	var show, reset bool
	trust := &cobra.Command{
		Use:   "trust",
		Short: "Choose whether to trust this project or show its status",
		Long: `Choose whether to trust the displayed project directory.  The decision
is saved for its physical path.  Use --show to check the current status
without making a decision, or critty untrust to mark it untrusted.

With trust_mise enabled, a trusted mise project is trusted here unless
you saved a Critty decision.  Use --reset to remove that decision and
return to automatic detection.  This never changes mise settings.
Reopen existing viewers and reviews after changing this decision.`,
		Args: cobra.NoArgs,
	}
	trust.Flags().BoolVar(&show, "show", false, "show the trust status without changing it")
	trust.Flags().BoolVar(&reset, "reset", false, "forget the saved Critty decision for this project")
	trust.MarkFlagsMutuallyExclusive("show", "reset")
	untrust := &cobra.Command{
		Use:   "untrust",
		Short: "Mark this project as untrusted",
		Args:  cobra.NoArgs,
	}
	run := func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		root, err := config.LoadTrustRoot(cwd)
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
			fmt.Fprintln(cmd.ErrOrStderr(), "critty: cannot check mise trust:", status.ProbeError)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), formatProjectTrust(status, root))
		return err
	}
	trust.RunE, untrust.RunE = run, run
	rootCmd.AddCommand(trust, untrust)
}

func formatProjectTrust(decision config.TrustDecision, root string) string {
	line := fmt.Sprintf("%s: %q", decision.Status, root)
	if decision.ViaMise {
		line += " (mise)"
	}
	return line
}
