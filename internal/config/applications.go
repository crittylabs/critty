package config

import (
	"fmt"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bmatcuk/doublestar/v4"
)

// Keybindings groups shortcuts by the context in which they apply.
type Keybindings struct {
	Applications map[string]string `toml:"applications" json:"applications,omitempty"`
}

type applicationDefinition struct {
	Application
	Test any `toml:"test"`
}

type Application struct {
	ID               string   `toml:"-" json:"-"`
	Name             string   `toml:"name" json:"name,omitempty"`
	Command          []string `toml:"command" json:"command"`
	Chdir            string   `toml:"chdir" json:"chdir,omitempty"`
	File             *bool    `toml:"file" json:"file,omitempty"`
	Directory        bool     `toml:"directory" json:"directory,omitempty"`
	Targets          []string `toml:"targets" json:"targets,omitempty"`
	Terminal         bool     `toml:"terminal" json:"terminal,omitempty"`
	Test             []string `toml:"-" json:"test,omitempty"`
	selectors        []ApplicationSelector
	directoryCommand []string
	Desktop          bool `toml:"-" json:"-"`
}

// ApplicationBindings contains only commands the user assigned a key.
type ApplicationBindings map[string]Application

// ApplicationSelector holds one validated target from an application definition.
type ApplicationSelector struct {
	Language string
	Glob     string
	Regexp   *regexp.Regexp
}

func parseApplicationSelector(target string) (ApplicationSelector, error) {
	kind, value, _ := strings.Cut(target, ":")
	if strings.TrimSpace(value) == "" {
		return ApplicationSelector{}, fmt.Errorf("missing pattern in %q", target)
	}
	switch kind {
	case "language":
		return ApplicationSelector{Language: value}, nil
	case "glob":
		if !doublestar.ValidatePattern(value) {
			return ApplicationSelector{}, fmt.Errorf("invalid glob %q", value)
		}
		return ApplicationSelector{Glob: value}, nil
	case "regexp":
		re, err := regexp.Compile(value)
		if err != nil {
			return ApplicationSelector{}, err
		}
		return ApplicationSelector{Regexp: re}, nil
	default:
		return ApplicationSelector{}, fmt.Errorf("expected language:NAME, glob:PATTERN or regexp:PATTERN, got %q", target)
	}
}

func applicationPresets() map[string]Application {
	editor := func(name string, program []string, args ...string) Application {
		return Application{
			Name:             name,
			Command:          slices.Concat(program, args),
			Directory:        true,
			directoryCommand: slices.Concat(program, []string{"{file}"}),
		}
	}
	obsidianTest := []string{"/bin/sh", "-ec", `test -n "$(xdg-mime query default x-scheme-handler/obsidian)"`}
	if runtime.GOOS == "darwin" {
		obsidianTest = []string{"/bin/sh", "-ec", `test -d /Applications/Obsidian.app || test -d "$HOME/Applications/Obsidian.app"`}
	}
	return map[string]Application{
		"preset:obsidian":    {Name: "Obsidian", Desktop: true, Test: obsidianTest, Command: []string{"obsidian://open?path={file:url}"}},
		"preset:open":        {Name: "Default application", Desktop: true, Directory: true, Command: []string{"{file}"}},
		"preset:vscode":      editor("VS Code", []string{"code"}, "--goto", "{file}:{line}:{col}"),
		"preset:zed":         editor("Zed", []string{"zed"}, "{file}:{line}:{col}"),
		"preset:emacsclient": editor("Emacs", []string{"emacsclient", "--no-wait"}, "+{line}:{col}", "{file}"),
		"preset:vim":         {Name: "Vim", Terminal: true, Command: []string{"vim", "+{line}", "--", "{file}"}},
		"preset:nvim":        {Name: "Neovim", Terminal: true, Command: []string{"nvim", "+{line}", "--", "{file}"}},
	}
}

// AllApplications includes presets and commands without a key binding.
func (cfg *Config) AllApplications() map[string]Application {
	apps := applicationPresets()
	maps.Copy(apps, cfg.Applications)
	for id, app := range apps {
		app.ID = id
		if app.Name == "" {
			app.Name = id
		}
		apps[id] = app
	}
	return apps
}

func (cfg *Config) bindApplications() error {
	if len(cfg.Applications) == 0 && len(cfg.Keybindings.Applications) == 0 {
		return nil
	}
	apps := cfg.AllApplications()
	for _, id := range slices.Sorted(maps.Keys(cfg.Applications)) {
		a := apps[id]
		if strings.HasPrefix(id, "preset:") {
			return fmt.Errorf("applications: ID %q is reserved for presets", id)
		}
		if strings.TrimSpace(id) == "" || strings.IndexFunc(id, unicode.IsControl) >= 0 ||
			strings.TrimSpace(a.Name) == "" || strings.IndexFunc(a.Name, unicode.IsControl) >= 0 {
			return fmt.Errorf("invalid application name %q", id)
		}
		if err := validateCommand(a.Command); err != nil {
			return fmt.Errorf("applications.%s.command: %w", id, err)
		}
		if strings.ContainsRune(a.Chdir, 0) {
			return fmt.Errorf("applications.%s.chdir contains a NUL byte", id)
		}
		for _, arg := range a.Command {
			if strings.ContainsRune(arg, 0) {
				return fmt.Errorf("applications.%s.command contains a NUL byte", id)
			}
		}
		if a.Targets != nil && len(a.Targets) == 0 {
			return fmt.Errorf("applications.%s.targets must not be empty", id)
		}
		for _, target := range a.Targets {
			selector, err := parseApplicationSelector(target)
			if err != nil {
				return fmt.Errorf("applications.%s.targets: %w", id, err)
			}
			a.selectors = append(a.selectors, selector)
		}
		apps[id] = a
	}
	cfg.ApplicationBindings = make(ApplicationBindings)
	for _, key := range slices.Sorted(maps.Keys(cfg.Keybindings.Applications)) {
		r, n := utf8.DecodeRuneInString(key)
		if n != len(key) || n == 0 || !unicode.IsPrint(r) || unicode.IsSpace(r) || unicode.IsMark(r) {
			return fmt.Errorf("keybindings.applications requires one visible character per key, got %q", key)
		}
		id := cfg.Keybindings.Applications[key]
		if id == "" {
			continue
		}
		app, ok := apps[id]
		if !ok {
			return fmt.Errorf("keybindings.applications.%s: unknown application %q", key, id)
		}
		cfg.ApplicationBindings[key] = app
	}
	return nil
}

// ForTarget checks the path kind before evaluating selectors.
func (bindings ApplicationBindings) ForTarget(directory bool, matches func(ApplicationSelector) bool) ApplicationBindings {
	result := make(ApplicationBindings)
	for key, app := range bindings {
		if directory && !app.Directory || !directory && app.File != nil && !*app.File {
			continue
		}
		if len(app.selectors) > 0 && !slices.ContainsFunc(app.selectors, matches) {
			continue
		}
		if directory && app.directoryCommand != nil {
			app.Command = app.directoryCommand
		}
		result[key] = app
	}
	return result
}
