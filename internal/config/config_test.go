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

func TestGlobalSettingsIgnoreProject(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	projectConfig := filepath.Join(project, ".critty.toml")
	writeConfig(t, projectConfig, `
		launchers = ["custom:project", "mux"]
		pr_watch = true
		pr_watch_interval_minutes = 1
		textconv_drivers = ["*"]
		math_ratex = "/untrusted/render"
		mermaid_merman = "/untrusted/renderer"
		mermaid_mmdr = "/untrusted/fallback"
		mermaid_fonts = ["/untrusted/font.ttf"]
		remote_image_hosts = ["project.example.org"]
		remote_image_cache_max_bytes = 1
		[history]
		start = "delete"
		end = "delete"
		keep_days = 1
		max_bytes = 1
	`)
	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Launchers) != 0 || cfg.PRWatch || cfg.PRWatchIntervalMinutes != 3 || len(cfg.TextconvDrivers) != 0 ||
		cfg.MathRaTeX != "" || cfg.MermaidMerman != "" || cfg.MermaidMmdr != "" || len(cfg.MermaidFonts) != 0 ||
		len(cfg.RemoteImageHosts) != 0 || cfg.RemoteImageCacheMaxBytes != 256<<20 ||
		cfg.History.Start != "auto" || cfg.History.End != "auto" || cfg.History.KeepDays != 30 || cfg.History.MaxBytes != 1<<30 {
		t.Fatalf("project changed global defaults: %+v", cfg)
	}
	writeConfig(t, GlobalPath(), `
		launchers = ["mux", "custom:global"]
		pr_watch = true
		pr_watch_interval_minutes = 5
		textconv_drivers = ["plist*", "cp93?"]
		math_ratex = "/opt/ratex/render"
		mermaid_merman = "wrapper"
		mermaid_mmdr = "off"
		mermaid_fonts = ["/fonts/sans.ttf"]
		remote_image_hosts = ["images.example.org", ".cdn.example.org", "asset-*.example.org"]
		remote_image_cache_max_bytes = 134217728
		[history]
		start = "archive"
		end = "ask"
		keep_days = 7
		max_bytes = 12345
	`)
	check := func(t *testing.T) {
		t.Helper()
		cfg, err := Load(project)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cfg.Launchers, []string{"mux", "custom:global"}) || !cfg.PRWatch || cfg.PRWatchIntervalMinutes != 5 ||
			!slices.Equal(cfg.TextconvDrivers, []string{"plist*", "cp93?"}) {
			t.Fatalf("project changed launcher, watch or textconv settings: %+v", cfg)
		}
		if cfg.MathRaTeX != "/opt/ratex/render" || cfg.MermaidMerman != "wrapper" || cfg.MermaidMmdr != "off" ||
			!slices.Equal(cfg.MermaidFonts, []string{"/fonts/sans.ttf"}) ||
			!slices.Equal(cfg.RemoteImageHosts, []string{"images.example.org", ".cdn.example.org", "asset-*.example.org"}) ||
			cfg.RemoteImageCacheMaxBytes != 128<<20 {
			t.Fatalf("project changed renderer or remote image settings: %+v", cfg)
		}
		if cfg.History.Start != "archive" || cfg.History.End != "ask" || cfg.History.KeepDays != 7 || cfg.History.MaxBytes != 12345 {
			t.Fatalf("project changed history policy: %+v", cfg.History)
		}
	}
	t.Run("override", check)
	writeConfig(t, projectConfig, "launchers = []\npr_watch = false\ntextconv_drivers = []")
	t.Run("clear", check)
}

func TestGlobalSettingValues(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, tc := range []struct {
		math     string
		cache    int64
		drivers  string
		textconv []string
	}{
		{"", 256 << 20, "[]", nil},
		{"auto", 128 << 20, `["plist", "cp932"]`, []string{"plist", "cp932"}},
		{"off", 0, `["plist"]`, []string{"plist"}},
		{"render", 0, "[]", nil},
	} {
		writeConfig(t, GlobalPath(), fmt.Sprintf("math_ratex = %q\nremote_image_cache_max_bytes = %d\ntextconv_drivers = %s", tc.math, tc.cache, tc.drivers))
		cfg, err := Load("")
		if err != nil || cfg.MathRaTeX != tc.math || cfg.RemoteImageCacheMaxBytes != tc.cache || !slices.Equal(cfg.TextconvDrivers, tc.textconv) {
			t.Fatalf("math=%q, cache=%d, textconv=%v: config=%+v, err=%v", tc.math, tc.cache, tc.textconv, cfg, err)
		}
	}
}

func TestInvalidGlobalSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, tc := range []struct{ field, value string }{
		{"pr_watch_interval_minutes", "0"},
		{"pr_watch_interval_minutes", "-1"},
		{"pr_watch_interval_minutes", "9223372036854775807"},
		{"textconv_drivers", `["["]`},
		{"math_ratex", "'./render'"},
		{"mermaid_merman", "'./wrapper'"},
		{"mermaid_mmdr", "'bin/mmdr'"},
		{"mermaid_fonts", "['relative.ttf']"},
		{"remote_image_hosts", `["asset-?.example.org"]`},
		{"remote_image_cache_max_bytes", "-1"},
		{"history.end", "'typo'"},
		{"max_wrap_width", "-1"},
	} {
		t.Run(tc.field+"="+tc.value, func(t *testing.T) {
			writeConfig(t, GlobalPath(), tc.field+" = "+tc.value)
			if _, err := Load(""); err == nil || !strings.Contains(err.Error(), strings.Split(tc.field, ".")[0]) {
				t.Fatalf("invalid setting %s=%s: %v", tc.field, tc.value, err)
			}
		})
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

func configDropIn() string {
	return filepath.Join(filepath.Dir(GlobalPath()), "config.d", "local.toml")
}

func TestIgnoresProjectSettingsEvenWhenTrusted(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{".critty.toml", ".critty/config.toml", ".critty/config.d/local.toml"} {
		writeConfig(t, filepath.Join(project, path), "invalid [")
	}
	if err := SetProjectTrust(project, Trusted); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(project); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPromptOverrides(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMergesGlobalAndDropIn(t *testing.T) {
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
	writeConfig(t, configDropIn(), `
		author = "Local Author"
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

	if cfg.Author != "Local Author" {
		t.Errorf("Author = %q, want drop-in override", cfg.Author)
	}
	if cfg.Quiet {
		t.Error("drop-in quiet=false should override global true")
	}
	if !cfg.CleanupOnApprove {
		t.Error("global cleanup_on_approve=true should enable cleanup")
	}
	want := []string{"*.lock", "*.min.js"}
	if !slices.Equal(cfg.IgnorePatterns, want) {
		t.Fatalf("IgnorePatterns = %v, want union %v", cfg.IgnorePatterns, want)
	}
	if !slices.Equal(cfg.RootMarkers, []string{".svn", ".project"}) {
		t.Fatalf("RootMarkers = %v", cfg.RootMarkers)
	}
	if cfg.Prompts["on_finish_unresolved"] != "inline:project" {
		t.Errorf("drop-in prompt should win, got %q", cfg.Prompts["on_finish_unresolved"])
	}
	if cfg.Prompts["on_finish_approved"] != "inline:global" {
		t.Errorf("global prompt should survive, got %q", cfg.Prompts["on_finish_approved"])
	}
}

func TestApplications(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	writeConfig(t, GlobalPath(), `
		[keybindings.applications]
		a = "preset:obsidian"
		b = "preset:vscode"
		e = "editor"
		r = "preset:vim"
		[applications.editor]
		command = ["old"]
		[applications.Unbound]
		command = ["unused"]
	`)
	writeConfig(t, filepath.Join(filepath.Dir(GlobalPath()), "config.d", "apps.toml"), `
		[keybindings.applications]
		b = "Tree"
		r = ""
		c = "preset:vscode"
		[applications.editor]
		name = "Editor"
		terminal = true
		command = ["edit", "{file}"]
		test = "command -v edit"
		[applications.Tree]
		file = false
		directory = true
		command = ["tree", "{file}"]
		test = ["tree", "--version"]
	`)
	writeConfig(t, filepath.Join(project, ".critty.toml"), `
		[keybindings.applications]
		a = "editor"
		[applications.editor]
		command = ["untrusted"]
	`)
	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	files := cfg.ApplicationBindings.ForTarget(false, nil)
	dirs := cfg.ApplicationBindings.ForTarget(true, nil)
	if len(files) != 3 || files["a"].Name != "Obsidian" || !files["e"].Terminal || files["e"].Command[0] != "edit" ||
		len(files["e"].Test) != 3 || files["e"].Test[2] != "command -v edit" || !slices.Equal(dirs["b"].Test, []string{"tree", "--version"}) ||
		len(dirs) != 2 || dirs["b"].Name != "Tree" || !slices.Equal(dirs["c"].Command, []string{"code", "{file}"}) ||
		!slices.Contains(files["c"].Command, "--goto") {
		t.Fatalf("files = %#v, directories = %#v", files, dirs)
	}
}

func TestInvalidApplications(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, bad := range []string{
		`keybindings.applications.ab = "preset:vim"`,
		`applications."preset:vim".command = ["other"]`,
		`applications.Editor = { command = ["open"], test = [] }`,
		`keybindings.applications.a = "unknown"`,
		`applications.Editor.command = []`,
		`applications.Editor.command = ["./local"]`,
		`applications.Editor = { command = ["open"], targets = [] }`,
		`applications.Editor = { command = ["open"], targets = ["other"] }`,
		`applications.Editor = { command = ["open"], targets = ["language:"] }`,
		`applications.Editor = { command = ["open"], targets = ["glob:["] }`,
		`applications.Editor = { command = ["open"], targets = ["regexp:("] }`,
	} {
		writeConfig(t, GlobalPath(), bad)
		if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "applications") {
			t.Errorf("configuration %q: %v", bad, err)
		}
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

func TestReadingSettingsPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, project      string
		globalSplit, split bool
		width              int
		numbers            bool
		smartCase          bool
	}{
		{"inherit", "", true, true, 80, true, false},
		{"reset", "max_wrap_width = 0\nline_numbers = false\nsmart_case = true\nsplit = false", true, false, 0, false, true},
		{"replace", "max_wrap_width = 60\nsplit = true", false, true, 60, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			project := t.TempDir()
			writeConfig(t, GlobalPath(), fmt.Sprintf("max_wrap_width = 80\nline_numbers = true\nsmart_case = false\nsplit = %t", tc.globalSplit))
			writeConfig(t, configDropIn(), tc.project)
			cfg, err := Load(project)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Split != tc.split || cfg.MaxWrapWidth != tc.width || cfg.LineNumbers == nil || *cfg.LineNumbers != tc.numbers ||
				cfg.SmartCase == nil || *cfg.SmartCase != tc.smartCase {
				t.Fatalf("config=%+v", cfg)
			}
		})
	}
}

func TestGlobalDropIns(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(filepath.Dir(GlobalPath()), "config.d")
	writeConfig(t, GlobalPath(), "author = 'Global'\nquiet = true\nlaunchers = ['mux']\n[history]\nkeep_days = 12")
	writeConfig(t, filepath.Join(dir, "90-local.toml"), "quiet = false\nlaunchers = []\n[history]\narchive_dir = '/archive'\n[prompts]\nfinish = 'local'")
	writeConfig(t, filepath.Join(dir, "10-shared.toml"), "[prompts]\nfinish = 'shared'\nother = 'kept'")
	writeConfig(t, filepath.Join(dir, "ignore.txt"), "invalid [")
	project := t.TempDir()
	writeConfig(t, filepath.Join(project, ".critty.toml"), "author = 'Project'\n[history]\nkeep_days = 99\n[prompts]\nother = 'project'")

	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Quiet || cfg.Launchers == nil || len(cfg.Launchers) != 0 || cfg.History.KeepDays != 12 ||
		cfg.History.ArchiveDir != "/archive" || cfg.Author != "Global" {
		t.Fatalf("unexpected merged configuration: %+v", cfg)
	}
	prompts, err := LoadPromptOverrides()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]PromptOverride{
		"finish": {Value: "local", Source: filepath.Join(dir, "90-local.toml")},
		"other":  {Value: "kept", Source: filepath.Join(dir, "10-shared.toml")},
	}
	if !reflect.DeepEqual(prompts, want) {
		t.Fatalf("prompt overrides = %+v, want %+v", prompts, want)
	}
}
