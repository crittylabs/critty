package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/crittylabs/critty/v3/internal/terminalbinding"
)

var reviewLauncherNames []string

var errNoReviewLauncher = errors.New("no usable review launcher")

func init() {
	rootCmd.PersistentFlags().StringArrayVar(&reviewLauncherNames, "launcher", nil, "review or viewer launcher (repeat to set priority, view prefers the current terminal unless specified): mux, tmux, tmux-floating, tmux-split, herdr, herdr-app, cmux, zellij, orca, rex, desktop-terminal, "+strings.Join(desktopNames, ", ")+", or custom:EXECUTABLE")
}

type reviewLauncher struct {
	name  string
	check func() error
	open  func(*reviewMode) (reviewLaunch, error)
}

func (mode *reviewMode) reportReviewOpen(format string, args ...any) {
	if mode.viewScript == "" {
		fmt.Fprintf(os.Stderr, "Opened review "+format+"\n", args...)
	}
}

func resolveReviewLauncher(names []string, mode *reviewMode) (*reviewLauncher, bool, error) {
	mode.launch = &launchSummary{Failures: []launcherFailure{}}
	terminal, terminalErr := reviewTerminalContext()
	mode.terminal = terminal
	mode.launch.Discovery = terminalDiscovery
	if terminalErr != nil {
		mode.launch.TerminalError = terminalErr.Error()
		// Keep terminalRequest set so named multiplexers cannot use an unrelated
		// daemon terminal. Unbound desktop fallbacks use the caller's SSH hints.
		reviewOrigin = terminalbinding.CaptureOrigin(os.Getpid())
	}
	launcher, err := selectReviewLauncher(names, terminal, mode)
	if err == nil {
		return launcher, false, nil
	}
	if terminalErr != nil {
		return nil, false, errors.Join(terminalErr, err)
	}
	foreground := errors.Is(err, errNoReviewLauncher) && terminal == nil
	return nil, foreground, err
}

// Selection checks availability before opening anything.  Once open starts,
// failures must be returned rather than risk creating a second review.
func selectReviewLauncher(names []string, terminal reviewMultiplexerContext, mode *reviewMode) (*reviewLauncher, error) {
	if mode.launch == nil {
		mode.launch = &launchSummary{Failures: []launcherFailure{}}
	}
	names = defaultLauncherOrder(names)
	groups := make([][]reviewLauncher, len(names))
	for i, name := range names {
		candidates, err := launcherCandidates(name, terminal, mode)
		if err != nil {
			return nil, err
		}
		groups[i] = candidates
	}
	checked := make(map[string]bool)
	var unavailable []error
	recordUnavailable := func(name string, err error) {
		mode.launch.Failures = append(mode.launch.Failures, launcherFailure{Launcher: name, Reason: err.Error()})
		unavailable = append(unavailable, fmt.Errorf("launcher %s: %w", name, err))
	}
	for i, candidates := range groups {
		if names[i] == "mux" && terminal == nil {
			if !checked["mux"] {
				recordUnavailable("mux", errors.New("no supported multiplexer terminal detected"))
				checked["mux"] = true
			}
		}
		for _, candidate := range candidates {
			if checked[candidate.name] {
				continue
			}
			checked[candidate.name] = true
			if err := candidate.check(); err != nil {
				recordUnavailable(candidate.name, err)
				continue
			}
			return &candidate, nil
		}
	}
	return nil, fmt.Errorf("%w: %w", errNoReviewLauncher, errors.Join(unavailable...))
}

func launcherCandidates(name string, terminal reviewMultiplexerContext, mode *reviewMode) ([]reviewLauncher, error) {
	if name == "desktop-terminal" || slices.Contains(desktopNames, name) {
		return desktopCandidates(name, terminal)
	}
	if name == "mux" {
		if terminal == nil {
			return nil, nil
		}
		name = terminal.kind()
	}
	switch name {
	case "rex":
		ctx, ok := launcherTerminal(name, terminal).(rexContext)
		return []reviewLauncher{{name: name, check: func() error {
			if !ok {
				return fmt.Errorf("no Rex terminal")
			}
			return checkRexLauncher(ctx)
		}, open: func(mode *reviewMode) (reviewLaunch, error) {
			return spawnRexReview(mode, ctx)
		}}}, nil
	case "orca":
		ctx, ok := launcherTerminal(name, terminal).(workspaceContext)
		return []reviewLauncher{{name: name, check: func() error {
			if !ok {
				return fmt.Errorf("no %s workspace terminal", name)
			}
			return checkWorkspaceLauncher(ctx)
		}, open: func(mode *reviewMode) (reviewLaunch, error) {
			return spawnWorkspaceReview(mode, ctx)
		}}}, nil
	case "tmux":
		floating, err := launcherCandidates("tmux-floating", terminal, mode)
		if err != nil {
			return nil, err
		}
		split, err := launcherCandidates("tmux-split", terminal, mode)
		return append(floating, split...), err
	case "tmux-floating", "tmux-split":
		ctx, ok := launcherTerminal("tmux", terminal).(tmuxContext)
		floating := name == "tmux-floating"
		return []reviewLauncher{{name: name, check: func() error {
			if !ok {
				return fmt.Errorf("no tmux terminal")
			}
			bin, err := lookPath("tmux")
			if err != nil || !floating {
				return err
			}
			supported, err := supportsTMUXFloat(bin, ctx)
			if err != nil {
				return err
			}
			if !supported {
				return fmt.Errorf("floating panes require tmux 3.8+")
			}
			return nil
		}, open: func(mode *reviewMode) (reviewLaunch, error) {
			return spawnTMUXPane(mode, ctx, floating)
		}}}, nil
	case "zellij":
		ctx, ok := launcherTerminal(name, terminal).(zellijContext)
		return []reviewLauncher{{name: name, check: func() error {
			if !ok {
				return fmt.Errorf("no Zellij terminal")
			}
			bin, err := lookPath("zellij")
			if err != nil {
				return err
			}
			out, err := commandOutput(exec.Command(bin, "--version"))
			if err != nil {
				return err
			}
			var major, minor, patch int
			if n, _ := fmt.Sscanf(string(out), "zellij %d.%d.%d", &major, &minor, &patch); n != 3 || major == 0 && minor < 45 {
				return fmt.Errorf("Zellij 0.45+ required")
			}
			return nil
		}, open: func(mode *reviewMode) (reviewLaunch, error) {
			return spawnTUIZellijPane(mode, ctx)
		}}}, nil
	case "cmux":
		ctx, ok := launcherTerminal(name, terminal).(cmuxContext)
		return []reviewLauncher{{name: name, check: func() error {
			if !ok {
				return fmt.Errorf("no cmux terminal")
			}
			_, err := lookPath("cmux")
			return err
		}, open: func(mode *reviewMode) (reviewLaunch, error) {
			return spawnTUICMUXTab(mode, ctx)
		}}}, nil
	case "herdr-app":
		ctx, ok := launcherTerminal(name, terminal).(herdrAppContext)
		return []reviewLauncher{{name: name, check: func() error {
			if !ok {
				return fmt.Errorf("no herdr-core terminal")
			}
			if _, err := lookPath("hc"); err != nil {
				return err
			}
			_, _, err := herdrAppPlace(ctx)
			return err
		}, open: func(mode *reviewMode) (reviewLaunch, error) {
			return spawnTUIHerdrAppTab(mode, ctx)
		}}}, nil
	case "herdr":
		ctx, ok := launcherTerminal(name, terminal).(herdrContext)
		return []reviewLauncher{{name: name, check: func() error {
			if !ok {
				return fmt.Errorf("no Herdr TUI terminal")
			}
			_, err := lookPath("herdr")
			return err
		}, open: func(mode *reviewMode) (reviewLaunch, error) {
			return spawnTUIHerdrTab(mode, ctx)
		}}}, nil
	default:
		file, custom := strings.CutPrefix(name, "custom:")
		if !custom || file == "" {
			return nil, fmt.Errorf("unknown launcher %q; see critty --help for supported launcher names", name)
		}
		launcher, err := newCustomLauncher(file, terminal, mode)
		if err != nil {
			return nil, err
		}
		return []reviewLauncher{launcher}, nil
	}
}

// Explicit host selection may find an enclosing multiplexer.  A marker-bound
// terminal is authoritative; do not substitute the daemon's own ancestry.
func launcherTerminal(kind string, terminal reviewMultiplexerContext) reviewMultiplexerContext {
	if terminal != nil && terminal.kind() == kind {
		return terminal
	}
	if terminalRequest != "" {
		return nil
	}
	var detector multiplexerDetector = tmuxDetector{}
	if kind == "herdr" {
		detector = herdrDetector{}
	}
	if kind == "herdr-app" {
		detector = herdrAppDetector{}
	}
	if kind == "zellij" {
		detector = zellijDetector{}
	}
	if kind == "cmux" {
		detector = cmuxDetector{}
	}
	if kind == "orca" {
		detector = workspaceDetector{}
	}
	if kind == "rex" {
		detector = rexDetector{}
	}
	if ctx := walkAncestorContexts([]multiplexerDetector{detector}); ctx != nil {
		return ctx
	}
	if detector.environmentPresent() {
		return detector.environmentContext()
	}
	return nil
}

type launcherRequest struct {
	Session string `json:"session"`
	Command string `json:"command"`
	Cwd     string `json:"cwd"`
}

type customLaunch struct {
	executable  string
	environment []string
	token       []byte
}

func newCustomLauncher(file string, terminal reviewMultiplexerContext, mode *reviewMode) (reviewLauncher, error) {
	command, err := buildTUICommand(mode, "custom")
	if err != nil {
		return reviewLauncher{}, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return reviewLauncher{}, err
	}
	request, err := json.Marshal(launcherRequest{Session: mode.sessionKey, Command: command, Cwd: cwd})
	if err != nil {
		return reviewLauncher{}, err
	}
	launch := &customLaunch{}
	return reviewLauncher{name: "custom:" + file, check: func() error {
		// LookPath also handles explicit paths.  ErrDot is allowed only when
		// PATH explicitly contains a relative entry (including an empty one).
		path, err := exec.LookPath(file)
		if err != nil && !errors.Is(err, exec.ErrDot) {
			return err
		}
		launch.executable, err = filepath.Abs(path)
		if err != nil {
			return err
		}
		vars, err := environmentForTerminal(terminal)
		if err != nil {
			return err
		}
		launch.environment = launcherEnvironment(vars)
		_, err = launch.call("check", request)
		return err
	}, open: func(*reviewMode) (reviewLaunch, error) {
		token, err := launch.call("open", request)
		if err != nil {
			return nil, err
		}
		launch.token = token
		return launch, nil
	}}, nil
}

func launcherEnvironment(vars []envVar) []string {
	var environment []string
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if workspaceTerminalVariable(key) || strings.HasPrefix(key, "REX_") {
			continue
		}
		if strings.HasPrefix(key, "ZELLIJ") || key == "TMUX" || key == "TMUX_PANE" || key == "TTY" || key == "CRITTY_SSH" || key == "CRITTY_TERMINAL_APP" || strings.HasPrefix(key, "HERDR_") || strings.HasPrefix(key, "HC_TERMINAL_") || strings.HasPrefix(key, "CMUX_") && key != "CMUX_SOCKET_PASSWORD" {
			continue
		}
		environment = append(environment, value)
	}
	return mergeEnvironment(environment, vars)
}

func (l *customLaunch) call(operation string, input []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, l.executable, operation)
	cmd.WaitDelay = time.Second
	cmd.Env, cmd.Stdin, cmd.Stderr = l.environment, bytes.NewReader(input), os.Stderr
	var diagnostic bytes.Buffer
	if operation == "check" {
		cmd.Stderr = &diagnostic
	}
	output, err := cmd.Output()
	if err != nil {
		if detail := strings.TrimSpace(diagnostic.String()); detail != "" {
			return nil, fmt.Errorf("custom launcher %s: %w: %s", operation, err, detail)
		}
		return nil, fmt.Errorf("custom launcher %s: %w", operation, err)
	}
	return output, nil
}

func (l *customLaunch) close() error {
	_, err := l.call("close", l.token)
	return err
}

func (*customLaunch) restoreFocus() {}
