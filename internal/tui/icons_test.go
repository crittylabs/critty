package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestNerdFontTabFrames(t *testing.T) {
	t.Parallel()
	for _, width := range []int{45, 80, 110} {
		t.Run(fmt.Sprintf("width=%d", width), func(t *testing.T) {
			app := newFileTreeTestApp()
			app.icons = icons.Nerd
			app.width, app.height = width, 36
			app.recalculateLayout()
			app.rebuildContent()
			app.updateCommentSidebar()
			for y, row := range strings.Split(app.View().Content, "\n") {
				if got := ansi.StringWidth(row); got != width {
					t.Fatalf("row %d width = %d, want %d", y, got, width)
				}
			}
			for _, item := range app.tabBarItems() {
				app = clickMouse(app, item.left+item.width-1, app.headerHeight())
				if app.activeTab != item.target {
					t.Fatal("tab's right edge does not select its file")
				}
			}
		})
	}
}

func TestNerdFontTabDimming(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		for _, style := range []lipgloss.Style{activeTabStyle, inactiveTabStyle} {
			app := AppModel{icons: icons.Nerd}
			tab := app.renderTabLabel(style, icons.Nerd.Label(icons.Comment, "Notes"))
			runes, cells := renderedCells(dimRendered(tab, ansi.StringWidth(tab), 1))
			if !sameColor(cells[0].Fg, cells[1].Bg) || !sameColor(cells[len(cells)-1].Fg, cells[1].Bg) {
				t.Fatalf("dark=%t: tab edges do not match the dimmed background", dark)
			}
			for i, r := range runes {
				if r == 'N' && !sameColor(cells[1].Fg, cells[i].Fg) {
					t.Fatalf("dark=%t: icon and label have different dimmed colors", dark)
				}
			}
		}
	}
}

func TestNerdFontLabelSpacing(t *testing.T) {
	app := AppModel{icons: icons.Nerd}
	for _, tc := range []struct {
		name, rendered string
		kind           icons.Kind
	}{
		{"file", app.renderFileTypeIcon(icons.Go, lipgloss.NewStyle()) + "Name", icons.Go},
		{"outline", (outlineSymbol{outlineHeading: outlineHeading{label: "Name"}, kind: icons.Heading}).displayLabel(icons.Nerd, lipgloss.NewStyle(), nil), icons.Heading},
		{"button", renderBarButton(app.icons.Label(icons.Watch, "Name"), ""), icons.Watch},
		{"resolution", renderResolution(false, "Name", true, false, icons.Nerd), icons.Unchecked},
		{"form", app.renderFormBadge(icons.Nerd.Glyph(icons.Unchecked, ""), "Name", lipgloss.Cyan, lipgloss.NewStyle()).content, icons.Unchecked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := ansi.Strip(tc.rendered)
			icon := strings.Index(text, strings.TrimSpace(icons.Nerd.Glyph(tc.kind, "")))
			label := strings.Index(text, "Name")
			if icon < 0 || label <= icon || ansi.StringWidth(text[icon:label]) != 2 {
				t.Fatalf("label does not follow the two-cell icon field: %q", text)
			}
		})
	}
}

func TestNerdFontCopyAndFinishTargets(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "`word`\n")
	app.icons = icons.Nerd
	app.width, app.height = 54, 18
	app.recalculateLayout()
	app.rebuildContent()
	left, top, _, _ := app.contentBounds()
	app = pressMouse(app, left+gutterWidth+1, top)
	app = releaseMouse(app, left+gutterWidth+5, top)
	_, layout := app.renderReviewScreen()
	if !layout.has(buttonCopyText) || layout.rect(buttonCopyText).bottom > app.height || !strings.Contains(app.copyTextButton(), icons.Nerd.Glyph(icons.Copy, "")) {
		t.Fatal("Nerd Font copy button is missing or unreachable")
	}
	app, cmd := clickMouseCmd(app, layout.rect(buttonCopyText).left, layout.rect(buttonCopyText).top)
	if cmd == nil || !reflect.DeepEqual(cmd(), tea.SetClipboard("`word`")()) {
		t.Fatal("clicking the copy icon did not copy original Markdown")
	}
	_, layout = app.renderReviewScreen()
	if !layout.has(buttonFinish) || !strings.Contains(app.submitButton(), icons.Nerd.Glyph(icons.Send, "")) {
		t.Fatal("submit icon missing")
	}
	app = clickMouse(app, layout.rect(buttonFinish).left, layout.rect(buttonFinish).top)
	if app.modal != finishModal {
		t.Fatal("submit icon did not open finish dialog")
	}
	back := finishRegion(t, app, finishBack)
	app = clickMouse(app, back.left, back.top)
	if app.modal != noModal {
		t.Fatal("back icon did not return to review")
	}
}

func TestNerdFontViewHistoryTargets(t *testing.T) {
	app := newViewNavigationApp(t, "# Start\n")
	app.icons = icons.Nerd
	start := app.tab().path
	next := filepath.Join(filepath.Dir(start), "next.md")
	if err := os.WriteFile(next, []byte("# Next\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	followViewTestLink(t, &app, "next.md")
	_, layout := app.renderReviewScreen()
	if !layout.has(buttonBack) || !strings.Contains(app.viewHistoryButton(false), icons.Nerd.Glyph(icons.Back, "")) {
		t.Fatal("back icon missing")
	}
	app = clickMouse(app, layout.rect(buttonBack).left, layout.rect(buttonBack).top)
	if app.tab().path != start {
		t.Fatal("back icon did not restore document")
	}
	_, layout = app.renderReviewScreen()
	if !layout.has(buttonForward) || !strings.Contains(app.viewHistoryButton(true), icons.Nerd.Glyph(icons.Forward, "")) {
		t.Fatal("forward icon missing")
	}
	app = clickMouse(app, layout.rect(buttonForward).left, layout.rect(buttonForward).top)
	if app.tab().path != next {
		t.Fatal("forward icon did not restore document")
	}
	_, layout = app.renderReviewScreen()
	if !layout.has(buttonFinish) || !strings.Contains(app.submitButton(), icons.Nerd.Glyph(icons.Exit, "")) {
		t.Fatal("close icon missing")
	}
	_, cmd := clickMouseCmd(app, layout.rect(buttonFinish).left, layout.rect(buttonFinish).top)
	if !isQuit(cmd) {
		t.Fatal("close icon did not exit read-only viewer")
	}
}

func TestNerdFontHeaderControls(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		for _, width := range []int{45, 80, 120} {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				initAdaptiveStyles(dark)
				app := patchApp(t, whitespacePatch)
				app.icons = icons.Nerd
				app.width, app.patch = width, nil
				app.project, app.branch, app.topic = "sample", "feature/viewer", "Review"
				app.host, app.staged = "tmux", true
				app.reload.watch, app.images.enabled = true, true
				app.recalculateLayout()
				app.rebuildContent()
				app.updateCommentSidebar()
				if width == 120 {
					runes, styles := renderedCells(app.renderReviewBar())
					row := string(runes)
					bar := strings.Join(strings.Fields(row), " ")
					for _, label := range []string{"  sample", " Review   staged ", " Diff:󰯋  Round 1   tmux", ""} {
						if !strings.Contains(bar, label) {
							t.Fatalf("header context missing: %q in %s", label, bar)
						}
					}
					for _, marker := range []string{"sample ", "Review "} {
						end := strings.Index(row, marker) + len(marker)
						i := len([]rune(row[:end])) - 1
						if !sameColor(styles[i].Fg, styles[i-1].Bg) || !sameColor(styles[i].Bg, styles[i+1].Bg) {
							t.Fatalf("wrong transition colors at %q in %q", marker, row)
						}
					}
				}
				_, layout := app.renderReviewScreen()
				for _, control := range []struct {
					icon    string
					button  string
					rect    mouseRect
					visible bool
				}{
					{icons.Nerd.Glyph(icons.Watch, ""), app.watchIndicator(), layout.rect(buttonWatch), layout.has(buttonWatch)},
					{"", app.splitButton(), layout.rect(buttonSplit), layout.has(buttonSplit)},
					{"", app.whitespaceButton(), layout.rect(buttonWhitespace), layout.has(buttonWhitespace)},
					{"", app.lineNumbersButton(), layout.rect(buttonLineNumbers), layout.has(buttonLineNumbers)},
				} {
					if !control.visible || control.rect.left < 0 || control.rect.right > width || control.rect.bottom > app.height {
						t.Fatalf("control %q unreachable: %+v", control.button, control.rect)
					}
					if control.icon != "" && !strings.Contains(control.button, control.icon) {
						t.Fatalf("control %q icon missing", control.button)
					}
				}
				app = clickMouse(app, layout.rect(buttonSplit).left+1, layout.rect(buttonSplit).top)
				if !app.split || app.ignoreWhitespace {
					t.Fatal("second cell of the unified icon did not toggle only the diff layout")
				}
				_, after := app.renderReviewScreen()
				if after.rect(buttonSplit) != layout.rect(buttonSplit) {
					t.Fatal("split state shifted header targets")
				}
				app = clickMouse(app, after.rect(buttonWhitespace).left, after.rect(buttonWhitespace).top)
				if !app.ignoreWhitespace {
					t.Fatal("whitespace button did not toggle filtering")
				}
				app = clickMouse(app, layout.rect(buttonSplit).left+1, layout.rect(buttonSplit).top)
				if app.split || !app.ignoreWhitespace {
					t.Fatal("second cell of the split icon did not preserve whitespace filtering")
				}
				app = clickMouse(app, layout.rect(buttonSplit).left+2, layout.rect(buttonSplit).top)
				if app.split || app.ignoreWhitespace {
					t.Fatal("cell after the icon did not toggle only whitespace filtering")
				}
				app = clickMouse(app, layout.rect(buttonSplit).left, layout.rect(buttonSplit).top)
				if !app.split || app.ignoreWhitespace {
					t.Fatal("first cell did not toggle only the diff layout")
				}
				_, after = app.renderReviewScreen()
				app = clickMouse(app, after.rect(buttonWatch).left, after.rect(buttonWatch).top)
				if app.reload.watch {
					t.Fatal("watch icon did not turn off watching")
				}
				_, after = app.renderReviewScreen()
				if after.has(buttonImages) {
					app = clickMouse(app, after.rect(buttonImages).left, after.rect(buttonImages).top)
				} else {
					if width != 45 {
						t.Fatal("image button missing at a width that fits the footer")
					}
					app = pressKey(app, 'I')
				}
				if !app.images.hidden {
					t.Fatal("image button did not hide previews")
				}
				for _, line := range strings.Split(app.renderReviewBar(), "\n") {
					if ansi.StringWidth(line) > width {
						t.Fatal("header exceeds terminal width")
					}
				}
				app.topic = ""
				if bar := ansi.Strip(app.renderReviewBar()); !strings.Contains(bar, "sample   staged") {
					t.Fatalf("missing divider between project and scope: %q", bar)
				}
				app.staged, app.multiFile = false, false
				if bar := ansi.Strip(app.renderReviewBar()); !strings.Contains(bar, "sample ") {
					t.Fatalf("missing trailing project divider: %q", bar)
				}
			})
		}
	}
}

func TestOutlineSymbolKinds(t *testing.T) {
	for _, tc := range []struct {
		language, source string
		want             []icons.Kind
		names            []string
	}{
		{"go", "package p\ntype Server struct{}\ntype Reader interface{}\ntype Name = string\nfunc New() {}\nfunc (*Server) Run() {}\n", []icons.Kind{icons.Struct, icons.Interface, icons.Class, icons.Function, icons.Method}, []string{"Server", "Reader", "Name", "New", "(*Server) Run"}},
		{"cpp", "namespace example {\nclass Server {\n void run() {}\n};\nvoid finish() {}\n}\n", []icons.Kind{icons.Namespace, icons.Class, icons.Method, icons.Function}, []string{"example", "Server", "run()", "finish()"}},
		{"python", "class Server:\n def run(self):\n  def nested():\n   pass\ndef finish():\n pass\n", []icons.Kind{icons.Class, icons.Method, icons.Function, icons.Function}, []string{"Server", "run", "nested", "finish"}},
		{"typescript", "interface Server {\n run(): void;\n}\nconst start = () => {};\nconst api = {\n stop() {}\n};\n", []icons.Kind{icons.Interface, icons.Method, icons.Function, icons.Class, icons.Method}, []string{"Server", "run()", "start", "api", "stop()"}},
		{"rust", "mod example {\n struct Server;\n impl Server {\n  fn run(&self) {}\n }\n fn finish() {}\n}\n", []icons.Kind{icons.Namespace, icons.Struct, icons.Class, icons.Method, icons.Function}, []string{"example", "Server", "Server", "run", "finish"}},
		{"zig", "const Kind = enum { ready };\nconst Server = struct {\n fn run() void {}\n};\n", []icons.Kind{icons.Enum, icons.Struct, icons.Method}, []string{"Kind", "Server", "run"}},
		{"emacs-lisp", "(use-package example\n :config\n (defun run ()\n  (cl-defun nested () t)))\n(defconst ready t)\n(defvar value nil)\n", []icons.Kind{icons.Namespace, icons.Function, icons.Function, icons.Constant, icons.Variable}, []string{"example", "run", "nested", "ready", "value"}},
	} {
		t.Run(tc.language, func(t *testing.T) {
			rows := parseCodeOutline(tc.language, tc.source, 0)
			if tc.language == "go" {
				rows = parseGoOutline(tc.source, 0)
			}
			var got []icons.Kind
			for i, row := range rows {
				got = append(got, row.kind)
				if i >= len(tc.names) {
					t.Fatalf("unexpected row: %+v", row)
				}
				if label := ansi.Strip(row.displayLabel(icons.Nerd, lipgloss.NewStyle(), nil)); label != icons.Nerd.Label(row.kind, tc.names[i]) {
					t.Fatalf("Nerd Font label = %q, want name %q", label, tc.names[i])
				}
				if row.displayLabel(icons.Plain, lipgloss.NewStyle(), nil) != row.label {
					t.Fatal("plain label changed")
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("kinds = %v, want %v; rows = %+v", got, tc.want, rows)
			}
		})
	}
}

func TestNerdFontOutlineNavigation(t *testing.T) {
	if icons.Nerd.Glyph(icons.Heading, "") != icons.Nerd.Glyph(icons.Markdown, "") {
		t.Fatal("Markdown files and headings use different icons")
	}
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		app := outlineTestApp(t, "# Root\n## Child\n")
		app.icons = icons.Nerd
		app.recalculateLayout()
		app.updateCommentSidebar()
		view := ansi.Strip(app.outline.viewport.GetContent())
		if !hasForeground(app.outline.viewport.GetContent(), mdCodeStyle.GetForeground(), icons.Nerd.Glyph(icons.Heading, "")) {
			t.Fatal("outline icon does not use the inline-code foreground")
		}
		if !strings.Contains(view, icons.Nerd.Label(icons.Heading, "Child")) {
			t.Fatalf("heading icon missing: %s", view)
		}
		left, top, _, _ := app.commentBounds()
		app = clickMouse(app, left+3, top+app.fileTree.viewport.Height()+2)
		if app.tab().cursorLine != 2 {
			t.Fatal("outline icon shifted the mouse target")
		}
		rows := outlineHeadings(app.outline.rows)
		app.icons = icons.Plain
		app.recalculateLayout()
		app.updateCommentSidebar()
		if !reflect.DeepEqual(outlineHeadings(app.outline.rows), rows) || strings.Contains(app.outline.viewport.GetContent(), icons.Nerd.Glyph(icons.Heading, "")) {
			t.Fatal("portable outline changed source metadata or retained icons")
		}
	}
}

func TestNerdFontFileNavigation(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		app := newFileTreeTestApp()
		app.icons = icons.Nerd
		app.recalculateLayout()
		app.tabs[0].unread, app.tabs[0].status = true, "modified"
		app.updateCommentSidebar()
		paths := strings.Join(treeRowPaths(app), "\n")
		view := ansi.Strip(app.fileTree.viewport.GetContent())
		for _, mark := range []string{icons.Nerd.Glyph(icons.FolderOpen, ""), icons.Nerd.Glyph(icons.Go, ""), icons.Nerd.Glyph(icons.Modified, ""), "●"} {
			if !strings.Contains(view, mark) {
				t.Fatalf("dark=%t: missing marker %q in %s", dark, mark, view)
			}
		}
		foreground := lipgloss.Color("#0082A2")
		if dark {
			foreground = lipgloss.Color("#00ADD8")
		}
		if !hasForeground(app.fileTree.viewport.GetContent(), foreground, icons.Nerd.Glyph(icons.Go, "")) {
			t.Fatal("file type icon lost its independent foreground")
		}
		for i, row := range app.fileTree.rows {
			if !row.isDir && row.tabIndex == 0 {
				text := app.treeRowText(i)
				if !hasForeground(text, textPrimary, "z.go") || !hasForeground(text, unreadDotStyle.GetForeground(), "●") {
					t.Fatalf("file icon changed filename or unread colors: %q", text)
				}
			}
		}
		left, top, _, _ := app.commentBounds()
		app = clickMouse(app, left+1, top+5)
		if !app.fileTree.collapsed["b"] || !strings.Contains(ansi.Strip(app.fileTree.viewport.GetContent()), icons.Nerd.Glyph(icons.FolderClosed, "")) {
			t.Fatal("folder icon or mouse fold target did not follow collapse")
		}
		app.toggleTreeDir(5)
		app.tabs[0].unread = true
		app.icons = icons.Plain
		app.recalculateLayout()
		app.updateCommentSidebar()
		if strings.Join(treeRowPaths(app), "\n") != paths {
			t.Fatal("icon selection changed source paths or tree structure")
		}
		plain := ansi.Strip(app.fileTree.viewport.GetContent())
		if !strings.Contains(plain, "▾") || strings.Contains(plain, icons.Nerd.Glyph(icons.Go, "")) || !strings.Contains(plain, "●") {
			t.Fatalf("portable tree or unread marker changed: %s", plain)
		}
	}
}

func TestNerdFontCommentAndSidebarIcons(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "# Section\n\nsource\n")
	app.icons = icons.Nerd
	app.width, app.height = 100, 40
	comment := review.Comment{ID: "thread", StartLine: 3, EndLine: 3, Author: "Reviewer", Body: "**Body**", Replies: []review.Reply{{ID: "reply", Author: app.author, Body: "Reply body"}}}
	app.tab().state.Comments = []review.Comment{comment}
	app.selectComment(0, app.commentTargets(0)[0])
	app.focused, app.sidebarView = commentPane, commentsView
	app.recalculateLayout()
	app.rebuildContent()
	app.updateCommentSidebar()
	view := ansi.Strip(app.commentViewport.GetContent())
	for _, kind := range []icons.Kind{icons.Comment, icons.Edit, icons.Unchecked} {
		if !strings.Contains(view, icons.Nerd.Glyph(kind, "")) {
			t.Fatalf("comment icon missing: %d in %s", kind, view)
		}
	}
	x := app.contentPaneWidth() + 1
	for i, tab := range app.sidebarTabs() {
		got, ok := app.sidebarTabAt(x)
		if !ok || int(got) != i {
			t.Fatalf("sidebar icon shifted mouse target %d", i)
		}
		x += ansi.StringWidth(tab)
	}
	if !strings.Contains(ansi.Strip(app.renderFilesSidebar()), icons.Nerd.Glyph(icons.Outline, "")) {
		t.Fatal("outline title icon missing")
	}
	if app.tab().state.Comments[0].Body != comment.Body || app.tab().state.Comments[0].StartLine != 3 {
		t.Fatal("comment icons changed source or anchors")
	}
	app.tab().state.Comments[0].Resolved = true
	app.updateCommentSidebar()
	if !strings.Contains(ansi.Strip(app.commentViewport.GetContent()), icons.Nerd.Glyph(icons.Checked, "")) {
		t.Fatal("resolved comment icon missing")
	}
}

func TestFileIconKindsAndStatusCounts(t *testing.T) {
	for _, tc := range []struct {
		path   string
		binary bool
		kind   icons.Kind
	}{
		{"src/main.GO", false, icons.Go},
		{"README.md", false, icons.Markdown},
		{"image.png", true, icons.Image},
		{"data.bin", true, icons.Binary},
		{"settings.toml", false, icons.Config},
		{"unknown.extension", false, icons.File},
	} {
		if got := fileIcon(tc.path, tc.binary); got != tc.kind {
			t.Fatalf("%s: icon kind = %d, want %d", tc.path, got, tc.kind)
		}
	}
	for _, tc := range []struct {
		status string
		kind   icons.Kind
	}{
		{"added", icons.Added}, {"untracked", icons.Added}, {"modified", icons.Modified}, {"deleted", icons.Removed}, {"renamed", icons.Renamed},
	} {
		tab := FileTab{status: tc.status, changedLines: map[int]bool{1: true}}
		label := ansi.Strip(tab.changeSummary(false, icons.Nerd))
		if !strings.Contains(label, icons.Nerd.Glyph(tc.kind, "")) || !strings.Contains(label, "+1") {
			t.Fatalf("%s: status or line counts missing: %s", tc.status, label)
		}
	}
}
