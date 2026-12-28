package tui

import (
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/config"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/remoteimage"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestFilesMarkdownPreviewRetainsImageSpace(t *testing.T) {
	root := t.TempDir()
	start, page, next := filepath.Join(root, "a.txt"), filepath.Join(root, "b.md"), filepath.Join(root, "c.txt")
	for path, data := range map[string][]byte{
		start: []byte("start"), page: []byte("![](image.png)\n\nAfter the image.\n"), next: []byte("next"),
		filepath.Join(root, "image.png"): previewPNG(t, 80, 48),
	} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(start, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app.images.enabled = true
	app, cmd := updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app, _ = updateApp(app, browserTestMessage[browserDirectoryLoaded](t, cmd))
	app.toggleSidebarView()
	app.images.cell = cellSize{width: 8, height: 16}
	move := func(key rune, path string) tea.Cmd {
		t.Helper()
		var cmd tea.Cmd
		app, cmd = pressKeyCmd(app, key)
		app, cmd = updateApp(app, browserTestMessage[viewLinkLoadedMsg](t, cmd))
		if app.tab().path != path {
			t.Fatalf("preview selected %q, want %q", app.tab().path, path)
		}
		return cmd
	}
	place := func(cmd tea.Cmd) {
		t.Helper()
		loaded := browserTestMessage[imageLoadedMsg](t, cmd)
		if loaded.err != nil {
			t.Fatal(loaded.err)
		}
		app, _ = updateApp(app, loaded)
		app, _ = updateApp(app, imageTransmittedMsg{loaded})
		app, _ = updateApp(app, markdownPlacementMsg{id: loaded.id})
		if !strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
			t.Fatal("placed Markdown image is missing")
		}
	}
	place(move('j', page))
	want := app.contentLayout.lineRanges[3].start
	move('j', next)
	cmd = move('k', page)
	if got := app.contentLayout.lineRanges[3].start; got != want || strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
		t.Fatalf("source row on returning to the Markdown file = %d, want %d with pixels pending", got, want)
	}
	place(cmd)
	if got := app.contentLayout.lineRanges[3].start; got != want {
		t.Fatalf("source row after rendering = %d, want %d", got, want)
	}
}

func TestMarkdownImageRefs(t *testing.T) {
	source := "![one](a.png) ![two](b%20c.png)\n" +
		"`![code](no.png)` \\![escaped](no.png)\n" +
		"```html\n<img src='no.png'>\n```\n" +
		"![ref][picture]\n\n[picture]: <猫.png>\n\n" +
		"<img SRC=\"a&amp;b.png\"> <img src='two.png'/>\n\n" +
		"<img\n src=\"multi.png\">\n\n<!-- <img src='no.png'> -->\n" +
		"<script>var x = '<img src=\"no.png\">';</script>\n"
	want := []markdownImageRef{
		{line: 1, destination: "a.png", start: 0, end: 13},
		{line: 1, destination: "b%20c.png", start: 14, end: 31},
		{line: 6, destination: "猫.png", start: 0, end: 15},
		{line: 10, destination: "a&b.png", start: 0, end: 23},
		{line: 10, destination: "two.png", start: 24, end: 44},
		{line: 12, destination: "multi.png", start: 0, end: 4},
	}
	if got := markdownImageRefs(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("refs = %#v, want %#v", got, want)
	}
	// HTML alone can introduce an image, even inside a block.
	const block = "<div>\n<!-- <img src='skip.png'> -->\n<IMG SRC='ok.png'/>\n</div>"
	if got := markdownImageRefs(block); !slices.Equal(got, []markdownImageRef{{line: 3, destination: "ok.png", start: 0, end: 19}}) {
		t.Fatalf("HTML image refs = %#v", got)
	}
	for _, tc := range []struct{ destination, want string }{
		{"../assets/a%20b.png", filepath.Join("assets", "a b.png")},
		{"猫.png?x=1#part", filepath.Join("docs", "猫.png")},
		{"https://example.org/a.png", ""}, {"//example.org/a.png", ""}, {"data:image/png;base64,AAA", ""}, {"#part", ""}, {"file:///a.png", ""},
	} {
		got, ok := localImagePath("docs/readme.md", tc.destination)
		if (tc.want != "") != ok || ok && got != tc.want {
			t.Errorf("%q: %q, %t", tc.destination, got, ok)
		}
	}
}

func TestMarkdownImagesLayoutAndComments(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "![one](a.png) ![two](b.png) ![three](c.png)\nnext line\n")
	app.images.enabled = true
	app.tab().state.Comments = []review.Comment{{ID: "c_123456", StartLine: 1, Body: "below images"}}
	app.tab().markdownImagesPending = true
	for i := range 3 {
		app.tab().markdownImages = append(app.tab().markdownImages, markdownImage{line: 1, previewSide: previewSide{image: &inlineImage{id: i + 1, width: 10, height: 10, columns: 18, rows: 9, ready: true}}})
	}
	for _, width := range []int{100, 45} {
		app.contentViewport.SetWidth(width)
		preview := app.renderMarkdownImages(1, false)
		if lipgloss.Width(preview) > width {
			t.Fatalf("overflow: %d > %d", lipgloss.Width(preview), width)
		}
		wantHeight := 9
		if width == 45 {
			wantHeight = 27
		}
		if lipgloss.Height(preview) != wantHeight {
			t.Fatalf("height=%d want=%d", lipgloss.Height(preview), wantHeight)
		}
		app.rebuildContent()
		content := app.contentViewport.GetContent()
		imageEnd := strings.LastIndex(content, string(kitty.Placeholder))
		comment := strings.Index(ansi.Strip(content), "below images")
		plainImageEnd := strings.LastIndex(ansi.Strip(content), string(kitty.Placeholder))
		if imageEnd < 0 || comment < plainImageEnd || strings.Index(ansi.Strip(content), "next line") < comment {
			t.Fatal("images, comments, next line are out of order")
		}
		for i, row := range app.contentLayout.rows {
			if strings.ContainsRune(strings.Split(content, "\n")[i], kitty.Placeholder) && row.line != 1 {
				t.Fatalf("image row anchored to %+v", row)
			}
		}
	}
	app.images.hidden = true
	app.rebuildContent()
	if strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
		t.Fatal("off retained images")
	}
}

func TestRemoteImagePreviewsRespectAllowlist(t *testing.T) {
	const allowed = "https://images.example.org/badge"
	const blocked = "https://other.example.org/badge"
	body := "![image](" + allowed + ") ![other](" + blocked + ")"
	app := setupAppWithDoc(t, body)
	app.remoteImages = remoteimage.New([]string{"images.example.org"}, remoteimage.DefaultCacheMaxBytes)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
	app.tab().markdownImagesPending = true
	app.images.enabled = true
	app.prepareVisibleImage()
	refs := app.tab().markdownImages
	if len(refs) != 2 || !refs[0].attempted || refs[1].attempted {
		t.Fatalf("inline previews: %+v", refs)
	}
	stale := imageLoadedMsg{path: app.tab().path, markdown: 1, remoteURL: blocked, id: 17}
	if _, cmd := app.finishImageLoad(stale); cmd != nil {
		t.Fatal("a stale result reached the terminal")
	}

	target := refs[0].target()
	siblings := app.lineImages(target)
	if cmd := app.openImageWithSiblings(target, siblings); cmd == nil || app.modal != lightboxModal {
		t.Fatal("allowed image did not open the lightbox")
	}
	if cmd := app.cycleLightbox(1); cmd != nil || app.lightbox.target != target || app.lightbox.index != 0 {
		t.Fatal("unlisted image was selected in the lightbox")
	}
	app.closeLightbox()
	if cmd := app.openImageWithSiblings(refs[1].target(), siblings); cmd == nil || app.modal != noModal {
		t.Fatal("unlisted image did not retain its external link")
	}

	app.renderCommentContent("Reviewer", body, "", 60)
	if _, ok := app.commentImages[commentImageKey{target: imageTarget{url: allowed}, width: 60}]; !ok || len(app.commentImages) != 1 {
		t.Fatalf("comment registered the wrong previews: %+v", app.commentImages)
	}
	app.applyEditorImages(body)
	refsInEditor := app.editorImages.refs
	if len(refsInEditor) != 2 || refsInEditor[0].key.target.url != allowed || refsInEditor[1].key.target.url != blocked {
		t.Fatalf("editor did not preserve image positions: %+v", refsInEditor)
	}
	if app.commentImages[refsInEditor[0].key] == nil || app.commentImages[refsInEditor[1].key] != nil {
		t.Fatalf("editor registered the wrong previews: %+v", app.commentImages)
	}
}

func TestEmbeddedImageRefreshKeptUntilContentChanges(t *testing.T) {
	t.Parallel()
	app := newViewNavigationApp(t, "![Photo](photo.png)\n")
	path := filepath.Join(filepath.Dir(app.filePath), "photo.png")
	write := func(width int) {
		t.Helper()
		if err := os.WriteFile(path, previewPNG(t, width, 10), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(20)
	app.images.enabled = true
	deliver := func(msg tea.Msg) tea.Cmd {
		model, cmd := app.updateMessage(msg)
		app = model.(AppModel)
		return cmd
	}
	deliver(app.findMarkdownImages()())
	initial := browserTestMessage[imageLoadedMsg](t, app.prepareVisibleImage())
	if initial.err != nil || initial.width != 20 {
		t.Fatalf("initial image: width=%d, err=%v", initial.width, initial.err)
	}
	deliver(imageTransmittedMsg{initial})
	image := app.tab().markdownImages[0].image
	deliver(app.requestReload(true)())
	same := browserTestMessage[imageLoadedMsg](t, app.prepareVisibleImage())
	if !same.unchanged || same.sequence != "" || deliver(same) != nil || app.tab().markdownImages[0].image != image {
		t.Fatal("manual reload retransmitted an unchanged embedded image")
	}
	write(40)
	app.reload.watch = true
	if app.schedulePreviewRefresh() == nil {
		t.Fatal("watch did not schedule the displayed local image")
	}
	deliver(previewRefreshTick{})
	updated := browserTestMessage[imageLoadedMsg](t, app.prepareVisibleImage())
	if updated.err != nil || updated.unchanged || updated.sequence == "" || updated.width != 40 {
		t.Fatalf("watch missed the image change: width=%d, err=%v", updated.width, updated.err)
	}
}

func TestInlineImagePreviewSlotsFollowSourceOrder(t *testing.T) {
	const remote = "https://images.example.org/a.png"
	const body = "![A](" + remote + ") ![B](b.png) ![C](c.png)\n![D](d.png)"
	const width = 100
	app := setupPrivateAppWithDoc(t, body)
	app.remoteImages = remoteimage.New([]string{"images.example.org"}, 0)
	app.images.enabled = true
	app.tab().markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
	image := &inlineImage{id: 1, columns: 5, rows: 1, ready: true}
	stateFor := func(path string) previewSide {
		if filepath.Base(path) == "b.png" {
			return previewSide{image: image}
		}
		return previewSide{failed: true}
	}
	for i := range app.tab().markdownImages {
		ref := &app.tab().markdownImages[i]
		ref.previewSide = stateFor(ref.path)
		destination := ref.url
		if destination == "" {
			destination = filepath.Base(ref.path)
		}
		target, ok := app.commentImageTarget(destination)
		if !ok {
			t.Fatalf("cannot resolve %s", ref.path)
		}
		*app.commentImageSide(commentImageKey{target: target, width: width}) = ref.previewSide
	}
	if got := app.renderMarkdownImages(2, false); got != "" {
		t.Fatalf("failed-only document line has a preview: %q", got)
	}
	app.modalTextarea.SetWidth(width)
	app.modalTextarea.SetValue(body)
	app.editorImages.active = true
	app.applyEditorImages(body)
	for _, ref := range app.editorImages.refs {
		*app.commentImages[ref.key] = stateFor(ref.key.target.path)
	}
	for _, mode := range []struct {
		symbols icons.Set
		warning string
		cloud   string
	}{
		{icons.Plain, "⚠\uFE0E", "⛈\uFE0E"},
		{icons.Nerd, "\uea6c", "\U000f0f2f"},
	} {
		app.icons, app.tab().symbols = mode.symbols, mode.symbols
		app.tab().markdown = nil
		clear(app.renderedBodies)
		app.prepareRenderedDisplay()
		documentRef := app.tab().markdownDisplayLine(2, false, "![D](d.png)", nil, nil)
		imageMark := mode.symbols.Glyph(icons.MarkdownImage, "!")
		if got, want := strings.TrimRight(ansi.Strip(documentRef), " "), imageMark+"D "+mode.warning; got != want {
			t.Fatalf("document reference = %q, want %q", got, want)
		}
		comment := ansi.Strip(app.renderCommentContent("Reviewer", body, "", width))
		commentRows := strings.Split(comment, "\n")
		if len(commentRows) != 3 || !strings.Contains(commentRows[0], mode.cloud) || !strings.Contains(commentRows[2], imageMark+"D "+mode.warning) {
			t.Fatalf("comment should have one preview row and a warning on the failed reference: %q", commentRows)
		}
		editorRows := app.editorImageBlocks()
		if len(editorRows) != 1 || len(editorRows[0]) != 1 {
			t.Fatalf("editor preview rows: %v", editorRows)
		}
		for surface, preview := range map[string]string{
			"document": app.renderMarkdownImages(1, false),
			"comment":  commentRows[1],
			"editor":   editorRows[0][0],
		} {
			left, right, hasImage := strings.Cut(ansi.Strip(preview), string(kitty.Placeholder))
			if !hasImage || strings.Count(left, mode.cloud) != 1 || strings.Count(right, mode.warning) != 1 {
				t.Errorf("%s preview should have a cloud before the image and a warning after it: %q", surface, preview)
			}
		}
	}
}

func TestRemoteImageMarksFollowPreviewState(t *testing.T) {
	const remote = "https://images.example.org/badge"
	const blocked = "https://other.example.org/badge"
	const body = "![Remote](" + remote + ") ![Blocked](" + blocked + ") ![Local](local.png)"
	for _, mode := range []struct {
		name                                string
		symbols                             icons.Set
		available, off, done, fail, picture string
	}{
		{"plain", icons.Plain, "☁\uFE0E", "☁\uFE0E", "☀\uFE0E", "⛈\uFE0E", "!"},
		{"nerd", icons.Nerd, "\U000f0163 ", "\U000f0164 ", "\U000f0599 ", "\U000f0f2f ", ""},
	} {
		t.Run(mode.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, body)
			app.icons, app.tab().symbols = mode.symbols, mode.symbols
			app.tab().markdown = nil
			app.remoteImages = remoteimage.New([]string{"images.example.org"}, remoteimage.DefaultCacheMaxBytes)
			app.tab().markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
			app.images.hidden = true
			doc := &app.tab().markdownImages[0].previewSide
			comment := app.commentImageSide(commentImageKey{target: imageTarget{url: remote}, width: 80})
			for _, state := range []struct {
				previewSide
				mark string
			}{
				{previewSide{}, mode.available},
				{previewSide{image: &inlineImage{id: 1, ready: true}}, mode.done},
				{previewSide{failed: true}, mode.fail},
			} {
				*doc, *comment = state.previewSide, state.previewSide
				app.prepareRenderedDisplay()
				want := mode.picture + "Remote " + state.mark + " " + mode.picture + "Blocked " + mode.off + " " + mode.picture + "Local"
				document := app.tab().markdownDisplayLine(1, false, body, nil, nil)
				comment := app.renderCommentContent("Reviewer", body, "", 80)
				for surface, got := range map[string]string{"document": document, "comment": comment} {
					if plain := ansi.Strip(got); plain != want {
						t.Errorf("%s: got %q, want %q", surface, plain, want)
					}
				}
			}
		})
	}
}

func TestMarkdownImagesEvictPixelsAndRetainLayout(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "![first](first.png)\n\n![second](second.png)\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.images.enabled = true
	app.tab().markdownImagesPending = true
	app.tab().markdownImages = []markdownImage{{line: 1, path: "first.png"}, {line: 3, path: "second.png"}}
	app.contentViewport.SetHeight(2)
	app.rebuildContent()
	app.prepareMarkdownImages()
	if !app.tab().markdownImages[0].attempted || app.tab().markdownImages[1].attempted {
		t.Fatal("only the visible image should begin loading")
	}
	img := &inlineImage{id: 42, width: 4096, height: 4096, ready: true}
	img.columns, img.rows = app.markdownImageSize(img)
	app.tab().markdownImages[0].image = img
	app.tab().markdownImages[1].image = &inlineImage{id: 43, width: 100, height: 100, columns: 2, rows: 2, ready: true}
	app.rebuildContent()
	position := app.contentLayout.lineRanges[3].start
	app.contentViewport.SetYOffset(position)
	output := strings.Join(rawMessages(app.releaseHiddenMarkdownImages()), "")
	ref := &app.tab().markdownImages[0]
	if ref.image == nil || ref.image.id != 0 || ref.attempted || !strings.Contains(output, "a=d,d=I,q=2,i=42") {
		t.Fatalf("offscreen pixels were not released: %+v %q", ref, output)
	}
	app.rebuildContent()
	if app.contentLayout.lineRanges[3].start != position {
		t.Fatal("releasing pixels changed the document layout")
	}
	app.contentViewport.SetYOffset(0)
	app.prepareMarkdownImages()
	if !app.tab().markdownImages[0].attempted {
		t.Fatal("returning to the image did not request a reload")
	}
	app.rebuildContent()
	if app.contentLayout.lineRanges[3].start != position {
		t.Fatal("reloading pixels changed the document layout")
	}
}

func TestMarkdownImagesRetryUnconfirmedPlacement(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "![first](a.png) ![second](b.png)")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.images.enabled, app.images.tmux = true, true
	app.tab().markdownImagesPending = true
	refs := app.findMarkdownImages()().(markdownImagesMsg).images
	app.tab().markdownImages = refs
	for i := range refs {
		refs[i].attempted = true
		refs[i].image = &inlineImage{id: 41 + i, width: 100, height: 50}
	}
	app.prepareMarkdownImages()
	first, second := refs[0].image, refs[1].image
	if !first.awaitingPlacement() || !second.awaitingPlacement() {
		t.Fatal("both visible images should request placement")
	}
	reply := func(id int, payload string) uv.KittyGraphicsEvent {
		return uv.KittyGraphicsEvent{Options: kitty.Options{ID: id, PlacementID: id}, Payload: []byte(payload)}
	}
	app, _ = updateApp(app, reply(first.id, "OK"))
	app, _ = updateApp(app, markdownPlacementMsg{id: first.id, expired: first})
	if !refs[0].image.ready || refs[1].image.ready {
		t.Fatal("only the confirmed placement should be ready")
	}
	// Loss of the placement itself produces no response.  The same timer
	// must reload the visible image even if scrolling has stopped.
	app, _ = updateApp(app, markdownPlacementMsg{id: second.id, expired: second})
	if refs[1].image != nil || !refs[1].attempted || refs[1].rows != second.rows || refs[0].image.id != first.id {
		t.Fatal("timeout should retry just the unconfirmed image and retain its layout")
	}
	app, _ = updateApp(app, imageTransmittedMsg{imageLoadedMsg{path: app.tab().path, markdown: 2, id: 43, width: 100, height: 50}})
	app, _ = updateApp(app, reply(second.id, "OK"))
	app, _ = updateApp(app, markdownPlacementMsg{id: second.id, expired: second})
	if !refs[1].image.awaitingPlacement() {
		t.Fatal("stale replies and timers must leave the new placement pending")
	}
	app, _ = updateApp(app, reply(43, "OK"))
	if !refs[1].image.ready || refs[1].placementFailures != 0 || !strings.ContainsRune(app.renderMarkdownImages(1, false), kitty.Placeholder) {
		t.Fatal("the replacement should render without further input")
	}
	// A terminal that dropped the pixels says so; reload at once and keep
	// the layout.
	app, _ = updateApp(app, reply(43, "ENOENT: image not found"))
	if lost := refs[1]; lost.transmitted() || !lost.attempted || lost.failed || lost.rows != second.rows {
		t.Fatalf("missing image should reload in place: %+v", lost.previewSide)
	}
}

func TestMarkdownImagesEvictLeastRecentlyUsed(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "Other document")
	older := &inlineImage{id: 41, width: 3072, height: 3072, lastUsed: 1}
	newer := &inlineImage{id: 42, width: 3072, height: 3072, columns: 10, rows: 5, ready: true, lastUsed: 2}
	app.tabs = append(app.tabs, FileTab{markdownImages: []markdownImage{
		{line: 1, columns: 10, rows: 5, previewSide: previewSide{image: older}},
		{line: 2, previewSide: previewSide{image: newer}},
	}})
	output := strings.Join(rawMessages(app.releaseHiddenMarkdownImages()), "")
	if older.id != 0 || newer.id != 42 || !strings.Contains(output, "i=41") || strings.Contains(output, "i=42") {
		t.Fatal("pixel eviction did not keep the most recently used image")
	}
	if ref := app.tabs[1].markdownImages[0]; ref.columns != 10 || ref.rows != 5 || ref.image.width != 3072 {
		t.Fatal("pixel eviction discarded geometry")
	}
}

func TestMarkdownImagesUseDocumentLocationAndScope(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("docs", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("docs/image.png", previewPNG(t, 3, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("docs/old.md", []byte("![old](image.png)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	runGitIn(t, dir, "init", "-q")
	runGitIn(t, dir, "config", "user.name", "Test")
	runGitIn(t, dir, "config", "user.email", "test@example.com")
	runGitIn(t, dir, "add", "docs/image.png", "docs/old.md")
	runGitIn(t, dir, "commit", "-qm", "base")
	if err := os.WriteFile("docs/image.png", previewPNG(t, 6, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	app := setupAppWithDoc(t, "![[image.png|120]]\n")
	app.tab().path = "docs/readme.md"
	app.multiFile = true
	app.source = &gitpkg.ReviewSource{Scope: "staged"}
	refs := app.findMarkdownImages()().(markdownImagesMsg)
	if len(refs.images) != 1 || refs.images[0].path != "docs/image.png" {
		t.Fatalf("refs=%+v", refs)
	}
	app.tab().markdownImages = refs.images
	msg := app.loadMarkdownImage(0)().(imageLoadedMsg)
	if msg.err != nil || msg.width != 3 {
		t.Fatalf("wrong scope: %+v", msg)
	}
	app.tab().oldPath = "docs/old.md"
	app.tab().deletedAfter = map[int][]gitpkg.DeletedLine{0: {{OldLineNum: 1, Content: "![old](image.png)"}}}
	refs = app.findMarkdownImages()().(markdownImagesMsg)
	app.tab().markdownImages = refs.images
	if len(refs.images) != 2 || !refs.images[1].before {
		t.Fatalf("missing renamed old document reference: %+v", refs)
	}
	msg = app.loadMarkdownImage(1)().(imageLoadedMsg)
	if msg.err != nil || msg.width != 3 {
		t.Fatalf("wrong old snapshot: %+v", msg)
	}
	app.tab().attachment = &review.AttachedDocument{Source: filepath.Join(dir, "docs", "notice.md")}
	refs = app.findMarkdownImages()().(markdownImagesMsg)
	app.tab().markdownImages = refs.images
	msg = app.loadMarkdownImage(0)().(imageLoadedMsg)
	if msg.err != nil || msg.width != 6 {
		t.Fatalf("attachment location: %+v", msg)
	}
}

func TestMarkdownImagesInAttachmentsWithoutGit(t *testing.T) {
	docs := filepath.Join(t.TempDir(), "docs")
	if err := os.MkdirAll(filepath.Join(docs, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs, "assets", "shot.png"), previewPNG(t, 5, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	// Relative paths must resolve from the attachment, not the working directory.
	t.Chdir(t.TempDir())
	if err := os.WriteFile("changed.png", previewPNG(t, 7, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	supplied, err := gitpkg.ParsePatch(strings.NewReader("diff --git a/changed.md b/changed.md\n--- a/changed.md\n+++ b/changed.md\n@@ -1 +1 @@\n-old\n+![changed](changed.png)\n"))
	if err != nil {
		t.Fatal(err)
	}
	for name, patch := range map[string]*gitpkg.Patch{"supplied diff": supplied, "attachment only": {}} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			doc := review.AttachedDocument{ID: "a_plan", Source: filepath.Join(docs, "plan.md"), Name: "plan.md", Content: "# Plan\n![shot](assets/shot.png)\n"}
			app := NewCodeReviewApp(patch.Changes(), "", AppConfig{Patch: patch, Documents: []review.AttachedDocument{doc}})
			updated, discovery := app.Update(app.loadDocuments()())
			app = updated.(AppModel)
			app.images.enabled = true
			app.contentViewport.SetWidth(80)
			app.contentViewport.SetHeight(20)
			if app.tab().attachment == nil {
				t.Fatalf("active tab %q is not the attachment", app.tab().path)
			}
			cmd := discovery
			if cmd == nil {
				t.Fatal("attachment images were not requested")
			}
			refs := cmd().(markdownImagesMsg)
			want := filepath.Join(docs, "assets", "shot.png")
			if len(refs.images) != 1 || refs.images[0].line != 2 || refs.images[0].path != want || !refs.images[0].local {
				t.Fatalf("refs=%+v, want %s", refs.images, want)
			}
			updated, _ = app.Update(refs)
			app = updated.(AppModel)
			loaded := app.loadMarkdownImage(0)().(imageLoadedMsg)
			if loaded.err != nil || loaded.width != 5 {
				t.Fatalf("loaded=%+v", loaded)
			}
			updated, _ = app.Update(imageTransmittedMsg{loaded})
			app = updated.(AppModel)
			if cmd := app.prepareImage(); cmd != nil {
				cmd()
			}
			img := app.tab().markdownImages[0].image
			if img == nil {
				t.Fatal("image was not placed")
			}
			updated, _ = app.Update(markdownPlacementMsg{id: img.id})
			app = updated.(AppModel)
			if preview := app.renderMarkdownImages(2, false); !strings.ContainsRune(preview, kitty.Placeholder) {
				t.Fatalf("image not rendered: %q", preview)
			}
			if len(patch.Files) > 0 {
				app.activeTab = slices.IndexFunc(app.tabs, func(tab FileTab) bool { return tab.path == "changed.md" })
				output := strings.Join(rawMessages(app.prepareImage()), "")
				if strings.Contains(output, "f=100") || app.tab().markdownImagesPending {
					t.Fatal("supplied diff requested images from the working directory")
				}
			}
		})
	}
}

func TestImagesTogglePreservesTextInput(t *testing.T) {
	t.Parallel()
	for _, modal := range []modalType{commentModal, fileCommentModal, replyModal, editModal} {
		app := setupPrivateAppWithDoc(t, "source\n")
		app.modal = modal
		app.modalTextarea.Focus()
		updated, _ := app.Update(tea.KeyPressMsg{Code: 'I', Text: "I"})
		app = *updated.(*AppModel)
		if app.images.hidden || app.modalTextarea.Value() != "I" {
			t.Fatal("I intercepted text input")
		}
	}
	app := setupPrivateAppWithDoc(t, "source\n")
	app.images.enabled = true
	updated, _ := app.Update(tea.KeyPressMsg{Code: 'I', Text: "I"})
	app = *updated.(*AppModel)
	if !app.images.hidden {
		t.Fatal("I did not hide images")
	}
	for _, readOnly := range []bool{false, true} {
		app.readOnly = readOnly
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
		if app.images.hidden {
			t.Fatalf("M-i did not show previews (read-only=%t)", readOnly)
		}
		app, _ = updateApp(app, tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
		if !app.images.hidden {
			t.Fatalf("M-i did not hide previews (read-only=%t)", readOnly)
		}
	}
	for _, readOnly := range []bool{false, true} {
		app.readOnly = readOnly
		app.images.hidden = true
		app.width, app.height = 100, 40
		app.recalculateLayout()
		_, layout := app.renderReviewScreen()
		if !layout.has(buttonImages) {
			t.Fatalf("missing clickable image toggle (read-only=%t)", readOnly)
		}
		app, _ = updateApp(app, tea.MouseClickMsg{X: layout.rect(buttonImages).left, Y: layout.rect(buttonImages).top, Button: tea.MouseLeft})
		if app.images.hidden {
			t.Fatalf("click did not restore images (read-only=%t)", readOnly)
		}
	}
}

func TestMarkdownImagesRejectRepositorySymlinkEscape(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	t.Chdir(root)
	if err := os.Symlink(outside, "images"); err != nil {
		t.Fatal(err)
	}
	app := setupAppWithDoc(t, "![image](images/a.png)\n")
	app.multiFile = true
	app.tab().path = "README.md"
	app.source = &gitpkg.ReviewSource{Scope: "all"}
	if refs := app.findMarkdownImages()().(markdownImagesMsg); len(refs.images) != 0 {
		t.Fatal("followed a repository directory symlink outside the repository")
	}
	app.source.Scope = "staged"
	if refs := app.findMarkdownImages()().(markdownImagesMsg); len(refs.images) != 1 {
		t.Fatal("filesystem symlink affected index references")
	}
	app.multiFile = false
	if refs := app.findMarkdownImages()().(markdownImagesMsg); len(refs.images) != 1 {
		t.Fatal("standalone documents lost ordinary local references")
	}
}

func TestMarkdownPreviewsRetainedAcrossTabSwitch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, source string
		refs         func(string) []markdownImage
	}{
		{"math", "Before $x$ after.\nEnd", func(source string) []markdownImage { return markdownMathRefs(source, false) }},
		{"mermaid", "```mermaid\ngraph LR\nA-->B\n```\nEnd", markdownMermaidRefs},
		{"image", "![image](image.png)\nEnd", func(string) []markdownImage { return []markdownImage{{line: 1, path: "image.png"}} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, tc.source)
			other := setupPrivateAppWithDoc(t, "Other document")
			app.tabs = append(app.tabs, *other.tab())
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 40})
			app.images.enabled = true
			app.images.cell = cellSize{width: 8, height: 16}
			refs := tc.refs(tc.source)
			img := &inlineImage{id: 42, width: 96, height: 144, ready: true}
			img.columns, img.rows = app.markdownPreviewSize(refs[0], img)
			refs[0].previewSide = previewSide{attempted: true, image: img}
			refs[0].columns, refs[0].rows = img.columns, img.rows
			app.tab().markdownImages, app.tab().markdownImagesPending = refs, true
			app.rebuildContent()
			end := strings.Count(tc.source, "\n") + 1
			want := app.contentLayout.lineRanges[end]
			app.activateTab(1)
			app.rebuildContent()
			app.releaseHiddenMarkdownImages()
			app.activateTab(0)
			app.rebuildContent()
			if app.contentLayout.lineRanges[end] != want {
				t.Fatal("switching files changed the layout")
			}
			if app.tab().markdownImages[0].image != img || !img.ready || img.id != 42 {
				t.Fatal("cached image was discarded")
			}
			if app.prepareMarkdownImages() != nil {
				t.Fatal("cached preview scheduled a reload")
			}
			// Pixel eviction and an in-flight reload keep the same small geometry.
			img.id, img.ready = 0, false
			app.tab().markdownImages[0].attempted = false
			app.rebuildContent()
			if app.contentLayout.lineRanges[end] != want {
				t.Fatal("evicting pixels changed the layout")
			}
			app.prepareMarkdownImages()
			app.rebuildContent()
			if app.contentLayout.lineRanges[end] != want {
				t.Fatal("reloading pixels changed the layout")
			}
			if refs[0].renderBody != "" {
				app.tab().markdownImages[0].failed = true
				app.rebuildContent()
				marker := "$x$"
				if tc.name == "mermaid" {
					marker = "graph LR"
				}
				if !strings.Contains(ansi.Strip(app.contentViewport.GetContent()), marker) {
					t.Fatal("failed rendering did not reveal source")
				}
			}
		})
	}
}

func TestMarkdownReferenceParsesAreIndependent(t *testing.T) {
	for _, tc := range []struct {
		name, source            string
		links, images, formulas []string
	}{
		{"first definition", "[one][ref] ![one][pic]\n\n[ref]: https://example.org/one\n[pic]: first.png\n\n> $a$", []string{"https://example.org/one"}, []string{"first.png"}, []string{"a"}},
		{"other definition", "[two][ref] ![two][pic]\n\n[ref]: https://example.org/two\n[pic]: second.png\n\n$b$", []string{"https://example.org/two"}, []string{"second.png"}, []string{"b"}},
		{"undefined", "[missing][ref] ![missing][pic] and `$literal$`", nil, nil, nil},
		{"math hides images", "$$![hidden](hidden.png)$$", nil, nil, []string{"![hidden](hidden.png)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for range 2 {
				var links, images, formulas []string
				for _, ref := range markdownLinkRefs(tc.source) {
					links = append(links, ref.destination)
				}
				for _, ref := range markdownImageRefs(tc.source) {
					images = append(images, ref.destination)
				}
				for _, ref := range markdownMathRefs(tc.source, false) {
					formulas = append(formulas, ref.renderBody)
				}
				if !slices.Equal(links, tc.links) || !slices.Equal(images, tc.images) || !slices.Equal(formulas, tc.formulas) {
					t.Fatalf("links=%v, images=%v, math=%v; want %v, %v, %v", links, images, formulas, tc.links, tc.images, tc.formulas)
				}
			}
		})
	}
}

func TestWikiImageEmbedSizesAndVaultResolution(t *testing.T) {
	vault := t.TempDir()
	for _, dir := range []string{".obsidian", "Notes", "Images"} {
		if err := os.Mkdir(filepath.Join(vault, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(vault, "Images", "sample image.png")
	if err := os.WriteFile(path, previewPNG(t, 320, 160), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "![[sample image.png|120]]\n\n![[Images/sample image.png|120x40]]\n\n" +
		"![[sample image.png]]\n\n![[sample image.png|120xwrong]]\n\n" +
		"`![[sample image.png|60]]` \n\n![[Other note|120]] [[sample image.png|120]]"
	app := setupPrivateAppWithDoc(t, source)
	app.tab().path = filepath.Join(vault, "Notes", "note.md")
	app.images.cell = cellSize{width: 10, height: 20}
	app.contentViewport.SetWidth(100)
	app.contentViewport.SetHeight(30)
	refs := app.findMarkdownImages()().(markdownImagesMsg).images
	if len(refs) != 4 {
		t.Fatalf("image refs = %+v", refs)
	}
	for i, want := range []image.Point{image.Pt(120, 0), image.Pt(120, 40), {}, {}} {
		ref := refs[i]
		if ref.path != path || ref.size != want || ref.line != i*2+1 || ref.start != 0 {
			t.Errorf("reference %d = %+v, want %s at %v", i, ref, path, want)
		}
	}
	app.tab().markdownImages = refs
	if choices := app.markdownDestinations(1, false); len(choices) != 1 || choices[0].uri != refs[0].target().uri() {
		t.Fatalf("image embed choices = %+v", choices)
	}
	app.rebuildContent()
	if cells, _ := linkCells(app.contentViewport.GetContent(), refs[0].target().uri()); len(cells) == 0 {
		t.Fatal("Wiki image markup does not open its image preview")
	}
	loaded := app.loadMarkdownImage(0)().(imageLoadedMsg)
	if loaded.err != nil || loaded.width != 320 {
		t.Fatalf("load: %+v", loaded)
	}
	img := inlineImage{width: loaded.width, height: loaded.height}
	for i, want := range []image.Point{image.Pt(12, 3), image.Pt(8, 2), image.Pt(32, 8)} {
		if cols, rows := app.markdownPreviewSize(refs[i], &img); image.Pt(cols, rows) != want {
			t.Errorf("image %d occupies %dx%d cells, want %v", i, cols, rows, want)
		}
	}
}

func TestWikiImagePreviewErrorBesideGuide(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "large.png")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxPreviewBytes+1); err != nil {
		t.Fatal(err)
	}
	const source = "![[large.png]]\n\nOther text"
	app := setupPrivateAppWithDoc(t, source)
	app.tab().path = filepath.Join(dir, "note.md")
	if err := os.WriteFile(app.tab().path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	app.setProjectAccess(dir, config.Untrusted)
	app.width, app.height = 240, 40
	app.focused = contentPane
	app.tab().cursorLine = 1
	app.tab().markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
	if len(app.tab().markdownImages) != 1 {
		t.Fatal("missing Wiki image reference")
	}
	app, _ = updateApp(app, app.loadMarkdownImage(0)())
	const problem = "image exceeds 5 MiB"
	footer, regions := app.renderFooterLayout(0)
	if !strings.Contains(ansi.Strip(footer), problem) || !slices.ContainsFunc(regions.keys, func(region footerKeyRegion) bool {
		return region.key.Code == 'o' && region.rect.top == 0
	}) {
		t.Fatalf("missing preview error or open guide: %q", ansi.Strip(footer))
	}
	if !strings.Contains(strings.SplitN(ansi.Strip(footer), "\n", 2)[0], problem) {
		t.Fatalf("error is not on the guide row: %q", ansi.Strip(footer))
	}
	app.width = 80
	if echo := footerEchoText(app); !strings.Contains(echo, problem) {
		t.Fatalf("error is missing in a narrow terminal: %q", echo)
	}
	app.images.enabled = true
	cmd := app.openReferenceAtCursor()
	if app.modal != lightboxModal || cmd == nil {
		t.Fatal("opening the failed image did not show the lightbox")
	}
	app, _ = updateApp(app, cmd())
	if !strings.Contains(app.locationError, problem) {
		t.Fatalf("lightbox error = %q", app.locationError)
	}
	app.closeLightbox()
	app.tab().cursorLine = 3
	if strings.Contains(ansi.Strip(app.renderFooter()), problem) {
		t.Fatal("preview error leaked to an unrelated line")
	}
}
