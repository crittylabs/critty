package tui

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/config"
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
	if err := os.WriteFile(note, []byte("```base\nquery\n```\n"), 0600); err != nil {
		t.Fatal(err)
	}
	open := func() tea.Model {
		app := NewFileBrowser(note, dir, false, AppConfig{MarkdownFilters: config.MarkdownFilters{
			dir: {{Lang: "base", Filter: []string{"cat"}}},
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
	if app.prepareMarkdownFilters() != nil || app.prepareImage() != nil {
		t.Fatal("restricted view started automatic processing")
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
	}
}
