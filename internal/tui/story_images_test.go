package tui

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/remoteimage"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestStorySidebarImagePreviews(t *testing.T) {
	for _, name := range []string{"untracked scratch image", "external Story", "external Story crossing into review", "saved attachment", "escaping symlink"} {
		t.Run(name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(newGitRepo(t))
			if err != nil {
				t.Fatal(err)
			}
			write := func(path string, data []byte) {
				t.Helper()
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			source := filepath.Join(root, "sample.md")
			write(source, []byte("# Sample\n"))
			runGitIn(t, root, "add", "sample.md")
			scratch := filepath.Join(root, ".critty", "tmp", "story")
			if err := os.MkdirAll(scratch, 0700); err != nil {
				t.Fatal(err)
			}
			story := filepath.Join(scratch, "story.md")
			image := filepath.Join(scratch, "shot.png")
			outside := filepath.Join(t.TempDir(), "external.png")
			paths := []string{story}
			destination := "shot.png"
			switch name {
			case "external Story", "external Story crossing into review":
				story = filepath.Join(filepath.Dir(outside), "story.md")
				paths[0] = story
				if name == "external Story" {
					write(filepath.Join(filepath.Dir(story), destination), previewPNG(t, 160, 80))
				} else {
					write(image, previewPNG(t, 160, 80))
					destination = (&url.URL{Path: image}).String()
				}
			case "saved attachment":
				write(outside, previewPNG(t, 160, 80))
				paths = append(paths, outside)
				destination = (&url.URL{Path: outside}).String()
			case "escaping symlink":
				write(outside, previewPNG(t, 160, 80))
				if err := os.Symlink(outside, image); err != nil {
					t.Fatal(err)
				}
			default:
				write(image, previewPNG(t, 160, 80))
			}
			write(story, fmt.Appendf(nil, "# Walkthrough\n\n![Screenshot](%s)\n", destination))
			docs, err := review.ReadAttachedDocuments(paths)
			if err != nil {
				t.Fatal(err)
			}
			docs[0].Story = true
			session := setupSession(t, source)
			if err := session.ReplaceDocuments(docs); err != nil {
				t.Fatal(err)
			}
			if name == "saved attachment" {
				if err := os.Remove(outside); err != nil {
					t.Fatal(err)
				}
				saved, err := session.LoadDocuments()
				if err != nil {
					t.Fatal(err)
				}
				docs = saved.Documents
			}
			app := NewApp(source, AppConfig{Session: session, Documents: docs, MathRaTeX: "off"})
			app.setProjectAccess(root, config.Trusted)
			t.Cleanup(app.access.cancel)
			app.images.enabled = true
			app.width, app.height = 120, 40
			app.recalculateLayout()
			app.layoutStory()

			deliver := func(msg tea.Msg) {
				t.Helper()
				model, _ := app.updateMessage(msg)
				app = model.(AppModel)
			}
			discovery := browserTestMessage[markdownImagesMsg](t, app.prepareStoryImages())
			deliver(discovery)
			if len(app.story.tab.markdownImages) != 1 {
				t.Fatalf("Story references = %+v", app.story.tab.markdownImages)
			}
			loaded := browserTestMessage[imageLoadedMsg](t, app.prepareStoryImages())
			if name == "escaping symlink" || name == "external Story crossing into review" {
				if loaded.err == nil || loaded.err.Error() != previewBoundaryMessage {
					t.Fatalf("outside image: %v", loaded.err)
				}
				return
			}
			if loaded.err != nil || loaded.width != 160 {
				t.Fatalf("load: width = %d, error = %v", loaded.width, loaded.err)
			}
			deliver(loaded)
			deliver(imageTransmittedMsg{loaded})
			if cmd := app.prepareStoryImages(); cmd == nil {
				t.Fatal("Story did not request a placement")
			}
			deliver(markdownPlacementMsg{id: loaded.id})
			target := app.story.tab.markdownImages[0].target()
			_, cells := linkCells(app.story.viewport.View(), target.uri())
			if len(cells) == 0 {
				t.Fatal("Story viewport lacks clickable image cells")
			}
			app.focused = commentPane
			app.story.setCursor(app.story.layout.lineRanges[target.line].start)
			cmd, handled := app.handleStoryKey(tea.KeyPressMsg{Code: 'o'})
			if !handled || app.modal != lightboxModal || app.lightbox.target.path != target.path {
				t.Fatal("Story image did not open the lightbox")
			}
			lightbox := browserTestMessage[lightboxLoadedMsg](t, cmd)
			if lightbox.err != nil || lightbox.width != 160 {
				t.Fatalf("lightbox: width = %d, error = %v", lightbox.width, lightbox.err)
			}
		})
	}
}

func TestExternalAttachmentUsesOwningProjectTrust(t *testing.T) {
	for _, tc := range []struct {
		name          string
		review, owner config.TrustStatus
		wantPreview   bool
	}{
		{"trusted owner", config.Untrusted, config.Trusted, true},
		{"restricted owner", config.Trusted, config.Untrusted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			owner, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := config.SetProjectTrust(owner, tc.owner); err != nil {
				t.Fatal(err)
			}
			app := setupPrivateAppWithDoc(t, "![Image](https://images.example.org/sample.png)\n")
			app.tab().attachment = &review.AttachedDocument{Source: filepath.Join(owner, "notes.md")}
			root, err := filepath.EvalSymlinks(filepath.Dir(app.tab().path))
			if err != nil {
				t.Fatal(err)
			}
			app.remoteImages = remoteimage.New([]string{"images.example.org"}, 0)
			app.setProjectAccess(root, tc.review)
			t.Cleanup(app.access.cancel)

			found := browserTestMessage[markdownImagesMsg](t, app.findMarkdownImages())
			if len(found.images) != 1 || found.images[0].project == nil || found.images[0].project.root != owner {
				t.Fatalf("attachment image project = %+v", found.images)
			}
			target := found.images[0].target()
			if ok := app.canPreviewImage(target) && app.imageTargetProblem(target) == ""; ok != tc.wantPreview {
				t.Fatalf("preview allowed = %v, want %v", ok, tc.wantPreview)
			}
		})
	}
}
