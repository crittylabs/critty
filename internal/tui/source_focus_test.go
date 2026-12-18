package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestInlineCodeHighlightEdges(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		line := &parseMarkdownSource([]string{"Run `code`."}, nil).lines[0]
		row := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
		check := func(name, rendered string) {
			t.Helper()
			runes, styles := renderedCells(rendered)
			if string(runes) != "Run ▍code▋." {
				t.Fatalf("%s changed text: %q", name, rendered)
			}
			for _, i := range []int{4, 9} {
				edge := styles[i]
				if !sameColor(edge.Fg, styles[5].Bg) || edge.Bg != nil || (edge.Attrs&uv.AttrReverse != 0) != (i == 4) {
					t.Errorf("%s dark=%t: %c has style %+v, code fill %v", name, dark, runes[i], edge, styles[5].Bg)
				}
			}
		}
		check("flash", paintSourceJumpRow(row, 0, sourceJumpFlash{}.background()))
		column := sourceLineHighlight(sourceJumpColumnStyle(), row)
		check("column", column)
		check("column during flash", paintSourceJumpRow(column, 0, sourceJumpFlash{}.background()))
		app := AppModel{actionInput: true}
		app.flashActionRegions(row, []mouseRect{{right: 11, bottom: 1}})
		check("action", app.actionFlash.frame)
		search, _ := highlightISearch(row, [][]int{{0, len(ansi.Strip(row))}}, 0)
		check("search", search)
	}
}

func TestSourceJumpFlashBlendsCaps(t *testing.T) {
	label := lipgloss.NewStyle().Foreground(lipgloss.White).Background(lipgloss.Blue)
	swatch := lipgloss.NewStyle().Foreground(lipgloss.Color("#C85028"))
	row := "a " + renderPill(icons.Nerd, label.GetBackground(), lipgloss.NewStyle(), label.Render("tag")) +
		lipgloss.NewStyle().Reverse(true).Foreground(lipgloss.Red).Render("r") + swatch.Render(markdownColorDot)
	runes, styles := renderedCells(paintSourceJumpRow(row, 0, sourceJumpFlash{}.background()))
	fill := styles[0].Bg
	for i, style := range styles {
		if !sameColor(style.Bg, fill) || style.Attrs&uv.AttrReverse != 0 {
			t.Fatalf("%c at %d is not filled: %+v", runes[i], i, style)
		}
		if cap := icons.IsTabEdge(string(runes[i])); cap != sameColor(style.Fg, fill) {
			t.Fatalf("%c at %d: cap=%t, ink %v on fill %v", runes[i], i, cap, style.Fg, fill)
		}
	}
	if last := styles[len(styles)-1]; !sameColor(last.Fg, swatch.GetForeground()) {
		t.Fatalf("swatch ink = %v, want its own color", last.Fg)
	}
}

func TestMarkdownViewerInlineCodeOnCurrentLine(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		app := newViewNavigationApp(t, "Run `code`.\nRun `code`.\n")
		rows := strings.Split(app.contentViewport.GetContent(), "\n")
		row := rows[app.contentLayout.lineRanges[1].start]
		runes, cells := renderedCells(row)
		i := slices.Index(runes, '▍')
		if i < 0 {
			t.Fatal("missing code edge")
		}
		fill := cells[i+1].Bg
		if sameColor(fill, cells[i-1].Bg) || !sameColor(fill, cells[i].Fg) || !sameColor(fill, cells[i+5].Fg) {
			t.Errorf("dark=%t: indistinct code or disconnected edges: %q", dark, row)
		}
		if other := sourceWordStyle(t, rows[app.contentLayout.lineRanges[2].start], "code"); !sameColor(other.Bg, mdCodeStyle.GetBackground()) {
			t.Fatal("the current line changed the normal code fill")
		}
	}
}

func TestMarkdownDiffInlineCodeAndCursorBackground(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	const patch = "diff --git a/notes.md b/notes.md\n--- a/notes.md\n+++ b/notes.md\n" +
		"@@ -1,3 +1,3 @@\n-Read `flag` from the old file.\n+Read `flag` from the new file.\n \n More notes.\n"
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		for _, split := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%t/split=%t", dark, split), func(t *testing.T) {
				app := patchApp(t, patch)
				app.focused = contentPane
				app.split = split
				for _, side := range []string{"old", ""} {
					app.tab().cursorLine, app.tab().cursorSide = 1, side
					app.rebuildContent()
					row := app.contentLayout.lineRanges[1].start
					if side == "old" {
						row = app.contentLayout.oldRanges[1].start
					}
					line := strings.Split(app.contentViewport.GetContent(), "\n")[row]
					if split {
						column := app.contentLayout.columns[row].split
						if side == "old" {
							line = ansi.Cut(line, 0, column)
						} else {
							line = ansi.Cut(line, column+3, ansi.StringWidth(line))
						}
					}
					runes, styles := renderedCells(line)
					start := len([]rune(strings.SplitN(string(runes), "Read ▍flag▋", 2)[0]))
					if start == len(runes) {
						t.Fatalf("missing inline code on side %q: %q", side, runes)
					}
					if got := styles[start].Bg; !sameColor(got, buttonBackground) {
						t.Errorf("side %q cursor row background = %v, want %v", side, got, buttonBackground)
					}
					open := start + len("Read ")
					close := open + len("xflag")
					fill := styles[open+1].Bg
					cursor, normal := relativeLuminance(buttonBackground), relativeLuminance(terminalBackground)
					if fill == nil || relativeLuminance(fill) <= min(cursor, normal) || relativeLuminance(fill) >= max(cursor, normal) {
						t.Errorf("side %q code fill %v is outside the range between cursor and terminal backgrounds", side, fill)
					}
					for _, col := range []int{open, close} {
						edge := styles[col]
						if !sameColor(edge.Fg, fill) || !sameColor(edge.Bg, buttonBackground) ||
							(edge.Attrs&uv.AttrReverse != 0) != (col == open) {
							t.Errorf("side %q edge %q has style %+v", side, runes[col], edge)
						}
					}
					if !split {
						word, change := "new", diffAddedTextBg
						if side == "old" {
							word, change = "old", diffDeletedTextBg
						}
						got := sourceWordStyle(t, line, word)
						original := change.GetBackground()
						if got.Bg == nil || sameColor(got.Bg, original) ||
							(relativeLuminance(got.Bg) > relativeLuminance(original)) == dark ||
							(relativeLuminance(got.Bg) > relativeLuminance(buttonBackground)) == dark {
							t.Errorf("side %q changed word %q has background %v, want a focused shade of %v", side, word, got.Bg, original)
						}
					}
				}
			})
		}
	}
}

func TestSourceFocusPreservesMarkdownFormatting(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	const patch = "diff --git a/notes.md b/notes.md\n--- a/notes.md\n+++ b/notes.md\n@@ -1 +1 @@\n-**Old** *italic*\n+**New** *italic*\n"
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		for _, split := range []bool{false, true} {
			app := patchApp(t, patch)
			app.tab().doc.Known = nil
			app.split = split
			initialFocus, initialSidebar := app.focused, app.sidebarView
			for _, side := range []string{"old", ""} {
				app.tab().state.Comments = []review.Comment{{ID: "c_focus", StartLine: 1, Side: side, Body: "Check formatting."}}
				for _, focus := range []string{"none", "inline", "sidebar", "selection"} {
					t.Run(fmt.Sprintf("dark=%t/split=%t/side=%s/focus=%s", dark, split, side, focus), func(t *testing.T) {
						app.focused, app.sidebarView = initialFocus, initialSidebar
						app.tab().cursorLine, app.tab().cursorSide = 1, side
						app.tab().cursorOnAnnotation, app.tab().selecting = false, false
						switch focus {
						case "inline":
							app.tab().cursorOnAnnotation = true
						case "sidebar":
							app.focused, app.sidebarView = commentPane, commentsView
						case "selection":
							app.tab().selecting = true
							app.tab().selectAnchor, app.tab().selectSide = 1, side
						}
						app.updateCommentSidebar()
						app.rebuildContent()
						if focus == "inline" || focus == "sidebar" {
							start, end, gotSide := app.highlightedCommentLines()
							if start != 1 || end != 1 || gotSide != side {
								t.Fatalf("comment highlight = %d,%d,%q", start, end, gotSide)
							}
						}
						runes, styles := renderedCells(app.contentViewport.GetContent())
						label := "New"
						if side == "old" {
							label = "Old"
						}
						at := strings.Index(string(runes), label)
						if at < 0 {
							t.Fatalf("missing %s", label)
						}
						at = len([]rune(string(runes)[:at]))
						background := diffFocusedAddedText
						if side == "old" {
							background = diffFocusedDeletedText
						}
						if split {
							background = buttonBackground
						}
						for i := at; i < at+len(label); i++ {
							switch focus {
							case "inline", "sidebar":
								if !sameColor(styles[i].Bg, sidebarHighlightBg.GetBackground()) {
									t.Fatalf("%s lost the comment highlight while %s has focus", label, focus)
								}
							default:
								if !sameColor(styles[i].Bg, background) {
									t.Fatalf("%s lost cursor colors while %s has focus", label, focus)
								}
								if fg := styles[i].Fg; fg != nil && contrastRatio(relativeLuminance(fg), relativeLuminance(background)) < diffTextContrast {
									t.Fatalf("%s has low contrast while %s has focus", label, focus)
								}
							}
							if styles[i].Attrs&uv.AttrBold == 0 {
								t.Fatalf("%s lost bold while %s has focus", label, focus)
							}
						}
					})
				}
			}
		}
	}
}

func TestSourceLineBackgroundsCoverGutterAndPadding(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			initAdaptiveStyles(dark)
			app := setupPrivateAppWithDoc(t, strings.Repeat("wrapped word ", 10)+"\n\nOutside")
			app.width, app.height = 64, 20
			app.viewMode = true
			app.recalculateLayout()
			app.tab().selecting, app.tab().selectAnchor, app.tab().cursorLine = true, 1, 2
			for _, hidden := range []bool{false, true} {
				app.hideLineNumbers = hidden
				app.rebuildContent()
				rows := strings.Split(app.contentViewport.GetContent(), "\n")
				for line, style := range []lipgloss.Style{selectedLineBg, lipgloss.NewStyle().Background(buttonBackground)} {
					r := app.contentLayout.lineRanges[line+1]
					if line == 0 && r.end-r.start < 2 {
						t.Fatal("selection did not contain wrapped rows")
					}
					for i := r.start; i < r.end; i++ {
						runes, cells := renderedCells(rows[i])
						marker := ' '
						if hidden && i > r.start {
							marker = '↪'
						}
						if len(cells) != app.contentViewport.Width() || runes[0] != marker {
							t.Fatalf("line %d row %d has an incomplete background or marker: %q", line+1, i, rows[i])
						}
						if !hidden && (runes[gutterWidth-1] != '┃' || !sameColor(cells[gutterWidth-1].Fg, commentFocusedBorderColor)) {
							t.Fatalf("line %d row %d is missing the blue selection bar", line+1, i)
						}
						for col, cell := range cells {
							if !sameColor(cell.Bg, style.GetBackground()) {
								t.Fatalf("line %d row %d column %d background = %v, want %v", line+1, i, col, cell.Bg, style.GetBackground())
							}
						}
					}
				}
				r := app.contentLayout.lineRanges[3]
				runes, cells := renderedCells(rows[r.start])
				if cells[0].Bg != nil || (!hidden && runes[gutterWidth-1] != ' ') {
					t.Fatal("selection marked a line outside the range")
				}
			}
			app.maxWrapWidth = 20
			app.recalculateLayout()
			app.rebuildContent()
			app.scrollToCursor()
			row := renderedLineY(t, app, "wrapped word")
			view := strings.Split(app.View().Content, "\n")
			_, cells := renderedCells(view[row])
			if !sameColor(cells[app.contentPaneWidth()-2].Bg, selectedLineBg.GetBackground()) {
				t.Fatal("wrap limit stopped the selection background before the pane border")
			}
		})
	}
}

func TestRankCursorOverridesFixedAndMovableColors(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			initAdaptiveStyles(dark)
			app, _ := formTestAppWithContent(t, `- [ ] Inbox <!-- form: id=r rank value=inbox fixed -->
- [ ] Draft <!-- form: id=r rank value=draft -->
`)
			for _, current := range []int{1, 2} {
				app.tab().cursorLine = current
				app.rebuildContent()
				rows := strings.Split(app.contentViewport.GetContent(), "\n")
				for line, background := range []lipgloss.Style{
					lipgloss.NewStyle().Background(formChip.fixedRankBackground),
					lipgloss.NewStyle().Background(formChip.rankBackground),
				} {
					row := rows[app.contentLayout.lineRanges[line+1].start]
					runes, cells := renderedCells(row)
					if hasHandle := strings.Contains(string(runes), app.icons.Glyph(icons.MoveFourDirections, "✥")); hasHandle != (line == 1) {
						t.Fatalf("unexpected drag handle on line %d", line+1)
					}
					handle := cells[app.sourceGutterWidth()+1]
					if !sameColor(handle.Fg, formChip.rankHandleForeground) {
						t.Fatalf("handle on line %d lost its gray foreground: %v", line+1, handle.Fg)
					}
					label := []string{"Inbox", "Draft"}[line]
					labelAt := len([]rune(strings.SplitN(string(runes), label, 2)[0]))
					want := background.GetBackground()
					if line+1 == current {
						want = buttonBackground
					}
					badge := formChip.rankPendingBadge
					if line == 0 {
						badge = formChip.fixedRankBadge
					}
					badgeStart := app.sourceGutterWidth() + 3
					for col := app.sourceGutterWidth() + 1; col < len(cells); col++ {
						if col >= badgeStart && col < badgeStart+3 {
							if !sameColor(cells[col].Bg, badge) || !sameColor(cells[col].Fg, formChip.rankBadgeSymbol) {
								t.Fatalf("rank badge changed at column %d on line %d", col, line+1)
							}
						} else if line+1 == current && !sameColor(cells[col].Bg, want) {
							t.Fatalf("cursor lost background at column %d on line %d", col, line+1)
						}
					}
					if !sameColor(cells[labelAt].Bg, want) {
						t.Fatalf("%s background = %v, want %v", label, cells[labelAt].Bg, want)
					}
				}
			}
		})
	}
}
