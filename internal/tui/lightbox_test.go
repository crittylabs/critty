package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

// linkCells returns the screen positions of cells whose hyperlink contains
// needle, keyed by whether the cell is an image placeholder.
func linkCells(view, needle string) (text, image []tea.Mouse) {
	for y, line := range uv.NewStyledString(view).Lines(ansi.GraphemeWidth) {
		x := 0
		for _, cell := range line {
			if strings.Contains(cell.Link.URL, needle) {
				if strings.ContainsRune(cell.Content, kitty.Placeholder) {
					image = append(image, tea.Mouse{X: x, Y: y})
				} else {
					text = append(text, tea.Mouse{X: x, Y: y})
				}
			}
			x += max(1, cell.Width)
		}
	}
	return text, image
}

func placeholderCells(view string) (count int, placements map[int]bool) {
	placements = map[int]bool{}
	for _, line := range uv.NewStyledString(view).Lines(ansi.GraphemeWidth) {
		for _, cell := range line {
			if !strings.ContainsRune(cell.Content, kitty.Placeholder) {
				continue
			}
			count++
			if cell.Style.UnderlineColor != nil {
				r, g, b, _ := cell.Style.UnderlineColor.RGBA()
				placements[int(r>>8)<<16|int(g>>8)<<8|int(b>>8)] = true
			}
		}
	}
	return count, placements
}

// loadLightbox answers the lightbox's own load of the displayed image.
func loadLightbox(app AppModel, id, width, height int) AppModel {
	app, _ = updateApp(app, lightboxLoadedMsg{app.lightbox.target, imageLoadedMsg{id: id, width: width, height: height}})
	return app
}

// openStatus runs cmd and returns the status of the external open it
// produces, looking inside batches.
func openStatus(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	switch msg := cmd().(type) {
	case externalOpenMsg:
		return msg.status
	case linkOpenErrorMsg:
		return string(msg)
	case tea.BatchMsg:
		for _, sub := range msg {
			if status := openStatus(sub); status != "" {
				return status
			}
		}
	}
	return ""
}

// rawMessages runs cmd and collects the terminal sequences it emits, in
// order, looking inside batches and sequences.
func rawMessages(cmd tea.Cmd) []string {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	switch msg := msg.(type) {
	case tea.RawMsg:
		if s, ok := msg.Msg.(string); ok {
			return []string{s}
		}
		return nil
	case tea.BatchMsg:
		var raws []string
		for _, sub := range msg {
			raws = append(raws, rawMessages(sub)...)
		}
		return raws
	}
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice {
		return nil
	}
	var raws []string
	for i := range v.Len() {
		if sub, ok := v.Index(i).Interface().(tea.Cmd); ok {
			raws = append(raws, rawMessages(sub)...)
		}
	}
	return raws
}

// commandMessages runs cmd and collects the messages it produces, looking
// inside batches and sequences.
func commandMessages(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	v := reflect.ValueOf(msg)
	if msg == nil || v.Kind() != reflect.Slice {
		return []tea.Msg{msg}
	}
	var msgs []tea.Msg
	for i := range v.Len() {
		if sub, ok := v.Index(i).Interface().(tea.Cmd); ok {
			msgs = append(msgs, commandMessages(sub)...)
		}
	}
	return msgs
}

func stubOpener(t *testing.T, remote bool) *[]string {
	t.Helper()
	var opened []string
	previousRemote, previousStart := remoteSession, startOpener
	remoteSession = func() bool { return remote }
	startOpener = func(name, arg string) error {
		opened = append(opened, name+" "+arg)
		return nil
	}
	t.Cleanup(func() { remoteSession, startOpener = previousRemote, previousStart })
	return &opened
}

func TestImageLinksOpenLightboxAndExternally(t *testing.T) {
	opened := stubOpener(t, false)
	app := setupAppWithDoc(t, "![pic](a.png)\n<img src=\"https://example.org/b.png\">\n")
	imagePath := filepath.Join(filepath.Dir(app.tab().path), "a.png")
	if err := os.WriteFile(imagePath, previewPNG(t, 160, 80), 0o644); err != nil {
		t.Fatal(err)
	}
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	refs := app.findMarkdownImages()().(markdownImagesMsg)
	if len(refs.images) != 2 || refs.images[1].url != "https://example.org/b.png" || refs.images[0].end != 13 {
		t.Fatalf("refs=%+v", refs.images)
	}
	app.tab().markdownImagesPending = true
	app.tab().markdownImages = refs.images
	img := &inlineImage{id: 0x123456, width: 160, height: 80}
	img.columns, img.rows = app.markdownImageSize(img)
	img.ready = true
	app.tab().markdownImages[0].image = img
	app.rebuildContent()

	view := app.View().Content
	text, image := linkCells(view, "critty://image?line=1&path=")
	if len(text) == 0 || len(image) != img.columns*img.rows {
		t.Fatalf("local image links: text=%d image=%d want image=%d", len(text), len(image), img.columns*img.rows)
	}
	urlText, urlImage := linkCells(view, "critty://image?line=2&url=https%3A%2F%2Fexample.org%2Fb.png")
	if len(urlText) == 0 || len(urlImage) != 0 {
		t.Fatalf("web image links: text=%d image=%d", len(urlText), len(urlImage))
	}

	app, cmd := clickMouseCmd(app, urlText[0].X, urlText[0].Y)
	if app.modal != noModal || cmd == nil {
		t.Fatal("web URL click should open externally")
	}
	if msg, ok := cmd().(externalOpenMsg); !ok || msg.status != "Opened https://example.org/b.png" {
		t.Fatalf("web open: %+v", cmd())
	}
	if len(*opened) != 1 || !strings.HasSuffix((*opened)[0], " https://example.org/b.png") {
		t.Fatalf("opened=%v", *opened)
	}

	app, cmd = clickMouseCmd(app, image[0].X, image[0].Y)
	if app.modal != lightboxModal || cmd == nil || app.lightbox.image.id != 0 {
		t.Fatalf("placeholder click: modal=%v lightbox=%+v", app.modal, app.lightbox)
	}
	// The lightbox sends a copy of its own instead of borrowing the inline one.
	const enlarged = 0x777
	app = loadLightbox(app, enlarged, img.width, img.height)
	cols, rows := app.lightbox.image.columns, app.lightbox.image.rows
	if cols != 20 || rows != 5 {
		t.Fatalf("lightbox opens at %dx%d, want the pixel size at nominal 8×16 cells (20x5)", cols, rows)
	}
	app, _ = updateApp(app, lightboxReadyMsg{id: enlarged, columns: cols, rows: rows})
	view = app.View().Content
	count, placements := placeholderCells(view)
	if count != cols*rows || !placements[enlarged] || placements[img.id] {
		t.Fatalf("lightbox placeholders=%d want=%d placements=%v", count, cols*rows, placements)
	}
	if plain := ansi.Strip(view); !strings.Contains(plain, "a.png (160×80)") || !strings.Contains(plain, "100% · SPC/+") {
		t.Fatalf("lightbox title or guide missing in %q", plain)
	}
	// Update places the zoomed image; the terminal's reply marks it ready.
	zoomed := func(app AppModel) (AppModel, int, int, int) {
		app, _ = updateApp(app, lightboxReadyMsg{id: enlarged, columns: app.lightbox.image.columns, rows: app.lightbox.image.rows})
		return app, app.lightbox.image.columns, app.lightbox.image.rows, app.lightboxPercent()
	}
	for _, step := range []struct {
		key                 rune
		cols, rows, percent int
	}{
		{' ', 30, 8, 150}, {'+', 40, 10, 200}, {' ', 60, 15, 300}, {' ', 80, 20, 400},
		{' ', 94, 24, 470}, {' ', 94, 24, 470}, // the screen caps zooming in
		{tea.KeyBackspace, 80, 20, 400}, {'-', 60, 15, 300},
	} {
		app = pressKey(app, step.key)
		var c, r, percent int
		app, c, r, percent = zoomed(app)
		if c != step.cols || r != step.rows || percent != step.percent {
			t.Fatalf("after %q: %dx%d at %d%%, want %dx%d at %d%%", step.key, c, r, percent, step.cols, step.rows, step.percent)
		}
	}
	for range 10 {
		app = pressKey(app, tea.KeyBackspace)
	}
	var percent int
	app, _, _, percent = zoomed(app)
	if percent != 25 {
		t.Fatalf("zooming out stops at %d%%, want 25%%", percent)
	}
	if !strings.Contains(ansi.Strip(app.View().Content), "25% · ") {
		t.Fatal("guide does not show the zoom percentage")
	}
	app, _ = updateApp(app, tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelUp})
	app, _, _, percent = zoomed(app)
	if percent != 50 {
		t.Fatalf("wheel zoom: %d%%", percent)
	}
	regions := app.modalMouseRegions()
	var imageRegion *modalMouseRegion
	for i := range regions {
		if regions[i].action.openImage && !regions[i].button {
			imageRegion = &regions[i]
		}
	}
	if imageRegion == nil {
		t.Fatal("lightbox image has no click region")
	}
	app, cmd = clickMouseCmd(app, imageRegion.rect.left+1, imageRegion.rect.top+1)
	if app.modal != lightboxModal || cmd == nil {
		t.Fatal("clicking the enlarged image should keep the lightbox and open externally")
	}
	status := cmd().(externalOpenMsg).status
	if status != "Opened "+imagePath || len(*opened) != 2 || !strings.HasSuffix((*opened)[1], " "+imagePath) {
		t.Fatalf("status=%q opened=%v", status, *opened)
	}
	app, _ = updateApp(app, externalOpenMsg{status})
	if !strings.Contains(ansi.Strip(app.View().Content), "Opened ") {
		t.Fatal("lightbox does not show the open status")
	}

	app, cmd = pressKeyCmd(app, tea.KeyEscape)
	if raw := strings.Join(rawMessages(cmd), ""); app.modal != noModal || !strings.Contains(raw, deleteImage(enlarged)) || strings.Contains(raw, deleteImage(img.id)) {
		t.Fatalf("esc should close the lightbox and delete only its own image: %q", raw)
	}
	if _, placements := placeholderCells(app.View().Content); !placements[img.id] || placements[enlarged] {
		t.Fatalf("inline image not restored: %v", placements)
	}

	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if app.modal != noModal || cmd != nil {
		t.Fatal("M-o above the first line has no image to enlarge")
	}
	app = pressKey(app, 'j')
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if app.modal != lightboxModal || cmd == nil {
		t.Fatalf("M-o should enlarge the image on cursor line %d", app.tab().cursorLine)
	}
	app, _ = pressKeyCmd(app, tea.KeyEnter)
	if app.modal != lightboxModal {
		t.Fatal("enter keeps the lightbox open while opening externally")
	}
	app, _ = pressKeyCmd(app, tea.KeyEscape)
	if app.modal != noModal {
		t.Fatal("esc should close the lightbox")
	}

	app.images.enabled = false
	app, cmd = clickMouseCmd(app, text[0].X, text[0].Y)
	if app.modal != noModal || openStatus(cmd) != "Opened "+imagePath {
		t.Fatal("without previews the reference should open externally")
	}
}

func TestMarkdownVideoPreviewOpensSystemPlayer(t *testing.T) {
	opened := stubOpener(t, false)
	app, _ := formTestAppWithContent(t, "![Video](./clip%20one.mp4)\n")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app.tab().attachment.Source = filepath.Join(dir, "media.md")
	path := filepath.Join(dir, "clip one.mp4")
	if err := os.WriteFile(path, []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), 0o600); err != nil {
		t.Fatal(err)
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 24})
	app.icons = icons.Nerd
	app, _ = updateApp(app, app.findMarkdownImages()())
	check := func(model AppModel, cmd tea.Cmd, n int) {
		t.Helper()
		if status := openStatus(cmd); model.modal != noModal || status != "Opened "+path || len(*opened) != n || (*opened)[n-1] != externalOpener()+" "+path {
			t.Fatalf("system viewer: modal=%v, %q, calls %v", model.modal, status, *opened)
		}
	}
	model, cmd := pressKeyCmd(app, 'o')
	check(model, cmd, 1)
	view := app.View().Content
	lines := strings.Split(ansi.Strip(view), "\n")
	text, _ := linkCells(view, "critty://image?")
	want := "\ue0b6\uf01d Play video\ue0b4"
	for _, cell := range text {
		if before, _, ok := strings.Cut(lines[cell.Y], want); ok &&
			cell.X == ansi.StringWidth(before+strings.TrimSuffix(want, "\ue0b4")) {
			model, cmd := clickMouseCmd(app, cell.X, cell.Y)
			check(model, cmd, 2)
			return
		}
	}
	t.Fatal("missing clickable Play video preview")
}

func TestUnverifiedVideoRequiresConfirmation(t *testing.T) {
	opened := stubOpener(t, false)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	notVideo := filepath.Join(dir, "text.mp4")
	command := filepath.Join(dir, "target.command")
	disguised := filepath.Join(dir, "alias.mp4")
	for _, path := range []string{notVideo, command} {
		if err := os.WriteFile(path, []byte("Not a recording.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(command, disguised); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{notVideo, disguised} {
		app, _ := formTestAppWithContent(t, "![Video](<"+path+">)\n")
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 32})
		app, _ = updateApp(app, app.findMarkdownImages()())
		app, cmd := pressKeyCmd(app, 'o')
		if cmd != nil || app.modal != openExternalModal || app.modalFocus != 1 || len(*opened) != 0 {
			t.Fatalf("unverified video should require confirmation: %s", path)
		}
		physical, err := filepath.EvalSymlinks(path)
		if err != nil || app.externalFilePrompt.file.path != physical {
			t.Fatalf("confirmation did not resolve %s: %v", path, err)
		}
		app = pressKey(app, tea.KeyEnter)
		if app.modal != noModal || len(*opened) != 0 {
			t.Fatal("default action must cancel playback")
		}
	}
}

func TestExternalFileConfirmationRejectsReplacement(t *testing.T) {
	opened := stubOpener(t, false)
	path := filepath.Join(t.TempDir(), "file.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app, _ := formTestAppWithContent(t, "[Open](<"+path+">)\n")
	app.openLocalApplication(path, path)
	if err := os.Rename(path, path+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("Replacement.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, cmd := pressKeyCmd(app, 'y')
	if status := openStatus(cmd); !strings.Contains(status, "destination changed") || len(*opened) != 0 {
		t.Fatalf("opening a replaced file: %q, %v", status, *opened)
	}
}

func TestMarkdownRemoteVideoPreviewOpensURL(t *testing.T) {
	opened := stubOpener(t, false)
	const url = "https://media.example.org/opaque"
	app := setupAppWithDoc(t, "![Video]("+url+")\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 24})
	app.icons = icons.Plain
	app.tab().markdownImages = []markdownImage{{line: 1, url: url, previewSide: previewSide{attempted: true}}}
	app.finishMarkdownVideoProbe(markdownVideoProbeMsg{
		imageLoadedMsg: imageLoadedMsg{path: app.tab().path, markdown: 1, remoteURL: url},
		video:          true,
	})
	view := app.View().Content
	lines := strings.Split(ansi.Strip(view), "\n")
	text, _ := linkCells(view, "video=1")
	for _, cell := range text {
		if strings.Contains(lines[cell.Y], "▶️ Play video") {
			model, cmd := clickMouseCmd(app, cell.X, cell.Y)
			if status := openStatus(cmd); model.modal != noModal || status != "Opened "+url || len(*opened) != 1 {
				t.Fatalf("system player: modal=%v, %q, calls %v", model.modal, status, *opened)
			}
			return
		}
	}
	t.Fatal("missing clickable remote video button")
}

func TestExternalOpenRefusesRemoteAndUnsafeTargets(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("a.png", previewPNG(t, 2, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	opened := stubOpener(t, true)
	if status := openImageTarget(gitpkg.ReviewSource{}, imageTarget{path: "a.png"}); !strings.HasPrefix(status, "Not opened") || len(*opened) != 0 {
		t.Fatalf("remote: %q %v", status, *opened)
	}
	remoteSession = func() bool { return false }
	for _, tc := range []struct {
		target imageTarget
		want   string
	}{
		{imageTarget{path: "missing.png"}, "no such file"},
		{imageTarget{path: "a.txt"}, "not an image file"},
		{imageTarget{path: "script.command", line: 1}, "not an image file"},
	} {
		if status := openImageTarget(gitpkg.ReviewSource{}, tc.target); !strings.Contains(status, tc.want) {
			t.Errorf("%+v: %q", tc.target, status)
		}
	}
	app := AppModel{}
	app.openImageExternally(imageTarget{url: "ftp://example.org/a.png"})
	if !strings.Contains(app.locationError, "unsupported or invalid destination") {
		t.Errorf("unsupported media URL: %q", app.locationError)
	}
	if len(*opened) != 0 {
		t.Fatalf("opened=%v", *opened)
	}

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	runGitIn(t, dir, "init", "-q")
	runGitIn(t, dir, "config", "user.name", "Test")
	runGitIn(t, dir, "config", "user.email", "test@example.com")
	runGitIn(t, dir, "add", "a.png")
	runGitIn(t, dir, "commit", "-qm", "base")
	if err := os.WriteFile("a.png", previewPNG(t, 6, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	status := openImageTarget(gitpkg.ReviewSource{Scope: "staged"}, imageTarget{path: "a.png", before: true})
	if status != "Opened a.png (before)" || len(*opened) != 1 {
		t.Fatalf("before side: %q %v", status, *opened)
	}
	temp := strings.TrimPrefix((*opened)[0], externalOpener()+" ")
	t.Cleanup(func() { os.Remove(temp) })
	data, err := os.ReadFile(temp)
	if err != nil || filepath.Ext(temp) != ".png" || string(data) != string(previewPNG(t, 2, 2)) {
		t.Fatalf("temp copy %s: %v", temp, err)
	}
}

func TestLightboxCyclesImagesOnTheLine(t *testing.T) {
	app := setupAppWithDoc(t, "![a](a.png)\n![a](a.png) ![b](b.png) ![web](https://example.org/c.png)\nsecond ![c](c.png)\n")
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	refs := app.findMarkdownImages()().(markdownImagesMsg)
	if len(refs.images) != 5 {
		t.Fatalf("refs=%+v", refs.images)
	}
	app.tab().markdownImagesPending = true
	app.tab().markdownImages = refs.images
	for i := range app.tab().markdownImages {
		ref := &app.tab().markdownImages[i]
		if ref.url == "" {
			ref.image = &inlineImage{id: 0x100 + i, width: 160, height: 80, columns: 20, rows: 5, ready: true}
		}
	}
	app = pressKey(app, 'j')
	app = pressKey(app, 'j')
	app = pressAltKey(app, 'o')
	if app.modal != referenceMenuModal || len(app.linkChoices.rows) != 3 {
		t.Fatalf("image choices = %+v", app.linkChoices.rows)
	}
	app, cmd := pressKeyCmd(app, tea.KeyEnter)
	if app.modal != lightboxModal || cmd == nil || !strings.HasSuffix(app.lightbox.target.path, "a.png") || len(app.lightbox.siblings) != 3 {
		t.Fatalf("first image: modal=%v lightbox=%+v", app.modal, app.lightbox)
	}
	app = loadLightbox(app, 0x201, 160, 80)
	app, _ = updateApp(app, lightboxReadyMsg{id: 0x201, columns: app.lightbox.image.columns, rows: app.lightbox.image.rows})
	if !strings.Contains(ansi.Strip(app.View().Content), "image 1 of 3 on the line") {
		t.Fatal("guide does not count the line's images")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if cmd == nil || app.lightbox.image.id != 0 || app.lightbox.index != 1 {
		t.Fatalf("second image: %+v", app.lightbox)
	}
	app = loadLightbox(app, 0x202, 160, 80)
	// Images stay in the terminal while the lightbox is open, so going back
	// shows them at once.
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if app.lightbox.image.id != 0x201 || app.lightbox.index != 0 {
		t.Fatalf("the web image has no preview and is skipped: %+v", app.lightbox)
	}
	if raw := strings.Join(rawMessages(cmd), ""); !strings.Contains(raw, "a=p") || strings.Contains(raw, "a=d") {
		t.Fatalf("going back should only place the kept image: %q", raw)
	}
	app, _ = pressKeyCmd(app, tea.KeyLeft)
	if app.lightbox.image.id != 0x202 {
		t.Fatalf("left arrow should go back: %+v", app.lightbox)
	}
	app, cmd = pressKeyCmd(app, tea.KeyEscape)
	if raw := strings.Join(rawMessages(cmd), ""); !strings.Contains(raw, deleteImage(0x201)) || !strings.Contains(raw, deleteImage(0x202)) || strings.Contains(raw, deleteImage(0x101)) {
		t.Fatalf("closing should delete the lightbox's images and keep the inline ones: %q", raw)
	}
	app = pressKey(app, 'j')
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if app.modal != lightboxModal || cmd == nil || !strings.HasSuffix(app.lightbox.target.path, "c.png") || len(app.lightbox.siblings) != 1 {
		t.Fatalf("single image line: %+v", app.lightbox)
	}
	if strings.Contains(ansi.Strip(app.View().Content), "on the line") {
		t.Fatal("single image shows no cycling guide")
	}
}

func TestImageFitStopsAtPixelSize(t *testing.T) {
	img := inlineImage{width: 100, height: 50}
	if cols, rows := img.fit(80, 40, cellSize{}); cols != 80 || rows != 20 {
		t.Fatalf("unknown cell size: %dx%d", cols, rows)
	}
	cell := cellSize{width: 10, height: 20}
	if cols, rows := img.fit(80, 40, cell); cols != 10 || rows != 3 {
		t.Fatalf("native cap: %dx%d", cols, rows)
	}
	if cols, rows := img.fit(4, 40, cell); cols != 4 || rows != 1 {
		t.Fatalf("narrow box keeps the cell proportions: %dx%d", cols, rows)
	}
	icon := inlineImage{width: 8, height: 8}
	if cols, rows := icon.size(60, 20, cell); cols != 1 || rows != 1 {
		t.Fatalf("icon preview: %dx%d", cols, rows)
	}
}

func TestLightboxCyclesImageRevisions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status gitpkg.ChangeStatus
		before bool
		count  int
	}{
		{gitpkg.StatusModified, true, 2},
		{gitpkg.StatusRenamed, true, 2},
		{gitpkg.StatusAdded, false, 1},
		{gitpkg.StatusDeleted, true, 1},
	} {
		t.Run(tc.status.String(), func(t *testing.T) {
			app := NewCodeReviewApp([]gitpkg.FileChange{{Path: "image.png", Status: tc.status, Binary: true}}, "HEAD", AppConfig{})
			app, _ = updateApp(app, app.loadDocuments()())
			app.images.enabled = true
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
			app.tab().preview.before.image = &inlineImage{id: 101, width: 160, height: 80, columns: 20, rows: 5, ready: true}
			app.tab().preview.after.image = &inlineImage{id: 102, width: 160, height: 80, columns: 20, rows: 5, ready: true}
			app.rebuildContent()
			app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
			if app.modal != lightboxModal || cmd == nil || app.lightbox.target.before != tc.before || len(app.lightbox.siblings) != tc.count {
				t.Fatalf("M-o did not open the first available revision: %+v", app.lightbox)
			}
			check := func(wantBefore bool) {
				t.Helper()
				label, id := "After", 202
				if wantBefore {
					label, id = "Before", 201
				}
				if app.lightbox.image.id == 0 {
					app = loadLightbox(app, id, 160, 80)
				}
				content, _, _ := app.lightboxContent()
				if app.lightbox.image.id != id || !strings.Contains(ansi.Strip(content), "image.png ("+label+")") || strings.Contains(content, "on the line") {
					t.Fatalf("wrong revision or caption: %+v %q", app.lightbox, ansi.Strip(content))
				}
			}
			check(tc.before)
			for _, key := range []rune{tea.KeyRight, tea.KeyLeft} {
				app, _ = pressKeyCmd(app, key)
				wantBefore := tc.before
				if tc.count == 2 && key == tea.KeyRight {
					wantBefore = false
				}
				check(wantBefore)
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
			check(tc.count == 1 && tc.before)
			app, _ = pressKeyCmd(app, tea.KeyEscape)
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
			check(tc.before)
			app, _ = pressKeyCmd(app, tea.KeyEscape)
			for _, before := range app.tab().previewSides() {
				for _, side := range app.tab().previewSides() {
					img := app.tab().preview.side(side).image
					app, _ = updateApp(app, imageReadyMsg{path: app.tab().path, before: side, id: img.id, columns: img.columns, rows: img.rows})
				}
				target := app.tab().imageTarget(before)
				_, cells := linkCells(app.View().Content, target.uri())
				var point tea.Mouse
				found := false
				for _, cell := range cells {
					if app.referenceAt(cell.X, cell.Y) == target.uri() {
						point, found = cell, true
						break
					}
				}
				if !found {
					t.Fatalf("no clickable preview for %+v", target)
				}
				app, cmd = clickMouseCmd(app, point.X, point.Y)
				if cmd == nil || app.modal != lightboxModal || len(app.lightbox.siblings) != tc.count {
					t.Fatalf("preview click did not open the revision group: %+v", app.lightbox)
				}
				check(before)
				app, _ = pressKeyCmd(app, tea.KeyEscape)
			}
		})
	}
}

func TestStandaloneImageLightbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, previewPNG(t, 160, 80), 0o644); err != nil {
		t.Fatal(err)
	}
	app := NewApp(path, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	app.tab().preview.after.image = &inlineImage{id: 101, width: 160, height: 80, columns: 20, rows: 5, ready: true}
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if app.modal != lightboxModal || cmd == nil || len(app.lightbox.siblings) != 1 || app.lightbox.target.before {
		t.Fatalf("standalone image did not open: %+v", app.lightbox)
	}
	content, _, _ := app.lightboxContent()
	if strings.Contains(content, "(After)") || strings.Contains(content, "(Before)") {
		t.Fatal("standalone image should have no diff-side caption")
	}
	app = loadLightbox(app, 301, 160, 80)
	app = pressKey(app, tea.KeyRight)
	if app.lightbox.image.id != 301 {
		t.Fatal("a standalone image has no other revision")
	}
}

func TestLightboxZoomReversesAtLimits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		width, height int
		wheel         bool
	}{
		{"icon", 16, 16, false},
		{"uneven", 31, 31, false},
		{"uneven wheel", 31, 31, true},
		{"gradient", 960, 540, false},
		{"banner", 1134, 340, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := NewApp("image.png", AppConfig{})
			app, _ = updateApp(app, app.loadDocuments()())
			app.images.enabled = true
			app.images.cell = cellSize{width: 13, height: 27}
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 35})
			app.openLightbox(imageTarget{path: "image.png"}, nil)
			app = loadLightbox(app, 101, tc.width, tc.height)
			// Both controls dispatch to the same zoom logic. Exercise wheel
			// input once with uneven cells instead of repeating every size.
			cycle := []bool{true, false}
			if tc.name == "uneven" || tc.wheel {
				cycle = append(cycle, true, false)
			}
			for _, in := range cycle {
				for range len(lightboxZoomLevels) {
					var msg tea.Msg = tea.KeyPressMsg{Code: '-'}
					if in {
						msg = tea.KeyPressMsg{Code: '+'}
					}
					if tc.wheel {
						button := tea.MouseWheelDown
						if in {
							button = tea.MouseWheelUp
						}
						msg = tea.MouseWheelMsg{Button: button}
					}
					app, _ = updateApp(app, msg)
					img := app.lightbox.image
					app, _ = updateApp(app, lightboxReadyMsg{id: img.id, columns: img.columns, rows: img.rows})
				}
				level := lightboxZoomLevels[0]
				if in {
					level = lightboxZoomLevels[len(lightboxZoomLevels)-1]
				}
				cols, rows := app.lightboxCells(level)
				img := app.lightbox.image
				if img.columns != cols || img.rows != rows || !img.ready {
					t.Fatalf("in=%v: zoom stuck at %d%% (%dx%d), want %dx%d", in, app.lightboxPercent(), img.columns, img.rows, cols, rows)
				}
			}
		})
	}
}

func TestMissingImageReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, previewPNG(t, 160, 80), 0o644); err != nil {
		t.Fatal(err)
	}
	app := NewApp(path, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	app.tab().preview.after.image = &inlineImage{id: 101, width: 160, height: 80, columns: 20, rows: 5, ready: true}
	key := commentImageKey{target: imageTarget{path: path}, width: 40}
	app.commentImages = map[commentImageKey]*previewSide{key: {attempted: true, image: &inlineImage{id: 102, width: 160, height: 80}}}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	app = loadLightbox(app, 201, 160, 80)
	if app.modal != lightboxModal || app.lightbox.image.id != 201 {
		t.Fatalf("lightbox did not load its image: %+v", app.lightbox.image)
	}

	missing := func(id int) uv.KittyGraphicsEvent {
		return uv.KittyGraphicsEvent{Options: kitty.Options{ID: id, PlacementID: id}, Payload: []byte("ENOENT: image not found")}
	}
	// The terminal dropped the image, as it does at its storage limit.
	app, _ = updateApp(app, missing(101))
	side := &app.tab().preview.after
	if side.image != nil || side.failed {
		t.Fatalf("missing image was kept: %+v", side)
	}
	if app.commentImages[key].image == nil || app.lightbox.image.id != 201 {
		t.Fatal("another image was dropped")
	}
	app, cmd := updateApp(app, missing(201))
	if app.lightbox.image.id != 0 || cmd == nil {
		t.Fatalf("lightbox kept a missing image: %+v", app.lightbox.image)
	}
	var loaded lightboxLoadedMsg
	for _, msg := range commandMessages(cmd) {
		if msg, ok := msg.(lightboxLoadedMsg); ok {
			loaded = msg
		}
	}
	if loaded.err != nil || loaded.id == 0 || loaded.id == 201 {
		t.Fatalf("lightbox did not send the image again: %+v", loaded.imageLoadedMsg)
	}
	app, _ = updateApp(app, loaded)
	if app.lightbox.image.id != loaded.id {
		t.Fatalf("lightbox shows image %d, want %d", app.lightbox.image.id, loaded.id)
	}
	// A terminal that keeps losing the image ends the retries.
	app, cmd = updateApp(app, missing(loaded.id))
	if !strings.Contains(app.locationError, "did not keep it") || slices.ContainsFunc(commandMessages(cmd), func(msg tea.Msg) bool {
		_, reload := msg.(lightboxLoadedMsg)
		return reload
	}) {
		t.Fatalf("lightbox retried without end: %q", app.locationError)
	}
	for range maxLostImageReloads + 1 {
		app.commentImages[key].image = &inlineImage{id: 102}
		app, _ = updateApp(app, missing(102))
	}
	if lost := app.commentImages[key]; lost.image != nil || !lost.failed {
		t.Fatalf("comment image retried without end: %+v", lost)
	}
}
