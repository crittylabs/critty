package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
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

func TestViewFilesHonorGlobalGitIgnore(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		repository, configured bool
	}{
		{name: "configured global ignore", repository: true, configured: true},
		{name: "default global ignore", repository: true},
		{name: "folder outside Git"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, global := t.TempDir(), t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", global)
			t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(global, "gitconfig"))
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			write := func(path, content string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ignore := filepath.Join(global, "git", "ignore")
			if tc.repository {
				runGitIn(t, root, "init", "-q")
				if tc.configured {
					ignore = filepath.Join(global, "shared ignore")
					runGitIn(t, root, "config", "--global", "core.excludesFile", ignore)
				}
				write(filepath.Join(root, ".gitignore"), "!keep.tmp\n")
				write(filepath.Join(root, ".git", "info", "exclude"), "private.md\n")
				write(filepath.Join(root, "tracked.tmp"), "")
				write(filepath.Join(root, "kept", "sub", "tracked.tmp"), "")
				write(filepath.Join(root, "removed", "sub", "tracked.md"), "")
				runGitIn(t, root, "add", "-f", "tracked.tmp", "kept/sub/tracked.tmp", "removed/sub/tracked.md")
				if err := os.Remove(filepath.Join(root, "removed", "sub", "tracked.md")); err != nil {
					t.Fatal(err)
				}
				write(filepath.Join(root, "ignored-only", "sub", "ignored.tmp"), "")
			}
			if err := os.MkdirAll(filepath.Join(root, "empty", "sub"), 0700); err != nil {
				t.Fatal(err)
			}
			write(ignore, "*.tmp\n/root-only.txt\ncache/\n")
			for _, path := range []string{"untracked.md", "hide\nme.tmp", ":(icase)hide.tmp", "keep.tmp", "private.md", "root-only.txt", "cache/note.md", "nested/root-only.txt", "nested/hide.tmp"} {
				write(filepath.Join(root, path), "")
			}
			app := NewFileBrowser(root, root, true, AppConfig{})
			app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
			app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
			visible := make(map[string]bool)
			for _, row := range app.fileTree.rows {
				visible[filepath.Base(row.path)] = true
			}
			for _, path := range []string{"hide\nme.tmp", ":(icase)hide.tmp", "private.md", "root-only.txt", "cache"} {
				if visible[path] == tc.repository {
					t.Errorf("unexpected visibility for %q: %t", path, visible[path])
				}
			}
			if !visible["untracked.md"] || !visible["keep.tmp"] || visible["tracked.tmp"] != tc.repository {
				t.Errorf("unexpected repository exceptions: %v", visible)
			}
			if visible["empty"] || visible["ignored-only"] || visible["removed"] || visible["kept"] != tc.repository {
				t.Errorf("unexpected visibility for nested directories: %v", visible)
			}
			dark, background := terminalIsDark, terminalBackground
			t.Cleanup(func() { initAdaptiveStylesWithBackground(dark, background) })
			for i, row := range app.fileTree.rows {
				if row.name == "tracked.tmp" && row.untracked {
					t.Fatal("tracked file is marked untracked")
				}
				if row.name != "untracked.md" {
					continue
				}
				if row.untracked != tc.repository {
					t.Fatalf("untracked marker = %t, want %t", row.untracked, tc.repository)
				}
				if tc.repository {
					for _, dark := range []bool{false, true} {
						initAdaptiveStyles(dark)
						app.setTreeCursor(i)
						style := sourceWordStyle(t, app.fileTree.lines[i], row.name)
						want := lipgloss.LightDark(dark)(lipgloss.Color("#5D6671"), lipgloss.Color("#A0A7B0"))
						if !sameColor(style.Fg, want) || !sameColor(style.Bg, buttonBackground) {
							t.Fatalf("selected untracked label in dark=%t: foreground = %v, background = %v", dark, style.Fg, style.Bg)
						}
					}
				}
			}
			nested := browserTestMessage[browserDirectoryLoaded](t, app.browser.readDirectory(filepath.Join(root, "nested")))
			if tc.repository && (nested.err != nil || len(nested.entries) != 1 || nested.entries[0].Name() != "root-only.txt" || !nested.untracked["root-only.txt"]) {
				t.Fatalf("unexpected nested entries: %v, error: %v", nested.entries, nested.err)
			}
		})
	}
}

func TestFilesAndSearchShareIgnoredVisibility(t *testing.T) {
	root := newGitRepo(t)
	for name, body := range map[string]string{
		".gitignore":  "ignored.txt\nkept/\n",
		".settings":   "needle\n",
		"ignored.txt": "needle\n",
		"kept/a.txt":  "needle\n",
		"kept/b.txt":  "needle\n",
		"normal.txt":  "needle\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGitIn(t, root, "add", "-f", "kept/a.txt", ".settings")
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	checkTree := func(ignored bool) {
		t.Helper()
		for name, want := range map[string]bool{".git": false, ".settings": true, "ignored.txt": ignored, "normal.txt": true, "kept": true} {
			seen := slices.ContainsFunc(app.fileTree.rows, func(row treeRow) bool { return row.path == filepath.Join(root, name) })
			if seen != want {
				t.Fatalf("%s visible = %t, want %t", name, seen, want)
			}
		}
	}
	checkTree(false)
	kept := filepath.Join(root, "kept")
	dir := browserTestMessage[browserDirectoryLoaded](t, app.browser.readDirectory(kept))
	if len(dir.entries) != 1 || dir.entries[0].Name() != "a.txt" {
		t.Fatalf("ignored directory lost tracked contents: %v", dir.entries)
	}
	rect := app.ignoredButtonRect()
	app, cmd = clickMouseCmd(app, rect.left, rect.top)
	if !app.browser.includeIgnored {
		t.Fatalf("click did not toggle visibility: %+v", rect)
	}
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	checkTree(true)
	ignoredPath := filepath.Join(root, "ignored.txt")
	i := slices.IndexFunc(app.fileTree.rows, func(row treeRow) bool { return row.path == ignoredPath })
	if i < 0 || !sameColor(sourceWordStyle(t, app.fileTree.lines[i], "ignored.txt").Fg, ignoredFileColor()) {
		t.Fatal("ignored file did not receive a muted name")
	}
	label := tabLabel{tab: &FileTab{path: ignoredPath}, path: ignoredPath}
	if !sameColor(app.tabStyle(0, label).GetForeground(), ignoredFileColor()) {
		t.Fatal("ignored file tab did not receive a muted name")
	}
	app.openProjectSearch()
	if !app.search.includeIgnored {
		t.Fatal("Search did not inherit Files' visibility")
	}
	app.search.inputs[0].SetValue("needle")
	results := browserTestMessage[projectResults](t, app.search.run(false))
	if !slices.ContainsFunc(results.hits, func(hit projectHit) bool { return hit.path == "ignored.txt" }) {
		t.Fatalf("Search omitted ignored file: %+v", results)
	}
	app.search.buildTree(results.hits)
	nested := slices.IndexFunc(app.search.hits, func(hit projectHit) bool { return hit.path == "kept/b.txt" })
	if nested < 0 {
		t.Fatal("Search omitted the ignored descendant")
	}
	app, cmd = updateApp(app, browserTestMessage[projectPreview](t, app.previewProjectHit(nested)))
	app, _ = updateApp(app, browserTestMessage[ignoredTabsLoaded](t, cmd))
	if got := sourceWordStyle(t, app.renderTabBar(), "b.txt").Fg; !sameColor(got, ignoredFileColor()) {
		t.Fatalf("Search-opened ignored tab color = %v, want %v", got, ignoredFileColor())
	}
	app = pressAltKey(app, 's')
	app = pressKey(app, 'h')
	if app.browser.includeIgnored || app.search.includeIgnored {
		t.Fatal("Search did not update Files' visibility")
	}
	app, cmd = pressKeyCmd(app, tea.KeyEscape)
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	checkTree(false)
}

func TestIndependentDirectoryInWorktree(t *testing.T) {
	root := newGitRepo(t)
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip(err)
	}
	for name, body := range map[string]string{
		".gitignore":        "scratch/**\n",
		"tracked.md":        "tracked\n",
		"scratch/.ignore":   "local.tmp\n",
		"scratch/README.md": "# Scratch\n",
		"scratch/note.md":   "needle visible\n",
		"scratch/local.tmp": "needle excluded\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGitIn(t, root, "add", ".gitignore", "tracked.md")
	scratch := filepath.Join(root, "scratch")
	if dir, git := FindFileBrowserRoot(filepath.Join(scratch, "note.md"), false, nil); dir != scratch || git {
		t.Fatalf("independent file view starts at %q (Git %t)", dir, git)
	}
	app := NewFileBrowser(scratch, scratch, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.note == nil || !strings.Contains(app.folder.pane.tab().doc.Content, "note.md") || strings.Contains(app.folder.pane.tab().doc.Content, "local.tmp") {
		t.Fatal("folder preview should show ignored worktree files and respect its own .ignore")
	}
	app, cmd = pressKeyCmd(ctrlKey(app, 'x'), '/')
	app, _ = updateApp(app, browserTestMessage[projectTypes](t, cmd))
	app, cmd = pressKeyCmd(typeSearch(app, "needle"), tea.KeyEnter)
	app, _ = updateApp(app, browserTestMessage[projectResults](t, cmd))
	if len(app.search.hits) != 1 || app.search.hits[0].path != "note.md" {
		t.Fatalf("independent search hits = %+v", app.search.hits)
	}
	app.closeProjectSearch()
	app.openBrowserRow(treeRow{up: true, path: root}, false)
	if !app.browser.searchGit || app.browser.independent || app.browser.searchRoot != root || app.browser.projectRoot != root {
		t.Fatal("parent should restore Git project search")
	}
	parent := browserTestMessage[browserDirectoryLoaded](t, app.browser.readDirectory(root))
	if slices.ContainsFunc(parent.entries, func(entry os.DirEntry) bool { return entry.Name() == "scratch" }) {
		t.Fatal("parent should respect Git ignore rules")
	}
	if files := app.browser.rgFileList(scratch); files == nil || !files.independent {
		t.Fatal("explicitly opened independent directory should remain reachable")
	}
}

func TestViewFilesUseRipgrepOutsideWorktrees(t *testing.T) {
	rg, err := exec.LookPath("rg")
	if err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "empty", "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		".ignore":            "cache/\nsub/excluded.txt\n",
		".rgignore":          "other.txt\n",
		".gitignore":         "generated.txt\n",
		".settings":          "",
		"cache/note.md":      "",
		"generated.txt":      "",
		"other.txt":          "",
		"sub/a\nb.txt":       "",
		"sub/excluded.txt":   "",
		"deep/child/note.md": "",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(t *testing.T, want []string) {
		t.Helper()
		app := NewFileBrowser(root, root, true, AppConfig{})
		app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
		app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
		var paths []string
		for _, row := range app.fileTree.rows {
			if row.path != root && !row.up {
				paths = append(paths, filepath.Base(row.path))
			}
		}
		if !slices.Equal(paths, want) {
			t.Errorf("root entries = %q, want %q", paths, want)
		}
	}
	filtered := []string{"deep", "sub", ".gitignore", ".ignore", ".rgignore", ".settings", "generated.txt"}
	check(t, filtered)
	app := NewFileBrowser(root, root, true, AppConfig{})
	sub := filepath.Join(root, "sub")
	app.browser.addDirectory(sub, nil)
	nested := browserTestMessage[browserDirectoryLoaded](t, app.browser.readDirectory(sub))
	if nested.err != nil || len(nested.entries) != 1 || nested.entries[0].Name() != "a\nb.txt" {
		t.Fatalf("nested entries = %v, error = %v", nested.entries, nested.err)
	}

	t.Run("without Git", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Symlink(rg, filepath.Join(dir, "rg")); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		check(t, filtered)
	})
	t.Run("without ripgrep", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		check(t, []string{"cache", "deep", "sub", ".gitignore", ".ignore", ".rgignore", ".settings", "generated.txt", "other.txt"})
	})
}

func TestFileBrowserLoadsDirectoriesAndPagesOnDemand(t *testing.T) {
	root := newGitRepo(t)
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
	_, top, _, _ := app.contentBounds()
	width := app.contentPaneWidth()
	const hint = "Select a file to view its contents here."
	pane := ansi.Cut(rows[top+2], 1, width-1)
	left, right, found := strings.Cut(pane, hint)
	if !found || len(left)-len(right) < -1 || len(left)-len(right) > 1 {
		t.Fatalf("expected a centered hint on the third row: %q", pane)
	}
	if app.browser.directories[nested].loaded || !tree.rows[2].collapsed {
		t.Fatal("collapsed directory was read before opening")
	}

	app = pressKey(app, 'j')
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	if app.fileTree.rows[3].path != child || len(app.tabs) != 0 {
		t.Fatal("opening a directory did not reveal its child without opening a file")
	}
	app, cmd = pressKeyCmd(app, 'j')
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if len(app.tabs) != 1 || app.tab().path != child || app.focused != commentPane {
		t.Fatal("moving the Files cursor did not preview the file with focus in Files")
	}
	app = pressKey(app, tea.KeyEnter)
	if app.focused != contentPane || !strings.Contains(app.tab().doc.Content, "Nested file") {
		t.Fatal("Enter did not move focus to the preview")
	}

	if strings.Contains(ansi.Strip(app.View().Content), hint) {
		t.Fatal("file selection hint remained after opening a file")
	}

	app.toggleSidebarView()
	app, cmd = pressKeyCmd(app, 'G')
	tree = &app.fileTree
	if len(tree.rows) != fileBrowserPageSize+6 || tree.rows[len(tree.rows)-1].more || tree.rows[tree.cursor].path != filepath.Join(root, "file-127.txt") {
		t.Fatalf("page continuation has %d rows and selected %+v", len(tree.rows), tree.rows[tree.cursor])
	}
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if len(app.tabs) != 1 || filepath.Base(app.tab().path) != "file-127.txt" || app.focused != commentPane {
		t.Fatal("the preview should follow the cursor across pages")
	}
	app = pressKey(app, tea.KeyEnter)
	app.stepViewHistory(false)
	if len(app.tabs) != 1 || app.tab().path != child {
		t.Fatal("Back did not restore the previous file in the same tab")
	}
}

func TestViewFilesPreviewSkipsHistoryAndExternalPrompt(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, body := range map[string]string{"a.txt": "first", "b.txt": "second", "c.txt": "third", "d.bin": "\x00"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	start := filepath.Join(root, "a.txt")
	app := NewFileBrowser(start, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app.toggleSidebarView()
	app, cmd = pressKeyCmd(app, tea.KeyDown)
	stale := browserTestMessage[viewLinkLoadedMsg](t, cmd)
	app, cmd = pressKeyCmd(app, 'j')
	current := browserTestMessage[viewLinkLoadedMsg](t, cmd)
	app, _ = updateApp(app, stale)
	if app.tab().path != start {
		t.Fatal("an earlier preview replaced the file after the cursor moved on")
	}
	app, _ = updateApp(app, current)
	if filepath.Base(app.tab().path) != "c.txt" || app.focused != commentPane || len(app.browsing.back) != 0 {
		t.Fatalf("preview selected %q, focus %v, history length %d", app.tab().path, app.focused, len(app.browsing.back))
	}
	app, cmd = pressKeyCmd(app, 'j')
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if app.modal != noModal || filepath.Base(app.tab().path) != "c.txt" {
		t.Fatal("previewing an unsupported file interrupted browsing")
	}
	app, cmd = pressKeyCmd(app, tea.KeyEnter)
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if app.modal != openExternalModal {
		t.Fatal("Enter did not offer to open the unsupported file")
	}
	app = pressKey(app, tea.KeyEscape)
	app = pressKey(app, 'k')
	app = pressKey(app, tea.KeyEnter)
	if app.focused != contentPane || len(app.browsing.back) != 1 || app.browsing.back[0].tab.path != start {
		t.Fatal("opening a preview did not record only the original file")
	}
}

func TestViewFilesCyclesPinnedTabs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	var pins []review.AttachedDocument
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		pins = append(pins, review.AttachedDocument{Source: path})
	}
	app := NewFileBrowser(pins[0].Source, root, false, AppConfig{Documents: pins})
	app, _ = updateApp(app, app.loadDocuments()())
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 26})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app.toggleSidebarView()
	app.tabs[1].pinned = false
	for _, step := range []struct {
		key rune
		tab int
	}{{'n', 2}, {'n', 0}, {'N', 2}} {
		app = pressKey(app, step.key)
		if app.tab().path != pins[step.tab].Source || app.focused != commentPane ||
			app.fileTree.rows[app.fileTree.cursor].path != app.tab().path {
			t.Fatalf("%c selected %q, focus %v", step.key, app.tab().path, app.focused)
		}
	}
	for i := range app.tabs {
		app.tabs[i].pinned = false
	}
	app = pressKey(app, 'N')
	if app.tab().path != pins[2].Source {
		t.Fatal("N moved to an unpinned tab")
	}
}

func TestFileBrowserRevealsInitialFileBeyondFirstPage(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	app = pressKey(app, 'P')
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "needle"})
	if !app.isearch.found || app.tab().path != start {
		t.Fatal("search did not start in the current document")
	}
	app = ctrlKey(app, 's')
	if app.isearchAllFiles() || !app.isearch.failing || app.isearch.browser.scan != nil {
		t.Fatal("opening a file should limit search to that file by default")
	}
	app = typeSearch(pressAltKey(app, 's'), "m")
	repeat := func(key rune) {
		t.Helper()
		var cmd tea.Cmd
		app, cmd = updateApp(app, tea.KeyPressMsg{Code: key, Mod: tea.ModCtrl})
		app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	}
	repeat('s')
	if len(app.tabs) != 2 || !app.tabs[0].pinned || app.tabs[0].path != start {
		t.Fatal("search replaced the pinned origin")
	}
	if !app.isearch.found || app.tab().path != next || app.tab().cursorLine != 2 || app.modal != noModal {
		t.Fatalf("next file = %q at line %d, modal %v", app.tab().path, app.tab().cursorLine, app.modal)
	}
	binary := filepath.Join(root, "one", "unsupported.bin")
	if !app.browser.binarySearchFiles.contains(binary) {
		t.Fatal("Files search did not cache the unsupported file")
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
	app = ctrlKey(app, 'r')
	if !app.isearchAllFiles() {
		t.Fatal("the next search should keep the chosen scope")
	}
	app = clickISearchAction(t, app, isearchFiles)
	app = ctrlKey(app, 'g')
	app = ctrlKey(app, 's')
	if app.isearchAllFiles() {
		t.Fatal("the Files button should also set the scope for the next search")
	}
	app = ctrlKey(app, 'g')
	app.openProjectSearch()
	if !app.search.binaryFiles.contains(binary) {
		t.Fatal("Project Search did not reuse the Files search cache")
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
	t.Parallel()
	project := filepath.Join(t.TempDir(), "worktree")
	vault := filepath.Join(project, "vault")
	nested := filepath.Join(vault, "notes")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, project, "init", "-q")
	if err := os.WriteFile(filepath.Join(nested, "tracked.md"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, project, "add", "vault/notes/tracked.md")
	if got, git := fileBrowserRoot(nested, "", nil); got != project || !git {
		t.Fatalf("Git worktree starts at %q (Git: %t), want %q", got, git, project)
	}
	if err := os.Mkdir(filepath.Join(vault, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(nested, "start.md")
	if err := os.WriteFile(path, []byte("# Start"), 0o600); err != nil {
		t.Fatal(err)
	}

	root, git := FindFileBrowserRoot(path, false, nil)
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

func TestBrowserFolderIconKeepsContentFocus(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "file.txt")
	if err := os.WriteFile(path, []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(path, root, false, AppConfig{})
	app.icons = icons.Nerd
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app.focused = contentPane
	left, top, _, _ := app.commentBounds()
	app = clickMouse(app, left+paneHorizontalPadding, top+1)
	if !app.fileTree.collapsed[root] || app.focused != contentPane || app.fileTree.cursor != 1 || app.tab().path != path {
		t.Fatal("folding the root should keep the file open and leave the tree cursor on the root")
	}
	app = clickMouse(app, left+paneHorizontalPadding+app.fileTree.viewport.Width()-1, top+1)
	if app.fileTree.collapsed[root] || app.focused != commentPane || app.fileTree.cursor != 1 {
		t.Fatal("clicking past the root name should expand and focus it")
	}
}

func TestBrowserPinnedTabs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("first\nsecond\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	left, top, _, _ := app.commentBounds()
	click := tea.MouseClickMsg{Button: tea.MouseLeft, X: left + paneHorizontalPadding + app.fileTree.viewport.Width() - 1, Y: top + 2}
	app, cmd = updateApp(app, click)
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if !strings.HasSuffix(ansi.Strip(app.fileTree.lines[2]), "⚑") {
		t.Fatal(app.fileTree.lines)
	}
	pinnedRect, _ := app.viewedButton()
	app.tab().pinned = false
	unpinnedRect, label := app.viewedButton()
	app.tab().pinned = true
	if pinnedRect != unpinnedRect || strings.TrimSpace(ansi.Strip(label)) != "⚐" {
		t.Fatalf("unstable portable pin button: %v, %v, %q", pinnedRect, unpinnedRect, label)
	}
	app.focused = contentPane
	app.tab().cursorLine = 2
	if !app.focusViewedButton() {
		t.Fatal("could not focus the pin button")
	}
	app = pressKey(app, ' ')
	if app.tab().pinned {
		t.Fatal("Space did not unpin the file")
	}
	app = pressKey(app, ' ')
	if !app.tab().pinned {
		t.Fatal("Space did not pin the file")
	}
	app.icons = icons.Nerd
	app.renderFileTree()
	row := terminalRowCells(app.fileTree.lines[2], 0)
	pin := row[app.fileTree.viewport.Width()-1]
	if pin.Content != "\U000f0403" || pin.Style.Fg == nil {
		t.Fatalf("missing colored Nerd Font pin: %v", pin)
	}
	if r, g, b, _ := pin.Style.Fg.RGBA(); r <= g || r <= b {
		t.Fatal("expected a red pin")
	}
	app.tab().cursorLine = 2
	for i, name := range []string{"b.txt", "c.txt"} {
		app, cmd = updateApp(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: left + paneHorizontalPadding + 3, Y: top + 3 + i})
		app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
		if len(app.tabs) != 2 || filepath.Base(app.tab().path) != name || !app.tabs[0].pinned {
			t.Fatalf("opening %s left %d tabs, active %s", name, len(app.tabs), app.tab().path)
		}
	}
	app.stepViewHistory(false)
	if len(app.tabs) != 2 || filepath.Base(app.tab().path) != "b.txt" {
		t.Fatal("history replaced a pin")
	}
	app = pressKey(app, tea.KeyTab)
	if app.activeTab != 0 || app.tab().cursorLine != 2 {
		t.Fatal("switching tabs did not restore the pinned file")
	}
	app = pressKey(app, tea.KeyTab)
	if app.activeTab != 0 {
		t.Fatal("Tab must skip the unpinned preview even with just one pin")
	}
	app = pressKey(app, 'P')
	if len(app.tabs) != 1 || app.tab().pinned || strings.Contains(ansi.Strip(app.View().Content), "\U000f0403") {
		t.Fatal("unpinning should leave the current file as the only preview")
	}
	rect, label := app.viewedButton()
	if strings.TrimSpace(ansi.Strip(label)) != "\U000f0931" {
		t.Fatalf("missing inactive pin: %q", label)
	}
	app = applyActionFlashInput(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: rect.left + 1, Y: rect.top})
	assertActionFlashCell(t, app, rect.left+1, rect.top)
	focused, label := app.viewedButton()
	if !app.tab().pinned || focused != rect || strings.TrimSpace(ansi.Strip(label)) != "\U000f0403" {
		t.Fatalf("pinned button moved or has the wrong icon: %q", label)
	}
	for _, cell := range terminalRowCells(label, 0) {
		if !sameColor(cell.Style.Bg, textPrimary) {
			t.Fatalf("focus did not cover the entire button: %q", label)
		}
	}
	app = pressKey(app, tea.KeyEnter)
	if app.tab().pinned {
		t.Fatal("Enter should unpin the file from the focused button")
	}
	_, label = app.viewedButton()
	bg := terminalRowCells(label, 0)[1].Style.Bg
	if sameColor(bg, textPrimary) || sameColor(bg, buttonBackground) {
		t.Fatal("inactive pin should have a distinct, softer focus background")
	}
}

func TestBrowserPinAll(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("match\nmatch\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
	app.openProjectSearch()
	s := app.search
	s.buildTree([]projectHit{{path: "a.txt", line: 1}, {path: "a.txt", line: 2}, {path: "b.txt", line: 1}})
	left, top, _, _ := app.commentBounds()
	panel := app.projectLayout()
	for y, line := range strings.Split(ansi.Strip(panel.body), "\n") {
		if before, _, ok := strings.Cut(line, "⚐ All"); ok {
			var cmd tea.Cmd
			app, cmd = updateApp(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: left + paneHorizontalPadding + ansi.StringWidth(before), Y: top + y})
			app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
		}
	}
	if len(app.tabs) != 2 || app.tabs[1].doc != nil {
		t.Fatal("Pin all should open the first file and defer reading the second")
	}
	if !app.tabs[0].pinned || !app.tabs[1].pinned {
		t.Fatal("Pin all should keep one pin per file")
	}
	for _, layout := range []int{0, 1} {
		s.layout = layout
		pane := ansi.Strip(app.renderSidebarPane())
		if strings.Count(pane, " ⚑│") != 2 {
			t.Fatalf("expected both pins against the border: %s", pane)
		}
		screen := ansi.Strip(app.View().Content)
		clicked := false
		for y, line := range strings.Split(screen, "\n") {
			before, _, ok := strings.Cut(line, "⚑│")
			if !ok || !strings.Contains(before, "b.txt") {
				continue
			}
			click := tea.MouseClickMsg{Button: tea.MouseLeft, X: ansi.StringWidth(before), Y: y}
			for _, pinned := range []bool{false, true} {
				app = applyActionFlashInput(app, click)
				assertActionFlashCell(t, app, click.X, click.Y)
				app, _ = updateApp(app, actionFlashExpiredMsg{flash: app.actionFlash})
				if app.projectResultsPinned() != pinned || app.activeTab != 0 || !app.tab().pinned || s.selected != 0 {
					t.Fatalf("layout %d: gutter should toggle only b.txt", layout)
				}
				app, _ = updateApp(app, tea.MouseMotionMsg{X: 0, Y: y})
				if strings.Contains(ansi.Strip(app.View().Content), "⚐│") {
					t.Fatal("hover mark remained after leaving Search")
				}
				app, _ = updateApp(app, tea.MouseMotionMsg{X: click.X - 4, Y: y})
				row := strings.Split(ansi.Strip(app.View().Content), "\n")[y]
				want := "⚐│"
				if pinned {
					want = "⚑│"
				}
				if !strings.HasSuffix(row, want) {
					t.Fatalf("unexpected hover mark: %q", row)
				}
			}
			clicked = true
			break
		}
		if !clicked {
			t.Fatalf("layout %d: missing b.txt pin in %s", layout, screen)
		}
	}
	item := app.tabBarItems()[1]
	app, cmd := updateApp(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: item.left, Y: app.headerHeight()})
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	if app.activeTab != 1 || app.tab().doc == nil || !app.tab().pinned {
		t.Fatal("clicking an inactive pin should load it in place")
	}
	app.showProjectPreview(browserTestMessage[projectPreview](t, app.previewProjectHit(1)))
	if app.activeTab != 0 || app.tab().cursorLine != 2 || !app.tab().pinned || len(app.tabs) != 2 {
		t.Fatal("preview should reuse the pin at the matching line")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if app.activeTab != 1 || s.selected != 1 {
		t.Fatal("Shift+Tab should wrap to the last pin without moving the Search cursor")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: '}', Mod: tea.ModAlt})
	if app.activeTab != 0 {
		t.Fatal("M-} should wrap to the first pin")
	}

	other := filepath.Join(root, "other.txt")
	app.toggleBrowserPin(other)
	app.icons = icons.Nerd
	for _, label := range []string{"\U000f0403 All", "\U000f0931 All"} {
		screen := ansi.Strip(app.View().Content)
		before, _, ok := strings.Cut(screen, label)
		if !ok {
			t.Fatalf("missing %s in %s", label, screen)
		}
		x := ansi.StringWidth(before[strings.LastIndex(before, "\n")+1:])
		y := strings.Count(before, "\n")
		line := strings.Split(app.View().Content, "\n")[y]
		if !sameColor(terminalRowCells(line, 0)[x+2].Style.Fg, pinColor(terminalIsDark)) {
			t.Fatalf("%s did not use the pin color", label)
		}
		app = applyActionFlashInput(app, tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
		assertActionFlashCell(t, app, x, y)
		app, _ = updateApp(app, actionFlashExpiredMsg{flash: app.actionFlash})
		if label == "\U000f0403 All" && (len(app.tabs) != 2 || app.tab().pinned || app.tab().path != filepath.Join(root, "a.txt")) {
			t.Fatal("Unpin all should keep the active preview and unrelated pin")
		}
		if i := app.browserTabIndex(other); i < 0 || !app.tabs[i].pinned {
			t.Fatal("changed a pin outside the search results")
		}
	}
	if len(app.tabs) != 3 || !app.projectResultsPinned() {
		t.Fatal("Pin all did not restore the matching pins")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'A', Mod: tea.ModAlt})
	if app.projectResultsPinned() || len(app.tabs) != 2 {
		t.Fatal("M-A should unpin the matching files")
	}
}

func TestRootMarkers(t *testing.T) {
	outer := t.TempDir()
	project := filepath.Join(outer, "project")
	nested := filepath.Join(project, "nested")
	for _, dir := range []string{filepath.Join(outer, ".git"), filepath.Join(project, ".svn"), nested} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(nested, "notes.md")
	markers := []string{".svn", ".project"}
	check := func(want string, wantGit bool) {
		t.Helper()
		if root, git := FindFileBrowserRoot(path, false, markers); root != want || git != wantGit {
			t.Fatalf("root = %q (Git: %t), want %q (Git: %t)", root, git, want, wantGit)
		}
	}
	check(project, false)
	if root, git := FindFileBrowserRoot(nested, true, markers); root != nested || git {
		t.Fatalf("explicit directory = %q (Git: %t)", root, git)
	}
	for _, name := range []string{".project", ".git"} {
		if err := os.WriteFile(filepath.Join(nested, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		check(nested, name == ".git")
	}
}

func TestFileBrowserRootWithoutMarkers(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	nested := filepath.Join(home, "notes", "archive")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, _ := fileBrowserRoot(nested, home, nil); got != home {
		t.Fatalf("starts at %q, want home %q", got, home)
	}
	other := filepath.Join(base, "outside")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, _ := fileBrowserRoot(other, home, nil); got != filepath.VolumeName(other)+string(filepath.Separator) {
		t.Fatalf("starts at %q, want filesystem root", got)
	}
}
