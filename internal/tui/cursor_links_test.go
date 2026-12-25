package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/remoteimage"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/syntax"
)

func TestMarkdownLinkRefs(t *testing.T) {
	source := "日本語 [site](https://example.org/a_(b)) and https://example.org/plain.\n" +
		"[reference][id] <https://example.org/auto>\n\n" +
		"[id]: https://example.org/ref\n\n" +
		"`https://example.org/code`\n\n```\nhttps://example.org/fenced\n```\n\n" +
		"<a href=\"https://example.org/html?a=1&amp;b=2\">HTML</a>\n"
	refs := markdownLinkRefs(source)
	want := []string{"https://example.org/a_(b)", "https://example.org/plain", "https://example.org/ref", "https://example.org/auto", "https://example.org/html?a=1&b=2"}
	if len(refs) != len(want) {
		t.Fatalf("refs=%+v", refs)
	}
	for i, ref := range refs {
		if ref.destination != want[i] || ref.end <= ref.start {
			t.Fatalf("reference %d: %+v", i, ref)
		}
	}
}

func TestReferenceDistance(t *testing.T) {
	const source = "αe\u0301\n\n界 end\n"
	for _, tc := range []struct {
		name         string
		line, column int
		ref          markdownImageRef
		want         int
	}{
		{"before", 1, 0, markdownImageRef{line: 3, start: 0, end: 3}, 5},
		{"at start", 3, 0, markdownImageRef{line: 3, start: 0, end: 3}, 0},
		{"at end", 3, 1, markdownImageRef{line: 3, start: 0, end: 3}, 0},
		{"after", 3, 2, markdownImageRef{line: 3, start: 0, end: 3}, 1},
		{"combining", 1, 2, markdownImageRef{line: 1, start: 0, end: 5}, 0},
		{"trailing line", 4, 0, markdownImageRef{line: 3, start: 0, end: 3}, 5},
		{"clipped end", 4, 0, markdownImageRef{line: 3, start: 0, end: 99}, 1},
		{"empty line", 2, 0, markdownImageRef{line: 2}, 0},
		{"cursor before source", 0, 0, markdownImageRef{line: 3, end: 3}, 5},
		{"cursor past source", 9, 2, markdownImageRef{line: 3, end: 3}, 8},
		{"missing line", 1, 0, markdownImageRef{}, int(^uint(0) >> 1)},
		{"past last line", 1, 0, markdownImageRef{line: 5}, int(^uint(0) >> 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			distance := referenceDistance(source, tc.line, tc.column)
			if got := distance(tc.ref); got != tc.want {
				t.Fatalf("distance=%d, want %d", got, tc.want)
			}
		})
	}
}

func BenchmarkReferenceDistance(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			source := strings.Repeat("α [link](https://example.org) ![pic](image.png)\n", count)
			refs := append(markdownLinkRefs(source), markdownImageRefs(source)...)
			b.ReportAllocs()
			b.SetBytes(int64(len(source)))
			for b.Loop() {
				distance := referenceDistance(source, 2, 3)
				for _, ref := range refs {
					distance(ref)
				}
			}
		})
	}
}

func TestEditorReferencePriorityAndSiblings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "clip.mp4"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, marked, image, link string
		imageOnly                 bool
		siblings                  int
	}{
		{"wrapped image", "[![|one](a.png)](https://example.org)", "a.png", "", false, 1},
		{"equal images", "![a](a.png) | ![b](b.png)", "a.png", "", false, 2},
		{"second image", "![a](a.png) ![|b](b.png)", "b.png", "", false, 2},
		{"equal links", "[a](https://example.org/a) | [b](https://example.org/b)", "", "https://example.org/a", false, 0},
		{"non-image tie", "![](clip.mp4) | [b](https://example.org/b)", "", "https://example.org/b", false, 0},
		{"images only", "![a](a.png) [|b](https://example.org)", "a.png", "", true, 1},
		{"no references", "plain |text", "", "", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opened := stubOpener(t, false)
			app := setupAppWithDoc(t, "source\n")
			app.session.Meta.CWD = dir
			app.images.enabled = true
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
			app.openLineComment()
			before, after, _ := strings.Cut(tc.marked, "|")
			app.modalTextarea.SetValue(before + after)
			app.modalTextarea.MoveToBegin()
			app.modalTextarea.SetCursorColumn(utf8.RuneCountInString(before))
			var cmd tea.Cmd
			if tc.imageOnly {
				cmd = app.openImageAtCursor()
			} else {
				cmd = app.openReferenceAtCursor()
			}
			switch {
			case tc.image != "":
				if app.modal != lightboxModal || filepath.Base(app.lightbox.target.path) != tc.image || len(app.lightbox.siblings) != tc.siblings || len(*opened) != 0 {
					t.Fatalf("image selection: modal=%v target=%+v siblings=%v opened=%v", app.modal, app.lightbox.target, app.lightbox.siblings, *opened)
				}
			case tc.link != "":
				if got := openStatus(cmd); got != "Opened "+tc.link {
					t.Fatalf("link selection: %s", got)
				}
			default:
				if cmd != nil || app.modal != commentModal {
					t.Fatal("no reference must leave the editor open")
				}
			}
		})
	}
}

func TestLocalImageLinkOpensLightbox(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gallery 1.png")
	if err := os.WriteFile(path, previewPNG(t, 16, 8), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []bool{false, true} {
		app := setupPrivateAppWithDoc(t, "[Gallery](<gallery 1.png>)")
		app.tab().cursorLine = 1
		app.tab().attachment = &review.AttachedDocument{Source: filepath.Join(dir, "guide.md")}
		app.images.enabled = true
		var cmd tea.Cmd
		if key {
			cmd = app.openReferenceAtCursor()
		} else {
			cmd, _ = app.activateReference("gallery%201.png")
		}
		if app.modal != lightboxModal || cmd == nil || app.lightbox.target.path != path {
			t.Fatalf("keyboard=%v: expected a lightbox for %s, got %+v", key, path, app.lightbox)
		}
		if msg := cmd().(lightboxLoadedMsg); msg.err != nil || msg.width != 16 {
			t.Fatalf("loading linked image: %+v", msg)
		}
	}
}

func TestFirstImageLinkChecksTerminal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gallery.png")
	if err := os.WriteFile(path, previewPNG(t, 16, 8), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, supported := range []bool{false, true} {
		t.Run(strconv.FormatBool(supported), func(t *testing.T) {
			app := setupAppWithDoc(t, "Gallery")
			app.images = newImageDisplay()
			opened := stubOpener(t, false)
			cmd, ok := app.activateReference(path)
			if !ok || cmd == nil || !app.images.checking || app.pendingImageLink == nil {
				t.Fatalf("%s did not start a capability check", path)
			}
			id := app.images.probeID
			app, _ = updateApp(app, imageProbeMsg{id})
			if supported {
				app, _ = updateApp(app, uv.KittyGraphicsEvent{Options: kitty.Options{ID: id}, Payload: []byte("OK")})
				app, _ = updateApp(app, tea.CursorPositionMsg{X: 0, Y: imageProbeRow - 1})
				if app.modal != lightboxModal || app.lightbox.target.path != path {
					t.Fatal("local link did not open after the capability check")
				}
			} else {
				app, _ = updateApp(app, imageProbeSkippedMsg{id: id})
				if app.locationError == "" || len(*opened) != 0 {
					t.Fatal("unavailable local image did not report its error")
				}
			}
			if app.pendingImageLink != nil {
				t.Fatal("completed capability check retained its link")
			}
		})
	}
}

func TestRemoteEmbedProbe(t *testing.T) {
	const url = "https://images.example.org/asset"
	opened := stubOpener(t, false)
	app := setupAppWithDoc(t, "![gallery]("+url+")\n")
	app.images.enabled = true
	app.remoteImages = remoteimage.New([]string{"images.example.org"}, 0)
	app.tab().markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // Exercise the failed HEAD path without contacting a server.
	app.reload.context = ctx
	app = pressKey(app, 'j')
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'o'})
	probe, ok := cmd().(remoteLinkProbeMsg)
	if !ok || probe.image || probe.url != url || probe.request != app.linkRequest {
		t.Fatalf("unexpected probe: %+v", probe)
	}
	_, cmd = updateApp(app, probe)
	if status := openStatus(cmd); status != "Opened "+url || len(*opened) != 1 {
		t.Fatalf("failed probe fallback: %q %v", status, *opened)
	}
	probe.image = true
	app, cmd = updateApp(app, probe)
	if cmd == nil || app.modal != lightboxModal || app.lightbox.target.url != url {
		t.Fatalf("previewable link: modal=%v target=%+v", app.modal, app.lightbox.target)
	}
	_, cmd = updateApp(app, probe)
	if cmd != nil {
		t.Fatal("late probe changed the active dialog")
	}
}

func TestWebLinkAndEmbedOutsideProject(t *testing.T) {
	const web = "https://example.org/changes/1"
	const embed = "https://example.org/screenshots/current"
	opened := stubOpener(t, false)
	app := setupAppWithDoc(t, "- [Change #1]("+web+")\n\n![Screenshot]("+embed+")\n")
	app.remoteImages = remoteimage.New([]string{"example.org"}, 0)
	// Keep an image hit target that was rendered before the boundary changed.
	app.tab().markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
	target := app.tab().markdownImages[0].target()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app.setProjectAccess(root, config.Trusted)
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	cells, _ := linkCells(app.View().Content, web)
	if len(cells) == 0 {
		t.Fatal("expected OSC 8 link to the web URL")
	}
	point := cells[0]
	app = pressMouse(app, point.X, point.Y)
	app, cmd := updateApp(app, tea.MouseReleaseMsg{X: point.X, Y: point.Y, Button: tea.MouseLeft})
	if got := openStatus(cmd); got != "Opened "+web {
		t.Fatalf("ordinary link: %q, location error %q", got, app.locationError)
	}
	cmd, _ = app.activateReference(target.uri())
	if got := openStatus(cmd); got != "Opened "+embed {
		t.Fatalf("remote embed: %q, location error %q", got, app.locationError)
	}
	app.setProjectAccess(root, config.Untrusted)
	app.tab().cursorLine = 1
	if got := openStatus(app.openReferenceAtCursor()); got != "Opened "+web {
		t.Fatalf("keyboard in restricted project: %q", got)
	}
	want := []string{externalOpener() + " " + web, externalOpener() + " " + embed, externalOpener() + " " + web}
	if !slices.Equal(*opened, want) || app.modal != noModal || app.pendingImageLink != nil {
		t.Fatalf("open calls = %v, modal = %v, pending = %v", *opened, app.modal, app.pendingImageLink)
	}
}

func TestEditorOpenNearestImageOrLink(t *testing.T) {
	opened := stubOpener(t, false)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if err := os.WriteFile("a.png", previewPNG(t, 160, 80), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("notes.txt", []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := setupAppWithDoc(t, "source\n")
	app.session.Meta.CWD = dir
	app.images.enabled = true
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 40})
	app.openLineComment()
	value := "日本語 é ![pic](a.png)    [site](https://example.org/page)\n[notes](notes.txt)"
	app.modalTextarea.SetValue(value)
	app.modalTextarea.MoveToBegin()
	column := utf8.RuneCountInString("日本語 é ![pic]")
	app.modalTextarea.SetCursorColumn(column)
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if app.modal != lightboxModal || cmd == nil || len(*opened) != 0 {
		t.Fatalf("unloaded image should open the lightbox: modal=%v opened=%v", app.modal, *opened)
	}
	loaded := app.loadLightboxImage(app.lightbox.target)().(lightboxLoadedMsg)
	if loaded.err != nil {
		t.Fatal(loaded.err)
	}
	app, cmd = updateApp(app, loaded)
	if app.lightbox.image.id == 0 || len(rawMessages(cmd)) < 2 {
		t.Fatal("image must be transmitted before placement")
	}
	app, _ = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.modal != commentModal || !app.modalTextarea.Focused() || app.modalTextarea.Value() != value || app.modalTextarea.Column() != column {
		t.Fatal("lightbox did not preserve the draft and cursor")
	}
	app.modalTextarea.SetCursorColumn(utf8.RuneCountInString(strings.Split(value, "\n")[0]))
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if status := openStatus(cmd); status != "Opened https://example.org/page" || app.modal != commentModal {
		t.Fatalf("nearest URL: %q modal=%v", status, app.modal)
	}
	app.modalTextarea.MoveToEnd()
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	if cmd != nil || app.modal != openExternalModal || len(*opened) != 1 {
		t.Fatal("local file link in a comment must ask before opening")
	}
	app, cmd = pressKeyCmd(app, 'y')
	if status := openStatus(cmd); status != "Opened notes.txt" || !strings.HasSuffix((*opened)[1], " "+filepath.Join(dir, "notes.txt")) {
		t.Fatalf("local link: %q opened=%v", status, *opened)
	}
	before := app.modalTextarea.Value()
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'o', Text: "o"})
	if app.modalTextarea.Value() != before+"o" {
		t.Fatal("plain o must remain text input")
	}
}

func TestOpenLinksRespectsRemoteAndSchemes(t *testing.T) {
	opened := stubOpener(t, true)
	app := setupAppWithDoc(t, "[site](https://example.org)\n")
	app = pressKey(app, 'j')
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt})
	app, cmd = updateApp(app, cmd())
	if !strings.HasPrefix(app.locationError, "Not opened:") || len(*opened) != 0 || !slices.Contains(rawMessages(cmd), "\a") {
		t.Fatalf("remote open: %q %v", app.locationError, *opened)
	}
	for _, destination := range []string{"javascript:alert(1)", "file:///etc/passwd", "//example.org/a", "#anchor"} {
		if arg, ok := app.linkArgument(destination, false); ok {
			t.Fatalf("accepted %q as %q", destination, arg)
		}
	}
}

func TestBrokenMarkdownLinkFeedback(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, destination, reason string
		readOnly                  bool
	}{
		{name: "missing file", destination: "missing.md", reason: "File does not exist on disk."},
		{name: "unsupported scheme", destination: "custom:page", reason: "unsupported or invalid destination"},
		{name: "missing anchor in view", destination: "#missing", reason: "Anchor not found: missing", readOnly: true},
		{name: "missing anchor in review", destination: "#missing", reason: "Anchor not found: missing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := "[Link](" + tt.destination + ")\n"
			var app AppModel
			if tt.readOnly {
				app = newViewNavigationApp(t, body)
			} else {
				app = setupPrivateAppWithDoc(t, body)
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			}
			app.tab().cursorLine = 1
			app.rebuildContent()
			cells, _ := linkCells(app.contentViewport.GetContent(), tt.destination)
			if len(cells) == 0 {
				t.Fatal("link has no clickable cells")
			}
			left, top, _, _ := app.contentBounds()
			for _, mouse := range []bool{false, true} {
				var model AppModel
				var cmd tea.Cmd
				if mouse {
					point := tea.Mouse{X: left + cells[0].X, Y: top + cells[0].Y, Button: tea.MouseLeft}
					pressed, pressCmd := updateApp(app, tea.MouseClickMsg(point))
					model, cmd = updateApp(pressed, tea.MouseReleaseMsg(point))
					cmd = tea.Batch(pressCmd, cmd)
				} else {
					model, cmd = pressKeyCmd(app, 'o')
				}
				if !strings.Contains(footerEchoText(model), tt.reason) || !slices.Contains(rawMessages(cmd), "\a") {
					t.Fatalf("mouse=%v: location error = %q, want %q and BEL", mouse, model.locationError, tt.reason)
				}
			}
		})
	}
}

func TestOpenNonImageMarkdownTarget(t *testing.T) {
	for _, markup := range []string{"[Video](./clip%20one.mp4)\n", "![](./clip%20one.mp4)\n"} {
		t.Run(markup, func(t *testing.T) {
			opened := stubOpener(t, false)
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "clip one.mp4")
			if err := os.WriteFile(path, []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), 0o600); err != nil {
				t.Fatal(err)
			}
			app, _ := formTestAppWithContent(t, markup)
			app.tab().attachment.Source = filepath.Join(dir, "media.md")
			app.width, app.height = 100, 35
			app.recalculateLayout()
			app.rebuildContent()
			check := func(cmd tea.Cmd, count int) {
				t.Helper()
				if status := openStatus(cmd); status != "Opened ./clip%20one.mp4" || len(*opened) != count || !strings.HasSuffix((*opened)[count-1], " "+path) {
					t.Fatalf("video link should open externally: status=%q opened=%v", status, *opened)
				}
			}
			confirm := func(cmd tea.Cmd, count int) {
				t.Helper()
				if app.modal != openExternalModal || len(*opened) != count-1 || openStatus(cmd) != "" {
					t.Fatal("file link must ask before opening")
				}
				app, cmd = pressKeyCmd(app, 'y')
				check(cmd, count)
			}
			confirm(app.openReferenceAtCursor(), 1)
			cells, _ := linkCells(app.contentViewport.GetContent(), "./clip%20one.mp4")
			if len(cells) == 0 {
				t.Fatal("video target has no clickable cells")
			}
			left, top, _, _ := app.contentBounds()
			point := cells[len(cells)-1]
			app = pressMouse(app, left+point.X, top+point.Y)
			app, cmd := updateApp(app, tea.MouseReleaseMsg{X: left + point.X, Y: top + point.Y, Button: tea.MouseLeft})
			confirm(cmd, 2)
			app.session.Meta.CWD = dir
			app.openLineComment()
			app.modalTextarea.SetValue(markup)
			app.modalTextarea.MoveToEnd()
			confirm(app.openReferenceAtCursor(), 3)
			remoteSession = func() bool { return true }
			cmd, _ = app.followLink("./clip%20one.mp4")
			if status := openStatus(cmd); !strings.HasPrefix(status, "Not opened:") || len(*opened) != 3 {
				t.Fatalf("remote media link: %q opened=%v", status, *opened)
			}
		})
	}
}

func TestUnreviewedLinkUsesSyntaxAndContent(t *testing.T) {
	rules, err := syntax.Compile(syntax.Config{Files: []syntax.FileType{
		{Pattern: "*.demo", Language: "go"},
		{Pattern: "plain.go", Language: "text"},
		{Pattern: "plain.md", Language: "text"},
	}}, "")
	if err != nil {
		t.Fatal(err)
	}
	opened := stubOpener(t, false)
	t.Setenv("EDITOR", "vi")
	app := setupAppWithDoc(t, "Source\n")
	app.syntax = rules
	dir := filepath.Dir(app.tab().path)
	// Links within the project open here; those outside it ask for a viewer.
	app.session.Meta.Workdir = dir
	for _, tc := range []struct {
		name, content string
		editor        bool
	}{
		{"source.go", "package example\n", true},
		{"Gemfile", "source 'https://example.org'\n", true},
		{"tool", "#!/usr/bin/env python3\n", true},
		{"custom.demo", "package example\n", true},
		{"guide.md", "# Guide\n", true},
		{"guide.markdown", "# Guide\n", true},
		{"plain.md", "# Guide\n", true},
		{"plain.go", "package example\n", true},
		{"unknown", "Example notes.\n", true},
		{"unicode", "αβγ\n", true},
		{"empty", "", true},
		{"binary", "\x00\x01\x02", false},
		{"binary.txt", "\x00\x01\x02", false},
		{"report.pdf", "%PDF-1.7\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*opened = nil
			path := filepath.Join(dir, tc.name)
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd, ok := app.followLink(path)
			if !ok {
				t.Fatal("local link did not produce an action")
			}
			if tc.editor {
				if cmd == nil {
					t.Fatal("source link did not produce an editor action")
				}
				ready, ok := cmd().(sourceEditorReadyMsg)
				if !ok || ready.err != nil || ready.cmd.Args[len(ready.cmd.Args)-1] != path || len(*opened) != 0 {
					t.Fatalf("source link did not open in the editor: %+v opened=%v", ready, *opened)
				}
			} else {
				if cmd != nil || app.modal != openExternalModal || len(*opened) != 0 {
					t.Fatal("non-source link must ask before opening")
				}
				app, cmd = pressKeyCmd(app, 'y')
				if status := openStatus(cmd); status != "Opened "+path || len(*opened) != 1 {
					t.Fatalf("non-source link did not open externally: %q opened=%v", status, *opened)
				}
			}
		})
	}
}

func TestFollowLocalMarkdownLinks(t *testing.T) {
	for _, tc := range []struct {
		name       string
		tab        bool
		disk       bool
		attachment bool
		outside    bool
		media      bool
	}{
		{name: "review snapshot", tab: true},
		{name: "existing file", tab: true, disk: true},
		{name: "attachment source", tab: true, attachment: true},
		{name: "retained tab", tab: true, outside: true},
		{name: "media snapshot", tab: true, media: true},
		{name: "editor fallback", disk: true},
		{name: "missing file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opened := stubOpener(t, false)
			t.Setenv("EDITOR", "vi")
			name, destination := "guide file.md", "guide%20file.md"
			if tc.media {
				name, destination = "clip.mp4", "clip.mp4"
			}
			app := setupAppWithDoc(t, "[Guide](../"+destination+")\n")
			dir := filepath.Dir(app.tab().path)
			app.session.Meta.CWD = dir
			// Resolve relative to the reviewed file, not the process directory.
			app.tab().path = "docs/start.md"
			path := filepath.Join(dir, name)
			if tc.disk {
				if err := os.WriteFile(path, []byte("# Guide\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.tab {
				target := FileTab{path: name, doc: document.FromContent(path, []byte("# Guide\n")), state: &fileReview{}, outsideChanges: tc.outside}
				if tc.media {
					target.isBinary, target.doc = true, nil
				}
				if tc.attachment {
					attachment := review.AttachedDocument{Source: path}
					target.path, target.attachment = "saved.md", &attachment
				}
				app.tabs = append(app.tabs, target)
			}
			app.width, app.height = 100, 30
			app.recalculateLayout()
			app.rebuildContent()
			app.tab().cursorLine = 1
			model, cmd := app.updateMessage(tea.KeyPressMsg{Code: 'o'})
			app = *model.(*AppModel)
			if len(*opened) != 0 {
				t.Fatal("local link must not invoke the system opener")
			}
			switch {
			case tc.tab:
				if cmd != nil || app.activeTab != 1 || app.modal != noModal || app.focused != contentPane {
					t.Fatalf("navigation: tab=%d modal=%v", app.activeTab, app.modal)
				}
			case tc.disk:
				if cmd == nil || app.modal != noModal || app.activeTab != 0 {
					t.Fatalf("editor fallback: modal=%v tab=%d", app.modal, app.activeTab)
				}
				if ready := cmd().(sourceEditorReadyMsg); ready.err != nil || ready.cmd.Args[len(ready.cmd.Args)-1] != path {
					t.Fatalf("editor command: %+v", ready)
				}
			default:
				if app.activeTab != 0 || app.modal != noModal || app.locationError == "" {
					t.Fatal("missing file must report an error without changing tabs")
				}
			}
		})
	}
}

func TestReviewAttachmentHTMLAnchorLinks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		link string
		tab  int
		line int
	}{
		{"#element-id", 0, 3},
		{"guide.md#legacy-anchor", 2, 2},
	} {
		t.Run(tc.link, func(t *testing.T) {
			content := "[Jump](" + tc.link + ")\n\n<div id=element-id>Target</div>\n"
			app, _ := formTestAppWithContent(t, content)
			attachment := review.AttachedDocument{Source: "/missing/guide.md"}
			app.tabs = append(app.tabs, FileTab{
				path: "saved.md", attachment: &attachment,
				doc:   document.FromContent("saved.md", []byte("# Guide\n<a name=legacy-anchor></a>\n")),
				state: &fileReview{},
			})
			cells, _ := linkCells(app.contentViewport.GetContent(), tc.link)
			if len(cells) == 0 || app.tab().attachment == nil {
				t.Fatal("attachment link is missing")
			}
			left, top, _, _ := app.contentBounds()
			for _, mouse := range []bool{false, true} {
				result := app
				if mouse {
					result = clickMouse(result, left+cells[0].X, top+cells[0].Y)
				} else {
					result = pressKey(result, 'o')
				}
				if result.activeTab != tc.tab || result.tab().cursorLine != tc.line {
					t.Fatalf("mouse=%t: tab=%d line=%d", mouse, result.activeTab, result.tab().cursorLine)
				}
				result.stepViewHistory(false)
				if result.tab().attachment == nil || result.activeTab != 0 || result.tab().cursorLine != 1 {
					t.Fatal("Back did not restore the link position")
				}
			}
		})
	}
}

func TestLocalMarkdownLinkClick(t *testing.T) {
	app := setupParallelAppWithDoc(t, "[Guide](guide.md)\n")
	path := filepath.Join(filepath.Dir(app.tab().path), "guide.md")
	app.tabs = append(app.tabs, FileTab{path: path,
		doc: document.FromContent(path, []byte("# Guide\n")), state: &fileReview{}})
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	cells, _ := linkCells(app.contentViewport.GetContent(), "guide.md")
	if len(cells) == 0 {
		t.Fatal("link has no clickable cells")
	}
	left, top, _, _ := app.contentBounds()
	point := cells[len(cells)-1]
	app = pressMouse(app, left+point.X, top+point.Y)
	if app.activeTab != 0 {
		t.Fatal("press must allow dragging to select the label")
	}
	app, _ = updateApp(app, tea.MouseReleaseMsg{X: left + point.X, Y: top + point.Y, Button: tea.MouseLeft})
	if app.activeTab != 1 || app.modal != noModal {
		t.Fatal("click did not follow the local link")
	}
}

func TestExternalLinkMarkClickAndSelection(t *testing.T) {
	opened := stubOpener(t, false)
	const uri = "https://example.org"
	app := setupAppWithDoc(t, "[Site]("+uri+") after\n")
	app.icons, app.tab().symbols = icons.Nerd, icons.Nerd
	app.tab().markdown = nil
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	cells, _ := linkCells(app.contentViewport.GetContent(), uri)
	if len(cells) != len("Site ")+2 {
		t.Fatalf("link cells=%d, want label, space, marker, and padding", len(cells))
	}
	left, top, _, _ := app.contentBounds()
	mark := cells[len(cells)-2]
	x, y := left+mark.X, top+mark.Y
	app = pressMouse(app, x, y)
	app, cmd := updateApp(app, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if status := openStatus(cmd); status != "Opened "+uri || len(*opened) != 1 {
		t.Fatalf("marker click=%q, opened=%v", status, *opened)
	}
	app = pressMouse(app, x, y)
	app = releaseMouse(app, x+1, y)
	if got := app.selectedText(); got != "" || len(*opened) != 1 {
		t.Fatalf("marker selection copied %q or opened the link", got)
	}
}

func TestLinkMenuGuideAndCopy(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "[First](https://example.com/first) and [Second](https://example.com/second)\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().cursorLine = 1
	open := func() {
		t.Helper()
		if app = pressKey(app, 'o'); app.modal != referenceMenuModal || len(app.linkChoices.rows) != 2 {
			t.Fatalf("link choices = %+v", app.linkChoices.rows)
		}
	}
	open()
	content, _, _ := app.referenceMenuContent(60, 10)
	rows := strings.Split(content, "\n")
	// Link text reads as ordinary text; the destination has the link color.
	underlined := func(row string) bool {
		_, styles := renderedCells(row)
		return slices.ContainsFunc(styles, func(style uv.Style) bool { return style.Underline != uv.UnderlineNone })
	}
	for _, row := range rows {
		switch plain := ansi.Strip(row); {
		case strings.HasPrefix(plain, "First"):
			if _, styles := renderedCells(row); underlined(row) || styles[0].Fg != nil {
				t.Errorf("link text keeps link styling: %q", row)
			}
		case strings.Contains(plain, "https://example.com/first"):
			_, styles := renderedCells(row)
			cell := styles[strings.Index(plain, "https")]
			if !sameColor(cell.Fg, mdLinkStyle.GetForeground()) || cell.Attrs&uv.AttrReverse == 0 {
				t.Errorf("selected destination style = %+v", cell)
			}
		}
	}
	// Keys in the guide act on a click.
	click := func(code rune, mod tea.KeyMod) tea.Cmd {
		t.Helper()
		for _, region := range app.modalMouseRegions() {
			if key := region.action.key; key != nil && key.Code == code && key.Mod == mod {
				var cmd tea.Cmd
				app, cmd = clickMouseCmd(app, region.rect.left, region.rect.top)
				return cmd
			}
		}
		t.Fatalf("no guide key %q", code)
		return nil
	}
	click(tea.KeyDown, 0)
	if app.linkChoices.selected != 1 {
		t.Fatalf("selected = %d after clicking ↓", app.linkChoices.selected)
	}
	// Copying keeps the menu open and reports on the dialog's last row
	// instead of the footer, until the next action.
	cmd := click('w', tea.ModAlt)
	assertCopiedText(t, app, cmd, "https://example.com/second")
	const echo = "Copied reference: https://example.com/second"
	dialogRows := func() []string {
		var rows []string
		for _, row := range strings.Split(ansi.Strip(renderDialog(app)), "\n") {
			if strings.Contains(row, "│") {
				rows = append(rows, row)
			}
		}
		return rows
	}
	rows = dialogRows()
	if got, _, _, _ := app.footerEcho(); app.modal != referenceMenuModal || got == echo ||
		!strings.Contains(rows[len(rows)-1], "│ "+echo) {
		t.Fatalf("after copying: modal %v, footer %q, last row %q", app.modal, got, rows[len(rows)-1])
	}
	app = pressKey(app, tea.KeyUp)
	if rows = dialogRows(); app.linkChoices.selected != 0 || strings.Contains(rows[len(rows)-1], "Copied") {
		t.Fatalf("after ↑: selected %d, last row %q", app.linkChoices.selected, rows[len(rows)-1])
	}
	if click(tea.KeyEscape, 0); app.modal != noModal {
		t.Fatalf("modal = %v after clicking ESC", app.modal)
	}

	for _, tc := range []struct {
		row  referenceChoice
		want string
	}{
		{referenceChoice{uri: "@main.go#L3", destination: "main.go L3"}, "@main.go#L3"},
		{referenceChoice{uri: wikiLink{path: "Note", fragment: "Top"}.uri(), destination: "Note#Top"}, "[[Note#Top]]"},
		{referenceChoice{uri: commentNavigationURI("comment", "c_123abc")}, "c_123abc"},
		{referenceChoice{uri: footnoteLinkPrefix + "x", destination: "Footnote L4"}, "Footnote L4"},
		{referenceChoice{destination: "Copy code", copyCode: "x := 1\n"}, "x := 1\n"},
	} {
		if got := referenceChoiceText(tc.row); got != tc.want {
			t.Errorf("referenceChoiceText(%+v) = %q, want %q", tc.row, got, tc.want)
		}
	}
}
