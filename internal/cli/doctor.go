package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v3/internal/terminalbinding"
	"github.com/crittylabs/critty/v3/internal/tui"
)

var checkTerminalImages = tui.CheckTerminalImages

type diagnostic struct {
	Check   string `json:"check"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Advice  string `json:"advice,omitempty"`
}

type doctorReport struct {
	Version string       `json:"version"`
	Checks  []diagnostic `json:"checks"`
}

func (r *doctorReport) add(check, status, message, advice string) {
	r.Checks = append(r.Checks, diagnostic{check, status, message, advice})
}

func (r doctorReport) write(w io.Writer, asJSON bool) error {
	if asJSON {
		return printJSON(w, r)
	}
	style := detectOutputStyle(w)
	width, paged := pageWidth(w, style)
	if !paged {
		return r.writeText(w, style, 0)
	}
	var b strings.Builder
	if err := r.writeText(&b, style, width); err != nil {
		return err
	}
	return pageOrPrint(w, b.String())
}

// doctorSections titles the check groups named before the slash in check
// names; other groups use the name itself.
var doctorSections = map[string]string{
	"integrations": "Integrations",
	"project":      "Project trust",
	"filters":      "Markdown fence filters",
	"applications": "Applications",
	"git":          "Git",
	"search":       "Project search",
	"github":       "GitHub pull requests",
	"ai":           "AI reviews",
	"images":       "Images",
	"svg":          "SVG previews",
	"math":         "Math previews",
	"mermaid":      "Mermaid previews",
	"fonts":        "UI fonts",
	"terminal":     "Terminal binding",
	"launchers":    "Review launchers",
	"history":      "Review history",
}

var doctorMarks = map[string]string{"ok": "✓", "error": "✗", "warn": "!", "info": "·"}

// doctorStatusStyles colors the status column for a dark or light background.
func doctorStatusStyles(dark bool) map[string]lipgloss.Style {
	ld := lipgloss.LightDark(dark)
	bold := lipgloss.NewStyle().Bold(true)
	return map[string]lipgloss.Style{
		"ok":    bold.Foreground(ld(lipgloss.Color("#4CAF50"), lipgloss.Green)),
		"error": bold.Foreground(ld(lipgloss.Color("#E8604A"), lipgloss.Red)),
		"warn":  bold.Foreground(ld(lipgloss.Color("#E0A100"), lipgloss.Yellow)),
		"info":  bold.Foreground(ld(lipgloss.Blue, lipgloss.BrightBlue)),
	}
}

// writeText prints the report grouped by section with a status column,
// advice beneath each check, and a summary.  width wraps messages and
// advice when positive; plain output keeps every line whole.
func (r doctorReport) writeText(w io.Writer, style outputStyle, width int) error {
	hs := newHelpStyles(style.dark)
	statuses := doctorStatusStyles(style.dark)
	var b strings.Builder
	if style.color() {
		b.WriteString(tui.BrandVersion(r.Version, style.dark) + hs.meta.Render("  doctor") + "\n")
	} else {
		b.WriteString("critty doctor " + r.Version + "\n")
	}
	const column = 11 // "  ✓ error  "
	for _, section := range r.sections() {
		b.WriteString("\n" + hs.heading.Render(section.title) + "\n")
		nameWidth := 0
		for _, d := range section.checks {
			nameWidth = max(nameWidth, len(checkName(d.Check)))
		}
		for _, d := range section.checks {
			mark := statuses[d.Status].Render(doctorMarks[d.Status] + " " + d.Status)
			fmt.Fprintf(&b, "  %s%s", mark, strings.Repeat(" ", 7-len(d.Status)))
			indent := column
			if nameWidth > 0 {
				b.WriteString(hs.name.Width(nameWidth + 2).Render(checkName(d.Check)))
				indent += nameWidth + 2
			}
			b.WriteString(hanging(wrapDoctorText(d.Message, width-indent), indent) + "\n")
			if d.Advice != "" {
				advice := d.Advice
				if style.color() {
					advice = backquoted.ReplaceAllStringFunc(advice, func(m string) string { return hs.code.Render(m[1 : len(m)-1]) })
				}
				b.WriteString(strings.Repeat(" ", column) + hanging(hs.meta.Render("↳ ")+wrapDoctorText(advice, width-column-2), column+2) + "\n")
			}
		}
	}
	b.WriteString("\n" + r.summary(statuses) + "\n")
	_, err := io.WriteString(style.writer(w), b.String())
	return err
}

func wrapDoctorText(text string, limit int) string {
	if limit < 20 {
		return text
	}
	return wrapWords(text, limit)
}

type doctorSection struct {
	title  string
	checks []diagnostic
}

// sections groups checks by their name prefix in first-seen order.
func (r doctorReport) sections() []doctorSection {
	var sections []doctorSection
	index := map[string]int{}
	for _, d := range r.Checks {
		group, _, _ := strings.Cut(d.Check, "/")
		i, ok := index[group]
		if !ok {
			title := doctorSections[group]
			if title == "" {
				title = group
			}
			i = len(sections)
			index[group] = i
			sections = append(sections, doctorSection{title: title})
		}
		sections[i].checks = append(sections[i].checks, d)
	}
	return sections
}

func checkName(check string) string {
	_, name, _ := strings.Cut(check, "/")
	return name
}

func (r doctorReport) summary(statuses map[string]lipgloss.Style) string {
	counts := map[string]int{}
	for _, d := range r.Checks {
		counts[d.Status]++
	}
	var parts []string
	for _, s := range []struct{ status, singular, plural string }{
		{"error", "error", "errors"}, {"warn", "warning", "warnings"}, {"info", "info", "info"}, {"ok", "ok", "ok"},
	} {
		if n := counts[s.status]; n > 0 {
			noun := s.plural
			if n == 1 {
				noun = s.singular
			}
			parts = append(parts, statuses[s.status].Render(fmt.Sprintf("%d %s", n, noun)))
		}
	}
	if len(parts) == 0 {
		return "No checks ran."
	}
	return "Summary: " + strings.Join(parts, ", ")
}

func newDoctorCommand() *cobra.Command {
	var asJSON bool
	var python string
	var request string
	var notifyOnly bool
	cmd := &cobra.Command{
		Use: "doctor", Aliases: []string{"check"},
		Short: "Diagnose integrations, review history, launchers and previews",
		Long: `Check project and global integrations against this build, Git 2.31+,
GitHub CLI 2.48.0+ and optional ghq for pull request reviews,
Python and MCP requirements for restricted AI reviews, desktop terminal launchers, and multiplexer
image settings. Math checks locate RaTeX and LaTeX/dvipng on PATH.
RaTeX autodetection reads PNG CLI help; no formulas are rendered and TeX
packages are not checked. History checks report backup capacity, idle records, and interrupted
cleanup with suggested commands. They inspect saved records without deleting data.
Desktop checks inspect installed applications and commands without
opening windows or testing automation permission.
Doctor reads global settings and runs probes from a private temporary
directory.  It checks executables and runs optional availability tests
for all named filters and applications, including unused presets.
It does not run filter or application commands.  Only use trusted tools,
global tests and environment settings.  Probes run with your permissions.
In a foreground terminal, doctor also tests a local marker round trip with a
three-second wait, without launching an agent. It writes the marker to the TTY,
keeping redirected JSON clean. Terminals without a readable multiplexer pane
or active tfil are skipped.
Use --terminal-request with a prepared, displayed marker to test terminal binding.
Add --terminal-notify-only to require a filter notification and skip discovered
pane screens. This consumes that one-time request; no review is opened.
Use --python to check the dedicated Python environment used for Codex reviews.

No AI service is contacted and no persistent settings are changed. Herdr TUI checks read local
configuration, not the running server or a remote client's configuration. Image
support is probed on the current foreground TTY; without one, the check is skipped.
Errors return exit status 1; optional features and unverified settings produce
warnings or informational results. The former check command remains an alias.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			if notifyOnly && request == "" {
				return fmt.Errorf("--terminal-notify-only requires --terminal-request")
			}
			r := doctorReport{Version: versionString()}
			r.checkIntegrations(integrations())
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			restore, err := enterDoctorDirectory(cwd)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, restore()) }()
			r.checkProjectSettings(cwd)
			r.checkGit()
			r.checkProjectSearch()
			r.checkCommands(cmd.Context())
			r.checkGitHubCLI()
			r.checkGHQ()
			r.checkAI(python)
			r.checkImages()
			r.checkSVG()
			r.checkMath()
			r.checkMermaid()
			r.checkNerdFonts()
			r.checkHistory(cwd)
			r.checkTerminalBinding(request, notifyOnly)
			origin := terminalbinding.CaptureOrigin(os.Getpid())
			r.checkDesktopLaunchers(runtime.GOOS, origin, func(name string) error {
				return (&desktopLaunch{name: name, origin: origin}).check()
			})
			r.checkHerdrApp()
			r.checkWorkspaceHosts()
			r.checkRex()
			if err := r.write(cmd.OutOrStdout(), asJSON); err != nil {
				return err
			}
			n := 0
			for _, d := range r.Checks {
				if d.Status == "error" {
					n++
				}
			}
			if n != 0 {
				return fmt.Errorf("%d diagnostic error(s)", n)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&notifyOnly, "terminal-notify-only", false, "require a terminal filter notification for the marker test")
	cmd.Flags().StringVar(&request, "terminal-request", "", "test a prepared visible terminal marker without opening a review")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print a structured diagnostic report")
	cmd.Flags().StringVar(&python, "python", "python3", "Python executable used for restricted AI reviews")
	return cmd
}

func (r *doctorReport) checkProjectSearch() {
	if bin, err := lookPath("rg"); err == nil {
		if out, err := doctorOutput(bin, "--version"); err == nil {
			version, _, _ := strings.Cut(string(out), "\n")
			r.add("search/rg", "ok", version+" at "+bin, "")
		} else {
			r.add("search/rg", "warn", "cannot run "+bin, "Check the ripgrep installation.")
		}
		return
	}
	if bin, err := lookPath("grep"); err == nil {
		_, err := doctorOutput(bin, "-EnIH", "--null", "--color=always", "-e", "test", "--", os.DevNull)
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			r.add("search/rg", "info", "ripgrep unavailable, using grep -E at "+bin, "Install ripgrep for faster searches.")
			return
		}
	}
	r.add("search/rg", "warn", "neither ripgrep nor a compatible grep is available", "Install ripgrep (rg) to enable project search.")
}

func (r *doctorReport) checkWorkspaceHosts() {
	d := workspaceDetector{}
	const check = "launchers/orca"
	_, err := lookPath(terminalbinding.WorkspaceExecutable("orca"))
	if err != nil {
		if d.environmentPresent() {
			r.add(check, "warn", "orca CLI not found on PATH", "Install the desktop app and its matching CLI.")
		}
		return
	}
	if !d.environmentPresent() {
		r.add(check, "info", "orca CLI is available; no invoking workspace identity", "Run this check from a workspace terminal or agent.")
		return
	}
	c, ok := d.environmentContext().(workspaceContext)
	if !ok {
		r.add(check, "warn", "incomplete orca workspace identity", "Open a new Orca workspace terminal or agent.")
		return
	}
	if err := checkWorkspaceLauncher(c); err != nil {
		r.add(check, "warn", err.Error(), "Check that the local workspace is still open and the app and CLI versions match.")
		return
	}
	r.add(check, "ok", "local orca workspace is available", "")
}

func (r *doctorReport) checkIntegrations(reg map[string][]integrationFile) {
	names := make([]string, 0, len(reg))
	for name := range reg {
		if name != "prompts" { // Custom prompts need not match bundled templates.
			names = append(names, name)
		}
	}
	sort.Strings(names)
	installed := 0
	checked := map[string]bool{}
	for _, name := range names {
		for _, global := range []bool{false, true} {
			files := reg[name]
			present := false
			for _, f := range files {
				dest, err := integrationDest(f, global)
				if err != nil {
					r.add("integrations", "error", "cannot resolve installation path", "")
					continue
				}
				absolute, err := filepath.Abs(dest)
				if err == nil && checked[absolute] {
					continue
				}
				if _, err := os.Lstat(dest); !os.IsNotExist(err) {
					present = true
				}
			}
			if !present {
				continue
			}
			installed++
			fix := "From the project root, reinstall with `critty install --force " + name + "`."
			if global {
				fix = "From your home directory, reinstall with `critty install --force " + name + "`."
			}
			for _, f := range files {
				dest, err := integrationDest(f, global)
				if err != nil {
					continue
				}
				absolute, err := filepath.Abs(dest)
				if err == nil {
					if checked[absolute] {
						continue
					}
					checked[absolute] = true
				}
				want, err := f.content()
				if err != nil {
					r.add("integrations", "error", "cannot read bundled resource: "+dest, "")
				} else if match, err := matchesIntegration(dest, want); err != nil {
					r.add("integrations", "error", "missing or unreadable: "+dest, fix)
				} else if !match {
					r.add("integrations", "error", "stale: "+dest, fix)
				} else {
					r.add("integrations", "ok", dest, "")
				}
			}
		}
	}
	if installed == 0 {
		r.add("integrations", "info", "no bundled integrations found", "Use `critty install <agent>` to install them.")
	}
}

// Project integration paths can point to special files or very large files.
func matchesIntegration(path string, want []byte) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(len(want))+1))
	return bytes.Equal(data, want), err
}

// All probes are local, have closed stdin and a bounded execution time.
func doctorOutput(bin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = time.Second
	return commandOutput(cmd)
}

func (r *doctorReport) checkAI(python string) {
	for _, tool := range []string{"claude", "codex"} {
		if path, err := lookPath(tool); err == nil {
			r.add("ai/"+tool, "ok", "available: "+path, "CLI options, authentication and restricted tool access must be verified when launching a review.")
		} else {
			r.add("ai/"+tool, "info", "not on PATH (optional reviewer)", "")
		}
	}
	bin, err := lookPath(python)
	if err != nil {
		r.add("ai/python", "warn", "Python executable not found", "Choose Python 3.11+ with `critty doctor --python /path/to/venv/bin/python` for the Codex MCP setup, or Python 3.10+ for the Claude posting gate. Static Claude reviews with relayed findings need no Python.")
		return
	}
	const probe = `import json, sys
from importlib.metadata import version
sdk = False
mcp = "unavailable"
try:
    mcp = version("mcp")
except Exception:
    pass
try:
    from mcp.server import MCPServer
    from mcp.server.mcpserver.exceptions import ToolError
    sdk = True
except Exception:
    pass
print(json.dumps({"major": sys.version_info.major, "minor": sys.version_info.minor, "mcp": mcp, "sdk": sdk}))`
	out, err := doctorOutput(bin, "-I", "-B", "-c", probe)
	var env struct {
		Major int    `json:"major"`
		Minor int    `json:"minor"`
		MCP   string `json:"mcp"`
		SDK   bool   `json:"sdk"`
	}
	if err != nil || json.Unmarshal(out, &env) != nil || env.Major == 0 {
		r.add("ai/python", "warn", "could not inspect the selected Python environment", "Run the selected interpreter directly and check its installation.")
		return
	}
	status := "ok"
	if env.Major < 3 || env.Major == 3 && env.Minor < 10 {
		status = "warn"
	}
	r.add("ai/claude-python", status, fmt.Sprintf("Python %d.%d: %s", env.Major, env.Minor, bin), "The Claude posting gate requires Python 3.10+; static reviews with relayed findings need no Python.")
	status = "ok"
	if env.Major < 3 || env.Major == 3 && env.Minor < 11 {
		status = "warn"
	}
	r.add("ai/codex-python", status, fmt.Sprintf("Python %d.%d", env.Major, env.Minor), "Restricted Codex reviews require Python 3.11+.")
	requirements, err := skillContent.ReadFile("skill/critty-ai-review/scripts/codex-review-requirements.txt")
	if err != nil {
		r.add("ai/mcp", "error", "cannot read bundled MCP requirements", "")
		return
	}
	expected := strings.TrimPrefix(strings.TrimSpace(string(requirements)), "mcp==")
	status = "ok"
	if !env.SDK || env.MCP != expected {
		status = "warn"
	}
	message := "MCP SDK: " + env.MCP + " (required " + expected + ")"
	if !env.SDK {
		message += "; required server API could not be imported"
	}
	advice := ""
	if status != "ok" {
		advice = mcpInstallAdvice(bin, expected, requirements)
	}
	r.add("ai/mcp", status, message, advice)
}

func mcpInstallAdvice(python, version string, requirements []byte) string {
	reg := integrations()
	names := make([]string, 0, len(reg))
	for name := range reg {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, f := range reg[name] {
			if filepath.Base(f.dest) != "codex-review-requirements.txt" {
				continue
			}
			for _, global := range []bool{false, true} {
				path, err := integrationDest(f, global)
				if err != nil {
					continue
				}
				if match, err := matchesIntegration(path, requirements); err != nil || !match {
					continue
				}
				path, err = filepath.Abs(path)
				if err == nil {
					return "Install into this environment: " + shellEscape(python) + " -m pip install -r " + shellEscape(path)
				}
			}
		}
	}
	return "Install into this environment: " + shellEscape(python) + " -m pip install " + shellEscape("mcp=="+version)
}

func (r *doctorReport) checkImages() {
	result, err := checkTerminalImages()
	switch {
	case err != nil:
		r.add("images/terminal", "warn", "image check failed: "+err.Error(), "Retry from the review terminal. If terminal input remains altered, run `stty sane`.")
	case !result.Checked:
		r.add("images/terminal", "info", "skipped: "+result.Reason, "Run `critty doctor` in the foreground of the review terminal.")
	case result.Supported:
		r.add("images/terminal", "ok", result.Reason, "")
	default:
		r.add("images/terminal", "warn", result.Reason, "Check image forwarding settings and the terminal's Kitty graphics support with Unicode placeholders. Use Images (`I`) in the review to retry.")
	}

	if os.Getenv("TMUX") != "" {
		args := []string{"show-options", "-g", "-v", "allow-passthrough"}
		label := "global setting (no pane identity available)"
		if pane := os.Getenv("TMUX_PANE"); pane != "" {
			args = []string{"show-options", "-A", "-p", "-v", "-t", pane, "allow-passthrough"}
			label = "current pane"
		}
		out, err := doctorOutput("tmux", args...)
		value := strings.TrimSpace(string(out))
		status := "warn"
		if err == nil && (value == "on" || value == "all") {
			status = "ok"
		} else if err != nil || value != "off" {
			value = "unknown"
		}
		r.add("images/tmux", status, "allow-passthrough="+value+"; "+label, "For image forwarding, enable `allow-passthrough on` in tmux; pane overrides and every nested multiplexer must also allow graphics.")
	} else {
		r.add("images/tmux", "info", "not in a tmux environment; runtime setting not queried", "Run `critty doctor` in the review terminal to inspect its tmux pane.")
	}
	if _, err := lookPath("herdr"); err == nil || (herdrDetector{}).environmentPresent() {
		r.checkHerdrImages()
	}

}

func (r *doctorReport) checkHerdrImages() {
	path := os.Getenv("HERDR_CONFIG_PATH")
	if path == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			r.add("images/herdr", "warn", "cannot locate local Herdr TUI configuration", "")
			return
		}
		// Herdr TUI uses ~/.config on Unix, including macOS.
		if home, err := os.UserHomeDir(); err == nil && os.PathSeparator == '/' {
			base = filepath.Join(home, ".config")
		}
		path = filepath.Join(base, "herdr", "config.toml")
	}
	var cfg struct {
		Terminal struct {
			KittyGraphics *bool `toml:"kitty_graphics"`
		} `toml:"terminal"`
		Experimental struct {
			KittyGraphics *bool `toml:"kitty_graphics"`
		} `toml:"experimental"`
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		data, err = nil, nil
	}
	if err == nil {
		err = toml.Unmarshal(data, &cfg)
	}
	if err != nil {
		r.add("images/herdr", "warn", "local configuration unreadable or invalid: "+path, "Check `herdr config check`; running server and remote client settings are not inspected.")
		return
	}
	enabled := cfg.Terminal.KittyGraphics
	if enabled == nil {
		enabled = cfg.Experimental.KittyGraphics
	}
	status, message := "info", "kitty_graphics unset (current Herdr TUI default: true)"
	advice := "This checks local config only; running server and remote client settings may differ."
	if enabled != nil {
		message = fmt.Sprintf("kitty_graphics=%t in %s", *enabled, path)
		if !*enabled {
			status = "warn"
			advice = "Set `[terminal] kitty_graphics = true` for images. Restart the server or reattach the client after changing it. " + advice
		}
	}
	r.add("images/herdr", status, message, advice)
}

// Check every supported launcher for this platform, independently of launch priority
// and the SSH policy. Availability does not establish permission to open a window.
func (r *doctorReport) checkDesktopLaunchers(platform string, origin terminalbinding.Origin, check func(string) error) {
	names := desktopOrder(platform, terminalbinding.Origin{WSLDistribution: origin.WSLDistribution})
	if len(names) == 0 {
		r.add("launchers/desktop-terminal", "info", "no built-in desktop terminal launcher for "+platform, "Use a multiplexer or custom launcher.")
		return
	}
	if platform == "linux" && origin.WSLDistribution != "" {
		names = append(names, "xdg-terminal")
	}
	for _, name := range names {
		if err := check(name); err != nil {
			advice := "Install the application and its required scripting support, or use another launcher."
			if spec, ok := terminalCLIs[name]; ok && (name != "ghostty-window" || platform == "linux") {
				advice = "Install " + spec.binary + " and make its CLI available on PATH."
				if origin.WSLDistribution != "" && spec.windows {
					advice = "Make " + spec.binary + ".exe and wsl.exe available on the WSL PATH."
				}
			}
			switch name {
			case "xdg-terminal":
				advice = "Install xdg-terminal-exec and configure a supported terminal desktop entry."
			case "windows-terminal-wsl":
				advice = "Install Windows Terminal and make wt.exe and wsl.exe available on the WSL PATH."
			case "xterm-window":
				advice = "Install xterm and provide an X11 display or Xwayland with DISPLAY set."
			}
			r.add("launchers/"+name, "warn", err.Error(), advice)
			continue
		}
		r.add("launchers/"+name, "ok", "available (window creation is not tested)", "")
	}
}

// The Herdr desktop app shows reviews as tabs only for terminals it runs.
// Reported only where the app or herdr-core is present.
func (r *doctorReport) checkHerdrApp() {
	const check = "launchers/herdr-app"
	terminal := os.Getenv("HC_TERMINAL_ID")
	_, hcErr := lookPath("hc")
	appBin, appErr := lookPath("herdr-app")
	if hcErr != nil && appErr != nil && terminal == "" {
		return
	}
	if hcErr != nil {
		r.add(check, "warn", "hc not found on PATH", "Install herdr-core, which the Herdr desktop app installs, and make `hc` available on PATH.")
		return
	}
	if appErr != nil && terminal == "" {
		r.add(check, "warn", "herdr-app not found on PATH", "Install the Herdr desktop app; opening it links `herdr-app` into ~/.local/bin.")
		return
	}
	if appErr == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := commandOutput(exec.CommandContext(ctx, appBin, "status")); err != nil {
			r.add(check, "info", "no Herdr window is open", "Open the Herdr desktop app; reviews started from its terminals open as tabs there.")
			return
		}
	}
	if terminal == "" {
		r.add(check, "info", "Herdr window is open; this terminal is not run by herdr-core", "Run `critty doctor` from a terminal inside the Herdr desktop app to check its placement.")
		return
	}
	space, _, err := herdrAppPlace(herdrAppContext{socket: terminalbinding.HCSocketPath(), terminal: terminal})
	if err != nil {
		r.add(check, "warn", err.Error(), "Reviews from a terminal that herdr-core runs outside a window fall back to a desktop terminal; start the agent from a tab in the app.")
		return
	}
	if appErr != nil {
		r.add(check, "ok", "terminal "+terminal+" is shown in space "+space+"; without herdr-app, review tabs open unfocused", "Expected on a machine reached through `hc machine`; on the computer that runs the window, opening the Herdr desktop app links `herdr-app` into ~/.local/bin.")
		return
	}
	r.add(check, "ok", "terminal "+terminal+" is shown in space "+space+" (tab creation is not tested)", "")
}

func init() { rootCmd.AddCommand(newDoctorCommand()) }
