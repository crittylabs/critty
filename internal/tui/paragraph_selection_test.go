package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSelectPlainTextParagraph(t *testing.T) {
	app := newScrollTestApp("notes.txt", []string{"Before", "  \t", "first", "\tsecond", "third", "", "After"}, false, 80, 20)
	app.readOnly = true
	app.tab().cursorLine = 4
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app = pressAltKey(app, 'h')
	if start, end := app.selectionRange(); !app.tab().selecting || start != 3 || end != 5 || app.tab().cursorLine != 4 {
		t.Fatalf("selection = %d-%d at line %d", start, end, app.tab().cursorLine)
	}
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	assertCopiedText(t, app, cmd, "first\n\tsecond\nthird")
	app = pressKey(pressKey(app, 'j'), 'j')
	if start, end := app.selectionRange(); !app.tab().selecting || start != 3 || end != 6 {
		t.Fatalf("extended selection = %d-%d", start, end)
	}
	app = pressKey(app, tea.KeyEscape)
	app = pressAltKey(app, 'h')
	if app.tab().selecting {
		t.Fatal("M-h selected a paragraph on an empty separator")
	}
}

func TestSelectParagraphInDiff(t *testing.T) {
	for _, tt := range []struct {
		name, side, want    string
		cursor, first, last int
	}{
		{"before", "old", "before\nold one\nold two\nafter", 11, 10, 13},
		{"after", "", "before\nnew one\nafter", 21, 20, 22},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := patchApp(t, formatsPatch)
			app.tab().cursorLine, app.tab().cursorSide = tt.cursor, tt.side
			app = pressAltKey(app, 'h')
			if start, end := app.selectionRange(); !app.tab().selecting || app.selectionSide() != tt.side ||
				start != tt.first || end != tt.last || app.tab().cursorLine != tt.cursor {
				t.Fatalf("selection = %d-%d on %q at line %d", start, end, app.selectionSide(), app.tab().cursorLine)
			}
			app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
			assertCopiedText(t, app, cmd, tt.want)
			app = pressKey(app, tea.KeyEnter)
			if start, end := app.selectionRange(); app.modal != commentModal || start != tt.first || end != tt.last {
				t.Fatalf("comment modal = %v, selection = %d-%d", app.modal, start, end)
			}
		})
	}
}
