package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/icons"
)

func TestMarkdownCodeActions(t *testing.T) {
	const body = "\talpha 界 é\n\n" +
		"bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar  \n"
	source := "Before\n\n> ~~~~{.text #long-fence-title-with-extra-attributes}\n> " +
		strings.ReplaceAll(strings.TrimSuffix(body, "\n"), "\n", "\n> ") + "\n> ~~~~\n\nAfter"
	app := setupPrivateAppWithDoc(t, source)
	app.icons, app.tab().symbols = icons.Plain, icons.Plain
	app.viewMode = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 45, Height: 25})
	if len(app.contentLayout.codeCopyButtons) != 1 {
		t.Fatalf("code copy buttons = %v", app.contentLayout.codeCopyButtons)
	}
	rect := app.contentLayout.codeCopyButtons[0].rect
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	if got := ansi.Strip(ansi.Cut(rows[rect.top], rect.left, rect.right)); got != codeCopyLabel {
		t.Fatalf("code copy button = %q", got)
	}
	app.contentViewport.SetYOffset(1)
	left, top, _, _ := app.contentBounds()
	app, cmd := clickMouseCmd(app, left+rect.left, top+rect.top-app.contentViewport.YOffset())
	assertCopiedText(t, app, cmd, body)

	app.tab().cursorLine = 5 // Blank code line.
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	start, end := app.selectionRange()
	if !app.tab().selecting || app.tab().cursorLine != 5 || start != 4 || end != 6 {
		t.Fatalf("M-h selected lines %d-%d at line %d", start, end, app.tab().cursorLine)
	}
	rows = strings.Split(app.contentViewport.GetContent(), "\n")
	for _, span := range app.contentLayout.textSpans {
		if span.ref.line < 3 || span.ref.line > 7 {
			continue
		}
		runes, _ := renderedCells(rows[span.row])
		if selected := runes[gutterWidth-1] == '┃'; selected != (span.ref.line >= 4 && span.ref.line <= 6) {
			t.Fatalf("line %d selection = %v", span.ref.line, selected)
		}
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	assertCopiedText(t, app, cmd, body)
	if !app.tab().selecting {
		t.Fatal("copy cleared the line selection")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'u', Mod: tea.ModAlt})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	if app.tab().selecting || len(app.contentLayout.codeCopyButtons) != 0 {
		t.Fatal("code controls appeared in Markdown source view")
	}
}

func TestMarkdownSplitCodeActions(t *testing.T) {
	patch := "diff --git a/notes.md b/notes.md\n--- a/notes.md\n+++ b/notes.md\n@@ -1,4 +1,4 @@\n ```go\n-var count = 1\n+var count = 2\n ```\n After\n"
	app := patchApp(t, patch)
	app.icons, app.tab().symbols = icons.Nerd, icons.Nerd
	app.split = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 160, Height: 30})
	if len(app.contentLayout.codeCopyButtons) != 2 {
		t.Fatalf("split code copy buttons = %v", app.contentLayout.codeCopyButtons)
	}
	for i, want := range []string{"var count = 1\n", "var count = 2\n"} {
		rect := app.contentLayout.codeCopyButtons[i].rect
		row := strings.Split(app.contentViewport.GetContent(), "\n")[rect.top]
		if got := ansi.Strip(ansi.Cut(row, rect.left, rect.right)); got != codeCopyButtonLabel(icons.Nerd) || strings.Contains(got, "Copy") {
			t.Fatalf("split Nerd Font button = %q", got)
		}
		left, top, _, _ := app.contentBounds()
		var cmd tea.Cmd
		app, cmd = clickMouseCmd(app, left+rect.left, top+rect.top-app.contentViewport.YOffset())
		assertCopiedText(t, app, cmd, want)
	}
	app.tab().cursorLine, app.tab().cursorSide = 2, "old"
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	assertCopiedText(t, app, cmd, "var count = 1\n")
}
