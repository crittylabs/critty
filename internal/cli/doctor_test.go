package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/terminalbinding"
	"github.com/crittylabs/critty/v4/internal/tui"
	"github.com/spf13/cobra"
)

func TestDoctorTextColorsAndPlainJSON(t *testing.T) {
	r := doctorReport{Version: "v1.2.3"}
	r.add("integrations", "ok", "/skills/main.md", "")
	r.add("integrations", "error", "stale: /skills/cli.md", "Reinstall with `critty install --force claude-code`.")
	r.add("ai/claude", "info", "not on PATH (optional reviewer)", "")
	r.add("ai/mcp", "warn", "MCP SDK: unavailable", "Install it.")
	r.add("custom/x", "ok", "fine", "")
	var colored, plain, encoded bytes.Buffer
	if err := r.writeText(&colored, outputStyle{profile: colorprofile.TrueColor, dark: true}, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.writeText(&plain, outputStyle{profile: colorprofile.NoTTY}, 0); err != nil {
		t.Fatal(err)
	}
	for _, d := range r.Checks {
		for _, text := range []string{plain.String(), ansi.Strip(colored.String())} {
			if !strings.Contains(text, d.Message) || !strings.Contains(strings.ReplaceAll(text, "`", ""), strings.ReplaceAll(d.Advice, "`", "")) {
				t.Fatalf("report lost diagnostic %+v:\n%s", d, text)
			}
		}
	}
	if !strings.Contains(colored.String(), "\x1b[") || strings.Contains(plain.String(), "\x1b[") {
		t.Fatal("report styling ignored the output profile")
	}
	var wrapped bytes.Buffer
	if err := r.writeText(&wrapped, outputStyle{profile: colorprofile.NoTTY}, 48); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(wrapped.String(), "\n") {
		if ansi.StringWidth(line) > 48 {
			t.Fatalf("report exceeds terminal width: %q", line)
		}
	}
	t.Setenv("NO_COLOR", "1")
	var disabled bytes.Buffer
	if err := r.write(&disabled, false); err != nil || disabled.String() != plain.String() {
		t.Fatalf("plain output changed: %q, %v", disabled.String(), err)
	}
	if err := r.write(&encoded, true); err != nil || !json.Valid(encoded.Bytes()) || strings.Contains(encoded.String(), "\x1b") {
		t.Fatalf("JSON contains formatting: %q, %v", encoded.String(), err)
	}
}

func TestDoctorAcceptsGlobalInstalls(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	reg := integrations()
	for _, target := range []string{"antigravity", "codex", "agents"} {
		for _, f := range reg[target] {
			if err := installIntegrationFile(f, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	r := doctorReport{}
	r.checkIntegrations(reg)
	var messages []string
	for _, d := range r.Checks {
		if d.Status != "ok" {
			t.Fatalf("installed integration: %+v", d)
		}
		messages = append(messages, d.Message)
	}
	for _, path := range []string{".gemini/antigravity-cli/skills/critty/SKILL.md", ".codex/skills/critty/SKILL.md", ".agents/skills/critty/SKILL.md"} {
		if !strings.Contains(strings.Join(messages, "\n"), path) {
			t.Fatalf("doctor lacks %q: %q", path, messages)
		}
	}
}

func TestDoctorMCPInstallAdvice(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	python := "/review/venv with 'quote'/python"
	requirements := []byte("mcp==2.3.0\n")
	if got := mcpInstallAdvice(python, "2.3.0", requirements); !strings.HasSuffix(got, shellEscape(python)+" -m pip install 'mcp==2.3.0'") {
		t.Fatalf("fallback command = %q", got)
	}
	path := filepath.Join(".agents", "skills", "critty-ai-review", "scripts", "codex-review-requirements.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, requirements, 0600); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	want := shellEscape(python) + " -m pip install -r " + shellEscape(abs)
	if got := mcpInstallAdvice(python, "2.3.0", requirements); !strings.HasSuffix(got, want) {
		t.Fatalf("requirements command = %q, want %q", got, want)
	}
	if err := os.WriteFile(path, []byte("mcp==old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := mcpInstallAdvice(python, "2.3.0", requirements); strings.Contains(got, " -r ") {
		t.Fatalf("recommended stale requirements: %q", got)
	}
}

func diagnosticFor(t *testing.T, r doctorReport, name string) diagnostic {
	t.Helper()
	for _, d := range r.Checks {
		if d.Check == name {
			return d
		}
	}
	t.Fatalf("missing diagnostic %s: %+v", name, r)
	return diagnostic{}
}

func TestDoctorIntegrations(t *testing.T) {
	for _, mode := range []string{"absent", "missing", "stale", "unreadable", "global", "home"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			project, global := filepath.Join(root, "project"), filepath.Join(root, "global")
			if mode == "home" {
				t.Chdir(root)
				t.Setenv("HOME", root)
				project, global = ".", "."
			}
			files := []integrationFile{}
			for _, name := range []string{"skill", "resource"} {
				files = append(files, integrationFile{dest: filepath.Join(project, name), globalDest: filepath.Join(global, name), content: func() ([]byte, error) { return []byte("current"), nil }})
			}
			dir := project
			if mode == "global" {
				dir = global
			}
			if mode != "absent" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "skill"), []byte("current"), 0600); err != nil {
					t.Fatal(err)
				}
				if mode != "missing" {
					data := "current"
					if mode == "stale" {
						data = "custom"
					}
					if mode == "unreadable" {
						if err := os.Mkdir(filepath.Join(dir, "resource"), 0700); err != nil {
							t.Fatal(err)
						}
					} else if err := os.WriteFile(filepath.Join(dir, "resource"), []byte(data), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			r := doctorReport{}
			r.checkIntegrations(map[string][]integrationFile{"codex": files, "prompts": files})
			errors := 0
			for _, d := range r.Checks {
				if d.Status == "error" {
					errors++
				}
			}
			want := 0
			if mode == "missing" || mode == "stale" || mode == "unreadable" {
				want = 1
			}
			if errors != want {
				t.Fatalf("errors = %d, want %d: %+v", errors, want, r)
			}
			if (mode == "global" || mode == "home") && len(r.Checks) != 2 {
				t.Fatalf("global files omitted or checked twice: %+v", r)
			}
		})
	}
}

func TestDoctorGitRequirements(t *testing.T) {
	oldOutput, oldLook := commandOutput, lookPath
	t.Cleanup(func() { commandOutput, lookPath = oldOutput, oldLook })
	for _, tt := range []struct {
		name, output, status string
		missing, failed      bool
	}{
		{name: "missing", missing: true, status: "warn"},
		{name: "unusable", failed: true, status: "warn"},
		{name: "unrecognized", output: "another program 2.31.0", status: "warn"},
		{name: "malformed", output: "git version 2.31.bad", status: "warn"},
		{name: "overflow", output: "git version 999999999999999999999.31.0", status: "warn"},
		{name: "range support only", output: "git version 2.30.9", status: "warn"},
		{name: "minimum", output: "git version 2.31.0\n", status: "ok"},
		{name: "newer minor", output: "git version 2.43.0", status: "ok"},
		{name: "new major", output: "git version 3.0.0", status: "ok"},
		{name: "Apple", output: "git version 2.39.5 (Apple Git-154)", status: "ok"},
		{name: "Windows", output: "git version 2.43.0.windows.1", status: "ok"},
		{name: "release candidate", output: "git version 2.31.0.rc0", status: "warn"},
		{name: "hyphenated candidate", output: "git version 2.31.0-rc1", status: "warn"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lookPath = func(name string) (string, error) {
				if name != "git" {
					t.Fatalf("unexpected executable: %s", name)
				}
				if tt.missing {
					return "", exec.ErrNotFound
				}
				return "/tools/git", nil
			}
			commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
				if tt.missing || cmd.Path != "/tools/git" || strings.Join(cmd.Args[1:], " ") != "--version" || cmd.Stdin != nil {
					t.Fatalf("unexpected Git probe: %+v", cmd)
				}
				if tt.failed {
					return nil, errors.New("cannot execute")
				}
				return []byte(tt.output), nil
			}
			r := doctorReport{}
			r.checkGit()
			d := diagnosticFor(t, r, "git/version")
			if d.Status != tt.status || !strings.Contains(d.Message+d.Advice, "2.31.0") {
				t.Fatalf("Git diagnostic = %+v, want %s with minimum version", d, tt.status)
			}
		})
	}
}

func TestDoctorGitHubCLIRequirements(t *testing.T) {
	oldOutput, oldLook := commandOutput, lookPath
	t.Cleanup(func() { commandOutput, lookPath = oldOutput, oldLook })
	lookPath = func(name string) (string, error) {
		if name != "gh" {
			t.Fatalf("unexpected executable: %s", name)
		}
		return "/tools/gh", nil
	}
	for _, tc := range []struct {
		name, output, status string
	}{
		{"unusable", "", "warn"},
		{"unknown", "another program 2.48.0", "warn"},
		{"old", "gh version 2.47.9", "warn"},
		{"prerelease below minimum", "gh version 2.48.0-rc.1", "warn"},
		{"minimum", "gh version 2.48.0 (2024-04-17)\nhttps://github.com/cli/cli/releases/tag/v2.48.0\n", "ok"},
		{"packaged", "gh version 2.48.0+build.1 (distribution build)\r\n", "ok"},
		{"newer", "gh version 2.100.0", "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
				if cmd.Path != "/tools/gh" || !slices.Equal(cmd.Args[1:], []string{"--version"}) || cmd.Stdin != nil {
					t.Fatalf("unexpected gh probe: %v", cmd.Args)
				}
				if tc.output == "" {
					return nil, errors.New("cannot execute")
				}
				return []byte(tc.output), nil
			}
			r := doctorReport{}
			r.checkGitHubCLI()
			d := diagnosticFor(t, r, "github/gh")
			if d.Status != tc.status || !strings.Contains(d.Message, "/tools/gh") ||
				!strings.Contains(d.Message+d.Advice, "2.48.0") || strings.Contains(d.Message, "\n") {
				t.Fatalf("unexpected gh diagnostic: %+v", d)
			}
		})
	}
}

func TestDoctorPythonRequirements(t *testing.T) {
	requirements, err := skillContent.ReadFile("skill/critty-ai-review/scripts/codex-review-requirements.txt")
	if err != nil {
		t.Fatal(err)
	}
	version, ok := strings.CutPrefix(strings.TrimSpace(string(requirements)), "mcp==")
	if !ok || version == "" {
		t.Fatalf("missing MCP pin in bundled requirements: %q", requirements)
	}

	oldOutput, oldLook := commandOutput, lookPath
	t.Cleanup(func() { commandOutput, lookPath = oldOutput, oldLook })
	lookPath = func(name string) (string, error) { return name, nil }
	for _, tt := range []struct {
		minor                 int
		mcp                   string
		sdk                   bool
		claude, codex, status string
	}{
		{9, "unavailable", false, "warn", "warn", "warn"},
		{10, "unavailable", false, "ok", "warn", "warn"},
		{11, version, true, "ok", "ok", "ok"},
		{15, "0.0.0", true, "ok", "ok", "warn"},
		{15, version, false, "ok", "ok", "warn"},
	} {
		commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
			if cmd.Path != "/review/venv/python" || len(cmd.Args) != 5 || cmd.Args[1] != "-I" || cmd.Args[2] != "-B" || cmd.Stdin != nil {
				t.Fatalf("unexpected probe: %+v", cmd)
			}
			return []byte(fmt.Sprintf(`{"major":3,"minor":%d,"mcp":%q,"sdk":%t}`, tt.minor, tt.mcp, tt.sdk)), nil
		}
		r := doctorReport{}
		r.checkAI("/review/venv/python")
		for name, want := range map[string]string{"ai/claude-python": tt.claude, "ai/codex-python": tt.codex, "ai/mcp": tt.status} {
			if got := diagnosticFor(t, r, name).Status; got != want {
				t.Fatalf("%s status = %s, want %s", name, got, want)
			}
		}
	}
}

func TestDoctorPythonProbeRuns(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PYTHONPATH", ".")
	if err := os.WriteFile("json.py", []byte("raise RuntimeError('local module imported')"), 0600); err != nil {
		t.Fatal(err)
	}
	bin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	oldLook := lookPath
	t.Cleanup(func() { lookPath = oldLook })
	lookPath = func(name string) (string, error) {
		if name == "python3" {
			return bin, nil
		}
		return "", exec.ErrNotFound
	}
	r := doctorReport{}
	r.checkAI("python3")
	if d := diagnosticFor(t, r, "ai/claude-python"); !strings.Contains(d.Message, "Python 3.") {
		t.Fatalf("probe failed: %+v", d)
	}
}

func TestDoctorTmuxInheritedSetting(t *testing.T) {
	stubDoctorTerminal(t)
	oldOutput, oldLook := commandOutput, lookPath
	t.Cleanup(func() { commandOutput, lookPath = oldOutput, oldLook })
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Setenv("TMUX", "/tmp/socket,123,0")
	t.Setenv("TMUX_PANE", "%9")
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_WORKSPACE_ID", "")
	t.Setenv("HERDR_TAB_ID", "")
	t.Setenv("HERDR_PANE_ID", "")
	for _, value := range []string{"on", "all", "off", "unexpected"} {
		commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
			want := "tmux show-options -A -p -v -t %9 allow-passthrough"
			if got := strings.Join(cmd.Args, " "); got != want {
				t.Fatalf("command = %s", got)
			}
			return []byte(value + "\n"), nil
		}
		r := doctorReport{}
		r.checkImages()
		want := "warn"
		if value == "on" || value == "all" {
			want = "ok"
		}
		if d := diagnosticFor(t, r, "images/tmux"); d.Status != want {
			t.Fatalf("wrong diagnostic: %+v", d)
		}
	}
}

func TestDoctorHerdrConfig(t *testing.T) {
	for _, tt := range []struct{ config, status, message string }{
		{"", "info", "current Herdr TUI default: true"},
		{"[experimental]\nkitty_graphics = false\n", "warn", "false"},
		{"[terminal]\nkitty_graphics = true\n[experimental]\nkitty_graphics = false\n", "info", "true"},
		{"terminal.kitty_graphics = false\n", "warn", "false"},
		{"[terminal]\nkitty_graphics = 'false'\n", "warn", "invalid"},
		{"[other]\ntext = '''\n[terminal]\nkitty_graphics = false\n'''\n", "info", "current Herdr TUI default: true"},
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		t.Setenv("HERDR_CONFIG_PATH", path)
		if err := os.WriteFile(path, []byte(tt.config), 0600); err != nil {
			t.Fatal(err)
		}
		r := doctorReport{}
		r.checkHerdrImages()
		d := diagnosticFor(t, r, "images/herdr")
		if d.Status != tt.status || !strings.Contains(d.Message, tt.message) {
			t.Fatalf("config %q: %+v", tt.config, d)
		}
		wantEnableAdvice := tt.status == "warn" && tt.message == "false"
		if strings.Contains(d.Advice, "Set `[terminal] kitty_graphics = true`") != wantEnableAdvice {
			t.Fatalf("config %q: unexpected enable advice: %+v", tt.config, d)
		}
	}
}

func TestDoctorAliasAndJSON(t *testing.T) {
	stubDoctorTerminal(t)
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("TMUX", "")
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_WORKSPACE_ID", "")
	t.Setenv("HERDR_TAB_ID", "")
	t.Setenv("HERDR_PANE_ID", "")
	oldLook := lookPath
	oldFind := findMathRaTeX
	oldMermaid := findMermaid
	t.Cleanup(func() { findMermaid = oldMermaid })
	findMermaid = func(string, string) (string, error) { return "", nil }
	t.Cleanup(func() { lookPath, findMathRaTeX = oldLook, oldFind })
	findMathRaTeX = func(string) (string, error) { return "", nil }
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	root := &cobra.Command{Use: "critty", SilenceErrors: true, SilenceUsage: true}
	root.AddCommand(newDoctorCommand())
	root.SetArgs([]string{"doctor", "--json"})
	var out bytes.Buffer
	root.SetOut(&out)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var r doctorReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Checks) == 0 {
		t.Fatalf("invalid report %s: %v", out.String(), err)
	}
	if d := diagnosticFor(t, r, "git/version"); d.Status != "warn" {
		t.Fatalf("missing Git must warn without failing standalone reviews: %+v", d)
	}
	if d := diagnosticFor(t, r, "search/rg"); d.Status != "warn" {
		t.Fatalf("unavailable project search: %+v", d)
	}
	if d := diagnosticFor(t, r, "github/gh"); d.Status != "warn" || !strings.Contains(d.Advice, "critty pr") {
		t.Fatalf("missing GitHub CLI must warn and identify the affected command: %+v", d)
	}
	for _, tool := range []string{"ratex", "latex", "dvipng"} {
		if d := diagnosticFor(t, r, "math/"+tool); d.Status != "info" {
			t.Fatalf("missing optional math tool must not fail doctor: %+v", d)
		}
	}
	first := integrations()["codex"][0]
	if err := os.MkdirAll(filepath.Dir(first.dest), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := first.content()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first.dest, data, 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	root.SetArgs([]string{"check", "--json"})
	if err := root.Execute(); err == nil {
		t.Fatal("partial installation returned success")
	}
	r = doctorReport{}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("error lost JSON report: %v", err)
	}
	if len(r.Checks) == 0 || r.Checks[1].Status != "error" {
		t.Fatalf("missing resources not reported: %+v", r)
	}
}

func stubDoctorTerminal(t *testing.T) {
	t.Helper()
	oldMarker := probeDoctorMarker
	t.Cleanup(func() { probeDoctorMarker = oldMarker })
	probeDoctorMarker = func(terminalbinding.Origin) (markerProbeResult, error) {
		return markerProbeResult{Reason: "no current TTY available"}, nil
	}
	old := checkTerminalImages
	t.Cleanup(func() { checkTerminalImages = old })
	checkTerminalImages = func() (tui.ImageCapability, error) {
		return tui.ImageCapability{Reason: "no current TTY available"}, nil
	}
}

func TestDoctorTerminalImageStatus(t *testing.T) {
	stubDoctorTerminal(t)
	oldLook := lookPath
	t.Cleanup(func() { lookPath = oldLook })
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	for _, name := range []string{"ZELLIJ", "ZELLIJ_SESSION_NAME", "ZELLIJ_PANE_ID", "ZELLIJ_SOCKET_DIR", "TMUX", "HERDR_ENV", "HERDR_WORKSPACE_ID", "HERDR_TAB_ID", "HERDR_PANE_ID", "CMUX_SOCKET_PATH", "CMUX_WORKSPACE_ID", "CMUX_SURFACE_ID"} {
		t.Setenv(name, "")
	}
	for _, tt := range []struct {
		result tui.ImageCapability
		err    error
		status string
	}{
		{tui.ImageCapability{Reason: "no current TTY available"}, nil, "info"},
		{tui.ImageCapability{Checked: true, Supported: true, Reason: "accepted"}, nil, "ok"},
		{tui.ImageCapability{Checked: true, Reason: "unconfirmed"}, nil, "warn"},
		{tui.ImageCapability{Checked: true}, fmt.Errorf("read failed"), "warn"},
	} {
		checkTerminalImages = func() (tui.ImageCapability, error) { return tt.result, tt.err }
		r := doctorReport{}
		r.checkImages()
		d := diagnosticFor(t, r, "images/terminal")
		if d.Status != tt.status {
			t.Fatalf("wrong status: %+v", d)
		}
		if !tt.result.Checked && !strings.HasPrefix(d.Message, "skipped:") {
			t.Fatalf("skip not reported: %+v", d)
		}
	}
}

func TestDoctorDesktopLaunchers(t *testing.T) {
	for _, tt := range []struct {
		name, platform, wsl string
		want                []string
	}{
		{"macOS", "darwin", "", []string{"ghostty-window", "kitty-window", "iterm-window", "rio-window", "wezterm-window", "alacritty-window", "terminal-app-window"}},
		{"Linux", "linux", "", []string{"ghostty-window", "kitty-window", "rio-window", "wezterm-window", "alacritty-window", "xdg-terminal", "xterm-window"}},
		{"WSL", "linux", "Ubuntu", []string{"rio-window", "wezterm-window", "alacritty-window", "windows-terminal-wsl", "xdg-terminal"}},
		{"unsupported", "freebsd", "", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := doctorReport{}
			var checked []string
			r.checkDesktopLaunchers(tt.platform, terminalbinding.Origin{WSLDistribution: tt.wsl}, func(name string) error {
				checked = append(checked, name)
				if len(checked) == 2 {
					return nil
				}
				return fmt.Errorf("missing %s", name)
			})
			if !slices.Equal(checked, tt.want) {
				t.Fatalf("checked %v, want %v", checked, tt.want)
			}
			if len(tt.want) == 0 {
				if d := diagnosticFor(t, r, "launchers/desktop-terminal"); d.Status != "info" {
					t.Fatalf("unsupported: %+v", d)
				}
				return
			}
			for i, name := range tt.want {
				d := diagnosticFor(t, r, "launchers/"+name)
				if i == 1 {
					if d.Status != "ok" {
						t.Errorf("available: %+v", d)
					}
				} else if d.Status != "warn" || d.Advice == "" || d.Message != "missing "+name {
					t.Errorf("unavailable: %+v", d)
				}
			}
		})
	}
}

func TestDoctorHerdrApp(t *testing.T) {
	origLook, origOutput := lookPath, commandOutput
	t.Cleanup(func() { lookPath, commandOutput = origLook, origOutput })
	t.Setenv("HC_TERMINAL_SOCKET", "/core.sock")
	for _, tc := range []struct {
		name, terminal, record string
		missing                map[string]bool
		window                 bool
		status, message        string
	}{
		{"absent host", "", "", map[string]bool{"hc": true, "herdr-app": true}, false, "", ""},
		{"missing hc", "", "", map[string]bool{"hc": true}, false, "warn", "hc not found"},
		{"missing app", "", "", map[string]bool{"herdr-app": true}, false, "warn", "herdr-app not found"},
		{"core only", "t3", `{"address":"t3","labels":{"herdr.space":"sp1"}}`, map[string]bool{"herdr-app": true}, false, "ok", "without herdr-app"},
		{"no window", "t3", "", nil, false, "info", "no Herdr window"},
		{"outside core", "", "", nil, true, "info", "not run by herdr-core"},
		{"hidden terminal", "t3", `{"address":"t3","labels":{}}`, nil, true, "warn", "not shown in a Herdr window"},
		{"shown terminal", "t3", `{"address":"t3","labels":{"herdr.space":"sp1","herdr.tab":"tb1"}}`, nil, true, "ok", "shown in space sp1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HC_TERMINAL_ID", tc.terminal)
			lookPath = func(name string) (string, error) {
				if tc.missing[name] {
					return "", fmt.Errorf("%s not installed", name)
				}
				return "/bin/" + name, nil
			}
			commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
				switch {
				case cmd.Path == "/bin/herdr-app" && cmd.Args[1] == "status":
					if !tc.window {
						return nil, fmt.Errorf("no Herdr window")
					}
					return []byte(`{"space":"sp1"}`), nil
				case cmd.Path == "/bin/hc" && cmd.Args[1] == "get":
					return []byte(tc.record), nil
				}
				return nil, fmt.Errorf("unexpected command: %v", cmd.Args)
			}
			r := doctorReport{}
			r.checkHerdrApp()
			if tc.status == "" {
				if len(r.Checks) != 0 {
					t.Fatalf("reported outside a Herdr host: %+v", r.Checks)
				}
				return
			}
			d := diagnosticFor(t, r, "launchers/herdr-app")
			if d.Status != tc.status || !strings.Contains(d.Message, tc.message) {
				t.Fatalf("diagnostic = %+v", d)
			}
		})
	}
}
