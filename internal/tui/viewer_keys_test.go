package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestViewerSelectionAndLineKeys(t *testing.T) {
	t.Parallel()
	for _, readOnly := range []bool{false, true} {
		for _, toggle := range []tea.KeyPressMsg{
			{Code: tea.KeySpace, Mod: tea.ModCtrl},
			{Code: '@', Mod: tea.ModCtrl},
			{Code: '@', BaseCode: '2', Mod: tea.ModCtrl | tea.ModShift},
		} {
			t.Run(fmt.Sprintf("view=%v/%s", readOnly, toggle.String()), func(t *testing.T) {
				app := setupPrivateAppWithDoc(t, "first\n**second**\nthird\n")
				app.readOnly = readOnly
				app.tab().cursorLine = 1
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
				app = ctrlKey(app, 'n')
				if app.tab().cursorLine != 2 {
					t.Fatal("C-n did not move to the next line")
				}
				app, _ = updateApp(app, toggle)
				if !app.tab().selecting || app.tab().selectAnchor != 2 {
					t.Fatal("selection toggle did not anchor the current line")
				}
				app = ctrlKey(app, 'n')
				app = ctrlKey(app, 'p')
				if app.tab().cursorLine != 2 || !app.tab().selecting {
					t.Fatal("C-p did not retain line selection")
				}
				app = ctrlKey(app, 'n')
				app, cmd := pressKeyCmd(app, 'Y')
				assertCopiedText(t, app, cmd, "**second**\nthird")
				app, _ = updateApp(app, toggle)
				if app.tab().selecting || app.tab().cursorLine != 3 {
					t.Fatal("selection toggle did not retain the cursor when cancelling")
				}
			})
		}
	}
}

func TestCancelRangeSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		start func(AppModel) AppModel
	}{
		{"lines", func(app AppModel) AppModel {
			app.readOnly = true
			app = ctrlKey(app, tea.KeySpace)
			return ctrlKey(app, 'n')
		}},
		{"caret", func(app AppModel) AppModel {
			app = pressKey(app, tea.KeyF7)
			app = ctrlKey(app, tea.KeySpace)
			return ctrlKey(app, 'f')
		}},
		{"editor", func(app AppModel) AppModel {
			app = pressKey(app, 'f')
			app.modalTextarea.SetValue("draft")
			app = ctrlKey(app, 'a')
			app = ctrlKey(app, tea.KeySpace)
			return ctrlKey(app, 'f')
		}},
	} {
		for _, cancel := range []rune{'c', 'g'} {
			t.Run(fmt.Sprintf("%s/C-%c", tc.name, cancel), func(t *testing.T) {
				app := setupPrivateAppWithDoc(t, "first\nsecond\nthird")
				app.tab().cursorLine = 1
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
				app = tc.start(app)
				if !app.rangeSelecting() {
					t.Fatalf("selection did not start: %q", app.renderFooter())
				}
				modal, line := app.modal, app.tab().cursorLine
				caret, hasCaret := app.caretPoint()
				app, _ = updateApp(app, tea.KeyPressMsg{Code: cancel, Mod: tea.ModCtrl})
				// A dialog echoes the notice on its own last row.
				echo := app.renderFooter()
				if app.modal != noModal {
					echo = renderDialog(app)
				}
				if app.rangeSelecting() || app.modal != modal || app.tab().cursorLine != line ||
					!strings.Contains(echo, "Selection cleared") {
					t.Fatalf("cancel changed more than the selection: %q", echo)
				}
				if point, ok := app.caretPoint(); hasCaret && (!ok || point != caret) {
					t.Fatalf("caret moved from %v to %v", caret, point)
				}
			})
		}
	}
}

func TestCancelKeyClosesDialogWithoutSelection(t *testing.T) {
	t.Parallel()
	for _, cancel := range []rune{'c', 'g'} {
		t.Run(fmt.Sprintf("C-%c", cancel), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "first\nsecond")
			app = pressKey(app, 'f')
			if app.modal != fileCommentModal {
				t.Fatalf("expected file comment dialog, got %v", app.modal)
			}
			app = ctrlKey(app, cancel)
			if app.modal != noModal {
				t.Fatalf("dialog remained open: %v", app.modal)
			}
		})
	}
}

func TestTextareaPrefixCancellation(t *testing.T) {
	t.Parallel()
	app := newKillRingApp("draft")
	editorControl(&app, 'x')
	editorMessage(&app, tea.KeyPressMsg{Code: 'z', Text: "z"})
	if app.controlXPending || app.modalTextarea.Value() != "draft" || app.notice.text != "Undefined key: C-x z" {
		t.Fatal("undefined C-x sequence should report an error without inserting text")
	}
	editorControl(&app, 'x')
	editorControl(&app, 'g')
	if app.controlXPending || app.rangeSelecting() || app.modal != commentModal {
		t.Fatal("C-g should only cancel the pending prefix")
	}
	editorMessage(&app, tea.KeyPressMsg{Code: 'h', Text: "h"})
	if got := app.modalTextarea.Value(); got != "hdraft" {
		t.Fatalf("ordinary h after cancellation produced %q", got)
	}
	editorControl(&app, 'x')
	editorMessage(&app, tea.KeyPressMsg{Code: 'h', Text: "h"})
	if got := app.modalTextarea.SelectedText(); got != "hdraft" {
		t.Fatalf("C-x h selected %q", got)
	}
	editorControl(&app, 'x')
	editorControl(&app, 'g')
	if app.controlXPending || app.modalTextarea.SelectedText() != "hdraft" {
		t.Fatal("C-x C-g should retain an existing selection")
	}
	editorControl(&app, 'g')
	if app.rangeSelecting() || app.modal != commentModal {
		t.Fatal("C-g should clear the selection and keep the editor open")
	}
}

func TestSelectAllFileContent(t *testing.T) {
	t.Parallel()
	const source = "first\n\n**second**\nlast\n"
	app := setupPrivateAppWithDoc(t, source)
	app.readOnly = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().cursorLine = 3
	app = ctrlKey(app, 'x')
	app = pressKey(app, 'h')
	if first, last := app.selectionRange(); !app.tab().selecting || first != 1 || last != 5 {
		t.Fatalf("C-x h selected lines %d-%d", first, last)
	}
	app = ctrlKey(ctrlKey(app, 'x'), 'g')
	if !app.tab().selecting || app.controlXPending || app.tab().cursorLine != 3 {
		t.Fatal("prefix cancellation changed the source selection or cursor")
	}
	app, cmd := pressKeyCmd(app, 'Y')
	assertCopiedText(t, app, cmd, source)
	app = ctrlKey(app, 'g')
	if app.tab().selecting {
		t.Fatal("C-g did not clear the source selection")
	}
}

func TestSelectAllFileContentUsesCurrentDiffSide(t *testing.T) {
	t.Parallel()
	app := patchApp(t, "diff --git a/note.txt b/note.txt\n--- a/note.txt\n+++ b/note.txt\n"+
		"@@ -1,2 +1,2 @@\n-before\n+after\n common\n\\ No newline at end of file\n")
	app.tab().cursorLine, app.tab().cursorSide = 1, "old"
	app = ctrlKey(app, 'x')
	app = pressKey(app, 'h')
	if app.selectionSide() != "old" {
		t.Fatalf("C-x h switched sides to %q", app.selectionSide())
	}
	app, cmd := pressKeyCmd(app, 'Y')
	assertCopiedText(t, app, cmd, "before\ncommon")
}

func TestViewerHorizontalKeys(t *testing.T) {
	t.Parallel()
	content := "| ID | Description | Notes |\n| --- | --- | --- |\n| 1 | " + strings.Repeat("word ", 20) + " | " + strings.Repeat("note ", 20) + " |"
	for _, readOnly := range []bool{false, true} {
		t.Run(fmt.Sprint(readOnly), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, content+"\n\n"+content)
			app.readOnly, app.viewMode = readOnly, true
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 40})
			app.tab().cursorLine = 3
			block := app.horizontalBlockAtLine(3)
			if block == nil || block.window.maxOffset() == 0 {
				t.Fatal("fixture has no horizontal overflow")
			}
			step := min(block.window.maxOffset(), max(1, block.window.width/2))
			app = ctrlKey(app, 'f')
			if app.horizontalBlockAtLine(3).window.offset != step {
				t.Fatal("C-f did not use the normal horizontal scroll distance")
			}
			app = ctrlKey(app, 'b')
			if app.horizontalBlockAtLine(3).window.offset != 0 {
				t.Fatal("C-b did not return to the left edge")
			}
			for _, pair := range [][2]tea.KeyPressMsg{
				{{Code: 'e', Mod: tea.ModCtrl}, {Code: 'a', Mod: tea.ModCtrl}},
				{{Code: '$'}, {Code: '^'}},
			} {
				app, _ = updateApp(app, pair[0])
				block = app.horizontalBlockAtLine(3)
				if block.window.offset != block.window.maxOffset() {
					t.Fatalf("%s did not reach the right edge", pair[0])
				}
				app, _ = updateApp(app, pair[1])
				if app.horizontalBlockAtLine(3).window.offset != 0 {
					t.Fatalf("%s did not reach the left edge", pair[1])
				}
			}
			if app.tab().cursorLine != 3 || app.contentViewport.YOffset() != 0 || app.horizontalBlockAtLine(7).window.offset != 0 {
				t.Fatal("horizontal keys changed the cursor, vertical scroll, or another table")
			}
		})
	}
}

func TestViewerKeysPreserveInputEditing(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\nthird")
	app.tab().cursorLine = 2
	app = pressKey(app, 'f')
	app.modalTextarea.SetValue("alpha beta")
	app = ctrlKey(app, 'a')
	app = ctrlKey(app, 'f')
	app = ctrlKey(app, 'b')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'Y', Text: "Y"})
	app = ctrlKey(app, 'e')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: '$', Text: "$"})
	if app.modalTextarea.Value() != "Yalpha beta$" || app.tab().cursorLine != 2 || app.tab().selecting || len(app.killRing.entries) != 0 {
		t.Fatal("viewer keys intercepted textarea editing")
	}
	app.modal = noModal
	app.startISearch(true)
	app.startISearchEdit()
	app.isearchInput.SetValue("alpha")
	app = ctrlKey(app, 'a')
	app = ctrlKey(app, 'f')
	app = ctrlKey(app, 'b')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'Y', Text: "Y"})
	app = ctrlKey(app, 'e')
	app, _ = updateApp(app, tea.KeyPressMsg{Code: '^', Text: "^"})
	if app.isearchInput.Value() != "Yalpha^" || len(app.killRing.entries) != 0 {
		t.Fatal("viewer keys intercepted line-editor input")
	}
}
