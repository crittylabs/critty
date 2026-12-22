package tui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestCommentImagesPathsAndReplies(t *testing.T) {
	cwd, outside, sessionDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Chdir(cwd)
	path := filepath.Join(outside, "画像.png")
	if err := os.WriteFile(path, previewPNG(t, 8, 4), 0o644); err != nil {
		t.Fatal(err)
	}
	app := setupAppWithDoc(t, "source\n")
	app.images.enabled = true
	app.session = &review.Session{Dir: sessionDir}
	app.session.Meta.CWD = filepath.Join(t.TempDir(), "removed-worktree")
	app.session.Meta.Workdir = cwd
	attachment, err := app.session.SaveAttachment(previewPNG(t, 4, 8))
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(cwd, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ destination, path string }{{path, path}, {filepath.ToSlash(relative), path}, {attachment, filepath.Join(sessionDir, attachment)}} {
		got, ok := app.commentImagePath(tc.destination)
		if !ok || got != tc.path {
			t.Fatalf("%s resolved to %s", tc.destination, got)
		}
	}
	body := "![outside](" + filepath.ToSlash(relative) + ")\nafter image"
	replies := []review.Reply{{ID: "rp_1", Author: "Codex", Body: "![pasted](" + attachment + ")"}}
	comment := review.Comment{Author: "Reviewer", Body: body, Replies: replies}
	for _, width := range []int{60, 24} {
		app.layoutThread(comment, width, nil)
	}
	if len(app.commentImages) != 4 {
		t.Fatalf("image slots=%d want=4", len(app.commentImages))
	}
	for key, side := range app.commentImages {
		msg := app.loadCommentImage(key)().(imageLoadedMsg)
		if msg.err != nil || msg.comment == nil || !strings.Contains(msg.sequence, "f=100") {
			t.Fatalf("load=%+v", msg)
		}
		model, _ := app.Update(imageTransmittedMsg{msg})
		app = model.(AppModel)
		if side.image == nil {
			t.Fatal("image transmission did not populate cache")
		}
		if side.image.columns == 0 {
			app.prepareCommentImages()
		}
		model, _ = app.Update(imageReadyMsg{comment: &key, columns: side.image.columns, rows: side.image.rows})
		app = model.(AppModel)
	}
	for _, width := range []int{60, 24} {
		layout := app.layoutThread(comment, width, nil)
		content := strings.Join(layout.lines, "\n")
		if strings.Count(content, string(kitty.Placeholder)) == 0 {
			t.Fatal("comment/reply preview missing")
		}
		first := strings.Index(content, string(kitty.Placeholder))
		if first > strings.Index(content, "after image") {
			t.Fatal("image appeared below following line")
		}
		for _, line := range layout.lines {
			if lipgloss.Width(line) > width {
				t.Fatalf("comment image overflow=%d want<=%d", lipgloss.Width(line), width)
			}
		}
	}
	app.images.hidden = true
	if got := app.renderCommentContent("Reviewer", body, "", 60); strings.ContainsRune(got, kitty.Placeholder) {
		t.Fatal("off retained comment images")
	}
	app.images.hidden = false
	app.modal = commentModal
	if got := app.renderCommentContent("Reviewer", body, "", 60); strings.ContainsRune(got, kitty.Placeholder) {
		t.Fatal("display preview entered editor")
	}
}

func TestCommentImagesFailuresAndUnsupportedTerminal(t *testing.T) {
	app := setupParallelAppWithDoc(t, "source\n")
	app.renderCommentContent("Reviewer", "![missing](missing.png)", "", 30)
	if app.prepareCommentImages() == nil || !app.images.checking {
		t.Fatal("comment image did not request capability detection")
	}
	for _, side := range app.commentImages {
		if side.attempted {
			t.Fatal("unsupported terminal loaded images")
		}
	}
	app.images.enabled = true
	app.renderCommentContent("Reviewer", "![missing](missing.png)", "", 30)
	for key := range app.commentImages {
		msg := app.loadCommentImage(key)().(imageLoadedMsg)
		if msg.err == nil {
			t.Fatal("missing image succeeded")
		}
		model, _ := app.finishImageLoad(msg)
		app = model.(AppModel)
	}
	if got := ansi.Strip(app.renderCommentContent("Reviewer", "![missing](missing.png)", "", 30)); strings.ContainsRune(got, '\n') || !strings.Contains(got, "missing") {
		t.Fatalf("failed image should leave its source reference and no preview row: %q", got)
	}
}

func TestCommentImageColorsAndModal(t *testing.T) {
	app := setupParallelAppWithDoc(t, "source\n")
	app.images.enabled = true
	app.width, app.height = 120, 40
	app.recalculateLayout()
	app.tab().state.Comments = []review.Comment{{ID: "c_123456", StartLine: 1, Body: "![pic](a.png)"}}
	app.rebuildContent()
	app.updateCommentSidebar()
	for key, side := range app.commentImages {
		img := &inlineImage{id: 0x123456, width: 8, height: 4, ready: true}
		img.columns, img.rows = img.size(min(44, key.width), 11, cellSize{})
		side.image = img
	}
	app.rebuildContent()
	app.updateCommentSidebar()
	count := 0
	for _, line := range uv.NewStyledString(app.View().Content).Lines(ansi.GraphemeWidth) {
		for _, cell := range line {
			if !strings.ContainsRune(cell.Content, kitty.Placeholder) {
				continue
			}
			count++
			if cell.Style.Fg == nil {
				t.Fatal("placeholder lost color")
			}
			r, g, b, _ := cell.Style.Fg.RGBA()
			if r>>8 != 0x12 || g>>8 != 0x34 || b>>8 != 0x56 {
				t.Fatal("comment styling corrupted the image ID")
			}
		}
	}
	if count == 0 {
		t.Fatal("comment image missing from actual screen")
	}
	app.modal = helpModal
	if strings.ContainsRune(app.View().Content, kitty.Placeholder) {
		t.Fatal("comment image visible beneath modal")
	}
}

func TestReplyDialogPreviewsThreadImages(t *testing.T) {
	app := setupParallelAppWithDoc(t, "source\n")
	app.images.enabled = true
	app.width, app.height = 120, 48
	app.recalculateLayout()
	app.tab().state.Comments = []review.Comment{{
		ID: "c_123456", StartLine: 1, Author: "Reviewer", Body: "![parent](parent.png)",
		Replies: []review.Reply{{ID: "rp_1", Author: "Reviewer", Body: "![earlier](earlier.png)"}},
	}}
	app.openCommentThread("c_123456")
	if app.modal != replyModal {
		t.Fatal("reply editor did not open")
	}
	app.prepareCommentImages()
	width := threadBodyWidth(app.modalInnerWidth() - 4)
	for i, path := range []string{"parent.png", "earlier.png"} {
		target, ok := app.commentImageTarget(path)
		if !ok {
			t.Fatalf("could not resolve %s", path)
		}
		side := app.commentImages[commentImageKey{target: target, width: width}]
		if side == nil || !side.attempted {
			t.Fatalf("%s was not scheduled at dialog width", path)
		}
		side.image = &inlineImage{id: 0x123456 + i, width: 8, height: 4, columns: 4, rows: 2, ready: true}
	}
	app.modalReferenceOffset = 0
	for _, path := range []string{"parent.png", "earlier.png"} {
		target, _ := app.commentImageTarget(path)
		_, images := linkCells(app.View().Content, target.uri())
		if len(images) == 0 {
			t.Fatalf("%s has no inline image in the reply dialog", path)
		}
	}
	app.images.hidden = true
	if strings.ContainsRune(app.View().Content, kitty.Placeholder) {
		t.Fatal("reply dialog showed an image with previews turned off")
	}
}

func TestCommentImageWidthsShareOneCopy(t *testing.T) {
	app := setupParallelAppWithDoc(t, "source\n")
	app.images = newImageDisplay()
	app.images.enabled, app.images.tmux = true, false
	target := imageTarget{path: "/tmp/shot.png"}
	narrow, wide := commentImageKey{target: target, width: 40}, commentImageKey{target: target, width: 80}
	app.commentImageSide(narrow)
	app.commentImageSide(wide)
	app.prepareCommentImages()
	loading := 0
	for _, side := range app.commentImages {
		if side.attempted {
			loading++
		}
	}
	if loading != 1 {
		t.Fatalf("%d widths loaded the image, want one", loading)
	}
	first, second := app.commentImages[narrow], app.commentImages[wide]
	if second.attempted {
		first, second = second, first
	}
	first.image = &inlineImage{id: 42, width: 800, height: 400}
	raw := strings.Join(rawMessages(app.prepareCommentImages()), "")
	alias := second.image.placementID()
	if second.image.id != 42 || alias == 42 || !strings.Contains(raw, fmt.Sprintf("p=%d,i=42", alias)) || !strings.Contains(raw, "p=42,i=42") {
		t.Fatalf("the other width should place the same image under its own ID: %+v, %q", second.image, raw)
	}

	app.images.sent.add(42)
	if got := ReleaseImages(app); got != deleteImage(42) {
		t.Fatalf("exit cleanup = %q", got)
	}
	raw = strings.Join(rawMessages(app.releaseCommentImages()), "")
	if raw != deleteImage(42) || app.commentImages != nil || ReleaseImages(app) != "" {
		t.Fatalf("release = %q, left %d sides, exit cleanup %q", raw, len(app.commentImages), ReleaseImages(app))
	}
}

func TestCommentImageBudgetReleasesHiddenImages(t *testing.T) {
	app := setupParallelAppWithDoc(t, "source\n")
	app.images = newImageDisplay()
	app.images.enabled = true
	// Each image takes 48 MiB of pixels, so three exceed the budget.
	key := func(name string) commentImageKey {
		return commentImageKey{target: imageTarget{path: "/tmp/" + name}, width: 40}
	}
	for i, name := range []string{"old.png", "hidden.png", "shown.png"} {
		app.commentImageSide(key(name)).image = &inlineImage{id: 41 + i, width: 4096, height: 3072}
	}
	if cmd := app.checkCommentImageBudget(); cmd == nil || app.images.commentEpoch != 1 {
		t.Fatalf("overflow did not start an epoch: %d", app.images.commentEpoch)
	}
	if app.checkCommentImageBudget() != nil {
		t.Fatal("one overflow was examined twice")
	}
	// A view asks for the image it still shows.
	app.commentImageSide(key("shown.png"))
	raw := strings.Join(rawMessages(app.releaseUnusedCommentImages(commentImageBudgetMsg{epoch: 1})), "")
	if raw != deleteImage(41) || app.commentImages[key("old.png")] != nil || app.commentImages[key("hidden.png")] == nil || app.commentImages[key("shown.png")] == nil {
		t.Fatalf("release = %q, left %d sides", raw, len(app.commentImages))
	}
	// Images in view stay even when they alone exceed the budget.
	app.commentImageSide(key("hidden.png"))
	app.commentImageSide(key("old.png")).image = &inlineImage{id: 44, width: 4096, height: 3072}
	app.checkCommentImageBudget()
	for _, side := range app.commentImages {
		side.used = app.images.commentEpoch
	}
	if cmd := app.releaseUnusedCommentImages(commentImageBudgetMsg{epoch: app.images.commentEpoch}); cmd != nil || len(app.commentImages) != 3 {
		t.Fatalf("images in view were released: %d sides left", len(app.commentImages))
	}
}

func TestCommentListPreservesDefaultBackground(t *testing.T) {
	previousDark, previousBackground := terminalIsDark, terminalBackground
	t.Cleanup(func() { initAdaptiveStylesWithBackground(previousDark, previousBackground) })
	for _, tc := range []struct {
		name       string
		dark       bool
		background color.Color
	}{
		{"light", false, lipgloss.Color("#ffffff")},
		{"dark", true, lipgloss.Color("#10141c")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initAdaptiveStylesWithBackground(tc.dark, tc.background)
			app := AppModel{author: "Reviewer"}
			content := app.renderCommentContent("Reviewer", "- Read this `code` item.", "", 40)
			runes, styles := renderedCells(content)
			for i, r := range runes {
				if r == 'R' && (styles[i].Bg != nil || !sameColor(styles[i].Fg, textPrimary)) {
					t.Fatalf("list text should use the author foreground and terminal background: %+v", styles[i])
				}
				if r == 'c' && i+3 < len(runes) && string(runes[i:i+4]) == "code" && !sameColor(styles[i].Bg, mdCodeStyle.GetBackground()) {
					t.Fatalf("inline code lost its explicit background: %+v", styles[i])
				}
			}
			if got := bgToAnsi(lipgloss.Color("#000000")); got == "" {
				t.Fatal("explicit black background must still be rendered")
			}
		})
	}
}
