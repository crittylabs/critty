package config

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestMarkdownFilterSelectsRealRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	vault := filepath.Join(home, "vault")
	nested := filepath.Join(vault, "nested")
	outside := filepath.Join(home, "outside.md")
	for _, path := range []string{outside, filepath.Join(vault, "note.md"), filepath.Join(nested, "note.md"),
		filepath.Join(vault, "skip", "note.md")} {
		writeConfig(t, path, "")
	}
	if err := os.Symlink(outside, filepath.Join(vault, "escape.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(vault, filepath.Join(home, "linked")); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, GlobalPath(), `
[[projects."~/vault"]]
lang = "base"
filter = ["shared"]
exclude = ["skip/**"]

[[projects."~/vault"]]
lang = "dataviewjs"
filter = ["dataview"]

[[projects."~/vault/nested"]]
lang = "diagram"
filter = ["nested"]
`)
	writeConfig(t, filepath.Join(filepath.Dir(GlobalPath()), "config.d", "90-local.toml"), `
[[projects."~/vault"]]
lang = "base"
filter = ["local"]
exclude = ["skip/**"]
`)
	writeConfig(t, filepath.Join(vault, ".critty.toml"), fmt.Sprintf("[[projects.%q]]\nlang = 'base'\nfilter = ['project']", nested))

	cfg, err := Load(vault)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file string
		want map[string][]string
	}{
		{"vault/note.md", map[string][]string{"base": {"local"}, "dataviewjs": {"dataview"}}},
		{"linked/note.md", map[string][]string{"base": {"local"}, "dataviewjs": {"dataview"}}},
		{"vault/nested/note.md", map[string][]string{"diagram": {"nested"}}},
		{"vault/skip/note.md", map[string][]string{"dataviewjs": {"dataview"}}},
		{"vault/escape.md", nil},
	} {
		t.Run(tc.file, func(t *testing.T) {
			_, _, filters := cfg.MarkdownFilters.ForFile(filepath.Join(home, tc.file))
			got := firstFilterCommands(filters)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("filters = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNamedMarkdownFilters(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, file := range []string{"vault/note.md", "vault/sub/note.md", "vault/disabled/note.md", "vault/skip/note.md", "other/note.md", "omitted/note.md"} {
		writeConfig(t, filepath.Join(home, file), "")
	}
	writeConfig(t, GlobalPath(), `
[filters.obaq]
lang = ["base", "dataviewjs"]
command = ["shared"]

[filters.other]
lang = ["base", "obsidian-base"]
command = ["other"]

[projects."~/vault"]
fence_filters = ["obaq", "other"]
exclude = ["skip/**"]

[projects."~/vault/sub"]
fence_filters = ["other"]

[projects."~/vault/disabled"]
fence_filters = []

[projects."~/other"]
fence_filters = ["obaq", "later"]

[projects."~/omitted"]
embed_filters = ["other"]
`)
	writeConfig(t, filepath.Join(filepath.Dir(GlobalPath()), "config.d", "90-local.toml"), `
[filters.obaq]
command = ["local"]
cache_ttl = "10m"

[filters.later]
lang = ["example"]
command = ["added"]
`)
	project := filepath.Join(home, "vault")
	writeConfig(t, filepath.Join(project, ".critty.toml"), `
[filters.obaq]
command = ["ignored"]

[projects."~/vault"]
fence_filters = []
`)

	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	_, _, configured := cfg.MarkdownFilters.ForFile(filepath.Join(home, "vault/note.md"))
	if ttl := configured["base"][0].CacheTTL; ttl == nil || ttl.String() != "10m0s" {
		t.Fatalf("cache_ttl override = %v, want 10m", ttl)
	}
	for _, tc := range []struct {
		file string
		want map[string][]string
	}{
		{"vault/note.md", map[string][]string{"base": {"local"}, "dataviewjs": {"local"}, "obsidian-base": {"other"}}},
		{"vault/sub/note.md", map[string][]string{"base": {"other"}, "obsidian-base": {"other"}}},
		{"vault/disabled/note.md", nil},
		{"vault/skip/note.md", map[string][]string{}},
		{"other/note.md", map[string][]string{"base": {"local"}, "dataviewjs": {"local"}, "example": {"added"}}},
		{"omitted/note.md", nil},
	} {
		t.Run(tc.file, func(t *testing.T) {
			_, _, filters := cfg.MarkdownFilters.ForFile(filepath.Join(home, tc.file))
			got := firstFilterCommands(filters)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("filters = %v, want %v", got, tc.want)
			}
		})
	}

	writeConfig(t, filepath.Join(filepath.Dir(GlobalPath()), "config.d", "99-invalid.toml"), `
[projects."~/vault"]
fence_filters = ["unknown"]
`)
	if _, err := Load(project); err == nil || !strings.Contains(err.Error(), "unknown fence filter") {
		t.Fatalf("unknown filter error = %v", err)
	}
}

func TestObsidianBasePreset(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	vault := filepath.Join(t.TempDir(), "vault")
	note := filepath.Join(vault, "note.md")
	writeConfig(t, note, "")
	writeConfig(t, GlobalPath(), fmt.Sprintf("[projects.%q]\nfence_filters = ['preset:obsidian-base']\n", vault))
	cfg, err := Load(vault)
	if err != nil {
		t.Fatal(err)
	}
	_, _, filters := cfg.MarkdownFilters.ForFile(note)
	if len(filters) != 1 || len(filters["base"]) != 1 {
		t.Fatalf("preset did not select a single base filter: %v", filters)
	}
	command := filters["base"][0].Filter
	check := filters["base"][0].Test
	if len(check) == 0 {
		t.Fatal("preset has no CLI availability test")
	}
	bin := t.TempDir()
	checkCLI := func() error {
		cmd := exec.CommandContext(t.Context(), check[0], check[1:]...)
		cmd.Env = append(os.Environ(), "PATH="+bin)
		return cmd.Run()
	}
	if err := checkCLI(); err == nil {
		t.Fatal("preset accepted a missing Obsidian CLI")
	}
	// Keep the socket path within the platform's Unix socket length limit.
	socketDir, err := os.MkdirTemp("", "ct-ob-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(socketDir) })
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	stub := `#!/bin/sh
[ "$*" = 'base:query path=probe.base format=md' ] || exit 1
if [ "$FAIL_QUERY" = yes ]; then
    printf 'Error: Invalid query\n'
elif [ -f attempted ]; then
    printf '| Result |\n'
else
    printf 'Error: Base file not found: probe.base\n'
fi
printf '.\n' >> attempted
if [ "$REMOVE_SOCKET" = true ]; then
    rm "${XDG_RUNTIME_DIR-$HOME}/.obsidian-cli.sock"
fi
`
	if err := os.WriteFile(filepath.Join(bin, "obsidian"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	if err := checkCLI(); err != nil {
		t.Fatalf("preset did not find the Obsidian CLI without any socket: %v", err)
	}
	for _, tc := range []struct {
		name, socket, failQuery, stdout, attempts string
		useHome, removeSocket                     bool
	}{
		{name: "runtime directory socket", socket: "unix", stdout: "| Result |", attempts: ".\n.\n"},
		{name: "home socket and query error", socket: "unix", failQuery: "yes", attempts: ".\n", useHome: true},
		{name: "missing socket"},
		{name: "regular file at socket path", socket: "file"},
		{name: "socket removed during retry", socket: "unix", attempts: ".\n", removeSocket: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_RUNTIME_DIR", socketDir)
			if tc.useHome {
				t.Setenv("HOME", socketDir)
				if err := os.Unsetenv("XDG_RUNTIME_DIR"); err != nil {
					t.Fatal(err)
				}
			}
			socket := filepath.Join(socketDir, ".obsidian-cli.sock")
			switch tc.socket {
			case "unix":
				listener, err := net.Listen("unix", socket)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { listener.Close() })
			case "file":
				writeConfig(t, socket, "")
				t.Cleanup(func() { os.Remove(socket) })
			}
			t.Setenv("FAIL_QUERY", tc.failQuery)
			t.Setenv("REMOVE_SOCKET", strconv.FormatBool(tc.removeSocket))
			args := append([]string(nil), command[1:]...)
			for i, arg := range args {
				args[i] = strings.ReplaceAll(arg, "{input.base}", "probe.base")
			}
			cmd := exec.CommandContext(t.Context(), command[0], args...)
			cmd.Dir = t.TempDir()
			output, err := cmd.Output()
			if (err != nil) != (tc.stdout == "") || string(output) != tc.stdout {
				t.Fatalf("query output = %q, error = %v", output, err)
			}
			attempts, err := os.ReadFile(filepath.Join(cmd.Dir, "attempted"))
			if tc.attempts == "" && os.IsNotExist(err) {
				return
			}
			if err != nil || string(attempts) != tc.attempts {
				t.Fatalf("query attempts = %q, error = %v", attempts, err)
			}
		})
	}
}

func TestMarkdownFilterShellCommand(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	note := filepath.Join(root, "note.md")
	writeConfig(t, note, "")
	writeConfig(t, GlobalPath(), fmt.Sprintf(`
[filters.shell]
lang = ["example"]
command = ["cat"]
test = ["true"]

[projects.%q]
fence_filters = ["shell"]
`, root))
	script := "printf '%s' 'before failure'\nfalse\nprintf '%s' 'after failure'"
	writeConfig(t, filepath.Join(filepath.Dir(GlobalPath()), "config.d", "90-local.toml"),
		fmt.Sprintf("[filters.shell]\ncommand = '''%s'''\ntest = 'command -v cat'\n", script))
	for _, tc := range []struct{ name, env, executable string }{
		{"login shell", "/bin/bash", "/bin/bash"},
		{"fallback shell", "", "/bin/sh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SHELL", tc.env)
			cfg, err := Load(root)
			if err != nil {
				t.Fatal(err)
			}
			_, _, filters := cfg.MarkdownFilters.ForFile(note)
			if len(filters["example"]) != 1 {
				t.Fatalf("shell filters = %v", filters)
			}
			filter := filters["example"][0]
			command := filter.Filter
			if want := []string{tc.executable, "-ec", "command -v cat"}; !reflect.DeepEqual(filter.Test, want) {
				t.Fatalf("test = %q, want %q", filter.Test, want)
			}
			if want := []string{tc.executable, "-ec", script}; !reflect.DeepEqual(command, want) {
				t.Fatalf("command = %q, want %q", command, want)
			}
			output, err := exec.CommandContext(t.Context(), command[0], command[1:]...).Output()
			if err == nil || string(output) != "before failure" {
				t.Fatalf("shell output = %q, error = %v", output, err)
			}
		})
	}
}

func TestObaqPresetsUseExplicitQueryLanguages(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	vault := t.TempDir()
	note := filepath.Join(vault, "note.md")
	writeConfig(t, note, "")
	writeConfig(t, GlobalPath(), fmt.Sprintf("[projects.%q]\nfence_filters = ['preset:obaq-base', 'preset:obaq-dataviewjs']\n", vault))
	cfg, err := Load(vault)
	if err != nil {
		t.Fatal(err)
	}
	_, _, filters := cfg.MarkdownFilters.ForFile(note)
	if len(filters) != 2 {
		t.Fatalf("preset languages = %v", filters)
	}
	for _, tc := range []struct{ fence, query string }{{"base", "bases"}, {"dataviewjs", "dataviewjs"}} {
		t.Run(tc.fence, func(t *testing.T) {
			matches := filters[tc.fence]
			if len(matches) != 1 || matches[0].Name != "preset:obaq-"+tc.fence {
				t.Fatalf("filters = %v", matches)
			}
			filter := matches[0]
			if want := []string{"obaq", "-l", tc.query, "-e", "@-", "-f", "markdown", "-t", "{file}"}; !reflect.DeepEqual(filter.Filter, want) {
				t.Fatalf("command = %q, want %q", filter.Filter, want)
			}
		})
	}
}

func firstFilterCommands(filters map[string][]MarkdownFilter) map[string][]string {
	if filters == nil {
		return nil
	}
	commands := make(map[string][]string, len(filters))
	for language, matches := range filters {
		commands[language] = matches[0].Filter
	}
	return commands
}
