package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

func outlineHeadings(rows []outlineSymbol) []outlineHeading {
	if rows == nil {
		return nil
	}
	headings := make([]outlineHeading, len(rows))
	for i, row := range rows {
		headings[i] = row.outlineHeading
	}
	return headings
}

func TestMarkdownOutlineParsing(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		known        map[int]bool
		want         []outlineHeading
	}{
		{"hierarchy", "intro\n# Root\n\n### Skipped **level**\nbody\n## 日本語 [link](https://example.org)\n#### `code` &amp; é\n# Last ###\n", nil, []outlineHeading{{2, 1, "Root"}, {4, 3, "Skipped level"}, {6, 2, "日本語 link"}, {7, 4, "code & é"}, {8, 1, "Last"}}},
		{"blocks", "```md\n# fenced\n```\n\n    ## indented\n\n<div>\n# html\n</div>\n\n\\# escaped\n#no-space\n####### too-many\n\n## Real\n", nil, []outlineHeading{{15, 2, "Real"}}},
		{"setext-and-containers", "Setext\n======\n\n> ## Quoted\n\n- ### Nested\n\n#\n", nil, []outlineHeading{{1, 1, "Setext"}, {4, 2, "Quoted"}, {6, 3, "Nested"}, {8, 1, "(untitled)"}}},
		{"partial", "# Known\n\n# Missing\n\n## Also known\n", map[int]bool{1: true, 2: true, 5: true, 6: true}, []outlineHeading{{1, 1, "Known"}, {5, 2, "Also known"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parsed := parseMarkdownSource(strings.Split(tc.source, "\n"), tc.known)
			if !reflect.DeepEqual(outlineHeadings(parsed.headings), tc.want) {
				t.Fatalf("headings = %#v, want %#v", parsed.headings, tc.want)
			}
		})
	}
}

func outlineTestApp(t *testing.T, source string) AppModel {
	t.Helper()
	app := setupPrivateAppWithDoc(t, source)
	app.tab().path = "outline.md"
	app.sidebarView = filesView
	app.tab().isMarkdown = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	return app
}

func TestMarkdownOutlineSharesHeadingColors(t *testing.T) {
	wasDark := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(wasDark) })
	for _, tc := range []struct {
		name    string
		dark    bool
		symbols icons.Set
	}{
		{"light", false, icons.Plain},
		{"dark", true, icons.Plain},
		{"light with icons", false, icons.Nerd},
		{"dark with icons", true, icons.Nerd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initAdaptiveStyles(tc.dark)
			app := outlineTestApp(t, "Title\n=====\n\n## Section\n### Detail\n#### Settings\n##### Colors\n###### Note\n")
			app.icons = tc.symbols
			if len(app.outline.rows) != 6 {
				t.Fatalf("got %d outline rows, want 6", len(app.outline.rows))
			}
			for i, heading := range app.outline.rows {
				app.outline.active = i
				app.renderOutline()
				row := strings.Split(app.outline.viewport.GetContent(), "\n")[i]
				outline := sourceWordStyle(t, row, heading.label)
				document := sourceWordStyle(t, app.contentViewport.GetContent(), heading.label)
				if !sameColor(outline.Fg, markdownHeadingStyle(heading.level).GetForeground()) || !sameColor(outline.Fg, document.Fg) {
					t.Fatalf("H%d: outline color %v, document color %v", heading.level, outline.Fg, document.Fg)
				}
				if !sameColor(outline.Bg, buttonBackground) {
					t.Fatalf("H%d: active outline row lost its background", heading.level)
				}
			}
		})
	}
}

func TestCodeOutlineSharesDeclarationColors(t *testing.T) {
	wasDark := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(wasDark) })
	for index, tc := range []struct {
		path, source, keyword string
		identifiers           []string
	}{
		{"sample.go", "package sample\nfunc (r *Runner[T]) Serve() {}\n", "func", []string{"Runner", "T", "Serve"}},
		{"sample.rs", "pub fn serve() {}\n", "fn", []string{"serve"}},
		{"sample.zig", "pub fn serve() void {}\n", "fn", []string{"serve"}},
		{"sample.swift", "public func serve() {}\n", "func", []string{"serve"}},
		{"sample.py", "async def serve(): pass\n", "def", []string{"serve"}},
		{"sample.c", "void serve(void) {}\n", "", []string{"serve"}},
		{"sample.ts", "export function serve(): void {}\n", "function", []string{"serve"}},
		{"sample.el", "(defun serve () t)\n", "defun", []string{"serve"}},
		{"sample.lua", "local function serve() end\n", "function", []string{"serve"}},
		{"sample.kt", "fun serve() {}\n", "fun", []string{"serve"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			app := setupAppWithDoc(t, tc.source)
			app.tab().path = tc.path
			app.sidebarView = filesView
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 150, Height: 30})
			for _, dark := range []bool{false, true} {
				initAdaptiveStyles(dark)
				app.tab().resetHighlightCache()
				app.rebuildContent()
				if len(app.outline.rows) != 1 {
					t.Fatalf("got %d rows, want one declaration", len(app.outline.rows))
				}
				source := app.tab().chromaLines[app.outline.rows[0].line-1]
				// A language is checked in both color schemes and with both icon sets.
				// Alternate the icon set by language and scheme to cover every pair.
				symbols := icons.Set(dark == (index%2 == 0))
				app.icons, app.outline.active = symbols, 0
				app.renderOutline()
				row := app.outline.viewport.GetContent()
				check := func(word string) {
					actual, want := sourceWordStyle(t, row, word), sourceWordStyle(t, source, word)
					if !sameColor(actual.Fg, want.Fg) || !sameColor(actual.Bg, buttonBackground) {
						t.Fatalf("dark=%t icons=%t %q: got %+v, want foreground %v and active background", dark, symbols, word, actual, want.Fg)
					}
				}
				if tc.keyword != "" && symbols == icons.Plain {
					check(tc.keyword)
				}
				for _, word := range tc.identifiers {
					check(word)
				}
				if tc.path == "sample.go" {
					check("(")
					if !sameColor(sourceWordStyle(t, row, "*").Fg, sourceWordStyle(t, source, "(").Fg) {
						t.Fatal("pointer marker should use the punctuation color")
					}
				}
			}
		})
	}
}

func TestOutlineFollowsSourceAndJumps(t *testing.T) {
	t.Parallel()
	app := outlineTestApp(t, "intro\n# Root\nbody\n### Child\nbody\n## Sibling\nbody\n# Last\n")
	for _, tc := range []struct{ line, active int }{{1, -1}, {2, 0}, {3, 0}, {5, 1}, {6, 2}, {8, 3}} {
		app.tab().cursorLine = tc.line
		app.rebuildContent()
		if app.outline.active != tc.active {
			t.Fatalf("line %d: active = %d, want %d", tc.line, app.outline.active, tc.active)
		}
	}
	app = pressKey(app, 's')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	app = pressKey(app, 'g')
	app = ctrlKey(app, 'n')
	if app.tab().cursorLine != 4 || app.outline.active != 1 || !app.outline.focused {
		t.Fatal("outline navigation did not jump to the child heading")
	}
	app = pressKey(app, 'h')
	if app.tab().cursorLine != 2 {
		t.Fatal("left did not jump to the parent")
	}
	app = pressKey(app, 'l')
	if app.tab().cursorLine != 4 {
		t.Fatal("right did not jump to the child")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.focused != contentPane {
		t.Fatal("Enter did not return to the source")
	}
	left, top, _, _ := app.commentBounds()
	app = clickMouse(app, left+2, top+app.fileTree.viewport.Height()+1+2)
	if app.tab().cursorLine != 6 || !app.outline.focused || app.focused != commentPane {
		t.Fatal("outline click did not jump to the sibling")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl})
	if app.outline.focused {
		t.Fatal("Ctrl+Up did not return to the file tree")
	}
}

func TestOutlineShortcut(t *testing.T) {
	t.Parallel()
	for _, msg := range []tea.KeyPressMsg{
		{Code: 'G', Mod: tea.ModAlt},
		{Code: 'g', Mod: tea.ModAlt | tea.ModShift},
		{Code: 'G', Mod: tea.ModAlt | tea.ModShift},
	} {
		t.Run(msg.String(), func(t *testing.T) {
			app := outlineTestApp(t, "# Root\nbody\n## Child\n")
			app.sidebarView = commentsView
			app.viewMode = true
			app.tab().cursorLine = 2
			app, _ = updateApp(app, msg)
			if app.viewMode || app.sidebarView != filesView || app.focused != commentPane || !app.outline.focused || app.tab().cursorLine != 2 {
				t.Fatalf("%s did not focus the outline without moving the source cursor", msg.String())
			}
			app = pressKey(app, 'j')
			app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
			if app.focused != contentPane || app.tab().cursorLine != 3 {
				t.Fatal("Enter did not return to the selected source entry")
			}
		})
	}
}

func TestOutlineFoldingAndLevelKeys(t *testing.T) {
	t.Parallel()
	app := outlineTestApp(t, "# First\n### Child\n#### Detail\n## Side\n### Aside\n# Second\n## Another\n### More\n")
	app = pressAltKey(app, 'G')
	app = pressKey(app, 'g')
	check := func(line, active int, want string) {
		t.Helper()
		var labels []string
		for _, row := range app.outline.rows {
			labels = append(labels, row.label)
		}
		if got := strings.Join(labels, "/"); got != want {
			t.Errorf("visible rows = %q, want %q", got, want)
		}
		if app.tab().cursorLine != line || app.outline.active != active || !app.outline.focused {
			t.Errorf("source line = %d, active row = %d, focused = %v", app.tab().cursorLine, app.outline.active, app.outline.focused)
		}
	}

	app = pressKey(app, ']')
	check(1, 0, "First/Second/Another/More")
	app = pressKey(app, '+')
	check(2, 1, "First/Child/Side/Second/Another/More")
	app = pressKey(app, '+')
	check(3, 2, "First/Child/Detail/Side/Aside/Second/Another/More")
	app = pressKey(app, '-')
	check(2, 1, "First/Child/Detail/Side/Second/Another")
	app = pressKey(app, '}')
	check(2, 1, "First/Child/Detail/Side/Second")
	app = pressKey(app, 'h')
	check(2, 1, "First/Child/Side/Second")
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	check(2, 1, "First/Child/Detail/Side/Second")
	app = pressKey(app, 'g')
	app = pressKey(app, '[')
	check(1, 0, "First/Child/Detail/Side/Aside/Second")
	app = pressKey(app, '{')
	check(1, 0, "First/Child/Detail/Side/Aside/Second/Another/More")
	app = pressKey(app, '=')
	check(1, 0, "First/Child/Detail/Side/Aside/Second")
}

func TestOutlineScrollsLongLabel(t *testing.T) {
	t.Parallel()
	app := outlineTestApp(t, "# "+strings.Repeat("Wide heading ", 12)+"tail\n## Child\n")
	app = pressAltKey(app, 'G')
	app = pressKey(app, 'g')
	line := app.tab().cursorLine
	initial := app.outline.viewport.View()
	for range 16 {
		app = pressKey(app, ')')
	}
	if !strings.Contains(ansi.Strip(app.outline.viewport.View()), "tail") || app.tab().cursorLine != line {
		t.Fatalf("scroll failed: offset=%d row=%d line=%d -> %d view=%q", app.outline.hscroll, app.outline.active, line, app.tab().cursorLine, ansi.Strip(app.outline.viewport.View()))
	}
	for range 16 {
		app = pressKey(app, '(')
	}
	if app.outline.viewport.View() != initial {
		t.Fatal("scrolling left did not restore the row")
	}
}

func TestOutlineLeafIndentation(t *testing.T) {
	app := outlineTestApp(t, "# Root\n## Branch\n### Detail\n## Leaf\n")
	for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
		app.icons = symbols
		app.renderOutline()
		rows := strings.Split(ansi.Strip(app.outline.viewport.GetContent()), "\n")
		column := func(row int, label string) int {
			before, _, found := strings.Cut(rows[row], label)
			if !found {
				t.Fatalf("missing %q in %q", label, rows[row])
			}
			return ansi.StringWidth(before)
		}
		branch := column(1, "Branch")
		if column(3, "Leaf") != branch || column(2, "Detail") != branch+treeIndent {
			t.Fatalf("misaligned outline with icons %v: %q", symbols, rows)
		}
	}
}

func TestOutlineMouseFoldAndSourceTracking(t *testing.T) {
	app := outlineTestApp(t, "# First\n## Child\nbody\n# Second\n")
	app.readOnly = true
	app.recalculateLayout()
	app.updateCommentSidebar()
	left, top, _, _ := app.commentBounds()
	// The triangle follows the pane padding and two cells for the cursor.
	app = clickMouse(app, left+paneHorizontalPadding+2, top)
	if got := ansi.Strip(app.outline.viewport.GetContent()); !strings.Contains(got, "▸ First") || strings.Contains(got, "Child") {
		t.Fatalf("clicking the triangle did not fold the branch: %q", got)
	}
	app = pressKey(app, tea.KeyEnter)
	app.tab().cursorLine = 3
	app.rebuildContent()
	if app.outline.active != 0 || len(app.outline.rows) != 2 {
		t.Fatal("source tracking did not highlight the folded ancestor")
	}
	app = clickMouse(app, left+paneHorizontalPadding+2, top)
	if got := ansi.Strip(app.outline.viewport.GetContent()); !strings.Contains(got, "▾ First") || !strings.Contains(got, "Child") {
		t.Fatalf("clicking the triangle did not reopen the branch: %q", got)
	}
	if app.tab().cursorLine != 3 || app.outline.active != 1 {
		t.Fatal("reopening the ancestor moved the source cursor")
	}
}

func TestOutlineRetainsFoldsPerTab(t *testing.T) {
	app := outlineTestApp(t, "# First\n## Child\n")
	app.tabs = append(app.tabs, FileTab{
		path: "other.md", cursorLine: 1, isMarkdown: true,
		doc:   document.FromContent("other.md", []byte("# Second\n## Another\n")),
		state: &fileReview{},
	})
	app = pressAltKey(app, 'G')
	app = pressKey(app, ']')
	app.selectTab(1)
	if len(app.outline.rows) != 2 || app.outline.rows[0].label != "Second" {
		t.Fatal("switching tabs carried a fold over to another document")
	}
	app.selectTab(0)
	if len(app.outline.rows) != 1 || app.outline.rows[0].label != "First" {
		t.Fatal("returning to the original tab lost its fold")
	}
}

func TestOutlineLayoutScrollingAndResize(t *testing.T) {
	t.Parallel()
	var source strings.Builder
	for i := range 40 {
		fmt.Fprintf(&source, "## Heading %02d 日本語 é\nbody\n", i)
	}
	app := outlineTestApp(t, source.String())
	initial := app.outline.viewport.Height()
	left, top, _, bottom := app.commentBounds()
	app = pressMouse(app, left+2, top+app.fileTree.viewport.Height())
	app = moveMouse(app, left+2, top)
	app = releaseMouse(app, left+2, top)
	if app.outline.dragging || app.outline.viewport.Height() <= initial || app.outline.viewport.Height()+1 > app.commentViewport.Height()*2/3 {
		t.Fatal("splitter did not resize within the two-thirds limit")
	}
	if app.fileTree.viewport.Height()+app.outline.viewport.Height()+1 != bottom-top {
		t.Fatal("Files body heights do not add up")
	}
	treeOffset := app.fileTree.viewport.YOffset()
	app, _ = updateApp(app, tea.MouseWheelMsg{X: left + 2, Y: bottom - 1, Button: tea.MouseWheelDown})
	if app.outline.viewport.YOffset() == 0 || app.fileTree.viewport.YOffset() != treeOffset {
		t.Fatal("outline wheel did not scroll independently")
	}
	app.tab().cursorLine = 79
	app.rebuildContent()
	if app.outline.active != 39 || app.outline.viewport.YOffset()+app.outline.viewport.Height() <= 39 {
		t.Fatal("source navigation did not reveal the current heading")
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 60, Height: 16}, {Width: 100, Height: 40}} {
		app, _ = updateApp(app, size)
		if app.outline.viewport.Height()+1 > app.commentViewport.Height()*2/3 {
			t.Fatal("resize exceeded the outline height limit")
		}
		for row, line := range strings.Split(app.renderFilesSidebar(), "\n") {
			width := app.outline.viewport.Width()
			if row < app.fileTree.viewport.Height() {
				width = app.fileTree.viewport.Width()
			}
			if ansi.StringWidth(line) > width {
				t.Fatal("Unicode outline exceeded the pane width")
			}
		}
	}
}

func TestOutlineRefreshAndFallback(t *testing.T) {
	app := outlineTestApp(t, "# Original\nbody\n")
	app.tab().doc = document.FromContent("outline.md", []byte("intro\n## Updated\nbody\n"))
	app.tab().cursorLine = 3
	app.rebuildContent()
	if len(app.outline.rows) != 1 || app.outline.rows[0].label != "Updated" || app.outline.rows[0].line != 2 || app.outline.active != 0 {
		t.Fatal("updated Markdown source did not refresh the outline")
	}
	app.outline.focused = true
	app.tab().path = "outline.go"
	app.tab().isMarkdown = false
	app.rebuildContent()
	if len(app.outline.rows) != 0 || app.outline.viewport.Height() != 0 || app.outline.focused || app.fileTree.viewport.Height() != app.commentViewport.Height() {
		t.Fatal("non-Markdown files did not return the whole sidebar to Files")
	}
	app.tab().path = "outline.md"
	app.tab().isMarkdown = true
	app.tab().resetHighlightCache()
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 50, Height: 10})
	if app.commentViewport.Height() < 6 && app.outline.viewport.Height() != 0 {
		t.Fatal("outline crowded the file tree in a small terminal")
	}
}

func TestOutlineDeletedLineUsesNewSideSection(t *testing.T) {
	app := outlineTestApp(t, "# Root\nbody\n## Child\nbody\n")
	app.tab().deletedAfter = map[int][]gitpkg.DeletedLine{2: {{OldLineNum: 30, Content: "removed"}}}
	app.tab().cursorSide, app.tab().cursorLine = "old", 30
	app.rebuildContent()
	if app.outline.active != 0 {
		t.Fatal("deleted line used its old line number to select a new heading")
	}
}
