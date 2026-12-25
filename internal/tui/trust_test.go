package tui

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/config"
)

func TestTrustPrompt(t *testing.T) {
	for _, tc := range []struct {
		key  rune
		want config.TrustStatus
	}{
		{tea.KeyEnter, config.Unknown},
		{tea.KeyEscape, config.Unknown},
		{'n', config.Untrusted},
		{'y', config.Trusted},
	} {
		p := &trustPrompt{root: "/project", decision: config.Unknown}
		p.Update(tea.PasteMsg{Content: "y"})
		if p.decision != config.Unknown {
			t.Fatal("paste granted trust")
		}
		_, cmd := p.Update(tea.KeyPressMsg{Code: tc.key})
		if cmd == nil || p.decision != tc.want {
			t.Fatalf("key %q: got %s, want %s", tc.key, p.decision, tc.want)
		}
	}
}

func TestRequiredProjectTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	open := func() tea.Model {
		return WithRequiredProjectTrust(AppModel{}, root, nil)
	}
	for _, tc := range []struct {
		key  rune
		want config.TrustStatus
	}{
		{tea.KeyEscape, config.Unknown},
		{'n', config.Untrusted},
		{'y', config.Trusted},
	} {
		prompt, ok := open().(*trustPrompt)
		if !ok || !prompt.requireTrust {
			t.Fatal("expected destination trust prompt")
		}
		prompt.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		view := ansi.Strip(prompt.View().Content)
		if !strings.Contains(view, "Untrust once") || strings.Contains(view, "Cancel") {
			t.Fatalf("destination trust choices: %s", view)
		}
		model, cmd := prompt.Update(tea.KeyPressMsg{Code: tc.key})
		if tc.want == config.Trusted {
			if app, ok := model.(AppModel); !ok || !app.access.trusted {
				t.Fatal("trust did not open the viewer")
			}
		} else if !isQuit(cmd) {
			t.Fatalf("key %q did not cancel the viewer", tc.key)
		}
		if status, err := config.ProjectTrust(root); err != nil || status != tc.want {
			t.Fatalf("saved trust = %s, %v; want %s", status, err, tc.want)
		}
	}
	if app, ok := open().(AppModel); !ok || !app.access.trusted {
		t.Fatal("saved trust should open the viewer without another prompt")
	}
}

func TestTrustOnce(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(strconv.FormatBool(live), func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "note.md")
			if err := os.WriteFile(path, []byte("Note"), 0o600); err != nil {
				t.Fatal(err)
			}
			app := NewFileBrowser(path, root, false, AppConfig{})
			if live {
				app.setProjectAccess(root, config.Untrusted)
				app.openTrustDialog()
				app.updateTrustDialog(tea.KeyPressMsg{Code: 't'})
			} else {
				p := WithRequiredProjectTrust(app, root, nil).(*trustPrompt)
				p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				_, regions := p.layout()
				for _, region := range regions {
					if region.action.focus == grantTrustOnce {
						model, _ := p.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: region.rect.left, Y: region.rect.top})
						app = model.(AppModel)
						break
					}
				}
			}
			if app.access == nil || !app.access.trusted || app.trustDialog != nil {
				t.Fatal("Trust once did not enable trust")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(config.GlobalPath()), "trust")); !os.IsNotExist(err) {
				t.Fatalf("Trust once wrote trust storage: %v", err)
			}
			if reopened, ok := WithProjectTrust(NewFileBrowser(path, root, false, AppConfig{}), root, nil).(AppModel); !ok || !reopened.access.trusted {
				t.Fatal("same-process viewer lost temporary trust")
			}
			app.openTrustDialog()
			app.updateTrustDialog(tea.KeyPressMsg{Code: 'n'})
			if app.access.trusted {
				t.Fatal("explicit revocation did not clear temporary trust")
			}
		})
	}
}

func TestTrustPromptMouseAfterResize(t *testing.T) {
	p := &trustPrompt{root: "/project\nname", decision: config.Unknown}
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	p.Update(tea.WindowSizeMsg{Width: 36, Height: 12})
	view, regions := p.layout()
	if !strings.Contains(ansi.Strip(view.Content), `/project\nname`) {
		t.Fatal(view.Content)
	}
	p.offset = 100
	view, regions = p.layout()
	rows := strings.Split(ansi.Strip(view.Content), "\n")
	top := regions[0].rect.top
	if !strings.Contains(rows[top-2], "untrust") || strings.TrimSpace(rows[top-1]) != "" {
		t.Fatal(view.Content)
	}
	for _, r := range regions {
		if r.action.focus == grantTrust {
			p.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: r.rect.left, Y: r.rect.top})
		}
	}
	if p.decision != config.Trusted {
		t.Fatal("click missed Trust")
	}
}

func TestTrustPromptStyles(t *testing.T) {
	defer initAdaptiveStylesWithBackground(terminalIsDark, terminalBackground)
	p := &trustPrompt{root: "/project"}
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, bg := range []color.Color{color.White, color.Black} {
		p.Update(tea.BackgroundColorMsg{Color: bg})
		screen := p.View().Content
		cyan := textColors.cyan
		if !terminalIsDark {
			cyan = headerPathCyan
		}
		if !hasForeground(screen, cyan, "/project") {
			t.Fatalf("missing directory color on %v: %q", bg, screen)
		}
		for _, cmd := range []string{"critty trust", "critty untrust"} {
			if !strings.Contains(ansi.Strip(screen), inlineCodeOpenBlock+cmd+inlineCodeCloseBlock) ||
				!hasForeground(screen, mdCodeStyle.GetForeground(), cmd) {
				t.Fatalf("missing inline code for %q on %v: %q", cmd, bg, screen)
			}
		}
	}
}

func TestTrustFilterExamples(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "project")
	for _, path := range []string{"notes", "nested/.project"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	rules := config.MarkdownFilters{
		parent:                       {{Name: "sort", Lang: "list"}, {Name: "sort", Lang: "lines"}},
		filepath.Join(dir, "nested"): {{Name: "other-project"}},
		filepath.Join(dir, "notes"):  {{Name: "preset:obaq-base"}, {Name: "format\ntext"}, {Name: "extra"}},
	}
	// A review can grant trust for future views even when it runs no filters.
	app := AppModel{rootMarkers: []string{".project"}}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := WithProjectTrust(app, dir, rules).(*trustPrompt)
	if !slices.Equal(p.examples, []string{"sort", "preset:obaq-base", "format\ntext"}) {
		t.Fatalf("filter examples = %q", p.examples)
	}
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	screen := ansi.Strip(p.View().Content)
	if !strings.Contains(screen, "Examples of filters") || !strings.Contains(screen, inlineCodeOpenBlock+`format\ntext`+inlineCodeCloseBlock) {
		t.Fatal(screen)
	}
	rules[dir] = nil
	delete(rules, filepath.Join(dir, "notes"))
	p = WithProjectTrust(app, dir, rules).(*trustPrompt)
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	screen = strings.Join(strings.Fields(ansi.Strip(p.View().Content)), " ")
	if strings.Contains(screen, "Examples of filters") || !strings.Contains(screen, "filters you enable later") {
		t.Fatal(screen)
	}
}

func TestProjectTrustGate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(dir, "note.md")
	if err := os.WriteFile(note, []byte("```base\nquery\n```\n\n```other\nplain\n```\n"), 0600); err != nil {
		t.Fatal(err)
	}
	open := func() tea.Model {
		app := NewFileBrowser(note, dir, false, AppConfig{MarkdownFilters: config.MarkdownFilters{
			dir: {
				{Lang: "base", Test: []string{"touch", "tested"}, Filter: []string{"touch", "filtered"}},
				{Lang: "other", Filter: []string{"cat"}, Exclude: []string{"note.md"}},
			},
		}})
		return WithProjectTrust(app, dir, app.markdownFilters)
	}
	p := open().(*trustPrompt)
	p.Update(tea.WindowSizeMsg{Width: 42, Height: 12})
	if !strings.Contains(ansi.Strip(p.View().Content), "Trust this project?") {
		t.Fatal("missing trust prompt")
	}
	model, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	app := model.(AppModel)
	if status, err := config.ProjectTrust(p.root); err != nil || status != config.Unknown {
		t.Fatalf("one-time restriction persisted: %s %v", status, err)
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	loaded, _ := app.updateMessage(app.loadDocuments()())
	app = loaded.(AppModel)
	app.finishMarkdownFilters(app.prepareMarkdownFilters()().(markdownFiltersLoaded))
	if app.prepareMarkdownFilters() != nil || app.tab().markdownFilterState.eligible {
		t.Fatal("restricted filters scheduled a refresh")
	}
	for _, name := range []string{"tested", "filtered"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("ran a restricted command: %s", name)
		}
	}
	app.focused = contentPane
	for line := 1; line <= 7; line++ {
		app.tab().cursorLine = line
		footer := ansi.Strip(app.renderFooter())
		if strings.Contains(footer, "Filter skipped (untrusted project)") != (line <= 3) {
			t.Fatalf("line %d: %s", line, footer)
		}
	}
	app.openFocusedSource(false)
	if !strings.Contains(app.locationError, "Restricted project") || app.linkChoices.application != nil {
		t.Fatal("restricted view allowed registered applications")
	}
	t.Setenv("EDITOR", "vi")
	ready := browserTestMessage[sourceEditorReadyMsg](t, app.openFocusedSource(true))
	if ready.err != nil || ready.cmd.Args[len(ready.cmd.Args)-1] != note {
		t.Fatalf("restricted view editor = %v, %v", ready.cmd, ready.err)
	}
	p = open().(*trustPrompt)
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	_, regions := p.layout()
	for _, region := range regions {
		if region.action.focus == grantTrust {
			p.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: region.rect.left, Y: region.rect.top})
		}
	}
	trusted, ok := open().(AppModel)
	if !ok || !trusted.allowsProjectPath(note) || len(trusted.markdownFilters) == 0 {
		t.Fatal("trusted view did not reopen with filters")
	}
	if err := config.SetProjectTrust(p.root, config.Untrusted); err != nil {
		t.Fatal(err)
	}
	restricted := open().(AppModel)
	if restricted.allowsProjectPath(note) {
		t.Fatal("revoked decision ignored")
	}
}

func TestChangeProjectTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	const source = "```list\n- Pear\n- Apple\n```\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	filters := config.MarkdownFilters{dir: {{Name: "sort", Lang: "list", Filter: []string{"sort"}}}}
	app := NewFileBrowser(path, dir, false, AppConfig{
		NerdFonts: true, Project: "Sample", Topic: "Review", MarkdownFilters: filters,
		RemoteImageHosts: []string{"example.org"}, MathRaTeX: "off",
	})
	p := WithProjectTrust(app, dir, filters).(*trustPrompt)
	model, _ := p.choose(cancelTrust)
	app = model.(AppModel)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 124, Height: 28})
	loaded, _ := app.updateMessage(app.loadDocuments()())
	app = loaded.(AppModel)
	app.focused = contentPane
	app.tab().cursorLine = 2
	app.finishMarkdownFilters(app.prepareMarkdownFilters()().(markdownFiltersLoaded))
	bar := ansi.Strip(app.renderReviewBar())
	if !strings.Contains(bar, app.project+" \ue0d7 Restricted \ue0b0") || strings.Index(bar, "Review") < strings.Index(bar, "Restricted") {
		t.Fatal(bar)
	}
	click := func(label string) {
		t.Helper()
		rect, ok := buttonRect(app.renderReviewBar(), 0, label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		app, _ = updateApp(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: rect.left, Y: rect.top})
		if app.trustDialog == nil || !strings.Contains(ansi.Strip(app.View().Content), "sort") {
			t.Fatalf("missing trust prompt or filter examples for %q in %q", label, ansi.Strip(app.renderReviewBar()))
		}
	}
	click("Restricted")
	app, _ = pressKeyCmd(app, tea.KeyEscape)
	if status, err := config.ProjectTrust(p.root); err != nil || status != config.Unknown || app.trustDialog != nil {
		t.Fatalf("cancel saved a decision: %s, %v", status, err)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt | tea.ModShift})
	if app.trustDialog == nil {
		t.Fatal("M-S-t did not open trust dialog")
	}
	old := app.access
	// Deliver jobs explicitly to verify that a late result cannot reinstate a preview.
	next, _ := app.updateMessage(tea.KeyPressMsg{Code: 'y'})
	app = next.(AppModel)
	if old.ctx.Err() == nil || !app.allowsProjectPath(path) || strings.Contains(app.renderReviewBar(), "Restricted") ||
		!app.remoteImages.Allows("https://example.org/image.png") {
		t.Fatal("trust did not update the current view")
	}
	result := app.prepareMarkdownFilters()().(markdownFiltersLoaded)
	app.finishMarkdownFilters(result)
	if !strings.HasPrefix(app.tab().doc.Content, "- Apple") {
		t.Fatalf("filter not applied: %q", app.tab().doc.Content)
	}
	click(app.project)
	_, regions := app.trustDialog.layout()
	for _, region := range regions {
		if region.action.focus == denyTrust {
			app, _ = updateApp(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: region.rect.left, Y: region.rect.top})
			break
		}
	}
	if status, err := config.ProjectTrust(p.root); err != nil || status != config.Untrusted {
		t.Fatalf("untrust not saved: %s, %v", status, err)
	}
	app.finishMarkdownFilters(result)
	if app.allowsProjectPath(path) || app.tab().doc.Content != source || app.remoteImages.Allows("https://example.org/image.png") ||
		!app.markdownFilterPending {
		t.Fatal("revocation retained trusted results or accepted a stale job")
	}
	app = pressAltKey(app, 'T')
	if app.trustDialog == nil {
		t.Fatal("M-T did not reopen trust dialog")
	}
}

func TestRestrictedPreviews(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	note := filepath.Join(dir, "note.md")
	const source = "Before\n\n```md\n$$\nx\n+y\n$$\n```\n\n$x$\n\n![Local](image.png)\n\n```mermaid\ngraph LR\nA-->B\n```\n"
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(note, []byte(source))
	write(filepath.Join(dir, "image.png"), previewPNG(t, 10, 10))
	t.Setenv("PATH", bin)
	for _, name := range []string{"latex", "dvipng", "ratex", "merman-cli"} {
		write(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"))
	}
	app := NewFileBrowser(note, dir, false, AppConfig{MathRaTeX: "ratex", RemoteImageHosts: []string{"example.org"}})
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	app.setProjectAccess(root, config.Untrusted)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	loaded, _ := app.updateMessage(app.loadDocuments()())
	app = loaded.(AppModel)
	app.focused = contentPane
	loaded, _ = app.updateMessage(app.prepareImage()())
	app = loaded.(AppModel)
	refs := app.tab().markdownImages
	if len(refs) != 4 || refs[3].renderKind != renderedMermaid || app.remoteImages.Allows("https://example.org/image.png") {
		t.Fatalf("unexpected previews: %+v", refs)
	}
	if msg := app.loadMarkdownImage(2)().(imageLoadedMsg); msg.err != nil {
		t.Fatal(msg.err)
	}
	for line := 1; line <= 10; line++ {
		app.tab().cursorLine = line
		footer := ansi.Strip(app.renderFooter())
		if strings.Contains(footer, "LaTeX skipped (untrusted project)") != (line >= 3 && line <= 8) {
			t.Fatalf("line %d: %s", line, footer)
		}
	}
	// RaTeX failed on the single-line expression, so the fallback now matters.
	app.finishImageLoad(app.loadMarkdownImage(1)().(imageLoadedMsg))
	if footer := ansi.Strip(app.renderFooter()); !strings.Contains(footer, "LaTeX skipped") {
		t.Fatal(footer)
	}
}

func TestRestrictedRendererDiscovery(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("PROBE_MARKER", filepath.Join(root, "probed"))
	script := "#!/bin/sh\n: > \"$PROBE_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(root, "render"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "render"), filepath.Join(bin, "render")); err != nil {
		t.Fatal(err)
	}
	app := NewApp(filepath.Join(root, "note.md"), AppConfig{})
	app.setProjectAccess(root, config.Untrusted)
	if _, err := os.Stat(os.Getenv("PROBE_MARKER")); !os.IsNotExist(err) {
		t.Fatal("ran project renderer before or without trust")
	}
}

func TestTrustedProjectBoundaries(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	app := AppModel{rootMarkers: []string{".project"}}
	app.setProjectAccess(root, config.Trusted)
	for _, name := range []string{"nested/.git", "marked/.project", "vault/.obsidian", "normal"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"nested", "marked", "vault", "link", "normal"} {
		if got := app.allowsProjectPath(filepath.Join(dir, name)); got != (name == "normal") {
			t.Errorf("allowed %s: %v", name, got)
		}
		if got := app.allowsLocalImage(filepath.Join(dir, name)); got != (name == "normal") {
			t.Errorf("allowed preview in %s: %v", name, got)
		}
	}
}

func TestIndependentDirectoryTrustBoundary(t *testing.T) {
	root := newGitRepo(t)
	for _, name := range []string{"src/tracked.md", "src/untracked.md", "scratch/note.md"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGitIn(t, root, "add", "src/tracked.md")
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	app := AppModel{}
	app.setProjectAccess(root, config.Trusted)
	if !app.allowsProjectPath(filepath.Join(root, "src/untracked.md")) || app.allowsProjectPath(filepath.Join(root, "scratch/note.md")) {
		t.Fatal("worktree trust should include untracked files in tracked directories but exclude independent directories")
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, previewPNG(t, 16, 8), 0600); err != nil {
		t.Fatal(err)
	}
	app.openLightbox(imageTarget{path: outside}, nil)
	if app.locationError != previewBoundaryMessage || app.restrictedLabel() != "" {
		t.Fatalf("trusted project boundary: error = %q, restricted = %q", app.locationError, app.restrictedLabel())
	}
	app.setProjectAccess(filepath.Join(root, "scratch"), config.Trusted)
	if !app.allowsProjectPath(filepath.Join(root, "scratch/note.md")) || app.allowsProjectPath(filepath.Join(root, "src/untracked.md")) {
		t.Fatal("independent directory trust should stay within its own project")
	}
}

func TestInheritAgentTrustPrompt(t *testing.T) {
	for _, choice := range []int{grantTrust, denyTrust, cancelTrust} {
		t.Run(strconv.Itoa(choice), func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("CRITTY_TRUST_AGENT", "claude")
			claude := t.TempDir()
			t.Setenv("CRITTY_TRUST_CLAUDE_CONFIG_DIR", claude)
			root, err := config.TrustRoot(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(map[string]any{"projects": map[string]any{root: map[string]bool{"hasTrustDialogAccepted": true}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(claude, ".claude.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "note.md")
			if err := os.WriteFile(path, []byte("sample\n"), 0600); err != nil {
				t.Fatal(err)
			}
			app := NewFileBrowser(path, root, false, AppConfig{})
			p, ok := WithProjectTrust(app, root, nil).(*trustPrompt)
			if !ok || p.offerAgent != "claude" {
				t.Fatal("missing Claude trust offer")
			}
			p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			if screen := ansi.Strip(p.View().Content); !strings.Contains(screen, "Inherit Claude Code project trust?") || !strings.Contains(screen, "trust_claude") {
				t.Fatal(screen)
			}
			model, _ := p.choose(choice)
			cfg, err := config.Load("")
			if err != nil {
				t.Fatal(err)
			}
			if choice == grantTrust {
				if next, ok := model.(AppModel); !ok || !next.access.trusted || cfg.TrustClaude == nil || !*cfg.TrustClaude {
					t.Fatal("grant did not enable inherited trust")
				}
				if d, err := config.LookupProjectTrust(root); err != nil || d.Source != "claude" {
					t.Fatalf("inherited decision = %+v, %v", d, err)
				}
				return
			}
			if next, ok := model.(*trustPrompt); !ok || next.offerAgent != "" {
				t.Fatal("ordinary project trust prompt did not follow")
			}
			if choice == denyTrust && (cfg.TrustClaude == nil || *cfg.TrustClaude) || choice == cancelTrust && cfg.TrustClaude != nil {
				t.Fatal("provider preference did not reflect the answer")
			}
		})
	}
}

func TestAgentReviewDefersProjectTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CRITTY_TRUST_AGENT", "claude")
	claude := t.TempDir()
	t.Setenv("CRITTY_TRUST_CLAUDE_CONFIG_DIR", claude)
	root, err := config.TrustRoot(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"projects": map[string]any{root: map[string]bool{"hasTrustDialogAccepted": true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claude, ".claude.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	open := func(dir string, wantTrusted bool) AppModel {
		t.Helper()
		model := NewApp(filepath.Join(dir, "note.md"), AppConfig{})
		result := WithReviewProjectTrust(model, dir, nil)
		app, ok := result.(AppModel)
		if !ok || app.access.trusted != wantTrusted {
			t.Fatalf("review for %q should open directly with trusted=%t, got %T", dir, wantTrusted, result)
		}
		return app
	}
	app := open(root, false)
	app.openTrustDialog()
	if app.trustDialog == nil || app.trustDialog.offerAgent != "claude" || app.trustDialog.current != config.Untrusted {
		t.Fatal("expected the inheritance offer while the review remains restricted")
	}
	app.updateTrustDialog(tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.trustDialog == nil || app.trustDialog.offerAgent != "" {
		t.Fatal("Decide project should show the ordinary trust dialog")
	}
	app.updateTrustDialog(tea.KeyPressMsg{Code: tea.KeyEscape})
	if decision, err := config.LookupProjectTrust(root); err != nil || decision.Status != config.Unknown {
		t.Fatalf("opening a restricted review or canceling changed the decision: %+v, %v", decision, err)
	}
	app = open(root, false)
	app.openTrustDialog()
	app.updateTrustDialog(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if !app.access.trusted || app.trustDialog != nil {
		t.Fatal("enabling inheritance should trust the open review and dismiss the dialog")
	}
	open(root, true)
	other, err := config.TrustRoot(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	open(other, false)
	if _, ok := WithRequiredProjectTrust(AppModel{}, other, nil).(*trustPrompt); !ok {
		t.Fatal("a viewer that requires trust should still prompt")
	}
	if err := config.SetProjectTrust(root, config.Untrusted); err != nil {
		t.Fatal(err)
	}
	open(root, false)
	t.Setenv("CRITTY_TRUST_AGENT", "")
	if _, ok := WithReviewProjectTrust(AppModel{}, other, nil).(*trustPrompt); !ok {
		t.Fatal("a manual review should still prompt on first visit")
	}
}
