// Package toolexec runs optional tools within shared limits.
package toolexec

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	timeout        = 3 * time.Second
	maxOutputBytes = 16 << 10
)

type restrictedRoot struct{}

// Restrict keeps tools and their helper search paths outside a physical
// project root.  An unknown root disables external tools.
func Restrict(ctx context.Context, root string) context.Context {
	return context.WithValue(ctx, restrictedRoot{}, root)
}

func outside(root, path string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	if rel, err := filepath.Rel(root, path); err != nil || filepath.IsLocal(rel) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, resolved)
	return err == nil && !filepath.IsLocal(rel)
}

// Error identifies a failed tool invocation in a chain of preview errors.
type Error struct {
	Name string
	Err  error
}

func (e *Error) Error() string { return e.Name + ": " + e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// Command describes how to start a tool.  Env adds to the viewer's environment.
type Command struct {
	Dir   string
	Stdin io.Reader
	Env   []string
}

// Run gives the tool three seconds and discards what it prints.
func (c Command) Run(ctx context.Context, executable string, args ...string) error {
	return c.run(ctx, nil, executable, args)
}

// Output is Run that returns standard output. A tool that prints more
// than 16 KiB fails.
func (c Command) Output(ctx context.Context, executable string, args ...string) ([]byte, error) {
	var out boundedOutput
	err := c.run(ctx, &out, executable, args)
	return out, err
}

func (c Command) run(ctx context.Context, stdout io.Writer, executable string, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, args...)
	if cmd.Err != nil {
		return &Error{filepath.Base(executable), cmd.Err}
	}
	cmd.Dir, cmd.Stdin = c.Dir, c.Stdin
	if stdout != nil {
		cmd.Stdout = stdout
	}
	if root, restricted := ctx.Value(restrictedRoot{}).(string); restricted {
		if !outside(root, cmd.Path) {
			return fmt.Errorf("command requires project trust")
		}
		// Probes such as render --help and fc-match have no output directory.
		if cmd.Dir == "" {
			dir, err := os.MkdirTemp("", "critty-probe-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			cmd.Dir = dir
		}
		if !outside(root, cmd.Dir) {
			return fmt.Errorf("working directory requires project trust")
		}
		var dirs []string
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if outside(root, dir) {
				dirs = append(dirs, dir)
			}
		}
		cmd.Env = append(cmd.Environ(), "PATH="+strings.Join(dirs, string(os.PathListSeparator)))
	}
	if len(c.Env) > 0 {
		cmd.Env = append(cmd.Environ(), c.Env...)
	}
	if err := Run(ctx, cmd); err != nil {
		return &Error{filepath.Base(executable), err}
	}
	return nil
}

type boundedOutput []byte

func (out *boundedOutput) Write(data []byte) (int, error) {
	n := min(len(data), maxOutputBytes-len(*out))
	*out = append(*out, data[:n]...)
	if n < len(data) {
		return n, io.ErrShortWrite
	}
	return n, nil
}
