package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestCommentEditorPreviewsImagesAfterTypingPause(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("a.png", previewPNG(t, 160, 80), 0o644); err != nil {
		t.Fatal(err)
	}
	app := setupAppWithDoc(t, "source\n")
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	app.openLineComment()
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'x', Text: "x"})
	if !app.editorImages.active || len(app.editorImages.refs) != 0 {
		t.Fatalf("editor state=%+v", app.editorImages)
	}
	typeText(&app, "![p](a.png)")
	if len(app.editorImages.refs) != 0 || len(app.commentImages) != 0 {
		t.Fatal("references must wait for the typing pause")
	}
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("edits should schedule the delayed refresh")
	}
	typeText(&app, "below")
	app, _ = updateApp(app, editorImagesMsg{seq: app.editorImages.seq - 1})
	if len(app.editorImages.refs) != 0 {
		t.Fatal("a stale delay must not apply")
	}
	app, _ = updateApp(app, editorImagesMsg{seq: app.editorImages.seq})
	want, _ := filepath.Abs("a.png")
	if len(app.editorImages.refs) != 1 || app.editorImages.refs[0].line != 1 || app.editorImages.refs[0].key.target.path != want {
		t.Fatalf("refs=%+v", app.editorImages.refs)
	}
	key := commentImageKey{target: imageTarget{path: want}, width: app.modalTextarea.Width()}
	side := app.commentImages[key]
	if side == nil {
		t.Fatal("editor image not registered for loading")
	}
	if !side.attempted {
		t.Fatal("editor image not loaded while the dialog is open")
	}
	img := &inlineImage{id: 0x123456, width: 160, height: 80}
	img.columns, img.rows = img.size(min(44, key.width), 11, cellSize{})
	img.ready = true
	side.image = img

	view := app.View().Content
	_, image := linkCells(view, "critty://image?path=")
	if len(image) != img.columns*img.rows {
		t.Fatalf("editor placeholders=%d want=%d", len(image), img.columns*img.rows)
	}
	cursor := app.editorCursor()
	if cursor == nil || cursor.Y != 1+img.rows {
		t.Fatalf("cursor=%+v want row %d", cursor, 1+img.rows)
	}
	textRows := app.editorTextRow(1 + img.rows)
	if textRows != 1 || app.editorTextRow(1) != -1 {
		t.Fatalf("text row mapping: %d %d", textRows, app.editorTextRow(1))
	}

	app, _ = clickMouseCmd(app, image[0].X, image[0].Y)
	if app.modal != lightboxModal || app.lightbox.returnTo != commentModal || app.modalTextarea.Focused() {
		t.Fatalf("lightbox from editor: modal=%v return=%v", app.modal, app.lightbox.returnTo)
	}
	if strings.ContainsRune(app.View().Content, kitty.Placeholder) && app.lightbox.image.ready {
		t.Fatal("inline placeholders must hide beneath the lightbox")
	}
	app, _ = pressKeyCmd(app, tea.KeyEscape)
	if app.modal != commentModal || !app.modalTextarea.Focused() || len(app.editorImages.refs) != 1 {
		t.Fatalf("return to editor: modal=%v focused=%t refs=%d", app.modal, app.modalTextarea.Focused(), len(app.editorImages.refs))
	}
	app.discardTextModal()
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'j'})
	if app.editorImages.active {
		t.Fatal("closing the editor should clear its image state")
	}
}

func TestStoryCommentPastedImageOutsideProjectBoundary(t *testing.T) {
	root := newGitRepo(t)
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("scratch", 0o700); err != nil {
		t.Fatal(err)
	}
	story := filepath.Join(root, "scratch", "story.md")
	if err := os.WriteFile(story, []byte("Story\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := setupPrivateAppWithDoc(t, "Story\n")
	app.tab().attachment = &review.AttachedDocument{Source: story, Name: "story.md", Story: true}
	app.session.Meta.Workdir = root
	app.setProjectAccess(root, config.Trusted)
	t.Cleanup(app.access.cancel)
	if app.allowsPreviewDocument() {
		t.Fatal("untracked scratch directory must be outside the project boundary")
	}
	app.images.enabled = true
	app.tab().markdownImagesPending = false
	// Discovery should schedule one background boundary check even for a
	// document in an untracked scratch directory, and settle that denial.
	cmd := app.prepareMarkdownImageView(&app)
	if cmd == nil {
		t.Fatal("preview boundary check must be scheduled in the background")
	}
	app, _ = updateApp(app, cmd())
	if app.prepareMarkdownImageView(&app) != nil || len(app.tab().markdownImages) != 0 {
		t.Fatal("denied discovery was retried or returned image references")
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 40})
	app.openFileComment()
	if app.modal != fileCommentModal {
		t.Fatal("file comment editor did not open")
	}
	app.clipboardPending = true
	app.clipboardID++
	app, _ = updateApp(app, clipboardImageMsg{id: app.clipboardID, data: previewPNG(t, 160, 80)})
	app, _ = updateApp(app, editorImagesMsg{seq: app.editorImages.seq})
	if len(app.editorImages.refs) != 1 {
		t.Fatalf("pasted image refs: %v", app.editorImages.refs)
	}
	key := app.editorImages.refs[0].key
	side := app.commentImages[key]
	if side == nil || !side.attempted {
		t.Fatal("pasted review image was not scheduled for preview")
	}
	msg := app.loadCommentImage(key)().(imageLoadedMsg)
	if msg.err != nil {
		t.Fatalf("loading pasted image: %v", msg.err)
	}
	app, _ = updateApp(app, imageTransmittedMsg{msg})
	if side.image == nil {
		t.Fatal("pasted image was not transmitted")
	}
	app, _ = updateApp(app, imageReadyMsg{comment: &key, columns: side.image.columns, rows: side.image.rows})
	if _, cells := linkCells(app.View().Content, key.target.uri()); len(cells) == 0 {
		t.Fatal("pasted image preview did not appear in the file comment editor")
	}
	if problem := app.imageTargetProblem(key.target); problem != "" {
		t.Fatalf("opening pasted image: %s", problem)
	}
	if msg := app.loadLightboxImage(key.target)().(lightboxLoadedMsg); msg.err != nil {
		t.Fatalf("loading pasted image in lightbox: %v", msg.err)
	}
	outside := filepath.Join(root, "scratch", "outside.png")
	if err := os.WriteFile(outside, previewPNG(t, 8, 4), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideKey := commentImageKey{target: imageTarget{path: outside}, width: key.width}
	outsideSide := app.commentImageSide(outsideKey)
	app.prepareCommentImages()
	if outsideSide.attempted || app.imageTargetProblem(outsideKey.target) == "" {
		t.Fatal("unrelated image crossed the project boundary")
	}
	escaping := filepath.Join(app.session.Dir, "attachments", "escape.png")
	if err := os.Symlink(outside, escaping); err != nil {
		t.Fatal(err)
	}
	if app.allowsImageDocument(escaping) || app.allowsLocalImage(escaping) {
		t.Fatal("attachment symlink escaped the review directory")
	}
	// A comment may request a preview before Markdown discovery has settled.
	app.tab().previewBlocked = false
	cmd = app.prepareCommentImages()
	if cmd == nil || !outsideSide.attempted {
		t.Fatal("comment boundary check was not scheduled")
	}
	app, _ = updateApp(app, browserTestMessage[commentImageBoundaryMsg](t, cmd))
	if !app.tab().previewBlocked || outsideSide.attempted || app.prepareCommentImages() != nil {
		t.Fatal("denied comment boundary check was repeated")
	}
	// A manual refresh can recover when the directory becomes part of the project.
	runGitIn(t, root, "add", "scratch/story.md")
	app.refreshPreviews(true)
	cmd = app.prepareMarkdownImageView(&app)
	if cmd == nil {
		t.Fatal("refresh did not request a new boundary check")
	}
	app, _ = updateApp(app, cmd())
	if app.tab().previewBlocked || !app.allowsPreviewDocument() {
		t.Fatal("preview boundary denial survived a successful refresh")
	}
}

func TestTextareaLineEndsMatchTextarea(t *testing.T) {
	ta := textarea.New()
	ta.SetWidth(20)
	ta.SetHeight(30)
	ta.SetValue("short\n\n" +
		"a line that is long enough to soft wrap twice over\n" +
		"supercalifragilisticexpialidocious-word\n" +
		"日本語の長い行はどこで折り返されるでしょうか\n" +
		"exactly twenty chars\n" +
		"trailing spaces     \nlast")
	ta.MoveToBegin()
	var want []int
	row := -1
	for line := 0; line < ta.LineCount(); line++ {
		row += ta.LineInfo().Height
		want = append(want, row)
		ta.CursorEnd()
		ta.CursorDown()
	}
	if got := textareaLineEnds(ta); !slices.Equal(got, want) {
		t.Fatalf("line ends: got %v want %v", got, want)
	}
}

func TestTextareaExactWidthKeepsFinalWordOnItsRow(t *testing.T) {
	for _, line := range []string{"final word", "end 界界界"} {
		ta := newModalTextarea()
		ta.Prompt = ""
		ta.SetWidth(10)
		ta.SetHeight(5)
		ta.SetValue(line + "\nnext")
		ta.MoveToBegin()
		if got := ta.LineInfo().Height; got != 2 {
			t.Fatalf("textarea height for %q = %d, want text and cursor rows", line, got)
		}
		rows := textareaWrap([]rune(line), ta.Width())
		if len(rows) != 2 || string(rows[0]) != line || string(rows[1]) != " " {
			t.Fatalf("textarea layout for %q = %q, want content and one cursor space", line, rows)
		}
	}
}
