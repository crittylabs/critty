// Package syntax resolves language rules and highlights source text.
package syntax

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/bmatcuk/doublestar/v4"
)

type Config struct {
	Aliases      map[string]string `toml:"aliases" json:"aliases,omitempty"`
	Files        []FileType        `toml:"files" json:"files,omitempty"`
	TrimSuffixes []string          `toml:"trim_suffixes" json:"trim_suffixes,omitzero"`
}

var defaultTrimSuffixes = []string{".tmpl", ".tpl", ".template"}

func init() {
	lexers.Register(chroma.MustNewLexer(&chroma.Config{
		Name:      "Git Ignore",
		Aliases:   []string{"gitignore"},
		Filenames: []string{".gitignore", ".ignore", ".rgignore", ".fdignore"},
	}, func() chroma.Rules {
		return chroma.Rules{
			"root": {
				{Pattern: `^#[^\r\n]*`, Type: chroma.CommentSingle},
				{Pattern: `^!`, Type: chroma.Operator},
				{Pattern: `[^\n]+|\n`, Type: chroma.Text},
			},
		}
	}))
}

type FileType struct {
	Pattern  string `toml:"pattern" json:"pattern"`
	Language string `toml:"language" json:"language"`
}

// Merge gives project aliases and filename rules precedence over global ones.
// Rules within each level keep their declaration order; the first match wins.
func Merge(base, project Config) Config {
	result := Config{Aliases: make(map[string]string), Files: slices.Concat(project.Files, base.Files)}
	for _, cfg := range []Config{base, project} {
		if cfg.TrimSuffixes != nil {
			result.TrimSuffixes = slices.Clone(cfg.TrimSuffixes)
		}
		for name, language := range cfg.Aliases {
			result.Aliases[normalize(name)] = strings.TrimSpace(language)
		}
	}
	return result
}

// ValidateNames catches ambiguous case variants before configuration levels merge.
func (c Config) ValidateNames() error {
	seen := make(map[string]bool)
	for _, name := range slices.Sorted(maps.Keys(c.Aliases)) {
		key := normalize(name)
		if key == "" || len(strings.Fields(key)) != 1 {
			return fmt.Errorf("syntax.aliases: invalid name %q", name)
		}
		if seen[key] {
			return fmt.Errorf("syntax.aliases: duplicate name %q (case-insensitive)", name)
		}
		seen[key] = true
	}
	return nil
}

type fileRule struct {
	pattern string
	lexer   chroma.Lexer
}

// Rules is immutable after compilation and can be shared by concurrent renderers.
// A nil Rules value retains built-in language detection.
type Rules struct {
	aliases      map[string]chroma.Lexer
	files        []fileRule
	trimSuffixes []string
	projectRoot  string
}

func Compile(cfg Config, projectRoot string) (*Rules, error) {
	if err := cfg.ValidateNames(); err != nil {
		return nil, err
	}
	for _, suffix := range cfg.TrimSuffixes {
		if len(suffix) < 2 || suffix[0] != '.' || strings.ContainsAny(suffix, "/\\*?[] \t\r\n") {
			return nil, fmt.Errorf("syntax.trim_suffixes: invalid filename suffix %q", suffix)
		}
	}
	if len(cfg.Aliases) == 0 && len(cfg.Files) == 0 && cfg.TrimSuffixes == nil {
		return nil, nil
	}
	names := make(map[string]string, len(cfg.Aliases))
	for name, language := range cfg.Aliases {
		names[normalize(name)] = strings.TrimSpace(language)
	}
	rules := &Rules{aliases: make(map[string]chroma.Lexer, len(names)), trimSuffixes: slices.Clone(cfg.TrimSuffixes), projectRoot: projectRoot}
	visiting := make(map[string]bool)
	var resolve func(string) (chroma.Lexer, error)
	resolve = func(name string) (chroma.Lexer, error) {
		key := normalize(name)
		if lexer := rules.aliases[key]; lexer != nil {
			return lexer, nil
		}
		if target, ok := names[key]; ok {
			if visiting[key] {
				return nil, fmt.Errorf("syntax.aliases: cycle involving %q", key)
			}
			visiting[key] = true
			lexer, err := resolve(target)
			if err != nil {
				return nil, fmt.Errorf("alias %q: %w", key, err)
			}
			visiting[key] = false
			rules.aliases[key] = lexer
			return lexer, nil
		}
		if lexer := lexers.Get(strings.TrimSpace(name)); lexer != nil {
			return lexer, nil
		}
		return nil, fmt.Errorf("unknown syntax language %q", name)
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if _, err := resolve(name); err != nil {
			return nil, err
		}
	}
	for _, file := range cfg.Files {
		pattern := strings.TrimPrefix(file.Pattern, "./")
		if pattern == "" || strings.HasPrefix(pattern, "/") || filepath.IsAbs(pattern) {
			return nil, fmt.Errorf("syntax.files pattern %q must be a filename or project-relative path pattern", file.Pattern)
		}
		if !doublestar.ValidatePattern(pattern) {
			return nil, fmt.Errorf("syntax.files pattern %q: %w", file.Pattern, doublestar.ErrBadPattern)
		}
		lexer, err := resolve(file.Language)
		if err != nil {
			return nil, fmt.Errorf("syntax.files pattern %q: %w", file.Pattern, err)
		}
		rules.files = append(rules.files, fileRule{pattern, lexer})
	}
	return rules, nil
}

func (r *Rules) HasAlias(name string) bool {
	return r != nil && r.aliases[normalize(name)] != nil
}

// Lexer resolves a fence language name, including overrides of built-in aliases.
func (r *Rules) Lexer(name string) chroma.Lexer {
	key := normalize(name)
	if r != nil {
		if lexer := r.aliases[key]; lexer != nil {
			return lexer
		}
	}
	// Obsidian uses these fence names for Bases and Dataview scripts.
	switch key {
	case "base":
		return lexers.Get("yaml")
	case "dataviewjs":
		return lexers.Get("javascript")
	}
	return lexers.Get(name)
}

// Match checks case-sensitive globs against the basename and the project path.
// Relative inputs are already project-relative. Absolute inputs outside the
// project only match by basename.
func (r *Rules) Match(filename string) (chroma.Lexer, bool) {
	if r == nil || len(r.files) == 0 {
		return nil, false
	}
	name := filepath.Base(filename)
	path := r.projectPath(filename)
	for _, rule := range r.files {
		if doublestar.MatchUnvalidated(rule.pattern, name) || path != "" && path != name && doublestar.MatchUnvalidated(rule.pattern, path) {
			return rule.lexer, true
		}
	}
	return nil, false
}

func (r *Rules) projectPath(filename string) string {
	if filepath.IsAbs(filename) {
		if r.projectRoot == "" {
			return ""
		}
		relative, err := filepath.Rel(r.projectRoot, filename)
		if err != nil {
			return ""
		}
		filename = relative
	}
	if !filepath.IsLocal(filename) {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(filename))
}

// DetectionFilename removes the first matching suffix once for built-in
// language detection.  Explicit file rules use the original filename.
func (r *Rules) DetectionFilename(filename string) string {
	suffixes := defaultTrimSuffixes
	if r != nil && r.trimSuffixes != nil {
		suffixes = r.trimSuffixes
	}
	name := filepath.Base(filename)
	for _, suffix := range suffixes {
		if len(name) > len(suffix) && strings.HasSuffix(name, suffix) {
			return strings.TrimSuffix(filename, suffix)
		}
	}
	return filename
}

func normalize(name string) string { return strings.ToLower(strings.TrimSpace(name)) }
