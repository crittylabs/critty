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
