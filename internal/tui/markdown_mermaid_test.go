package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/config"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/mathrender"
	"github.com/crittylabs/critty/v4/internal/mermaidrender"
	"github.com/crittylabs/critty/v4/internal/rendercache"
	"github.com/crittylabs/critty/v4/internal/review"
)

func enableMermaid(t *testing.T, app *AppModel) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	app.mermaid = mermaidrender.New(exe, "off", nil)
}

func TestFilesRetainGeneratedPreviewSpace(t *testing.T) {
	for _, tc := range []struct {
		name, file, source string
		kind               renderedKind
		inline             bool
	}{
		{"Mermaid file", "b.mmd", "flowchart LR\nA-->B", renderedMermaid, false},
		{"Mermaid fence", "b.md", "```mermaid\nflowchart LR\nA-->B\n```", renderedMermaid, false},
		{"block math", "b.md", "$$\n\\frac{1}{2}\n$$", renderedMath, false},
		{"inline math", "b.md", "Before $\\frac{1}{2}$ after.", renderedMath, true},
		{"math in example", "b.md", "```markdown\nBefore $\\frac{1}{2}$ after.\n```", renderedMath, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			start, preview, next := filepath.Join(root, "a.txt"), filepath.Join(root, tc.file), filepath.Join(root, "c.txt")
			for path, content := range map[string]string{start: "start", preview: tc.source + "\n\nAfter the preview.\n", next: "next"} {
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			app := NewFileBrowser(start, root, false, AppConfig{})
			enableMermaid(t, &app)
			app.math = mathrender.New("/missing/ratex")
			app, _ = updateApp(app, app.loadDocuments()())
			app.images.enabled = true
			app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
			app.toggleSidebarView()
			app.images.cell = cellSize{width: 8, height: 16}
			move := func(key rune) {
				var cmd tea.Cmd
				app, cmd = pressKeyCmd(app, key)
				app, _ = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
			}
			place := func(height int) {
				t.Helper()
				var ref int
				if tc.file == "b.md" {
					if len(app.tab().markdownImages) != 1 {
						t.Fatalf("generated image references = %d, want 1", len(app.tab().markdownImages))
					}
					ref = 1
				}
				data := previewPNG(t, 96, height)
				loaded := app.images.encodeGenerated(rendercache.Image{Data: data, Digest: rendercache.Sum(data)}, imageLoadedMsg{
					path: preview, previewDoc: app.tab().doc, markdown: ref,
					rendered: true, renderKind: tc.kind, renderInline: tc.inline, renderDark: terminalIsDark,
				})
				if loaded.err != nil {
					t.Fatal(loaded.err)
				}
				app, _ = updateApp(app, loaded)
				app, _ = updateApp(app, imageTransmittedMsg{loaded})
				if ref == 0 {
					img := app.tab().preview.after.image
					app, _ = updateApp(app, imageReadyMsg{path: preview, id: img.id, columns: img.columns, rows: img.rows})
				} else {
					app, _ = updateApp(app, markdownPlacementMsg{id: loaded.id})
				}
				if !strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
					t.Fatal("generated pixels were not placed")
				}
			}
			line := strings.Count(tc.source, "\n") + 3
			row := func() int { return app.contentLayout.lineRanges[line].start }
			move('j')
			place(96)
			want := row()
			move('j')
			move('k')
			if got := row(); got != want || strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
				t.Fatalf("pending preview put source at row %d, want %d without pixels", got, want)
			}
			place(96)
			if got := row(); got != want {
				t.Fatalf("placed preview put source at row %d, want %d", got, want)
			}
			move('j')
			move('k')
			if got := row(); got != want {
				t.Fatalf("pending preview put source at row %d, want %d before new dimensions", got, want)
			}
			place(192)
			if got := row(); got <= want {
				t.Fatalf("taller preview kept source at row %d, want after %d", got, want)
			}
		})
	}
}

func TestRenderedPreviewLineNavigation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, block string
		refs        func(string) []markdownImage
	}{
		{"Mermaid", "```mermaid\nflowchart LR\nA-->B\n```", markdownMermaidRefs},
		{"math", "$$\n\\frac{1}{2}\n$$", func(source string) []markdownImage { return markdownMathRefs(source, false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "Before\n\n" + tc.block + "\n\nAfter"
			app := setupPrivateAppWithDoc(t, source)
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			app.images.enabled = true
			refs := tc.refs(source)
			if len(refs) != 1 {
				t.Fatalf("expected one preview: %+v", refs)
			}
			first, last := refs[0].renderFirst, refs[0].line
			refs[0].previewSide = previewSide{attempted: true, image: &inlineImage{id: 1, width: 120, height: 160, columns: 15, rows: 5, ready: true}}
			app.tab().markdownImages, app.tab().markdownImagesPending = refs, true
			app.tab().cursorLine = first - 1
			app.rebuildContent()
			for _, move := range []struct {
				key  rune
				want int
			}{{tea.KeyDown, first}, {tea.KeyDown, last + 1}, {tea.KeyUp, first}, {tea.KeyUp, first - 1}} {
				app = pressKey(app, move.key)
				if got := app.tab().cursorLine; got != move.want {
					t.Fatalf("cursor after %v = %d, want %d", move.key, got, move.want)
				}
			}
			app = pressKey(app, tea.KeyDown)
			r := app.contentLayout.lineRanges[last]
			if r != app.contentLayout.lineRanges[first] {
				t.Fatal("first line does not cover the whole preview")
			}
			rows := strings.Split(app.contentViewport.GetContent(), "\n")
			middle := r.start + (r.end-r.start)/2
			if got := strings.TrimSpace(ansi.Strip(ansi.Cut(rows[middle], 0, app.sourceGutterWidth()))); got != "3" {
				t.Fatalf("preview gutter = %q, want first source line 3", got)
			}
			app.toggleLineNumbers()
			r = app.contentLayout.lineRanges[last]
			rows = strings.Split(app.contentViewport.GetContent(), "\n")
			if r.end-r.start < 3 {
				t.Fatalf("expected a tall preview, got %d rows", r.end-r.start)
			}
			want := make([]string, r.end-r.start)
			for i := range want {
				want[i] = "⎜"
			}
			want[0], want[len(want)-1] = "⎛", "⎝"
			for i, glyph := range want {
				if got := ansi.Strip(ansi.Cut(rows[r.start+i], 0, 1)); got != glyph {
					t.Fatalf("gutter row %d = %q, want %q", i, got, glyph)
				}
			}
			app = pressKey(app, 'I')
			app = pressKey(app, tea.KeyDown)
			if app.tab().cursorLine != first+1 {
				t.Fatal("source display should allow movement through the original lines")
			}
		})
	}
}

func TestRenderedPreviewDiffNavigation(t *testing.T) {
	const patch = "diff --git a/a.md b/a.md\n--- a/a.md\n+++ b/a.md\n@@ -1,6 +1,6 @@\n Before\n-```mermaid\n-graph LR\n-A-->B\n-```\n+```mermaid\n+graph LR\n+A-->C\n+```\n After\n"
	app := patchApp(t, patch)
	app.images.enabled = true
	app.tab().ensureMarkdownCache()
	for _, before := range []bool{false, true} {
		source := app.tab().formattedMarkdownSource(before)
		refs := markdownMermaidRefs(source.source)
		if len(refs) != 1 {
			t.Fatalf("expected diagram on side %t", before)
		}
		refs[0].before = before
		refs[0].previewSide = previewSide{attempted: true, image: &inlineImage{id: len(app.tab().markdownImages) + 1, width: 120, height: 80, columns: 15, rows: 5, ready: true}}
		app.tab().markdownImages = append(app.tab().markdownImages, refs...)
	}
	app.tab().markdownImagesPending = true
	app.split = true
	app.rebuildContent()
	if !app.alternateDiff(app.tab()) {
		t.Fatal("expected split view")
	}
	for _, side := range []string{"", "old"} {
		app.tab().cursorLine, app.tab().cursorSide = 2, side
		app.rebuildContent()
		if next, ok := app.adjacentLine(app.tab(), 1); !ok || next != (lineRef{line: 6}) {
			t.Fatalf("from side %q, next = %+v, %v", side, next, ok)
		}
		if prev, ok := app.adjacentLine(app.tab(), -1); !ok || prev != (lineRef{line: 1}) {
			t.Fatalf("from side %q, previous = %+v, %v", side, prev, ok)
		}
	}
}

func TestGeneratedPreviewRefreshKeepsIdenticalPixels(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"diagram.md", "diagram.mmd", "attachment.md"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := filepath.Join(root, name)
			const diagram = "flowchart LR\n A-->B\n"
			source := diagram
			if filepath.Ext(name) == ".md" {
				source = "```mermaid\n" + diagram + "```\n"
			}
			write := func(path string, data []byte, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(path, data, mode); err != nil {
					t.Fatal(err)
				}
			}
			write(path, []byte(source), 0600)
			script := filepath.Join(root, "merman")
			write(script, []byte("#!/bin/sh\nprintf x >> \"${0%/*}/calls\"\ncp \"${0%/*}/result.png\" \"$6\"\n"), 0700)
			pngPath, calls := filepath.Join(root, "result.png"), filepath.Join(root, "calls")
			write(pngPath, previewPNG(t, 40, 20), 0600)
			cfg := AppConfig{ReadOnly: true, MermaidMerman: script, MermaidMmdr: "off"}
			app := NewFileBrowser(path, root, false, cfg)
			if name == "attachment.md" {
				docs, err := review.ReadAttachedDocuments([]string{path})
				if err != nil {
					t.Fatal(err)
				}
				cfg.ReadOnly, cfg.Patch, cfg.Documents = false, &gitpkg.Patch{}, docs
				app = NewCodeReviewApp(nil, "", cfg)
			}
			deliver := func(msg tea.Msg) tea.Cmd {
				model, cmd := app.updateMessage(msg)
				app = model.(AppModel)
				return cmd
			}
			deliver(tea.WindowSizeMsg{Width: 100, Height: 30})
			app.images.enabled = true
			deliver(app.loadDocuments()())
			if app.tab().isMarkdown {
				deliver(app.prepareVisibleImage()())
			}
			initial := browserTestMessage[imageLoadedMsg](t, app.prepareVisibleImage())
			if initial.err != nil || initial.id == 0 {
				t.Fatalf("initial preview failed: %v", initial.err)
			}
			deliver(imageTransmittedMsg{initial})

			side := app.tab().imageSide(false, initial.markdown)
			before := side.image
			deliver(app.requestReload(true)())
			if app.tab().imageSide(false, initial.markdown).image != before {
				t.Fatal("reload discarded the displayed preview before reevaluation")
			}
			same := browserTestMessage[imageLoadedMsg](t, app.prepareVisibleImage())
			if !same.unchanged || deliver(same) != nil || app.tab().imageSide(false, initial.markdown).image != before {
				t.Fatal("manual refresh replaced an unchanged preview")
			}

			write(pngPath, previewPNG(t, 60, 20), 0600)
			app.reload.watch = true
			if app.schedulePreviewRefresh() == nil {
				t.Fatal("watch did not schedule an active preview")
			}
			deliver(previewRefreshTick{})
			changed := browserTestMessage[imageLoadedMsg](t, app.prepareVisibleImage())
			if changed.err != nil || changed.unchanged || changed.width != 60 || changed.id == 0 {
				t.Fatalf("watch did not replace the preview: width=%d, err=%v", changed.width, changed.err)
			}
			deliver(imageTransmittedMsg{changed})
			if data, err := os.ReadFile(calls); err != nil || string(data) != "xxx" {
				t.Fatalf("renderer calls = %q, %v", data, err)
			}
		})
	}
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
	app := setupPrivateAppWithDoc(t, source)
	enableMermaid(t, &app)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	app.images.enabled = true
	refs := app.renderedRefs(source, nil)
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
	t.Parallel()
	body := "```mermaid\nflowchart LR\n A[\"$$x^2$$\"]-->B\n```"
	app := setupPrivateAppWithDoc(t, "document")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 50})
	enableMermaid(t, &app)
	if refs := app.renderedRefs(body, nil); len(refs) != 1 || refs[0].renderKind != renderedMermaid {
		t.Fatalf("diagram math parsed separately: %+v", refs)
	}
	if refs := markdownMathRefs(body, false); len(refs) != 0 {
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
		app.setProjectAccess(t.TempDir(), config.Trusted)
		if !app.math.Available() || !app.mermaid.Available() {
			t.Fatal("native renderers not initialized")
		}
	}
}
