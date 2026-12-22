package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/icons"
)

const wrapWords = "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima"

func TestMixedJapaneseWrap(t *testing.T) {
	for _, lead := range []string{"Raycast 2.10", "npm ci、lint"} {
		source := lead + "の動作を確認しました。続けて設定を確認します。"
		line := &parseMarkdownSource([]string{source}, nil).lines[0]
		rows := line.wrapRows(line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil), 24, 0)
		if first := ansi.Strip(rows[0]); !strings.HasPrefix(first, lead+"の") {
			t.Errorf("first row = %q, want the Japanese text after %q", first, lead)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > 24 || strings.HasPrefix(ansi.Strip(row), "。") {
				t.Errorf("bad break in %q", ansi.Strip(row))
			}
		}
		if got := ansi.Strip(strings.Join(rows, "")); got != source {
			t.Errorf("wrapped text = %q, want %q", got, source)
		}
	}
}

func TestInlineCodeWrap(t *testing.T) {
	for _, tc := range []struct {
		source        string
		width         int
		first, second string
	}{
		{"Read `a/b` next", 8, "Read ", "▍a/b▋ "},
		{"Run `ls -a` now", 7, "Run ", "▍ls -a▋"},
		// A full row passes the space of its wrap to the next one.
		{"Read `a/b` next", 10, "Read ▍a/b▋", " next"},
		{"> use `界/e\u0301` now", 8, "▎ use ", "▎ ▍界/e\u0301▋"},
		{"Use `abcdefgh` now", 5, "Use ▍", "abcde"},
	} {
		line := &parseMarkdownSource([]string{tc.source}, nil).lines[0]
		rows := line.wrapRows(line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil), tc.width, 0)
		if len(rows) < 2 || ansi.Strip(rows[0]) != tc.first || ansi.Strip(rows[1]) != tc.second {
			t.Errorf("%q at width %d: rows = %q", tc.source, tc.width, ansi.Strip(strings.Join(rows, "\n")))
		}
	}
}

func TestWrapAtBreaksWithoutSpaces(t *testing.T) {
	for _, tc := range []struct {
		source, first string
		width         int
	}{
		{"See docs next", "See docs", 8},
		{"See docs/settings/display/colors", "See docs/settings/", 18},
		{"Read 安装指南并选择显示设置", "Read 安装", 9},
		{"See alpha\u200bbeta\u200bgamma", "See alpha\u200b", 10},
	} {
		rows := (proseLayout{}).rows(tc.source, tc.width)
		if rows[0] != tc.first {
			t.Errorf("wrap %q: first row = %q, want %q", tc.source, rows[0], tc.first)
		}
	}
}

func TestWrapLongEnglishWord(t *testing.T) {
	for _, tc := range []struct {
		source string
		rows   []string
	}{
		{"Try encyclopedia", []string{"Try", "encyclopedia"}},
		{"Try antidisestablishmentarianism", []string{"Try antidise", "stablishment", "arianism"}},
	} {
		got := (proseLayout{}).rows(tc.source, 12)
		for i := range got {
			got[i] = strings.TrimRight(got[i], " ")
		}
		if !slices.Equal(got, tc.rows) {
			t.Errorf("wrap %q: got %q, want %q", tc.source, got, tc.rows)
		}
	}
}

func TestJapaneseWrapPreservesLinkedGraphemes(t *testing.T) {
	const url = "https://example.org/"
	const text = "か\u3099👩‍💻「設定」を確認"
	styled := ansi.SetHyperlink(url) + "\x1b[1m" + text + "\x1b[m" + ansi.ResetHyperlink()
	rows := (proseLayout{}).rows(styled, 6)
	if got := ansi.Strip(strings.Join(rows, "")); got != text {
		t.Fatalf("wrapped text = %q", got)
	}
	for _, row := range rows {
		plain := ansi.Strip(row)
		if !strings.Contains(row, url) || ansi.StringWidth(row) > 6 || strings.HasSuffix(plain, "「") || strings.HasPrefix(plain, "」") {
			t.Errorf("bad linked row: %q", row)
		}
	}
	if !strings.Contains(ansi.Strip(rows[0]), "か\u3099👩‍💻") {
		t.Fatalf("split a grapheme: %q", rows[0])
	}
}

func TestWrappedFormLabelAlignment(t *testing.T) {
	label := strings.Repeat("項目を確認します。", 8)
	for _, nerd := range []bool{false, true} {
		app, _ := formTestAppWithContent(t, "  - [x] "+label+" <!-- form: id=check -->\n    追加の項目です。\n")
		app.icons, app.tab().symbols = icons.Set(nerd), icons.Set(nerd)
		app.tab().cursorLine = app.tab().doc.LineCount()
		app.rebuildContent()
		styledRows := strings.Split(app.contentViewport.GetContent(), "\n")
		rows := strings.Split(ansi.Strip(app.contentViewport.GetContent()), "\n")
		controls := app.contentLayout.formControls
		if len(controls) < 2 {
			t.Fatal("expected a wrapped checkbox")
		}
		first := rows[controls[0].rect.top]
		start, _, ok := strings.Cut(first, "項")
		if !ok {
			t.Fatalf("first checkbox row has no label: %q", first)
		}
		want := ansi.StringWidth(start)
		labelBackgroundStart := func(row string) int {
			prefix := ansi.Cut(row, controls[0].rect.left, want)
			x := controls[0].rect.left
			for _, cell := range uv.NewStyledString(prefix).Lines(ansi.GraphemeWidth)[0] {
				if sameColor(cell.Style.Bg, formChip.label.GetBackground()) {
					break
				}
				x += cell.Width
			}
			return x
		}
		firstBackground := labelBackgroundStart(styledRows[controls[0].rect.top])
		for _, control := range controls[1:] {
			if control.rect.left != want {
				t.Errorf("wrapped hit area starts at %d, want label column %d", control.rect.left, want)
			}
			row := rows[control.rect.top]
			if got := labelBackgroundStart(styledRows[control.rect.top]); got != firstBackground {
				t.Errorf("nerd=%v: label background starts at %d, want first row's %d", nerd, got, firstBackground)
			}
			if text := ansi.Cut(row, want, want+2); strings.TrimSpace(text) == "" {
				t.Errorf("missing label at column %d in %q", want, row)
			}
		}
	}
}

func TestMarkdownHangingRows(t *testing.T) {
	for _, tc := range []struct{ name, source, prefix string }{
		{"list", "- " + wrapWords, "  "},
		{"ordered", "123. " + wrapWords, "     "},
		{"nested list", "- Outer\n  - " + wrapWords, "    "},
		{"quote", "> " + wrapWords, "▎ "},
		{"compact quote", ">" + wrapWords, "▎ "},
		{"nested quote", "> > " + wrapWords, "▎ ▎ "},
		{"quoted list", "> - " + wrapWords, "▎   "},
		{"task", "- [ ] " + wrapWords, "  "},
		{"callout title", "> [!NOTE] " + wrapWords, "▎   "},
		{"callout body", "> [!NOTE]\n> " + wrapWords, "▎ "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parsed := parseMarkdownSource(strings.Split(tc.source, "\n"), nil)
			line := &parsed.lines[len(parsed.lines)-1]
			content := line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
			rows := line.wrapRows(content, 24, 0)
			if len(rows) < 2 {
				t.Fatal("test did not wrap")
			}
			for i, row := range rows {
				plain := ansi.Strip(row)
				if ansi.StringWidth(row) > 24 || i > 0 && !strings.HasPrefix(plain, tc.prefix) {
					t.Fatalf("row %d = %q, want prefix %q within 24 cells", i, plain, tc.prefix)
				}
			}
		})
	}
}

func TestHangingMarkdownSelection(t *testing.T) {
	const source = "- **first** " + wrapWords + " last\n\n> > *first* " + wrapWords + " last\n\n> [!NOTE] **first** " + wrapWords + " last"
	app := setupPrivateAppWithDoc(t, source)
	app.width, app.height, app.viewMode = 55, 45, true
	app.recalculateLayout()
	app.rebuildContent()
	spans := app.contentLayout.textSpans
	first, last := spans[0], spans[len(spans)-1]
	if last.left <= first.left {
		t.Fatal("continuation has no hanging indentation")
	}
	left, top, _, _ := app.contentBounds()
	app = pressMouse(app, left+first.left, top+first.row)
	app = releaseMouse(app, left+last.left+ansi.StringWidth(last.text), top+last.row)
	if got := app.selectedText(); got != source {
		t.Fatalf("copied decorative prefix or lost markup:\ngot %q\nwant %q", got, source)
	}
}

func TestHangingCommentAndLiteralCode(t *testing.T) {
	app := NewApp("notes.md", AppConfig{})
	app.images.hidden = true
	view := app.renderCommentContent("Reviewer", "> > "+wrapWords, "", 24)
	for _, row := range strings.Split(ansi.Strip(view), "\n") {
		if !strings.HasPrefix(row, "▎ ▎ ") || ansi.StringWidth(row) > 24 {
			t.Fatalf("comment lost quote bars or width: %q", row)
		}
	}
	parsed := parseMarkdownSource([]string{"```md", "- " + wrapWords, "> " + wrapWords, "```"}, nil)
	for _, line := range parsed.lines {
		if line.wrapIndent != 0 {
			t.Fatal("literal Markdown in code acquired hanging indentation")
		}
	}
	line := &parseMarkdownSource([]string{"> > " + wrapWords}, nil).lines[0]
	for _, row := range line.wrapRows(line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil), 2, 0) {
		if ansi.StringWidth(row) > 2 {
			t.Fatalf("narrow wrapping overflowed: %q", row)
		}
	}
}

func TestHangingSplitDiffSelection(t *testing.T) {
	t.Parallel()
	old, next := "- **old** "+wrapWords+" last", "- **new** "+wrapWords+" last"
	patch := "diff --git a/notes.md b/notes.md\n--- a/notes.md\n+++ b/notes.md\n@@ -1,5 +1,5 @@\n Intro\n \n-" + old + "\n+" + next + "\n \n End\n"
	app := patchApp(t, patch)
	app.width, app.height, app.split = 140, 35, true
	app.recalculateLayout()
	app.rebuildContent()
	for _, tc := range []struct{ side, want string }{{"old", old}, {"", next}} {
		var spans []contentTextSpan
		for _, span := range app.contentLayout.textSpans {
			if span.ref.side == tc.side && span.ref.line == 3 {
				spans = append(spans, span)
			}
		}
		if len(spans) < 2 || spans[1].left != spans[0].left+2 {
			t.Fatalf("side=%s: wrapped text did not retain body indentation: %+v", tc.side, spans)
		}
		first, last := spans[0], spans[len(spans)-1]
		left, top, _, _ := app.contentBounds()
		app = pressMouse(app, left+first.left, top+first.row)
		app = releaseMouse(app, left+last.left+ansi.StringWidth(last.text), top+last.row)
		if got := app.selectedText(); got != tc.want {
			t.Fatalf("side=%s: copied=%q, want=%q", tc.side, got, tc.want)
		}
	}
}
