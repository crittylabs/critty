package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/tui"
)

const rebootFocusPathEnv = "CRITTY_REBOOT_FOCUS_PATH"
const rebootFocusLineEnv = "CRITTY_REBOOT_FOCUS_LINE"
const rebootDiffEnv = "CRITTY_REBOOT_DIFF"
const rebootOriginEnv = "CRITTY_REBOOT_ORIGIN"

var rebootOrigin string

// Retain the path used to enter this invocation before a launcher resolves
// symlinks to pin the actual running build. A tool manager may select this
// path explicitly even when another version comes earlier on PATH.
func captureRebootOrigin(argv0 string) string {
	origin := os.Getenv(rebootOriginEnv)
	_ = os.Unsetenv(rebootOriginEnv)
	if filepath.IsAbs(origin) {
		return origin
	}
	path, err := exec.LookPath(argv0)
	if err != nil {
		return ""
	}
	path, _ = filepath.Abs(path)
	return path
}

func requestedReboot(model tea.Model) tui.RebootRequest {
	if app, ok := model.(interface{ RebootRequest() tui.RebootRequest }); ok {
		return app.RebootRequest()
	}
	return tui.RebootRequest{}
}

func findRebootExecutable() (string, error) {
	if rebootOrigin != "" {
		if path, err := exec.LookPath(rebootOrigin); err == nil {
			return path, nil
		}
	}
	path, err := exec.LookPath("critty")
	if err != nil {
		return "", fmt.Errorf("finding critty on PATH: %w", err)
	}
	return path, nil
}

func defaultRebootExecutable() string {
	if path, err := findRebootExecutable(); err == nil {
		return path
	}
	if rebootOrigin != "" {
		return rebootOrigin
	}
	return "critty"
}

func resolveRebootExecutable(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("enter an executable path or command name")
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	executable, err := exec.LookPath(path)
	if err != nil {
		return "", fmt.Errorf("finding executable: %w", err)
	}
	return filepath.Abs(executable)
}

func rebootFlags(cfg *config.Config) []string {
	var flags []string
	if trust := rebootTrustFlag(cfg); trust != "" {
		flags = append(flags, trust)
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
	return flags
}

func rebootTrustFlag(cfg *config.Config) string {
	decision, err := config.LookupProjectTrust(cfg.TrustRoot)
	if err != nil || decision.Source != "session" && reviewTrustLaunchFlag(cfg) == "" {
		return ""
	}
	// An explicit flag applies to this invocation, but a later decision in
	// the TUI takes precedence when continuing it in a new executable.
	switch decision.Status {
	case config.Trusted:
		return "--trusted"
	case config.Untrusted:
		return "--untrusted"
	}
	return ""
}

func execReboot(request tui.RebootRequest, args []string, vars []envVar) error {
	vars = append(vars, envVar{rebootOriginEnv, request.Executable}, envVar{rebootFocusPathEnv, request.FocusPath}, envVar{rebootFocusLineEnv, strconv.Itoa(request.FocusLine)})
	if err := execWithEnvironment(vars, append([]string{request.Executable}, args...)); err != nil {
		return fmt.Errorf("rebooting Critty: %w", err)
	}
	return nil
}

func rebootReview(cfg *config.Config, sess *review.Session, request tui.RebootRequest, serving bool) error {
	var args []string
	if serving {
		args = []string{"_tui", "--session", sess.Key}
	} else {
		args = []string{"sessions", "resume", sess.Key, "--reboot-foreground"}
		for _, output := range []struct{ name, path string }{{"--result", resultPath}, {"--summary", summaryPath}} {
			if output.path == "" {
				continue
			}
			path, err := filepath.Abs(output.path)
			if err != nil {
				return err
			}
			args = append(args, output.name+"="+path)
		}
	}
	args = append(args, rebootFlags(cfg)...)
	return execReboot(request, args, nil)
}

func rebootViewer(cfg *config.Config, mode *reviewMode, args []string, request tui.RebootRequest) error {
	var patchPath string
	if mode.patch != nil && !reviewNull {
		file, err := os.CreateTemp("", "critty-reboot-diff-*.patch")
		if err != nil {
			return err
		}
		patchPath = file.Name()
		defer os.Remove(patchPath)
		_, err = file.WriteString(mode.patch.Raw)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	mode.trustFlag = rebootTrustFlag(cfg)
	command := []string{"view"}
	if reviewDemo {
		command = []string{"review", "--demo"}
		if answersMode {
			command = append(command, "--answers")
		}
	} else if viewRequireTrust {
		command = append(command, "--require-trust")
	}
	command = append(command, transientViewArgs(mode, args, patchPath)...)
	return execReboot(request, command, []envVar{{"CRITTY_VIEW_CHILD", "1"}, {rebootDiffEnv, patchPath}})
}

// Reboot is allowed to fall back to the default location when the selected
// source has changed or is no longer in the review.
func applyRebootFocus(mode *reviewMode) {
	path := os.Getenv(rebootFocusPathEnv)
	line, _ := strconv.Atoi(os.Getenv(rebootFocusLineEnv))
	_ = os.Unsetenv(rebootFocusPathEnv)
	_ = os.Unsetenv(rebootFocusLineEnv)
	if path != "" {
		_ = resolveFocusLocation(mode, path, line, 0)
	}
}
