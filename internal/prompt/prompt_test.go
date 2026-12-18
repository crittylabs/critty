package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v4/internal/config"
)

func TestFinishPromptDirectoryPrecedence(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dirs := []string{
		filepath.Join(configHome, "critty", "prompts"),
		filepath.Join(project, ".critty", "prompts"),
	}
	ctx := Context{Approved: true, Mode: "diff"}
	assertPrompt := func(overrides map[string]config.PromptOverride, want string) {
		t.Helper()
		if got, err := RenderFinish(overrides, project, ctx); err != nil || got != want {
			t.Fatalf("prompt = %q, %v; want %q", got, err, want)
		}
	}
	for i, dir := range dirs {
		if i == 1 {
			if err := config.SetProjectTrust(project, config.Trusted); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		// A newer generic prompt also overrides an older mode-specific one.
		if err := os.WriteFile(filepath.Join(dir, "on_finish_approved.diff.md"), []byte("mode-specific"), 0o644); err != nil {
			t.Fatal(err)
		}
		assertPrompt(nil, "mode-specific")
		if err := os.Remove(filepath.Join(dir, "on_finish_approved.diff.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "on_finish_approved.md"), []byte(dir), 0o644); err != nil {
			t.Fatal(err)
		}
		assertPrompt(nil, dir)
		if err := os.WriteFile(filepath.Join(dir, "on_finish_approved.diff.md"), []byte("older mode-specific"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := config.SetProjectTrust(project, config.Untrusted); err != nil {
		t.Fatal(err)
	}
	assertPrompt(nil, "older mode-specific")
	assertPrompt(map[string]config.PromptOverride{"on_finish_approved": {Value: "inline:configured"}}, "configured")
}

func TestCheckFinishPrompts(t *testing.T) {
	project := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	source := config.GlobalPath()
	for _, tc := range []struct{ name, value, want string }{
		{"missing file", "file:missing.md", "missing.md"},
		{"syntax", "inline:{{", "unclosed action"},
		{"misspelled field in inactive branch", "inline:{{if .approved}}{{.missing}}{{end}}", "unknown field .missing"},
		{"sample type error", "inline:{{len .unresolved_count}}", "error calling len"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prompts := map[string]config.PromptOverride{
				"on_finish_unresolved:diff": {Value: tc.value, Source: source},
				"on_finish_unresolved":      {Value: "inline:shadowed"},
			}
			problems := CheckFinish(prompts, project, Context{Mode: "diff"})
			if len(problems) != 1 || !strings.Contains(problems[0].Error(), tc.want) ||
				!strings.Contains(problems[0].Error(), source) || !strings.Contains(problems[0].Error(), "on_finish_unresolved:diff") {
				t.Fatalf("diagnostics = %v", problems)
			}
			if problems := CheckFinish(prompts, project, Context{Mode: "files"}); len(problems) != 0 {
				t.Fatalf("unrelated mode reported problems: %v", problems)
			}
		})
	}
}
