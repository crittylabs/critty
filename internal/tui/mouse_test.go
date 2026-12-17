package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/icons"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestMouseClickSelectsFileTab(t *testing.T) {
	t.Parallel()
	app := newCommentNavigationTestApp()
	app.width = 120
	if app = clickMouse(app, 20, app.headerHeight()+app.tabBarHeight()); app.activeTab != 0 {
		t.Fatalf("click below the tab bar selected tab %d", app.activeTab)
	}
	firstWidth := app.tabBarItems()[0].width
	if app = clickMouse(app, firstWidth, app.headerHeight()); app.activeTab != 0 {
		t.Fatalf("click at the last cell of the first tab selected tab %d", app.activeTab)
	}
	if app = clickMouse(app, firstWidth+1, app.headerHeight()); app.activeTab != 1 {
		t.Fatalf("active tab = %d, want 1", app.activeTab)
	}
}

func TestKeyboardResizeSharedBorder(t *testing.T) {
	app := setupPrivateAppWithDoc(t, strings.Repeat("source line\n", 30))
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
	width := app.commentPanelWidth()
	app, _ = updateApp(app, tea.KeyPressMsg{Code: '\\', ShiftedCode: '|', Mod: tea.ModShift})
	if footer := ansi.Strip(app.renderFooter()); !strings.Contains(footer, "hjkl") || !strings.Contains(footer, "C-c/C-g") {
		t.Fatalf("missing resize instructions: %q", footer)
	}
	app = ctrlKey(pressKey(app, 'h'), 'b')
	if !strings.Contains(ansi.Strip(app.View().Content), "┆┆") {
		t.Fatal("missing dashed border between file and sidebar")
	}
	if app.commentPanelWidth() != width+2 || app.contentViewport.Width() != 120-width-4 {
		t.Fatal("h and C-b did not move the border left by two columns")
	}
	app = pressKey(pressKey(app, tea.KeyRight), tea.KeyEnter)
	if strings.Contains(ansi.Strip(app.View().Content), "┆") {
		t.Fatal("dashed border remained after RET")
	}
	if app.resizeStart != nil || app.commentPanelWidth() != width+1 || app.modal != noModal {
		t.Fatal("RET did not keep the new size")
	}
	app.focused = commentPane
	app = pressKey(ctrlKey(app, 'x'), 'w')
	app = ctrlKey(pressKey(app, 'l'), 'f')
	if app.commentPanelWidth() != width-1 || app.focused != commentPane {
		t.Fatal("l and C-f did not move the focused sidebar border right")
	}
	app = ctrlKey(app, 'c')
	if app.resizeStart != nil || app.commentPanelWidth() != width+1 || app.modal != noModal {
		t.Fatal("C-c did not restore the previous manual size")
	}
}

func TestMouseResizesFileAndSidebarAtSharedBorder(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, strings.Repeat("source line\n", 30))
	const columns = 120
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: columns, Height: 30})
	_, top, border, _ := app.contentBounds()
	y := top + 1
	width := app.commentPanelWidth()
	focus := app.focused
	edge := "┆"
	check := func(sidebarWidth int) {
		t.Helper()
		fileWidth := columns - sidebarWidth
		if app.commentPanelWidth() != sidebarWidth || app.contentViewport.Width() != fileWidth-2 ||
			app.commentViewport.Width() != sidebarWidth-2-2*paneHorizontalPadding {
			t.Fatalf("sidebar %d, file viewport %d, sidebar viewport %d; want widths %d and %d including borders",
				app.commentPanelWidth(), app.contentViewport.Width(), app.commentViewport.Width(), fileWidth, sidebarWidth)
		}
		row := strings.Split(ansi.Strip(app.View().Content), "\n")[y]
		if ansi.StringWidth(row) != columns || ansi.Cut(row, fileWidth, fileWidth+1) != edge || app.focused != focus {
			t.Fatalf("frame or focus changed unexpectedly: %q, focus %v", row, app.focused)
		}
	}
	app = pressMouse(app, border, y)
	before := app.View().Content
	app, frame := updateApp(app, tea.MouseMotionMsg{X: border - 1, Y: y, Button: tea.MouseLeft})
	app, duplicateFrame := updateApp(app, tea.MouseMotionMsg{X: border - 12, Y: y, Button: tea.MouseLeft})
	if frame == nil || duplicateFrame != nil || app.View().Content != before {
		t.Fatal("mouse motions should share a single frame without redrawing intermediate widths")
	}
	app, _ = updateApp(app, frame())
	check(width + 12)
	app = dragPaneTo(t, app, 0, y)
	check(columns - minFilePaneWidth)
	app = dragPaneTo(t, app, columns-1, y)
	check(app.sidebarMinimumWidth())
	app, frame = updateApp(app, tea.MouseMotionMsg{X: 0, Y: y, Button: tea.MouseLeft})
	app = releaseMouse(app, border-12, y)
	edge = "│"
	check(width + 12)
	app, _ = updateApp(app, frame())
	check(width + 12)
	app = moveMouse(app, 0, y)
	check(width + 12)

	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 50, Height: 30})
	if got := app.contentPaneWidth(); got != minFilePaneWidth {
		t.Fatalf("file width after terminal resize = %d, want %d", got, minFilePaneWidth)
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 45, Height: 30})
	_, top, border, _ = app.contentBounds()
	compactWidth := app.commentPanelWidth()
	app = pressMouse(app, border, top)
	app = releaseMouse(app, 0, top)
	if got := app.commentPanelWidth(); got != compactWidth {
		t.Fatalf("drag resized sidebar without room for both panes: %d, want %d", got, compactWidth)
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: columns, Height: 30})
	check(width + 12)
}

func dragPaneTo(t *testing.T, app AppModel, x, y int) AppModel {
	t.Helper()
	app, frame := updateApp(app, tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
	if frame == nil {
		t.Fatal("mouse motion did not schedule a pane resize")
	}
	app, _ = updateApp(app, frame())
	return app
}

func TestMouseWheelScrollsCodePane(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, strings.Repeat("line\n", 20))
	app.width = 100
	app.contentViewport.SetWidth(75)
	_, top, right, _ := app.contentBounds()
	if app = wheelMouse(app, right+1, top+1, tea.MouseWheelDown); app.contentViewport.YOffset() != 0 {
		t.Fatal("wheel outside the code pane scrolled it")
	}
	x, y := contentScreenPoint(app, 10, 1)
	app = wheelMouse(app, x, y, tea.MouseWheelDown)
	if got := app.contentViewport.YOffset(); got != app.contentViewport.MouseWheelDelta {
		t.Fatalf("viewport offset = %d, want %d", got, app.contentViewport.MouseWheelDelta)
	}
}

func TestWheelBurstRendersLatestPosition(t *testing.T) {
	t.Parallel()
	var doc strings.Builder
	for i := range 80 {
		fmt.Fprintf(&doc, "Line %d\n", i)
	}
	app := setupPrivateAppWithDoc(t, doc.String())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	x, y := contentScreenPoint(app, 10, 1)
	app = wheelMouse(app, x, y, tea.MouseWheelDown)
	first := app.View().Content
	frame := app.wheelFrame
	app = wheelMouse(app, x, y, tea.MouseWheelDown)
	if app.contentViewport.YOffset() != 2*app.contentViewport.MouseWheelDelta || app.View().Content != first {
		t.Fatal("wheel input should move the viewport between frames")
	}
	app, _ = updateApp(app, wheelFrameMsg{frame})
	if app.View().Content == first || app.View().Content != app.renderView().Content {
		t.Fatal("end of burst did not display the latest position")
	}
	app = wheelMouse(app, x, y, tea.MouseWheelUp)
	app.View()
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 74, Height: 20})
	if app.wheelFrame != nil || app.View().Content != app.renderView().Content {
		t.Fatal("resize retained an obsolete wheel frame")
	}
}

func TestFileWheelAtLimitRetainsFrameUntilInputChanges(t *testing.T) {
	t.Parallel()
	var doc strings.Builder
	for i := range 80 {
		fmt.Fprintf(&doc, "Line %d\n", i)
	}
	app := setupPrivateAppWithDoc(t, doc.String())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	app.contentViewport.GotoBottom()
	bottom := app.contentViewport.YOffset()
	step := app.contentViewport.MouseWheelDelta
	app.contentViewport.SetYOffset(bottom - step - 1)
	x, y := contentScreenPoint(app, 10, app.contentViewport.YOffset()+1)

	app = wheelMouse(app, x, y, tea.MouseWheelDown)
	first := app.View().Content
	frame := app.wheelFrame
	app = wheelMouse(app, x, y, tea.MouseWheelDown)
	app = wheelMouse(app, x, y, tea.MouseWheelDown)
	app, _ = updateApp(app, wheelFrameMsg{frame})
	view := app.View().Content
	if view == first || view != app.renderView().Content {
		t.Fatal("the last movement was lost when wheel input reached the limit")
	}
	app = wheelMouse(app, x, y, tea.MouseWheelDown)
	if app.wheelFrame != frame || app.contentViewport.YOffset() != bottom || app.View().Content != view {
		t.Fatal("unchanged input at the file limit should reuse the last frame across ticks")
	}

	app = wheelMouse(app, x, y, tea.MouseWheelUp)
	if app.contentViewport.YOffset() != bottom-step || app.View().Content == view {
		t.Fatal("reversing direction should scroll and redraw the file")
	}
}

func TestMouseClickFocusesCodeLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		offset, height int
	}{
		{"unscrolled", 0, 10},
		{"scrolled", 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "first\nsecond\nthird\nfourth\n")
			app.width = 100
			app.contentViewport.SetWidth(75)
			app.contentViewport.SetHeight(tc.height)
			app.contentViewport.SetYOffset(tc.offset)
			app.tabs[0].cursorLine = 1
			x, y := contentScreenPoint(app, 10, 1)
			app = clickMouse(app, x, y)
			if app.focused != contentPane || app.tab().cursorLine != 2 || app.tab().cursorOnAnnotation {
				t.Fatalf("focus = %v, line = %d, annotation = %t; want content line 2", app.focused, app.tab().cursorLine, app.tab().cursorOnAnnotation)
			}
		})
	}
}

func TestMouseClickCommentAddUsesHoveredLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		column, row int
		wantModal   modalType
		wantLine    int
		cursor      int
		scroll      bool
	}{
		{name: "first line", column: gutterWidth - 1, row: 0, wantModal: commentModal, wantLine: 1},
		{name: "scrolled after press", column: gutterWidth - 1, row: 1, wantModal: commentModal, wantLine: 2, scroll: true},
		{name: "last line", column: gutterWidth - 1, row: 2, wantModal: commentModal, wantLine: 3},
		{name: "marker", column: 0, row: 1, wantLine: 2},
		{name: "line number", column: gutterWidth - 2, row: 1, wantLine: 2},
		{name: "current line number", column: gutterWidth - 2, row: 1, cursor: 2, wantModal: commentModal, wantLine: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "first\nsecond\nthird\n")
			app.width = 100
			app.contentViewport.SetWidth(75)
			app.tab().cursorLine = tc.cursor
			app.rebuildContent()
			if tc.scroll {
				app.contentViewport.SetHeight(2)
			}
			x, y := contentScreenPoint(app, tc.column, tc.row)
			app = pressMouse(app, x, y)
			if tc.scroll {
				app.contentViewport.SetYOffset(1)
			}
			app = releaseMouse(app, x, y)
			if app.modal != tc.wantModal || app.tab().cursorLine != tc.wantLine || app.tab().selecting {
				t.Fatalf("modal = %v, line = %d, selecting = %t", app.modal, app.tab().cursorLine, app.tab().selecting)
			}
		})
	}
}

func TestMouseHoverCodeGutterShowsCommentMarker(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\nthird\n")
	app.width = 100
	app.contentViewport.SetWidth(75)
	app.tabs[0].changedLines = map[int]bool{2: true}
	app.rebuildContent()

	for _, set := range []icons.Set{icons.Plain, icons.Nerd} {
		app.icons = set
		x, y := contentScreenPoint(app, gutterWidth-2, 1)
		app = hoverMouse(app, x, y)
		runes, styles := renderedCells(strings.Split(app.contentViewport.View(), "\n")[1])
		line := string(runes)
		marker := set.Glyph(icons.AddComment, "⊞")
		if !strings.HasPrefix(line, "+") || ansi.Cut(line, gutterWidth-1, gutterWidth) != marker || !strings.HasSuffix(strings.TrimRight(line, " "), marker+"second") {
			t.Fatalf("rendered line = %q; want a one-cell comment button beside the number", line)
		}
		if !sameColor(styles[gutterWidth-1].Fg, commentFocusedBorderColor) {
			t.Fatal("comment button should use the focused comment border color")
		}
		app = hoverMouse(app, x+2, y)
		line = ansi.Strip(strings.Split(app.contentViewport.View(), "\n")[1])
		if strings.Contains(line, marker) || !strings.HasPrefix(line, "+") {
			t.Fatalf("rendered line = %q; want the diff marker without the hover button", line)
		}
	}
}

func TestMouseClickSelectedLineNumberCommentsOnRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		anchor int
		cursor int
	}{
		{name: "selected downward", anchor: 2, cursor: 4},
		{name: "selected upward", anchor: 4, cursor: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "first\nsecond\nthird\nfourth\nfifth\n")
			app.width = 100
			app.contentViewport.SetWidth(75)
			app.tabs[0].selecting = true
			app.tabs[0].selectAnchor = tt.anchor
			app.tabs[0].cursorLine = tt.cursor
			app.rebuildContent()

			x, y := contentScreenPoint(app, gutterWidth-2, 2)
			app = hoverMouse(app, x, y)
			app = clickMouse(app, x, y)

			start, end := app.selectionRange()
			if app.modal != commentModal || !app.tab().selecting || start != 2 || end != 4 {
				t.Fatalf("modal = %v, selecting = %t, range = %d-%d; want a comment on 2-4",
					app.modal, app.tab().selecting, start, end)
			}
		})
	}
}

func TestMouseClickWrappedRowsUseOriginalLine(t *testing.T) {
	t.Parallel()
	words := func(n int) string { return strings.Repeat("word ", n) }
	for _, tt := range []struct {
		name, content, first, next string
		deleted                    bool
		minRows                    int
	}{
		{name: "plain", content: "wrapped-start " + words(20) + "continuation-tail\nnext unique\n", first: "wrapped-start", next: "next unique", minRows: 2},
		{name: "tab indented three rows", content: "\t\ttab-start " + words(20) + "three-row-tail\nnext unique\n", first: "tab-start", next: "next unique", minRows: 3},
		{name: "markdown table", content: "| very-long-header-cell " + words(12) + "| value |\n| --- | --- |\n| body | value |\n", first: "very", next: "────", minRows: 2},
		{name: "deleted before line", content: "current unique\nnext unique\n", first: "deleted-start", next: "current unique", deleted: true, minRows: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, tt.content)
			app.multiFile = true
			app.width, app.height = 60, 24
			if tt.deleted {
				app.tabs[0].isMarkdown = false
				app.tabs[0].chromaLines = []string{"current unique", "next unique"}
				app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{
					0: {{OldLineNum: 1, Content: "deleted-start " + words(20)}},
				}
			}
			app.recalculateLayout()
			app.rebuildContent()
			left, _, _, _ := app.contentBounds()
			firstY := renderedLineY(t, app, tt.first)
			nextY := renderedLineY(t, app, tt.next)
			if tt.name == "markdown table" {
				_, top, _, _ := app.contentBounds()
				nextY = top + app.contentLayout.lineRanges[2].start
			}
			if rows := nextY - firstY; rows < tt.minRows {
				t.Fatalf("rendered rows = %d, want at least %d", rows, tt.minRows)
			}
			if tt.name == "plain" {
				if clicked := clickMouse(app, left, nextY); clicked.tab().cursorLine != 2 {
					t.Fatalf("next row %d selected source line %d, want 2", nextY, clicked.tab().cursorLine)
				}
			}
			for y := firstY; y < nextY; y++ {
				for _, x := range []int{left, left + gutterWidth} {
					if clicked := clickMouse(app, x, y); clicked.tab().cursorLine != 1 {
						t.Fatalf("screen %d,%d selected line %d, want source line 1", x, y, clicked.tab().cursorLine)
					}
				}
			}
		})
	}
}

func TestMouseDragRenderedCodeLinesUsesDisplayedPositions(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first unique\nsecond unique\nthird unique\nfourth unique\n")
	app.multiFile = true
	app.width = 60
	app.height = 22
	app.recalculateLayout()
	app.rebuildContent()
	left, _, _, _ := app.contentBounds()
	startY := renderedLineY(t, app, "second unique")
	endY := renderedLineY(t, app, "third unique")

	app = pressMouse(app, left, startY)
	app = moveMouse(app, left, endY)
	app = releaseMouse(app, left, endY)

	start, end := app.selectionRange()
	if start != 2 || end != 3 {
		t.Fatalf("selection = %d-%d, want displayed lines 2-3", start, end)
	}
}

func TestMouseDragCodeGutterSelectsLinesForComment(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\nthird\nfourth\nfifth\n")
	app.width = 100
	app.filePath = strings.Repeat("x", 76)
	app.contentViewport.SetWidth(75)

	startX, startY := contentScreenPoint(app, gutterWidth-2, 1)
	endX, endY := contentScreenPoint(app, gutterWidth-2, 3)
	app = pressMouse(app, startX, startY)
	app = moveMouse(app, endX, endY)
	if !app.lineDrag.started || !app.tab().selecting || app.tab().selectAnchor != 2 || app.tab().cursorLine != 4 {
		t.Fatalf("drag = %t, selecting = %t, range = %d-%d; want 2-4",
			app.lineDrag.started, app.tab().selecting, app.tab().selectAnchor, app.tab().cursorLine)
	}

	app = releaseMouse(app, endX, endY)
	if app.lineDrag.ref.line != 0 || app.modal != noModal || !app.tab().selecting {
		t.Fatalf("drag = %+v, modal = %v, selecting = %t; want selection without a dialog",
			app.lineDrag, app.modal, app.tab().selecting)
	}

	x, outside := contentScreenPoint(app, gutterWidth-1, 0)
	app = hoverMouse(app, x, outside)
	if app.hoveredCommentAdd != nil {
		t.Fatal("hover outside the range revealed an add-comment button")
	}
	x, middle := contentScreenPoint(app, gutterWidth-1, 2)
	app = hoverMouse(app, x, middle)
	row := strings.Split(app.contentViewport.GetContent(), "\n")[2]
	if !strings.Contains(ansi.Strip(row), "⊞") {
		t.Fatalf("selected row did not show its add-comment button: %q", row)
	}
	app = clickMouse(app, x, middle)
	start, end := app.selectionRange()
	if app.modal != commentModal || start != 2 || end != 4 {
		t.Fatalf("modal = %v, selection = %d-%d; want 2-4 comment", app.modal, start, end)
	}
}

func TestMouseDragCodeGutterScrollsAtBottomEdge(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, strings.Repeat("line\n", 10))
	app.width = 100
	app.contentViewport.SetWidth(75)
	app.contentViewport.SetHeight(3)
	app.contentViewport.SetYOffset(1)

	x, y := contentScreenPoint(app, 0, 1)
	_, _, _, bottom := app.contentBounds()
	app = pressMouse(app, x, y)
	app = moveMouse(app, x, bottom-1)

	if got := app.contentViewport.YOffset(); got != 2 {
		t.Fatalf("viewport offset = %d, want 2", got)
	}
}

func TestMouseClickDeletedLineFocusesDeletedLine(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\nthird\n")
	app.width = 100
	app.contentViewport.SetWidth(75)
	app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{
		1: {{OldLineNum: 2, Content: "deleted"}},
	}
	app.tabs[0].cursorLine = 1
	app.rebuildContent()

	x, y := contentScreenPoint(app, 10, 1)
	app = clickMouse(app, x, y)

	if app.tab().cursorLine != 2 || app.tab().cursorSide != "old" || app.tab().cursorOnAnnotation {
		t.Fatalf("line = %d/%s, annotation = %t; want deleted line 2",
			app.tab().cursorLine, app.tab().cursorSide, app.tab().cursorOnAnnotation)
	}
}

func TestMouseDragSelectsDeletedLineRange(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nfourth\n")
	app.width = 100
	app.height = 20
	app.recalculateLayout()
	app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{
		1: {
			{OldLineNum: 2, Content: "second"},
			{OldLineNum: 3, Content: "third"},
		},
	}
	app.tabs[0].cursorLine = 1
	app.rebuildContent()
	left, top, _, _ := app.contentBounds()
	startY := top + app.contentLayout.oldRanges[2].start
	endY := top + app.contentLayout.oldRanges[3].start

	app = pressMouse(app, left, startY)
	app = moveMouse(app, left, endY)
	app = releaseMouse(app, left, endY)

	start, end := app.selectionRange()
	if app.modal != noModal || app.selectionSide() != "old" || start != 2 || end != 3 {
		t.Fatalf("modal = %v, selection = %s:%d-%d; want old:2-3 selection",
			app.modal, app.selectionSide(), start, end)
	}
}

func TestMouseClickOpensFocusedInlineComment(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\n")
	app.width = 100
	app.contentViewport.SetWidth(75)
	app.tabs[0].state.Comments = []review.Comment{{
		ID: "c_inline", StartLine: 1, EndLine: 1, Body: "comment",
	}}
	app.updateCommentSidebar()
	app.rebuildContent()

	target := app.contentLayout.lineRanges[1]
	x, y := contentScreenPoint(app, 10, target.start+1)
	app = clickMouse(app, x, y)
	if app.modal != noModal || app.focused != contentPane || !app.tab().cursorOnAnnotation || app.tab().cursorAnnoIdx != 0 {
		t.Fatalf("first click: modal = %v, focus = %v, annotation = %t; want focus only",
			app.modal, app.focused, app.tab().cursorOnAnnotation)
	}
	app = clickMouse(app, x, y)

	if app.modal != replyModal || app.editingID != "c_inline" {
		t.Fatalf("second click opened modal %v for %q, want reply modal for c_inline", app.modal, app.editingID)
	}
}

func TestMouseClickTogglesCommentResolution(t *testing.T) {
	t.Parallel()
	for _, location := range []string{"inline", "sidebar", "file"} {
		for _, width := range []int{60, 120} {
			for _, multiFile := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/width=%d/multiFile=%t", location, width, multiFile), func(t *testing.T) {
					app := setupPrivateAppWithDoc(t, strings.Repeat("source line\n", 30))
					app.width, app.height, app.multiFile = width, 30, multiFile
					comment := review.Comment{
						ID: "thread", StartLine: 1, EndLine: 1, Body: "original",
						Author: "日本語の長い名前", Replies: []review.Reply{{Body: "reply", Author: "AI"}},
					}
					if location == "file" {
						comment.Scope, comment.StartLine, comment.EndLine = "file", 0, 0
					}
					app.tab().state.Comments = []review.Comment{comment}
					app.recalculateLayout()
					app.updateCommentSidebar()
					app.rebuildContent()
					resolvedLabel := "✅ Resolved"
					if location == "inline" {
						resolvedLabel = "✅ Resolve"
					}
					for _, label := range []string{"☐ Resolve", resolvedLabel} {
						left, top, right, bottom := app.contentBounds()
						if location == "inline" {
							app.contentViewport.SetYOffset(max(0, app.contentLayout.actions[0].resolve.top-1))
						} else {
							left, top, right, bottom = app.commentBounds()
							app.commentViewport.SetYOffset(max(0, app.sidebarActions[0].resolve.top-1))
						}
						clicked := false
						for y, line := range strings.Split(ansi.Strip(app.View().Content), "\n") {
							if y < top || y >= bottom {
								continue
							}
							pane := ansi.Cut(line, left, right)
							if index := strings.Index(pane, label); index >= 0 {
								app = clickMouse(app, left+lipgloss.Width(pane[:index])+2, y)
								clicked = true
								break
							}
						}
						if !clicked {
							t.Fatalf("button %q not visible:\n%s", label, ansi.Strip(app.View().Content))
						}
						wantResolved := label == "☐ Resolve"
						for _, comments := range [][]review.Comment{app.tab().state.Comments, app.session.FileComments(app.tab().path)} {
							if len(comments) != 1 || comments[0].Resolved != wantResolved {
								t.Fatalf("comments = %+v, want resolved=%t", comments, wantResolved)
							}
						}
						if wantResolved {
							if app.checkboxFollowup == nil || !strings.Contains(ansi.Strip(app.View().Content), resolvedLabel) {
								t.Fatal("mouse resolution did not keep the checked header visible before folding")
							}
							app = finishCheckboxFeedback(app)
						}
						if app.modal != noModal {
							t.Fatalf("resolve click opened modal %v", app.modal)
						}
						// Resolving folds the thread by releasing focus; reopening
						// keeps it focused so the history is visible.
						view := ansi.Strip(app.commentViewport.View())
						onThread := app.focused == commentPane && app.tab().sidebarCursor == 0
						if location == "inline" {
							view = ansi.Strip(app.contentViewport.View())
							onThread = app.focused == contentPane && app.tab().cursorOnAnnotation
						}
						if onThread == wantResolved {
							t.Fatalf("after %q: focused=%v onAnnotation=%t, want on thread=%t", label, app.focused, app.tab().cursorOnAnnotation, !wantResolved)
						}
						if strings.Contains(view, "original") == wantResolved {
							t.Fatalf("after %q: history visible=%t, want %t:\n%s", label, !wantResolved, !wantResolved, view)
						}
					}
				})
			}
		}
	}
}

func TestResolveButtonPositionSurvivesCollapse(t *testing.T) {
	t.Parallel()
	for _, width := range []int{20, 24, 32, 40} {
		for _, replies := range []int{0, 2} {
			t.Run(fmt.Sprintf("width=%d/replies=%d", width, replies), func(t *testing.T) {
				app := setupPrivateAppWithDoc(t, "source\n")
				comment := review.Comment{ID: "thread", StartLine: 1, EndLine: 1, Body: "body", Author: "Long reviewer name"}
				for range replies {
					comment.Replies = append(comment.Replies, review.Reply{Body: "reply"})
				}
				var inline, sidebar mouseRect
				for _, resolved := range []bool{false, true} {
					comment.Resolved = resolved
					comment.Scope = "line"
					app.tab().state.Comments = []review.Comment{comment}
					box, buttons := app.renderAnnotationBox(newAnnotation(comment), width, false)
					button := buttons.resolve
					if resolved {
						if button != inline || strings.Contains(ansi.Strip(box), comment.Author) {
							t.Fatalf("collapsed inline button = %+v, want %+v; box=%q", button, inline, ansi.Strip(box))
						}
					} else {
						inline = button
					}
					comment.Scope = "file"
					app.tab().state.Comments = []review.Comment{comment}
					app.commentViewport.SetWidth(width)
					app.commentViewport.SetHeight(20)
					app.updateCommentSidebar()
					button = app.sidebarActions[0].resolve
					if resolved {
						if button != sidebar || strings.Contains(ansi.Strip(app.commentViewport.View()), comment.Author) {
							t.Fatalf("collapsed sidebar button = %+v, want %+v", button, sidebar)
						}
					} else {
						sidebar = button
					}
				}
			})
		}
	}
}

func TestCommentHeaderActionsAlignRight(t *testing.T) {
	t.Parallel()
	const label = "comment L1 · 2 replies" // 22 columns
	for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
		for _, tc := range []struct {
			width     int
			deletable bool
			rows      int
			arrows    bool
		}{
			{width: 80, deletable: false, rows: 1, arrows: true},
			{width: 80, deletable: true, rows: 1, arrows: true},
			{width: 40, deletable: false, rows: 1, arrows: false}, // arrows go before wrapping
			{width: 40, deletable: true, rows: 1, arrows: false},
			{width: 24, deletable: false, rows: 2, arrows: true}, // a new row has room again
			{width: 24, deletable: true, rows: 2, arrows: true},
			{width: 16, deletable: false, rows: 3, arrows: false}, // the label itself wraps
			{width: 16, deletable: true, rows: 3, arrows: false},
		} {
			t.Run(fmt.Sprintf("nerd=%t/width=%d/deletable=%t", symbols, tc.width, tc.deletable), func(t *testing.T) {
				var open, resolved commentHeaderRegion
				for _, state := range []bool{false, true} {
					header, region := renderCommentHeader(label, state, tc.deletable, false, tc.width, symbols)
					rows := strings.Split(ansi.Strip(header), "\n")
					if len(rows) != tc.rows || region.resolve.top != tc.rows-1 {
						t.Fatalf("header rows = %q, actions at row %d, want %d rows", rows, region.resolve.top, tc.rows)
					}
					row := rows[region.resolve.top]
					if lipgloss.Width(row) != tc.width {
						t.Fatalf("action row %q is %d wide, want %d", row, lipgloss.Width(row), tc.width)
					}
					last := region.resolve.right
					if tc.arrows {
						if got := ansi.Cut(row, region.up.left, region.up.right); got != "↑ " {
							t.Fatalf("up region contains %q, want ↑", got)
						}
						if got := ansi.Cut(row, region.down.left, region.down.right); got != " ↓" {
							t.Fatalf("down region contains %q, want ↓", got)
						}
						last = region.down.right
					} else if region.up.left != region.up.right || region.down.left != region.down.right || strings.ContainsAny(row, "↑↓") {
						t.Fatalf("arrows should be omitted: row %q, region %+v", row, region)
					}
					end := last + 1 + lipgloss.Width(symbols.Trash())
					slot := ansi.Cut(row, last+1, end)
					if tc.deletable {
						if got := ansi.Cut(row, region.delete.left, region.delete.right); got != symbols.Trash() || region.delete.left != last+1 {
							t.Fatalf("delete region %+v contains %q, want trash glyph after %d", region.delete, got, last)
						}
					} else if region.delete.left != region.delete.right || strings.TrimSpace(slot) != "" {
						t.Fatalf("undeletable header should keep a blank delete slot: region %+v, slot %q", region.delete, slot)
					}
					if end != tc.width {
						t.Fatalf("actions end at %d, want right edge %d", end, tc.width)
					}
					if state {
						resolved = region
					} else {
						open = region
					}
				}
				if open.resolve != resolved.resolve || open.up != resolved.up || open.down != resolved.down || open.delete != resolved.delete {
					t.Fatalf("regions differ by resolution:\nopen     = %+v\nresolved = %+v", open, resolved)
				}
			})
		}
	}
}

func TestMouseClickHeaderArrowsMoveBetweenComments(t *testing.T) {
	t.Parallel()
	for _, location := range []string{"inline", "sidebar"} {
		t.Run(location, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, strings.Repeat("source\n", 30))
			app.width, app.height = 120, 40 // wide enough for the sidebar to show the arrows
			app.tab().state.Comments = []review.Comment{
				{ID: "first", StartLine: 1, EndLine: 1, Body: "one", Author: "AI"},
				{ID: "second", StartLine: 3, EndLine: 3, Body: "two", Author: "AI"},
			}
			app.recalculateLayout()
			app.updateCommentSidebar()
			app.rebuildContent()

			click := func(index int, rect func(commentHeaderRegion) mouseRect) {
				t.Helper()
				regions := app.contentLayout.actions
				left, top, _, _ := app.contentBounds()
				if location == "sidebar" {
					regions = app.sidebarActions
					left, top, _, _ = app.commentBounds()
					left += paneHorizontalPadding
				}
				r := rect(regions[index])
				if r.left == r.right {
					t.Fatalf("%s header %d has no such button: %+v", location, index, regions[index])
				}
				app = clickMouse(app, left+r.left, top+r.top)
			}
			current := func() string {
				t.Helper()
				tab := app.tab()
				if !tab.cursorOnAnnotation || app.focused != contentPane {
					t.Fatalf("cursor not on an annotation in the content pane: focused=%v onAnnotation=%t", app.focused, tab.cursorOnAnnotation)
				}
				return app.annotationsAfterLine(tab.cursorLine, tab.cursorSide)[tab.cursorAnnoIdx].id
			}

			click(0, func(r commentHeaderRegion) mouseRect { return r.down })
			if got := current(); got != "second" {
				t.Fatalf("after ↓ on first: cursor on %q, want second", got)
			}
			click(1, func(r commentHeaderRegion) mouseRect { return r.up })
			if got := current(); got != "first" {
				t.Fatalf("after ↑ on second: cursor on %q, want first", got)
			}
			click(0, func(r commentHeaderRegion) mouseRect { return r.up })
			if got := current(); got != "second" {
				t.Fatalf("↑ on the first comment should wrap like [, got %q", got)
			}
			if app.modal != noModal {
				t.Fatalf("arrow click opened modal %v", app.modal)
			}
			click(1, func(r commentHeaderRegion) mouseRect { return r.down })
			if app.modal != finishModal {
				t.Fatalf("↓ on the last comment opened modal %v, want the finish dialog", app.modal)
			}
			if got := app.selectedCommentID(); got != "second" {
				t.Fatalf("↓ on the last comment moved to %q", got)
			}
		})
	}
}

func TestMouseClickHeaderDelete(t *testing.T) {
	t.Parallel()
	for _, location := range []string{"inline", "sidebar", "file"} {
		for _, width := range []int{60, 120} {
			for _, resolved := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/width=%d/resolved=%t", location, width, resolved), func(t *testing.T) {
					app := setupPrivateAppWithDoc(t, strings.Repeat("source\n", 30))
					app.width, app.height = width, 30
					comment := review.Comment{ID: "delete", StartLine: 1, EndLine: 1, Body: "delete me",
						Author: app.author, ReviewRound: app.reviewRound(), Resolved: resolved}
					if location == "file" {
						comment.Scope, comment.StartLine, comment.EndLine = "file", 0, 0
					}
					app.tab().state.Comments = []review.Comment{comment}
					app.recalculateLayout()
					app.updateCommentSidebar()
					app.rebuildContent()
					for _, confirm := range []bool{false, true} {
						region := app.contentLayout.actions
						left, top, _, _ := app.contentBounds()
						right := app.contentViewport.Width() - 2
						if location != "inline" {
							region = app.sidebarActions
							left, top, _, _ = app.commentBounds()
							left += paneHorizontalPadding
							right = app.commentViewport.Width()
						}
						button := region[0].delete
						if button.right != right || button.left <= region[0].resolve.right {
							t.Fatalf("delete button = %+v, want right edge %d after resolve", button, right)
						}
						button.left, button.right = button.left+left, button.right+left
						button.top, button.bottom = button.top+top, button.bottom+top
						rows := strings.Split(ansi.Strip(app.View().Content), "\n")
						want := app.icons.Trash()
						if location == "inline" {
							want = app.icons.Edge(icons.PillLeft) + want + app.icons.Edge(icons.PillRight)
						}
						if got := ansi.Cut(rows[button.top], button.left, button.right); got != want {
							t.Fatalf("delete region contains %q, want %q", got, want)
						}
						app = clickMouse(app, button.left, button.top)
						if app.modal != deleteConfirmModal || app.editingID != comment.ID || len(app.tab().state.Comments) != 1 {
							t.Fatal("delete click should ask for confirmation without deleting")
						}
						if confirm {
							app = pressKey(app, 'y')
							if len(app.tab().state.Comments) != 0 || len(app.session.FileComments(app.tab().path)) != 0 {
								t.Fatal("confirmed deletion should be persisted")
							}
						} else {
							app = pressKey(app, tea.KeyEscape)
							if app.modal != noModal || len(app.tab().state.Comments) != 1 {
								t.Fatal("cancel should keep the comment")
							}
						}
					}
				})
			}
		}
	}
}

func TestMouseClickPendingCommentDelete(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sidebar bool
		replyID string
	}{
		{name: "opening comment"},
		{name: "inline reply", replyID: "draft"},
		{name: "sidebar reply", sidebar: true, replyID: "draft"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			app.width, app.height = 160, 35
			comment := review.Comment{ID: "thread", StartLine: 1, EndLine: 1, Body: "Comment",
				Author: app.author, ReviewRound: app.reviewRound()}
			if tc.replyID != "" {
				comment.ReviewRound--
				comment.Replies = []review.Reply{{ID: tc.replyID, Body: "Draft reply", Author: app.author, ReviewRound: app.reviewRound()}}
			}
			app.tab().state.Comments = []review.Comment{comment}
			if tc.sidebar {
				app.focused, app.sidebarView = commentPane, commentsView
			}
			app.recalculateLayout()
			app.rebuildContent()
			app.updateCommentSidebar()

			left, top, _, _ := app.contentBounds()
			top -= app.contentViewport.YOffset()
			regions := app.contentLayout.actions
			if tc.sidebar {
				left, top, _, _ = app.commentBounds()
				left += paneHorizontalPadding
				top -= app.commentViewport.YOffset()
				regions = app.sidebarActions
			}
			if len(regions) != 1 || len(regions[0].threadActions) != 1 {
				t.Fatalf("expected one pending delete button, got %+v", regions)
			}
			deleteButton := regions[0].threadActions[0]
			rect := deleteButton.rect
			rows := strings.Split(ansi.Strip(app.View().Content), "\n")
			row := rows[top+rect.top]
			if got := ansi.Cut(row, left+rect.left, left+rect.right); !strings.Contains(got, app.icons.Trash()) || !strings.Contains(row, "● Pending") ||
				!strings.HasPrefix(ansi.Cut(row, left+rect.right, lipgloss.Width(row)), "╌╮") {
				t.Fatalf("delete button does not follow the pending badge: %q", row)
			}
			app = clickMouse(app, left+rect.left, top+rect.top)
			if app.modal != deleteConfirmModal || app.editingID != comment.ID || app.editingReplyID != tc.replyID {
				t.Fatalf("clicked wrong target: modal=%v comment=%q reply=%q", app.modal, app.editingID, app.editingReplyID)
			}
			app = pressKey(app, 'y')
			saved := app.session.FileComments(app.tab().path)
			if tc.replyID == "" && len(saved) != 0 || tc.replyID != "" && (len(saved) != 1 || len(saved[0].Replies) != 0) {
				t.Fatalf("wrong comment deleted: %+v", saved)
			}
		})
	}
}

func TestHeaderDeleteHonorsExistingRestrictions(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"other author", "previous round", "has replies"} {
		t.Run(reason, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			comment := review.Comment{ID: "keep", StartLine: 1, EndLine: 1, Body: "keep me", Author: app.author, ReviewRound: app.reviewRound()}
			switch reason {
			case "other author":
				comment.Author = "Someone else"
			case "previous round":
				comment.ReviewRound--
			case "has replies":
				comment.Replies = []review.Reply{{Body: "reply"}}
			}
			app.tab().state.Comments = []review.Comment{comment}
			_, buttons := app.renderAnnotationBox(newAnnotation(comment), 60, false)
			app.updateCommentSidebar()
			if buttons.delete.left != buttons.delete.right || app.sidebarActions[0].delete.left != app.sidebarActions[0].delete.right {
				t.Fatal("ineligible comment should not have a delete button")
			}
			app.openCommentDelete(comment.ID)
			if app.modal != noModal || len(app.tab().state.Comments) != 1 {
				t.Fatal("ineligible comment should not be deleted")
			}
		})
	}
}

func TestMouseClickOpensFocusedSidebarComment(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\n")
	app.width = 100
	app.contentViewport.SetWidth(75)
	app.tabs[0].state.Comments = []review.Comment{{
		ID: "c_sidebar", StartLine: 1, EndLine: 1, Body: "comment",
	}}
	app.updateCommentSidebar()
	app.rebuildContent()

	left, top, _, _ := app.commentBounds()
	app = clickMouse(app, left+1, top+1)
	if app.modal != noModal {
		t.Fatalf("first click opened modal %v, want focus only", app.modal)
	}
	app = clickMouse(app, left+1, top+1)

	if app.modal != replyModal || app.editingID != "c_sidebar" {
		t.Fatalf("second click opened modal %v for %q, want reply modal for c_sidebar", app.modal, app.editingID)
	}
}

func TestMouseClickSelectsWrappedSidebarCommentFromRenderedRows(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\nthird\n")
	app.width = 60
	app.height = 24
	app.tabs[0].state.Comments = []review.Comment{
		{ID: "c_first", StartLine: 1, EndLine: 1, Body: strings.Repeat("wrapped sidebar text ", 8)},
		{ID: "c_second", StartLine: 3, EndLine: 3, Body: "second comment"},
	}
	app.recalculateLayout()
	app.updateCommentSidebar()
	app.rebuildContent()
	firstSecondRow := -1
	for y, target := range app.sidebarTargets {
		if target == 1 {
			firstSecondRow = y
			break
		}
	}
	if firstSecondRow < 4 {
		t.Fatalf("second sidebar item starts at row %d, want first item to wrap", firstSecondRow)
	}
	left, top, _, _ := app.commentBounds()

	app = clickMouse(app, left+1, top+1+firstSecondRow)

	if app.focused != commentPane || app.tab().sidebarCursor != 1 || app.tab().cursorLine != 3 {
		t.Fatalf("focus = %v, sidebar = %d, line = %d; want wrapped-row map to select second comment",
			app.focused, app.tab().sidebarCursor, app.tab().cursorLine)
	}
}

func TestMouseClickCommentPaneTabFocusesSidebar(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\n")
	app.width, app.height = 80, 24
	app.recalculateLayout()
	app.rebuildContent()

	tabLeft, y := app.contentPaneWidth(), app.headerHeight()
	tabs := app.sidebarTabs()
	tabsWidth := lipgloss.Width(tabs[0]) + lipgloss.Width(tabs[1])
	app = clickMouse(app, tabLeft+tabsWidth+1, y)
	if app.focused != contentPane {
		t.Fatalf("focus = %v, want content pane after clicking beside the sidebar tabs", app.focused)
	}

	app = clickMouse(app, tabLeft+1, y)
	if app.focused != commentPane || app.sidebarView != filesView {
		t.Fatalf("focus = %v, view = %v; want the Files tab focused", app.focused, app.sidebarView)
	}

	app = clickMouse(app, tabLeft+lipgloss.Width(tabs[0])+1, y)

	if app.focused != commentPane || app.sidebarView != commentsView {
		t.Fatalf("focus = %v, view = %v; want the Comments tab focused", app.focused, app.sidebarView)
	}
	rows := strings.Split(app.View().Content, "\n")
	if tabRow := ansi.Strip(rows[y]); !strings.Contains(tabRow, "╭▐Files▌▐Comments (0)▌─") {
		t.Fatalf("tab row = %q, want the sidebar tabs", tabRow)
	}
	_, cells := renderedCells(ansi.Cut(rows[y], tabLeft, tabLeft+1))
	if len(cells) != 1 || !sameColor(cells[0].Fg, app.paneRail(commentPane).GetForeground()) {
		t.Fatalf("focused comment pane border does not use its focus color: %+v", cells)
	}
}
