package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestMarkdownLineToggle(t *testing.T) {
	app := setupAppWithDoc(t, "**first**\n**second**\n")
	app.tab().cursorLine = 1
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 18})
	view := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	app = pressKey(app, 'u')
	if !strings.Contains(view(), "**first**") || strings.Contains(view(), "**second**") {
		t.Fatalf("expected only the current line in source: %s", view())
	}
	app = pressKey(app, 'j')
	if strings.Contains(view(), "**") {
		t.Fatalf("moving the cursor should restore formatting: %s", view())
	}
	app = pressAltKey(app, 'u')
	app = pressKey(app, 'u')
	if !strings.Contains(view(), "**first**") || strings.Contains(view(), "**second**") {
		t.Fatalf("expected only the current line formatted: %s", view())
	}
	app = pressAltKey(app, 'u')
	if strings.Contains(view(), "**") {
		t.Fatal("whole-file toggle should clear the line override")
	}
}

func TestMarkdownSourceToggle(t *testing.T) {
	lines := []string{
		"# Heading", "", "Plain **bold** and `code`.", "", "> Quote", "", "- [x] Task", "",
		"---", "", "[Link](https://example.org) ![Picture](image.png)", "",
		"| Name |Value|", "|-|-:|", "| `a\\|b`|   B |", "", "A &amp; B and \\*escaped.", "",
		"```go", "var count = 42", "```",
	}
	app := setupAppWithDoc(t, strings.Join(lines, "\n")+"\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 42})
	app.images.enabled = true
	app.tab().markdownImagesPending = true
	app.tab().markdownImages = []markdownImage{{line: 11, path: "image.png", previewSide: previewSide{failed: true}}}
	app.tab().cursorLine = 11
	app.rebuildContent()
	rendered := ansi.Strip(app.contentViewport.GetContent())
	if !strings.Contains(rendered, "─") || !strings.Contains(rendered, "☑") || strings.Contains(rendered, "](image.png)") ||
		strings.Contains(rendered, "Image preview unavailable") || len(app.contentLayout.horizontalBlocks) == 0 {
		t.Fatalf("fixture did not render Markdown: %q", rendered)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'u', Mod: tea.ModAlt})
	if !app.tab().markdownSourceView || app.tab().cursorLine != 11 || len(app.contentLayout.horizontalBlocks) != 0 {
		t.Fatalf("source mode did not preserve the cursor or disable table layout")
	}
	styledRows := strings.Split(app.contentViewport.GetContent(), "\n")
	for i, want := range lines {
		r := app.contentLayout.lineRanges[i+1]
		if r.end != r.start+1 {
			t.Fatalf("source line %d has %d rows", i+1, r.end-r.start)
		}
		row := ansi.Cut(styledRows[r.start], app.sourceGutterWidth(), ansi.StringWidth(styledRows[r.start]))
		if got := strings.TrimRight(ansi.Strip(row), " "); got != want {
			t.Errorf("line %d = %q, want %q", i+1, got, want)
		}
	}
	link := sourceWordStyle(t, styledRows[app.contentLayout.lineRanges[11].start], "Link")
	if link.Fg == nil || link.Underline == 0 {
		t.Fatal("link lost syntax styling")
	}
	rule := sourceWordStyle(t, styledRows[app.contentLayout.lineRanges[9].start], "---")
	if !sameColor(rule.Fg, mdHrStyle.GetForeground()) {
		t.Fatal("horizontal rule lost syntax styling")
	}
	for _, line := range []int{13, 15} {
		chars, styles := renderedCells(styledRows[app.contentLayout.lineRanges[line].start])
		for column, char := range chars {
			if char != '|' {
				continue
			}
			inCell := column > 0 && chars[column-1] == '\\'
			if sameColor(styles[column].Fg, mdHrStyle.GetForeground()) == inCell {
				t.Errorf("line %d column %d: delimiters should be subdued and escaped pipes should retain the cell style", line, column)
			}
		}
	}
	styledLink := app.tab().markdownDisplayLine(11, false, lines[10], nil, nil)
	wrapped := app.tab().markdownWrapRows(11, false, styledLink, 12, nil)
	if got := ansi.Strip(strings.Join(wrapped, "")); len(wrapped) < 2 || got != lines[10] {
		t.Fatalf("wrapping changed source: %q", wrapped)
	}
	var span contentTextSpan
	for _, candidate := range app.contentLayout.textSpans {
		if candidate.ref.line == 11 {
			span = candidate
			break
		}
	}
	x, y := contentScreenPoint(app, span.left, span.row)
	app = pressMouse(app, x, y)
	app = releaseMouse(app, x+len("[Link](https://example.org)"), y)
	if got := app.selectedText(); got != "[Link](https://example.org)" {
		t.Fatalf("source selection copied %q", got)
	}
	app = pressKey(app, tea.KeyEscape)
	_, layout := app.renderReviewScreen()
	if !layout.has(buttonMarkdownView) {
		t.Fatal("missing clickable Markdown control")
	}
	header := strings.Split(app.renderHeader(), "\n")[layout.rect(buttonMarkdownView).top]
	if got := ansi.Strip(ansi.Cut(header, layout.rect(buttonMarkdownView).left, layout.rect(buttonMarkdownView).right)); got != "· Markdown:raw " {
		t.Fatalf("header control = %q, want raw syntax label", got)
	}
	if !strings.Contains(ansi.Strip(header), "Markdown:raw") || !strings.Contains(ansi.Strip(header), "%") ||
		strings.Index(ansi.Strip(header), "Markdown:raw") > strings.Index(ansi.Strip(header), "%") {
		t.Fatalf("syntax label must precede the line progress: %q", ansi.Strip(header))
	}
	if strings.Contains(ansi.Strip(app.renderFooter()), "Markdown") {
		t.Fatal("file syntax leaked into the shared footer")
	}
	app = clickMouse(app, layout.rect(buttonMarkdownView).left, layout.rect(buttonMarkdownView).top)
	if app.tab().markdownSourceView || ansi.Strip(app.contentViewport.GetContent()) != rendered {
		t.Fatal("Markdown control did not restore the formatted document")
	}
}

func TestSplitMarkdownRendersBothVersions(t *testing.T) {
	patch := "diff --git a/guide.md b/guide.md\n--- a/guide.md\n+++ b/guide.md\n" +
		"@@ -1,5 +1,5 @@\n # Trail guide\n \n" +
		"-| Route | Miles |\n-| --- | --- |\n-| **Lake** | 2 |\n" +
		"+| Route | Km | Terrain |\n+| --- | --- | --- |\n+| **Ridge** | 3 | Easy |\n"
	app := patchApp(t, patch)
	app.split = true
	app.rebuildContent()
	rendered := app.contentViewport.GetContent()
	plain := ansi.Strip(rendered)
	for _, text := range []string{"Before", "After", "│ Route │ Miles │", "│ Route │ Km │ Terrain │", "│ Lake ", "│ Ridge "} {
		if !strings.Contains(plain, text) {
			t.Errorf("missing formatted %q in:\n%s", text, plain)
		}
	}
	if strings.Contains(plain, "**") {
		t.Fatal("formatted Split shows Markdown delimiters")
	}
	for _, tc := range []struct {
		word, side string
		column     int
		background lipgloss.Style
	}{
		{"Lake", "old", 0, diffDeletedLineBg},
		{"Ridge", "", 1, diffChangedLineBg},
	} {
		found := false
		for _, span := range app.contentLayout.textSpans {
			if !strings.Contains(span.text, tc.word) || span.column != tc.column {
				continue
			}
			if span.ref != (lineRef{line: 5, side: tc.side}) || !span.mapped {
				t.Fatalf("%s has incorrect source mapping: %+v", tc.word, span)
			}
			row := strings.Split(rendered, "\n")[span.row]
			if got := sourceWordStyle(t, row, tc.word); !sameColor(got.Bg, tc.background.GetBackground()) {
				t.Fatalf("%s does not use its side's changed-line background: %v", tc.word, got.Bg)
			}
			x, y := contentScreenPoint(app, span.left+2, span.row)
			selected := pressMouse(app, x, y)
			selected = releaseMouse(selected, x+len(tc.word), y)
			if got := selected.selectedText(); got != "**"+tc.word+"**" {
				t.Fatalf("selecting %s copied %q", tc.word, got)
			}
			found = true
			break
		}
		if !found {
			t.Fatalf("missing selectable table cell for %s", tc.word)
		}
	}
	app.tab().cursorLine, app.tab().cursorSide = 5, "old"
	app.rebuildContent()
	app = pressKey(app, 'u')
	if got := ansi.Strip(app.contentViewport.GetContent()); !strings.Contains(got, "| **Lake** | 2 |") || strings.Contains(got, "**Ridge**") {
		t.Fatalf("expected only the selected side of the table row in source:\n%s", got)
	}
	app = pressAltKey(app, 'u')
	raw := ansi.Strip(app.contentViewport.GetContent())
	if !app.split || !app.tab().markdownSourceView || app.tab().cursorLine != 5 || app.tab().cursorSide != "old" ||
		!strings.Contains(raw, "| **Lake** | 2 |") || !strings.Contains(raw, "| **Ridge** | 3 | Easy |") {
		t.Fatalf("M-u did not show the Split source diff at the same line:\n%s", raw)
	}
	app = pressAltKey(app, 'u')
	if app.tab().markdownSourceView || ansi.Strip(app.contentViewport.GetContent()) != plain {
		t.Fatal("M-u did not restore the formatted comparison")
	}
}

func TestPatchMarkdownSharesDocumentStyles(t *testing.T) {
	lines := []string{
		"# Heading", "", "## Section", "", "### Detail", "", "#### Minor", "",
		"Text **bold** and *italic* and `code`.", "", "> Quoted", "", "- [ ] Task", "",
		"[Link](https://example.org) <kbd>Enter</kbd>", "", "```go", "var name = \"value\"", "```", "",
		"```text", "# literal", "```", "", "\\# escaped", "", "---", "", "A &amp; B and é.",
		"", "##### Subsection", "", "###### Note",
	}
	var patch strings.Builder
	fmt.Fprintf(&patch, "--- /dev/null\n+++ b/docs.md\n@@ -0,0 +1,%d @@\n", len(lines))
	for _, line := range lines {
		fmt.Fprintf(&patch, "+%s\n", line)
	}
	wasDark := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(wasDark) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		tab := FileTab{path: "sample.patch", doc: document.FromContent("sample.patch", []byte(patch.String()))}
		tab.ensureHighlightCache()
		parsed := parseMarkdownSource(lines, nil)
		for _, sample := range []struct {
			line int
			word string
		}{
			{0, "Heading"}, {2, "Section"}, {4, "Detail"}, {6, "Minor"},
			{8, "bold"}, {8, "italic"}, {8, "code"}, {10, "Quoted"}, {12, "Task"},
			{14, "Link"}, {14, "Enter"}, {17, "var"},
			{30, "Subsection"}, {32, "Note"},
		} {
			normal := parsed.lines[sample.line].render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
			want := sourceWordStyle(t, normal, sample.word)
			got := sourceWordStyle(t, tab.chromaLines[sample.line+3], sample.word)
			if !sameColor(got.Fg, want.Fg) && (got.Fg != nil || want.Fg != nil) || got.Attrs != want.Attrs {
				t.Fatalf("dark=%v, %q: source style %+v differs from document %+v", dark, sample.word, got, want)
			}
		}
		for i, line := range []int{0, 2, 4, 6, 30, 32} {
			rendered := parsed.lines[line].render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
			style := sourceWordStyle(t, rendered, atxHeadingBlock)
			markerColor := headingMarkerColor(i + 1)
			if !sameColor(style.Fg, markerColor) || style.Attrs&uv.AttrItalic != 0 {
				t.Fatalf("dark=%v, H%d: got style %+v, want its heading color without italics", dark, i+1, style)
			}
		}
		for i, line := range lines {
			got := tab.chromaLines[i+3]
			if ansi.Strip(got) != "+"+line {
				t.Fatalf("line %d changed source: %q", i+1, got)
			}
		}
		for _, i := range []int{21, 24} {
			style := sourceWordStyle(t, tab.chromaLines[i+3], "#")
			if sameColor(style.Fg, markdownHeadingStyle(1).GetForeground()) || style.Attrs&uv.AttrBold != 0 {
				t.Fatalf("literal or escaped heading on line %d received heading styling", i+1)
			}
		}
	}
}

func TestRenderedMarkdownHeadingMarkers(t *testing.T) {
	lines := []string{
		"# One", "## Two", "### Three", "#### Four", "##### Five", "###### Six",
		"", "**Lake** 界é", "===", "", "> *North*", "> ---", "", "---",
	}
	want := []string{
		"█ One", "██ Two", "███ Three", "████ Four", "█████ Five", "██████ Six",
		"", "Lake 界é", "════════", "", "▎ North", "▎ ━━━━━", "", "─",
	}
	parsed := parseMarkdownSource(lines, nil)
	for i := range lines {
		line := &parsed.lines[i]
		rendered := ansi.Strip(line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil))
		if rendered != want[i] {
			t.Errorf("line %d: rendered %q, want %q", i+1, rendered, want[i])
		}
		raw := line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)
		if ansi.Strip(raw) != lines[i] {
			t.Errorf("line %d: source view %q, want %q", i+1, ansi.Strip(raw), lines[i])
		}
	}

	for i, level := range map[int]int{7: 1, 8: 1, 10: 2, 11: 2} {
		rendered := parsed.lines[i].render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
		runes, styles := renderedCells(rendered)
		color := markdownHeadingStyle(level).GetForeground()
		for j, r := range runes {
			if r != ' ' && !sameColor(styles[j].Fg, color) {
				t.Errorf("line %d: %q has foreground %v, want H%d color %v", i+1, r, styles[j].Fg, level, color)
			}
		}
	}

	rule := &parsed.lines[8]
	content := rule.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
	rows := rule.wrapRows(content, 6, 0)
	if len(rows) != 1 || ansi.Strip(rows[0]) != "════" {
		t.Errorf("wrapped Setext rule = %q, want one four-cell rule", rows)
	}
}

func TestRenderedMarkdownHeadingBands(t *testing.T) {
	app := outlineTestApp(t, "Intro.\n\n# First\n\n## Second\nBody.\n\nThird\n-----\n\nClosing text.\n")
	layout := &app.contentLayout
	lines := strings.Split(app.contentViewport.GetContent(), "\n")
	width := app.contentViewport.Width() - layout.gutter
	if first, second := layout.lineRanges[3], layout.lineRanges[5]; second.start-first.start != 2 {
		t.Fatalf("shared blank line was expanded to %d rows", second.start-first.start-1)
	}
	cell := func(row int) string {
		return ansi.Cut(lines[row], layout.gutter, app.contentViewport.Width())
	}
	for _, test := range []struct {
		line, rowOffset int
		glyph           string
		level, marker   int
	}{
		{4, 0, "▂", 1, 1}, {5, 1, "▀", 2, 2},
	} {
		row := layout.lineRanges[test.line].start + test.rowOffset
		band := cell(row)
		if got := ansi.Strip(band); got != strings.Repeat(test.glyph, width) {
			t.Errorf("line %d row %d = %q, want a full-width %q band", test.line, row, got, test.glyph)
		}
		_, styles := renderedCells(band)
		for column, style := range styles {
			want := headingBandColor(test.level)
			if column < test.marker {
				want = headingMarkerColor(test.level)
			}
			got := style.Fg
			if test.glyph == "▂" {
				got = style.Bg
			}
			if !sameColor(got, want) {
				t.Errorf("line %d edge column %d has color %v, want %v", test.line, column, got, want)
				break
			}
		}
	}
	if got := ansi.Strip(cell(layout.lineRanges[2].start)); strings.TrimSpace(got) != "" {
		t.Errorf("blank line before the heading displays %q", got)
	}
	if got := ansi.Strip(cell(layout.lineRanges[10].start)); strings.TrimSpace(got) != "" {
		t.Errorf("blank line after the Setext underline displays %q", got)
	}
	for _, n := range []int{3, 5, 8, 9} {
		line := app.tab().markdownParsedLine(n, false)
		row := layout.lineRanges[n].start
		_, styles := renderedCells(cell(row))
		for _, style := range styles {
			if !sameColor(style.Bg, headingBandColor(line.headingLevel)) {
				t.Errorf("line %d has background %v, want heading tint", n, style.Bg)
				break
			}
		}
	}
	for _, span := range layout.textSpans {
		if span.ref.line == 3 && span.text != "█ First" || span.ref.line == 5 && span.text != "██ Second" {
			t.Errorf("heading decoration entered selectable text: %q", span.text)
		}
	}
	app.tab().markdownSourceView = true
	app.rebuildContent()
	raw := ansi.Strip(app.contentViewport.GetContent())
	if !strings.Contains(raw, "## Second") || strings.ContainsAny(raw, "▂▀▅▆▔█") {
		t.Errorf("source view includes heading decorations:\n%s", raw)
	}
}

func TestChangedMarkdownHeadingBands(t *testing.T) {
	const patch = "diff --git a/notes.md b/notes.md\n--- a/notes.md\n+++ b/notes.md\n@@ -1,5 +1,5 @@\n Intro\n \n-# Removed\n+## Added\n \n After\n"
	for _, test := range []struct {
		name  string
		split bool
	}{
		{name: "unified"},
		{name: "split", split: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := patchApp(t, patch)
			app.width, app.height, app.split = 160, 35, test.split
			app.recalculateLayout()
			app.rebuildContent()
			layout := &app.contentLayout
			rows := strings.Split(app.contentViewport.GetContent(), "\n")
			checked := 0
			for _, span := range layout.textSpans {
				if span.ref.line != 3 {
					continue
				}
				level, marker := 2, "+"
				if span.ref.side == "old" {
					level, marker = 1, "-"
				}
				start := span.left - layout.gutter
				row := rows[span.row]
				if gutter := ansi.Strip(ansi.Cut(row, start, span.left)); !strings.Contains(gutter, marker) {
					t.Errorf("heading gutter = %q, want %q", gutter, marker)
				}
				_, cells := renderedCells(ansi.Cut(row, span.left, app.sourceColumnRight(span, app.contentViewport.Width())))
				for column, style := range cells {
					if !sameColor(style.Bg, headingBandColor(level)) {
						t.Fatalf("%s heading at column %d has background %v, want heading tint", marker, column, style.Bg)
					}
				}
				checked++
			}
			if checked != 2 {
				t.Fatalf("checked %d heading rows, want 2", checked)
			}
		})
	}
}

func TestMarkdownHeadingEdgeAlignsWithQuotedMarker(t *testing.T) {
	parsed := parseMarkdownSource([]string{"> ## Quoted", "", "Next paragraph."}, nil)
	edge := parsed.lines[1].headingEdge
	if edge == nil {
		t.Fatal("the blank line after the heading has no lower edge")
	}
	_, styles := renderedCells(edge.renderHeadingEdge(8, headingCursorNone))
	if len(styles) != 8 {
		t.Fatalf("edge has %d cells, want 8", len(styles))
	}
	for column, style := range styles {
		want := headingBandColor(2)
		if column == 2 || column == 3 {
			want = headingMarkerColor(2)
		}
		if !sameColor(style.Fg, want) {
			t.Errorf("edge column %d has color %v, want %v", column, style.Fg, want)
		}
	}
}

func TestMarkdownHeadingCursorCoversLowerEdge(t *testing.T) {
	app := outlineTestApp(t, "# First\n\n## Second\nParagraph.\n")
	app.focused = contentPane
	for _, test := range []struct {
		line, level int
		synthetic   bool
	}{
		{1, 1, false}, {3, 2, true},
	} {
		app.tab().cursorLine = test.line
		app.rebuildContent()
		layout := app.contentLayout
		rows := strings.Split(app.contentViewport.GetContent(), "\n")
		for _, line := range []int{1, 3} {
			row := rows[layout.lineRanges[line].start+1]
			body := ansi.Cut(row, layout.gutter, app.contentViewport.Width())
			_, styles := renderedCells(body)
			if len(styles) != app.contentViewport.Width()-layout.gutter {
				t.Fatalf("line %d: lower edge has %d cells", line, len(styles))
			}
			if line != test.line {
				if sameColor(styles[0].Fg, buttonBackground) || sameColor(styles[0].Bg, buttonBackground) {
					t.Errorf("cursor on line %d also highlighted the edge below line %d", test.line, line)
				}
				continue
			}
			clear := terminalBackground
			if test.synthetic {
				clear = buttonBackground
			}
			for column, style := range styles {
				filled := buttonBackground
				if column < test.level {
					filled = headingMarkerColor(test.level)
				}
				// Both cases use inverse lower blocks to paint the top 6/8.
				if !sameColor(style.Bg, filled) || !sameColor(style.Fg, clear) {
					t.Errorf("line %d column %d: edge colors %v/%v, want cursor/background %v/%v",
						line, column, style.Bg, style.Fg, filled, clear)
					break
				}
			}
		}
	}
}

func TestMarkdownHeadingEdgeKeepsHeadingTintOnCursorRow(t *testing.T) {
	for _, tc := range []struct {
		heading string
		level   int
		glyph   rune
		inverse bool
	}{
		{"# Title", 1, '▂', true},
		{"## Title", 2, '▀', false},
	} {
		t.Run(tc.heading, func(t *testing.T) {
			app := outlineTestApp(t, tc.heading+"\n\nParagraph.\n")
			app.focused = contentPane
			app.tab().cursorLine = 2
			app.rebuildContent()
			row := strings.Split(app.contentViewport.GetContent(), "\n")[app.contentLayout.lineRanges[2].start]
			glyphs, cells := renderedCells(ansi.Cut(row, app.contentLayout.gutter, app.contentViewport.Width()))
			if len(cells) != app.contentViewport.Width()-app.contentLayout.gutter {
				t.Fatalf("the heading edge has %d cells", len(cells))
			}
			for column, cell := range cells {
				upper, lower := cell.Fg, cell.Bg
				if tc.inverse {
					upper, lower = cell.Bg, cell.Fg
				}
				level := tc.level
				wantUpper := headingBandColor(level)
				if column < level {
					wantUpper = headingMarkerColor(level)
				}
				if glyphs[column] != tc.glyph || !sameColor(upper, wantUpper) || !sameColor(lower, buttonBackground) {
					t.Fatalf("column %d has upper/lower colors %v/%v, want %v/%v", column, upper, lower, wantUpper, buttonBackground)
				}
			}
		})
	}
}

func TestMarkdownHeadingCursorAlignsWithCommentGutter(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wrapWidth int
		blank     bool
		comment   bool
	}{
		{name: "wrapped synthetic edge", wrapWidth: 40},
		{name: "comment on a real blank edge", blank: true, comment: true},
		{name: "wrapped heading with a comment", wrapWidth: 40, blank: true, comment: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "Paragraph.\n"
			if tc.blank {
				body = "\n" + body
			}
			app := setupPrivateAppWithDoc(t, "## Heading\n"+body)
			app.viewMode, app.focused, app.maxWrapWidth = true, contentPane, tc.wrapWidth
			if tc.comment {
				app.tab().state.Comments = []review.Comment{{ID: "thread", StartLine: 1, EndLine: 2, Body: "Example"}}
			}
			app.width, app.height = 126, 35
			app.tab().cursorLine = 1
			app.recalculateLayout()
			app.rebuildContent()
			left, top, _, _ := app.contentBounds()
			rows := strings.Split(app.View().Content, "\n")
			gutter := app.contentPaneWidth() - 2
			bodyEnd := gutter
			if tc.comment {
				bodyEnd -= 2
			}
			at := top + app.contentLayout.lineRanges[1].start
			canvas := lipgloss.NewCanvas(app.width, 2)
			canvas.Compose(lipgloss.NewLayer(strings.Join(rows[at:at+2], "\n")))
			heading, edge := canvas.CellAt(left+bodyEnd-1, 0), canvas.CellAt(left+bodyEnd-1, 1)
			if !sameColor(heading.Style.Bg, buttonBackground) ||
				(edge.Content != "▂" && edge.Content != "▀") ||
				!sameColor(edge.Style.Bg, buttonBackground) && !sameColor(edge.Style.Fg, buttonBackground) {
				t.Errorf("heading and its lower edge do not both reach source column %d", bodyEnd)
			}
			if tc.comment {
				mark := canvas.CellAt(left+bodyEnd, 1)
				if canvas.CellAt(left+bodyEnd, 0).Style.Bg != nil || mark.Style.Bg != nil || mark.Content != "💬" {
					t.Error("the comment gutter is misplaced or covered by the cursor")
				}
				app = clickMouse(app, left+gutter-1, at+1)
				if app.editingID != "thread" || app.modal == noModal {
					t.Error("clicking the gutter did not open the comment")
				}
			}
		})
	}
}

func TestSplitHeadingCursorSkipsEmptyCells(t *testing.T) {
	const prefix = "diff --git a/notes.md b/notes.md\n--- a/notes.md\n+++ b/notes.md\n@@ -1,3 +1,3 @@\n Intro.\n"
	old := "## A heading with a common beginning and " + strings.Repeat("more text ", 15)
	app := patchApp(t, prefix+"-"+old+"\n+## A heading with a common beginning\n Following.\n")
	app.tab().pairedLines = map[int]int{2: 2}
	app.width, app.height, app.split, app.focused = 126, 35, true, contentPane
	app.tab().cursorLine = 2
	app.recalculateLayout()
	app.rebuildContent()
	rows := strings.Split(app.contentViewport.GetContent(), "\n")
	blankRows := 0
	for i, columns := range app.contentLayout.columns {
		if columns.left.line != 2 || columns.left.side != "old" {
			continue
		}
		cell := ansi.Cut(rows[i], columns.split+3, app.contentViewport.Width())
		if strings.TrimSpace(ansi.Strip(cell)) != "" {
			continue
		}
		blankRows++
		_, styles := renderedCells(cell)
		for _, style := range styles {
			if sameColor(style.Bg, buttonBackground) {
				t.Fatal("the cursor fills an empty cell after the right heading")
			}
		}
	}
	if blankRows == 0 {
		t.Fatal("the longer left heading did not produce empty right cells")
	}
}

func sourceWordStyle(t *testing.T, rendered, word string) uv.Style {
	t.Helper()
	runes, styles := renderedCells(rendered)
	plain := string(runes)
	at := strings.Index(plain, word)
	if at < 0 {
		t.Fatalf("missing %q in %q", word, plain)
	}
	return styles[len([]rune(plain[:at]))]
}
