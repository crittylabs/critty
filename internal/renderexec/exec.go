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
	"time"
)

const (
	timeout        = 3 * time.Second
	maxOutputBytes = 16 << 10
	maxPNGBytes    = 5 << 20
)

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
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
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
