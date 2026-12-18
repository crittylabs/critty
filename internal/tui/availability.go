package tui

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/crittylabs/critty/v3/internal/toolexec"
)

// CheckCommand looks up a program and runs only its optional availability test.
func CheckCommand(ctx context.Context, root, program string, test []string) error {
	if _, err := exec.LookPath(program); err != nil {
		return err
	}
	if len(test) == 0 {
		return nil
	}
	return runCommandTest(ctx, root, test)
}

func runCommandTest(ctx context.Context, root string, args []string) error {
	testCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(testCtx, args[0], args[1:]...)
	cmd.Dir = root
	if err := toolexec.Run(testCtx, cmd); err != nil {
		if testCtx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("test timed out after 3 seconds")
		}
		return fmt.Errorf("test failed: %w", err)
	}
	return nil
}
