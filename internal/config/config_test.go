package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestLauncherConfigPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, project string
		want          []string
	}{
		{"inherit", "", []string{"mux", "custom:global"}},
		{"override", `launchers = ["custom:project", "mux"]`, []string{"custom:project", "mux"}},
		{"clear", `launchers = []`, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, project := t.TempDir(), t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", home)
			writeConfig(t, GlobalPath(), `launchers = ["mux", "custom:global"]`)
			writeConfig(t, ProjectPath(project), tc.project)
			cfg, err := Load(project)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.Launchers, tc.want) {
				t.Fatalf("Launchers = %v, want %v", cfg.Launchers, tc.want)
			}
		})
	}
}

func TestPRWatchConfig(t *testing.T) {
	const enabled = "pr_watch = true\npr_watch_interval_minutes = 5"
	for _, tc := range []struct {
		name, global, project string
		watch                 bool
		minutes               int
	}{
		{"default", "", "", false, 3},
		{"inherit", enabled, "", true, 5},
		{"disable in project", enabled, "pr_watch = false", false, 5},
		{"shorter interval", enabled, "pr_watch_interval_minutes = 1", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			project := t.TempDir()
			writeConfig(t, GlobalPath(), tc.global)
			writeConfig(t, ProjectPath(project), tc.project)
			cfg, err := Load(project)
			if err != nil || cfg.PRWatch != tc.watch || cfg.PRWatchIntervalMinutes != tc.minutes {
				t.Fatalf("watch config = %+v, err = %v", cfg, err)
			}
		})
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, n := range []string{"0", "-1", "9223372036854775807"} {
		writeConfig(t, GlobalPath(), "pr_watch_interval_minutes = "+n)
		if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "pr_watch_interval_minutes") {
			t.Errorf("interval %s: %v", n, err)
		}
	}
}

func TestTextconvConfigPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, global, project string
		want                  []string
	}{
		{"default", "", "", nil},
		{"inherit", `textconv_drivers = ["plist", "cp932"]`, "", []string{"plist", "cp932"}},
		{"replace", `textconv_drivers = ["image"]`, `textconv_drivers = ["plist"]`, []string{"plist"}},
		{"disable", `textconv_drivers = ["plist"]`, `textconv_drivers = []`, []string{}},
		{"wildcards", `textconv_drivers = ["*"]`, `textconv_drivers = ["plist*", "cp93?"]`, []string{"plist*", "cp93?"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			project := t.TempDir()
			writeConfig(t, GlobalPath(), tc.global)
			writeConfig(t, ProjectPath(project), tc.project)
			cfg, err := Load(project)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.TextconvDrivers, tc.want) {
				t.Fatalf("TextconvDrivers = %v, want %v", cfg.TextconvDrivers, tc.want)
			}
		})
	}
}

func TestInvalidTextconvPattern(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeConfig(t, GlobalPath(), `textconv_drivers = ["["]`)
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "textconv_drivers") {
		t.Fatalf("invalid pattern error = %v", err)
	}
}

func TestMathExecutableIsGlobalOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	writeConfig(t, GlobalPath(), `math_ratex = '/opt/ratex/render'`)
	writeConfig(t, ProjectPath(project), `math_ratex = '/untrusted/render'`)
	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MathRaTeX != "/opt/ratex/render" {
		t.Fatalf("repository selected executable: %q", cfg.MathRaTeX)
	}
	for _, value := range []string{"", "auto", "off", "render"} {
		writeConfig(t, GlobalPath(), fmt.Sprintf("math_ratex = %q", value))
		cfg, err := Load(project)
		if err != nil || cfg.MathRaTeX != value {
			t.Fatalf("setting %q: config=%+v, err=%v", value, cfg, err)
		}
	}
	writeConfig(t, GlobalPath(), `math_ratex = './render'`)
	if _, err := Load(project); err == nil {
		t.Fatal("relative executable accepted")
	}
}

func TestRemoteImageHostsAreGlobalOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	writeConfig(t, ProjectPath(project), `remote_image_hosts = ["project.example.org"]`)
	cfg, err := Load(project)
	if err != nil || len(cfg.RemoteImageHosts) != 0 {
		t.Fatalf("repository enabled image fetches: config=%+v, err=%v", cfg, err)
	}
	writeConfig(t, GlobalPath(), `remote_image_hosts = ["images.example.org", ".cdn.example.org", "asset-*.example.org"]`)
	cfg, err = Load(project)
	if err != nil || !slices.Equal(cfg.RemoteImageHosts, []string{"images.example.org", ".cdn.example.org", "asset-*.example.org"}) {
		t.Fatalf("global allowlist was not preserved: config=%+v, err=%v", cfg, err)
	}
	writeConfig(t, GlobalPath(), `remote_image_hosts = ["asset-?.example.org"]`)
	if _, err := Load(project); err == nil || !strings.Contains(err.Error(), "remote_image_hosts") {
		t.Fatalf("invalid allowlist error = %v", err)
	}
}

func TestRemoteImageCacheLimitIsGlobalOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	writeConfig(t, ProjectPath(project), "remote_image_cache_max_bytes = 1")
	for _, tc := range []struct {
		name, global string
		want         int64
	}{
		{"default", "", 256 << 20},
		{"custom", "remote_image_cache_max_bytes = 134217728", 128 << 20},
		{"disabled", "remote_image_cache_max_bytes = 0", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeConfig(t, GlobalPath(), tc.global)
			cfg, err := Load(project)
			if err != nil || cfg.RemoteImageCacheMaxBytes != tc.want {
				t.Fatalf("cache bytes: config=%+v, err=%v, want=%d", cfg, err, tc.want)
			}
		})
	}
	writeConfig(t, GlobalPath(), "remote_image_cache_max_bytes = -1")
	if _, err := Load(project); err == nil || !strings.Contains(err.Error(), "remote_image_cache_max_bytes") {
		t.Fatalf("invalid cache limit error = %v", err)
	}
}

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMergesGlobalAndProject(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	project := t.TempDir()

	writeConfig(t, GlobalPath(), `
		author = "Global Author"
		quiet = true
		cleanup_on_approve = true
		ignore_patterns = ["*.lock"]
		root_markers = [".svn"]
		[prompts]
		on_finish_approved = "inline:global"
		on_finish_unresolved = "inline:global"
	`)
	writeConfig(t, ProjectPath(project), `
		author = "Project Author"
		quiet = false
		ignore_patterns = ["*.min.js", "*.lock"]
		root_markers = [".project", ".svn"]
		[prompts]
		on_finish_unresolved = "inline:project"
	`)

	cfg, err := Load(project)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}

	if cfg.Author != "Project Author" {
		t.Errorf("Author = %q, want project override", cfg.Author)
	}
	if cfg.Quiet {
		t.Error("project quiet=false should override global true")
	}
	if !cfg.CleanupOnApprove {
		t.Error("global cleanup_on_approve=true should enable cleanup")
	}
	want := []string{"*.lock", "*.min.js"}
	if len(cfg.IgnorePatterns) != len(want) {
		t.Fatalf("IgnorePatterns = %v, want union %v", cfg.IgnorePatterns, want)
	}
	if !slices.Equal(cfg.RootMarkers, []string{".svn", ".project"}) {
		t.Fatalf("RootMarkers = %v", cfg.RootMarkers)
	}
	if cfg.Prompts["on_finish_unresolved"] != "inline:project" {
		t.Errorf("project prompt should win, got %q", cfg.Prompts["on_finish_unresolved"])
	}
	if cfg.Prompts["on_finish_approved"] != "inline:global" {
		t.Errorf("global prompt should survive, got %q", cfg.Prompts["on_finish_approved"])
	}
}

func TestRootMarkersRequireNames(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, name := range []string{"", ".", "..", "/absolute", "nested/file", `nested\file`} {
		writeConfig(t, GlobalPath(), fmt.Sprintf("root_markers = [%q]", name))
		if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "root_markers") {
			t.Errorf("marker %q: %v", name, err)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	if cfg.CleanupOnApprove {
		t.Error("cleanup_on_approve should default to false")
	}
	if cfg.Split {
		t.Fatal("split should default to false")
	}
	if cfg.History.Start != "auto" || cfg.History.End != "auto" || cfg.History.KeepDays != 30 || cfg.History.MaxBytes != 1<<30 {
		t.Fatalf("unexpected default history policy: %+v", cfg.History)
	}
}

func TestSplitConfig(t *testing.T) {
	for _, tc := range []struct {
		name, global, project string
		want                  bool
	}{
		{"global", "split = true", "", true},
		{"project disables", "split = true", "split = false", false},
		{"project enables", "split = false", "split = true", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			project := t.TempDir()
			writeConfig(t, GlobalPath(), tc.global)
			writeConfig(t, ProjectPath(project), tc.project)
			cfg, err := Load(project)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Split != tc.want {
				t.Fatalf("split = %v, want %v", cfg.Split, tc.want)
			}
		})
	}
}

func TestHistoryPolicyIsGlobalOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	writeConfig(t, ProjectPath(project), `[history]
start = "delete"
end = "delete"
keep_days = 1
max_bytes = 1
`)
	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.History.Start != "auto" || cfg.History.End != "auto" {
		t.Fatalf("project enabled automatic deletion: %+v", cfg.History)
	}
	writeConfig(t, GlobalPath(), `[history]
start = "archive"
end = "ask"
keep_days = 7
max_bytes = 12345
`)
	cfg, err = Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.History.Start != "archive" || cfg.History.End != "ask" || cfg.History.KeepDays != 7 || cfg.History.MaxBytes != 12345 {
		t.Fatalf("global policy not respected: %+v", cfg.History)
	}
	writeConfig(t, GlobalPath(), `[history]
end = "typo"
`)
	if _, err := Load(project); err == nil {
		t.Fatal("invalid history policy accepted")
	}
}

func TestMermaidConfigurationIsGlobalOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	writeConfig(t, GlobalPath(), "mermaid_merman='wrapper'\nmermaid_mmdr='off'\nmermaid_fonts=['/fonts/sans.ttf']")
	writeConfig(t, ProjectPath(project), "mermaid_merman='/untrusted/renderer'\nmermaid_mmdr='/untrusted/fallback'\nmermaid_fonts=['/untrusted/font.ttf']")
	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MermaidMerman != "wrapper" || cfg.MermaidMmdr != "off" || len(cfg.MermaidFonts) != 1 || cfg.MermaidFonts[0] != "/fonts/sans.ttf" {
		t.Fatalf("project overrode renderer: %+v", cfg)
	}
	for _, text := range []string{"mermaid_merman='./wrapper'", "mermaid_mmdr='bin/mmdr'", "mermaid_fonts=['relative.ttf']"} {
		writeConfig(t, GlobalPath(), text)
		if _, err := Load(project); err == nil {
			t.Fatalf("invalid configuration accepted: %s", text)
		}
	}
}

func TestReadingSettingsPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, project string
		width         int
		numbers       bool
		smartCase     bool
	}{
		{"inherit", "", 80, true, false},
		{"reset", "max_wrap_width = 0\nline_numbers = false\nsmart_case = true", 0, false, true},
		{"replace", "max_wrap_width = 60", 60, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			project := t.TempDir()
			writeConfig(t, GlobalPath(), "max_wrap_width = 80\nline_numbers = true\nsmart_case = false")
			writeConfig(t, ProjectPath(project), tc.project)
			cfg, err := Load(project)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.MaxWrapWidth != tc.width || cfg.LineNumbers == nil || *cfg.LineNumbers != tc.numbers ||
				cfg.SmartCase == nil || *cfg.SmartCase != tc.smartCase {
				t.Fatalf("config=%+v", cfg)
			}
		})
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeConfig(t, GlobalPath(), "max_wrap_width = -1")
	if _, err := Load(""); err == nil {
		t.Fatal("negative width accepted")
	}
}

func TestGlobalDropIns(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(filepath.Dir(GlobalPath()), "config.d")
	writeConfig(t, GlobalPath(), "quiet = true\nlaunchers = ['mux']\n[history]\nkeep_days = 12")
	writeConfig(t, filepath.Join(dir, "90-local.toml"), "quiet = false\nlaunchers = []\n[history]\narchive_dir = '/archive'\n[prompts]\nfinish = 'local'")
	writeConfig(t, filepath.Join(dir, "10-shared.toml"), "[prompts]\nfinish = 'shared'\nother = 'kept'")
	writeConfig(t, filepath.Join(dir, "ignore.txt"), "invalid [")
	project := t.TempDir()
	writeConfig(t, ProjectPath(project), "author = 'Project'\n[history]\nkeep_days = 99\n[prompts]\nother = 'project'")

	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Quiet || cfg.Launchers == nil || len(cfg.Launchers) != 0 || cfg.History.KeepDays != 12 ||
		cfg.History.ArchiveDir != "/archive" || cfg.Author != "Project" {
		t.Fatalf("unexpected merged configuration: %+v", cfg)
	}
	prompts, err := LoadPromptOverrides(project)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]PromptOverride{
		"finish": {Value: "local", Source: filepath.Join(dir, "90-local.toml")},
		"other":  {Value: "project", Source: ProjectPath(project)},
	}
	if !reflect.DeepEqual(prompts, want) {
		t.Fatalf("prompt overrides = %+v, want %+v", prompts, want)
	}
}
