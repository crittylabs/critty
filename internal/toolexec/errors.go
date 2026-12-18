package toolexec

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Drain stderr even after reaching the limit so a verbose child can finish.
type diagnostic []byte

func (d *diagnostic) Write(p []byte) (int, error) {
	*d = append(*d, p[:min(len(p), 4096-len(*d))]...)
	return len(p), nil
}

func (d diagnostic) text() string {
	s := ansi.Strip(strings.ToValidUTF8(string(d), "�"))
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)
	return ansi.Truncate(strings.Join(strings.Fields(s), " "), 320, "…")
}

// Run captures a short diagnostic from a noninteractive command.  Never
// include its arguments or input in the error.
func Run(ctx context.Context, cmd *exec.Cmd) error {
	var stderr diagnostic
	cmd.Stderr = &stderr
	cmd.WaitDelay = 100 * time.Millisecond
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if hint := stderr.text(); hint != "" {
		return fmt.Errorf("%w: %s", err, hint)
	}
	return err
}
