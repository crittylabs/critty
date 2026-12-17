package tui

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v3/internal/document"
	gitpkg "github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestFileTreeAbsolutePathsUseProjectHierarchy(t *testing.T) {
	root := newGitRepo(t)
	subdir := filepath.Join(root, "internal")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	paths := []string{
		filepath.Join(root, "internal", "api", "z.go"),
		filepath.Join(root, "internal", "a.go"),
		filepath.Join(root, "root.go"),
	}
	for _, cwd := range []string{root, subdir} {
		t.Run(filepath.Base(cwd), func(t *testing.T) {
			t.Chdir(cwd)
			app := newFileTreeTestApp()
			app.tabs = app.tabs[:len(paths)]
			for i, path := range paths {
				app.tabs[i].path = path
			}
			app.fileTree = newFileTree()
			app.orderTabsByTree()
			app.syncFileTree()
			if label := ansi.Strip(app.renderTabWidth(app.tabLabels(), 0, 0)); label != "▐i/a/z.go▌" {
				t.Fatalf("single-root tab includes redundant ancestors: %q", label)
			}
			var names []string
			for _, row := range app.fileTree.rows {
				names = append(names, row.name)
			}
			if got := strings.Join(names, "/"); got != "test-project/internal/api/z.go/a.go/root.go" {
				t.Fatalf("tree includes redundant ancestors: %s", got)
			}
			for i, path := range paths {
				if app.tabs[i].path != path {
					t.Fatal("tree ordering changed source paths")
				}
			}
			app.toggleTreeDir(1)
			app.activeTab = 2
			app.syncFileTree()
			app.activeTab = 0
			app.syncFileTree()
			if app.fileTree.collapsed["internal"] || app.fileTree.collapsed["internal/api"] {
				t.Fatal("following an absolute-path tab did not unfold its displayed ancestors")
			}
			if got := app.fileTree.rows[app.fileTree.cursor].path; got != paths[0] {
				t.Fatalf("selected source path = %q, want %q", got, paths[0])
			}
			app.setTreeCursor(len(app.fileTree.rows) - 1)
			if app.activeTab != 2 || app.tab().path != paths[2] {
				t.Fatal("selecting a tree file opened the wrong source")
			}
		})
	}
}

func TestReviewTabsFollowExpandedTreeOrder(t *testing.T) {
	t.Parallel()
	files := []gitpkg.FileChange{
		{Path: "root.go"}, {Path: "a.go"}, {Path: "a/y.go"},
		{Path: "b/x.go"}, {Path: "a/z/sub.go"}, {Path: "a/sub/z.go"},
		{Path: "a/a.go"}, {Path: ".config"}, {Path: "attachments/local.md"},
	}
	docs := []review.AttachedDocument{
		{ID: "z", Source: "/docs/z.md", Name: "z.md"},
		{ID: "a", Source: "/docs/a.md", Name: "a.md"},
		{ID: "removed", Source: "/docs/removed.md", Name: "removed.md", Removed: true},
	}
	sess := &review.Session{CJ: review.NewCritJSON()}
	sess.SetFileComments(docs[2].Path(), "", []review.Comment{{ID: "removed-comment", Body: "keep"}})
	sess.SetFileComments("c/outside.go", "", []review.Comment{{ID: "outside-comment", Body: "keep"}})
	app := NewCodeReviewApp(files, "HEAD", AppConfig{Patch: &gitpkg.Patch{}, Session: sess, Documents: docs})
	want := []string{
		docs[0].Path(), docs[1].Path(),
		"a/sub/z.go", "a/z/sub.go", "a/a.go", "a/y.go",
		"attachments/local.md", "b/x.go", "c/outside.go", ".config", "a.go", "root.go", docs[2].Path(),
	}
	if len(app.tabs) != len(want) {
		t.Fatalf("tab count = %d, want %d", len(app.tabs), len(want))
	}
	for i, path := range want {
		if app.tabs[i].path != path {
			t.Fatalf("tab %d = %q, want %q", i, app.tabs[i].path, path)
		}
	}
	app.syncFileTree()
	index := 0
	for _, row := range visibleTreeRows(app.fileTree.root, nil) {
		if row.isDir {
			continue
		}
		if row.tabIndex != index || row.path != want[index] {
			t.Fatalf("tree leaf %d = %+v, want %q", index, row, want[index])
		}
		index++
	}
	if !app.tabs[8].outsideChanges || app.tabs[12].attachment == nil || !app.tabs[12].attachment.Removed {
		t.Fatal("sorting lost restored tab metadata")
	}
	app.toggleTreeDir(0)
	for i, path := range want {
		if app.tabs[i].path != path {
			t.Fatal("folding reordered tabs")
		}
	}
}

func newFileTreeTestApp(extraPaths ...string) AppModel {
	app := NewApp("root.go", AppConfig{Project: "test-project", MathRaTeX: "off"})
	app.multiFile = true
	app.tabs = nil
	paths := []string{"a/sub/z.go", "a/y.go", "b/x.go", "root.go"}
	for _, path := range append(paths, extraPaths...) {
		app.tabs = append(app.tabs, FileTab{
			path: path, cursorLine: 1,
			doc:   &document.Document{Path: path, Content: "one", Lines: []string{"one"}},
			state: &fileReview{},
		})
	}
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	app.updateCommentSidebar()
	return app
}

func treeRowPaths(app AppModel) []string {
	paths := make([]string, len(app.fileTree.rows))
	for i, row := range app.fileTree.rows {
		paths[i] = row.path
	}
	return paths
}

func TestFileTreeOrdersRowsAndFollowsActiveTab(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	if app.sidebarView != filesView {
		t.Fatalf("default view = %v, want the file tree", app.sidebarView)
	}
	want := " a a/sub a/sub/z.go a/y.go b b/x.go root.go"
	if got := strings.Join(treeRowPaths(app), " "); got != want {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	for i, depth := range []int{0, 1, 2, 3, 2, 1, 2, 1} {
		if app.fileTree.rows[i].depth != depth {
			t.Fatalf("row %d depth = %d, want %d", i, app.fileTree.rows[i].depth, depth)
		}
	}
	app = pressKey(app, 's')
	if app.focused != commentPane {
		t.Fatalf("s: focus = %v", app.focused)
	}
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != "a/sub/z.go" {
		t.Fatalf("cursor on %q, want the active tab", row.path)
	}

	app.toggleTreeDir(1) // fold a/
	if got := strings.Join(treeRowPaths(app), " "); got != " a b b/x.go root.go" {
		t.Fatalf("folded rows = %q", got)
	}
	app.activeTab = 3 // root.go, as any tab switch elsewhere would do
	app.updateCommentSidebar()
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != "root.go" {
		t.Fatalf("cursor on %q after switching tabs, want root.go", row.path)
	}

	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if app.activeTab != 2 {
		t.Fatalf("shift+tab: active tab = %d", app.activeTab)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if app.activeTab != 0 {
		t.Fatalf("shift+tab x3: active tab = %d", app.activeTab)
	}
	if app.fileTree.collapsed["a"] || app.fileTree.collapsed["a/sub"] {
		t.Fatal("switching to a file inside a folded directory did not unfold it")
	}
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != "a/sub/z.go" {
		t.Fatalf("cursor on %q, want a/sub/z.go", row.path)
	}
}

func TestMetaBracesSwitchFileTabs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		prev, next tea.KeyPressMsg
	}{
		{tea.KeyPressMsg{Code: '{', Mod: tea.ModAlt}, tea.KeyPressMsg{Code: '}', Mod: tea.ModAlt}},
		{tea.KeyPressMsg{Code: '[', ShiftedCode: '{', Mod: tea.ModAlt | tea.ModShift}, tea.KeyPressMsg{Code: ']', ShiftedCode: '}', Mod: tea.ModAlt | tea.ModShift}},
		{tea.KeyPressMsg{Code: '{', Mod: tea.ModAlt | tea.ModShift}, tea.KeyPressMsg{Code: '}', Mod: tea.ModAlt | tea.ModShift}},
	} {
		t.Run(tc.prev.String(), func(t *testing.T) {
			app := newFileTreeTestApp()
			app, _ = updateApp(app, tc.next)
			if app.activeTab != 1 {
				t.Fatalf("next: active tab = %d, want 1", app.activeTab)
			}
			app, _ = updateApp(app, tc.prev)
			if app.activeTab != 0 {
				t.Fatalf("prev: active tab = %d, want 0", app.activeTab)
			}
		})
	}
}

func TestFileTreeCursorSelectsFilesAndKeysFoldDirectories(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	app = pressKey(app, 's')
	app = pressKey(app, 'G')
	if app.activeTab != 3 || app.fileTree.rows[app.fileTree.cursor].path != "root.go" {
		t.Fatalf("G: tab = %d, cursor = %q", app.activeTab, app.fileTree.rows[app.fileTree.cursor].path)
	}
	app = ctrlKey(app, 'p')
	if app.activeTab != 2 {
		t.Fatalf("C-p onto b/x.go: tab = %d", app.activeTab)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}) // to parent b/
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != "b" || app.activeTab != 2 {
		t.Fatalf("h: cursor = %q, tab = %d", row.path, app.activeTab)
	}
	app = pressKey(app, 'h') // fold b/
	if !app.fileTree.collapsed["b"] {
		t.Fatal("h on an open directory did not fold it")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}) // unfold b/
	if app.fileTree.collapsed["b"] {
		t.Fatal("l on a folded directory did not unfold it")
	}
	app = pressKey(app, tea.KeyRight)
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != "b/x.go" {
		t.Fatalf("right on an open directory: cursor = %q, want b/x.go", row.path)
	}
	app = pressKey(app, tea.KeyBackspace)
	if row := app.fileTree.rows[app.fileTree.cursor]; row.path != "b" || app.fileTree.collapsed["b"] {
		t.Fatalf("Backspace from a child left %+v", row)
	}
	root := app.fileTree.cursor
	app = ctrlKey(app, 'h')
	if app.fileTree.cursor >= root || app.fileTree.collapsed["b"] {
		t.Fatal("C-h on an expanded directory did not move to its parent")
	}
	app.setTreeCursor(root)
	app = pressKey(app, tea.KeyEnter) // fold again
	if !app.fileTree.collapsed["b"] {
		t.Fatal("enter on a directory did not toggle it")
	}
	app = pressKey(app, 'G')
	app = pressKey(app, tea.KeyEnter)
	if app.focused != contentPane || app.activeTab != 3 {
		t.Fatalf("enter on a file: focus = %v, tab = %d", app.focused, app.activeTab)
	}
}

func TestFileTreeBulkFoldingKeys(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp("a/side/deep/z.go", "b/deep/z.go")
	app = pressKey(app, 's')
	check := func(cursor, rows string, folded ...string) {
		t.Helper()
		if got := app.fileTree.rows[app.fileTree.cursor].path; got != cursor {
			t.Errorf("cursor = %q, want %q", got, cursor)
		}
		if got := strings.Join(treeRowPaths(app), " "); got != rows {
			t.Errorf("rows = %q, want %q", got, rows)
		}
		want := map[string]bool{attachmentHistoryPath: true}
		for _, path := range folded {
			want[path] = true
		}
		if !maps.Equal(app.fileTree.collapsed, want) {
			t.Errorf("folded = %v, want %v", app.fileTree.collapsed, want)
		}
		if app.activeTab != 0 || app.focused != commentPane {
			t.Errorf("active tab = %d, focus = %v", app.activeTab, app.focused)
		}
	}

	app = pressKey(app, '}')
	check("a/sub/z.go", " a a/side a/sub a/sub/z.go a/y.go b root.go", "a/side", "a/side/deep", "b", "b/deep")
	app = pressKey(app, 'h')
	app = pressKey(app, 'h')
	app = pressKey(app, 'h')
	app = pressKey(app, ']')
	check("a", " a b root.go", "a", "a/side", "a/side/deep", "a/sub", "b", "b/deep")
	app = pressKey(app, '[')
	check("a", " a a/side a/side/deep a/side/deep/z.go a/sub a/sub/z.go a/y.go b root.go", "b", "b/deep")
	app = pressKey(app, 'h')
	app = pressKey(app, 'j')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: '[', ShiftedCode: '{', Mod: tea.ModShift})
	check("b", " a a/side a/side/deep a/side/deep/z.go a/sub a/sub/z.go a/y.go b b/deep b/deep/z.go b/x.go root.go")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: ']', ShiftedCode: '}', Mod: tea.ModShift})
	check("b", " a b b/deep b/deep/z.go b/x.go root.go", "a", "a/side", "a/side/deep", "a/sub")
	app = pressKey(app, 'g')
	app = pressKey(app, ']')
	check("", " a b root.go", "a", "a/side", "a/side/deep", "a/sub", "b", "b/deep")
}

func TestFileTreeLevelKeys(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp("b/side/deep/z.go", "c/hidden/deep/more/z.go")
	app = pressKey(app, 's')
	for _, path := range []string{"a", "c", "c/hidden", "c/hidden/deep", "c/hidden/deep/more"} {
		app.fileTree.collapsed[path] = true
	}
	app.updateCommentSidebar()
	app.setTreeCursor(slices.Index(treeRowPaths(app), "a"))
	check := func(cursor, rows string) {
		t.Helper()
		if got := app.fileTree.rows[app.fileTree.cursor].path; got != cursor {
			t.Errorf("cursor = %q, want %q", got, cursor)
		}
		if got := strings.Join(treeRowPaths(app), " "); got != rows {
			t.Errorf("rows = %q, want %q", got, rows)
		}
	}

	app, _ = updateApp(app, tea.KeyPressMsg{Code: '=', ShiftedCode: '+', Mod: tea.ModShift})
	const expanded = " a a/sub a/sub/z.go a/y.go b b/side b/side/deep b/side/deep/z.go b/x.go c c/hidden root.go"
	check("a/sub", expanded)
	app = pressKey(app, '-')
	check("a", " a a/sub a/sub/z.go a/y.go b c root.go")
	app = pressKey(app, '+')
	check("a/sub", expanded)
	app = pressKey(app, '+')
	const deeper = " a a/sub a/sub/z.go a/y.go b b/side b/side/deep b/side/deep/z.go b/x.go c c/hidden c/hidden/deep root.go"
	check("a/sub/z.go", deeper)
	app = pressKey(app, '+')
	check("a/sub/z.go", " a a/sub a/sub/z.go a/y.go b b/side b/side/deep b/side/deep/z.go b/x.go c c/hidden c/hidden/deep c/hidden/deep/more root.go")
	app = pressKey(app, '-')
	check("a/sub", " a a/sub a/sub/z.go a/y.go b b/side b/x.go c c/hidden root.go")
	if app.fileTree.collapsed["b/side/deep"] || !app.fileTree.collapsed["c/hidden/deep/more"] {
		t.Fatal("folding other branches changed their stored descendant state")
	}
	app = pressKey(app, '{')
	app = pressKey(app, '=')
	check("a/sub", " a a/sub a/sub/z.go a/y.go b b/side b/x.go c c/hidden root.go")
}

func TestFileTreeHighlightAcrossScrolling(t *testing.T) {
	wasDark := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(wasDark) })
	for _, theme := range []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}} {
		t.Run(theme.name, func(t *testing.T) {
			initAdaptiveStyles(theme.dark)
			app := newFileTreeTestApp()
			app.tabs[0].path = "a/sub/" + strings.Repeat("日本語-é-", 8) + "file.go"
			app.tabs[0].changedLines = map[int]bool{1: true}
			app.updateCommentSidebar()
			for _, stage := range []string{"content", "files", "scrolled", "end", "directory"} {
				t.Run(stage, func(t *testing.T) {
					switch stage {
					case "files":
						app = pressKey(app, 's')
					case "scrolled":
						app = pressKey(app, ')')
						if app.fileTree.hscroll == 0 {
							t.Fatal("the focused file row did not scroll")
						}
					case "end":
						app.scrollTreeRow(app.fileTree.cursor, len(app.tab().path))
					case "directory":
						app.setTreeCursor(app.fileTree.cursor - 1)
					}
					lines := strings.Split(app.fileTree.viewport.GetContent(), "\n")
					for i, row := range app.fileTree.rows {
						active := !row.isDir && row.tabIndex == app.activeTab
						if app.focused == commentPane {
							active = i == app.fileTree.cursor
						}
						width := 0
						for _, cells := range uv.NewStyledString(lines[i]).Lines(ansi.GraphemeWidth) {
							for _, cell := range cells {
								width += cell.Width
								if sameColor(cell.Style.Bg, buttonBackground) != active {
									t.Fatalf("row %d cell %q has wrong background: %+v", i, cell.Content, cell.Style)
								}
								if cell.Content == "+" && !sameColor(cell.Style.Fg, tabAddedCount.GetForeground()) {
									t.Fatalf("change count lost its foreground: %+v", cell.Style)
								}
							}
						}
						if active && width != app.fileTree.viewport.Width() {
							t.Fatalf("active row width=%d, want %d", width, app.fileTree.viewport.Width())
						}
					}
				})
			}
		})
	}
}

func TestFileTreeHighlightPaintsPadding(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	app.fileTree.viewport.SetWidth(60)
	app.renderFileTree()
	var row string
	for i, entry := range app.fileTree.rows {
		if !entry.isDir && entry.tabIndex == app.activeTab {
			row = strings.Split(app.fileTree.viewport.GetContent(), "\n")[i]
		}
	}
	if row == "" {
		t.Fatal("active file row missing")
	}
	var output bytes.Buffer
	renderer := uv.NewTerminalRenderer(&output, []string{"TERM=tmux-256color"})
	renderer.SetColorProfile(colorprofile.TrueColor)
	renderer.SetFullscreen(true)
	screen := uv.NewScreenBuffer(62, 1)
	for _, content := range []string{strings.Repeat(" ", 60), row} {
		output.Reset()
		uv.NewStyledString("│"+content+"│").Draw(screen, screen.Bounds())
		renderer.Render(screen.RenderBuffer)
		if err := renderer.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	parser := ansi.NewParser()
	parser.SetHandler(ansi.Handler{HandleCsi: func(cmd ansi.Cmd, _ ansi.Params) {
		if cmd == 'X' || cmd == 'K' {
			t.Errorf("highlight padding uses background erase: %q", output.String())
		}
	}})
	for _, b := range output.Bytes() {
		parser.Advance(b)
	}
}

func TestFileTreeFolderClickFocus(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	left, top, _, _ := app.commentBounds()
	x := left + paneHorizontalPadding
	app.setTreeCursor(7) // root.go, below b/
	app.focused = contentPane
	prefix, _, _ := strings.Cut(ansi.Strip(app.fileTree.lines[5]), "b/")
	name := x + ansi.StringWidth(prefix)
	app = clickMouse(app, name-1, top+5)
	if !app.fileTree.collapsed["b"] || app.focused != contentPane || app.fileTree.cursor != 6 || app.activeTab != 3 {
		t.Fatal("folding b/ from its icon should keep focus and follow root.go")
	}
	app = clickMouse(app, x, top+5)
	if app.fileTree.collapsed["b"] || app.focused != contentPane || app.fileTree.cursor != 7 {
		t.Fatal("expanding b/ from its indent should keep focus and follow root.go")
	}
	app = clickMouse(app, name, top+5)
	if !app.fileTree.collapsed["b"] || app.focused != commentPane || app.fileTree.cursor != 5 {
		t.Fatal("clicking the first letter should fold and focus b/")
	}
}

func TestFileTreeMouse(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	left, top, _, _ := app.commentBounds()

	cursor, tab := app.fileTree.cursor, app.activeTab
	blank := len(app.fileTree.rows)
	if blank >= app.fileTree.viewport.Height() {
		t.Fatal("no empty tree space in fixture")
	}
	app.focused = contentPane
	app = clickMouse(app, left+2, top+blank)
	if app.focused != commentPane || app.outline.focused || app.fileTree.cursor != cursor || app.activeTab != tab {
		t.Fatal("clicking empty tree space should focus Files and keep the selection")
	}

	app = clickMouse(app, left+1, top+5) // b/
	if !app.fileTree.collapsed["b"] || app.focused != commentPane {
		t.Fatalf("clicking a directory: folded = %t, focus = %v", app.fileTree.collapsed["b"], app.focused)
	}
	app = clickMouse(app, left+1, top+6) // root.go, now right below the folded b/
	if app.activeTab != 3 {
		t.Fatalf("clicking a file: tab = %d, want root.go", app.activeTab)
	}

	app = pressKey(app, 't')
	if app.sidebarView != commentsView || app.focused != commentPane {
		t.Fatalf("t: view = %v, focus = %v; want comments focused", app.sidebarView, app.focused)
	}
	app = pressKey(app, 't')
	if app.sidebarView != filesView {
		t.Fatalf("second t: view = %v, want the file tree", app.sidebarView)
	}
}

func TestFileTreeScrollsTruncatedCursorRow(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	long := "b/" + strings.Repeat("directory-name-", 4) + "file.go"
	app.tabs = append(app.tabs, FileTab{path: long, cursorLine: 1,
		doc: &document.Document{Path: long, Content: "one", Lines: []string{"one"}}, state: &fileReview{}})
	app.activeTab = len(app.tabs) - 1
	app.updateCommentSidebar()
	app = pressKey(app, 's')
	row := func() string {
		return ansi.Strip(strings.Split(app.fileTree.viewport.View(), "\n")[app.fileTree.cursor])
	}
	if !strings.HasSuffix(strings.TrimRight(row(), " "), "…") {
		t.Fatalf("long row = %q, want truncated", row())
	}
	app = pressKey(app, ')')
	if app.fileTree.hscroll == 0 || !strings.HasPrefix(row(), "  …") {
		t.Fatalf("): scroll = %d, row = %q", app.fileTree.hscroll, row())
	}
	for i := 0; i < 10 && !strings.HasSuffix(strings.TrimRight(row(), " "), "file.go"); i++ {
		app = pressKey(app, ')')
	}
	if !strings.HasSuffix(strings.TrimRight(row(), " "), "file.go") {
		t.Fatalf("scrolled row = %q, want its end visible", row())
	}
	cursor := app.fileTree.cursor
	offset := app.fileTree.hscroll
	app = pressKey(app, '(')
	if app.fileTree.cursor != cursor || app.fileTree.hscroll >= offset {
		t.Fatalf("( while scrolled moved the cursor to %d (scroll %d)", app.fileTree.cursor, app.fileTree.hscroll)
	}
	for i := 0; i < 10 && app.fileTree.hscroll > 0; i++ {
		app = pressKey(app, '(')
	}
	if app.fileTree.hscroll != 0 {
		t.Fatalf("scroll = %d after scrolling back", app.fileTree.hscroll)
	}
	app = pressKey(app, ')')
	app = pressKey(app, 'h')
	if got := app.fileTree.rows[app.fileTree.cursor].path; got != "b" || app.fileTree.hscroll != 0 {
		t.Fatalf("h on the scrolled row moved to %q with offset %d, want b/ with no offset", got, app.fileTree.hscroll)
	}
}

func TestFileTreePendingGutterWhileScrolling(t *testing.T) {
	app := progressTestApp(t, false)
	app.syncFileTree()
	row := app.fileTree.cursor
	app.fileTree.rows[row].name = strings.Repeat("日本語", 8) + "end.md"
	const pending = "💬☐○☐○"
	for _, tc := range []struct {
		width int
		marks string
	}{{20, pending + "✅"}, {8, pending + "✅"}, {7, pending}, {6, pending}} {
		width := tc.width
		app.fileTree.viewport.SetWidth(width)
		app.renderFileTree()
		for _, delta := range []int{-1000, 5, 1000} {
			app.scrollTreeRow(row, delta)
			line := strings.Split(ansi.Strip(app.fileTree.viewport.GetContent()), "\n")[row]
			if !strings.HasSuffix(line, tc.marks) || ansi.StringWidth(line) != width {
				t.Fatalf("width %d, scroll %d: %q", width, delta, line)
			}
			if width == 20 && delta == 1000 && !strings.Contains(line, "end.md") {
				t.Fatalf("filename end is unreachable: %q", line)
			}
		}
	}
}

func TestFilesSidebarReservesCellAgainstBorder(t *testing.T) {
	app := progressTestApp(t, false)
	app.sidebarView = filesView
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 110, Height: 30})
	app.syncFileTree()
	for i, row := range app.fileTree.rows {
		if !row.isDir {
			app.fileTree.rows[i].name = strings.Repeat("long-name", 8)
		}
	}
	app.renderFileTree()
	lines := strings.Split(ansi.Strip(app.renderSidebarPane()), "\n")
	for i, row := range app.fileTree.rows {
		if row.isDir {
			continue
		}
		suffix := "… │"
		if row.tabIndex == 0 {
			suffix = "… 💬☐○☐○✅│"
		}
		if line := lines[i+1]; !strings.HasSuffix(line, suffix) || ansi.StringWidth(line) != app.commentPanelWidth() {
			t.Errorf("row %q = %q, want suffix %q", row.path, line, suffix)
		}
	}
}

func TestFileTreeHorizontalWheelScrollsRowUnderPointer(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	long := "b/" + strings.Repeat("directory-name-", 4) + "end.go"
	app.tabs = append(app.tabs, FileTab{path: long, doc: &document.Document{Path: long}, state: &fileReview{}})
	app.updateCommentSidebar()

	tree := &app.fileTree
	i := slices.Index(treeRowPaths(app), long)
	if i < 0 || i == tree.cursor {
		t.Fatalf("row = %d, cursor = %d, want an unselected file row", i, tree.cursor)
	}
	tree.viewport.SetHeight(3)
	tree.viewport.SetYOffset(i - 1)
	rowOnScreen := i - tree.viewport.YOffset()
	row := func() string {
		return ansi.Strip(strings.Split(app.fileTree.viewport.View(), "\n")[rowOnScreen])
	}
	initial := row()
	left, top, _, _ := app.commentBounds()
	tab, cursor, focus := app.activeTab, tree.cursor, app.focused
	for i := 0; i < 10 && !strings.HasSuffix(row(), "end.go "); i++ {
		app = wheelMouse(app, left+2, top+rowOnScreen, tea.MouseWheelRight)
	}
	if got := row(); !strings.HasSuffix(got, "end.go ") {
		t.Fatalf("scrolled row = %q, want its end visible", got)
	}
	if app.activeTab != tab || app.fileTree.cursor != cursor || app.focused != focus {
		t.Fatal("horizontal wheel changed the active tab, cursor, or focus")
	}
	for i := 0; i < 10 && row() != initial; i++ {
		app = wheelMouse(app, left+2, top+rowOnScreen, tea.MouseWheelLeft)
	}
	if got := row(); got != initial {
		t.Fatalf("left edge = %q, want %q", got, initial)
	}
}

func TestFileTreeRootAndCascade(t *testing.T) {
	t.Parallel()
	app := newFileTreeTestApp()
	app.tabs = app.tabs[:1]
	app.tabs[0].path = "a/sub/deep/z.go"
	app.fileTree = newFileTree()
	app.updateCommentSidebar()
	if root := app.fileTree.rows[0]; root.name != "test-project" || root.collapsed {
		t.Fatalf("root = %+v", root)
	}
	app.toggleTreeDir(0)
	if len(app.fileTree.rows) != 1 {
		t.Fatalf("folded root leaves %d rows", len(app.fileTree.rows))
	}
	for _, path := range []string{"", "a", "a/sub", "a/sub/deep"} {
		if !app.fileTree.collapsed[path] {
			t.Fatalf("%q was not folded", path)
		}
	}
	app.toggleTreeDir(0)
	if len(app.fileTree.rows) != 5 {
		t.Fatalf("cascade did not reopen the chain: %+v", app.fileTree)
	}
	for _, path := range []string{"", "a", "a/sub", "a/sub/deep"} {
		if app.fileTree.collapsed[path] {
			t.Fatalf("%q was not reopened", path)
		}
	}
	app.toggleTreeDir(0)
	app.fileTree.syncedTab = -1
	app.updateCommentSidebar()
	if len(app.fileTree.rows) != 5 {
		t.Fatal("following the active file did not reopen the root")
	}
}
