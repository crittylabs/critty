package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestHelpISearch(t *testing.T) {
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
	app = pressKey(app, tea.KeyEscape)
	assertCursor(t, app, 3)
	if app.modal != noModal {
		t.Fatal("could not return to the file")
	}
}

func TestHelpSearchAcrossWrappedColumn(t *testing.T) {
	app := newISearchApp(t, 1)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 22})
	app = pressAltKey(app, '?')
	app = ctrlKey(app, 's')
	const phrase = "scroll table/formula"
	app, _ = updateApp(app, tea.PasteMsg{Content: phrase})
	s := &app.isearch
	if !s.found || s.count != 1 {
		t.Fatalf("wrapped description has %d matches", s.count)
	}
	var highlighted strings.Builder
	rows := 0
	for i, line := range s.help.rows {
		plain := ansi.Strip(line)
		for _, hit := range s.help.hits[i] {
			highlighted.WriteString(plain[hit.start:hit.end])
		}
		if len(s.help.hits[i]) > 0 {
			rows++
		}
	}
	if rows < 2 || strings.ReplaceAll(highlighted.String(), " ", "") != "scrolltable/formula" {
		t.Fatalf("highlighted %q on %d rows", highlighted.String(), rows)
	}
}

func TestHelpScrollControlsOnlyOnOverflow(t *testing.T) {
	for _, tc := range []struct {
		name          string
		readOnly      bool
		width, height int
		scrollable    bool
	}{
		{"view/fits", true, 120, 38, false},
		{"view/overflow", true, 40, 12, true},
		{"review/fits", false, 120, 100, false},
		{"review/overflow", false, 80, 24, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupAppWithDoc(t, "text\n")
			app.readOnly = tc.readOnly
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			app = pressAltKey(app, '?')
			app = pressKey(app, tea.KeyEnd)
			controls := 0
			for _, region := range app.modalMouseRegions() {
				if region.action.scrollable {
					controls++
				}
			}
			want := 0
			if tc.scrollable {
				want = 2
			}
			if controls != want {
				t.Fatalf("scroll controls=%d, want %d", controls, want)
			}
			if (app.helpOffset > 0) != tc.scrollable {
				t.Fatalf("End offset=%d, scrollable=%t", app.helpOffset, tc.scrollable)
			}
			if tc.scrollable {
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 100})
				for _, region := range app.modalMouseRegions() {
					if region.action.scrollable {
						t.Fatal("scroll controls remain after resizing to fit all shortcuts")
					}
				}
			}
		})
	}
}
