package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The terminal owns the viewer process.  Keep the caller alive until it exits
// so launchers can remove their pane and restore focus without a review server.
func launchView(mode *reviewMode, args, names []string) (result error) {
	tmp, err := os.MkdirTemp("", "critty-view-*")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, os.RemoveAll(tmp)) }()
	dir, err := filepath.Abs(tmp)
	if err != nil {
		return err
	}
	mode.viewScript = filepath.Join(dir, "view.sh")
	launcher, _, err := resolveReviewLauncher(names, mode)
	if err != nil {
		return err
	}

	if err := writeViewScript(dir, mode, args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	launch, err := launcher.open(mode)
	if err != nil {
		return fmt.Errorf("launcher %s open: %w", launcher.name, err)
	}
	defer launch.restoreFocus()
	defer func() { result = errors.Join(result, launch.close()) }()
	if err := waitView(ctx, dir); err != nil {
		return fmt.Errorf("launcher %s: %w", launcher.name, err)
	}
	return nil
}

// Rebuild the viewer arguments from parsed options.  A supplied diff may have
// come from a pipe, so pass the exact bytes already validated by the caller.
func writeViewScript(dir string, mode *reviewMode, args []string) error {
	patchPath := ""
	if mode.patch != nil && !reviewNull {
		patchPath = filepath.Join(dir, "input.diff")
		if err := os.WriteFile(patchPath, []byte(mode.patch.Raw), 0600); err != nil {
			return err
		}
	}
	flags := transientViewArgs(mode, args, patchPath)
	var script strings.Builder
	script.WriteString(`#!/bin/sh
dir=${0%/*}
printf '%s\n' "$$" > "$dir/pid" || exit 1
CRITTY_VIEW_CHILD=1 "$1" view`)
	for _, arg := range flags {
		script.WriteString(" " + shellEscape(arg))
	}
	script.WriteString(`
code=$?
printf '%s\n' "$code" > "$dir/exit"
exit "$code"
`)
	return os.WriteFile(mode.viewScript, []byte(script.String()), 0600)
}

func transientViewArgs(mode *reviewMode, args []string, patchPath string) []string {
	flags := []string{}
	if mode.trustFlag != "" {
		flags = append(flags, mode.trustFlag)
	}
	switch {
	case reviewNull:
		flags = append(flags, "--null")
	case mode.patch != nil:
		flags = append(flags, "--diff="+patchPath)
		args = nil
	case mode.code():
		flags = append(flags, mode.persistedCLIArgs()...)
	}
	for _, path := range attachmentPaths {
		flags = append(flags, "--attachment="+path)
	}
	for _, path := range viewPinPaths {
		flags = append(flags, "--pin="+path)
	}
	if storyPath != "" {
		flags = append(flags, "--story="+storyPath)
	}
	if reviewFocus != "" {
		flags = append(flags, "--focus="+reviewFocus)
	}
	if headerFlagSpecified("project") {
		flags = append(flags, "--project="+reviewProjectName)
	}
	if headerFlagSpecified("topic") {
		flags = append(flags, "--topic="+reviewTopic)
	}
	if maxFrontmatterLinesFlag.Changed {
		flags = append(flags, "--max-frontmatter-lines="+strconv.Itoa(maxFrontmatterLines))
	}
	if maxWrapWidthFlag.Changed {
		flags = append(flags, "--max-wrap-width="+strconv.Itoa(maxWrapWidth))
	}
	if reviewWatchExplicit {
		flags = append(flags, "--watch="+strconv.FormatBool(reviewWatch))
	}
	if len(args) > 0 {
		flags = append(flags, "--")
		flags = append(flags, args...)
	}

	return flags
}

func viewNumber(dir, name string) (int, bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	line, ok := strings.CutSuffix(string(data), "\n")
	if !ok {
		return 0, false, nil
	}
	number, err := strconv.Atoi(line)
	return number, true, err
}

func waitView(ctx context.Context, dir string) error {
	deadline := time.Now().Add(15 * time.Second)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var proc *os.Process
	for {
		if proc == nil {
			pid, ok, err := viewNumber(dir, "pid")
			if err != nil {
				return err
			}
			if ok {
				proc, err = os.FindProcess(pid)
				if err != nil {
					return err
				}
				defer proc.Release()
			} else if time.Now().After(deadline) {
				return errors.New("viewer did not start within 15s")
			}
		}
		if proc != nil {
			// Check liveness first so a normal exit between checks still has a status.
			gone := proc.Signal(syscall.Signal(0))
			code, ok, err := viewNumber(dir, "exit")
			if err != nil {
				return err
			}
			if ok {
				if code != 0 {
					return fmt.Errorf("viewer exited with status %d", code)
				}
				return nil
			}
			if gone != nil {
				return fmt.Errorf("viewer stopped without an exit status: %w", gone)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
