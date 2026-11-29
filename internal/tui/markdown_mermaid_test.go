package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v2/internal/mermaidrender"
)

func enableMermaid(t *testing.T, app *AppModel) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	app.mermaid = mermaidrender.New(exe, "off", nil)
}

func TestMermaidFilePreviewKeepsPatchSource(t *testing.T) {
	for _, path := range []string{"diagram.mmd", "diagram.mermaid"} {
		t.Run(path, func(t *testing.T) {
			const before, after = "flowchart LR; A-->B\n", "flowchart LR; A-->C\n"
			raw := "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-" + before + "+" + after
			app := patchApp(t, raw)
			if _, err := app.imageContent(path, false); err == nil {
				t.Fatal("rendering must reject a patch with unverified source coverage")
			}
			app.patch.File(path).Known = nil
			enableMermaid(t, &app)
			app.images.enabled = true
			if app.prepareVisibleImage() == nil || !app.tab().preview.after.attempted {
				t.Fatal("standalone Mermaid preview was not requested")
			}
			for _, beforeSide := range app.tab().previewSides() {
				want := after
				if beforeSide {
					want = before
				}
				snapshot, err := app.imageContent(path, beforeSide)
				if err != nil || strings.TrimSuffix(string(snapshot), "\n") != strings.TrimSuffix(want, "\n") {
					t.Fatalf("preview source = %q, %v; want %q", snapshot, err, want)
				}
			}
			app.tab().preview.after.image = &inlineImage{id: 1, columns: 10, rows: 3, ready: true}
			app.rebuildContent()
			view := app.contentViewport.GetContent()
			if !strings.ContainsRune(view, kitty.Placeholder) || !strings.Contains(ansi.Strip(view), strings.TrimSpace(after)) {
				t.Fatalf("diagram and original source must both appear: %q", view)
			}
			app.images.hidden = true
			app.rebuildContent()
			if strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
				t.Fatal("diagram remains visible while Images is off")
			}
		})
	}
}

func TestMermaidFenceSourceCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name, source, body string
		first, last        int
	}{
		{"fence", "Before\n```mermaid\nflowchart LR\n A-->B\n```\nAfter", "flowchart LR\n A-->B\n", 2, 5},
		{"quote", "> ~~~mermaid\n> flowchart LR\n>  A-->B\n> ~~~", "flowchart LR\n A-->B\n", 1, 4},
		{"list", "- ```mermaid\n  flowchart LR\n   A-->B\n  ```", "flowchart LR\n A-->B\n", 1, 4},
		{"CRLF", "```mermaid\r\nflowchart LR\r\n A-->B\r\n```\r\n", "flowchart LR\r\n A-->B\r\n", 1, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refs := markdownMermaidRefs(tc.source)
			if len(refs) != 1 {
				t.Fatalf("refs=%+v", refs)
			}
			ref := refs[0]
			if ref.renderKind != renderedMermaid || ref.renderFirst != tc.first || ref.line != tc.last || ref.renderBody != tc.body {
				t.Fatalf("ref=%+v", ref)
			}
			lines := strings.Split(tc.source, "\n")
			span := strings.Join(lines[ref.renderFirst-1:ref.line], "\n")
			span = span[ref.renderColumn : len(span)-(len(lines[ref.line-1])-ref.renderStop)]
			if ref.renderSource != span {
				t.Fatalf("source=%q want=%q", ref.renderSource, span)
			}
		})
	}
	for _, source := range []string{"`mermaid`", "```text\nflowchart LR\n```", "```mermaid\nflowchart LR", "```mermaid\n```", "> ```mermaid\n> flowchart LR\n```", "- ```mermaid\n  flowchart LR\n```"} {
		if refs := markdownMermaidRefs(source); len(refs) != 0 {
			t.Fatalf("unexpected refs for %q: %+v", source, refs)
		}
	}
}

func TestMermaidDisplayCopyAndToggle(t *testing.T) {
	source := "Before\n```mermaid\nflowchart LR\n A-->B\n```\nAfter"
	app := setupAppWithDoc(t, source)
	enableMermaid(t, &app)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	app.images.enabled = true
	refs := app.renderedRefs(source)
	if len(refs) != 1 {
		t.Fatal(refs)
	}
	refs[0].previewSide = previewSide{attempted: true, image: &inlineImage{id: 1, width: 120, height: 64, columns: 15, rows: 4, ready: true}}
	app.tab().markdownImages, app.tab().markdownImagesPending = refs, true
	app.rebuildContent()
	got := ansi.Strip(app.contentViewport.GetContent())
	if strings.Contains(got, "flowchart") || strings.Contains(got, "```") || !strings.ContainsRune(got, kitty.Placeholder) {
		t.Fatalf("preview=%q", got)
	}
	for line := 2; line <= 5; line++ {
		if _, ok := app.contentLayout.lineRanges[line]; !ok {
			t.Fatalf("line %d lost navigation", line)
		}
	}
	spans := app.contentLayout.textSpans
	first, last := -1, -1
	for i, span := range spans {
		if span.ref.line == 5 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		t.Fatal("image spans missing")
	}
	app.textSelection = contentTextSelection{active: true, tab: app.activeTab, spans: spans, anchor: textPoint{first, 0}, cursor: textPoint{last, len(spans[last].text)}}
	if got := app.selectedText(); got != "```mermaid\nflowchart LR\n A-->B\n```" {
		t.Fatalf("copy=%q", got)
	}
	app.textSelection = contentTextSelection{}
	app.tab().cursorLine = 5
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	if got := ansi.Strip(app.contentViewport.GetContent()); !strings.Contains(got, "flowchart") || strings.ContainsRune(got, kitty.Placeholder) {
		t.Fatalf("marked fence did not show its source: %q", got)
	}
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	assertCopiedText(t, app, cmd, "```mermaid\nflowchart LR\n A-->B\n```")
	app = pressKey(app, tea.KeyEscape)
	if got := ansi.Strip(app.contentViewport.GetContent()); strings.Contains(got, "flowchart") || !app.tab().previewLineHidden(3, false) {
		t.Fatalf("diagram preview did not return to its layout after copying: %q", got)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'I', Text: "I"})
	if got := ansi.Strip(app.contentViewport.GetContent()); !app.images.hidden || !strings.Contains(got, "flowchart") || strings.ContainsRune(got, kitty.Placeholder) {
		t.Fatalf("hidden=%t source=%q", app.images.hidden, got)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'I', Text: "I"})
	app.tab().markdownImages[0].image = &inlineImage{id: 2, width: 120, height: 64, columns: 15, rows: 4, ready: true}
	app.rebuildContent()
	if got := ansi.Strip(app.contentViewport.GetContent()); app.images.hidden || !strings.ContainsRune(got, kitty.Placeholder) {
		t.Fatalf("restored=%q", got)
	}
}

func TestMermaidCommentsEditorAndMathLabels(t *testing.T) {
	body := "```mermaid\nflowchart LR\n A[\"$$x^2$$\"]-->B\n```"
	app := setupAppWithDoc(t, "document")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 50})
	enableMermaid(t, &app)
	if refs := app.renderedRefs(body); len(refs) != 1 || refs[0].renderKind != renderedMermaid {
		t.Fatalf("diagram math parsed separately: %+v", refs)
	}
	if refs := markdownMathRefs(body); len(refs) != 0 {
		t.Fatalf("math inside diagram: %+v", refs)
	}
	app.images.enabled = true
	app.commentRenderedDisplay(body, 60, true)
	if len(app.commentImages) != 1 {
		t.Fatal(app.commentImages)
	}
	for key, side := range app.commentImages {
		if key.renderKind != renderedMermaid {
			t.Fatal(key)
		}
		side.image = &inlineImage{id: 1, width: 120, height: 64, columns: 15, rows: 4, ready: true}
	}
	if got := app.renderCommentContent("Author", body, "", 60); strings.Contains(got, "flowchart") || !strings.ContainsRune(got, kitty.Placeholder) {
		t.Fatalf("comment=%q", got)
	}
	app.modal = commentModal
	app.modalTextarea.SetValue(body)
	app.modalTextarea.Focus()
	app.editorImages.active = true
	app.applyEditorImages(body)
	for key, side := range app.commentImages {
		if key.editor {
			side.image = &inlineImage{id: 2, width: 120, height: 64, columns: 15, rows: 4, ready: true}
		}
	}
	if view, _ := app.editorView(); !strings.Contains(view, "flowchart") || !strings.ContainsRune(view, kitty.Placeholder) {
		t.Fatalf("editor=%q", view)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
	if app.modalTextarea.Value() != body || !app.images.hidden || !app.modalTextarea.Focused() {
		t.Fatal("editor toggle changed input or focus")
	}
	if view, _ := app.editorView(); strings.ContainsRune(view, kitty.Placeholder) {
		t.Fatalf("hidden editor=%q", view)
	}
	app.width, app.height = 100, 40
	app.recalculateLayout()
	var button *modalMouseRegion
	for _, region := range app.modalMouseRegions() {
		if region.action.toggleImages {
			copy := region
			button = &copy
			break
		}
	}
	if button == nil {
		t.Fatal("missing editor preview button")
	}
	app, _ = updateApp(app, tea.MouseClickMsg{X: button.rect.left, Y: button.rect.top, Button: tea.MouseLeft})
	if app.images.hidden || app.modalTextarea.Value() != body {
		t.Fatal("click did not restore preview")
	}
}

func TestNativeRenderersInDocumentAndGitReview(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := AppConfig{MathRaTeX: "/missing/ratex", MermaidMerman: exe, MermaidMmdr: "off"}
	for _, app := range []AppModel{NewApp("notes.md", cfg), NewCodeReviewApp(nil, "HEAD", cfg)} {
		if !app.math.Available() || !app.mermaid.Available() {
			t.Fatal("native renderers not initialized")
		}
	}
}

func TestClickMermaidNode(t *testing.T) {
	for _, kind := range []string{"fence", "view", "before", "after"} {
		t.Run(kind, func(t *testing.T) {
			var app AppModel
			var img *inlineImage
			wantLine := 2
			wantSide := ""
			originPath := ""
			switch kind {
			case "fence", "view":
				source := strings.Repeat("Text\n", 24) + "\n```mermaid\nflowchart LR\n A[Build]\n```\n" + strings.Repeat("Text\n", 30)
				app = setupAppWithDoc(t, source)
				app.readOnly = kind == "view"
				enableMermaid(t, &app)
				app.tab().markdownImages = app.renderedRefs(source)
				app.tab().markdownImagesPending = true
				img = &inlineImage{id: 0x102030}
				app.tab().markdownImages[0].image = img
				wantLine = 28
			default:
				raw := "diff --git a/example.mmd b/example.mmd\n--- a/example.mmd\n+++ b/example.mmd\n@@ -1,2 +1,2 @@\n flowchart LR\n- A[Old]\n+ A[New]\n"
				app = patchApp(t, raw)
				enableMermaid(t, &app)
				img = &inlineImage{id: 0x102030}
				app.tab().preview.side(kind == "before").image = img
				if kind == "before" {
					wantSide = "old"
				}
			}
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 96, Height: 35})
			app.images.enabled = true
			app.images.cell = cellSize{width: 8, height: 16}
			img.width, img.height, img.columns, img.rows, img.ready = 64, 32, 8, 2, true
			img.nodes = mermaidrender.NodeMap{{Line: 2, Left: .5, Right: 1, Top: 0, Bottom: 1}}
			if kind == "fence" {
				diagramPath := app.tab().path
				origin := setupAppWithDoc(t, "[Open diagram]("+diagramPath+")").tabs[0]
				originPath = origin.path
				app.tabs = append(app.tabs, origin)
				app.activateTab(1)
				if _, ok := app.activateReference(diagramPath); !ok || app.tab().path != diagramPath {
					t.Fatal("Markdown link did not open the diagram")
				}
			}
			app.rebuildContent()
			offset := 0
			if kind == "fence" || kind == "view" {
				offset = 20
				app.contentViewport.SetYOffset(offset)
			}
			// Locate a clickable cell from the composed row, independent of the
			// gutter, preview indentation or Before/After headings.
			found := false
			for y, row := range strings.Split(app.View().Content, "\n") {
				plain := ansi.Strip(row)
				start := strings.IndexRune(plain, kitty.Placeholder)
				if start < 0 {
					continue
				}
				x := lipgloss.Width(plain[:start]) + 5
				app, _ = updateApp(app, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				found = true
				break
			}
			if !found || app.tab().cursorLine != wantLine || app.tab().cursorSide != wantSide || strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
				t.Fatalf("image=%v source=%v/%v cursor=%s %d, want %s %d", found, app.tab().markdownSourceView, app.tab().mermaidSourceView, app.tab().cursorSide, app.tab().cursorLine, wantSide, wantLine)
			}
			app = pressAltKey(app, 'b')
			if !strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
				t.Fatal("M-b did not restore diagram")
			}
			if app.contentViewport.YOffset() != offset {
				t.Fatalf("restored scroll offset %d, want %d", app.contentViewport.YOffset(), offset)
			}
			if originPath != "" {
				app = pressAltKey(app, 'b')
				if app.tab().path != originPath {
					t.Fatal("second Back did not return to the original link")
				}
				app = pressAltKey(app, 'f')
				if app.tab().path == originPath || app.tab().markdownSourceView {
					t.Fatal("first Forward did not return to the diagram")
				}
			}
			app = pressAltKey(app, 'f')
			if app.tab().cursorLine != wantLine || strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
				t.Fatal("M-f did not restore source")
			}
			app = pressAltKey(app, 'u')
			if !strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
				t.Fatalf("M-u: markdown=%v mermaid=%v ready=%v cells=%dx%d", app.tab().markdownSourceView, app.tab().mermaidSourceView, img.ready, img.columns, img.rows)
			}
		})
	}
}
