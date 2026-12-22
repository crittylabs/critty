package tui

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/config"
)

func TestApplicationShortcut(t *testing.T) {
	app := setupAppWithDoc(t, "# Title\n界e\u0301x\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 92, Height: 24})
	app.applications = config.ApplicationBindings{
		"a": {ID: "editor", Name: "Editor", Command: []string{"true", "{file}:{line}:{col}", "{line:0},{col:0}", "{line:1},{col:1}", "{root}", "{file:relative}"}, Terminal: true},
		"f": {Name: "Folders", Command: []string{"browse"}, File: new(false), Directory: true},
	}
	app.tab().cursorLine = 2
	app.setCursorColumn(len("界e\u0301"))
	app, check := pressKeyCmd(app, 'a')
	app, _ = updateApp(app, check())
	screen, _ := app.renderReviewScreen()
	if plain := ansi.Strip(screen); !strings.Contains(plain, "a Editor") || strings.Contains(plain, "Folders") {
		t.Fatal(plain)
	}
	app, cmd := pressKeyCmd(app, 'a')
	ready := browserTestMessage[sourceEditorReadyMsg](t, cmd)
	root := app.projectDirectory()
	relative, err := filepath.Rel(root, app.tab().path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"true", app.tab().path + ":2:3", "1,2", "2,3", root, relative}
	if app.modal != noModal || ready.cmd.Dir != root || !slices.Equal(ready.cmd.Args, want) {
		t.Fatalf("command = %q in %q, want %q", ready.cmd.Args, ready.cmd.Dir, want)
	}
	app.focusOutline()
	app = pressAltKey(app, 'a')
	if target := app.linkChoices.application; target == nil || target.line != 1 {
		t.Fatalf("outline target = %+v", target)
	}
	app = pressKey(app, tea.KeyEscape)
	app.setProjectAccess(root, config.Untrusted)
	t.Setenv("EDITOR", "vi")
	_, cmd = updateApp(app, tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	ready = browserTestMessage[sourceEditorReadyMsg](t, cmd)
	if !slices.Equal(ready.cmd.Args, []string{"vi", "+1", app.tab().path}) || app.tab().cursorLine != 2 {
		t.Fatalf("outline editor = %q, cursor = %d", ready.cmd.Args, app.tab().cursorLine)
	}
}

func TestApplicationsFromFiles(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "some {root} & file.md")
	if err := os.WriteFile(file, []byte("Notes"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{Applications: config.ApplicationBindings{
		"b": {ID: "browse", Name: "Browse", Command: []string{"true", "{file}"}, File: new(false), Directory: true, Terminal: true},
		"r": {ID: "read", Name: "Read", Command: []string{"cat", "{file:basename}", "{file:dirname}"}, Chdir: "subdir", Terminal: true},
	}})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 22})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app, cmd = pressKeyCmd(app, 'a')
	app, _ = updateApp(app, cmd())
	if len(app.linkChoices.rows) != 1 || app.linkChoices.rows[0].destination != "Browse" {
		t.Fatalf("directory choices = %+v", app.linkChoices)
	}
	var click tea.Cmd
	for _, region := range app.modalMouseRegions() {
		if region.action.pick {
			app, click = clickMouseCmd(app, region.rect.left, region.rect.top)
			break
		}
	}
	if got := browserTestMessage[sourceEditorReadyMsg](t, click).cmd.Args; !slices.Equal(got, []string{"true", root}) {
		t.Fatalf("directory click = %q", got)
	}
	t.Setenv("EDITOR", "vi")
	restricted := app
	restricted.setProjectAccess(root, config.Untrusted)
	restricted = pressAltKey(restricted, 'a')
	if restricted.locationError != restrictedMessage || restricted.linkChoices.application != nil {
		t.Fatal("restricted directory allowed registered applications")
	}
	_, cmd = updateApp(restricted, tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	if got := browserTestMessage[sourceEditorReadyMsg](t, cmd).cmd.Args; !slices.Equal(got, []string{"vi", root}) {
		t.Fatalf("directory editor = %q", got)
	}
	app.setTreeCursor(slices.IndexFunc(app.fileTree.rows, func(r treeRow) bool { return r.path == file }))
	app, cmd = pressKeyCmd(app, 'a')
	app, _ = updateApp(app, cmd())
	app, cmd = pressKeyCmd(app, 'r')
	got := browserTestMessage[sourceEditorReadyMsg](t, cmd).cmd
	if !slices.Equal(got.Args, []string{"cat", filepath.Base(file), root}) || got.Dir != filepath.Join(root, "subdir") {
		t.Fatalf("file shortcut = %q in %q", got.Args, got.Dir)
	}
}

func TestApplicationTargets(t *testing.T) {
	root := t.TempDir()
	cfg := loadApplicationConfig(t, root, `
		syntax.aliases.notes = "markdown"
		syntax.files = [{pattern = "docs/*.note", language = "notes"}]
		[keybindings.applications]
		a = "preview"
		b = "folder"
		c = "notes"
		d = "script"
		e = "image"
		[applications.preview]
		command = ["true"]
		targets = ["language:md", "glob:*.{jpg,jpeg,JPG}"]
		[applications.folder]
		command = ["true"]
		file = false
		directory = true
		targets = ["glob:docs/*"]
		[applications.notes]
		command = ["true"]
		directory = true
		targets = ["language:notes", "regexp:^src/.+/tool$"]
		[applications.script]
		command = ["true"]
		targets = ["language:python"]
		[applications.image]
		command = ["true"]
		targets = ['regexp:(?i)^photo\.jpe?g$']
	`)
	if err := os.WriteFile(filepath.Join(root, "tool"), []byte("#!/usr/bin/env python3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := AppModel{syntax: cfg.SyntaxRules, applications: cfg.ApplicationBindings}
	for _, tc := range []struct {
		path string
		dir  bool
		want string
	}{
		{"docs/intro.md", false, "ac"},
		{"docs/intro.note", false, "ac"},
		{"other/intro.note", false, ""},
		{"docs/photo.JPG", false, "ae"},
		{"docs/photo.Jpg", false, "e"},
		{"docs/photo.Jpg.bak", false, ""},
		{"docs/photo.JPG", true, "b"},
		{"other/intro.md", true, ""},
		{"src/bin/tool", true, "c"},
		{"tool", false, "d"},
	} {
		got := app.matchingApplications(filepath.Join(root, tc.path), tc.path, tc.dir)
		if keys := strings.Join(slices.Sorted(maps.Keys(got)), ""); keys != tc.want {
			t.Errorf("%s (directory=%t): keys %q, want %q", tc.path, tc.dir, keys, tc.want)
		}
	}
}

func TestApplicationInputIsolation(t *testing.T) {
	app := setupParallelAppWithDoc(t, "First\n")
	app.applications = config.ApplicationBindings{"a": {Name: "Editor", Command: []string{"editor"}}}
	app.modal = commentModal
	app.modalTextarea.Focus()
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'a', Text: "a"})
	app = pressAltKey(app, 'a')
	if app.modal != commentModal || app.modalTextarea.Value() != "a" {
		t.Fatalf("comment input = %q, modal = %v", app.modalTextarea.Value(), app.modal)
	}
}

func TestApplicationFromSearchField(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.md")
	if err := os.WriteFile(path, []byte("Title\nAn example"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{Applications: config.ApplicationBindings{
		"a": {Name: "Editor", Command: []string{"editor", "{file}"}},
	}})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app.openProjectSearch()
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'a', Text: "a"})
	if app.search.inputs[0].Value() != "a" || app.modal != noModal {
		t.Fatal("a should edit the search query")
	}
	app.search.buildTree([]projectHit{{path: "notes.md", line: 2, text: "An example", matches: []projectMatch{{Start: 5, End: 6}}}})
	app = pressAltKey(app, 'a')
	target := app.linkChoices.application
	if target == nil || target.path != path || target.line != 2 || target.column != 6 {
		t.Fatalf("search target = %+v", target)
	}
	app = pressKey(app, tea.KeyEscape)
	if !app.projectSearchFocused() || app.search.inputs[0].Value() != "a" {
		t.Fatal("closing the menu should preserve the search field")
	}
}

func TestApplicationAvailability(t *testing.T) {
	app := setupParallelAppWithDoc(t, "Text\n")
	test := config.Application{ID: "example", Name: "Example", Command: []string{"true"}, Test: []string{"true"}}
	app.applications = config.ApplicationBindings{"a": test, "b": test}
	app, check := pressKeyCmd(app, 'a')
	app = pressKey(app, 'b')
	if app.linkChoices.application == nil || app.linkChoices.application.shortcut != "b" {
		t.Fatal("second key lost during the test")
	}
	app, launch := updateApp(app, check().(applicationTestResult))
	if app.modal != noModal || openStatus(launch) != "Opened with Example" {
		t.Fatal("the queued shortcut did not launch")
	}
	app, check = pressKeyCmd(app, 'a')
	if check != nil || len(app.linkChoices.rows) != 2 {
		t.Fatal("a new check ran for an already tested application")
	}
	app = pressKey(app, tea.KeyEscape)
	app.applications = config.ApplicationBindings{
		"a": {ID: "unavailable", Name: "Unavailable", Command: []string{"true"}, Test: []string{"false"}},
		"b": test,
	}
	app, check = pressKeyCmd(app, 'a')
	app = pressKey(app, 'a')
	result := check().(applicationTestResult)
	app, _ = updateApp(app, result)
	if len(app.linkChoices.rows) != 1 || app.linkChoices.rows[0].shortcut != "b" || !strings.Contains(app.locationError, "Unavailable: test failed") {
		t.Fatal("a failed test should hide its entry without launching another one")
	}
	app = pressKey(app, tea.KeyEscape)
	app, cmd := updateApp(app, result)
	if cmd != nil || app.modal != noModal {
		t.Fatal("a late test result reopened the menu")
	}
}

func loadApplicationConfig(t *testing.T, root, settings string) *config.Config {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(config.GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.GlobalPath(), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestApplicationFailure(t *testing.T) {
	target := applicationTarget{root: t.TempDir(), bindings: config.ApplicationBindings{
		"a": {Name: "Example", Command: []string{"sh", "-c", "echo 'cannot open file' >&2; exit 3"}},
	}}
	if msg := target.launch("a")(); msg != linkOpenErrorMsg("Example: exit status 3: cannot open file") {
		t.Fatalf("launch error = %v", msg)
	}
}

func TestApplicationObsidian(t *testing.T) {
	cfg := loadApplicationConfig(t, "", `keybindings.applications.a = "preset:obsidian"`)
	opened := stubOpener(t, false)
	target := applicationTarget{sourceLocation: sourceLocation{path: "/notes/A + B#1?.md"}, bindings: cfg.ApplicationBindings}
	status := openStatus(target.launch("a"))
	if len(*opened) != 1 || (*opened)[0] != externalOpener()+" obsidian://open?path=%2Fnotes%2FA%20%2B%20B%231%3F.md" {
		t.Fatalf("opener = %q, status = %q", *opened, status)
	}
}
