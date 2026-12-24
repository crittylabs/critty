package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestLineEndingsInFileHeaderAndSourceRows(t *testing.T) {
	const path = "sample.go"
	for label, ending := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		t.Run(label, func(t *testing.T) {
			app := NewApp(path, AppConfig{})
			app.width, app.height = 90, 24
			source := "package sample" + ending + "// A comment" + ending
			app.tab().doc = document.FromContent(path, []byte(source))
			app.recalculateLayout()
			app.rebuildContent()
			header, _ := app.renderFileHeader()
			content := ansi.Strip(app.contentViewport.GetContent())
			if !strings.Contains(ansi.Strip(header), label+" "+app.icons.Glyph(icons.DividerLeft, "·")+" Go") ||
				!strings.Contains(content, "package sample") || strings.Contains(content, "^M") {
				t.Fatalf("header = %q, content = %q", ansi.Strip(header), content)
			}
			app.tab().isBinary = true
			header, _ = app.renderFileHeader()
			if strings.Contains(ansi.Strip(header), " "+label+" ") {
				t.Fatalf("binary header has a line ending label: %q", ansi.Strip(header))
			}
		})
	}
}

func TestCodeCursorRepaintMatchesFullRebuild(t *testing.T) {
	const path = "sample.go"
	previous := "package sample\n// " + strings.Repeat("old words ", 12)
	current := "package sample\n// " + strings.Repeat("new words ", 12)
	for _, hideNumbers := range []bool{false, true} {
		makeApp := func() AppModel {
			app := NewApp(path, AppConfig{})
			app.width, app.height = 80, 24
			tab := app.tab()
			tab.doc = document.FromContent(path, []byte(current))
			tab.state = &fileReview{}
			tab.diff = gitpkg.CompareText(previous, current)
			tab.setDisplayLines(tab.diff)
			app.hideLineNumbers = hideNumbers
			app.recalculateLayout()
			app.rebuildContent()
			return app
		}
		app, reference := makeApp(), makeApp()
		for _, cursor := range []lineRef{{line: 2, side: "old"}, {line: 2}, {line: 1}, {line: 2}} {
			app.tab().cursorLine, app.tab().cursorSide = cursor.line, cursor.side
			if !app.repaintCodeCursor() {
				t.Fatalf("hideNumbers=%t, cursor=%+v: repaint unavailable", hideNumbers, cursor)
			}
			fast := uv.NewStyledString(app.contentViewport.GetContent()).Lines(ansi.GraphemeWidth)
			reference.tab().cursorLine, reference.tab().cursorSide = cursor.line, cursor.side
			reference.rebuildContent()
			full := uv.NewStyledString(reference.contentViewport.GetContent()).Lines(ansi.GraphemeWidth)
			if !reflect.DeepEqual(fast, full) {
				t.Fatalf("hideNumbers=%t, cursor=%+v: repaint differs from full rebuild", hideNumbers, cursor)
			}
		}
	}
}

func TestSourceWrapMarkIsNotSelectable(t *testing.T) {
	var rendered strings.Builder
	layout := newRenderedContentLayout()
	layout.gutter = 1
	target := contentMouseTarget{line: 1}
	layout.appendWrappedSourceBlock(&rendered, " first", target, 8)
	layout.appendWrappedSourceBlock(&rendered, " second", target, 0)
	if got := ansi.Strip(rendered.String()); !strings.Contains(got, " first↩\n second") {
		t.Fatalf("wrapped source = %q", got)
	}
	if span := layout.textSpans[0]; span.text != "first" {
		t.Fatalf("wrapped source span = %q", span.text)
	}
	cell := diffCellRow{text: " after", continues: true}
	if got := ansi.Strip(cell.fit(7)); got != " after↩" {
		t.Fatalf("wrapped diff cell = %q", got)
	}
}

func TestCodeDiffWrapPreservesSpaces(t *testing.T) {
	const width = 32
	full := strings.Repeat("x", width)
	tail := strings.Repeat("y", width-3)
	patch := "diff --git a/sample.rb b/sample.rb\n--- a/sample.rb\n+++ b/sample.rb\n" +
		"@@ -1,2 +1,2 @@\n " + full + " end\n-before " + tail + "\n+after " + tail + "\n"
	app := patchApp(t, patch)
	for _, split := range []bool{false, true} {
		app.split = split
		app.maxWrapWidth = width
		if split {
			app.maxWrapWidth = 2*width + app.sourceGutterWidth() + 4
		}
		app.rebuildContent()
		if app.alternateDiff(app.tab()) != split {
			t.Fatalf("split=%t: unexpected diff layout", split)
		}
		content := ansi.Strip(app.contentViewport.GetContent())
		for _, tc := range []struct {
			ref   lineRef
			parts []string
		}{
			{lineRef{line: 1}, []string{full, " end"}},
			{lineRef{line: 2, side: "old"}, []string{"before ", tail}},
			{lineRef{line: 2}, []string{"after ", tail}},
		} {
			var parts []string
			for _, span := range app.contentLayout.textSpans {
				if span.ref == tc.ref {
					parts = append(parts, span.text)
				}
			}
			if !slices.Equal(parts, tc.parts) {
				t.Errorf("split=%t, ref=%+v: selectable text = %q, want %q", split, tc.ref, parts, tc.parts)
			}
		}
		if !strings.Contains(content, "before ↩") || !strings.Contains(content, "after ↩") {
			t.Errorf("split=%t: wrap marks did not follow the spaces", split)
		}
	}
}

func TestExactWidthSourceLinesDoNotWrapAtNewline(t *testing.T) {
	const width = 24
	line := strings.Repeat("界", width/2)
	body := line + "\n\n```text\n" + line + "\n```\n"
	story := review.AttachedDocument{ID: "a_story", Name: "story.md", Story: true, Content: body}
	app := NewApp("source.md", AppConfig{Documents: []review.AttachedDocument{story}, MaxWrapWidth: width})
	for i := range app.tabs {
		tab := &app.tabs[i]
		tab.state = &fileReview{}
		tab.doc = document.FromContent(tab.path, []byte(body))
	}
	app.width, app.height = 100, 25
	app.recalculateLayout()
	app.rebuildContent()

	for name, pane := range map[string]struct {
		layout  renderedContentLayout
		content string
	}{
		"content": {app.contentLayout, app.contentViewport.GetContent()},
		"Story":   {app.story.layout, app.story.viewport.GetContent()},
	} {
		t.Run(name, func(t *testing.T) {
			rows := strings.Split(pane.content, "\n")
			for _, source := range []int{1, 4} {
				row := pane.layout.lineRanges[source]
				if row.end != row.start+1 || !strings.Contains(ansi.Strip(rows[row.start]), line) || strings.ContainsAny(rows[row.start], "↩↪") {
					t.Fatalf("line %d should fit on one row without a continuation: %q", source, rows[row.start:row.end])
				}
			}
			blank := pane.layout.lineRanges[2]
			if blank.end != blank.start+1 {
				t.Fatal("explicit blank line was lost")
			}
		})
	}
}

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
			marker := "∅"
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

func TestDiffEndOfFileMarkers(t *testing.T) {
	t.Parallel()
	const header = "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1 +1 @@\n"
	const noNewline = "\\ No newline at end of file\n"
	for _, oldNoNewline := range []bool{false, true} {
		patch := header + "-old value\n"
		if oldNoNewline {
			patch += noNewline
		}
		patch += "+new value\n" + noNewline
		for _, split := range []bool{false, true} {
			app := patchApp(t, patch)
			app.icons = icons.Plain
			app.split = split
			app.rebuildContent()
			plain := ansi.Strip(app.contentViewport.GetContent())
			if strings.Contains(plain, "old value"+app.icons.EOF()) != oldNoNewline ||
				!strings.Contains(plain, "new value"+app.icons.EOF()) {
				t.Fatalf("split=%t, old no newline=%t: incorrect EOF markers:\n%s", split, oldNoNewline, plain)
			}
			for _, span := range app.contentLayout.textSpans {
				if strings.Contains(span.text, app.icons.EOF()) {
					t.Fatalf("EOF marker entered selectable text: %+v", span)
				}
			}
		}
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
	for _, tc := range []struct {
		name, source, want string
	}{
		{"code", "before `code with several words across rows` after", "before ▍code with several words across rows▋ after"},
		{"bold", "before **bold with several words across rows** after", "before bold with several words across rows after"},
		{"link", "before [a label with several words across rows](https://example.org/a_(b)) after", "before a label with several words across rows ↗ after"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newScrollTestApp("test.md", []string{tc.source, "tail"}, true, 32, 24)
			app.tab().deletedAfter = map[int][]gitpkg.DeletedLine{
				0: {{OldLineNum: 1, Content: tc.source}},
			}
			app.rebuildContent()

			rows := strings.Split(app.contentViewport.GetContent(), "\n")
			want := strings.Join(strings.Fields(tc.want), "")
			for side, rowRange := range map[string]renderedRange{
				"current": app.contentLayout.lineRanges[1],
				"deleted": app.contentLayout.oldRanges[1],
			} {
				if rowRange.end-rowRange.start < 2 {
					t.Fatalf("%s line did not wrap: %+v", side, rowRange)
				}
				var text strings.Builder
				for _, row := range rows[rowRange.start:rowRange.end] {
					content := ansi.Cut(row, app.sourceGutterWidth(), ansi.StringWidth(row))
					text.WriteString(strings.Join(strings.Fields(strings.TrimSuffix(strings.TrimSpace(ansi.Strip(content)), "↩")), ""))
				}
				if got := text.String(); got != want {
					t.Fatalf("%s wrapped text = %q, want %q", side, got, want)
				}
			}
			tail := app.contentLayout.lineRanges[2]
			if tail.end-tail.start != 1 {
				t.Fatalf("tail line did not occupy one row: %+v", tail)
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
					} else if strings.TrimSpace(cell.Content) != "" && cell.Content != "↩" {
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
			line := &parseMarkdownSource([]string{tc.want}, nil).lines[0]
			got := line.render(tc.segments, diffCommonTextBg, tc.changed, nil)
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
	line := &parseMarkdownSource([]string{segments[0].Content + segments[1].Content}, nil).lines[0]
	rendered := line.render(segments, diffCommonTextBg, diffAddedTextBg, nil)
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
	t.Parallel()
	for _, kind := range []string{"source", "empty", "deleted", "binary", "removed"} {
		t.Run(kind, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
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
	if !strings.Contains(ansi.Strip(box), "✅ Resolve") {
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

func TestInlineCommentHeaderShowsThreadSizeBesideLabel(t *testing.T) {
	for _, tt := range []struct {
		symbols        icons.Set
		badge, divider string
	}{
		{icons.Nerd, "2", ""},
		{icons.Plain, "(2)", "›"},
	} {
		app := AppModel{icons: tt.symbols}
		ann := annotation{line: 5, round: 2}
		withoutReply := app.inlineCommentLabels(ann, "L5", false)[0]
		ann.replies = []review.Reply{{Body: "Follow-up"}}
		withReply := app.inlineCommentLabels(ann, "L5", false)[0]
		if strings.Contains(ansi.Strip(withoutReply), tt.badge) || !strings.Contains(ansi.Strip(withReply), tt.badge) {
			t.Fatalf("thread size badge: without=%q, with=%q", withoutReply, withReply)
		}
		for _, header := range []string{withoutReply, withReply} {
			background := sourceWordStyle(t, header, "L5").Bg
			for _, segment := range []string{tt.divider, "Round 2"} {
				if got := sourceWordStyle(t, header, segment).Bg; !sameColor(got, background) {
					t.Errorf("comment header segment %q has background %v, want %v", segment, got, background)
				}
			}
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
