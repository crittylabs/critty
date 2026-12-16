package tui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/document"
	gitpkg "github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/icons"
	"github.com/crittylabs/critty/v3/internal/review"
)

func renderedCells(s string) ([]rune, []uv.Style) {
	var runes []rune
	var styles []uv.Style
	var pen uv.Style
	parser := ansi.NewParser()
	parser.SetHandler(ansi.Handler{
		Print: func(r rune) {
			runes = append(runes, r)
			styles = append(styles, pen)
		},
		HandleCsi: func(cmd ansi.Cmd, params ansi.Params) {
			if cmd == 'm' {
				uv.ReadStyle(params, &pen)
			}
		},
	})
	for i := range len(s) {
		parser.Advance(s[i])
	}
	return runes, styles
}

func sameColor(a, b color.Color) bool {
	return a != nil && b != nil && color.RGBAModel.Convert(a) == color.RGBAModel.Convert(b)
}

func TestReviewBarProjectAndTopic(t *testing.T) {
	app := setupAppWithDoc(t, "first\nsecond\n")
	app.project, app.topic = "critty", "header-project-topic"
	app.gitProject, app.branch = "repository", "main"
	app.host = "tmux"
	app.width = 120
	bar := ansi.Strip(app.renderReviewBar())
	if !strings.Contains(bar, "▱ critty") || !strings.Contains(bar, "◇ header-project-topic") {
		t.Fatalf("bar = %q", bar)
	}
	if !strings.Contains(bar, "◫ tmux") || strings.ContainsAny(bar, "‹›") {
		t.Fatalf("plain header launcher = %q", bar)
	}
	header := ansi.Strip(app.renderHeader())
	if !strings.Contains(header, "▱ repository ▌ ⎇ main ▌ ") || strings.Contains(bar, "⎇ main") {
		t.Fatalf("path breadcrumb missing: %q", header)
	}
	app.icons = true
	row := strings.Split(app.renderHeader(), "\n")[lipgloss.Height(app.renderReviewBar())]
	runes, styles := renderedCells(row)
	plain := string(runes)
	syntax := strings.Index(plain, " Markdown ")
	if syntax < 0 || syntax > strings.Index(plain, "%") {
		t.Fatalf("syntax label is missing before the percentage: %q", plain)
	}
	syntaxColumn := len([]rune(plain[:syntax]))
	if !sameColor(styles[syntaxColumn-1].Bg, styles[syntaxColumn].Bg) ||
		!sameColor(styles[syntaxColumn-1].Bg, styles[syntaxColumn+2].Bg) {
		t.Fatal("syntax label changes the gray background")
	}
	for _, transition := range []struct {
		text   string
		fg, bg color.Color
	}{
		{"repository ", headerProjectBackground, headerBranchBackground},
		{"main ", headerBranchBackground, headerBackground},
		{".md ", headerBackground, nil},
		{"% ", headerPositionStyle.GetBackground(), headerPercentStyle().GetBackground()},
	} {
		i := strings.Index(plain, transition.text)
		if i < 0 {
			t.Fatalf("missing transition %q in %q", transition.text, plain)
		}
		style := styles[len([]rune(plain[:i+len(transition.text)]))-1]
		if !sameColor(style.Fg, transition.fg) || transition.bg != nil && !sameColor(style.Bg, transition.bg) {
			t.Fatalf("transition %q has foreground %v and background %v", transition.text, style.Fg, style.Bg)
		}
	}
	app.icons = false
	app.topic = "\x1b[31m" + strings.Repeat("界é", 40) + "\n\t"
	for _, width := range []int{20, 60, 100} {
		app.width = width
		bar := app.renderReviewBar()
		if lipgloss.Width(bar) != width {
			t.Fatalf("width %d: bar does not fit the terminal: %q", width, bar)
		}
		if !strings.Contains(ansi.Strip(bar), "Submit ") {
			t.Fatalf("width %d: Submit button was truncated: %q", width, bar)
		}
	}
}

func TestTabCommentMarkers(t *testing.T) {
	app := setupAppWithDoc(t, "line\n")
	app.tabs[0].path = "internal/.github/x/--/界 file.go"
	app.tabs[0].changedLines = map[int]bool{1: true}
	app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{0: {{OldLineNum: 1, Content: "old"}}}
	for _, tt := range []struct {
		name  string
		state *fileReview
		want  string
	}{
		{name: "no state"},
		{name: "no comments", state: &fileReview{}},
		{name: "line comment", state: &fileReview{Comments: []review.Comment{{Scope: "line"}}}, want: "💬"},
		{name: "resolved", state: &fileReview{Comments: []review.Comment{{Resolved: true}}}, want: "💬✓"},
		{name: "file comment", state: &fileReview{Comments: []review.Comment{{Scope: "file"}}}, want: "💬"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app.tabs[0].state = tt.state
			rendered := ansi.Strip(app.renderTabWidth(app.tabLabels(), 0, 0))
			rendered = strings.TrimSuffix(rendered, app.icons.Edge(icons.TabRight))
			if _, marks, _ := strings.Cut(rendered, "界 file.go"); strings.TrimSpace(marks) != tt.want {
				t.Fatalf("tab marks = %q, want %q", marks, tt.want)
			}
			if !strings.Contains(rendered, "界 file.go") || strings.Contains(rendered, "+1") {
				t.Fatalf("tab lost its filename or still shows counts: %q", rendered)
			}
		})
	}
}

func TestRenderHeaderStaysOnOneLineWithLongPath(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*AppModel)
		want  string
	}{
		{name: "document", want: "0% L 0:2"},
		{name: "deleted", setup: func(app *AppModel) { app.tabs[0].cursorSide = "old" }, want: "L 0 (deleted)"},
		{name: "selection", setup: func(app *AppModel) {
			app.tabs[0].selecting, app.tabs[0].selectAnchor, app.tabs[0].cursorLine = true, 1, 1
		}, want: "50% L 1-1:2"},
		{name: "deleted selection", setup: func(app *AppModel) {
			app.tabs[0].selecting, app.tabs[0].selectSide = true, "old"
			app.tabs[0].selectAnchor, app.tabs[0].cursorLine = 2, 1
		}, want: "L 1-2 (deleted)"},
		{name: "loading", setup: func(app *AppModel) { app.tabs[0].doc = nil }, want: "file.md"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := setupAppWithDoc(t, "first\nsecond\n")
			app.width = 40
			app.filePath = strings.Repeat("long/", 20) + "file.md"
			if tt.setup != nil {
				tt.setup(&app)
			}

			header := app.renderHeader()
			plainHeader := ansi.Strip(header)
			if got := lipgloss.Height(header); got != lipgloss.Height(app.renderReviewBar())+1 {
				t.Errorf("header height = %d, want bar and file line: %q", got, plainHeader)
			}
			if !strings.Contains(plainHeader, "…") {
				t.Errorf("header = %q, want truncated path", plainHeader)
			}
			if !strings.Contains(strings.Join(strings.Fields(strings.ReplaceAll(plainHeader, "▐", " ")), " "), strings.Join(strings.Fields(tt.want), " ")) {
				t.Errorf("header = %q, want status %q", plainHeader, tt.want)
			}
			if app.tab().selecting {
				runes, styles := renderedCells(header)
				start, end := app.selectionRange()
				selected := fmt.Sprintf("%d-%d", start, end)
				at := strings.Index(string(runes), selected)
				if at < 0 {
					t.Fatal("selected line range missing")
				}
				offset := len([]rune(string(runes)[:at]))
				for i := range len(selected) {
					if !sameColor(styles[offset+i].Bg, headerSelection) {
						t.Error("selected line range lost its orange background")
					}
				}
				if sameColor(styles[offset+len(selected)].Bg, headerSelection) {
					t.Error("orange background extends beyond the selected line range")
				}
			}
		})
	}
}

func TestViewEnablesInputReporting(t *testing.T) {
	app := setupAppWithDoc(t, "line\n")
	app.width = 80
	app.height = 20

	if got := app.View().MouseMode; got != tea.MouseModeAllMotion {
		t.Fatalf("mouse mode = %v, want all-motion reporting", got)
	}
	if !app.View().ReportFocus {
		t.Fatal("review does not request focus events")
	}
	app.width = 0
	if !app.View().ReportFocus {
		t.Fatal("loading screen disables focus events")
	}
}

func TestKeyboardCommentsDeletedLineRange(t *testing.T) {
	app := setupAppWithDoc(t, "first\nfourth\n")
	app.width = 100
	app.contentViewport.SetWidth(75)
	app.commentViewport.SetWidth(25)
	app.commentViewport.SetHeight(10)
	app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{
		1: {
			{OldLineNum: 2, Content: "second"},
			{OldLineNum: 3, Content: "third"},
		},
	}
	app.tabs[0].cursorLine = 1
	app.rebuildContent()

	app = pressKey(app, 'j')
	if app.tab().cursorLine != 2 || app.tab().cursorSide != "old" {
		t.Fatalf("cursor = %d/%s, want deleted line 2", app.tab().cursorLine, app.tab().cursorSide)
	}
	app = pressKey(app, 'v')
	app = pressKey(app, 'j')
	app = pressKey(app, tea.KeyEnter)
	if app.modal != commentModal || app.canSuggest() {
		t.Fatalf("modal = %v, can suggest = %t; want deleted-line comment without Suggest", app.modal, app.canSuggest())
	}
	app.modalTextarea.SetValue("restore this logic")
	app.modalSubmit()

	if len(app.tab().state.Comments) != 1 {
		t.Fatalf("comments = %+v, want one", app.tab().state.Comments)
	}
	c := app.tab().state.Comments[0]
	if c.Side != "old" || c.StartLine != 2 || c.EndLine != 3 || c.Anchor != "second\nthird" {
		t.Fatalf("comment = %+v, want old lines 2-3 with deleted anchor", c)
	}
}

func TestLineCommentCritJSONCompatibility(t *testing.T) {
	tests := []struct {
		name    string
		side    string
		start   int
		end     int
		anchor  string
		deleted map[int][]gitpkg.DeletedLine
		changed map[int]bool
	}{
		{name: "added line", start: 1, end: 1, anchor: "first", changed: map[int]bool{1: true}},
		{name: "added range", start: 1, end: 2, anchor: "first\nsecond", changed: map[int]bool{1: true, 2: true}},
		{name: "deleted line", side: "old", start: 2, end: 2, anchor: "removed", deleted: map[int][]gitpkg.DeletedLine{
			1: {{OldLineNum: 2, Content: "removed"}},
		}},
		{name: "deleted range", side: "old", start: 2, end: 3, anchor: "removed\nalso removed", deleted: map[int][]gitpkg.DeletedLine{
			1: {
				{OldLineNum: 2, Content: "removed"},
				{OldLineNum: 3, Content: "also removed"},
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := setupAppWithDoc(t, "first\nsecond\n")
			app.tabs[0].deletedAfter = tt.deleted
			app.tabs[0].changedLines = tt.changed
			app.tabs[0].cursorLine = tt.end
			app.tabs[0].cursorSide = tt.side
			if tt.start != tt.end {
				app.tabs[0].selecting = true
				app.tabs[0].selectAnchor = tt.start
				app.tabs[0].selectSide = tt.side
			}
			app.openLineComment()
			app.modalTextarea.SetValue("review note")
			app.modalSubmit()

			data, err := json.Marshal(app.tab().state.Comments[0])
			if err != nil {
				t.Fatalf("marshaling comment: %v", err)
			}
			var wire map[string]any
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatalf("unmarshaling comment: %v", err)
			}
			if got := int(wire["start_line"].(float64)); got != tt.start {
				t.Errorf("start_line = %d, want %d", got, tt.start)
			}
			if got := int(wire["end_line"].(float64)); got != tt.end {
				t.Errorf("end_line = %d, want %d", got, tt.end)
			}
			if got := wire["anchor"]; got != tt.anchor {
				t.Errorf("anchor = %q, want %q", got, tt.anchor)
			}
			gotSide, hasSide := wire["side"]
			if tt.side == "" && hasSide {
				t.Errorf("new-side JSON contains side = %q, want omitted", gotSide)
			}
			if tt.side == "old" && gotSide != "old" {
				t.Errorf("old-side JSON side = %q, want old", gotSide)
			}
		})
	}
}

func TestOldSideCommentRendersAfterDeletedLine(t *testing.T) {
	app := setupAppWithDoc(t, "first\nthird\n")
	app.width = 100
	app.contentViewport.SetWidth(75)
	app.contentViewport.SetHeight(12)
	app.commentViewport.SetWidth(25)
	app.commentViewport.SetHeight(10)
	app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{
		1: {{OldLineNum: 2, Content: "second"}},
	}
	app.tabs[0].state.Comments = []review.Comment{{
		ID: "c_old", Side: "old", StartLine: 2, EndLine: 2, Body: "deleted comment",
	}}
	app.updateCommentSidebar()
	app.rebuildContent()

	r := app.contentLayout.oldRanges[2]
	if r.end-r.start < 2 {
		t.Fatalf("deleted line occupies %d row(s), want inline annotation", r.end-r.start)
	}
	if got := ansi.Strip(app.contentViewport.View()); !strings.Contains(got, "deleted comment") {
		t.Fatalf("content = %q, want old-side annotation", got)
	}
	if got := ansi.Strip(app.commentViewport.View()); !strings.Contains(got, "L2 (deleted)") {
		t.Fatalf("sidebar = %q, want deleted-side label", got)
	}
}

func TestDeletedFileRendersSelectableLines(t *testing.T) {
	app := NewApp("deleted.go", AppConfig{})
	app.tabs[0].doc = &document.Document{Path: "deleted.go"}
	app.tabs[0].isDeleted = true
	app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{
		0: {
			{OldLineNum: 1, Content: "package deleted"},
			{OldLineNum: 2, Content: "var removed = true"},
		},
	}
	app.tabs[0].cursorLine = 1
	app.tabs[0].cursorSide = "old"
	app.contentViewport.SetWidth(75)
	app.contentViewport.SetHeight(10)
	app.rebuildContent()

	content := ansi.Strip(app.contentViewport.View())
	if !strings.Contains(content, "package deleted") || !strings.Contains(content, "var removed = true") {
		t.Fatalf("content = %q, want deleted file contents", content)
	}
	app = pressKey(app, 'j')
	if app.tab().cursorLine != 2 || app.tab().cursorSide != "old" {
		t.Fatalf("cursor = %d/%s, want deleted line 2", app.tab().cursorLine, app.tab().cursorSide)
	}
}

func TestReviewFrameFitsTerminalWithSidebar(t *testing.T) {
	for _, width := range []int{60, 120} {
		for _, mode := range []struct {
			name   string
			view   sidebarView
			hidden bool
		}{{"files", filesView, false}, {"comments", commentsView, false}, {"hidden", filesView, true}} {
			t.Run(fmt.Sprintf("width=%d/%s", width, mode.name), func(t *testing.T) {
				app := setupAppWithDoc(t, strings.Repeat("source\n", 30))
				app.width, app.height, app.multiFile = width, 30, true
				app.viewMode = mode.hidden
				app.sidebarView = mode.view
				app.tab().state.Comments = []review.Comment{{ID: "file", Scope: "file", Body: "comment"}}
				app.recalculateLayout()
				app.updateCommentSidebar()
				app.rebuildContent()
				if app.tabBarHeight() != 1 {
					t.Fatalf("tab bar height = %d, want one row", app.tabBarHeight())
				}
				rows := strings.Split(ansi.Strip(app.View().Content), "\n")
				_, top, contentRight, bottom := app.contentBounds()
				paneRight := app.contentPaneWidth() - 1
				thumbRows := 0
				for y := top; y < bottom; y++ {
					if lipgloss.Width(rows[y]) != width {
						t.Fatalf("row %d: width=%d, want %d with right border at last column; %q", y, lipgloss.Width(rows[y]), width, rows[y])
					}
					switch ansi.Cut(rows[y], paneRight, paneRight+1) {
					case scrollThumbGlyph:
						thumbRows++
					case "│":
					default:
						t.Fatalf("row %d: want content pane border at column %d; %q", y, paneRight, rows[y])
					}
					if !mode.hidden && ansi.Cut(rows[y], width-1, width) != "│" {
						t.Fatalf("row %d: sidebar content fits and should use the normal border; %q", y, rows[y])
					}
				}
				if thumbRows == 0 || thumbRows >= bottom-top {
					t.Fatalf("file scrollbar covers %d of %d rows", thumbRows, bottom-top)
				}
				left, _, right, _ := app.commentBounds()
				if mode.hidden {
					if left != contentRight || right != paneRight {
						t.Fatalf("gutter bounds [%d,%d), want [%d,%d)", left, right, contentRight, paneRight)
					}
					return
				}
				if left != paneRight+2 || right != width-1 {
					t.Fatalf("sidebar bounds [%d,%d), want [%d,%d) inside the comment pane", left, right, paneRight+2, width-1)
				}
				if got := ansi.Cut(rows[top-1], paneRight+1, width); !strings.HasPrefix(got, "╭▐Files▌▐Comments (1)▌") || !strings.HasSuffix(got, "╮") {
					t.Fatalf("comment pane tab row = %q, want a single tab row with rounded corners", got)
				}
				if got := ansi.Cut(rows[bottom], paneRight-1, width); got != "─╯╰"+strings.Repeat("─", width-paneRight-3)+"╯" {
					t.Fatalf("bottom row = %q, want both panes closed side by side", got)
				}
			})
		}
	}
}

func TestMetaQuestionMarkOpensAndClosesHelp(t *testing.T) {
	for _, msg := range []tea.KeyPressMsg{
		{Code: '?', Mod: tea.ModAlt},
		{Code: '/', Mod: tea.ModAlt | tea.ModShift},
		{Code: '/', ShiftedCode: '?', Mod: tea.ModAlt | tea.ModShift},
		{Code: '?', Mod: tea.ModAlt | tea.ModShift},
	} {
		t.Run(fmt.Sprintf("%s/shifted=%d", msg.String(), msg.ShiftedCode), func(t *testing.T) {
			app := setupAppWithDoc(t, "first\nsecond\n")
			app, _ = updateApp(app, msg)
			if app.modal != helpModal {
				t.Fatalf("%s opened modal %v, want help modal", msg.String(), app.modal)
			}
			app, _ = updateApp(app, msg)
			if app.modal != noModal {
				t.Fatalf("%s left modal %v open", msg.String(), app.modal)
			}
		})
	}
}

func TestHelpModalScrollsToBottom(t *testing.T) {
	app := newISearchApp(t, 1)
	app.version = "v1.0.0"
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	app = pressAltKey(app, '?')
	app = pressKey(app, tea.KeyEnd)
	if app.helpOffset == 0 || !strings.Contains(ansi.Strip(app.View().Content), "horizontal wheel") {
		t.Fatalf("end did not show the bottom of keyboard help (offset %d):\n%s", app.helpOffset, ansi.Strip(app.View().Content))
	}
	if !strings.Contains(ansi.Strip(app.View().Content), "C-: ctrl+, M-: meta/alt+, S-: shift+") {
		t.Fatal("modifier legend scrolled out of keyboard help")
	}
	app = pressKey(app, tea.KeyHome)
	if app.helpOffset != 0 {
		t.Fatal("home did not restore the top of keyboard help")
	}
	app = pressKey(app, tea.KeyPgDown)
	if app.helpOffset == 0 {
		t.Fatal("Page Down did not scroll keyboard help")
	}
	app = pressKey(app, tea.KeyPgUp)
	if app.helpOffset != 0 {
		t.Fatal("Page Up did not restore the top of keyboard help")
	}
	app = ctrlKey(app, 'd')
	if app.helpOffset == 0 {
		t.Fatal("ctrl+d did not scroll keyboard help")
	}
	app = ctrlKey(app, 'u')
	if app.helpOffset != 0 {
		t.Fatal("ctrl+u did not restore the top of keyboard help")
	}
	app, _ = updateApp(app, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if app.helpOffset == 0 {
		t.Fatal("mouse wheel did not scroll keyboard help")
	}
	for _, region := range app.modalMouseRegions() {
		if region.action.scrollable && region.action.scrollOffset > 0 {
			app = clickMouse(app, region.rect.left, region.rect.top)
			break
		}
	}
	for !strings.Contains(ansi.Strip(app.View().Content), "M-s i/c/w/r/m") {
		previous := app.helpOffset
		app = pressKey(app, tea.KeyPgDown)
		if app.helpOffset == previous {
			t.Fatal("scrolling did not reveal search mode shortcuts")
		}
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 40})
	view := app.View()
	if !strings.Contains(ansi.Strip(view.Content), "Keyboard Help") || lipgloss.Height(view.Content) > 40 {
		t.Fatal("resizing did not fit the help content to the larger terminal")
	}
	app = pressKey(app, tea.KeyHome)
	if !strings.Contains(ansi.Strip(app.View().Content), "Basics") {
		t.Fatal("the top of help is unreachable after resizing")
	}
	for _, dark := range []bool{true, false} {
		initAdaptiveStyles(dark)
		for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 40, Height: 12}} {
			app, _ = updateApp(app, size)
			app = pressKey(app, tea.KeyEnd)
			view := app.View()
			if !strings.Contains(ansi.Strip(view.Content), "critty v1.0.0") || lipgloss.Height(view.Content) > size.Height || lipgloss.Width(view.Content) > size.Width {
				t.Fatal("help version missing or dialog clipped after scrolling and resizing")
			}
			footer, controls := app.helpFooter(app.modalInnerWidth(), 1, 0)
			rows := strings.Split(ansi.Strip(footer), "\n")
			if !strings.Contains(rows[len(rows)-1], "Up") || !strings.Contains(rows[len(rows)-1], "Down") {
				t.Fatal("help scroll controls are not on the bottom row")
			}
			if size.Width == 80 && !strings.Contains(rows[len(rows)-1], "critty v1.0.0") {
				t.Fatal("help version is not beside the scroll controls")
			}
			for _, control := range controls {
				if control.rect.top != len(rows)-1 {
					t.Fatal("help control hit area does not match the bottom row")
				}
			}
			for _, region := range app.modalMouseRegions() {
				if (region.action.close || region.action.scrollable) && (region.rect.top < 0 || region.rect.bottom > size.Height) {
					t.Fatal("help control hidden by version footer")
				}
			}
		}
	}
	initAdaptiveStyles(true)
	app = pressKey(app, tea.KeyEscape)
	if app.modal != noModal {
		t.Fatal("Escape did not close keyboard help")
	}
}

func TestDocumentsLoadedRestoresExistingComments(t *testing.T) {
	testFile := filepath.Join(t.TempDir(), "test.go")
	if err := os.WriteFile(testFile, []byte("package main\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	sess := setupSession(t, testFile)
	comment := testComment()
	comment.Anchor = "package main"
	sess.SetFileComments(testFile, "", []review.Comment{comment})
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	app := NewApp(testFile, AppConfig{Session: sess, Author: "Tester"})
	app.tabs = []FileTab{{path: testFile}}
	app, _ = updateApp(app, app.loadDocuments()())

	if state := app.tabs[0].state; state == nil || len(state.Comments) != 1 || state.Comments[0].ID != comment.ID || state.Comments[0].Body != comment.Body {
		t.Fatalf("state = %+v, want the saved comment", state)
	}
}

func TestResolveKey_TogglesSelectedComment(t *testing.T) {
	app, _ := newFinishTestApp(t, []review.Comment{testComment()})
	app.commentViewport.SetWidth(40)
	app.commentViewport.SetHeight(20)
	app.focused = commentPane
	app.updateCommentSidebar()

	app = pressKey(app, 'r')

	comment := app.tabs[0].state.Comments[0]
	if !comment.Resolved || comment.ResolvedRound != 1 {
		t.Fatalf("expected resolved comment in round 1, got %+v", comment)
	}
	if len(app.tabs[0].sidebarItems) != 1 || !app.tabs[0].sidebarItems[0].resolved {
		t.Fatalf("resolved comment lost its sidebar header: %+v", app.tabs[0].sidebarItems)
	}
	if got := app.commentViewport.View(); !strings.Contains(got, comment.Body) {
		t.Fatalf("resolved sidebar message = %q", got)
	}

	// The inline annotation remains available so the thread can be reopened.
	app.focused = contentPane
	app.tabs[0].doc = &document.Document{Path: "test.go", Content: "line", Lines: []string{"line"}}
	app.tabs[0].cursorLine = comment.EndAt()
	app.tabs[0].cursorOnAnnotation = true
	app.tabs[0].cursorAnnoIdx = 0
	app = pressKey(app, 'r')

	comment = app.tabs[0].state.Comments[0]
	if comment.Resolved || comment.ResolvedRound != 0 {
		t.Fatalf("expected unresolved comment with cleared round, got %+v", comment)
	}
}

func TestFileCommentShortcutCreatesInlineFileComment(t *testing.T) {
	app := setupAppWithDoc(t, "first\nsecond\n")
	app.contentViewport.SetWidth(80)
	app.contentViewport.SetHeight(12)
	app.commentViewport.SetWidth(40)
	app.commentViewport.SetHeight(20)

	app = pressKey(app, 'f')
	if app.modal != fileCommentModal {
		t.Fatalf("f opened modal %v, want file comment modal", app.modal)
	}

	app.modalTextarea.SetValue("applies to the whole file")
	app.modalSubmit()

	comments := app.tabs[0].state.Comments
	if len(comments) != 1 {
		t.Fatalf("comments = %+v, want one file comment", comments)
	}
	comment := comments[0]
	if comment.Scope != "file" || comment.StartLine != 0 || comment.EndLine != 0 || comment.Anchor != "" {
		t.Fatalf("file comment has line metadata: %+v", comment)
	}
	if got := app.session.FileComments(app.tab().path); len(got) != 1 || got[0].Scope != "file" {
		t.Fatalf("persisted comments = %+v, want one file comment", got)
	}
	if got := app.commentViewport.View(); !strings.Contains(got, "File") || !strings.Contains(got, comment.Body) {
		t.Fatalf("sidebar = %q, want file comment", got)
	}
	if targets := app.commentTargets(0); len(targets) != 1 || targets[0].scope != "file" {
		t.Fatalf("navigation targets = %+v, want one file-scoped target", targets)
	}
	if got := app.contentViewport.View(); !strings.Contains(got, comment.Body) {
		t.Fatalf("file comment missing inline: %q", got)
	}
}

// f continues the file's thread as RET on it does: it edits our latest
// message while that can still change, and replies otherwise.
func TestFileCommentShortcutContinuesExistingThread(t *testing.T) {
	const other = "Reviewer"
	tests := []struct {
		name          string
		author        string
		replies       []string // reply authors; "" is the user
		resolved      bool
		modal         modalType
		reply, editor string
	}{
		{name: "own comment just added", modal: editModal, editor: "original"},
		{name: "own resolved comment", resolved: true, modal: editModal, editor: "original"},
		{name: "own latest reply", replies: []string{other, ""}, modal: editModal, reply: "reply-2", editor: "reply 2"},
		{name: "another author replied last", replies: []string{"", other}, modal: replyModal},
		{name: "another author's thread", author: other, modal: replyModal},
		{name: "another author's resolved thread", author: other, resolved: true, modal: replyModal},
	}
	for _, tt := range tests {
		for _, hidden := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/hidden=%t", tt.name, hidden), func(t *testing.T) {
				app := setupAppWithDoc(t, "first\nsecond\n")
				author := func(name string) string {
					if name == "" {
						return app.author
					}
					return name
				}
				thread := review.Comment{
					ID: "file-thread", Scope: "file", Body: "original", Author: author(tt.author),
					ReviewRound: app.reviewRound(), Resolved: tt.resolved,
				}
				for i, name := range tt.replies {
					thread.Replies = append(thread.Replies, review.Reply{
						ID: fmt.Sprintf("reply-%d", i+1), Body: fmt.Sprintf("reply %d", i+1), Author: author(name), ReviewRound: app.reviewRound(),
					})
				}
				app.tab().state.Comments = []review.Comment{
					{ID: "line", Scope: "line", StartLine: 1, EndLine: 1, Body: "line comment"},
					thread,
					{ID: "other-file-thread", Scope: "file", Body: "another thread"},
				}
				app.viewMode = hidden
				app.updateCommentSidebar()
				app = pressKey(app, 'f')
				if app.modal != tt.modal || app.editingID != thread.ID || app.editingReplyID != tt.reply {
					t.Fatalf("f opened modal %v for %q/%q, want modal %v for %q/%q", app.modal, app.editingID, app.editingReplyID, tt.modal, thread.ID, tt.reply)
				}
				if app.modalTextarea.Value() != tt.editor || !app.modalTextarea.Focused() || app.modalInitial != tt.editor {
					t.Fatalf("editor holds %q, want %q and focus", app.modalTextarea.Value(), tt.editor)
				}
				app.modalTextarea.SetValue("new text")
				app.modalSubmit()
				comments := app.session.FileComments(app.tab().path)
				if len(comments) != 3 {
					t.Fatalf("got %d threads, want 3", len(comments))
				}
				got := comments[1]
				want := append([]string{"original"}, make([]string, len(tt.replies))...)
				for i := range tt.replies {
					want[i+1] = fmt.Sprintf("reply %d", i+1)
				}
				switch {
				case tt.modal == replyModal:
					want = append(want, "new text")
				case tt.reply == "":
					want[0] = "new text"
				default:
					want[len(want)-1] = "new text"
				}
				bodies := []string{got.Body}
				for _, r := range got.Replies {
					bodies = append(bodies, r.Body)
				}
				if !slices.Equal(bodies, want) {
					t.Fatalf("thread holds %q, want %q", bodies, want)
				}
			})
		}
	}
}

func TestRoundStart_ReloadsCommentsAndAdvancesRound(t *testing.T) {
	app, _ := newFinishTestApp(t, []review.Comment{testComment()})
	if err := os.WriteFile("test.go", []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.persist()
	// Load the document so the next round has previous content to carry
	// comments forward from; document loading restores state from the session.
	updated0, _ := app.Update(app.loadDocuments()())
	app = updated0.(AppModel)

	// Simulate the agent replying via the CLI while the TUI waits.
	other, err := review.OpenDocSession("", "test.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.AppendReply("c_test01", "fixed it", "AI", "", true, ""); err != nil {
		t.Fatalf("reply: %v", err)
	}
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}

	app = restartRound(t, app)

	if app.session.CJ.ReviewRound != 2 {
		t.Errorf("expected round 2, got %d", app.session.CJ.ReviewRound)
	}
	comments := app.tabs[0].state.Comments
	if len(comments) != 1 || len(comments[0].Replies) != 1 {
		t.Fatalf("expected reloaded comment with reply, got %+v", comments)
	}
	if !comments[0].Resolved {
		t.Error("expected reloaded comment to be resolved")
	}
	if !comments[0].CarriedForward || comments[0].ID != "c_test01" {
		t.Errorf("expected a carried-forward comment with the same ID, got %+v", comments[0])
	}
}

func TestRoundStartRefreshesCodeReviewTabs(t *testing.T) {
	dir := newGitRepo(t)
	if err := os.WriteFile("existing.go", []byte("package existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "existing.go")
	runGitIn(t, dir, "commit", "-q", "-m", "initial")
	if err := os.WriteFile("existing.go", []byte("package existing\n\nvar changed = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := gitpkg.ReviewSource{Scope: "all"}.Files()
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(files, "HEAD", AppConfig{})
	if len(app.tabs) != 1 {
		t.Fatalf("initial tabs = %d, want 1", len(app.tabs))
	}

	newFiles := []string{"go.mod", "internal/cli/process_darwin.go", "internal/cli/process_linux.go", "internal/cli/process_other.go"}
	for _, path := range newFiles {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("new file\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitIn(t, dir, "add", path)
	}

	app = restartRound(t, app)
	want := []string{"internal/cli/process_darwin.go", "internal/cli/process_linux.go", "internal/cli/process_other.go", "existing.go", "go.mod"}
	if len(app.tabs) != len(want) {
		t.Fatalf("refreshed tabs = %d, want %d", len(app.tabs), len(want))
	}
	for i, path := range want {
		if app.tabs[i].path != path {
			t.Errorf("tab %d = %q, want %q", i, app.tabs[i].path, path)
		}
	}
}

func TestStagedRoundUsesIndexDocument(t *testing.T) {
	dir := newGitRepo(t)
	path := filepath.Join(dir, "partial.go")
	if err := os.WriteFile(path, []byte("package base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "partial.go")
	runGitIn(t, dir, "commit", "-q", "-m", "initial")
	if err := os.WriteFile(path, []byte("package staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "partial.go")
	if err := os.WriteFile(path, []byte("package unstaged\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := gitpkg.ReviewSource{Scope: "staged"}.Files()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := review.OpenCodeSession("")
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(files, "HEAD", AppConfig{Session: sess, Staged: true})
	updated, _ := app.Update(app.loadDocuments()())
	app = updated.(AppModel)
	if got := app.tab().doc.Content; got != "package staged\n" {
		t.Fatalf("initial document = %q, want indexed content", got)
	}

	if err := os.WriteFile(path, []byte("package nextstaged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "partial.go")
	if err := os.WriteFile(path, []byte("package nextunstaged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app = restartRound(t, app)
	if got := app.tab().doc.Content; got != "package nextstaged\n" {
		t.Fatalf("next-round document = %q, want indexed content", got)
	}
}

func TestRevertedAdditionShowsSnapshotAndKeepsComments(t *testing.T) {
	dir := newGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "keep.txt")
	runGitIn(t, dir, "commit", "-q", "-m", "initial")
	if err := os.WriteFile(filepath.Join(dir, "added.go"), []byte("package added\nvar x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "added.go")

	files, err := gitpkg.ReviewSource{Scope: "all"}.Files()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := review.OpenCodeSession("")
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(files, "HEAD", AppConfig{Session: sess, Author: "Tester"})
	updated, _ := app.Update(app.loadDocuments()())
	app = updated.(AppModel)
	app.width, app.height = 100, 30
	app.recalculateLayout()
	for i := range app.tabs {
		if app.tabs[i].path == "added.go" {
			app.activeTab = i
			app.tabs[i].state.Comments = append(app.tabs[i].state.Comments, review.Comment{
				ID: "c_1", StartLine: 2, EndLine: 2, Body: "why one?", Anchor: "var x = 1", Author: "Tester",
			})
		}
	}
	app.persist()

	runGitIn(t, dir, "rm", "-q", "-f", "added.go")
	app = restartRound(t, app)

	if app.tab().path != "added.go" || !app.tab().outsideChanges {
		t.Fatalf("active tab = %q (outside changes: %t), want added.go kept outside the changes", app.tab().path, app.tab().outsideChanges)
	}
	content := ansi.Strip(app.contentViewport.View())
	if !strings.Contains(content, "Saved snapshot: outside current changes") || !strings.Contains(content, "var x = 1") || !strings.Contains(content, "why one?") {
		t.Fatalf("content = %q, want saved source and original comment context", content)
	}
	app.jumpToComment(1, true)
	if got := ansi.Strip(app.contentViewport.View()); !strings.Contains(got, "why one?") || !strings.Contains(got, "var x = 1") {
		t.Fatalf("opened thread = %q, want the comment and its original text", got)
	}
	app.persist()
	fresh, err := review.OpenSessionAt(sess.Key, sess.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := fresh.CJ.Files["added.go"].Comments; len(got) != 1 || got[0].Body != "why one?" {
		t.Fatalf("persisted comments = %+v, want the kept comment", got)
	}
}

func TestCommentSidebarCollapsesResolvedFileComments(t *testing.T) {
	fileComment := review.Comment{ID: "c_file", Scope: "file", Body: "split this file", Author: "Reviewer", Resolved: true, CreatedAt: review.Now()}
	lineComment := testComment()

	app, _ := newFinishTestApp(t, []review.Comment{lineComment, fileComment})
	app.commentViewport.SetWidth(40)
	app.commentViewport.SetHeight(20)
	app.focused = contentPane
	app.updateCommentSidebar()

	items := app.tabs[0].sidebarItems
	if len(items) != 2 || items[0].id != fileComment.ID || !items[0].resolved || items[1].id != lineComment.ID {
		t.Fatalf("sidebar items = %+v, want the resolved file comment before the line comment", items)
	}
	rendered := ansi.Strip(app.commentViewport.View())
	if !strings.Contains(rendered, "☑︎ Resolved") || strings.Contains(rendered, fileComment.Body) || !strings.Contains(rendered, lineComment.Body) {
		t.Fatalf("sidebar = %q, want a collapsed resolved header without the body beside the open thread", rendered)
	}

	app.tabs[0].sidebarCursor = 0
	app.focused = commentPane
	app = pressKey(app, 'r')

	if app.tabs[0].state.Comments[1].Resolved {
		t.Fatal("expected r to reopen the resolved file comment")
	}
	rendered = ansi.Strip(app.commentViewport.View())
	if !strings.Contains(rendered, fileComment.Body) {
		t.Fatalf("sidebar = %q, want the reopened body", rendered)
	}
}

func TestModalCloseButtonAndOutsideClickDismiss(t *testing.T) {
	t.Parallel()
	openReply := func(app AppModel) AppModel {
		comment := testComment()
		app.tab().state.Comments = []review.Comment{comment}
		app.modal, app.editingID = replyModal, comment.ID
		return app
	}
	for _, tc := range []struct {
		name       string
		width      int
		closeIcons icons.Set
		open       func(AppModel) AppModel
	}{
		{"comment", 100, icons.Plain, func(app AppModel) AppModel { return pressKey(app, tea.KeyEnter) }},
		{"finish", 100, icons.Nerd, func(app AppModel) AppModel { return pressKey(app, 'q') }},
		{"help", 100, icons.Plain, func(app AppModel) AppModel { return pressAltKey(app, '?') }},
		{"reply", 100, icons.Nerd, openReply},
		{"narrow reply", 26, icons.Nerd, openReply},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupParallelAppWithDoc(t, "first\nsecond\n")
			app.width, app.height = tc.width, 30
			app.recalculateLayout()
			for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
				app.icons = symbols
				app = tc.open(app)
				if app.modal == noModal {
					t.Fatal("modal did not open")
				}
				_, layout := app.renderReviewScreen()
				for _, region := range layout.modalRegions {
					switch {
					case symbols == tc.closeIcons && region.action.close:
						row := strings.Split(app.View().Content, "\n")[region.rect.top]
						want := symbols.Edge(icons.PillLeft) + symbols.Glyph(icons.Close, "x") + symbols.Edge(icons.PillRight)
						if got := ansi.Strip(ansi.Cut(row, region.rect.left, region.rect.right)); got != want {
							t.Fatalf("close region contains %q, want %q", got, want)
						}
						if symbols == icons.Nerd {
							app = clickMouse(app, region.rect.right-1, region.rect.top)
						} else {
							app = clickMouse(app, region.rect.left, region.rect.top)
						}
					case symbols != tc.closeIcons && region.action.dialog:
						app = clickMouse(app, region.rect.right+1, region.rect.top)
					default:
						continue
					}
					break
				}
				if app.modal != noModal {
					t.Fatalf("modal remained open (Nerd Font %t, close button %t)", symbols, symbols == tc.closeIcons)
				}
			}
		})
	}
}

func TestResolveKeysStayOrAdvance(t *testing.T) {
	app := newCommentNavigationTestApp()
	app.multiFile = true
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.tabs[0].cursorLine = 2
	app.tabs[0].cursorOnAnnotation = true
	app.rebuildContent()
	app.updateCommentSidebar()

	app = pressKey(app, 'r')
	if c := app.tabs[0].state.Comments[0]; !c.Resolved || c.ID != "first-a" {
		t.Fatalf("r did not resolve first-a: %+v", c)
	}
	if app.focused != contentPane || !app.tab().cursorOnAnnotation || app.selectedCommentID() != "first-a" {
		t.Fatalf("r moved away: focus = %v, selected = %q", app.focused, app.selectedCommentID())
	}
	app = pressKey(app, 'r')
	if app.tabs[0].state.Comments[0].Resolved {
		t.Fatal("second r did not reopen the thread")
	}

	app = pressKey(app, 'R')
	if !app.tabs[0].state.Comments[0].Resolved {
		t.Fatal("R did not resolve first-a")
	}
	if app.selectedCommentID() != "first-a" || app.checkboxFollowup == nil {
		t.Fatal("R moved before displaying the checked thread")
	}
	app = finishCheckboxFeedback(app)
	if got := app.selectedCommentID(); got != "first-b" {
		t.Fatalf("R selected %q, want the next unresolved thread first-b", got)
	}

	app.tabs[0].state.Comments[2].Resolved = true
	app.tabs[0].cursorLine, app.tabs[0].cursorOnAnnotation, app.tabs[0].cursorAnnoIdx = 2, true, 0
	if got := app.selectedCommentID(); got != "first-a" {
		t.Fatalf("setup selected %q, want first-a", got)
	}
	app = pressKey(app, 'R')
	if !app.tabs[0].state.Comments[0].Resolved {
		t.Fatal("R reopened an already resolved thread")
	}
	if got := app.selectedCommentID(); got != "first-b" {
		t.Fatalf("R from a resolved thread selected %q, want first-b", got)
	}
}

func TestSpaceTogglesFocusedComment(t *testing.T) {
	for _, pane := range []pane{contentPane, commentPane} {
		t.Run(fmt.Sprint(pane), func(t *testing.T) {
			app := setupAppWithDoc(t, "source\n")
			app.tab().state.Comments = []review.Comment{testComment()}
			app.sidebarView = commentsView
			app.width, app.height = 100, 30
			app.recalculateLayout()
			app.focused = pane
			app.tab().cursorOnAnnotation = pane == contentPane
			app.tab().cursorLine = testComment().StartLine
			app.rebuildContent()
			app.updateCommentSidebar()
			id := app.selectedCommentID()
			for _, want := range []bool{true, false} {
				app = pressKey(app, tea.KeySpace)
				if got := app.session.FileComments(app.tab().path)[0].Resolved; got != want {
					t.Fatalf("resolved = %t, want %t", got, want)
				}
				if app.focused != pane || app.selectedCommentID() != id || app.modal != noModal {
					t.Fatal("Space moved focus or opened a dialog")
				}
			}
		})
	}
}

func TestTabBackgroundCoversLabelAndLeavesGapsClear(t *testing.T) {
	wasDark := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(wasDark) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		for _, active := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%t/active=%t", dark, active), func(t *testing.T) {
				app := newFileTreeTestApp()
				app.tabs[0].changedLines = map[int]bool{1: true}
				app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{0: {{OldLineNum: 1, Content: "old"}}}
				app.tabs[0].state.Comments = []review.Comment{{Scope: "file"}}
				app.activeTab = 1
				style := inactiveTabStyle
				if active {
					app.activeTab = 0
					style = activeTabStyle
				}
				tab := app.renderTabWidth(app.tabLabels(), 0, 0)
				plain := ansi.Strip(tab)
				if plain != "▐a/s/z.go 💬▌" {
					t.Fatalf("tab padding or label changed: %q", plain)
				}
				runes, styles := renderedCells(tab)
				for i := range runes {
					if i == 0 || i == len(runes)-1 {
						if !sameColor(styles[i].Fg, style.GetBackground()) || styles[i].Bg != nil {
							t.Fatalf("tab edge %q has the wrong fill: %+v", runes[i], styles[i])
						}
						continue
					}
					if !sameColor(styles[i].Bg, style.GetBackground()) {
						t.Fatalf("tab cell %q lost its background: %+v", runes[i], styles[i])
					}
				}
				overflow := app.renderTabOverflow(1, 4, false)
				overflowRunes, overflowStyles := renderedCells(overflow)
				for i, cell := range overflowStyles {
					if i == 0 || i == len(overflowStyles)-1 {
						if !sameColor(cell.Fg, inactiveTabStyle.GetBackground()) || cell.Bg != nil {
							t.Fatalf("overflow edge has the wrong fill: %+v", cell)
						}
						continue
					}
					if !sameColor(cell.Bg, inactiveTabStyle.GetBackground()) {
						t.Fatalf("overflow background differs from inactive tabs: %+v", cell)
					}
					if overflowRunes[i] != ' ' && !sameColor(cell.Fg, inactiveTabStyle.GetForeground()) {
						t.Fatalf("overflow foreground differs from inactive tabs: %+v", cell)
					}
				}
				row := fillTabRow(tab+overflow, 60, 0, lipgloss.RoundedBorder(), lipgloss.NewStyle().Foreground(accent))
				if got := ansi.Strip(row); !strings.HasPrefix(got, "╭"+string(runes)+string(overflowRunes)+"─") {
					t.Fatalf("unexpected space around framed tabs: %q", got)
				}
				if !strings.HasSuffix(ansi.Strip(row), "─╮") {
					t.Fatalf("unused space is not a horizontal border: %q", row)
				}
			})
		}
	}
}

func TestFillTabRowFitsSingleLine(t *testing.T) {
	border := lipgloss.RoundedBorder()
	style := lipgloss.NewStyle().Foreground(accent)
	for _, tc := range []struct {
		name string
		last lipgloss.Style
	}{
		{"active", activeTabStyle},
		{"inactive", inactiveTabStyle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := lipgloss.JoinHorizontal(lipgloss.Top, inactiveTabStyle.Render("one"), tc.last.Render("two"))
			for _, width := range []int{0, 1, 2, 3, 12, lipgloss.Width(row), lipgloss.Width(row) + 3} {
				filled := fillTabRow(row, width, 0, border, style)
				if lipgloss.Height(filled) != 1 || lipgloss.Width(filled) != width {
					t.Fatalf("tab row does not fit %dx1: %q", width, filled)
				}
				if plain := ansi.Strip(filled); width >= 2 && (!strings.HasPrefix(plain, "╭") || !strings.HasSuffix(plain, "╮")) {
					t.Fatalf("tab row has no rounded corners: %q", filled)
				}
			}
		})
	}
}

func TestFooterButtonsFitHeightBudget(t *testing.T) {
	for _, height := range []int{21, 22, 39, 40, 80} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			app := setupAppWithDoc(t, "first\nsecond\n")
			app.width, app.height = 40, height
			app.recalculateLayout()
			rows := strings.Split(ansi.Strip(app.View().Content), "\n")
			if len(rows) != height {
				t.Fatalf("rendered %d rows, want %d", len(rows), height)
			}
			_, layout := app.renderReviewScreen()
			rect, shown := layout.rect(buttonLineNumbers), layout.has(buttonLineNumbers)
			if shown != (height > 21) {
				t.Fatalf("height %d: footer visible = %t", height, shown)
			}
			if !shown {
				if !strings.HasSuffix(rows[len(rows)-2], "╯") || strings.TrimSpace(rows[len(rows)-1]) != "" {
					t.Fatal("compact footer did not reserve an echo row below the pane")
				}
				return
			}
			footer := ansi.Strip(app.renderFooter())
			rows = strings.Split(footer, "\n")
			if len(rows) > 2 || height < 30 && len(rows) > 1 {
				t.Fatalf("height %d: footer exceeds height budget: %q", height, footer)
			}
			for _, row := range rows {
				if ansi.StringWidth(row) > app.width {
					t.Fatalf("footer exceeds width: %q", row)
				}
			}
			assertRegionContainsRenderedText(t, app, rect, "Lines")
			app = clickMouse(app, rect.left, rect.top)
			if !app.hideLineNumbers {
				t.Fatal("visible Lines button is not clickable")
			}
		})
	}
	for _, width := range []int{0, 1, 4, 12, 30} {
		app := AppModel{width: width, height: 40}
		buttons := []footerButton{{buttonAskAI, renderFooterAction("Long button")}, {buttonCaret, "界界"}, {buttonImages, "last"}}
		footer, placed := app.renderFooterButtons(buttons, width)
		if lipgloss.Height(footer) > 2 || lipgloss.Width(footer) > width {
			t.Fatalf("width %d: oversized footer %q", width, footer)
		}
		rows := strings.Split(ansi.Strip(footer), "\n")
		labels := map[screenButton]string{}
		for _, button := range buttons {
			labels[button.id] = ansi.Strip(button.text)
		}
		for _, button := range placed {
			if got := ansi.Cut(rows[button.rect.top], button.rect.left, button.rect.right); got != labels[button.id] {
				t.Fatalf("width %d: button %d placed over %q, want %q", width, button.id, got, labels[button.id])
			}
		}
		if width == 30 && len(placed) != 3 {
			t.Fatalf("placed %d of 3 buttons", len(placed))
		}
		if width == 30 && strings.Contains(ansi.Strip(footer), "…") {
			t.Fatalf("complete buttons marked as omitted: %q", footer)
		}
	}
}

func TestFooterLeavesNavigationHintsInHelp(t *testing.T) {
	app := setupAppWithDoc(t, "first\nsecond\n")
	app.width, app.height, app.multiFile = 180, 40, true
	app.comparison.commits = []gitpkg.Commit{{}}
	for _, tc := range []struct {
		name, want string
		focus      pane
		modal      modalType
		readOnly   bool
	}{
		{name: "review", want: "TAB/S-TAB ⇵ file", focus: contentPane},
		{name: "read-only", want: "TAB/S-TAB ⇵ file", focus: contentPane, readOnly: true},
		{name: "commit log", want: "TAB/S-TAB ⇵ commit", focus: commitPane},
		{name: "commit picker", want: "SPC edit range", focus: contentPane, modal: commitPickerModal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app.focused, app.modal, app.readOnly = tc.focus, tc.modal, tc.readOnly
			footer := ansi.Strip(app.renderFooter())
			if tc.modal == noModal && strings.Contains(footer, tc.want) || strings.Contains(footer, "⇵ tab") {
				t.Fatalf("footer still shows shortcut %q: %q", tc.want, footer)
			}
			if tc.modal == noModal && (!strings.Contains(footer, "Lines") || strings.Contains(footer, "Help M-?") || strings.Contains(footer, "Search /")) {
				t.Fatalf("unexpected footer actions: %q", footer)
			}
			for _, column := range app.helpGroups(app.width) {
				for _, group := range column {
					for _, item := range group.items {
						key, _, _ := strings.Cut(item.keys, " · ")
						if strings.HasPrefix(keyHintNames.Replace(key)+" "+item.desc, tc.want) {
							return
						}
					}
				}
			}
			t.Fatalf("Help has no matching entry for %q", tc.want)
		})
	}
}

func TestFooterStatusButtonsHaveFixedWidth(t *testing.T) {
	for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
		app := AppModel{icons: symbols, height: 30}
		off, offCells := renderedCells(app.footerToggle(false))
		on, onCells := renderedCells(app.footerToggle(true))
		if off[0] != []rune(symbols.Glyph(icons.ToggleOff, "☐"))[0] ||
			on[0] != []rune(symbols.Glyph(icons.ToggleOn, "☑︎"))[0] ||
			sameColor(offCells[0].Fg, onCells[0].Fg) {
			t.Fatal("footer toggles do not distinguish off and on")
		}
		initial := []string{app.lineNumbersButton(), app.caretButton(), app.imagesButton()}
		app.hideLineNumbers, app.caretMode, app.images.enabled = true, true, true
		row, _ := app.renderFooterButtons([]footerButton{{text: app.lineNumbersButton()}, {text: app.caretButton()}, {text: app.imagesButton()}}, 60)
		if !strings.HasPrefix(strings.TrimSpace(ansi.Strip(row)), symbols.Edge(icons.TabLeft)) {
			t.Fatalf("leading status edge missing: %q", ansi.Strip(row))
		}
		if plain := ansi.Strip(row); strings.Contains(plain, "#") || strings.Contains(plain, "F7") || strings.Contains(plain, "Images I") {
			t.Fatalf("status buttons show shortcut labels: %q", plain)
		}
		wantGap := 1
		if symbols == icons.Nerd {
			wantGap = 2
		}
		labels := []string{"Lines", "Caret", "Images"}
		for i, button := range []string{app.lineNumbersButton(), app.caretButton(), app.imagesButton()} {
			if lipgloss.Width(button) != lipgloss.Width(initial[i]) {
				t.Errorf("button changes width with its state: %q and %q", initial[i], button)
			}
			prefix, _, _ := strings.Cut(ansi.Strip(button), labels[i])
			if gap := len(prefix) - len(strings.TrimRight(prefix, " ")); gap != wantGap {
				t.Errorf("button has %d spaces after its icon, want %d: %q", gap, wantGap, ansi.Strip(button))
			}
		}
	}
}

func TestFooterEchoFollowsFocus(t *testing.T) {
	app, _ := formTestAppWithContent(t, "# Notes\n\n- [ ] Confirm <!-- form: id=confirm -->\n")
	app.width, app.height = 120, 30
	const guide = "SPC toggle answer"
	checkEcho := func(want string) {
		t.Helper()
		footer := app.renderFooter()
		row, _, _ := strings.Cut(footer, "\n")
		if left := ansi.Strip(ansi.Cut(row, 0, app.width/2)); !strings.HasPrefix(left, want) {
			t.Fatalf("echo area = %q, want prefix %q", left, want)
		}
		if right := ansi.Strip(ansi.Cut(row, app.width/2, app.width)); !strings.Contains(right, "Lines") {
			t.Fatalf("Lines button outside footer actions: %q", right)
		}
	}
	checkEcho(footerHelpPrompt)
	app.tab().cursorLine = 3
	app.tab().selecting = true
	checkEcho("M-w copy · @ ref · RET comment")
	app.tab().selecting = false
	checkEcho(guide)
	app.tab().state.Comments = []review.Comment{{ID: "thread", StartLine: 3, EndLine: 3, Body: "Please check."}}
	app.selectComment(app.activeTab, app.commentTargets(app.activeTab)[0])
	if app.selectedCommentID() == "" {
		app.tab().cursorOnAnnotation = true
	}
	checkEcho("RET open · r resolve")
	app.tab().foldedComments = map[string]bool{"thread": true}
	checkEcho("RET unfold · r resolve")
	app.tab().state.Comments[0].Resolved = true
	checkEcho("RET unfold · r reopen")
	app.tab().state.Comments[0].Author = app.author
	app.tab().state.Comments[0].ReviewRound = app.reviewRound()
	checkEcho("RET unfold · r reopen · d delete")
	app.width = 200
	if got := ansi.Strip(app.renderFooter()); !strings.Contains(got, "[ prev · ] next thread · { prev · } next unresolved") {
		t.Fatalf("missing focused thread navigation: %q", got)
	}
}

func TestDimRenderedDimsBackgrounds(t *testing.T) {
	t.Cleanup(func() { initAdaptiveStyles(true) })
	for _, dark := range []bool{true, false} {
		initAdaptiveStyles(dark)
		bar := reviewBarStyle.Render("shade") + "plain"
		runes, styles := renderedCells(dimRendered(bar, 10, 1))
		if string(runes) != "shadeplain" || len(styles) != 10 {
			t.Fatalf("dimming changed text or cell positions: %q", string(runes))
		}
		for i, style := range styles {
			if (style.Bg != nil) != (i < 5) {
				t.Fatalf("dimming changed the background boundary at cell %d", i)
			}
			if style.Bg != nil && sameColor(style.Fg, style.Bg) {
				t.Fatalf("dimmed text blends into its background at cell %d", i)
			}
		}
	}
}

func TestDimRenderedKeepsGraphicFillsConnected(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{true, false} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			initAdaptiveStyles(dark)
			surround := lipgloss.NewStyle().Background(lipgloss.LightDark(dark)(
				lipgloss.Color("#cccccc"), lipgloss.Color("#252525")))
			codeLine := &parseMarkdownSource([]string{"Run **`a`**."}, nil).lines[0]
			code := codeLine.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
			code = inlineBackground(surround, code)
			runes, cells := renderedCells(dimRendered(code, 8, 1))
			if string(runes) != "Run ▍a▋." {
				t.Fatalf("dimming changed the rendered code: %q", string(runes))
			}
			open, body, close := cells[4], cells[5], cells[6]
			if open.Attrs&uv.AttrReverse == 0 || close.Attrs&uv.AttrReverse != 0 ||
				open.Attrs&uv.AttrBold != 0 || close.Attrs&uv.AttrBold != 0 || body.Attrs&uv.AttrBold == 0 ||
				!sameColor(open.Fg, body.Bg) || !sameColor(close.Fg, body.Bg) ||
				!sameColor(open.Bg, cells[3].Bg) || !sameColor(close.Bg, cells[7].Bg) ||
				sameColor(body.Bg, cells[7].Bg) {
				t.Fatalf("code edges do not meet their backgrounds: %v %v %v", open, body, close)
			}

			line := &parseMarkdownSource([]string{"# Heading"}, nil).lines[0]
			heading := line.headingRow(line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil), 12, 0, headingCursorNone)
			runes, cells = renderedCells(dimRendered(heading+"\n"+line.renderHeadingEdge(12, headingCursorNone), 12, 2))
			if string(runes) != "█ Heading   ▂▂▂▂▂▂▂▂▂▂▂▂" {
				t.Fatalf("dimming changed the rendered heading: %q", string(runes))
			}
			if !sameColor(cells[0].Fg, cells[12].Bg) || !sameColor(cells[1].Bg, cells[13].Bg) ||
				!sameColor(cells[12].Fg, terminalBackground) {
				t.Fatalf("heading block and band do not meet their lower edge: %v %v %v %v",
					cells[0], cells[1], cells[12], cells[13])
			}
		})
	}
}

func TestDimRenderedSidebarSelection(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
			t.Run(fmt.Sprintf("dark=%t/nerd=%t", dark, symbols), func(t *testing.T) {
				initAdaptiveStyles(dark)
				app := setupPrivateAppWithDoc(t, "# Heading\n\nBody.\n")
				app.icons, app.sidebarView = symbols, filesView
				app.tab().cursorLine = 1
				app.width, app.height = 100, 36
				app.recalculateLayout()
				app.rebuildContent()
				app.updateCommentSidebar()
				var fileLine string
				for i, row := range app.fileTree.rows {
					if !row.isDir && row.tabIndex == app.activeTab {
						fileLine = strings.Split(app.fileTree.viewport.GetContent(), "\n")[i]
						break
					}
				}
				for _, line := range []string{fileLine, strings.Split(app.outline.viewport.GetContent(), "\n")[0]} {
					if line == "" {
						t.Fatal("selected sidebar row is missing")
					}
					_, cells := renderedCells(dimRendered(line, ansi.StringWidth(line), 1))
					for x, cell := range cells {
						bg := cell.Bg
						if cell.Attrs&uv.AttrReverse != 0 {
							bg = cell.Fg
						}
						if !sameColor(bg, cells[0].Bg) {
							t.Fatalf("selected row background changes at column %d", x)
						}
					}
				}
			})
		}
	}
}

func TestBackgroundColorUpdatesEditorStyles(t *testing.T) {
	initAdaptiveStyles(true)
	t.Cleanup(func() { initAdaptiveStyles(true) })
	app := setupAppWithDoc(t, "first\nsecond\n")
	before := app.modalTextarea.Styles().Focused.CursorLine.GetBackground()
	app, _ = updateApp(app, tea.BackgroundColorMsg{Color: color.White})
	if after := app.modalTextarea.Styles().Focused.CursorLine.GetBackground(); sameColor(before, after) {
		t.Fatal("background probe did not update the editor styles")
	}
	if terminalIsDark {
		t.Fatal("terminalIsDark is still true after a light background probe")
	}
}

func TestReadOnlyViewer(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.md")
	content := "# Notes\n\n- [ ] Confirm this change\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	dataRoot := filepath.Join(root, "state")
	app := NewApp(path, AppConfig{ReadOnly: true, Session: &review.Session{Dir: dataRoot}})
	editorMessage(&app, app.loadDocuments()())
	editorMessage(&app, tea.WindowSizeMsg{Width: 100, Height: 30})
	if app.session != nil || app.err != nil {
		t.Fatalf("read-only initialization: %v, %v", app.session, app.err)
	}
	for _, msg := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: 'f'}, {Code: 'e', Mod: tea.ModAlt}, {Code: tea.KeySpace}} {
		editorMessage(&app, msg)
		if app.modal != noModal || len(app.tab().state.Comments) != 0 {
			t.Fatalf("read-only key opened editor: %v", msg)
		}
	}
	if app.toggleForm(3) {
		t.Fatal("read-only form was changed")
	}
	if err := app.SaveUnsubmittedDraft(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dataRoot); !os.IsNotExist(err) {
		t.Fatalf("session storage exists: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || string(saved) != content {
		t.Fatalf("source changed: %q, %v", saved, err)
	}
	app.locationError = ""
	plain := ansi.Strip(app.View().Content)
	header, _, _ := strings.Cut(plain, "\n")
	if strings.Contains(header, "document") || strings.Contains(plain, "✏\ufe0e") || strings.Contains(plain, "▶\ufe0e") || !strings.Contains(header, "Close ") || strings.Contains(header, "Submit ") {
		t.Fatalf("missing read-only UI: %s", plain)
	}
	if footer := ansi.Strip(app.renderFooter()); !strings.Contains(footer, "Images") || strings.Contains(footer, "s/t file/outline") {
		t.Fatalf("incorrect view footer controls: %s", footer)
	}
	app.tab().selecting = true
	footer := ansi.Strip(app.renderFooter())
	if !strings.Contains(footer, "Lines") || !strings.Contains(footer, "ESC cancel") || strings.Contains(footer, "comment selection") {
		t.Fatalf("incorrect view footer during line selection: %s", footer)
	}
	app.tab().selecting = false
	editorMessage(&app, tea.KeyPressMsg{Code: '/'})
	if !app.isearch.active {
		t.Fatal("read-only search unavailable")
	}
	editorMessage(&app, tea.KeyPressMsg{Code: tea.KeyEscape})
	rect, ok := app.finishButtonRect()
	if !ok {
		t.Fatal("Close button missing")
	}
	_, cmd := clickMouseCmd(app, rect.left, rect.top)
	if !isQuit(cmd) {
		t.Fatal("Close did not quit the viewer")
	}
	_, cmd = pressKeyCmd(app, 'q')
	if !isQuit(cmd) {
		t.Fatal("q did not quit the viewer")
	}
}

func TestProjectBranchLabels(t *testing.T) {
	for _, branch := range []string{"", "feature/sidebar", "HEAD", "feature/界e\u0301"} {
		t.Run(branch, func(t *testing.T) {
			app := NewApp("main.go", AppConfig{Project: "sample", Branch: branch, Topic: "Review"})
			app.syncFileTree()
			bar := ansi.Strip(app.renderReviewBar())
			root := ansi.Strip(app.treeRowText(0))
			wantRoot := "sample/"
			if branch != "" && branch != "HEAD" {
				wantRoot += " (" + branch + ")"
				if strings.Contains(bar, "⎇ "+branch) {
					t.Fatalf("branch should only appear in the file row: %q", bar)
				}
			}
			if !strings.Contains(bar, "▱ sample ") || !strings.Contains(bar, "◇ Review") || !strings.HasSuffix(root, wantRoot) {
				t.Fatalf("branch label: header %q, tree %q", bar, root)
			}
			for _, width := range []int{30, 60, 100} {
				app.width = width
				for _, line := range strings.Split(app.renderReviewBar(), "\n") {
					if lipgloss.Width(line) > width {
						t.Fatalf("header exceeds width %d: %q", width, line)
					}
				}
			}
		})
	}
}

func TestProjectBranchDoesNotRepeatTopic(t *testing.T) {
	app := NewApp("main.go", AppConfig{Project: "sample", Branch: "main", Topic: "main"})
	if bar := ansi.Strip(app.renderReviewBar()); strings.Count(bar, "main") != 1 {
		t.Fatalf("branch repeated as topic: %q", bar)
	}
}

func TestReviewLabelsWrap(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		app := setupAppWithDoc(t, "line\n")
		app.project, app.branch, app.topic = "sample", "feature/sidebar", "Topic"
		app.staged = true
		app.readOnly = readOnly
		for _, width := range []int{40, 60, 160} {
			app.width = width
			lines := strings.Split(ansi.Strip(app.renderReviewBar()), "\n")
			button := "Submit"
			if readOnly {
				button = "Close"
			}
			found := false
			for _, line := range lines {
				if strings.Contains(line, button) {
					found = true
					if !strings.HasSuffix(strings.TrimRight(line, " "), button) || lipgloss.Width(line) != width {
						t.Fatalf("buttons are not right aligned at width %d: %q", width, line)
					}
				}
			}
			if !found {
				t.Fatalf("button missing at width %d: %q", width, lines)
			}
			bar := strings.Join(lines, "\n")
			topic, scope := strings.Index(bar, "◇ Topic"), strings.Index(bar, "▣ staged")
			if topic < 0 || scope <= topic {
				t.Fatalf("width %d: diff scope missing after the topic: %q", width, lines)
			}
			round := "Round 1"
			if width <= 60 {
				round = "R1"
			}
			if !strings.Contains(bar, round) {
				t.Fatalf("width %d: missing %q: %q", width, round, lines)
			}
			if (width >= 60) != (len(lines) == 1) {
				t.Fatalf("width %d: unexpected row count: %q", width, lines)
			}
		}
	}
}

func TestReviewButtonsStayRightOnSecondLine(t *testing.T) {
	app := NewCodeReviewApp(nil, "", AppConfig{Project: strings.Repeat("project", 6), Branch: "feature/sidebar"})
	app.width = 65
	lines := strings.Split(ansi.Strip(app.renderReviewBar()), "\n")
	if len(lines) != 2 || !strings.HasSuffix(strings.TrimRight(lines[1], " "), "Submit") || lipgloss.Width(lines[1]) != app.width {
		t.Fatalf("second-line buttons are not right aligned: %q", lines)
	}
	if !strings.Contains(lines[0], app.project+" ›") {
		t.Fatalf("missing plain project divider: %q", lines[0])
	}
}
