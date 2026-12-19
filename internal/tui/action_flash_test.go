package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
)

func TestActionFlashForCopyButton(t *testing.T) {
	for _, input := range []string{"mouse", "keyboard"} {
		t.Run(input, func(t *testing.T) {
			app := newViewNavigationApp(t, "```sh\nprintf hello\n```\n")
			symbols := icons.Set(input == "keyboard")
			app.icons, app.tab().symbols = symbols, symbols
			app.rebuildContent()
			button := app.contentLayout.codeCopyButtons[0]
			x, y := contentScreenPoint(app, button.rect.left, button.rect.top)
			var msg tea.Msg = tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt}
			if input == "mouse" {
				msg = tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
			}
			screen := app.View().Content
			app = applyActionFlashInput(app, msg)
			if app.killRing.current() != "printf hello\n" || app.actionFlash == nil {
				t.Fatal("Copy did not copy the code and flash its button")
			}
			flash := app.actionFlash
			if ansi.Strip(app.View().Content) != ansi.Strip(screen) {
				t.Fatal("action feedback changed the visible text")
			}
			assertActionFlashCell(t, app, x+1, y)
			left, top, _, _ := app.contentBounds()
			assertCopyFlashCell(t, app, left+app.contentLayout.gutter, top+1, true)
			assertCopyFlashCell(t, app, left+app.contentLayout.gutter, top+2, false)
			before := terminalRowCells(strings.Split(screen, "\n")[y], 0)
			after := terminalRowCells(strings.Split(app.View().Content, "\n")[y], 0)
			for _, edge := range []int{x, x + button.rect.right - button.rect.left - 1} {
				if !icons.IsTabEdge(after[edge].Content) || !sameColor(after[edge].Style.Fg, headerSelection) {
					t.Fatalf("button cap at %d did not pick up the highlight fill", edge)
				}
				bg := fenceCellBackground(before[edge].Style)
				if after[edge].Style.Bg != nil || bg != nil {
					if !sameColor(after[edge].Style.Bg, bg) {
						t.Fatalf("button cap at %d changed the surrounding background", edge)
					}
				}
			}
			app = applyActionFlashInput(app, actionFlashExpiredMsg{&actionFlash{}})
			if app.actionFlash != flash {
				t.Fatal("old timer cleared the current flash")
			}
			app = applyActionFlashInput(app, actionFlashExpiredMsg{flash})
			if app.actionFlash != nil || app.View().Content == flash.frame {
				t.Fatal("expired flash was still visible")
			}
		})
	}
}

func TestActionFlashForLinkActivation(t *testing.T) {
	app := newViewNavigationApp(t, "[Jump](#destination) adjacent text\n\n# Destination\n")
	left, top, _, _ := app.contentBounds()
	click := tea.MouseClickMsg{X: left + app.sourceGutterWidth(), Y: top, Button: tea.MouseLeft}
	app = applyActionFlashInput(app, click)
	if app.actionFlash != nil {
		t.Fatal("pressing a link began feedback before a release could distinguish selection")
	}
	app = applyActionFlashInput(app, tea.MouseReleaseMsg(click))
	if app.actionFlash == nil {
		t.Fatal("link release did not flash")
	}
	assertActionFlashCell(t, app, click.X, click.Y)
	row := strings.Split(app.View().Content, "\n")[top]
	cells := terminalRowCells(row, 0)
	if sameColor(cells[click.X].Style.Bg, cells[click.X+5].Style.Bg) {
		t.Fatal("feedback extended beyond the activated link")
	}
}

func TestActionFlashIncludesSubmitCap(t *testing.T) {
	for _, input := range []string{"keyboard", "mouse"} {
		t.Run(input, func(t *testing.T) {
			app, _ := formTestApp(t)
			app.icons = icons.Nerd
			before, layout := app.renderReviewScreen()
			rect := layout.rect(buttonFinish)
			x, y := rect.left, rect.top
			cap := terminalRowCells(strings.Split(before, "\n")[y], 0)[x]
			if !layout.has(buttonFinish) || cap.Content != icons.Nerd.Edge(icons.TabLeft) {
				t.Fatal("Submit did not include its leading cap")
			}
			var msg tea.Msg = tea.KeyPressMsg{Code: 'q'}
			if input == "mouse" {
				msg = tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
			}
			app = applyActionFlashInput(app, msg)
			if app.modal != finishModal || app.actionFlash == nil {
				t.Fatal("Submit did not open with activation feedback")
			}
			flash := terminalRowCells(strings.Split(app.actionFlash.frame, "\n")[y], 0)[x]
			if !sameColor(flash.Style.Fg, headerSelection) || !sameColor(flash.Style.Bg, cap.Style.Bg) {
				t.Fatalf("Submit cap style = %+v, want highlight ink over the original background", flash.Style)
			}
			assertActionFlashCell(t, app, x+1, y)
		})
	}
}

func TestActionFlashOnEmptyReview(t *testing.T) {
	app, _ := formTestApp(t)
	app.tabs = nil
	_, layout := app.renderReviewScreen()
	if !layout.has(buttonFinish) {
		t.Fatal("empty review did not place Submit")
	}
	rect := layout.rect(buttonFinish)
	app = applyActionFlashInput(app, tea.MouseClickMsg{X: rect.right - 1, Y: rect.top, Button: tea.MouseLeft})
	if app.modal != finishModal || app.actionFlash == nil {
		t.Fatal("Submit on an empty review did not open with activation feedback")
	}
}

func TestActionFlashForISearchKeep(t *testing.T) {
	for _, editor := range []bool{false, true} {
		app := newISearchApp(t, 1)
		if editor {
			app.modal = fileCommentModal
			app.modalTextarea.Focus()
			app.modalTextarea.SetValue("Sample")
			app = ctrlKey(app, 'r')
		} else {
			app = ctrlKey(app, 's')
		}
		_, layout := app.renderReviewScreen()
		var keep mouseRect
		for _, region := range layout.isearchRegions {
			if region.action == isearchKeep {
				keep = region.rect
			}
		}
		for _, region := range layout.modalRegions {
			if region.action.search == isearchKeep {
				keep = region.rect
			}
		}
		if keep.right <= keep.left {
			t.Fatalf("editor=%v: no search Keep button", editor)
		}
		x, y := keep.left+1, keep.top
		app = applyActionFlashInput(app, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if app.isearch.active || app.actionFlash == nil {
			t.Fatalf("editor=%v: Keep did not exit with activation feedback", editor)
		}
		assertActionFlashCell(t, app, x, y)
	}
}

func applyActionFlashInput(app AppModel, msg tea.Msg) AppModel {
	model, _ := app.Update(msg)
	if app, ok := model.(*AppModel); ok {
		return *app
	}
	return model.(AppModel)
}

func assertActionFlashCell(t *testing.T, app AppModel, x, y int) {
	t.Helper()
	row := strings.Split(app.View().Content, "\n")[y]
	got := terminalRowCells(row, 0)[x].Style.Bg
	if !sameColor(got, headerSelection) {
		t.Fatalf("cell (%d, %d) background = %v, want action feedback %v", x, y, got, headerSelection)
	}
}

func assertCopyFlashCell(t *testing.T, app AppModel, x, y int, want bool) {
	t.Helper()
	cell := terminalRowCells(strings.Split(app.View().Content, "\n")[y], 0)[x]
	style := copyFlashStyle()
	got := sameColor(cell.Style.Bg, style.GetBackground())
	if got != want || want && !sameColor(cell.Style.Fg, style.GetForeground()) {
		t.Fatalf("copy feedback at (%d, %d) for %q = %+v, want active %t", x, y, cell.Content, cell.Style, want)
	}
}

func TestCopyFlashSourceRange(t *testing.T) {
	for _, selected := range []bool{false, true} {
		app := newViewNavigationApp(t, "first\nsecond\nthird\n")
		if selected {
			app.tab().selecting = true
			app.tab().selectAnchor = 1
			app.tab().cursorLine = 2
			app.rebuildContent()
		}
		left, top, _, _ := app.contentBounds()
		x := left + app.contentLayout.gutter
		app = applyActionFlashInput(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
		assertCopyFlashCell(t, app, x, top, true)
		assertCopyFlashCell(t, app, x, top+1, selected)
		assertCopyFlashCell(t, app, x, top+2, false)
		assertCopyFlashCell(t, app, x-2, top, false)
	}
}

func TestCopyFlashLinkNavigation(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		app := newViewNavigationApp(t, "[Label](https://example.org) nearby\n\nnext\n")
		app = applyActionFlashInput(app, tea.KeyPressMsg{Code: 'L', Text: "L"})
		_, layout := app.renderReviewScreen()
		left, top, _, _ := app.contentBounds()
		x := left + app.contentLayout.gutter
		for _, destination := range []bool{true, false} {
			mod := tea.ModAlt
			if !destination {
				mod |= tea.ModShift
			}
			var msg tea.Msg = tea.KeyPressMsg{Code: 'w', Mod: mod}
			if mouse {
				for _, region := range layout.footerKeys {
					if region.key.String() == msg.(tea.KeyPressMsg).String() {
						msg = tea.MouseClickMsg{X: region.rect.left, Y: region.rect.top, Button: tea.MouseLeft}
						break
					}
				}
				if _, ok := msg.(tea.MouseClickMsg); !ok {
					t.Fatal("missing link copy button")
				}
			}
			app = applyActionFlashInput(app, msg)
			assertCopyFlashCell(t, app, x, top, !destination)
			assertCopyFlashCell(t, app, x+6, top, false)
			assertCopyFlashCell(t, app, layout.linkTip.left, layout.linkTip.top, destination)
			assertCopyFlashCell(t, app, layout.linkTip.left-2, layout.linkTip.top, false)
		}
	}
}

func TestCopyFlashFileReference(t *testing.T) {
	app := newViewNavigationApp(t, "first\nsecond\n")
	app.tab().path = "dir/start.md"
	if app.hideLineNumbers {
		app.toggleLineNumbers()
	}
	left, top, _, _ := app.contentBounds()
	item := app.tabBarItems()[0]
	app = applyActionFlashInput(app, tea.KeyPressMsg{Code: '@', Text: "@"})
	if !strings.Contains(ansi.Strip(item.text), "/start.md") {
		t.Fatalf("test tab has no directory: %q", item.text)
	}
	for x := item.left + 1; x < item.left+item.width-1; x++ {
		assertCopyFlashCell(t, app, x, app.headerHeight(), true)
	}
	assertCopyFlashCell(t, app, left+app.contentLayout.gutter-2, top, true)
	for x := left; x < left+app.contentLayout.gutter-2; x++ {
		cell := terminalRowCells(strings.Split(app.View().Content, "\n")[top], 0)[x]
		if !sameColor(cell.Style.Bg, copyFlashStyle().GetBackground()) {
			t.Fatalf("line number padding at %d did not flash", x)
		}
	}
	assertCopyFlashCell(t, app, left+app.contentLayout.gutter-1, top, false)
	assertCopyFlashCell(t, app, left+app.contentLayout.gutter, top, false)
	assertCopyFlashCell(t, app, left+app.contentLayout.gutter-2, top+1, false)
}

func TestCopyFlashFileReferenceRange(t *testing.T) {
	app := newViewNavigationApp(t, "first\nsecond\nthird\nfourth\n")
	if app.hideLineNumbers {
		app.toggleLineNumbers()
	}
	app = pressKey(app, 'v')
	app = pressKey(app, 'j')
	app = pressKey(app, 'j')
	left, top, _, _ := app.contentBounds()
	app = applyActionFlashInput(app, tea.KeyPressMsg{Code: '@', Text: "@"})
	if want := "@" + escapeReferencePath(app.tab().path) + "#L1-L3"; app.killRing.current() != want {
		t.Fatalf("copied %q, want %q", app.killRing.current(), want)
	}
	for row := 0; row < 4; row++ {
		assertCopyFlashCell(t, app, left+app.contentLayout.gutter-2, top+row, row < 3)
		assertCopyFlashCell(t, app, left+app.contentLayout.gutter, top+row, false)
	}
}

func TestCopyFlashSelectedText(t *testing.T) {
	app := newViewNavigationApp(t, "before selected after\n")
	left, top, _, _ := app.contentBounds()
	x := left + app.contentLayout.gutter
	app = applyActionFlashInput(app, tea.MouseClickMsg{X: x + 7, Y: top, Button: tea.MouseLeft})
	app = applyActionFlashInput(app, tea.MouseMotionMsg{X: x + 15, Y: top, Button: tea.MouseLeft})
	app = applyActionFlashInput(app, tea.MouseReleaseMsg{X: x + 15, Y: top, Button: tea.MouseLeft})
	app = applyActionFlashInput(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	if app.killRing.current() != "selected" {
		t.Fatalf("copied %q", app.killRing.current())
	}
	assertCopyFlashCell(t, app, x+6, top, false)
	assertCopyFlashCell(t, app, x+7, top, true)
	assertCopyFlashCell(t, app, x+14, top, true)
	assertCopyFlashCell(t, app, x+15, top, false)
}
