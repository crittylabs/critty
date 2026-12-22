package review

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/crittylabs/critty/v4/internal/github"
)

func TestPRDraftSaveAndDiscard(t *testing.T) {
	t.Parallel()
	saved, err := OpenSession(t.TempDir(), "draft")
	if err != nil {
		t.Fatal(err)
	}
	saved.CJ.GitHub = &github.Snapshot{}
	saved.CJ.ReviewComments = []Comment{{ID: "existing", Body: "Before opening"}}
	if err := saved.Save(); err != nil {
		t.Fatal(err)
	}

	for _, keep := range []bool{false, true} {
		draft, err := saved.StartPRDraft()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := draft.ClosePRDraft(); err != nil {
				t.Error(err)
			}
		})
		draft.CJ.ReviewComments = append(draft.CJ.ReviewComments, Comment{ID: "draft", Body: "Pending"})
		draft.CJ.RoundState.Viewed = map[string]string{"notes.md": "viewed"}
		if err := draft.Save(); err != nil {
			t.Fatal(err)
		}
		editorPath := filepath.Join(draft.Dir, DraftsDir)
		if err := os.MkdirAll(editorPath, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := WriteJSON(filepath.Join(editorPath, "editor.json"), "Pending text"); err != nil {
			t.Fatal(err)
		}
		if keep {
			if err := saved.Update(func(s *Session) error {
				s.CJ.ReviewComments = append(s.CJ.ReviewComments, Comment{ID: "external", Body: "Other feedback"})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := draft.SavePRDraft(); err != nil {
				t.Fatal(err)
			}
		}
		if err := draft.ClosePRDraft(); err != nil {
			t.Fatal(err)
		}
		current, err := openSessionAt(saved.Key, saved.Dir)
		if err != nil {
			t.Fatal(err)
		}
		wantIDs := []string{"existing"}
		if keep {
			wantIDs = append(wantIDs, "external", "draft")
		}
		var ids []string
		for _, comment := range current.CJ.ReviewComments {
			ids = append(ids, comment.ID)
		}
		if !slices.Equal(ids, wantIDs) || (current.CJ.RoundState.Viewed["notes.md"] != "") != keep || current.CJ.RoundState.Finished {
			t.Fatalf("save=%t: comments %v, viewed %v, finished %t", keep, ids, current.CJ.RoundState.Viewed, current.CJ.RoundState.Finished)
		}
		_, err = os.Stat(filepath.Join(saved.Dir, DraftsDir, "editor.json"))
		if keep && err != nil || !keep && !os.IsNotExist(err) {
			t.Fatalf("save=%t: editor draft: %v", keep, err)
		}
	}
}

func TestDiscardInitialPRPreservesConcurrentFeedback(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, external := range []bool{false, true} {
		base, err := OpenSession(t.TempDir(), "draft")
		if err != nil {
			t.Fatal(err)
		}
		base.CJ.GitHub = &github.Snapshot{}
		if err := base.Save(); err != nil {
			t.Fatal(err)
		}
		if external {
			current, err := openSessionAt(base.Key, base.Dir)
			if err != nil {
				t.Fatal(err)
			}
			current.CJ.ReviewComments = []Comment{{ID: "external", Body: "Keep this"}}
			if err := current.Save(); err != nil {
				t.Fatal(err)
			}
		}
		if err := base.DiscardInitialPR(); err != nil {
			t.Fatal(err)
		}
		_, err = os.Stat(base.Path())
		if external && err != nil || !external && !os.IsNotExist(err) {
			t.Fatalf("external=%t: review file: %v", external, err)
		}
	}
}
