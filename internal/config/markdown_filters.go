package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/pelletier/go-toml/v2"
)

// MarkdownFilters contains the executable rules allowed by user configuration.
type MarkdownFilters map[string][]MarkdownFilter

type MarkdownFilter struct {
	Name     string         `toml:"-"`
	Lang     string         `toml:"lang"`
	Filter   []string       `toml:"filter"`
	Test     []string       `toml:"-"`
	CacheTTL *time.Duration `toml:"-"`
	Exclude  []string       `toml:"exclude"`
}

type fenceFilterDefinition struct {
	Languages []string `toml:"lang"`
	Command   any      `toml:"command"`
	Test      any      `toml:"test"`
	CacheTTL  *string  `toml:"cache_ttl"`
}

type fenceFilterProject struct {
	Names   []string `toml:"fence_filters"`
	Exclude []string `toml:"exclude"`
	legacy  []MarkdownFilter
}

type markdownFilterConfig struct {
	definitions map[string]fenceFilterDefinition
	projects    map[string]fenceFilterProject
}

// Obsidian indexes the temporary Base asynchronously and can report a query
// error on stdout with exit status zero.
const obsidianBaseQuery = `
for attempt in 1 2 3 4 5 6 7 8 9 10; do
    [ -S "${XDG_RUNTIME_DIR-$HOME}/.obsidian-cli.sock" ] || exit 1
    result=$(obsidian base:query "$1" format=md) || exit 1
    case $result in
        "Error: Base file not found:"*)
            [ "$attempt" -lt 10 ] || break
            sleep 0.1 ;;
        Error:*) break ;;
        *) printf '%s' "$result"; exit 0 ;;
    esac
done
printf '%s\n' "$result" >&2
exit 1
`

func (c *markdownFilterConfig) merge(file *fileConfig) error {
	for name, next := range file.Filters {
		current := c.definitions[name]
		if next.Languages != nil {
			current.Languages = next.Languages
		}
		if next.Command != nil {
			current.Command = next.Command
		}
		if next.Test != nil {
			current.Test = next.Test
		}
		if next.CacheTTL != nil {
			current.CacheTTL = next.CacheTTL
		}
		c.definitions[name] = current
	}
	if len(file.Projects) > 0 && c.projects == nil {
		c.projects = make(map[string]fenceFilterProject)
	}
	roots := make(map[string]bool, len(file.Projects))
	for path, input := range file.Projects {
		root, err := expandFilterRoot(path)
		if err != nil {
			return err
		}
		if roots[root] {
			return fmt.Errorf("duplicate project root %q", root)
		}
		roots[root] = true
		project := c.projects[root]
		switch input.(type) {
		case map[string]any:
			next, err := decodeFilterProject[fenceFilterProject](input)
			if err != nil {
				return fmt.Errorf("project %q: %w", path, err)
			}
			if next.Names != nil {
				project.Names, project.legacy = next.Names, nil
			}
			if next.Exclude != nil {
				project.Exclude = next.Exclude
			}
		case []any:
			next, err := decodeFilterProject[[]MarkdownFilter](input)
			if err != nil {
				return fmt.Errorf("project %q: %w", path, err)
			}
			project.Names, project.Exclude = nil, nil
			project.legacy, err = mergeLegacyFilters(project.legacy, next)
			if err != nil {
				return fmt.Errorf("project %q: %w", path, err)
			}
		default:
			return fmt.Errorf("project %q must be a TOML table", path)
		}
		c.projects[root] = project
	}
	return nil
}

// Older configs store rules in an array of tables at the same key. Decode
// each shape with the TOML library so both can coexist across global files.
func decodeFilterProject[T any](input any) (T, error) {
	var decoded struct{ Project T }
	data, err := toml.Marshal(map[string]any{"Project": input})
	if err != nil {
		return decoded.Project, err
	}
	err = toml.Unmarshal(data, &decoded)
	return decoded.Project, err
}

func expandFilterRoot(path string) (string, error) {
	root := path
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expanding project root %q: %w", path, err)
		}
		root = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("project root %q must be absolute or start with ~/", path)
	}
	return filepath.Clean(root), nil
}

func (c *markdownFilterConfig) resolveDefinitions() (map[string]MarkdownFilter, error) {
	filters := make(map[string]MarkdownFilter, len(c.definitions))
	for name, definition := range c.definitions {
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("filter name must not be empty")
		}
		command, err := parseCommand(definition.Command)
		if err != nil {
			return nil, fmt.Errorf("filter %q: %w", name, err)
		}
		if err := validateFenceFilter(definition.Languages, command); err != nil {
			return nil, fmt.Errorf("filter %q: %w", name, err)
		}
		test, err := parseCommandTest(definition.Test)
		if err != nil {
			return nil, fmt.Errorf("filter %q test: %w", name, err)
		}
		filter := MarkdownFilter{Name: name, Filter: command, Test: test}
		if definition.CacheTTL != nil {
			ttl, err := time.ParseDuration(*definition.CacheTTL)
			if err != nil || ttl < 0 {
				return nil, fmt.Errorf("filter %q: cache_ttl must be a nonnegative duration, for example %q", name, "30m")
			}
			filter.CacheTTL = &ttl
		}
		filters[name] = filter
	}
	return filters, nil
}

func (c *markdownFilterConfig) resolveProjects(filters map[string]MarkdownFilter) (MarkdownFilters, error) {
	rules := make(MarkdownFilters)
	for root, project := range c.projects {
		if err := validateFilterExcludes(project.Exclude); err != nil {
			return nil, fmt.Errorf("project %q: %w", root, err)
		}
		if project.legacy != nil {
			rules[root] = project.legacy
			continue
		}
		if project.Names == nil {
			continue
		}
		rules[root] = nil
		for _, name := range project.Names {
			definition, ok := c.definitions[name]
			if !ok {
				return nil, fmt.Errorf("project %q: unknown fence filter %q", root, name)
			}
			filter := filters[name]
			filter.Exclude = project.Exclude
			for _, lang := range definition.Languages {
				filter.Lang = lang
				rules[root] = append(rules[root], filter)
			}
		}
	}
	return rules, nil
}

func parseCommandTest(value any) ([]string, error) {
	command, err := parseCommand(value)
	if err == nil && value != nil {
		err = validateCommand(command)
	}
	return command, err
}

func parseCommand(value any) ([]string, error) {
	switch value := value.(type) {
	case nil:
		return nil, nil
	case string:
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("requires a command")
		}
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		return []string{shell, "-ec", value}, nil
	case []string:
		return value, nil
	case []any:
		args := make([]string, len(value))
		for i, arg := range value {
			str, ok := arg.(string)
			if !ok {
				return nil, fmt.Errorf("command argument %d must be a string", i+1)
			}
			args[i] = str
		}
		return args, nil
	default:
		return nil, fmt.Errorf("command must be a string or an array of strings")
	}
}

func validateFenceFilter(languages, command []string) error {
	if len(languages) == 0 {
		return fmt.Errorf("requires at least one fence language")
	}
	seen := make(map[string]bool, len(languages))
	for _, lang := range languages {
		if lang == "" || strings.ContainsAny(lang, " \r\n\t") {
			return fmt.Errorf("invalid fence language %q", lang)
		}
		if seen[lang] {
			return fmt.Errorf("duplicate fence language %q", lang)
		}
		seen[lang] = true
	}
	return validateCommand(command)
}

func validateCommand(command []string) error {
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return fmt.Errorf("requires a command")
	}
	if exe := command[0]; !filepath.IsAbs(exe) && strings.ContainsAny(exe, `/\`) {
		return fmt.Errorf("requires a command name or absolute executable path")
	}
	return nil
}

func validateFilterExcludes(excludes []string) error {
	for _, glob := range excludes {
		if !doublestar.ValidatePattern(glob) {
			return fmt.Errorf("invalid exclude pattern %q", glob)
		}
	}
	return nil
}

func mergeLegacyFilters(current, next []MarkdownFilter) ([]MarkdownFilter, error) {
	if current == nil {
		current = []MarkdownFilter{}
	}
	seen := make(map[string]bool, len(next))
	for _, filter := range next {
		if err := validateFenceFilter([]string{filter.Lang}, filter.Filter); err != nil {
			return nil, err
		}
		if seen[filter.Lang] {
			return nil, fmt.Errorf("duplicate fence language %q", filter.Lang)
		}
		seen[filter.Lang] = true
		if err := validateFilterExcludes(filter.Exclude); err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(current, func(rule MarkdownFilter) bool { return rule.Lang == filter.Lang }); i >= 0 {
			current[i] = filter
		} else {
			current = append(current, filter)
		}
	}
	return current, nil
}

// Conflicting aliases disable a directory, including inherited filters.
func (rules MarkdownFilters) resolved() MarkdownFilters {
	real := make(MarkdownFilters, len(rules))
	for dir, filters := range rules {
		path, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		if _, exists := real[path]; exists {
			filters = nil
		}
		real[path] = filters
	}
	return real
}

func (real MarkdownFilters) nearest(dir string) string {
	for {
		if _, ok := real[dir]; ok {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// ForTree returns the assignments at a physical directory and below it,
// including any filters inherited by the directory itself.
func (rules MarkdownFilters) ForTree(root string) MarkdownFilters {
	real := rules.resolved()
	inherited := real[real.nearest(root)]
	for dir := range real {
		if rel, err := filepath.Rel(root, dir); err != nil || !filepath.IsLocal(rel) {
			delete(real, dir)
		}
	}
	real[root] = inherited
	return real
}

// ForFile selects the most specific real root before considering any language
// or exclusion.
func (rules MarkdownFilters) ForFile(path string) (root, relative string, filters map[string][]MarkdownFilter) {
	if len(rules) == 0 {
		return "", "", nil
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", "", nil
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", nil
	}
	real := rules.resolved()
	root = real.nearest(filepath.Dir(path))
	if root == "" {
		return "", "", nil
	}
	relative, err = filepath.Rel(root, path)
	if err != nil || relative == "." || !filepath.IsLocal(relative) {
		return "", "", nil
	}
	selected := real[root]
	if len(selected) == 0 {
		return root, relative, nil
	}
	filters = make(map[string][]MarkdownFilter)
	for _, rule := range selected {
		excluded := slices.ContainsFunc(rule.Exclude, func(glob string) bool {
			return doublestar.MatchUnvalidated(glob, filepath.ToSlash(relative))
		})
		if !excluded {
			filters[rule.Lang] = append(filters[rule.Lang], rule)
		}
	}
	return root, relative, filters
}
