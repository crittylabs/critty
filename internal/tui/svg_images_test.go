package tui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/rendercache"
	"github.com/crittylabs/critty/v4/internal/review"
)

type svgStub func(context.Context, []byte) ([]byte, error)

func (f svgStub) Render(ctx context.Context, source []byte) (rendercache.Image, error) {
	data, err := f(ctx, source)
	return rendercache.Image{Data: data, Digest: rendercache.Sum(data)}, err
}

func TestSVGPreviewSurfaces(t *testing.T) {
	source := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="80" height="40"><rect width="80" height="40"/></svg>`)
	path := filepath.Join(t.TempDir(), "image.svg")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	app := setupPrivateAppWithDoc(t, "![Preview]("+path+")")
	app.images.enabled = true
	app.svg = svgStub(func(_ context.Context, data []byte) ([]byte, error) {
		if !bytes.Equal(data, source) {
			t.Fatalf("source changed: %q", data)
		}
		return previewPNG(t, 80, 40), nil
	})
	refs := app.findMarkdownImages()().(markdownImagesMsg)
	if len(refs.images) != 1 || refs.images[0].path != path {
		t.Fatal(refs)
	}
	app.tab().markdownImages = refs.images
	loaded := app.loadMarkdownImage(0)().(imageLoadedMsg)
	if loaded.err != nil || loaded.width != 80 || loaded.info.Format != "SVG" {
		t.Fatal(loaded.err, loaded.info)
	}
	key := commentImageKey{target: imageTarget{path: path}, width: 60}
	if msg := app.loadCommentImage(key)().(imageLoadedMsg); msg.err != nil || msg.width != 80 {
		t.Fatal(msg.err)
	}
	if msg := app.loadLightboxImage(imageTarget{path: path})().(lightboxLoadedMsg); msg.err != nil || msg.width != 80 {
		t.Fatal(msg.err)
	}
	app.modal = commentModal
	app.applyEditorImages("![Preview](" + path + ")")
	if len(app.editorImages.refs) != 1 || app.editorImages.refs[0].key.target.path != path {
		t.Fatal(app.editorImages.refs)
	}
}

func TestSVGPatchPreview(t *testing.T) {
	app := patchApp(t, "diff --git a/image.svg b/image.svg\nnew file mode 100644\n--- /dev/null\n+++ b/image.svg\n@@ -0,0 +1 @@\n+<svg width=\"80\" height=\"40\"/>\n")
	app.images.enabled = true
	app.svg = svgStub(func(_ context.Context, data []byte) ([]byte, error) {
		if string(data) != "<svg width=\"80\" height=\"40\"/>\n" {
			t.Fatalf("wrong snapshot: %q", data)
		}
		return previewPNG(t, 80, 40), nil
	})
	if app.prepareImage() == nil || !app.tab().preview.after.attempted {
		t.Fatal("SVG patch did not load its inline preview")
	}
	if msg := app.loadImage(false)().(imageLoadedMsg); msg.err != nil {
		t.Fatal(msg.err)
	}
}

func TestSVGPreviewSplitAlignment(t *testing.T) {
	app := patchApp(t, "diff --git a/image.svg b/image.svg\n--- a/image.svg\n+++ b/image.svg\n@@ -1 +1 @@\n-<svg/>\n+<svg width=\"80\"/>\n")
	app.images.enabled = true
	app.split = true
	app.tab().preview = imagePreview{
		before: previewSide{image: &inlineImage{id: 1, width: 80, height: 40, columns: 10, rows: 3, ready: true}},
		after:  previewSide{image: &inlineImage{id: 2, width: 80, height: 40, columns: 10, rows: 3, ready: true}},
	}
	for _, width := range []int{60, 81, 100} {
		app.contentViewport.SetWidth(width)
		app.rebuildContent()
		lines := strings.Split(ansi.Strip(app.contentViewport.GetContent()), "\n")
		var split int
		for _, row := range app.contentLayout.columns {
			if row.split > 0 {
				split = row.split
				break
			}
		}
		if split == 0 {
			t.Fatal("missing split diff")
		}
		for _, line := range lines[:4] {
			left, _, ok := strings.Cut(line, " │ ")
			if !ok || lipgloss.Width(left) != split {
				t.Fatalf("width %d: preview separator is not at %d: %q", width, split, line)
			}
		}
	}
	for _, status := range []string{"added", "deleted"} {
		app.tab().status = status
		app.tab().isDeleted = status == "deleted"
		lines := strings.Split(ansi.Strip(app.renderImagePreview()), "\n")
		left, right, ok := strings.Cut(lines[1], " │ ")
		if !ok || strings.ContainsRune(left, kitty.Placeholder) != app.tab().isDeleted || strings.ContainsRune(right, kitty.Placeholder) == app.tab().isDeleted {
			t.Fatalf("%s preview is on the wrong side: %q", status, lines[1])
		}
	}
}

func TestSVGPatchSnapshots(t *testing.T) {
	before := "<svg>\n<rect width=\"20\"/>\n</svg>\n"
	after := "<svg>\n<rect width=\"40\"/>\n</svg>\n"
	diff := &gitpkg.DiffInfo{
		ChangedLines: map[int]bool{2: true},
		DeletedAfter: map[int][]gitpkg.DeletedLine{1: {{OldLineNum: 2, Content: `<rect width="20"/>`}}},
	}
	for _, tc := range []struct {
		name, path, oldPath, content, want string
		before, partial                    bool
		diff                               *gitpkg.DiffInfo
	}{
		{name: "after", path: "image.svg", content: after, want: after, diff: diff},
		{name: "before", path: "image.svg", content: after, want: before, before: true, diff: diff},
		{name: "renamed", path: "renamed.svg", oldPath: "image.svg", content: after, want: before, before: true, diff: diff},
		{name: "deleted", path: "image.svg", before: true, want: before, diff: &gitpkg.DiffInfo{DeletedAfter: map[int][]gitpkg.DeletedLine{0: {{Content: "<svg>"}, {Content: `<rect width="20"/>`}, {Content: "</svg>"}}}}},
		{name: "partial", path: "image.svg", content: after, partial: true, diff: diff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := gitpkg.PatchFile{Change: gitpkg.FileChange{Path: tc.path, OldPath: tc.oldPath}, Content: tc.content, Diff: tc.diff}
			if tc.partial {
				file.Known = map[int]bool{2: true}
			}
			app := AppModel{patch: &gitpkg.Patch{Files: []gitpkg.PatchFile{file}}}
			if tc.oldPath != "" {
				// A rename can reuse its old path for a different added file.
				app.patch.Files = append(app.patch.Files, gitpkg.PatchFile{Change: gitpkg.FileChange{Path: tc.oldPath}, Content: "<svg/>"})
			}
			path := tc.path
			if tc.before && tc.oldPath != "" {
				path = tc.oldPath
			}
			got, err := app.imageContent(path, tc.before)
			if tc.partial {
				if err == nil {
					t.Fatal("partial snapshot accepted as a complete SVG")
				}
				return
			}
			if err != nil || string(got) != tc.want {
				t.Fatalf("snapshot = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestSVGFilePreviewPreservesSourceAndToggle(t *testing.T) {
	source := "<svg width=\"80\" height=\"40\">\n<rect width=\"80\" height=\"40\"/>\n</svg>"
	path := filepath.Join(t.TempDir(), "image.svg")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewApp(path, AppConfig{})
	app.tab().doc = &document.Document{Path: path, Content: source, Lines: strings.Split(source, "\n")}
	app.tab().state = &fileReview{}
	app.images.enabled = true
	app.width, app.height = 100, 40
	app.recalculateLayout()
	if app.tab().isBinary {
		t.Fatal("SVG lost its text source")
	}
	app.tab().preview.after.image = &inlineImage{id: 1, width: 80, height: 40, columns: 10, rows: 3, ready: true}
	app.rebuildContent()
	if got := ansi.Strip(app.contentViewport.GetContent()); !strings.ContainsRune(got, kitty.Placeholder) || !strings.Contains(got, "<rect") {
		t.Fatalf("preview or source missing: %q", got)
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
	if got := ansi.Strip(app.contentViewport.GetContent()); strings.ContainsRune(got, kitty.Placeholder) || !strings.Contains(got, "<rect") {
		t.Fatalf("toggle changed source: %q", got)
	}
	app.images.hidden = false
	app.tab().preview.after = previewSide{failed: true, attempted: true}
	app.rebuildContent()
	if got := ansi.Strip(app.contentViewport.GetContent()); !strings.Contains(got, "<rect") {
		t.Fatalf("failure lost source: %q", got)
	}
	app.svg = svgStub(func(context.Context, []byte) ([]byte, error) { return nil, fmt.Errorf("unavailable") })
	if msg := app.loadImage(false)().(imageLoadedMsg); msg.err == nil {
		t.Fatal("failed conversion accepted")
	}
}

func TestFilesSVGPreviewKeepsSourcePosition(t *testing.T) {
	root := t.TempDir()
	start, svg, next := filepath.Join(root, "a.txt"), filepath.Join(root, "b.svg"), filepath.Join(root, "c.svg")
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(start, "start")
	write(svg, `<svg width="80" height="48"/>`)
	write(next, `<svg width="40" height="32"/>`)
	app := NewFileBrowser(start, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app.images.enabled = true
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app.toggleSidebarView()
	app.images.cell = cellSize{width: 8, height: 16}
	app.svg = svgStub(func(_ context.Context, source []byte) ([]byte, error) {
		height := 48
		if bytes.Contains(source, []byte(`height="96"`)) {
			height = 96
		}
		return previewPNG(t, 80, height), nil
	})
	move := func(key rune, path string) tea.Cmd {
		t.Helper()
		var cmd tea.Cmd
		app, cmd = pressKeyCmd(app, key)
		app, cmd = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
		if app.tab().path != path || app.focused != commentPane {
			t.Fatalf("Files preview selected %q, want %q", app.tab().path, path)
		}
		return cmd
	}
	sourceRow := func() int { return app.contentLayout.lineRanges[1].start }
	transmit := func(cmd tea.Cmd) imageLoadedMsg {
		t.Helper()
		loaded := browserTestMessage[imageLoadedMsg](t, cmd)
		if loaded.err != nil {
			t.Fatal(loaded.err)
		}
		app, _ = updateApp(app, loaded)
		app, _ = updateApp(app, imageTransmittedMsg{loaded})
		return loaded
	}
	place := func(loaded imageLoadedMsg) {
		t.Helper()
		img := app.tab().preview.after.image
		app, _ = updateApp(app, imageReadyMsg{path: loaded.path, id: img.id, columns: img.columns, rows: img.rows})
		if !strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
			t.Fatal("placed image is missing")
		}
	}
	cmd = move('j', svg)
	want := sourceRow()
	place(transmit(cmd))
	if got := sourceRow(); want == 0 || got != want {
		t.Fatalf("first SVG preview moved the source from row %d to %d", want, got)
	}
	move('j', next)
	cmd = move('k', svg)
	if got := sourceRow(); got != want || strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
		t.Fatalf("source row while reloading SVG = %d, want %d with pixels pending", got, want)
	}
	loaded := transmit(cmd)
	if got := sourceRow(); got != want {
		t.Fatalf("source row before placement = %d, want %d", got, want)
	}
	place(loaded)
	if got := sourceRow(); got != want {
		t.Fatalf("source row after placement = %d, want %d", got, want)
	}

	move('j', next)
	stale := browserTestMessage[imageLoadedMsg](t, move('k', svg))
	move('j', next)
	write(svg, `<svg width="80" height="96"/>`)
	cmd = move('k', svg)
	app, _ = updateApp(app, stale)
	if _, sent := app.images.sent.ids[stale.id]; sent {
		t.Fatal("an earlier visit sent pixels into the current preview")
	}
	if got := sourceRow(); got != want {
		t.Fatalf("source row before the new size is known = %d, want %d", got, want)
	}
	place(transmit(cmd))
	if got := sourceRow(); got != want+3 {
		t.Fatalf("source row after the height changed = %d, want %d", got, want+3)
	}
	app = pressAltKey(app, 'i')
	if app.renderImagePreview() != "" || sourceRow() >= want {
		t.Fatal("Images off retained the reserved preview area")
	}
}

func TestSVGAttachmentUsesTextSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.svg")
	source := `<svg width="80" height="40"/>`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	docs, err := review.ReadAttachedDocuments([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	if docs[0].Content != source || docs[0].Image != "" {
		t.Fatal("SVG snapshot lost original text")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(nil, "", AppConfig{Documents: docs})
	app.svg = svgStub(func(_ context.Context, data []byte) ([]byte, error) {
		if string(data) != source {
			t.Fatal("snapshot changed")
		}
		return previewPNG(t, 80, 40), nil
	})
	if msg := app.loadImage(false)().(imageLoadedMsg); msg.err != nil || msg.width != 80 {
		t.Fatal(msg.err)
	}
}

func TestInlineSVGPreview(t *testing.T) {
	inline := `<svg width="80" height="48"><rect width="80" height="48"/></svg>`
	block := "<svg width=\"80\" height=\"48\">\n\n<rect width=\"80\" height=\"48\"/>\n</svg>"
	source := "Example " + inline + " end.\n\n" + block + "\n\n" +
		"`" + inline + "`\n\n```html\n" + inline + "\n```\n\n<!-- " + inline + " -->\n\n" +
		`<svg width="80" height="48"><image href="remote.svg"/></svg>`
	app := setupPrivateAppWithDoc(t, source)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.images.enabled = true
	refs := app.findMarkdownImages()().(markdownImagesMsg)
	if len(refs.images) != 2 || refs.images[0].svgSource != inline || refs.images[0].line != 1 ||
		refs.images[1].svgSource != block || refs.images[1].line != 6 {
		t.Fatalf("unexpected inline SVG references: %+v", refs.images)
	}
	app.tab().markdownImages, app.tab().markdownImagesPending = refs.images, true
	app.svg = svgStub(func(_ context.Context, data []byte) ([]byte, error) {
		if string(data) != inline {
			t.Fatalf("converter received %q", data)
		}
		return previewPNG(t, 80, 48), nil
	})
	if pending := app.renderMarkdownImages(1, false); pending == "" || strings.ContainsRune(pending, kitty.Placeholder) {
		t.Fatalf("inline SVG did not reserve space before loading: %q", pending)
	}
	loaded := app.loadMarkdownImage(0)().(imageLoadedMsg)
	if loaded.err != nil || loaded.info.Format != "SVG" || loaded.width != 80 {
		t.Fatalf("inline SVG load = %v, %+v", loaded.err, loaded.info)
	}
	app, _ = updateApp(app, loaded)
	app, _ = updateApp(app, imageTransmittedMsg{loaded})
	app, _ = updateApp(app, markdownPlacementMsg{id: loaded.id})
	if placed := app.renderMarkdownImages(1, false); !strings.ContainsRune(placed, kitty.Placeholder) {
		t.Fatalf("inline SVG pixels were not placed: %q", placed)
	}
}
