package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v2/internal/config"
)

var tuiSession, tuiFocusFile string
var tuiFocusLine, tuiFocusColumn int

var tuiCmd = &cobra.Command{
	Use:    "_tui --session <id>",
	Short:  "Run one internal review round",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.LoadCurrent()
		if err != nil {
			return err
		}
		sess, mode, err := loadReviewSession(tuiSession)
		if err != nil {
			return err
		}
		if mode.source != nil && mode.source.Scope != "range" && mode.expectedBranch != "" && mode.expectedBranch != sess.Meta.Branch {
			return fmt.Errorf("review branch changed during launch; resume again")
		}
		if tuiFocusFile != "" {
			err = resolveFocusLocation(mode, tuiFocusFile, tuiFocusLine, tuiFocusColumn)
		} else {
			err = resolveFocus(mode)
		}
		if err != nil {
			return err
		}
		_, err = runTUISession(cfg, sess, mode, true)
		return err
	},
}

func init() {
	rootCmd.AddCommand(tuiCmd)
	addFocusFlag(tuiCmd)
	addWatchFlag(tuiCmd)
	tuiCmd.Flags().StringVar(&tuiFocusFile, "focus-file", "", "initial file path")
	tuiCmd.Flags().IntVar(&tuiFocusLine, "focus-line", 0, "initial source line")
	tuiCmd.Flags().IntVar(&tuiFocusColumn, "focus-column", 0, "initial source column")
	tuiCmd.Flags().StringVar(&tuiSession, "session", "", "saved review session")
}
