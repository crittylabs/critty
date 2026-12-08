package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/icons"
	"github.com/crittylabs/critty/v2/internal/review"
)

func TestEndOfFileRowHasNoLineNumber(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		lines      int
		eof        bool
		symbols    icons.Set
	}{
		{"final newline", "first\n", 1, true, icons.Plain},
		{"final newline with Nerd Fonts", "first\n", 1, true, icons.Nerd},
		{"real blank line", "first\n\n", 2, true, icons.Plain},
		{"no final newline", "first", 1, false, icons.Plain},
		{"no final newline with Nerd Fonts", "first\nlast", 2, false, icons.Nerd},
		{"wrapped without final newline", strings.Repeat("word ", 20) + "last", 1, false, icons.Plain},
		{"empty file", "", 0, true, icons.Plain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := "☒"
			if tc.symbols == icons.Nerd {
				marker = ""
			}
			app := newScrollTestApp("sample.txt", strings.Split(tc.text, "\n"), false, 80, 12)
			app.icons = tc.symbols
			app.tab().cursorLine = 1
			app.rebuildContent()
			if tc.lines > 0 {
				line := app.contentLayout.lineRanges[tc.lines].start
				visible := strings.Split(app.contentViewport.View(), "\n")
				if !strings.Contains(ansi.Strip(ansi.Cut(visible[line], 0, gutterWidth)), fmt.Sprint(tc.lines)) {
					t.Fatalf("source line %d has no number: %q", tc.lines, visible[line])
				}
			}
			wantHeader := fmt.Sprintf("1:%d", tc.lines)
			if tc.eof {
				row := app.contentLayout.lineRanges[tc.lines+1].start
				app.tab().cursorLine = tc.lines + 1
				app.rebuildContent()
				visible := strings.Split(app.contentViewport.View(), "\n")
				if strings.TrimRight(ansi.Strip(visible[row]), " ") != strings.Repeat(" ", gutterWidth)+marker {
					t.Fatalf("EOF row must show only the marker after the gutter: %q", visible[row])
				}
				canvas := lipgloss.NewCanvas(80, 1)
				canvas.Compose(lipgloss.NewLayer(visible[row]))
				cell := canvas.CellAt(gutterWidth, 0)
				if cell == nil || cell.Content != marker || cell.Style.Fg != endOfFileStyle.GetForeground() ||
					cell.Style.Bg != buttonBackground || cell.Style.Attrs&uv.AttrReverse != 0 {
					t.Fatalf("current EOF row must use the source cursor background: %q", visible[row])
				}
				if tc.lines > 0 {
					app.tab().cursorLine = tc.lines
					app.rebuildContent()
					unfocused := strings.Split(app.contentViewport.View(), "\n")[row]
					canvas = lipgloss.NewCanvas(80, 1)
					canvas.Compose(lipgloss.NewLayer(unfocused))
					cell = canvas.CellAt(gutterWidth, 0)
					if strings.TrimSpace(ansi.Strip(unfocused)) != "" || (cell != nil && cell.Style.Bg == buttonBackground) {
						t.Fatalf("inactive EOF row must be blank: %q", unfocused)
					}
					app.tab().cursorLine = tc.lines + 1
				}
				wantHeader = fmt.Sprintf("EOF:%d", tc.lines)
			} else {
				row := app.contentLayout.lineRanges[tc.lines].end - 1
				visible := strings.Split(app.contentViewport.View(), "\n")
				lastWord := tc.text[strings.LastIndexAny(tc.text, " \n")+1:]
				if !strings.HasSuffix(strings.TrimRight(ansi.Strip(visible[row]), " "), lastWord+marker) {
					t.Fatalf("EOF marker must follow the last letter: %q", visible[row])
				}
			}
			for _, span := range app.contentLayout.textSpans {
				if strings.Contains(span.text, marker) {
					t.Fatalf("EOF marker entered the selectable text: %+v", span)
				}
			}
			position, _ := app.headerPosition(headerPercentStyle())
			if !strings.Contains(ansi.Strip(position), wantHeader) {
				t.Fatalf("header position = %q, want %q", ansi.Strip(position), wantHeader)
			}
		})
	}
}

func TestRenderedContentLayoutTracksWrappedLines(t *testing.T) {
	for _, tt := range []struct {
		path     string
		long     string
		markdown bool
	}{
		{"test.go", strings.Repeat("x", 500), false},
		{"test.md", strings.Repeat("word ", 100), true},
	} {
		t.Run(tt.path, func(t *testing.T) {
			app := newScrollTestApp(tt.path, []string{"short", tt.long, "short"}, tt.markdown, 80, 24)
			if !tt.markdown {
				app.tabs[0].chromaLines[1] = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(tt.long)
				app.tabs[0].changedLines = map[int]bool{2: true}
			}
			app.rebuildContent()
			if r := app.contentLayout.lineRanges[2]; r.end-r.start <= 1 {
				t.Error("expected multiple rendered rows for the wrapped line")
			}
			for _, line := range []int{1, 3} {
				if r := app.contentLayout.lineRanges[line]; r.end-r.start != 1 {
					t.Errorf("line %d occupies %d rows, want 1", line, r.end-r.start)
				}
			}
			if tt.markdown {
				return
			}
			if got := strings.Count(app.contentViewport.View(), "x"); got != len(tt.long) {
				t.Errorf("rendered %d of %d highlighted characters", got, len(tt.long))
			}
		})
	}
}

func TestMarkdownInlineFormattingAcrossWrap(t *testing.T) {
	for _, source := range []string{
		"before `code with several words across rows` after",
		"before **bold with several words across rows** after",
		"before [a label with several words across rows](https://example.org/a_(b)) after",
	} {
		t.Run(source, func(t *testing.T) {
			app := newScrollTestApp("test.md", []string{source, ""}, true, 32, 24)
			app.rebuildContent()
			want := strings.Join(strings.Fields(ansi.Strip(highlightMarkdown(source))), "")
			var text strings.Builder
			rows := strings.Split(app.contentViewport.GetContent(), "\n")
			sourceRows := app.contentLayout.lineRanges[1]
			for _, row := range rows[sourceRows.start:sourceRows.end] {
				// Content rows have a seven-column source gutter.
				text.WriteString(strings.Join(strings.Fields(ansi.Strip(ansi.Cut(row, 7, 1000))), ""))
			}
			if got := text.String(); got != want {
				t.Fatalf("wrapped text = %q, want %q", got, want)
			}
			deleted := strings.Join(deletedDisplayLines(source, "", nil, true, 20, nil), "")
			if got := strings.Join(strings.Fields(ansi.Strip(deleted)), ""); got != want {
				t.Fatalf("deleted text = %q, want %q", got, want)
			}
		})
	}
}

func TestWrappedMarkdownCells(t *testing.T) {
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		for _, source := range []string{
			"**日本語 é bold words across several wrapped rows**",
			"`日本語 é code words across several wrapped rows`",
			"[日本語 é linked words across several wrapped rows](https://example.org/a_(b))",
		} {
			app := newScrollTestApp("test.md", []string{source, "plain tail"}, true, 32, 24)
			app.rebuildContent()
			rows := uv.NewStyledString(app.contentViewport.GetContent()).Lines(ansi.GraphemeWidth)
			for y, row := range rows {
				x := 0
				for _, cell := range row {
					if x < 7 || y >= app.contentLayout.lineRanges[1].end {
						if cell.Link.URL != "" {
							t.Fatalf("link leaked to gutter or next line: (%d,%d) %+v", x, y, cell)
						}
					} else if strings.TrimSpace(cell.Content) != "" {
						switch source[0] {
						case '*':
							if cell.Style.Attrs&uv.AttrBold == 0 {
								t.Fatalf("bold lost after wrapping at (%d,%d)", x, y)
							}
						case '`':
							if cell.Style.Fg == nil {
								t.Fatalf("code style lost after wrapping at (%d,%d)", x, y)
							}
						case '[':
							if cell.Link.URL != "https://example.org/a_(b)" {
								t.Fatalf("link lost after wrapping at (%d,%d): %q", x, y, cell.Link.URL)
							}
						}
					}
					x += max(1, cell.Width)
				}
			}
		}
	}
}

func TestDeletedMarkdownLinesWrap(t *testing.T) {
	longLine := strings.Repeat("word ", 100)
	app := newScrollTestApp("test.md", []string{"current"}, true, 80, 24)
	app.tabs[0].deletedAfter = map[int][]gitpkg.DeletedLine{
		0: {{OldLineNum: 1, Content: longLine}},
	}

	lines := deletedDisplayLines(longLine, "", nil, true, app.contentViewport.Width()-8, nil)
	if len(lines) < 2 {
		t.Fatalf("expected deleted Markdown line to wrap, got %d display line", len(lines))
	}
	app.rebuildContent()
	oldRange := app.contentLayout.oldRanges[1]
	if got := oldRange.end - oldRange.start; got != len(lines) {
		t.Errorf("deleted line range has %d rows, want %d", got, len(lines))
	}
	if got := app.contentLayout.lineRanges[1].end - app.contentLayout.lineRanges[1].start; got != 1 {
		t.Errorf("source line range has %d rows, want 1", got)
	}
}

func TestInlineDiffDisplayLinesPreserveTextAndBackgrounds(t *testing.T) {
	initAdaptiveStyles(true)
	before := "Review code files with your coding agent."
	after := "Review more pages with your coding agent."
	patch, err := gitpkg.ParsePatch(strings.NewReader("diff --git a/README.md b/README.md\n--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-" + before + "\n+" + after + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	commonBackground := bgToAnsi(diffCommonTextBg.GetBackground())
	if commonBackground == bgToAnsi(diffChangedLineBg.GetBackground()) ||
		commonBackground == bgToAnsi(diffDeletedLineBg.GetBackground()) {
		t.Fatal("expected replacement-line common text to use a neutral background")
	}
	diff := patch.Files[0].Diff
	for _, tc := range []struct {
		name, want string
		segments   []gitpkg.InlineSegment
		changed    lipgloss.Style
	}{
		{"old", before, diff.DeletedAfter[0][0].Inline, diffDeletedTextBg},
		{"new", after, diff.InlineChanges[1], diffAddedTextBg},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(inlineDiffDisplayLines(tc.segments, true, 80, diffCommonTextBg, tc.changed, nil), "\n")
			if text := ansi.Strip(got); text != tc.want {
				t.Fatalf("rendered text = %q, want %q", text, tc.want)
			}
			changedBackground := bgToAnsi(tc.changed.GetBackground())
			if commonBackground == changedBackground {
				t.Fatal("expected common and changed text to use distinct backgrounds")
			}
			if !strings.Contains(got, commonBackground) || !strings.Contains(got, changedBackground) {
				t.Errorf("rendered line does not contain both backgrounds: %q", got)
			}
			runes, styles := renderedCells(got)
			for i, r := range runes {
				if r != ' ' {
					continue
				}
				want := diffCommonTextBg.GetBackground()
				if i == len("Review code") {
					want = tc.changed.GetBackground()
				}
				if !sameColor(styles[i].Bg, want) {
					t.Errorf("space at %d has the wrong background", i)
				}
			}
		})
	}
}

func TestInlineDiffMarkdownRestoresSegmentBackgrounds(t *testing.T) {
	initAdaptiveStyles(true)
	segments := []gitpkg.InlineSegment{
		{Content: "- **common** `code` tail ", Changed: false},
		{Content: "**changed** `code` tail", Changed: true},
	}
	rendered := strings.Join(inlineDiffDisplayLines(
		segments, true, 200, diffCommonTextBg, diffAddedTextBg, nil), "\n")
	commonBackground := bgToAnsi(diffCommonTextBg.GetBackground())
	changedBackground := bgToAnsi(diffAddedTextBg.GetBackground())
	if !strings.Contains(rendered, "\x1b[m"+commonBackground) {
		t.Fatalf("common background was not restored after Markdown style reset: %q", rendered)
	}
	if !strings.Contains(rendered, "\x1b[m"+changedBackground) {
		t.Fatalf("changed background was not restored after Markdown style reset: %q", rendered)
	}
}

func TestInlineBackgroundResumesAfterInlineCode(t *testing.T) {
	initAdaptiveStyles(true)
	base := bgToAnsi(diffChangedLineBg.GetBackground())
	rendered := inlineBackground(diffChangedLineBg, "before "+mdCodeStyle.Render("code")+" after")
	beforeAfter := rendered[:strings.Index(rendered, "after")]
	reset := strings.LastIndex(beforeAfter, "\x1b[m")
	if reset < 0 {
		t.Fatalf("inline code has no background reset: %q", rendered)
	}
	if resumed := strings.LastIndex(beforeAfter, base); resumed < reset {
		t.Fatalf("line background was not resumed after inline code: %q", rendered)
	}
}

func TestFileCommentsRenderBeforeContent(t *testing.T) {
	for _, kind := range []string{"source", "empty", "deleted", "binary", "removed"} {
		t.Run(kind, func(t *testing.T) {
			app := setupAppWithDoc(t, "source\n")
			app.width, app.height = 100, 26
			app.recalculateLayout()
			switch kind {
			case "empty", "deleted":
				app.tab().doc.Lines = nil
				if kind == "deleted" {
					app.tab().deletedAfter = map[int][]gitpkg.DeletedLine{0: {{OldLineNum: 1, Content: "deleted"}}}
				}
			case "binary":
				app.tab().isBinary, app.tab().doc = true, nil
			case "removed":
				app.tab().outsideChanges, app.tab().doc = true, nil
			}
			app.tab().state.Comments = []review.Comment{
				{ID: "resolved", Scope: "file", Body: "older", Resolved: true},
				{ID: "open", Scope: "file", Body: "newer"},
			}
			app.rebuildContent()
			if row := app.contentLayout.rows[0]; !row.annotation || row.line != 0 || row.annotationIndex != 0 {
				t.Fatalf("first row = %+v, want first file comment", row)
			}
			app.selectComment(0, app.commentTargets(0)[1])
			if app.selectedCommentID() != "open" || !strings.Contains(app.contentViewport.View(), "newer") {
				t.Fatal("file comment navigation did not reveal the selected thread")
			}
			app = pressKey(app, 'V')
			for _, row := range app.contentLayout.rows {
				if row.annotation {
					t.Fatal("View mode retained a file comment box")
				}
			}
			if !app.viewMode || len(app.contentLayout.markers) != 1 || len(app.contentLayout.markers[0].ids) != 2 {
				t.Fatal("View mode lost file comment bubbles")
			}
			app.selectMarker([]string{"open"})
			if !app.viewMode || app.modal == noModal || app.editingID != "open" {
				t.Fatal("View mode could not open a file comment from its bubble")
			}
		})
	}
}

func TestRenderAnnotationBoxCollapsesResolvedThread(t *testing.T) {
	app, _ := newFinishTestApp(t, nil)
	ann := newAnnotation(review.Comment{
		ID: "c_resolved", StartLine: 1, EndLine: 1,
		Body: "please fix", Resolved: true,
		Replies: []review.Reply{{Author: "AI", Body: "fixed"}},
	})

	box, _ := app.renderAnnotationBox(ann, 40, false)
	if !strings.Contains(ansi.Strip(box), "☑︎ Resolve") {
		t.Fatalf("resolved annotation box = %q", box)
	}
	if strings.Contains(box, "please fix") || strings.Contains(box, "fixed") {
		t.Fatalf("resolved annotation body remained visible: %q", box)
	}
	if got := strings.Count(box, "\n"); got != 1 {
		t.Fatalf("resolved annotation box height = %d lines, want 1", got)
	}
	if plain := strings.TrimSpace(ansi.Strip(box)); !strings.HasPrefix(plain, "╺━") || !strings.HasSuffix(plain, "━╸") {
		t.Fatalf("folded resolved comment should have a heavy rule: %q", plain)
	}
	app.tab().foldedComments = map[string]bool{ann.id: true}
	ann.resolved = false
	box, _ = app.renderAnnotationBox(ann, 40, false)
	if plain := strings.TrimSpace(ansi.Strip(box)); !strings.HasPrefix(plain, "╶─") || !strings.HasSuffix(plain, "─╴") {
		t.Fatalf("folded unresolved comment should have a thin rule: %q", plain)
	}
}

func TestInlineCommentHeaderUsesDividersAndClosesWithTriangle(t *testing.T) {
	app := AppModel{icons: icons.Nerd}
	ann := annotation{line: 5, round: 1}
	labels := app.inlineCommentLabels(ann, "L5", false)
	const want = "  L5  Round 1 "
	if got := ansi.Strip(labels[0]); got != want {
		t.Fatalf("comment header = %q, want %q", got, want)
	}
	background := sourceWordStyle(t, labels[0], "").Bg
	for _, segment := range []string{"", "L5", "Round 1"} {
		if got := sourceWordStyle(t, labels[0], segment).Bg; !sameColor(got, background) {
			t.Errorf("comment header segment %q has background %v, want %v", segment, got, background)
		}
	}
}

func TestInlineCommentHeaderShowsThreadSizeBesideLabel(t *testing.T) {
	ann := annotation{line: 5, round: 2, replies: []review.Reply{{Body: "Follow-up"}}}
	for _, tt := range []struct {
		symbols icons.Set
		want    string
	}{
		{icons.Nerd, " 2  L5  Round 2 "},
		{icons.Plain, "▐💬 (2) › L5 › Round 2 ▌"},
	} {
		app := AppModel{icons: tt.symbols}
		if got := ansi.Strip(app.inlineCommentLabels(ann, "L5", false)[0]); got != tt.want {
			t.Errorf("header = %q, want %q", got, tt.want)
		}
	}
}

func TestInlineCommentHeaderButtonsShareBackground(t *testing.T) {
	defer initAdaptiveStylesWithBackground(terminalIsDark, terminalBackground)
	app := setupPrivateAppWithDoc(t, "source\n")
	comment := review.Comment{ID: "thread", StartLine: 1, Author: app.author, ReviewRound: app.reviewRound()}
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		for _, resolved := range []bool{false, true} {
			comment.Resolved = resolved
			app.tab().state.Comments = []review.Comment{comment}
			box, _ := app.renderAnnotationBox(newAnnotation(comment), 80, false)
			header, _, _ := strings.Cut(box, "\n")
			background := sourceWordStyle(t, header, "💬").Bg
			if (relativeLuminance(background) < 0.5) != dark {
				t.Errorf("dark=%t: heading has background %v", dark, background)
			}
			for _, label := range []string{"Resolve", "↑", "↓", app.icons.Trash()} {
				style := sourceWordStyle(t, header, label)
				if !sameColor(style.Bg, background) {
					t.Errorf("dark=%t, resolved=%t: %q has background %v, want %v", dark, resolved, label, style.Bg, background)
				}
				if !dark && contrastRatio(relativeLuminance(style.Fg), relativeLuminance(background)) < 4.5 {
					t.Errorf("light, resolved=%t: %q has insufficient contrast", resolved, label)
				}
			}
		}
	}
}

func TestDisplaySourceTextEscapesControlCharacters(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"plain", "plain"},
		{"a\tb", "a    b"},
		{"s/\r$//", "s/^M$//"},
		{"x\x00y\x7f", "x^@y^?"},
		{"one\ntwo", "one\ntwo"},
		{"\x1b[31mred\x1b[0m\t日本語", "\x1b[31mred\x1b[0m    日本語"},
	} {
		if got := displaySourceText(tt.in); got != tt.want {
			t.Errorf("displaySourceText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
