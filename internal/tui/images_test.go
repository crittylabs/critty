package tui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/imageinfo"
	"github.com/crittylabs/critty/v4/internal/review"
)

func previewPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTextReviewDoesNotProbeImages(t *testing.T) {
	app := setupParallelAppWithDoc(t, "# Text only\n\nNo image previews.\n")
	if app.images.checking {
		t.Fatal("loading a text review started an image capability check")
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	app, _ = updateApp(app, app.findMarkdownImages()())
	if app.images.checking || app.prepareImage() != nil {
		t.Fatal("text without previews scheduled an image capability check")
	}
}

func TestImageAttachmentPreviewAndLightbox(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/sample.png"
	data := previewPNG(t, 64, 32)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	docs, err := review.ReadAttachedDocuments([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := review.OpenSession(dir, "image")
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.ReplaceDocuments(docs); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	saved, err := sess.LoadDocuments()
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(nil, "", AppConfig{Session: sess, Documents: saved.Documents, Patch: &gitpkg.Patch{}})
	app.tab().state = &fileReview{}
	app.width, app.height = 100, 32
	app.recalculateLayout()
	app.images = imageDisplay{attempts: maxImageProbeAttempts}
	msg := app.prepareImage()().(imageInfoMsg)
	model, _ := app.Update(msg)
	app = model.(AppModel)
	caption := fmt.Sprintf("Image (PNG 64x32 %dB)", len(data))
	if got := ansi.Strip(app.contentViewport.GetContent()); strings.TrimSpace(got) != caption {
		t.Fatalf("image attachment fallback: %s", got)
	}
	app.images.enabled = true
	loaded := app.loadImage(false)().(imageLoadedMsg)
	if loaded.err != nil || loaded.width != 64 || loaded.height != 32 {
		t.Fatalf("image attachment preview: %+v", loaded)
	}
	app.tab().preview.after.image = &inlineImage{id: 100, width: 64, height: 32, columns: 8, rows: 2, ready: true}
	app.rebuildContent()
	if !strings.ContainsRune(app.contentViewport.GetContent(), kitty.Placeholder) {
		t.Fatal("attachment image was not rendered inline")
	}
	if got := strings.TrimSpace(strings.Split(ansi.Strip(app.contentViewport.GetContent()), "\n")[1]); got != caption {
		t.Fatalf("inline image attachment caption: %q", got)
	}
	app.openImageAtCursor()
	if app.modal != lightboxModal {
		t.Fatal("image attachment did not open its lightbox")
	}
	lightbox := app.loadLightboxImage(app.lightbox.target)().(lightboxLoadedMsg)
	if lightbox.err != nil || lightbox.width != 64 {
		t.Fatalf("lightbox read mutable source: %+v", lightbox)
	}
	opened := stubOpener(t, false)
	if cmd := app.openImageExternally(app.lightbox.target); cmd == nil {
		t.Fatal("image snapshot cannot open externally")
	} else {
		cmd()
	}
	snapshot, err := saved.Documents[0].ImagePath(sess.Dir)
	if err != nil || len(*opened) != 1 || !strings.HasSuffix((*opened)[0], " "+snapshot) {
		t.Fatalf("external viewer did not use snapshot: %v, %v", *opened, err)
	}
}

type previewOutput struct {
	mu sync.Mutex
	bytes.Buffer
	changed chan struct{}
}

func (w *previewOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.Buffer.Write(p)
	w.mu.Unlock()
	select {
	case w.changed <- struct{}{}:
	default:
	}
	return n, err
}

func (w *previewOutput) output() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.String()
}

func TestPreviewTerminalRoundTrip(t *testing.T) {
	// Real probe deadlines require predictable scheduling; run before the
	// parallel rendering tests.
	// Retries are covered by the model tests; one lost probe checks that the
	// timeout fires in a running program.
	for _, tc := range []struct {
		encoded bool
		lost    int
	}{{false, 0}, {true, 1}} {
		t.Run(fmt.Sprintf("csi-u=%t/lostProbes=%d", tc.encoded, tc.lost), func(t *testing.T) {
			t.Parallel()
			testPreviewTerminalRoundTrip(t, tc.lost, tc.encoded)
		})
	}
}

func testPreviewTerminalRoundTrip(t *testing.T, lost int, encoded bool) {
	dir := t.TempDir()
	path := dir + "/image.png"
	if err := os.WriteFile(path, previewPNG(t, 3, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	app := NewApp(path, AppConfig{})
	app.images.tmux = encoded
	out := &previewOutput{changed: make(chan struct{}, 1)}
	input, replies, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := input.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Error(err)
		}
		if err := replies.Close(); err != nil {
			t.Error(err)
		}
	})
	p := tea.NewProgram(app, tea.WithInput(input), tea.WithOutput(out),
		tea.WithWindowSize(80, 24), tea.WithColorProfile(colorprofile.ANSI256), tea.WithoutSignalHandler())
	type result struct {
		model tea.Model
		err   error
	}
	done := make(chan result, 1)
	go func() { model, err := p.Run(); done <- result{model, err} }()
	t.Cleanup(func() { p.Kill() })
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	seen := make(map[int]bool)
	for {
		select {
		case <-deadline.C:
			t.Fatal("terminal did not display image")
		case <-out.changed:
			output := out.output()
			for _, sequence := range strings.Split(output, "\x1b_G")[1:] {
				header, _, ok := strings.Cut(sequence, ";")
				if !ok {
					continue
				}
				var options kitty.Options
				if err := options.UnmarshalText([]byte(header)); err != nil {
					t.Fatal(err)
				}
				if options.Action != kitty.TransmitAndPut || seen[options.ID] {
					continue
				}
				seen[options.ID] = true
				if len(seen) > lost {
					response := fmt.Sprintf("\x1b[4;8R\x1b_Gi=%d;OK\x1b\\\x1b[2;1R", options.ID)
					if encoded {
						response = fmt.Sprintf("\x1b[95;3uGi=%d;OK\x1b[92;3u\x1b[91;3u2;1R", options.ID)
					}
					if _, err := replies.WriteString(response); err != nil {
						t.Fatal(err)
					}
				}
			}
			if strings.ContainsRune(output, kitty.Placeholder) {
				p.Quit()
				finished := <-done
				if finished.err != nil {
					t.Fatal(finished.err)
				}
				img := finished.model.(AppModel).tabs[0].preview.after.image
				if img == nil || !img.ready {
					t.Fatal("image displayed before transmission completed")
				}
				color := fmt.Sprintf("38;2;%d;%d;%d", img.id>>16&255, img.id>>8&255, img.id&255)
				if !strings.Contains(output, color) {
					t.Fatal("renderer downsampled image ID")
				}
				if !strings.Contains(output, "a=p,U=1") || !strings.Contains(output, ";iVBOR") {
					t.Fatal("terminal did not receive PNG and virtual placement")
				}
				return
			}
		case finished := <-done:
			t.Fatalf("terminal exited early: %v", finished.err)
		}
	}
}

func TestCachedPreviewTransmission(t *testing.T) {
	t.Parallel()
	// Use enough detail for several Kitty chunks.
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for i := range img.Pix {
		img.Pix[i] = byte(i * i >> 8)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	d := imageDisplay{cache: &previewCache{}}
	for _, tmux := range []bool{false, true} {
		d.tmux = tmux
		first := d.encode(data.Bytes(), imageLoadedMsg{markdown: 1})
		if first.err != nil || !strings.Contains(first.sequence, "m=1") {
			t.Fatalf("expected chunked transmission: %v", first.err)
		}
		key := transmissionKey{digest: first.digest, tmux: tmux}
		msg := imageLoadedMsg{path: "other.png"}
		if !d.cache.reuse(key, &msg) || msg.info != first.info || msg.path != "other.png" {
			t.Fatal("transmission lost metadata or replaced the request")
		}
		var want strings.Builder
		err := kitty.EncodeGraphics(&want, img, &kitty.Options{ID: msg.id, Action: kitty.Transmit, Format: kitty.PNG, Transmission: kitty.Direct, Quiet: 2, Chunk: true, ChunkFormatter: d.wrap})
		if err != nil || msg.sequence != want.String() {
			t.Fatalf("cached transmission differs from a fresh one (tmux=%t): %v", tmux, err)
		}
	}
}

func TestCachedMathCanvas(t *testing.T) {
	t.Parallel()
	d := imageDisplay{cache: &previewCache{}, cell: cellSize{8, 16}}
	data := previewPNG(t, 40, 60)
	for _, tc := range []struct {
		name          string
		math, inline  bool
		cell          cellSize
		width, height int
	}{
		{"plain", false, false, cellSize{8, 16}, 40, 60},
		{"block", true, false, cellSize{8, 16}, 48, 96},
		{"inline", true, true, cellSize{8, 16}, 48, 144},
		{"resized", true, true, cellSize{10, 16}, 60, 144},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.cell = tc.cell
			for range 2 {
				msg := d.encode(data, imageLoadedMsg{rendered: tc.math, renderKind: renderedMath, renderInline: tc.inline})
				if msg.err != nil || msg.width != tc.width || msg.height != tc.height || msg.info.Width != 40 || msg.info.Height != 60 {
					t.Fatalf("canvas %dx%d, source %v, error %v", msg.width, msg.height, msg.info, msg.err)
				}
			}
		})
	}
}

func TestPreviewDecodeLimits(t *testing.T) {
	t.Parallel()
	data := previewPNG(t, 3, 2)
	img, _, err := decodePreview(data)
	if err != nil || img.Bounds().Dx() != 3 || img.Bounds().Dy() != 2 {
		t.Fatalf("decode: %v, %v", img, err)
	}
	for _, data := range [][]byte{nil, []byte("not an image"), make([]byte, maxPreviewBytes+1)} {
		if _, _, err := decodePreview(data); err == nil {
			t.Fatal("accepted invalid or oversized image")
		}
	}
	// A one-pixel GIF frame on an oversized canvas exercises the decoded
	// image size limit without allocating and compressing millions of pixels.
	palette := color.Palette{color.Black, color.White}
	var oversized bytes.Buffer
	if err := gif.EncodeAll(&oversized, &gif.GIF{
		Image:  []*image.Paletted{image.NewPaletted(image.Rect(0, 0, 1, 1), palette)},
		Delay:  []int{0},
		Config: image.Config{ColorModel: palette, Width: 4097, Height: 4096},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := decodePreview(oversized.Bytes()); err == nil || !strings.Contains(err.Error(), "16 megapixels") {
		t.Fatalf("oversized canvas: %v", err)
	}
}

func TestImageProbeSequence(t *testing.T) {
	t.Setenv("TMUX", "test")
	d := newImageDisplay()
	sequence := d.probeSequence()
	if !strings.HasPrefix(sequence, "\x1bPtmux;") || !strings.Contains(sequence, "U=1") {
		t.Fatalf("probe not passed through tmux: %q", sequence)
	}
	query := strings.Index(sequence, ansi.RequestCursorPositionReport)
	cleanup := strings.Index(sequence, "a=d,d=I")
	if query < 0 || cleanup < query || !strings.Contains(sequence, ansi.SaveCursor) ||
		!strings.Contains(sequence, ansi.RestoreCursor) || !strings.Contains(sequence, ";AAAAAA==") {
		t.Fatalf("probe does not measure and clean up a transparent placement: %q", sequence)
	}
}

func TestImageCapabilityRequiresVirtualPlacement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		cursor  tea.CursorPositionMsg
		payload string
		enabled bool
	}{
		{"virtual placement", tea.CursorPositionMsg{X: 0, Y: 1}, "OK", true},
		{"ignored extension", tea.CursorPositionMsg{X: 1, Y: 1}, "OK", false},
		{"unsupported graphics", tea.CursorPositionMsg{X: 0, Y: 1}, "EINVAL", false},
	} {
		for _, order := range []string{"reply first", "cursor first"} {
			t.Run(tc.name+", "+order, func(t *testing.T) {
				app := AppModel{images: newImageDisplay()}
				app.images.checking = true
				app.images.attempts = 1
				reply := uv.KittyGraphicsEvent{Options: kitty.Options{ID: app.images.probeID}, Payload: []byte(tc.payload)}
				messages := []tea.Msg{reply, tc.cursor}
				if order == "cursor first" {
					// The Herdr desktop app's order: the report counts at the timeout.
					messages = []tea.Msg{tc.cursor, reply, imageProbeTimeoutMsg{app.images.probeID}}
				}
				for i, msg := range messages {
					model, _ := app.Update(msg)
					app = model.(AppModel)
					if app.images.enabled != (i == len(messages)-1 && tc.enabled) {
						t.Fatalf("message %d: enabled=%t", i, app.images.enabled)
					}
				}
				model, _ := app.Update(tea.CursorPositionMsg{X: 0, Y: 1})
				if model.(AppModel).images.enabled != tc.enabled {
					t.Fatal("later cursor reply changed capability")
				}
			})
		}
	}
}

func TestImageProbeSpinnerFollowsCurrentCheck(t *testing.T) {
	for _, symbols := range []icons.Set{icons.Plain, icons.Nerd} {
		app := AppModel{icons: symbols, images: imageDisplay{checking: true, probeID: 1}}
		first := app.imagesButton()
		model, cmd := app.updateImageCapability(imageProbeFrameMsg{1})
		app = model.(AppModel)
		second := app.imagesButton()
		if first == second || lipgloss.Width(first) != lipgloss.Width(second) || cmd == nil {
			t.Fatal("spinner did not advance within the same width")
		}
		app.images.probeID = 2
		model, cmd = app.updateImageCapability(imageProbeFrameMsg{1})
		app = model.(AppModel)
		if app.imagesButton() != second || cmd != nil {
			t.Fatal("stale frame advanced the spinner")
		}
		app.images.checking = false
		model, cmd = app.updateImageCapability(imageProbeFrameMsg{2})
		app = model.(AppModel)
		if app.imagesButton() == second || lipgloss.Width(app.imagesButton()) != lipgloss.Width(first) || cmd != nil {
			t.Fatal("spinner did not stop within the same width")
		}
	}
}

func TestImageProbeRetriesAndIgnoresStaleResponses(t *testing.T) {
	t.Parallel()
	app := AppModel{images: newImageDisplay()}
	app.images.checking = true
	var previous int
	var cmd tea.Cmd
	for attempt := 1; attempt <= maxImageProbeAttempts; attempt++ {
		id := app.images.probeID
		if id == previous {
			t.Fatal("retry reused its image ID")
		}
		app, cmd = updateApp(app, imageProbeMsg{id})
		if cmd == nil || app.images.attempts != attempt {
			t.Fatalf("attempt %d: no probe or timeout", attempt)
		}
		if attempt == 1 {
			app, _ = updateApp(app, imageProbeSkippedMsg{id: id, retryOnFocus: true})
		}
		if previous != 0 {
			app, _ = updateApp(app, uv.KittyGraphicsEvent{Options: kitty.Options{ID: previous}, Payload: []byte("OK")})
			app, _ = updateApp(app, tea.CursorPositionMsg{X: 7, Y: 3})
			app, _ = updateApp(app, imageProbeTimeoutMsg{previous})
			app, _ = updateApp(app, imageProbeMsg{previous})
			if app.images.probeReply != "" || app.images.probeCursor != nil || app.images.retryOnFocus ||
				!app.images.checking || app.images.attempts != attempt {
				t.Fatal("old response or timer contaminated the retry")
			}
		}
		if attempt < maxImageProbeAttempts {
			app, cmd = updateApp(app, imageProbeTimeoutMsg{id})
			if cmd == nil || !app.images.checking {
				t.Fatal("missing retry after lost probe")
			}
			previous = id
			continue
		}
		app, _ = updateApp(app, uv.KittyGraphicsEvent{Options: kitty.Options{ID: id}, Payload: []byte("OK")})
		app, _ = updateApp(app, tea.CursorPositionMsg{X: 0, Y: 1})
		app, _ = updateApp(app, imageProbeTimeoutMsg{id})
		if !app.images.enabled || app.images.checking {
			t.Fatal("retry did not recover supported terminal")
		}
	}
}

func TestImageProbeRetriesAfterSkippedQuery(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "first\nsecond\n")
	app.images = newImageDisplay()
	app.images.checking = true
	for attempt := 1; attempt <= maxImageProbeAttempts; attempt++ {
		id := app.images.probeID
		app, _ = updateApp(app, imageProbeMsg{id})
		app, _ = updateApp(app, imageProbeSkippedMsg{id: id, retryOnFocus: true})
		if !app.images.checking || app.images.attempts != attempt {
			t.Fatalf("attempt %d: skipped query ended the check: %+v", attempt, app.images)
		}
		var cmd tea.Cmd
		app, cmd = updateApp(app, imageProbeTimeoutMsg{id})
		if attempt < maxImageProbeAttempts && (cmd == nil || !app.images.checking || app.images.probeID == id) {
			t.Fatalf("attempt %d: no retry after the skipped query", attempt)
		}
	}
	if app.images.checking || !strings.Contains(app.imagesButton(), app.icons.Glyph(icons.Unavailable, "⚠︎")) {
		t.Fatal("repeatedly skipped queries did not finish")
	}
	app, _ = updateApp(app, imageProbeSkippedMsg{id: app.images.probeID, retryOnFocus: true})
	if app.images.checking {
		t.Fatal("a late skip restarted the check")
	}
	probeID, cursorLine := app.images.probeID, app.tab().cursorLine
	navigation, _ := updateApp(app, tea.KeyPressMsg{Code: tea.KeyDown})
	if navigation.tab().cursorLine != cursorLine+1 {
		t.Fatal("down key did not move the cursor")
	}
	if navigation.images.checking || navigation.images.probeID != probeID {
		t.Fatal("moving the cursor restarted the image check")
	}
	for _, msg := range []tea.Msg{
		tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: 1, Y: 1},
		tea.MouseReleaseMsg{X: 1, Y: 1, Button: tea.MouseLeft},
		tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelDown},
	} {
		navigation, _ := updateApp(app, msg)
		if navigation.images.checking || navigation.images.probeID != probeID {
			t.Errorf("%T restarted the image check", msg)
		}
	}
	focus := tea.FocusMsg{}
	app, cmd := updateApp(app, focus)
	if cmd == nil || !app.images.checking || app.images.attempts != 0 || app.images.retryOnFocus || app.images.probeID == probeID {
		t.Fatalf("focus after skipped queries did not restart the check: %+v", app.images)
	}
	probeID = app.images.probeID
	app, _ = updateApp(app, focus)
	if app.images.probeID != probeID {
		t.Fatal("focus restarted a pending check")
	}
	app.images.checking = false
	app, _ = updateApp(app, focus)
	if app.images.checking {
		t.Fatal("focus retried an unanswered check")
	}
	app.images.retryOnFocus, app.images.enabled = true, true
	app, _ = updateApp(app, focus)
	if app.images.checking {
		t.Fatal("focus retried a confirmed terminal")
	}
	app.images.enabled, app.images.hidden = false, true
	app, _ = updateApp(app, focus)
	if app.images.checking {
		t.Fatal("focus retried hidden previews")
	}
}

func TestImageProbeExhaustionAndManualRecheck(t *testing.T) {
	t.Parallel()
	for _, mouse := range []bool{false, true} {
		t.Run(fmt.Sprintf("mouse=%t", mouse), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			app.images = newImageDisplay()
			exhaust := func() {
				for attempt := 0; attempt < maxImageProbeAttempts; attempt++ {
					id := app.images.probeID
					app, _ = updateApp(app, imageProbeMsg{id})
					app, _ = updateApp(app, imageProbeTimeoutMsg{id})
				}
				if app.images.checking || !strings.Contains(app.imagesButton(), app.icons.Glyph(icons.Unavailable, "⚠︎")) {
					t.Fatal("unanswered probes did not finish")
				}
			}
			app.images.checking = true
			exhaust()
			recheck := func(msg tea.Msg) {
				previous := app.images.probeID
				var cmd tea.Cmd
				app, cmd = updateApp(app, msg)
				if cmd == nil || !app.images.checking || app.images.hidden || app.images.probeID == previous || app.images.attempts != 0 {
					t.Fatalf("%T did not start a fresh probe cycle", msg)
				}
				app, _ = updateApp(app, imageProbeTimeoutMsg{previous})
				if !app.images.checking || app.images.attempts != 0 {
					t.Fatal("old timeout ended the manual check")
				}
			}
			key := tea.KeyPressMsg{Code: 'I', Text: "I"}
			if mouse {
				app.width, app.height = 100, 40
				app.recalculateLayout()
				_, layout := app.renderReviewScreen()
				recheck(tea.MouseClickMsg{X: layout.rect(buttonImages).left, Y: layout.rect(buttonImages).top, Button: tea.MouseLeft})
			} else {
				// Automatic retries have a limit, but separate manual checks do not.
				for range maxImageProbeAttempts {
					recheck(key)
					exhaust()
				}
				recheck(key)
			}
			recheck(key)
			id := app.images.probeID
			app, _ = updateApp(app, imageProbeMsg{id})
			app, _ = updateApp(app, uv.KittyGraphicsEvent{Options: kitty.Options{ID: id}, Payload: []byte("OK")})
			app, _ = updateApp(app, tea.CursorPositionMsg{X: 0, Y: 1})
			if !app.images.enabled || app.images.hidden {
				t.Fatal("manual recheck did not restore previews")
			}
		})
	}
}

func TestImageProbeDoesNotRetryOnTextInput(t *testing.T) {
	t.Parallel()
	for _, checking := range []bool{false, true} {
		t.Run(fmt.Sprintf("checking=%t", checking), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			app.images = newImageDisplay()
			app.images.checking = checking
			app.modal = commentModal
			app.modalTextarea.Focus()
			previous := app.images.probeID
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'a', Text: "a"})
			if app.images.checking != checking || app.images.probeID != previous {
				t.Fatal("text input restarted image detection")
			}
			id := app.images.probeID
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'b', Text: "b"})
			if app.images.probeID != id || app.modalTextarea.Value() != "ab" {
				t.Fatal("retry repeated or intercepted normal input")
			}
			for attempt := 0; attempt < maxImageProbeAttempts; attempt++ {
				id := app.images.probeID
				app, _ = updateApp(app, imageProbeMsg{id})
				app, _ = updateApp(app, imageProbeTimeoutMsg{id})
			}
			id = app.images.probeID
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'c', Text: "c"})
			if app.images.checking || app.images.probeID != id || app.modalTextarea.Value() != "abc" {
				t.Fatal("later key retried unavailable detection")
			}
		})
	}
	app := setupPrivateAppWithDoc(t, "source\n")
	app.images = newImageDisplay()
	app.images.enabled = true
	id := app.images.probeID
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
	if app.images.probeID != id {
		t.Fatal("confirmed terminal was checked again")
	}
}

func TestImageProbeStartsOnceWhenSelectingPreview(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, path, content string
		binary, want        bool
	}{
		{"image", "image.png", "", true, true},
		{"document image", "images.md", "![preview](image.png)", false, true},
		{"document text", "text.md", "plain text", false, false},
		{"remote image", "remote.md", "![remote](https://example.com/image.png)", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "text\n")
			app.multiFile = true
			app.images.checking = false
			app.tabs = append(app.tabs, FileTab{path: tc.path, isBinary: tc.binary, isMarkdown: !tc.binary,
				viewDocument: true, doc: document.FromContent(tc.path, []byte(tc.content)), state: &fileReview{}})
			app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
			if app.activeTab != 1 {
				t.Fatal("tab key did not select the preview tab")
			}
			if !tc.binary {
				app, _ = updateApp(app, app.findMarkdownImages()())
			}
			if app.images.checking != tc.want {
				t.Fatalf("initial preview check = %t, want %t", app.images.checking, tc.want)
			}
			if !tc.want {
				return
			}

			id := app.images.probeID
			app, _ = updateApp(app, imageProbeMsg{id})
			app, _ = updateApp(app, imageProbeSkippedMsg{id: id})
			app, _ = updateApp(app, imageProbeTimeoutMsg{id})
			app, _ = updateApp(app, tea.FocusMsg{})
			if app.images.checking || app.images.probeID != id {
				t.Fatal("a timeout or focus retried a blocked terminal")
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
			app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
			if app.activeTab != 1 || app.images.checking || app.images.probeID != id {
				t.Fatal("selecting the preview again retried a blocked terminal")
			}
		})
	}
}

func TestImagePlaceholderSurvivesRendering(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "text\n")
	app.width, app.height = 100, 30
	app.recalculateLayout()
	img := &inlineImage{id: 0x123456, width: 30, height: 20, ready: true}
	img.columns, img.rows = img.size(app.contentViewport.Width(), app.contentViewport.Height(), cellSize{})
	app.tab().isBinary, app.tab().doc, app.tab().preview.after.image = true, nil, img
	app.rebuildContent()
	view := app.View().Content
	lines := uv.NewStyledString(view).Lines(ansi.GraphemeWidth)
	count := 0
	for _, line := range lines {
		for _, cell := range line {
			if !strings.ContainsRune(cell.Content, kitty.Placeholder) {
				continue
			}
			count++
			if cell.Width != 1 || cell.Style.Fg == nil {
				t.Fatalf("invalid placeholder cell: %+v", cell)
			}
			r, g, b, _ := cell.Style.Fg.RGBA()
			if r>>8 != 0x12 || g>>8 != 0x34 || b>>8 != 0x56 {
				t.Fatalf("image ID changed during rendering: %+v", cell)
			}
		}
	}
	if count != img.columns*img.rows {
		t.Fatalf("placeholder count=%d want=%d", count, img.columns*img.rows)
	}
	app.comparison.commits = []gitpkg.Commit{{ShortID: "abcd"}}
	app.openDiffScope()
	menu := app.View().Content
	icon := app.icons.Glyph(icons.MarkdownImage, "🖼️")
	if strings.ContainsRune(menu, kitty.Placeholder) || !strings.Contains(menu, icon) {
		t.Fatal("opening the scope menu did not mark the hidden image")
	}
	app.modal = gotoLineModal
	dialog := app.View().Content
	if strings.ContainsRune(dialog, kitty.Placeholder) || !strings.Contains(dialog, icon) {
		t.Fatal("missing image icon behind the dialog")
	}
	app.modal = noModal
	if got := strings.Count(app.View().Content, string(kitty.Placeholder)); got != count {
		t.Fatalf("closing the dialog restored %d image cells, want %d", got, count)
	}
}

func TestMaskedImageCells(t *testing.T) {
	img := inlineImage{id: 0x123456, columns: 4, rows: 2}
	cellRows := img.linkedPlaceholder("critty://image?path=sample")
	for _, symbols := range []icons.Set{false, true} {
		icon := symbols.Glyph(icons.MarkdownImage, "🖼️")
		// Two placements of the same image, with the first one's center covered.
		sideBySide := lipgloss.JoinHorizontal(lipgloss.Top, cellRows, cellRows)
		masked := maskBackgroundImages(sideBySide, symbols, image.Rect(4, 0, 6, 2))
		want := "            \n   " + icon + "      " + icon + " "
		if !symbols {
			want = "            \n  🖼️     🖼️ "
		}
		if plain := ansi.Strip(masked); plain != want {
			t.Fatalf("masked images = %q, want %q", plain, want)
		}
		lines := uv.NewStyledString(masked).Lines(ansi.GraphemeWidth)
		bg := lines[0][2].Style.Bg
		if bg == nil {
			t.Fatal("image mask has no background")
		}
		for _, line := range lines {
			x := 0
			for _, cell := range line {
				within := x >= 2 && x < 6 || x >= 8 && x < 12
				if within != sameColor(cell.Style.Bg, bg) || cell.Style.UnderlineColor != nil || cell.Link.URL != "" {
					t.Fatalf("unexpected mask background or link at %d: %+v", x, cell)
				}
				x += cell.Width
			}
			if x != 12 {
				t.Fatalf("masked row width = %d, want 12", x)
			}
		}
	}
}

func TestMaskedImageTooNarrowForEmoji(t *testing.T) {
	img := inlineImage{id: 123, columns: 1, rows: 2}
	masked := maskBackgroundImages(img.placeholder(), false)
	if text := ansi.Strip(masked); text != "   \n   " {
		t.Errorf("one-column mask = %q", text)
	}
}

func TestImagesUseDistinctPlacementIDs(t *testing.T) {
	t.Parallel()
	images := []inlineImage{
		{id: 0x123456, columns: 32, rows: 16},
		{id: 0x654321, columns: 40, rows: 6},
	}
	for _, img := range images {
		placement := fmt.Sprintf("p=%d", img.id)
		if !strings.Contains(img.placement(2), placement+",") {
			t.Fatalf("image %d has no distinct placement ID: %q", img.id, img.placement(2))
		}
		for _, line := range uv.NewStyledString(img.placeholder()).Lines(ansi.GraphemeWidth) {
			for _, cell := range line {
				if !strings.ContainsRune(cell.Content, kitty.Placeholder) {
					continue
				}
				if cell.Style.UnderlineColor == nil {
					t.Fatal("placeholder has no placement ID")
				}
				r, g, b, _ := cell.Style.UnderlineColor.RGBA()
				id := int(r>>8)<<16 | int(g>>8)<<8 | int(b>>8)
				if id != img.id {
					t.Fatalf("placeholder placement ID=%d want=%d", id, img.id)
				}
			}
		}
	}
}

func TestPreviewReadsReviewedImage(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	runGitIn(t, dir, "init", "-q")
	runGitIn(t, dir, "config", "user.name", "Test")
	runGitIn(t, dir, "config", "user.email", "test@example.com")
	write := func(width int) {
		t.Helper()
		if err := os.WriteFile("画像.png", previewPNG(t, width, 2), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(3)
	runGitIn(t, dir, "add", "画像.png")
	runGitIn(t, dir, "commit", "-qm", "base")
	write(4)
	runGitIn(t, dir, "add", "画像.png")
	runGitIn(t, dir, "commit", "-qm", "head")
	write(5)
	runGitIn(t, dir, "add", "画像.png")
	write(6)
	for _, tc := range []struct {
		source  gitpkg.ReviewSource
		deleted bool
		width   int
	}{
		{gitpkg.ReviewSource{Scope: "all"}, false, 6},
		{gitpkg.ReviewSource{Scope: "staged"}, false, 5},
		{gitpkg.ReviewSource{Scope: "range", Base: "HEAD~1", Head: "HEAD"}, false, 4},
		{gitpkg.ReviewSource{Scope: "all"}, true, 4},
		{gitpkg.ReviewSource{Scope: "unstaged"}, true, 5},
		{gitpkg.ReviewSource{Scope: "range", Base: "HEAD~1", Head: "HEAD"}, true, 3},
	} {
		t.Run(fmt.Sprintf("%s/deleted=%t", tc.source.Scope, tc.deleted), func(t *testing.T) {
			app := AppModel{images: imageDisplay{enabled: true}, source: &tc.source,
				tabs: []FileTab{{path: "画像.png", isBinary: true, isDeleted: tc.deleted, state: &fileReview{}}}}
			size := app.loadImageInfo(tc.deleted)().(imageInfoMsg)
			if size.info.Width != tc.width || size.info.Height != 2 {
				t.Fatalf("dimensions from wrong snapshot: %+v", size)
			}
			msg := app.prepareImage()().(imageLoadedMsg)
			if msg.err != nil || msg.width != tc.width || msg.height != 2 || !strings.Contains(msg.sequence, "f=100") {
				t.Fatalf("loaded wrong snapshot: %+v", msg)
			}
			_, payload, ok := strings.Cut(msg.sequence, ";")
			if !ok {
				t.Fatal("image payload missing")
			}
			data, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(payload, "\x1b\\"))
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil || img.Bounds().Dx() != tc.width {
				t.Fatalf("transmitted image: %v", err)
			}
			if app.prepareImage() != nil {
				t.Fatal("reloaded cached image")
			}
		})
	}
	for _, source := range []gitpkg.ReviewSource{{Scope: "all"}, {Scope: "staged"}, {Scope: "range", Head: "HEAD"}} {
		if _, err := source.PreviewContent("画像.png", false, 1); err == nil {
			t.Fatalf("%s accepted image beyond read limit", source.Scope)
		}
	}
	for _, tc := range []struct {
		source        gitpkg.ReviewSource
		before, after int
	}{
		{gitpkg.ReviewSource{Scope: "all"}, 4, 6},
		{gitpkg.ReviewSource{Scope: "staged"}, 4, 5},
		{gitpkg.ReviewSource{Scope: "unstaged"}, 5, 6},
		{gitpkg.ReviewSource{Scope: "range", Base: "HEAD~1", Head: "HEAD"}, 3, 4},
	} {
		app := AppModel{images: imageDisplay{enabled: true}, source: &tc.source,
			tabs: []FileTab{{path: "画像.png", status: "modified", isBinary: true, state: &fileReview{}}}}
		batch := app.prepareImage()().(tea.BatchMsg)
		if len(batch) != 2 {
			t.Fatal("comparison did not load both sides")
		}
		for _, cmd := range batch {
			msg := cmd().(imageLoadedMsg)
			want := tc.after
			if msg.before {
				want = tc.before
			}
			if msg.err != nil || msg.width != want {
				t.Fatalf("%s comparison: %+v", tc.source.Scope, msg)
			}
		}
	}
	if err := os.WriteFile("renamed.png", previewPNG(t, 7, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	app := AppModel{images: imageDisplay{enabled: true},
		tabs: []FileTab{{path: "renamed.png", oldPath: "画像.png", status: "renamed", isBinary: true, state: &fileReview{}}}}
	before := app.loadImage(true)().(imageLoadedMsg)
	after := app.loadImage(false)().(imageLoadedMsg)
	if before.err != nil || before.width != 4 || after.err != nil || after.width != 7 {
		t.Fatal("renamed comparison did not read the old path")
	}

	// The lightbox must resolve the same revisions even after the old
	// worktree file disappears.
	if err := os.Remove("画像.png"); err != nil {
		t.Fatal(err)
	}
	source := &gitpkg.ReviewSource{Scope: "all", Base: "HEAD"}
	app = NewCodeReviewApp([]gitpkg.FileChange{{
		Path: "renamed.png", OldPath: "画像.png", Status: gitpkg.StatusRenamed, Binary: true,
	}}, "HEAD", AppConfig{Source: source})
	app, _ = updateApp(app, app.loadDocuments()())
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if app.modal != lightboxModal || app.lightbox.target.path != "画像.png" || !app.lightbox.target.before {
		t.Fatalf("renamed Before target: %+v", app.lightbox.target)
	}
	loaded := app.loadLightboxImage(app.lightbox.target)().(lightboxLoadedMsg)
	if loaded.err != nil || loaded.width != 4 || loaded.height != 2 {
		t.Fatalf("Before did not read the original Git image: %+v", loaded)
	}
	app, cmd := updateApp(app, loaded)
	if app.lightbox.image.id == 0 || len(rawMessages(cmd)) < 2 {
		t.Fatal("Before was not transmitted and placed")
	}
	app = pressKey(app, tea.KeyRight)
	loaded = app.loadLightboxImage(app.lightbox.target)().(lightboxLoadedMsg)
	if app.lightbox.target.path != "renamed.png" || app.lightbox.target.before || loaded.err != nil || loaded.width != 7 {
		t.Fatalf("After did not read the new image: target=%+v image=%+v", app.lightbox.target, loaded)
	}
}

func TestImageDimensionsWithoutPreview(t *testing.T) {
	t.Chdir(t.TempDir())
	data := previewPNG(t, 128, 128)
	if err := os.WriteFile("image.png", data, 0o600); err != nil {
		t.Fatal(err)
	}
	size := fmt.Sprintf("%dB", len(data))
	for _, hidden := range []bool{false, true} {
		t.Run(fmt.Sprintf("hidden=%t", hidden), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "text\n")
			app.tab().path, app.tab().isBinary = "image.png", true
			app.images = imageDisplay{hidden: hidden, attempts: maxImageProbeAttempts}
			cmd := app.prepareImage()
			if cmd == nil {
				t.Fatal("missing dimension read without terminal support")
			}
			msg := cmd().(imageInfoMsg)
			model, _ := app.Update(msg)
			app = model.(AppModel)
			if got := ansi.Strip(app.contentViewport.GetContent()); strings.TrimSpace(got) != "Image (PNG 128x128 "+size+")" {
				t.Fatalf("incorrect standalone image caption: %s", got)
			}
			if app.tab().preview.after.attempted || app.tab().preview.after.image != nil {
				t.Fatal("metadata read loaded an inline preview")
			}
			if app.prepareImage() != nil {
				t.Fatal("dimensions were not cached")
			}
			app.tab().status = "modified"
			app.tab().preview.before.info = imageinfo.Info{Width: 160, Height: 100, Format: "PNG", Bytes: 200000}
			app.rebuildContent()
			view := ansi.Strip(app.contentViewport.GetContent())
			if !strings.Contains(view, "Before (PNG 160x100 200KB)") || !strings.Contains(view, "After (PNG 128x128 "+size+")") ||
				!strings.Contains(view, "+"+size+" -200KB") {
				t.Fatalf("missing comparison metadata or byte changes: %s", view)
			}
		})
	}
}

func TestLargeImageMetadataWithoutInlinePreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.png")
	if err := os.WriteFile(path, previewPNG(t, 128, 128), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 6000000); err != nil {
		t.Fatal(err)
	}
	app := NewApp(path, AppConfig{ReadOnly: true})
	msg := app.loadImage(false)().(imageLoadedMsg)
	if msg.err == nil || msg.info.Format != "PNG" || msg.info.Width != 128 || msg.info.Height != 128 || msg.info.Bytes != 6000000 {
		t.Fatalf("expected metadata only for a large image: %+v", msg)
	}
}

func TestPreviewComparisonLayout(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "text\n")
	app.images.enabled = true
	app.tab().path, app.tab().status, app.tab().isBinary = "file.png", "modified", true
	app.tab().preview = imagePreview{
		before: previewSide{image: &inlineImage{id: 0x123456, width: 12, height: 12}, info: imageinfo.Info{Format: "JPEG", Width: 12, Height: 12, Bytes: 760}},
		after:  previewSide{image: &inlineImage{id: 0x654321, width: 12, height: 12}, info: imageinfo.Info{Format: "PNG", Width: 12, Height: 12, Bytes: 9800}},
	}
	caption := app.tab().imageCaption("After", false)
	plain := ansi.Strip(caption)
	_, cells := renderedCells(caption)
	for _, separator := range []string{"x", "KB"} {
		i := strings.Index(plain, separator)
		want := measurementAccentStyle.GetForeground()
		if separator == "KB" {
			want = unitColors["KB"]
		}
		if i <= 0 || !sameColor(cells[i].Fg, want) || cells[i-1].Fg != nil {
			t.Fatalf("caption does not distinguish the number from %q: %q", separator, caption)
		}
	}
	for _, width := range []int{100, 40, 100} {
		app.contentViewport.SetWidth(width)
		app.contentViewport.SetHeight(30)
		app.prepareImage()
		for _, old := range []bool{true, false} {
			app.tab().preview.side(old).image.ready = true
		}
		preview := app.renderImagePreview()
		if lipgloss.Width(preview) > width {
			t.Fatal("comparison exceeds pane width")
		}
		labelsTogether := false
		for _, line := range strings.Split(ansi.Strip(preview), "\n") {
			if strings.Contains(line, "Before (JPEG 12x12 760B)") && strings.Contains(line, "After (PNG 12x12 9.8KB)") {
				labelsTogether = true
			}
		}
		if labelsTogether != (width >= 64) {
			t.Fatal("comparison did not adapt to width")
		}
		app.rebuildContent()
		for _, row := range app.contentLayout.rows {
			if row.line != 0 {
				t.Fatal("preview created commentable source lines")
			}
		}
	}
	app.tab().preview.before = previewSide{failed: true, attempted: true}
	preview := app.renderImagePreview()
	if !strings.Contains(preview, "Preview unavailable") || !strings.ContainsRune(preview, kitty.Placeholder) {
		t.Fatalf("one unavailable side hid the other image: %q", preview)
	}
}

func TestPreviewFallbackAndResize(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "text\n")
	app.tab().path, app.tab().isBinary = "file.png", true
	if app.prepareImage() == nil || !app.images.checking || app.tab().preview.after.attempted {
		t.Fatal("image must request detection before loading")
	}
	app.images.enabled = true
	app.patch = &gitpkg.Patch{}
	if app.prepareImage() != nil {
		t.Fatal("read local image for supplied diff")
	}
	app.patch = nil
	app.tab().preview.after.image = &inlineImage{id: 17, width: 30, height: 20}
	app.contentViewport.SetWidth(50)
	app.contentViewport.SetHeight(20)
	if app.prepareImage() == nil {
		t.Fatal("missing initial placement")
	}
	img := app.tab().preview.after.image
	cols, rows := img.columns, img.rows
	model, _ := app.Update(imageReadyMsg{path: "file.png", id: img.id, columns: cols - 1, rows: rows})
	app = model.(AppModel)
	if app.tab().preview.after.image.ready {
		t.Fatal("stale resize completion accepted")
	}
	model, _ = app.Update(imageReadyMsg{path: "file.png", id: img.id, columns: cols, rows: rows})
	app = model.(AppModel)
	if !app.tab().preview.after.image.ready {
		t.Fatal("placement did not become visible")
	}
	app.contentViewport.SetWidth(30)
	if app.prepareImage() == nil || app.tab().preview.after.image.ready {
		t.Fatal("resize did not update placement")
	}
}
