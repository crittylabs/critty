package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func browserTestMessage[T any](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	var result T
	var run func(tea.Cmd) bool
	run = func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		switch msg := cmd().(type) {
		case T:
			result = msg
			return true
		case tea.BatchMsg:
			for _, child := range msg {
				if run(child) {
					return true
				}
			}
		}
		return false
	}
	if !run(cmd) {
		t.Fatalf("no %T scheduled", result)
	}
	return result
}

func TestFileBrowserLoadsDirectoriesAndPagesOnDemand(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "sub")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range fileBrowserPageSize + 2 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("file-%03d.txt", i)), []byte("root file"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	child := filepath.Join(nested, "inside.md")
	if err := os.WriteFile(child, []byte("# Nested file"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := NewFileBrowser(root, root, true, AppConfig{Project: "Display Project"})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	tree := &app.fileTree
	if len(app.tabs) != 0 || len(tree.rows) != fileBrowserPageSize+3 || !tree.rows[len(tree.rows)-1].more {
		t.Fatalf("initial tree has %d rows and %d tabs", len(tree.rows), len(app.tabs))
	}
	rows := strings.Split(ansi.Strip(app.View().Content), "\n")
	if app.headerHeight() != 2 || !strings.Contains(rows[0], "Close") ||
		!strings.Contains(rows[0], "Display Project") || !strings.Contains(rows[1], "Display Project") {
		t.Fatalf("missing two-row browser header: %q", rows[:2])
	}
	_, top, _, bottom := app.contentBounds()
	width := app.contentPaneWidth()
	for _, row := range rows[top:bottom] {
		if pane := ansi.Cut(row, 0, width); strings.Trim(pane, "│ ") != "" {
			t.Fatalf("content pane is not empty: %q", pane)
		}
	}
	if app.browser.directories[nested].loaded || !tree.rows[3].collapsed {
		t.Fatal("collapsed directory was read before opening")
	}

	app = pressKey(pressKey(app, 'j'), 'j')
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	if app.fileTree.rows[4].path != child || len(app.tabs) != 0 {
		t.Fatal("opening a directory did not reveal its child without opening a file")
	}
	app = pressKey(app, 'j')
	if len(app.tabs) != 0 {
		t.Fatal("moving the Files cursor opened a tab")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if len(app.tabBarItems()) != 1 || app.tab().path != child || !strings.Contains(app.tab().doc.Content, "Nested file") {
		t.Fatal("selecting a file did not open the expected document")
	}

	app.toggleSidebarView()
	app = pressKey(app, 'G')
	tree = &app.fileTree
	if len(tree.rows) != fileBrowserPageSize+7 || tree.rows[len(tree.rows)-1].more || tree.rows[tree.cursor].path != filepath.Join(root, "file-126.txt") {
		t.Fatalf("page continuation has %d rows and selected %+v", len(tree.rows), tree.rows[tree.cursor])
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if len(app.tabs) != 1 || filepath.Base(app.tab().path) != "file-126.txt" {
		t.Fatal("the newly opened file should replace the active tab")
	}
	app.stepViewHistory(false)
	if len(app.tabs) != 1 || app.tab().path != child {
		t.Fatal("Back did not restore the previous file in the same tab")
	}
}

func TestFileBrowserRevealsInitialFileBeyondFirstPage(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range fileBrowserPageSize + 1 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("file-%03d.txt", i)), []byte("text"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "file-128.txt")
	app := NewFileBrowser(path, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != path || row.tabIndex != 0 {
		t.Fatalf("initial file was not revealed: %+v", row)
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: '{', Mod: tea.ModAlt})
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if got := filepath.Base(app.tab().path); got != "file-127.txt" {
		t.Fatalf("previous file = %q, want file-127.txt", got)
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if app.tab().path != path || len(app.tabs) != 1 {
		t.Fatalf("next file = %q (%d tabs), want %q", app.tab().path, len(app.tabs), path)
	}
	count := 0
	for _, row := range app.fileTree.rows {
		if row.path == path {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("initial file appears %d times", count)
	}
}

func TestFileBrowserFileStepLoadsNextPageWithSidebarHidden(t *testing.T) {
	root := t.TempDir()
	for i := range fileBrowserPageSize + 1 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("file-%03d.txt", i)), []byte("text"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "file-127.txt")
	app := NewFileBrowser(path, root, false, AppConfig{})
	app.viewMode = true
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: '}', Mod: tea.ModAlt})
	app, cmd = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if got := filepath.Base(app.tab().path); got != "file-128.txt" || app.sidebarVisible() {
		t.Fatalf("next file = %q, sidebar visible = %t", got, app.sidebarVisible())
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
	if got := filepath.Base(app.tab().path); got != "file-128.txt" || app.browser.openPath != "" {
		t.Fatalf("next at the end moved from %q", got)
	}
}

func TestFileBrowserFileStepKeepsCursorOnUnsupportedFile(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{"a.txt": "first", "b.bin": "\x00", "c.txt": "last"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start := filepath.Join(root, "a.txt")
	app := NewFileBrowser(start, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if app.modal != openExternalModal {
		t.Fatalf("unsupported file opened modal %v, want external application prompt", app.modal)
	}
	app = pressKey(app, 'n')
	if row := app.fileTree.rows[app.fileTree.cursor]; row.name != "b.bin" || app.tab().path != start {
		t.Fatalf("cancel left cursor on %q with %q open", row.name, app.tab().path)
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if got := filepath.Base(app.tab().path); got != "c.txt" {
		t.Fatalf("next file after cancel = %q", got)
	}
}

func TestFileBrowserISearchFollowsExpandedTreeAndSkipsBinaryFiles(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"one/start.txt":        "needle\n",
		"one/unsupported.bin":  "needle\x00",
		"two/nested/match.txt": "other\nneedle\n",
		"root.txt":             "needle\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start := filepath.Join(root, "one", "start.txt")
	next := filepath.Join(root, "two", "nested", "match.txt")
	app := NewFileBrowser(start, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "needle"})
	if !app.isearch.found || app.tab().path != start {
		t.Fatal("search did not start in the current document")
	}
	repeat := func(key rune) {
		t.Helper()
		var cmd tea.Cmd
		app, cmd = updateApp(app, tea.KeyPressMsg{Code: key, Mod: tea.ModCtrl})
		app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	}
	repeat('s')
	if !app.isearch.found || app.tab().path != next || app.tab().cursorLine != 2 || app.modal != noModal {
		t.Fatalf("next file = %q at line %d, modal %v", app.tab().path, app.tab().cursorLine, app.modal)
	}
	repeat('s')
	if app.tab().path != filepath.Join(root, "root.txt") {
		t.Fatal("root-level file must follow the directories")
	}
	repeat('r')
	if app.tab().path != next {
		t.Fatal("reverse search did not move back through the tree")
	}
	app = ctrlKey(app, 'g')
	if app.tab().path != start || app.isearch.active || len(app.browsing.back) != 0 {
		t.Fatal("cancelling browser search did not restore its origin")
	}
}

func TestFileBrowserISearchCanStartWithoutAnOpenFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "first.txt")
	if err := os.WriteFile(path, []byte("needle"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	app = ctrlKey(app, 's')
	app, cmd := updateApp(app, tea.PasteMsg{Content: "needle"})
	app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	if !app.isearch.found || len(app.tabs) != 1 || app.tab().path != path {
		t.Fatal("search did not open the first match from an empty browser")
	}
	app = ctrlKey(app, 'g')
	if len(app.tabs) != 0 || app.isearch.active {
		t.Fatal("cancelling should restore the empty browser")
	}
}

func TestFileBrowserProjectRootsAndParent(t *testing.T) {
	project := filepath.Join(t.TempDir(), "worktree")
	vault := filepath.Join(project, "vault")
	nested := filepath.Join(vault, "notes")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".git"), []byte("gitdir: /fixture/git"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, git := fileBrowserRoot(nested, ""); got != project || !git {
		t.Fatalf("Git worktree starts at %q (Git: %t), want %q", got, git, project)
	}
	if err := os.Mkdir(filepath.Join(vault, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(nested, "start.md")
	if err := os.WriteFile(path, []byte("# Start"), 0o600); err != nil {
		t.Fatal(err)
	}

	root, git := FindFileBrowserRoot(path, false)
	if root != vault || git {
		t.Fatalf("vault starts at %q (Git: %t), want %q", root, git, vault)
	}
	app := NewFileBrowser(path, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	if app.browser.root.path != vault || app.fileTree.rows[app.fileTree.cursor].path != path {
		t.Fatal("nearest vault did not show the current file and its ancestors")
	}

	app.toggleSidebarView()
	app = pressKey(app, tea.KeyBackspace)
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != nested || row.collapsed {
		t.Fatalf("Backspace did not select the open containing directory: %+v", row)
	}
	app = ctrlKey(app, 'h')
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != vault || row.collapsed {
		t.Fatalf("C-h did not select the open browser root: %+v", row)
	}
	app = pressKey(app, tea.KeyBackspace)
	if row := app.fileTree.rows[app.fileTree.cursor]; !row.up || app.browser.root.path != vault || app.fileTree.collapsed[vault] {
		t.Fatalf("Backspace from the root did not select .. in place: %+v", row)
	}
	app = ctrlKey(app, 'h')
	if row := app.fileTree.rows[app.fileTree.cursor]; !row.up || app.browser.root.path != vault {
		t.Fatalf("C-h on .. did not leave the browser in place: %+v", row)
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	if app.browser.root.path != project || app.fileTree.rows[app.fileTree.cursor].path != vault {
		t.Fatal("parent entry did not move up and keep the old root selected")
	}
	if len(app.tabs) != 1 || app.tab().path != path {
		t.Fatal("moving up replaced the current file")
	}
}

func TestFileBrowserRootWithoutMarkers(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	nested := filepath.Join(home, "notes", "archive")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, _ := fileBrowserRoot(nested, home); got != home {
		t.Fatalf("starts at %q, want home %q", got, home)
	}
	other := filepath.Join(base, "outside")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, _ := fileBrowserRoot(other, home); got != filepath.VolumeName(other)+string(filepath.Separator) {
		t.Fatalf("starts at %q, want filesystem root", got)
	}
}
