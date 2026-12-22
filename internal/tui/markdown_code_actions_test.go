package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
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
	if got := ansi.Strip(ansi.Cut(rows[rect.top], rect.left, rect.right)); got != "▐Copy▌" {
		t.Fatalf("code copy button = %q", got)
	}
	app.contentViewport.SetYOffset(1)
	left, top, _, _ := app.contentBounds()
	app, cmd := clickMouseCmd(app, left+rect.left, top+rect.top-app.contentViewport.YOffset())
	assertCopiedText(t, app, cmd, body)

	app.tab().cursorLine = 3
	app, cmd = pressKeyCmd(app, 'o')
	assertCopiedText(t, app, cmd, body)
	choice, ok := app.tab().markdownCodeChoice(3, false)
	if !ok {
		t.Fatal("missing copy action for the fence")
	}
	if _, ok := app.tab().markdownCodeChoice(4, false); ok {
		t.Fatal("a line inside the block must not copy the code")
	}
	app.openLineDestinations([]referenceChoice{{uri: "https://example.org"}, choice}, false)
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 ||
		app.linkChoices.rows[1].destination != "Copy code" {
		t.Fatalf("link candidates = %+v", app.linkChoices.rows)
	}
	app = pressKey(app, tea.KeyDown)
	app, cmd = pressKeyCmd(app, tea.KeyEnter)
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
	t.Parallel()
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
		button := ansi.Cut(row, rect.left, rect.right)
		if got := ansi.Strip(button); got != "" {
			t.Fatalf("split Nerd Font button = %q", got)
		}
		_, cells := renderedCells(button)
		if cells[1].Attrs&uv.AttrBold == 0 || cells[1].Attrs&uv.AttrReverse != 0 {
			t.Fatal("copy icon should be bold with an explicit background")
		}
		_, rowCells := renderedCells(row)
		for capColumn, neighbor := range map[int]int{0: rect.left - 1, 2: rect.right} {
			cap := cells[capColumn]
			if cap.Attrs&(uv.AttrBold|uv.AttrReverse) != 0 || !sameColor(cap.Fg, cells[1].Bg) || !sameColor(cap.Bg, fenceCellBackground(rowCells[neighbor])) {
				t.Fatalf("button cap does not blend into the fence: %+v", cap)
			}
		}
		left, top, _, _ := app.contentBounds()
		var cmd tea.Cmd
		capColumn := rect.left
		if i == 1 {
			capColumn = rect.right - 1
		}
		app, cmd = clickMouseCmd(app, left+capColumn, top+rect.top-app.contentViewport.YOffset())
		assertCopiedText(t, app, cmd, want)
		app.tab().cursorLine, app.tab().cursorSide = 1, ""
		if i == 0 {
			app.tab().cursorSide = "old"
		}
		app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
		assertCopiedText(t, app, cmd, want)
	}
	app.tab().cursorLine, app.tab().cursorSide = 2, "old"
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	assertCopiedText(t, app, cmd, "var count = 1\n")
}

func TestMarkdownFenceFrame(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, marker, info, label string
		symbols                   icons.Set
	}{
		{"plain", "```", "go", "╭─── go ─", icons.Plain},
		{"three markers", "```", "go", "╭── go ─", icons.Nerd},
		{"four markers with a source space", "````", " go", "╭─── go ─", icons.Nerd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opening, closing := "> "+tc.marker+tc.info, ">"+tc.marker
			source := opening + "\n> var count = 2\n> var label = \"界\"\n" + closing
			app := setupPrivateAppWithDoc(t, source)
			app.icons, app.tab().symbols = tc.symbols, tc.symbols
			app.viewMode = true
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 56, Height: 24})
			rows := strings.Split(app.contentViewport.GetContent(), "\n")
			openRow := rows[app.contentLayout.lineRanges[1].start]
			bodyRow := rows[app.contentLayout.lineRanges[2].start]
			wideRow := rows[app.contentLayout.lineRanges[3].start]
			closeRow := rows[app.contentLayout.lineRanges[4].start]
			open, body, close := ansi.Strip(openRow), ansi.Strip(bodyRow), ansi.Strip(closeRow)
			if !strings.Contains(open, "▎"+tc.label) || !strings.HasSuffix(open, "─╮") {
				t.Fatalf("opening edge = %q, want label %q", open, tc.label)
			}
			if !strings.Contains(body, "▎│var count = 2") || !strings.HasSuffix(body, "│") {
				t.Fatalf("body rails = %q", body)
			}
			if wide := ansi.Strip(wideRow); !strings.Contains(wide, "▎│var label = \"界\"") || !strings.HasSuffix(wide, "│") {
				t.Fatalf("body rails with a wide character = %q", wide)
			}
			if !strings.Contains(close, "▎╰") || !strings.HasSuffix(close, "─╯") {
				t.Fatalf("closing edge = %q", close)
			}
			for _, row := range []string{openRow, bodyRow, wideRow, closeRow} {
				glyphs, cells := renderedCells(row)
				for column, glyph := range glyphs {
					if !strings.ContainsRune("╭╮╰╯─│", glyph) {
						continue
					}
					if cells[column].Attrs&uv.AttrReverse != 0 || !sameColor(cells[column].Fg, mdHrStyle.GetForeground()) {
						t.Errorf("fence glyph %q at column %d does not use the gray rule foreground", glyph, column)
					}
				}
			}
			app = pressAltKey(app, 'u')
			raw := ansi.Strip(app.contentViewport.GetContent())
			if !strings.Contains(raw, opening) || !strings.Contains(raw, closing) || strings.Contains(raw, "╭") {
				t.Fatalf("source view changed the original markers: %q", raw)
			}
		})
	}
}

func TestMarkdownFenceContrastsWithCursorBackground(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		app := setupPrivateAppWithDoc(t, "```go\nvar name = \"界\"\n```")
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
		for current := 1; current <= 3; current++ {
			app.tab().cursorLine = current
			app.rebuildContent()
			rows := strings.Split(app.contentViewport.GetContent(), "\n")
			for n, corners := range []string{"╭╮", "│", "╰╯"} {
				row := rows[app.contentLayout.lineRanges[n+1].start]
				glyphs, cells := renderedCells(row)
				for column, glyph := range glyphs {
					if !strings.ContainsRune(corners, glyph) {
						continue
					}
					cell := cells[column]
					if n+1 == current {
						if cell.Bg == nil || cell.Fg == nil || contrastRatio(relativeLuminance(cell.Fg), relativeLuminance(cell.Bg)) < diffTextContrast {
							t.Errorf("dark=%t: cursor hides fence %q on line %d: %+v", dark, glyph, current, cell)
						}
					} else if !sameColor(cell.Fg, mdHrStyle.GetForeground()) {
						t.Errorf("dark=%t: fence %q on line %d lost its gray foreground", dark, glyph, n+1)
					}
				}
			}
		}
	}
}

func TestMarkdownFenceFrameYieldsToGutterControls(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "```go\nvar count = 1\n\n```")
	app.icons, app.tab().symbols = icons.Plain, icons.Plain
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	openRow := app.contentLayout.lineRanges[1].start
	bodyRow := app.contentLayout.lineRanges[2].start
	blankRow := app.contentLayout.lineRanges[3].start
	gutter := app.sourceGutterWidth() - 1
	right := app.contentViewport.Width()
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	rule := ansi.Strip(ansi.Cut(rows[openRow], gutter+1, right))
	x, y := contentScreenPoint(app, gutter, openRow)
	app = hoverMouse(app, x, y)
	rows = strings.Split(app.contentViewport.GetContent(), "\n")
	if got := ansi.Strip(ansi.Cut(rows[openRow], gutter, gutter+1)); got != "⊞" {
		t.Fatalf("opening gutter shows %q", got)
	}
	if got := ansi.Strip(ansi.Cut(rows[openRow], gutter+1, right)); got != rule {
		t.Fatalf("opening rule shifted on hover: %q, want %q", got, rule)
	}
	x, y = contentScreenPoint(app, gutter, bodyRow)
	app = hoverMouse(app, x, y)
	rows = strings.Split(app.contentViewport.GetContent(), "\n")
	if got := ansi.Strip(ansi.Cut(rows[bodyRow], gutter, gutter+1)); got != "⊞" {
		t.Fatalf("comment gutter shows %q", got)
	}
	app.tab().cursorLine = 1
	app = pressAltKey(app, 'h')
	rows = strings.Split(app.contentViewport.GetContent(), "\n")
	if got := ansi.Strip(ansi.Cut(rows[bodyRow], gutter, gutter+1)); got != "┃" {
		t.Fatalf("selected gutter shows %q", got)
	}
	if !strings.HasSuffix(ansi.Strip(ansi.Cut(rows[blankRow], 0, right)), "│") {
		t.Fatalf("blank line lost its right rail: %q", rows[blankRow])
	}
}
