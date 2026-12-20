// Package config loads global Critty settings.
package config

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/history"
	"github.com/crittylabs/critty/v4/internal/remoteimage"
	"github.com/crittylabs/critty/v4/internal/syntax"
	"github.com/crittylabs/critty/v4/internal/xdg"
)

// Config is the resolved (merged) configuration.
type Config struct {
	MaxFrontmatterLines int `json:"max_frontmatter_lines"`

	MaxWrapWidth     int               `json:"max_wrap_width"`
	LineNumbers      *bool             `json:"line_numbers,omitempty"`
	SmartCase        *bool             `json:"smart_case,omitempty"`
	Syntax           syntax.Config     `json:"syntax,omitempty"`
	SyntaxRules      *syntax.Rules     `json:"-"`
	NerdFonts        string            `json:"nerd_fonts"`
	MermaidMerman    string            `json:"mermaid_merman,omitempty"`
	MermaidMmdr      string            `json:"mermaid_mmdr,omitempty"`
	MermaidFonts     []string          `json:"mermaid_fonts,omitempty"`
	MathRaTeX        string            `json:"math_ratex,omitempty"`
	RemoteImageHosts []string          `json:"remote_image_hosts,omitempty"`
	History          history.Policy    `json:"history"`
	Output           string            `json:"output,omitempty"`
	Author           string            `json:"author,omitempty"`
	Split            bool              `json:"split,omitempty"`
	IgnorePatterns   []string          `json:"ignore_patterns,omitempty"`
	RootMarkers      []string          `json:"root_markers,omitempty"`
	TrustMise        bool              `json:"trust_mise,omitempty"`
	TrustCodex       *bool             `json:"trust_codex,omitempty"`
	TrustClaude      *bool             `json:"trust_claude,omitempty"`
	Launchers        []string          `json:"launchers,omitempty"`
	TextconvDrivers  []string          `json:"textconv_drivers,omitempty"`
	Quiet            bool              `json:"quiet,omitempty"`
	CleanupOnApprove bool              `json:"cleanup_on_approve,omitempty"`
	DisableStats     bool              `json:"disable_stats,omitempty"`
	Prompts          map[string]string `json:"prompts,omitempty"`

	Applications        map[string]Application `json:"applications,omitempty"`
	Keybindings         Keybindings            `json:"keybindings,omitzero"`
	ApplicationBindings ApplicationBindings    `json:"-"`

	PRWatch                bool `json:"pr_watch"`
	PRWatchIntervalMinutes int  `json:"pr_watch_interval_minutes"`

	RemoteImageCacheMaxBytes int64 `json:"remote_image_cache_max_bytes"`

	MarkdownFilters   MarkdownFilters           `json:"-"`
	FilterDefinitions map[string]MarkdownFilter `json:"-"`

	// ProjectRoot is the directory project-relative paths are resolved
	// against.  Not part of the file format.
	ProjectRoot string `json:"-"`
	TrustRoot   string `json:"-"`
}

// fileConfig is the on-disk shape; booleans are pointers so a later file
// can explicitly override a global true with false.
type fileConfig struct {
	Filters             map[string]fenceFilterDefinition `toml:"filters"`
	Projects            map[string]any                   `toml:"projects"`
	MaxFrontmatterLines *int                             `toml:"max_frontmatter_lines"`

	MaxWrapWidth     *int                             `toml:"max_wrap_width"`
	LineNumbers      *bool                            `toml:"line_numbers"`
	SmartCase        *bool                            `toml:"smart_case"`
	Syntax           syntax.Config                    `toml:"syntax"`
	NerdFonts        *string                          `toml:"nerd_fonts"`
	MermaidMerman    *string                          `toml:"mermaid_merman"`
	MermaidMmdr      *string                          `toml:"mermaid_mmdr"`
	MermaidFonts     []string                         `toml:"mermaid_fonts"`
	MathRaTeX        *string                          `toml:"math_ratex"`
	RemoteImageHosts []string                         `toml:"remote_image_hosts"`
	History          historyConfig                    `toml:"history"`
	Output           string                           `toml:"output"`
	Author           string                           `toml:"author"`
	Split            *bool                            `toml:"split"`
	IgnorePatterns   []string                         `toml:"ignore_patterns"`
	RootMarkers      []string                         `toml:"root_markers"`
	TrustMise        *bool                            `toml:"trust_mise"`
	TrustCodex       *bool                            `toml:"trust_codex"`
	TrustClaude      *bool                            `toml:"trust_claude"`
	Applications     map[string]applicationDefinition `toml:"applications"`
	Keybindings      Keybindings                      `toml:"keybindings"`
	Launchers        []string                         `toml:"launchers"`
	TextconvDrivers  []string                         `toml:"textconv_drivers"`
	Quiet            *bool                            `toml:"quiet"`
	CleanupOnApprove *bool                            `toml:"cleanup_on_approve"`
	DisableStats     *bool                            `toml:"disable_stats"`
	Prompts          map[string]string                `toml:"prompts"`

	PRWatch                *bool `toml:"pr_watch"`
	PRWatchIntervalMinutes *int  `toml:"pr_watch_interval_minutes"`

	RemoteImageCacheMaxBytes *int64 `toml:"remote_image_cache_max_bytes"`
}

type historyConfig struct {
	Start      *string `toml:"start"`
	End        *string `toml:"end"`
	KeepDays   *int    `toml:"keep_days"`
	ArchiveDir *string `toml:"archive_dir"`
	MaxBytes   *int64  `toml:"max_bytes"`
}

func override[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

// globalPaths returns the main file followed by drop-ins in filename order.
func globalPaths() ([]string, error) {
	main := GlobalPath()
	dir := filepath.Join(filepath.Dir(main), "config.d")
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("reading config directory %s: %w", dir, err)
	}
	paths := []string{main}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".toml") {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths, nil
}

// GlobalPath returns the global config file path.
func GlobalPath() string {
	return filepath.Join(xdg.ConfigHome(), "config.toml")
}

// Load merges the global settings and resolves syntax patterns against projectRoot.
func Load(projectRoot string) (*Config, error) {
	cfg := &Config{MaxFrontmatterLines: 5, PRWatchIntervalMinutes: 3, NerdFonts: "auto", RemoteImageCacheMaxBytes: remoteimage.DefaultCacheMaxBytes}

	paths, err := globalPaths()
	if err != nil {
		return nil, err
	}
	filters := markdownFilterConfig{definitions: map[string]fenceFilterDefinition{
		"preset:obsidian-base": {
			Languages: []string{"base"},
			Command:   []string{"sh", "-c", obsidianBaseQuery, "obsidian-base", "path={input.base}"},
			Test:      []string{"/bin/sh", "-ec", "command -v obsidian"},
		},
		"preset:obaq-base": {
			Languages: []string{"base"},
			Command:   []string{"obaq", "-l", "bases", "-e", "@-", "-f", "markdown", "-t", "{file}"},
			Test:      []string{"/bin/sh", "-ec", "command -v obaq"},
		},
		"preset:obaq-dataviewjs": {
			Languages: []string{"dataviewjs"},
			Command:   []string{"obaq", "-l", "dataviewjs", "-e", "@-", "-f", "markdown", "-t", "{file}"},
			Test:      []string{"/bin/sh", "-ec", "command -v obaq"},
		},
	}}
	for _, path := range paths {
		global, err := readFile(path)
		if err != nil {
			return nil, err
		}
		if global == nil {
			continue
		}
		if err := apply(cfg, global, path); err != nil {
			return nil, err
		}
		if err := filters.merge(global); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := cfg.bindApplications(); err != nil {
		return nil, err
	}
	cfg.FilterDefinitions, err = filters.resolveDefinitions()
	if err != nil {
		return nil, err
	}
	cfg.MarkdownFilters, err = filters.resolveProjects(cfg.FilterDefinitions)
	if err != nil {
		return nil, err
	}

	cfg.SyntaxRules, err = syntax.Compile(cfg.Syntax, projectRoot)
	if err != nil {
		return nil, err
	}
	for _, pattern := range cfg.TextconvDrivers {
		if _, err := path.Match(pattern, ""); err != nil {
			return nil, fmt.Errorf("invalid textconv_drivers pattern %q: %w", pattern, err)
		}
	}
	cfg.History, err = cfg.History.Normalize()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(cfg.MathRaTeX) && strings.ContainsAny(cfg.MathRaTeX, `/\`) {
		return nil, fmt.Errorf("math_ratex must be auto, off, a command name, or an absolute path")
	}
	for name, command := range map[string]string{"mermaid_merman": cfg.MermaidMerman, "mermaid_mmdr": cfg.MermaidMmdr} {
		if !filepath.IsAbs(command) && strings.ContainsAny(command, `/\`) {
			return nil, fmt.Errorf("%s must be auto, off, a command name, or an absolute path", name)
		}
	}
	if len(cfg.MermaidFonts) > 8 {
		return nil, fmt.Errorf("mermaid_fonts accepts at most 8 files")
	}
	for _, font := range cfg.MermaidFonts {
		if !filepath.IsAbs(font) {
			return nil, fmt.Errorf("mermaid_fonts requires absolute paths")
		}
	}
	if cfg.Author == "" && projectRoot != "" {
		cfg.Author = gitUserName()
	}

	return cfg, nil
}

// LoadCurrent loads configuration for a Git diff at the worktree root,
// or for the current project's directory outside Git.
func LoadCurrent() (*Config, error) {
	return LoadCurrentWithTrust(Unknown)
}

// LoadCurrentWithTrust applies an optional process-local trust decision before
// determining which project features, including Git text conversion, to enable.
func LoadCurrentWithTrust(status TrustStatus) (*Config, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	root, err := git.WorktreeRoot(cwd)
	if err != nil {
		return LoadForDirectoryWithTrust(cwd, status)
	}
	return loadProject(root, status)
}

// LoadForDirectory resolves configuration and trust for a document or tree.
func LoadForDirectory(dir string) (*Config, error) {
	return LoadForDirectoryWithTrust(dir, Unknown)
}

func LoadForDirectoryWithTrust(dir string, status TrustStatus) (*Config, error) {
	settings, err := loadTrustSettings()
	if err != nil {
		return nil, err
	}
	root, err := TrustRoot(dir, settings.RootMarkers)
	if err != nil {
		return nil, err
	}
	return loadProject(root, status)
}

func loadProject(root string, status TrustStatus) (*Config, error) {
	cfg, err := Load(root)
	if err != nil {
		return nil, err
	}
	cfg.ProjectRoot = root
	cfg.TrustRoot, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if status != Unknown {
		if err := SetProjectTrustForProcess(cfg.TrustRoot, status); err != nil {
			return nil, err
		}
	}
	if len(cfg.TextconvDrivers) > 0 && !trustedProject(cfg.TrustRoot) {
		cfg.TextconvDrivers = nil
	}
	return cfg, nil
}

func trustedProject(root string) bool {
	status, err := ProjectTrust(root)
	return err == nil && status == Trusted
}

func readFile(path string) (*fileConfig, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}
	return parseFile(path, data)
}

func parseFile(path string, data []byte) (*fileConfig, error) {
	var fc fileConfig
	if err := toml.Unmarshal(data, &fc); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}
	if fc.NerdFonts != nil && !slices.Contains([]string{"auto", "on", "off"}, *fc.NerdFonts) {
		return nil, fmt.Errorf("nerd_fonts in %s must be auto, on, or off", path)
	}
	if fc.MaxWrapWidth != nil && *fc.MaxWrapWidth < 0 {
		return nil, fmt.Errorf("max_wrap_width in %s must be nonnegative", path)
	}
	for _, name := range fc.RootMarkers {
		if name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\\x00") {
			return nil, fmt.Errorf("root_markers in %s: expected a single file or directory name, got %q", path, name)
		}
	}
	if n := fc.PRWatchIntervalMinutes; n != nil && (*n <= 0 || int64(*n) > math.MaxInt64/int64(time.Minute)) {
		return nil, fmt.Errorf("pr_watch_interval_minutes in %s must be a positive whole number of minutes within the supported duration range", path)
	}
	if err := fc.Syntax.ValidateNames(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &fc, nil
}

type PromptOverride struct {
	Value  string
	Source string
}

// LoadPromptOverrides rereads only the prompt settings so a reviewer can
// correct a finish template without restarting the current review.
func LoadPromptOverrides() (map[string]PromptOverride, error) {
	paths, err := globalPaths()
	if err != nil {
		return nil, err
	}
	overrides := make(map[string]PromptOverride)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}

		var cfg struct {
			Prompts map[string]string `toml:"prompts"`
		}
		if err := toml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parsing config %s: %w", path, err)
		}
		for key, value := range cfg.Prompts {
			overrides[key] = PromptOverride{Value: value, Source: path}
		}
	}
	return overrides, nil
}

func apply(cfg *Config, fc *fileConfig, path string) error {
	cfg.applyTrustSettings(fc)
	override(&cfg.PRWatch, fc.PRWatch)
	override(&cfg.PRWatchIntervalMinutes, fc.PRWatchIntervalMinutes)
	if fc.Launchers != nil {
		cfg.Launchers = slices.Clone(fc.Launchers)
	}
	if fc.TextconvDrivers != nil {
		cfg.TextconvDrivers = slices.Clone(fc.TextconvDrivers)
	}
	if len(fc.Applications) > 0 {
		if cfg.Applications == nil {
			cfg.Applications = make(map[string]Application)
		}
		for id, def := range fc.Applications {
			test, err := parseCommandTest(def.Test)
			if err != nil {
				return fmt.Errorf("applications.%s.test in %s: %w", id, path, err)
			}
			def.Application.Test = test
			cfg.Applications[id] = def.Application
		}
	}
	if len(fc.Keybindings.Applications) > 0 {
		if cfg.Keybindings.Applications == nil {
			cfg.Keybindings.Applications = make(map[string]string)
		}
		for key, id := range fc.Keybindings.Applications {
			cfg.Keybindings.Applications[key] = id
		}
	}
	override(&cfg.MathRaTeX, fc.MathRaTeX)
	override(&cfg.MermaidMerman, fc.MermaidMerman)
	override(&cfg.MermaidMmdr, fc.MermaidMmdr)
	if fc.MermaidFonts != nil {
		cfg.MermaidFonts = fc.MermaidFonts
	}
	if fc.RemoteImageHosts != nil {
		if err := remoteimage.ValidateHosts(fc.RemoteImageHosts); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		cfg.RemoteImageHosts = fc.RemoteImageHosts
	}
	if fc.RemoteImageCacheMaxBytes != nil && *fc.RemoteImageCacheMaxBytes < 0 {
		return fmt.Errorf("remote_image_cache_max_bytes in %s must be nonnegative", path)
	}
	override(&cfg.RemoteImageCacheMaxBytes, fc.RemoteImageCacheMaxBytes)
	override(&cfg.History.Start, fc.History.Start)
	override(&cfg.History.End, fc.History.End)
	override(&cfg.History.KeepDays, fc.History.KeepDays)
	override(&cfg.History.ArchiveDir, fc.History.ArchiveDir)
	override(&cfg.History.MaxBytes, fc.History.MaxBytes)
	override(&cfg.MaxFrontmatterLines, fc.MaxFrontmatterLines)
	if fc.MaxWrapWidth != nil {
		cfg.MaxWrapWidth = *fc.MaxWrapWidth
	}
	if fc.LineNumbers != nil {
		cfg.LineNumbers = fc.LineNumbers
	}
	if fc.SmartCase != nil {
		cfg.SmartCase = fc.SmartCase
	}
	cfg.Syntax = syntax.Merge(cfg.Syntax, fc.Syntax)
	if fc.NerdFonts != nil {
		cfg.NerdFonts = *fc.NerdFonts
	}
	if fc.Output != "" {
		cfg.Output = fc.Output
	}
	if fc.Author != "" {
		cfg.Author = fc.Author
	}
	if fc.Split != nil {
		cfg.Split = *fc.Split
	}
	// Pattern lists are unioned across levels, like crit.
	cfg.IgnorePatterns = appendUnique(cfg.IgnorePatterns, fc.IgnorePatterns)
	if fc.Quiet != nil {
		cfg.Quiet = *fc.Quiet
	}
	if fc.CleanupOnApprove != nil {
		cfg.CleanupOnApprove = *fc.CleanupOnApprove
	}
	if fc.DisableStats != nil {
		cfg.DisableStats = *fc.DisableStats
	}
	for k, v := range fc.Prompts {
		if cfg.Prompts == nil {
			cfg.Prompts = map[string]string{}
		}
		cfg.Prompts[k] = v
	}
	return nil
}

func appendUnique(dst, src []string) []string {
	for _, s := range src {
		if !slices.Contains(dst, s) {
			dst = append(dst, s)
		}
	}
	return dst
}

func gitUserName() string {
	out, err := exec.Command("git", "config", "user.name").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
