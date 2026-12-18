// Package renderexec runs optional preview converters within shared limits.
package renderexec

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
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
	maxPNGBytes    = 5 << 20
)

type restrictedRoot struct{}

// Restrict keeps converters and their helper search paths outside a physical
// project root.  An unknown root disables external converters.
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

// Command describes how to start a converter. Env adds to the environment of
// the viewer.
type Command struct {
	Dir   string
	Stdin io.Reader
	Env   []string
}

// Run gives the converter three seconds and discards what it prints.
func (c Command) Run(ctx context.Context, executable string, args ...string) error {
	return c.run(ctx, nil, executable, args)
}

// Output is Run that returns standard output. A converter that prints more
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
	cmd.Dir, cmd.Stdin = c.Dir, c.Stdin
	if stdout != nil {
		cmd.Stdout = stdout
	}
	if root, restricted := ctx.Value(restrictedRoot{}).(string); restricted {
		if !outside(root, cmd.Path) {
			return fmt.Errorf("preview command requires project trust")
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
			return fmt.Errorf("preview directory requires project trust")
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
	// Do not wait for descendants that keep the pipes open after the deadline.
	cmd.WaitDelay = 100 * time.Millisecond
	return cmd.Run()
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

// ReadPNG returns a generated file only if it is at most 5 MiB, its dimensions
// pass check before any pixels are allocated, and it decodes completely. The
// label names the preview in size errors.
func ReadPNG(path, label string, check func(width, height int) error) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPNGBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPNGBytes {
		return nil, fmt.Errorf("%s exceeds 5 MiB", label)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if err := check(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	return data, nil
}
