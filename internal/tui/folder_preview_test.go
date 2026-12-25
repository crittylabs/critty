package tui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/searchhistory"
)

func TestFolderFooterControlsStayInPlaceWhileLoading(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"first", "second"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# "+name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("Sample\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app, cmd = pressKeyCmd(app, tea.KeyDown)
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.target.dir != filepath.Join(root, "first") || len(app.tabs) != 0 {
		t.Fatal("expected the first directory without file tabs")
	}
	_, before := app.renderReviewScreen()
	for _, id := range []screenButton{buttonSmartCase, buttonLineNumbers, buttonCaret, buttonImages} {
		if !before.has(id) {
			t.Fatalf("missing footer button %d in the first directory", id)
		}
	}
	lines := before.rect(buttonLineNumbers)
	app = clickMouse(app, lines.left, lines.top)
	if app.hideLineNumbers || app.folder.pane.hideLineNumbers {
		t.Fatal("clicking Lines did not show line numbers")
	}
	p := app.folder.pane
	rows := strings.Split(ansi.Strip(p.contentViewport.GetContent()), "\n")
	for _, expected := range []struct{ text, number string }{
		{"End of README.md", ""},
		{"README.md", "1"},
		{"sample.txt", "2"},
	} {
		// Find the last match so the README entry follows the separator.
		var found string
		for _, row := range rows {
			if strings.Contains(row, expected.text) {
				found = row
			}
		}
		if found == "" || strings.TrimSpace(found[:min(len(found), p.sourceGutterWidth())]) != expected.number {
			t.Errorf("row for %q has the wrong gutter, want %q: %q", expected.text, expected.number, found)
		}
	}
	app, cmd = pressKeyCmd(app, tea.KeyDown)
	if app.folder.pane != nil {
		t.Fatal("expected an in-flight folder preview")
	}
	_, loading := app.renderReviewScreen()
	for _, id := range []screenButton{buttonSmartCase, buttonLineNumbers, buttonCaret, buttonImages} {
		if !loading.has(id) || loading.rect(id) != before.rect(id) {
			t.Fatalf("footer button %d moved while loading", id)
		}
	}
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.target.dir != filepath.Join(root, "second") || app.folder.pane.hideLineNumbers {
		t.Fatal("expected the second directory to retain line numbers")
	}
	app = pressKey(app, '#')
	if !app.hideLineNumbers || !app.folder.pane.hideLineNumbers {
		t.Fatal("pressing # did not hide directory line numbers")
	}
	caret := loading.rect(buttonCaret)
	app = clickMouse(app, caret.left, caret.top)
	if !app.folder.pane.caretMode || app.focused != contentPane {
		t.Fatal("clicking Caret did not enter the folder pane in Caret mode")
	}
}

func TestFolderPreviewColorsAfterBackgroundProbe(t *testing.T) {
	previousDark, previousBackground := terminalIsDark, terminalBackground
	t.Cleanup(func() { initAdaptiveStylesWithBackground(previousDark, previousBackground) })
	initAdaptiveStyles(true)
	root := filepath.Join(t.TempDir(), "sample")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Workspace\n\nSearch for `needle`.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.pane == nil || len(app.tabs) != 0 {
		t.Fatal("expected a directory preview without file tabs")
	}
	check := func() {
		t.Helper()
		view := app.folder.pane.contentViewport.GetContent()
		for _, tc := range []struct {
			word string
			want color.Color
		}{
			{"Workspace", headingBandColor(1)},
			{"needle", mdCodeStyle.GetBackground()},
			{"End of README.md", inactiveTabStyle.GetBackground()},
		} {
			if got := sourceWordStyle(t, view, tc.word).Bg; !sameColor(got, tc.want) {
				t.Errorf("%q background = %v, want %v", tc.word, got, tc.want)
			}
		}
		if got := sourceWordStyle(t, view, "needle").Fg; !sameColor(got, mdCodeStyle.GetForeground()) {
			t.Errorf("inline code foreground = %v, want %v", got, mdCodeStyle.GetForeground())
		}
		selected := sourceWordStyle(t, app.fileTree.lines[app.fileTree.cursor], "sample")
		if !sameColor(selected.Bg, buttonBackground) || !sameColor(selected.Fg, disclosureStyle.GetForeground()) {
			t.Errorf("directory cursor colors = %v, %v, want %v, %v", selected.Fg, selected.Bg, disclosureStyle.GetForeground(), buttonBackground)
		}
	}
	check()
	app, _ = updateApp(app, tea.BackgroundColorMsg{Color: color.White})
	check()
	app, _ = updateApp(app, tea.BackgroundColorMsg{Color: color.Black})
	check()
}

func TestFolderNoteMarkdownFilters(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"README.md", "Notes.md"} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "Notes")
			if err := os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			const source = "# Note\n\n```base\nquery\n```\n"
			path := filepath.Join(root, name)
			if err := os.WriteFile(path, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			result := filepath.Join(root, "result.txt")
			if err := os.WriteFile(result, []byte("Expanded\n\nRow two\n\nRow three\n"), 0600); err != nil {
				t.Fatal(err)
			}
			app := NewFileBrowser(root, root, true, AppConfig{MarkdownFilters: config.MarkdownFilters{
				root: {{Lang: "base", Filter: []string{"sh", "-c",
					`test "$1" = "$PWD/$2" && cat result.txt`, "filter", "{file}", name}}},
			}})
			app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
			app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
			app, cmd = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
			app, _ = updateApp(app, browserTestMessage[markdownFiltersLoaded](t, cmd))
			view := ansi.Strip(app.View().Content)
			if !strings.Contains(view, "Expanded") || !strings.Contains(view, "End of "+name) ||
				!strings.Contains(view, "Index of Notes/") || strings.Contains(view, "query") {
				t.Fatalf("expected filtered note above the directory listing:\n%s", view)
			}
			p := app.folder.pane
			lastNote := p.tab().markdownDisplayLineAt(markdownLineOrigin{source: p.tab().markdownBreak})
			if !app.folder.onNote(lastNote) || app.folder.onNote(lastNote+1) {
				t.Fatal("expanded note should preserve the boundary with directory entries")
			}
			projection := p.tab().markdownProjection
			app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt})
			app, _ = updateApp(app, browserTestMessage[markdownFiltersLoaded](t, cmd))
			if p.tab().markdownProjection != projection {
				t.Fatal("reloading identical output replaced the projection")
			}
			if err := os.WriteFile(result, []byte("Refreshed\n"), 0600); err != nil {
				t.Fatal(err)
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'W', Text: "W"})
			app, cmd = updateApp(app, previewRefreshTick{})
			app, _ = updateApp(app, browserTestMessage[markdownFiltersLoaded](t, cmd))
			if view := ansi.Strip(app.View().Content); !strings.Contains(view, "Refreshed") || strings.Contains(view, "Expanded") {
				t.Fatalf("watch should refresh the folder note without a source edit:\n%s", view)
			}
		})
	}
}

func TestFolderPreviewFileLinks(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"wiki-click", "wiki-enter", "markdown-click", "index-wide-cell"} {
		t.Run(mode, func(t *testing.T) {
			vault := t.TempDir()
			root := filepath.Join(vault, "Collection")
			for _, dir := range []string{root, filepath.Join(vault, ".obsidian")} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			const name = "Sample 文書.md"
			path := filepath.Join(root, name)
			for file, body := range map[string]string{
				"Collection.md": "# Contents\n\n```base\nquery\n```\n",
				name:            "# Sample\n",
				"result.txt":    "| Title |\n| --- |\n| [[Collection/" + name + "]] |\n| [Markdown result](Sample%20%E6%96%87%E6%9B%B8.md) |\n",
			} {
				if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			app := NewFileBrowser(root, vault, true, AppConfig{MarkdownFilters: config.MarkdownFilters{
				vault: {{Lang: "base", Filter: []string{"cat", filepath.Join(root, "result.txt")}}},
			}})
			app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 35})
			app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
			app, cmd = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
			app, _ = updateApp(app, browserTestMessage[markdownFiltersLoaded](t, cmd))
			label := "Collection/" + name
			if mode == "markdown-click" {
				label = "Markdown result"
			}
			if mode == "index-wide-cell" {
				label = name
			}
			found := false
			var originLine int
			for y, row := range strings.Split(ansi.Strip(app.View().Content), "\n") {
				if x := strings.Index(row, label); x >= 0 && (mode != "index-wide-cell" || !strings.Contains(row, "Collection/"+name)) {
					column := ansi.StringWidth(row[:x])
					if mode == "index-wide-cell" {
						column += ansi.StringWidth("Sample ") + 1
					}
					p := app.folder.pane
					left, top, _, _ := app.contentBounds()
					target, ok := p.contentMouseTargetAt(column-left, y-top+p.contentViewport.YOffset())
					if !ok {
						t.Fatal("missing content target")
					}
					originLine = p.previewFocusRef(lineRef{line: target.line, side: target.side}).line
					if mode == "wiki-enter" {
						app.focusFolderPreview(contentPane)
						p.tab().cursorLine = target.line
						app, cmd = pressKeyCmd(app, tea.KeyEnter)
					} else {
						app, cmd = clickMouseCmd(app, column, y)
					}
					found = true
					break
				}
			}
			if !found {
				t.Fatal("link missing from preview")
			}
			if strings.HasPrefix(mode, "wiki") {
				app, cmd = updateApp(app, browserTestMessage[wikiLinkResolvedMsg](t, cmd))
			}
			app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
			if app.folder.pane != nil || len(app.tabs) == 0 || app.tab().path != path {
				t.Fatal("expected target file to open")
			}
			app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
			app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
			if app.folder.pane == nil || app.folder.target.dir != root || !app.hasViewHistory(true) || app.folder.pane.tab().cursorLine != originLine {
				t.Fatal("Back did not restore the folder preview")
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
			if app.folder.pane != nil || app.tab().path != path {
				t.Fatal("Forward did not restore the opened file")
			}
		})
	}
}

func TestFolderNoteAnchorHistory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Contents\n\n[Details](#details)\n\n## Details\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app.focusFolderPreview(contentPane)
	app.folder.pane.tab().cursorLine = 3
	app = pressKey(app, tea.KeyEnter)
	if app.folder.pane.tab().cursorLine != 5 {
		t.Fatal("expected the linked heading")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.pane.tab().cursorLine != 3 {
		t.Fatal("Back did not restore the heading link")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.pane.tab().cursorLine != 5 {
		t.Fatal("Forward did not restore the heading jump")
	}
}

func TestFolderHistoryScrollPosition(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for i := range 40 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("item-%02d.md", i)), []byte("# Note\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 20})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app.focusFolderPreview(contentPane)
	p := app.folder.pane
	p.tab().cursorLine = 30
	p.rebuildContent()
	p.scrollToCursor()
	offset := p.contentViewport.YOffset()
	if offset == 0 {
		t.Fatal("expected a scrolled folder")
	}
	app, cmd = pressKeyCmd(app, tea.KeyEnter)
	app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if p := app.folder.pane; p == nil || p.tab().cursorLine != 30 || p.contentViewport.YOffset() != offset {
		t.Fatal("Back did not restore the scrolled directory index")
	}
}

func TestFolderListingPreview(t *testing.T) {
	root := filepath.Join(newGitRepo(t), "Example.md")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "child.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"README.go", "# file.txt", "[a|b](c).md"} {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, 1500), 0600); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Date(2026, 5, 6, 7, 8, 9, 0, time.Local)
	if err := os.Chtimes(filepath.Join(root, "# file.txt"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	p := app.folder.pane
	if p == nil || !p.tab().isMarkdown || !strings.Contains(p.tab().doc.LineAt(p.tab().cursorLine), "./sub/") {
		t.Fatal("expected directories first")
	}
	screen := ansi.Strip(app.View().Content)
	if app.tabLabels()[0].text != "Example.md/" || !strings.Contains(screen, "│ ▪ # file.txt") ||
		!strings.Contains(screen, "│ ▪ [a|b](c).md") || !strings.Contains(screen, "Index of Example.md/") || !strings.Contains(screen, "1.5KB") ||
		!strings.Contains(screen, "2026-05-06T07:08:09") || !strings.HasSuffix(p.tab().doc.Content, "\n") {
		t.Fatalf("expected literal names in a table:\n%s", screen)
	}
	for y, row := range strings.Split(screen, "\n") {
		if x := strings.Index(row, "Name"); x >= 0 {
			app = clickMouse(app, ansi.StringWidth(row[:x]), y)
			app = clickMouse(app, ansi.StringWidth(row[:x]), y)
			break
		}
	}
	screen = ansi.Strip(app.View().Content)
	if strings.Index(screen, "│ ▸ sub/") < strings.Index(screen, "│ ▪ README.go") {
		t.Fatalf("descending name order should put the directory last:\n%s", screen)
	}
	for y, row := range strings.Split(screen, "\n") {
		if x := strings.Index(row, "│ ▸ sub/"); x >= 0 {
			x += len("│ ▸ ")
			app, cmd = clickMouseCmd(app, ansi.StringWidth(row[:x]), y)
			break
		}
	}
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if view := ansi.Strip(app.View().Content); !strings.Contains(view, "child.txt") || !strings.Contains(view, "Index of Example.md/sub/") ||
		app.tabLabels()[0].text != "Example.md/sub/" {
		t.Fatal("expected the folder's project path in both the tab and heading")
	}
	_, layout := app.renderReviewScreen()
	if !layout.has(buttonBack) {
		t.Fatal("folder link should make Back available")
	}
	app, cmd = clickMouseCmd(app, layout.rect(buttonBack).left, layout.rect(buttonBack).top)
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.target.dir != root || !app.hasViewHistory(true) {
		t.Fatal("Back did not restore the parent folder")
	}
	if screen := ansi.Strip(app.View().Content); strings.Index(screen, "│ ▸ sub/") < strings.Index(screen, "│ ▪ README.go") {
		t.Fatal("Back did not restore the table sort")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.target.dir != filepath.Join(root, "sub") {
		t.Fatal("Forward did not restore the child folder")
	}
}

func TestReviewDirectoryLinks(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("b", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("b/unrelated", nil, 0600); err != nil {
		t.Fatal(err)
	}
	app := newFileTreeTestApp()
	app.fileTree.collapsed["b"] = true
	if _, ok := app.followLink("../../b/"); !ok {
		t.Fatal("directory link ignored")
	}
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, app.syncFolderPreview()))
	if p := app.folder.pane; p == nil || !strings.Contains(p.tab().doc.LineAt(p.tab().cursorLine), "./x.go") || strings.Contains(p.tab().doc.Content, "unrelated") {
		t.Fatal("expected only the reviewed file")
	}
	app = pressKey(app, 's')
	app = pressKey(app, tea.KeyEnter)
	if app.folder.pane != nil || app.tab().path != "b/x.go" || app.focused != contentPane {
		t.Fatal("expected the original review tab")
	}
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	if app.folder.pane == nil || app.folder.target.path != "b" {
		t.Fatal("Back did not restore the reviewed directory")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
	if app.folder.pane != nil || app.tab().path != "b/x.go" {
		t.Fatal("Forward did not restore the reviewed file")
	}
}

func TestReviewFolderIndex(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("b", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("b/guide.md", []byte("Outside the tab"), 0600); err != nil {
		t.Fatal(err)
	}
	app := newFileTreeTestApp("b/guide.md")
	app.orderTabsByTree()
	app.fileTree = newFileTree()
	app.syncFileTree()
	app.selectTab(2)
	app.tab().markdownSourceView = true
	left, top, _, _ := app.commentBounds()
	click := tea.MouseClickMsg{Button: tea.MouseLeft, X: left + paneHorizontalPadding + 5, Y: top + 5}
	app, cmd := updateApp(app, click)
	msg := browserTestMessage[folderLoaded](t, cmd)
	app, _ = updateApp(app, msg)
	if app.folder.pane == nil || !app.fileTree.collapsed["b"] || app.folderTabIndex() != 2 || len(app.tabs) != 5 {
		t.Fatal("folded directory preview is out of tree order")
	}
	if !strings.Contains(ansi.Strip(app.View().Content), "Index of ") || app.folder.pane.tab().markdownSourceView {
		t.Fatal("preview reused the review tab")
	}
	if entered := pressKey(app, tea.KeyEnter); entered.focused != contentPane || entered.folder.pane == nil || !entered.fileTree.collapsed["b"] {
		t.Fatal("enter on a previewed directory should focus its index without folding")
	}
	app = pressKey(app, tea.KeyTab)
	if app.folder.pane != nil || app.tab().path != "b/guide.md" || !app.tab().markdownSourceView || app.tab().doc.Content != "one" {
		t.Fatal("switching to the reviewed file did not restore its state")
	}
	app, _ = updateApp(app, msg)
	if app.folder.pane != nil {
		t.Fatal("stale result reopened the preview")
	}
	// Folding by the icon hides the selected file without focusing the folder.
	app = clickMouse(app, left+paneHorizontalPadding+1, top+5)
	if app.folder.pane != nil || !app.fileTree.collapsed["b"] {
		t.Fatal("icon click should only fold the directory")
	}
	app, cmd = updateApp(app, click)
	msg = browserTestMessage[folderLoaded](t, cmd)
	app = pressKey(app, 'j')
	app, _ = updateApp(app, msg)
	if app.folder.pane != nil {
		t.Fatal("a late result replaced the selected file")
	}
}

func TestPinnedFileAndFolderPreview(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "guide.md")
	if err := os.WriteFile(path, []byte("# Title\nBody"), 0600); err != nil {
		t.Fatal(err)
	}
	store := &searchhistory.Store{Path: filepath.Join(t.TempDir(), "history.json"), Project: "directory:" + root}
	app := NewFileBrowser(path, root, false, AppConfig{SearchHistory: store})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app = typeSearch(ctrlKey(app, 's'), "Title")
	app = pressKey(app, tea.KeyEnter)
	app = pressKey(app, 'P')
	app.tab().markdownSourceView = true
	app = pressKey(app, 's')
	app, cmd := pressKeyCmd(app, 'k')
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	items := app.tabBarItems()
	if len(items) != 2 || !app.tabLabels()[0].preview || !app.tab().pinned || len(app.tabs) != 1 {
		t.Fatal("expected a preview before the pinned file")
	}
	app = pressKey(ctrlKey(app, 'x'), tea.KeyLeft)
	app = ctrlKey(ctrlKey(app, 's'), 's')
	if p := app.folder.pane; p == nil || !p.isearch.active || p.isearch.query != "Title" {
		t.Fatal("the folder preview did not recall the file search")
	}
	app = ctrlKey(app, 'g')
	app = typeSearch(ctrlKey(app, 's'), "guide")
	app = pressKey(app, tea.KeyEnter)
	app = clickMouse(app, items[1].left+1, app.headerHeight())
	if app.folder.pane != nil || !app.tab().pinned || !app.tab().markdownSourceView || len(app.tabBarItems()) != 1 {
		t.Fatal("clicking the original tab should remove only the preview")
	}
	app = ctrlKey(ctrlKey(app, 's'), 's')
	if !app.isearch.active || app.isearch.query != "guide" {
		t.Fatal("the file did not recall the folder preview search")
	}
	saved, err := store.Load()
	if err != nil || len(saved) != 2 || saved[1].Query != "guide" {
		t.Fatalf("persistent folder search history = %v, %v", saved, err)
	}
}

func TestFolderISearchContinuesThroughFilesWithoutReturningToIndex(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, content := range map[string]string{
		"a.txt": "needle\n", "needle.txt": "other\n", "z.txt": "needle\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
	app.focusFolderPreview(contentPane)
	origin := app.folder.pane.tab().cursorLine
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "needle"})
	if p := app.folder.pane; p == nil || !p.isearch.found || !p.isearchAllFiles() {
		t.Fatal("multi-file search should find the index entry first")
	}
	repeat := func(key rune, want string) {
		t.Helper()
		app, cmd = updateApp(app, tea.KeyPressMsg{Code: key, Mod: tea.ModCtrl})
		// The Markdown index contains both link text and its destination.
		if p := app.folder.pane; p != nil && p.isearch.folderStart.scan == nil {
			app, cmd = updateApp(app, tea.KeyPressMsg{Code: key, Mod: tea.ModCtrl})
		}
		app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
		if app.folder.pane != nil || app.tab().path != filepath.Join(root, want) || !app.isearch.found {
			t.Fatalf("search did not land in %s", want)
		}
	}
	repeat('s', "a.txt")
	app, cmd = updateApp(app, tea.PasteMsg{Content: ".txt"})
	app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	if !app.isearch.failing || app.folder.pane != nil {
		t.Fatal("editing the query must not make the index a search target again")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	if !app.isearch.found || app.tab().path != filepath.Join(root, "a.txt") {
		t.Fatal("editing should search again from the original directory boundary")
	}
	repeat('s', "z.txt")
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	if !app.isearch.failing {
		t.Fatal("expected failure before wrapping")
	}
	repeat('s', "a.txt")
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	if !app.isearch.failing || app.folder.pane != nil {
		t.Fatal("reverse search should skip the index")
	}
	repeat('r', "z.txt")
	app = ctrlKey(app, 'g')
	if p := app.folder.pane; p == nil || p.tab().cursorLine != origin || p.isearch.active || len(app.tabs) != 0 {
		t.Fatal("cancellation should restore the original index and cursor")
	}
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "needle"})
	repeat('s', "a.txt")
	app = pressKey(app, tea.KeyEnter)
	if len(app.browsing.back) != 1 || app.browsing.back[0].folder == nil {
		t.Fatal("accepting the match should retain the folder in navigation history")
	}
}

func TestReviewFolderISearchContinuesThroughReviewTabs(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("b", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("b/x.go", nil, 0600); err != nil {
		t.Fatal(err)
	}
	app := newFileTreeTestApp()
	app.orderTabsByTree()
	if _, ok := app.followLink("../../b/"); !ok {
		t.Fatal("directory link ignored")
	}
	app, _ = updateApp(app, browserTestMessage[folderLoaded](t, app.syncFolderPreview()))
	app.focusFolderPreview(contentPane)
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "one"})
	if app.folder.pane != nil || !app.isearch.active || !app.isearch.found || app.tab().path != "b/x.go" {
		t.Fatal("search should enter the first reviewed file after the folder")
	}
	app = ctrlKey(app, 's')
	if app.tab().path != "root.go" {
		t.Fatal("search should continue in review order")
	}
	app = ctrlKey(app, 'g')
	if app.folder.pane == nil || app.folder.target.path != "b" || app.activePaneSearch() != nil {
		t.Fatal("cancel should restore the review folder")
	}
}

func TestFolderISearchStartsAtDirectoryBoundary(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("needle"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		key  rune
		want string
	}{{'s', "b"}, {'r', "a"}} {
		app := NewFileBrowser(root, root, true, AppConfig{})
		app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 28})
		app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
		app, _ = updateApp(app, browserTestMessage[folderLoaded](t, cmd))
		app.openBrowserDirectory(filepath.Join(root, "b"))
		app, _ = updateApp(app, browserTestMessage[folderLoaded](t, app.syncFolderPreview()))
		app.focusFolderPreview(contentPane)
		app = ctrlKey(app, tc.key)
		app, cmd = updateApp(app, tea.PasteMsg{Content: "needle"})
		app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
		if app.folder.pane != nil || !app.isearch.found || app.tab().path != filepath.Join(root, tc.want, "file.txt") {
			t.Fatalf("search direction %c did not start at the directory's position in the tree", tc.key)
		}
	}
}
