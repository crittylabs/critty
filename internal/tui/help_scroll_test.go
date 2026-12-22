package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/config"
)

func TestHelpFromCommentEditorPreservesDraft(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.openFileComment()
	app.modalTextarea.SetValue("Draft comment")
	app.modalTextarea.CursorStart()
	app = pressAltKey(app, '?')
	if !strings.Contains(ansi.Strip(app.View().Content), "Keyboard Help") {
		t.Fatal("M-? did not open Help from a comment editor")
	}
	app = pressKey(app, 'q')
	if app.modal != fileCommentModal || app.modalTextarea.Value() != "Draft comment" || app.modalTextarea.Column() != 0 || !app.modalTextarea.Focused() {
		t.Fatal("closing Help did not restore the comment editor and its draft")
	}
}

func TestDialogHelpFooter(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{true, false} {
		initAdaptiveStyles(dark)
		app := setupPrivateAppWithDoc(t, "source\n")
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
		app.openFileComment()
		app.modalTextarea.SetValue("Draft comment")
		for _, modal := range []modalType{fileCommentModal, discardChangesModal} {
			if modal == discardChangesModal {
				app = pressKey(app, tea.KeyEscape)
			}
			screen, layout := app.renderReviewScreen()
			if len(layout.footerKeys) == 0 || layout.footerKeys[0].key.String() != "alt+?" {
				t.Fatal("missing clickable Help guide")
			}
			rect := layout.footerKeys[0].rect
			_, want := renderedCells(app.renderFooter())
			_, got := renderedCells(strings.Split(screen, "\n")[rect.top])
			for i := range len("M-?") {
				if !sameColor(got[i].Fg, want[i].Fg) || !sameColor(got[i].Bg, want[i].Bg) {
					t.Fatalf("Help guide dimmed (dark=%t, modal=%v)", dark, modal)
				}
			}
			app = clickMouse(app, rect.left, rect.top)
			if app.dialogHelp == nil {
				t.Fatal("clicking the Help guide did not open Help")
			}
			app = pressAltKey(app, '?')
			if app.dialogHelp != nil || app.modal != modal || app.modalTextarea.Value() != "Draft comment" {
				t.Fatal("Help did not return to the original dialog")
			}
		}
	}
}

func TestHelpOverDialogSearchAndResize(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.openFileComment()
	app.modalTextarea.SetValue("Draft query")
	app.startEditorSearch()
	app = typeSearch(app, "query")
	app = pressAltKey(app, '?')
	app = pressKey(app, '/')
	app, _ = updateApp(app, tea.PasteMsg{Content: "paste"})
	if app.dialogHelp == nil || !app.dialogHelp.search.active || !app.dialogHelp.search.found || app.View().Cursor == nil {
		t.Fatal("Help search was not active over the editor search")
	}
	app = pressAltKey(app, 'e')
	help := app.dialogHelp
	help.clipboardID++
	app, _ = updateApp(app, helpLineEditorPasteMsg{overlay: help, paste: lineEditorPasteMsg{id: help.clipboardID, text: " extra"}})
	if !strings.Contains(help.searchInput.Value(), "extra") || app.modalTextarea.Value() != "Draft query" {
		t.Fatal("Help clipboard text reached the wrong editor")
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 20})
	app = pressAltKey(app, '?')
	if app.dialogHelp != nil || app.modal != fileCommentModal || !app.isearch.active || app.isearch.query != "query" || app.modalTextarea.Value() != "Draft query" {
		t.Fatal("Help did not restore the editor search after resizing")
	}
	app, _ = updateApp(app, helpLineEditorPasteMsg{overlay: help, paste: lineEditorPasteMsg{id: help.clipboardID, text: "late"}})
	if app.modalTextarea.Value() != "Draft query" || app.isearch.query != "query" {
		t.Fatal("late Help clipboard result reached the original editor")
	}
}

func TestHelpOverDialogs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		open func(*AppModel)
		want modalType
	}{
		{"go to line", func(m *AppModel) { m.openGotoLine(); m.lineInput.paste("12") }, gotoLineModal},
		{"file picker", func(m *AppModel) { m.openFileSelect() }, fileSelectModal},
		{"submit", func(m *AppModel) { m.openFinishModal(); m.modalTextarea.SetValue("Overall draft") }, finishModal},
		{"discard confirmation", func(m *AppModel) {
			m.openFileComment()
			m.modalTextarea.SetValue("Draft")
			m.handleTextModal(tea.KeyPressMsg{Code: tea.KeyEscape})
		}, discardChangesModal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			if tc.want == fileSelectModal {
				app = newFileSelectApp()
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			}
			tc.open(&app)
			if app.modal != tc.want {
				t.Fatalf("dialog=%v want %v", app.modal, tc.want)
			}
			focus, draft, line := app.modalFocus, app.modalTextarea.Value(), app.lineInput.Value()
			app = pressAltKey(app, '?')
			if app.dialogHelp == nil || !strings.Contains(ansi.Strip(app.View().Content), "Keyboard Help") {
				t.Fatal("Help not shown")
			}
			h := app.dialogHelp.model(app)
			_, regions := h.renderWithModalLayout(app.helpBackground().Content)
			for _, region := range regions {
				if region.action.close {
					app = clickMouse(app, region.rect.left, region.rect.top)
					break
				}
			}
			if app.dialogHelp != nil || app.modal != tc.want || app.modalFocus != focus || app.modalTextarea.Value() != draft || app.lineInput.Value() != line {
				t.Fatal("Help close did not restore the original dialog")
			}
		})
	}
}

func TestHelpOverTrustPrompt(t *testing.T) {
	p := &trustPrompt{root: "/project", decision: config.Unknown, size: tea.WindowSizeMsg{Width: 100, Height: 30}}
	p.Update(tea.KeyPressMsg{Code: '?', Mod: tea.ModAlt})
	if p.help == nil || !strings.Contains(ansi.Strip(p.View().Content), "Keyboard Help") {
		t.Fatal("Help not shown in startup trust prompt")
	}
	p.Update(tea.KeyPressMsg{Code: 'y'})
	if p.decision != config.Unknown {
		t.Fatal("Help input changed the trust decision")
	}
	p.Update(tea.KeyPressMsg{Code: '?', Mod: tea.ModAlt})
	if p.help != nil || !strings.Contains(ansi.Strip(p.View().Content), "Trust this project?") {
		t.Fatal("Help did not return to the startup trust prompt")
	}
}

func TestHelpOverTrustDialogAndLightbox(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app.setProjectAccess(root, config.Untrusted)
	t.Cleanup(app.access.cancel)
	app.openTrustDialog()
	prompt := app.trustDialog
	app = pressAltKey(app, '?')
	if app.dialogHelp == nil || !strings.Contains(ansi.Strip(app.View().Content), "Keyboard Help") {
		t.Fatal("Help not shown over trust dialog")
	}
	app = pressKey(app, 'y')
	app = pressKey(app, tea.KeyEscape)
	if app.dialogHelp != nil || app.trustDialog != prompt || app.access.trusted {
		t.Fatal("Help changed the trust dialog or decision")
	}
	app.trustDialog = nil
	app.access = nil
	app.images.enabled = true
	app.openLightbox(imageTarget{path: "photo.png"}, nil)
	app = loadLightbox(app, 42, 80, 60)
	app.lightbox.zoom = 175
	app = pressAltKey(app, '?')
	if app.dialogHelp == nil || !strings.Contains(ansi.Strip(app.View().Content), "Keyboard Help") {
		t.Fatal("Help not shown over lightbox")
	}
	app = pressAltKey(app, '?')
	if app.dialogHelp != nil || app.modal != lightboxModal || app.lightbox.zoom != 175 || app.lightbox.target.path != "photo.png" {
		t.Fatal("Help changed the lightbox")
	}
}

func TestHelpISearch(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 3)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 20})
	app = pressAltKey(app, '?')
	clickControl := func(action isearchMouseAction) {
		t.Helper()
		for _, hit := range app.modalMouseRegions() {
			if hit.action.search == action {
				app = clickMouse(app, hit.rect.left, hit.rect.top)
				return
			}
		}
		t.Fatalf("missing search control %d", action)
	}
	clickControl(isearchStart)
	app, _ = updateApp(app, tea.PasteMsg{Content: "query"})
	view := app.View()
	if !app.isearch.found || app.isearch.count < 2 || app.helpOffset == 0 || view.Cursor == nil ||
		!strings.Contains(ansi.Strip(view.Content), "I-search: query") {
		t.Fatalf("missing help matches, scroll or prompt:\n%s", ansi.Strip(view.Content))
	}
	first := app.isearch.match
	clickControl(isearchNext)
	if !first.before(app.isearch.match) {
		t.Fatal("Next did not advance the help match")
	}
	app = ctrlKey(app, 'r')
	if app.isearch.match != first {
		t.Fatal("reverse search did not return to the same occurrence")
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 48, Height: 15})
	if !app.isearch.found || app.View().Cursor == nil {
		t.Fatalf("resize: found=%t cursor=%v\n%s", app.isearch.found, app.View().Cursor, ansi.Strip(app.View().Content))
	}
	app = pressKey(app, tea.KeyEscape)
	if app.modal != helpModal || app.helpOffset != 0 || app.isearch.active {
		t.Fatal("cancel did not return to the original help page")
	}
	app = pressKey(app, tea.KeyEnd)
	app = pressKey(app, '?')
	app = typeSearch(app, "query")
	if app.isearch.forward || !app.isearch.found {
		t.Fatal("backward search did not find the help entry")
	}
	clickControl(isearchKeep)
	if app.isearch.active || app.modal != helpModal || app.helpOffset == 0 {
		t.Fatal("Keep did not leave Help at the result")
	}
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'q', Text: "q"})
	assertCursor(t, app, 3)
	if app.modal != noModal || cmd != nil {
		t.Fatal("could not return to the file")
	}
}

func TestHelpKeycapsSeparateSlashKeysFromSeparators(t *testing.T) {
	group := helpGroup{title: "Keys", items: []helpItem{{keys: "C-//M-_ · //? (example)", desc: "description"}}, width: 60}
	row := strings.Split(group.render(&searchLayout{}, "", false), "\n")[1]
	glyphs, cells := renderedCells(row)
	const hints = "C-//M-_ · //? (example)"
	if !strings.HasPrefix(string(glyphs), hints) {
		t.Fatalf("help row = %q, want prefix %q", glyphs, hints)
	}
	for i, r := range "*** ***   * *" {
		// A slash that is part of a shortcut has the same fill as its key.
		if got := sameColor(cells[i].Bg, keyLabelStyle().GetBackground()); got != (r == '*') {
			t.Errorf("cell %d (%q) has background %v", i, glyphs[i], cells[i].Bg)
		}
	}
	if cells[len([]rune(hints))].Bg != nil || cells[len([]rune("C-//M-_ · //? ("))].Bg != nil {
		t.Fatal("keycap background extended into alignment padding or context")
	}
}

func TestHelpSearchAcrossWrappedDescription(t *testing.T) {
	app := newISearchApp(t, 1)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 22})
	app = pressAltKey(app, '?')
	app = ctrlKey(app, 's')
	const phrase = "move by character in caret mode or scroll table/formula horizontally"
	app, _ = updateApp(app, tea.PasteMsg{Content: phrase})
	s := &app.isearch
	if !s.found || s.count != 1 {
		t.Fatalf("wrapped description has %d matches", s.count)
	}
	var highlighted strings.Builder
	rows := 0
	for i, line := range s.layout.rows {
		plain := ansi.Strip(line)
		for _, hit := range s.layout.hits[i] {
			highlighted.WriteString(plain[hit.start:hit.end])
		}
		if len(s.layout.hits[i]) > 0 {
			rows++
		}
	}
	if rows < 2 || strings.ReplaceAll(highlighted.String(), " ", "") != strings.ReplaceAll(phrase, " ", "") {
		t.Fatalf("highlighted %q on %d rows", highlighted.String(), rows)
	}
}

func helpScrollControls(app AppModel) (thumbRow, controls int) {
	screen, layout := app.renderReviewScreen()
	rows := strings.Split(ansi.Strip(screen), "\n")
	thumbRow = -1
	for _, region := range layout.modalRegions {
		if region.action.scrollable {
			controls++
		}
		if !region.action.dialog {
			continue
		}
		x := region.rect.right - 1
		for y := region.rect.top + 1; y < min(region.rect.bottom-1, len(rows)); y++ {
			if ansi.Cut(rows[y], x, x+1) == scrollThumbGlyph {
				thumbRow = y
				break
			}
		}
	}
	return thumbRow, controls
}

func TestHelpScrollControlsOnlyOnOverflow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		readOnly bool
		overflow tea.WindowSizeMsg
	}{
		{"view", true, tea.WindowSizeMsg{Width: 40, Height: 12}},
		{"review", false, tea.WindowSizeMsg{Width: 80, Height: 24}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "text\n")
			app.readOnly = tc.readOnly
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 24})
			app = pressAltKey(app, '?')
			width := app.modalInnerWidth()
			header, _ := app.helpHeader(width)
			footer, _ := app.helpFooter(width, 0, 0)
			height := modalStyle.GetVerticalFrameSize() + lipgloss.Height(header) + len(app.helpRows()) + lipgloss.Height(footer)
			fit := tea.WindowSizeMsg{Width: app.width, Height: height}
			app, _ = updateApp(app, fit)
			checkControls := func(want int) {
				t.Helper()
				thumb, controls := helpScrollControls(app)
				if visible := thumb >= 0; visible != (want > 0) || controls != want {
					t.Fatalf("scroll thumb visible=%t, controls=%d, want visible=%t, controls=%d", visible, controls, want > 0, want)
				}
			}
			app = pressKey(app, tea.KeyEnd)
			checkControls(0)
			if app.helpOffset != 0 {
				t.Fatalf("End moved when Help fits: %d", app.helpOffset)
			}
			app, _ = updateApp(app, tc.overflow)
			app = pressKey(app, tea.KeyEnd)
			checkControls(2)
			if app.helpOffset == 0 {
				t.Fatal("End did not move when Help overflows")
			}
			app, _ = updateApp(app, fit)
			checkControls(0)
		})
	}
}

func TestHelpNavigationAndPosition(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 3)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	app = pressAltKey(app, '?')
	page, last := app.helpScrollBounds()
	top, _ := helpScrollControls(app)
	if top < 0 {
		t.Fatal("missing scroll thumb")
	}
	app = ctrlKey(app, 'v')
	if app.helpOffset != page-2 {
		t.Fatalf("page down reached %d for a %d-row page", app.helpOffset, page)
	}
	app = pressAltKey(app, 'v')
	app = ctrlKey(app, 'd')
	app = ctrlKey(app, 'n')
	if app.helpOffset != page/2+1 {
		t.Fatalf("half page and one line reached %d", app.helpOffset)
	}
	app = ctrlKey(app, 'p')
	app = ctrlKey(app, 'u')
	if app.helpOffset != 0 {
		t.Fatal("reverse movements did not return to the top")
	}
	for _, key := range []tea.KeyPressMsg{{Code: 'G'}, {Code: '>', Text: ">"}, {Code: '.', Mod: tea.ModAlt | tea.ModShift}} {
		app, _ = updateApp(app, key)
		if app.helpOffset != last {
			t.Fatalf("%s reached %d, want last offset %d", key.String(), app.helpOffset, last)
		}
		if thumb, _ := helpScrollControls(app); thumb <= top {
			t.Fatal("scroll thumb did not move down")
		}
		app = pressAltKey(app, '<')
		if app.helpOffset != 0 {
			t.Fatal("Meta+< did not return to the top")
		}
	}
	assertCursor(t, app, 3)
}

func TestHelpWheelAtLimitReusesFrame(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 3)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	app = pressAltKey(app, '?')
	app = pressKey(app, tea.KeyEnd)
	_, last := app.helpScrollBounds()
	if last == 0 {
		t.Fatal("test requires scrollable Help")
	}

	app = wheelMouse(app, 20, 10, tea.MouseWheelDown)
	bottom := app.View().Content
	frame := app.wheelFrame
	if frame == nil || !frame.ready {
		t.Fatal("Help did not cache the rendered wheel frame")
	}
	app = wheelMouse(app, 20, 10, tea.MouseWheelDown)
	if app.helpOffset != last || app.wheelFrame != frame || !frame.ready {
		t.Fatal("wheel input at the limit invalidated the frame")
	}

	app = wheelMouse(app, 20, 10, tea.MouseWheelUp)
	if app.helpOffset != last-3 || app.View().Content == bottom {
		t.Fatal("reversing direction did not scroll and redraw Help")
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 200})
	if thumb, _ := helpScrollControls(app); app.wheelFrame != nil || thumb >= 0 {
		t.Fatal("Help resize retained the old wheel frame or scrollbar")
	}
}

// The search prompt is the dialog's echo, so it sits on the last row inside
// the frame and the dialog keeps its place.
func TestHelpSearchPromptOnLastRow(t *testing.T) {
	t.Parallel()
	app := newISearchApp(t, 1)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app = pressAltKey(app, '?')
	frame := func() (top, bottom int, last string) {
		rows := strings.Split(ansi.Strip(renderDialog(app)), "\n")
		for i, row := range rows {
			switch {
			case strings.Contains(row, "╭"):
				top = i
			case strings.Contains(row, "╰"):
				bottom, last = i, rows[i-1]
			}
		}
		return top, bottom, last
	}
	top, bottom, _ := frame()
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "move"})
	searchTop, searchBottom, last := frame()
	if searchTop != top || searchBottom != bottom || !strings.Contains(last, "I-search: move") {
		t.Fatalf("frame rows %d-%d became %d-%d; last row %q", top, bottom, searchTop, searchBottom, last)
	}
}
