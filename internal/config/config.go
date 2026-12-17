// Package config loads Critty configuration from the XDG config directory
// (global) and the project root (.critty.toml), mirroring crit's
// two-level merge semantics for the subset of keys Critty supports.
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

	"github.com/crittylabs/critty/v3/internal/history"
	"github.com/crittylabs/critty/v3/internal/remoteimage"
	"github.com/crittylabs/critty/v3/internal/syntax"
	"github.com/crittylabs/critty/v3/internal/xdg"
)

// Config is the resolved (merged) configuration.
type Config struct {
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
	Launchers        []string          `json:"launchers,omitempty"`
	TextconvDrivers  []string          `json:"textconv_drivers,omitempty"`
	Quiet            bool              `json:"quiet,omitempty"`
	CleanupOnApprove bool              `json:"cleanup_on_approve,omitempty"`
	DisableStats     bool              `json:"disable_stats,omitempty"`
	Prompts          map[string]string `json:"prompts,omitempty"`

	PRWatch                bool `json:"pr_watch"`
	PRWatchIntervalMinutes int  `json:"pr_watch_interval_minutes"`

	RemoteImageCacheMaxBytes int64 `json:"remote_image_cache_max_bytes"`

	MarkdownFilters MarkdownFilters `json:"-"`

	// ProjectRoot is the directory the project-level config was resolved
	// against (git top level or cwd).  Not part of the file format.
	ProjectRoot string `json:"-"`
}

// fileConfig is the on-disk shape; booleans are pointers so a project file
// can explicitly override a global true with false.
type fileConfig struct {
	Filters          map[string]fenceFilterDefinition `toml:"filters"`
	Projects         map[string]any                   `toml:"projects"`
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

// ProjectPath returns the project config file path under root.
func ProjectPath(root string) string {
	return filepath.Join(root, ".critty.toml")
}

// Load merges global and project configuration.  projectRoot may be empty
// to skip the project level.  Missing files are not errors.
func Load(projectRoot string) (*Config, error) {
	cfg := &Config{PRWatchIntervalMinutes: 3, NerdFonts: "auto", RemoteImageCacheMaxBytes: remoteimage.DefaultCacheMaxBytes}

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
		apply(cfg, global)
		if err := applyGlobal(cfg, global, path); err != nil {
			return nil, err
		}
		if err := filters.merge(global); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	cfg.MarkdownFilters, err = filters.resolve()
	if err != nil {
		return nil, err
	}

	if projectRoot != "" {
		project, err := readFile(ProjectPath(projectRoot))
		if err != nil {
			return nil, err
		}
		apply(cfg, project)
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
	if cfg.Author == "" {
		cfg.Author = gitUserName()
	}

	return cfg, nil
}

// LoadCurrent loads configuration for the current directory, using the git
// top-level directory as the project root when inside a repository.
func LoadCurrent() (*Config, error) {
	root := ""
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		root = strings.TrimSpace(string(out))
	} else if cwd, err := os.Getwd(); err == nil {
		root = cwd
	}
	cfg, err := Load(root)
	if err != nil {
		return nil, err
	}
	cfg.ProjectRoot = root
	return cfg, nil
}

func readFile(path string) (*fileConfig, error) {
	var fc fileConfig
	if found, err := readTOML(path, &fc); !found || err != nil {
		return nil, err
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

func readTOML(path string, value any) (bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading config %s: %w", path, err)
	}
	if err := toml.Unmarshal(data, value); err != nil {
		return false, fmt.Errorf("parsing config %s: %w", path, err)
	}
	return true, nil
}

type PromptOverride struct {
	Value  string
	Source string
}

// LoadPromptOverrides rereads only the prompt settings so a reviewer can
// correct a finish template without restarting the current review.
func LoadPromptOverrides(projectRoot string) (map[string]PromptOverride, error) {
	paths, err := globalPaths()
	if err != nil {
		return nil, err
	}
	if projectRoot != "" {
		paths = append(paths, ProjectPath(projectRoot))
	}
	overrides := make(map[string]PromptOverride)
	for _, path := range paths {
		var cfg struct {
			Prompts map[string]string `toml:"prompts"`
		}
		if _, err := readTOML(path, &cfg); err != nil {
			return nil, err
		}
		for key, value := range cfg.Prompts {
			overrides[key] = PromptOverride{Value: value, Source: path}
		}
	}
	return overrides, nil
}

// Executable selection, network requests, and retention are user settings.
func applyGlobal(cfg *Config, fc *fileConfig, path string) error {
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
	return nil
}

func apply(cfg *Config, fc *fileConfig) {
	if fc == nil {
		return
	}
	if fc.PRWatch != nil {
		cfg.PRWatch = *fc.PRWatch
	}
	if fc.PRWatchIntervalMinutes != nil {
		cfg.PRWatchIntervalMinutes = *fc.PRWatchIntervalMinutes
	}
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
	cfg.RootMarkers = appendUnique(cfg.RootMarkers, fc.RootMarkers)
	if fc.Launchers != nil {
		cfg.Launchers = slices.Clone(fc.Launchers)
	}
	if fc.TextconvDrivers != nil {
		cfg.TextconvDrivers = slices.Clone(fc.TextconvDrivers)
	}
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
