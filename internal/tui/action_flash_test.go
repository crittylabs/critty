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
