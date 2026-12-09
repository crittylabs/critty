package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestResumeEditorDraft(t *testing.T) {
	for _, kind := range []string{"line", "file", "reply", "edit reply", "overall", "changed source"} {
		t.Run(kind, func(t *testing.T) {
			app := setupAppWithDoc(t, "first\nsecond\nthird\n")
			path := app.tab().path
			switch kind {
			case "line", "changed source":
				app.tab().selecting, app.tab().selectAnchor, app.tab().cursorLine = true, 2, 3
				app.openLineComment()
			case "file":
				app.openFileComment()
			case "overall":
				app.openFinishModal()
				app.modalFocus = finishText
				app.modalTextarea.Focus()
			default:
				comment := review.Comment{ID: "parent", Scope: "file", Author: "Other", Body: "Original"}
				if kind == "edit reply" {
					comment.Replies = []review.Reply{{ID: "reply", Author: app.author, ReviewRound: app.reviewRound(), Body: "First reply"}}
				}
				app.tab().state.Comments = []review.Comment{comment}
				app.persist()
				app.openCommentThread("parent")
			}
			editorMessage(&app, tea.PasteMsg{Content: "A note\nwith more text."})
			deadline := app.draftSaveAt
			editorControl(&app, 'a')
			if deadline.IsZero() || !app.draftSaveAt.Equal(deadline) {
				t.Fatal("continued input postponed the next autosave")
			}
			if _, err := os.Stat(app.draftPath()); !os.IsNotExist(err) {
				t.Fatalf("unexpected draft before first timer tick: %v", err)
			}
			editorMessage(&app, editorDraftTick(deadline))
			want := app.textareaSnapshot()
			modal := app.modal
			// A fresh session must recover the editor without a shutdown callback.
			sess, err := review.OpenDocSession("", path)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "changed source" {
				if err := os.WriteFile(path, []byte("first\nreplacement\nthird\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			fresh := NewApp(path, AppConfig{Session: sess, Author: app.author})
			fresh, _ = updateApp(fresh, fresh.loadDocuments()())
			if kind == "changed source" {
				files, err := filepath.Glob(filepath.Join(filepath.Dir(app.draftPath()), "*.json"))
				if err != nil || len(files) != 1 || files[0] == app.draftPath() || fresh.modal != noModal {
					t.Fatalf("changed anchor: %v, %v, modal %v", files, err, fresh.modal)
				}
				return
			}
			if fresh.err != nil || fresh.modal != modal || fresh.textareaSnapshot() != want || fresh.editingID != app.editingID || fresh.editingReplyID != app.editingReplyID {
				t.Fatalf("restored modal %v, editor %+v, target %s/%s, error %v", fresh.modal, fresh.textareaSnapshot(), fresh.editingID, fresh.editingReplyID, fresh.err)
			}
			if kind == "line" {
				start, end, _ := fresh.lineCommentRange()
				if start != 2 || end != 3 {
					t.Fatalf("restored lines %d-%d", start, end)
				}
			}
			if kind == "overall" {
				if fresh.finishVerdict != review.VerdictComment || fresh.modalFocus != finishText {
					t.Fatal("resumed overall draft lost its verdict or text focus")
				}
				fresh.closeFinishModal()
			} else if kind == "file" {
				fresh.closeTextModal()
				fresh.discardTextModal()
				if len(fresh.tab().state.Comments) != 0 {
					t.Fatal("discard published a comment")
				}
			} else {
				editorControl(&fresh, 's')
				if len(fresh.tab().state.Comments) != 1 || fresh.modal != noModal {
					t.Fatal("failed to save recovered draft")
				}
			}
			if _, err := os.Stat(app.draftPath()); !os.IsNotExist(err) {
				t.Fatalf("draft after closing: %v", err)
			}
		})
	}
}
