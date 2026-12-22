package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Searching, link navigation, and caret browsing each leave a position in
// the cursor line, and each starts from the position it finds there.
func TestLineColumnIsShared(t *testing.T) {
	t.Parallel()
	const line = "[one](https://example.org/1) and [two](https://example.org/2)"
	const source = "Intro\n\n" + line + "\n\ntext\n\n[three](https://example.org/3)\n"
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	focused := func(app AppModel) string {
		link, _ := app.focusedLink()
		return link.text
	}
	two := strings.Index(line, "two")

	and := strings.Index(line, "and")

	t.Run("a search toward the end stops after its match", func(t *testing.T) {
		app := linkNavApp(t, source)
		app = typeSearch(ctrlKey(app, 's'), "and")
		app = pressKeys(t, app, enter)
		if got, want := app.cursorColumn(), and+len("and"); app.tab().cursorLine != 3 || got != want {
			t.Fatalf("line %d column %d, want line 3 column %d", app.tab().cursorLine, got, want)
		}
		if app = pressKeys(t, app, keyL); focused(app) != "two" {
			t.Fatalf("L after the search focused %q", focused(app))
		}
	})

	t.Run("a search toward the start stops before its match", func(t *testing.T) {
		app := linkNavApp(t, source)
		app.tab().cursorLine = 7
		app.rebuildContent()
		app = typeSearch(ctrlKey(app, 'r'), "two")
		app = pressKeys(t, app, enter)
		if got := app.cursorColumn(); app.tab().cursorLine != 3 || got != two {
			t.Fatalf("line %d column %d, want line 3 column %d", app.tab().cursorLine, got, two)
		}
		if app = pressKeys(t, app, keyL); focused(app) != "two" {
			t.Fatalf("L after the search focused %q", focused(app))
		}
	})

	t.Run("a search continues from the link just left", func(t *testing.T) {
		app := linkNavApp(t, source)
		app = pressKeys(t, app, keyL, keyQ)
		app = typeSearch(ctrlKey(app, 's'), "example")
		if got, want := app.cursorColumn(), strings.Index(line, "example")+len("example"); app.tab().cursorLine != 3 || got != want {
			t.Fatalf("line %d column %d, want line 3 column %d", app.tab().cursorLine, got, want)
		}
	})

	t.Run("a search key leaves the link mode and searches from the link", func(t *testing.T) {
		app := linkNavApp(t, source)
		app = pressKeys(t, app, keyL)
		app = ctrlKey(app, 's')
		if app.linkNav != nil || !app.isearch.active {
			t.Fatalf("C-s must leave the mode for a search: mode %v, searching %v", app.linkNav != nil, app.isearch.active)
		}
		app = typeSearch(app, "example")
		if got, want := app.cursorColumn(), strings.Index(line, "example")+len("example"); app.tab().cursorLine != 3 || got != want {
			t.Fatalf("line %d column %d, want line 3 column %d", app.tab().cursorLine, got, want)
		}
	})

	t.Run("links leave their text's end going down and its start going up", func(t *testing.T) {
		app := linkNavApp(t, source)
		app = pressKeys(t, app, keyL, keyDown)
		if got, want := app.cursorColumn(), two+len("two"); got != want {
			t.Fatalf("column going down = %d, want %d", got, want)
		}
		app = pressKeys(t, app, keyDown, keyUp)
		if got := app.cursorColumn(); focused(app) != "two" || got != two {
			t.Fatalf("going up focused %q at column %d, want %d", focused(app), got, two)
		}
		app = pressKeys(t, app, keyQ, keyL)
		if focused(app) != "two" {
			t.Fatalf("L on the line just left focused %q", focused(app))
		}
	})

	t.Run("the caret starts where a link was left and L starts at the caret", func(t *testing.T) {
		app := linkNavApp(t, source)
		app = pressKeys(t, app, keyL, keyDown, keyDown, keyUp, keyQ)
		app = pressKey(app, tea.KeyF7)
		if got := app.cursorColumn(); !app.caretMode || got != two {
			t.Fatalf("caret column = %d, want %d at the link's text", got, two)
		}
		app = pressKeys(t, app, tea.KeyPressMsg{Code: tea.KeyHome}, keyL)
		if focused(app) != "one" {
			t.Fatalf("L from the line's start focused %q", focused(app))
		}
	})

	t.Run("the caret stays at a search's match", func(t *testing.T) {
		app := linkNavApp(t, source)
		app = pressKey(app, tea.KeyF7)
		app = typeSearch(ctrlKey(app, 's'), "and")
		if got, want := app.cursorColumn(), and+len("and"); got != want {
			t.Fatalf("caret column while searching = %d, want %d", got, want)
		}
		app = pressKeys(t, app, enter)
		if got, want := app.cursorColumn(), and+len("and"); app.tab().cursorLine != 3 || got != want {
			t.Fatalf("caret at line %d column %d after the search, want line 3 column %d", app.tab().cursorLine, got, want)
		}
		// A backward search from the caret reads the text before it.
		app = typeSearch(ctrlKey(app, 'r'), "one")
		// The caret sits before the hidden bracket that opens the link.
		if got := app.cursorColumn(); app.tab().cursorLine != 3 || got != 0 {
			t.Fatalf("backward from the caret: line %d column %d", app.tab().cursorLine, got)
		}
		// From the end of the line it reads the whole line.
		app = pressKeys(t, app, enter)
		app = ctrlKey(app, 'e')
		app = typeSearch(ctrlKey(app, 'r'), "and")
		if got := app.cursorColumn(); app.tab().cursorLine != 3 || got != and {
			t.Fatalf("backward from the line's end: line %d column %d, want column %d", app.tab().cursorLine, got, and)
		}
	})
}
