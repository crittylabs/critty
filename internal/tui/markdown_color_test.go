package tui

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
)

func TestMarkdownInlineColorSwatch(t *testing.T) {
	for _, test := range []struct {
		value string
		want  color.RGBA
	}{
		{"#0969DA", color.RGBA{R: 9, G: 105, B: 218, A: 255}},
		{"#000000", color.RGBA{A: 255}},
		{"#abc", color.RGBA{R: 170, G: 187, B: 204, A: 255}},
		{"RGB(9, 105, 218)", color.RGBA{R: 9, G: 105, B: 218, A: 255}},
		{"hsl(120,100%,25%)", color.RGBA{G: 128, A: 255}},
		{"#abcd", color.RGBA{}},
		{" #0969DA ", color.RGBA{}},
		{"color: #0969DA", color.RGBA{}},
		{"rgb(256,0,0)", color.RGBA{}},
		{"hsl(0x1p2,50%,40%)", color.RGBA{}},
	} {
		t.Run(test.value, func(t *testing.T) {
			input := "`" + test.value + "`"
			parsed := parseMarkdownSource([]string{input}, nil)
			line := &parsed.lines[0]
			rendered := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
			for _, view := range []string{rendered, highlightInlineReferences(input, mdLinkStyle, mdCodeStyle, icons.Plain, nil)} {
				runes, styles := renderedCells(view)
				index := slices.Index(runes, '●')
				if test.want.A == 0 && index >= 0 {
					t.Fatalf("unexpected color swatch: %q", view)
				}
				if test.want.A != 0 && (index != 0 || !sameColor(styles[index].Fg, test.want) || strings.ContainsRune(string(runes), '▍')) {
					t.Fatalf("missing or incorrect color swatch: %q", view)
				}
			}
			if raw := ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)); raw != input {
				t.Fatalf("source view = %q, want %q", raw, input)
			}
			plain := ansi.Strip(rendered)
			valueStart := strings.Index(plain, strings.TrimSpace(test.value))
			if test.want.A != 0 {
				start := line.sourceOffset(valueStart, false)
				end := line.sourceOffset(valueStart+len(test.value), true)
				if copied := parsed.copySourceRange(start, end); copied != input {
					t.Fatalf("copied = %q, want %q", copied, input)
				}
			}
		})
	}
}

func TestCodeColorPresentation(t *testing.T) {
	for _, test := range []struct {
		path, source, want string
	}{
		{"style.css", "body { color: #abc; }", "body { color: ▐#abc▌; }"},
		{"style.css", "#abc { color: #ffffff; }", "●#abc { color: ▐#ffffff▌; }"},
		{"style.css", "  color: #abc;", "  color: ▐#abc▌;"},
		{"script.py", "visible = '#aabbcc' #abc", "visible = '▐#aabbcc▌' ●#abc"},
		{"script.js", "paint(rgb(9, 105, 218));", "paint(▐rgb(9, 105, 218)▌);"},
	} {
		t.Run(test.path+"/"+test.source, func(t *testing.T) {
			spans := scanCodeColors(test.source, codeLexer(test.path, test.source, nil))
			cells, styles := renderedCells(spans.render(test.source, test.source, icons.Plain))
			if string(cells) != test.want {
				t.Fatalf("rendered = %q, want %q", cells, test.want)
			}
			if plain := spans.plain(test.source, icons.Plain); plain != test.want {
				t.Fatalf("plain projection = %q, want %q", plain, test.want)
			}
			for _, span := range spans {
				bounds := spans.displayRange(test.source, span.start, span.end, icons.Plain)
				if test.want[bounds[0]:bounds[1]] != test.source[span.start:span.end] {
					t.Fatalf("source span misplaced: %+v", bounds)
				}
				if start := spans.sourceDisplayOffset(test.source, bounds[0], icons.Plain); start != span.start {
					t.Fatalf("display round trip = %d, want %d", start, span.start)
				}
				if span.badge {
					index := len([]rune(test.want[:bounds[0]]))
					style := styles[index]
					if style.Fg == nil || !sameColor(style.Bg, span.swatch.color()) ||
						contrastRatio(relativeLuminance(style.Fg), relativeLuminance(style.Bg)) < 4.5 {
						t.Fatalf("unreadable badge style: %+v", style)
					}
				}
			}
		})
	}
}

func TestDiffSwatchColors(t *testing.T) {
	defer initAdaptiveStylesWithBackground(terminalIsDark, terminalBackground)
	const source = `const tint = "#686870"; // #686870`
	const patch = "diff --git a/colors.ts b/colors.ts\n--- a/colors.ts\n+++ b/colors.ts\n"
	want := color.RGBA{R: 0x68, G: 0x68, B: 0x70, A: 255}
	for _, tc := range []struct {
		hunk        string
		dark, split bool
	}{
		{"@@ -0,0 +1 @@\n+", true, false},
		{"@@ -1 +0,0 @@\n-", false, true},
	} {
		initAdaptiveStyles(tc.dark)
		app := patchApp(t, patch+tc.hunk+source+"\n")
		app.split = tc.split
		for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
			app.icons, app.tab().symbols = symbols, symbols
			app.rebuildContent()
			row := app.contentViewport.GetContent()
			cells, styles := renderedCells(row)
			left := slices.Index(cells, '#') - 1
			dot := slices.Index(cells, '●')
			badge := symbols.Edge(icons.PillLeft) + "#686870" + symbols.Edge(icons.PillRight)
			if left < 1 || dot < 0 || !strings.Contains(string(cells), badge) || !sameColor(styles[left+1].Bg, want) {
				t.Fatalf("missing color preview: %q", row)
			}
			for _, i := range []int{left, left + 1 + len("#686870"), dot} {
				if !sameColor(styles[i].Fg, want) || !sameColor(styles[i].Bg, styles[left-1].Bg) {
					t.Fatalf("swatch %c at %d has colors %v on %v: %q", cells[i], i, styles[i].Fg, styles[i].Bg, row)
				}
			}
		}
	}
}

func TestColorSwatchesInFencesAndDiffs(t *testing.T) {
	const source = "body { color: #abc; }"
	fenced := parseMarkdownSource([]string{"```css", source, "```"}, nil)
	line := &fenced.lines[1]
	if got := ansi.Strip(line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)); got != "body { color: ▐#abc▌; }" {
		t.Fatalf("fence rendering = %q", got)
	}
	if got := ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)); got != source {
		t.Fatalf("fence source = %q", got)
	}

	const patch = "diff --git a/style.css b/style.css\n--- a/style.css\n+++ b/style.css\n" +
		"@@ -1 +1 @@\n-body { color: #abc; }\n+body { color: #def; }\n"
	app := patchApp(t, patch)
	for _, split := range []bool{false, true} {
		app.split = split
		app.rebuildContent()
		view := ansi.Strip(app.contentViewport.GetContent())
		for _, needle := range []string{"▐#abc▌", "▐#def▌"} {
			if !strings.Contains(view, needle) {
				t.Fatalf("split=%t missing %q: %q", split, needle, view)
			}
		}
	}
}

func TestCopyCodeColorSwatches(t *testing.T) {
	const source = "body { color: #abc; background: #123456; }"
	path := filepath.Join(t.TempDir(), "colors.css")
	if err := os.WriteFile(path, []byte(source+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewApp(path, AppConfig{ReadOnly: true})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 20})
	for i, span := range app.contentLayout.textSpans {
		from := strings.Index(span.text, "#abc")
		if from < 0 {
			continue
		}
		to := strings.Index(span.text, "#123456") + len("#123456")
		app.textSelection = contentTextSelection{active: true, tab: app.activeTab,
			spans: app.contentLayout.textSpans, anchor: textPoint{i, from}, cursor: textPoint{i, to}}
		if got := app.selectedText(); got != "#abc; background: #123456" {
			t.Fatalf("copied = %q", got)
		}
		return
	}
	t.Fatal("rendered color was missing from source selection")
}
