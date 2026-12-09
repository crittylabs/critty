package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v3/internal/config"
	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/review"
)

func TestPrepareDocumentAttachments(t *testing.T) {
	oldPaths, oldClear, oldFocus := attachmentPaths, clearAttachments, reviewFocus
	t.Cleanup(func() { attachmentPaths, clearAttachments, reviewFocus = oldPaths, oldClear, oldFocus })
	path := filepath.Join(t.TempDir(), "notice.md")
	if err := os.WriteFile(path, []byte("# Notice\nReview me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	attachmentPaths, clearAttachments = []string{path}, false
	mode := &reviewMode{docPath: "other.md"}
	if err := prepareDocuments(mode); err != nil {
		t.Fatal(err)
	}
	reviewFocus = path + ":2"
	if err := resolveFocus(mode); err != nil || mode.focusPath != mode.documents[0].Path() || mode.focusLine != 2 {
		t.Fatalf("attachment focus: %+v, %v", mode, err)
	}
	reviewFocus = path + ":20"
	if err := resolveFocus(mode); err == nil {
		t.Fatal("focus outside snapshot accepted")
	}
	clearAttachments = true
	if err := prepareDocuments(&reviewMode{sessionKey: "saved"}); err == nil {
		t.Fatal("conflicting flags accepted")
	}
	attachmentPaths = nil
	if err := prepareDocuments(&reviewMode{}); err == nil {
		t.Fatal("clear without saved session accepted")
	}
	mode = &reviewMode{sessionKey: "saved"}
	if err := prepareDocuments(mode); err != nil || !mode.replaceDocuments || len(mode.documents) != 0 {
		t.Fatalf("clear did not replace list: %+v, %v", mode, err)
	}
	oldAnswers, oldNoAnswers := answersMode, noAnswersMode
	t.Cleanup(func() { answersMode, noAnswersMode = oldAnswers, oldNoAnswers })
	clearAttachments, answersMode, noAnswersMode = false, true, true
	if err := prepareDocuments(&reviewMode{}); err == nil {
		t.Fatal("conflicting answer flags accepted")
	}
}

func TestDocumentAttachmentsFinishPrompt(t *testing.T) {
	dir := t.TempDir()
	sess, err := review.OpenSession(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	d := review.AttachedDocument{ID: "a_notice", Name: "notice.md", Source: "/original/notice.md", Content: "Exact reviewed text"}
	if err := sess.ReplaceDocuments([]review.AttachedDocument{d}); err != nil {
		t.Fatal(err)
	}
	payload := buildFinishPayload(t, &config.Config{}, sess, &reviewMode{docPath: "plan.md"}, true)
	for _, want := range []string{d.Path(), d.Source, d.Content, "--clear-attachments"} {
		if !strings.Contains(payload.Prompt, want) {
			t.Fatalf("finish prompt missing %q: %s", want, payload.Prompt)
		}
	}
	if !payload.Approved {
		t.Fatal("attachment changed approval")
	}
}

func TestStoryFlagReplacesOnlyTheStory(t *testing.T) {
	oldStory := storyPath
	t.Cleanup(func() { storyPath = oldStory })
	dir := t.TempDir()
	storyPath = filepath.Join(dir, "walkthrough.md")
	if err := os.WriteFile(storyPath, []byte("# Walkthrough\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	attachment := review.AttachedDocument{ID: "a_notes", Name: "notes.md", Content: "Notes"}
	mode := &reviewMode{documents: []review.AttachedDocument{{ID: "a_old", Story: true}, attachment}}
	if err := prepareDocuments(mode); err != nil {
		t.Fatal(err)
	}
	sess, err := review.OpenSession(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.ReplaceDocuments(mode.documents); err != nil {
		t.Fatal(err)
	}
	loaded, err := sess.LoadDocuments()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Documents) != 2 || !loaded.Documents[0].Story || loaded.Documents[0].Name != "walkthrough.md" || loaded.Documents[1].ID != attachment.ID {
		t.Fatalf("saved story and attachments = %+v", loaded.Documents)
	}
}

func TestPRAttachmentInputs(t *testing.T) {
	oldPaths, oldStory, oldFocus := attachmentPaths, storyPath, reviewFocus
	t.Cleanup(func() { attachmentPaths, storyPath, reviewFocus = oldPaths, oldStory, oldFocus })
	dir := t.TempDir()
	story := filepath.Join(dir, "story.md")
	notes := filepath.Join(dir, "notes.md")
	for _, path := range []string{story, notes} {
		if err := os.WriteFile(path, []byte("# Review\nDetails\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"pr", "review"} {
		cmd := newPRCommand(github.Client{})
		if name == "review" {
			cmd, _, _ = cmd.Find([]string{"review"})
		}
		if err := cmd.ParseFlags([]string{"--attachment", notes, "--story", story, "--focus", story + ":2"}); err != nil {
			t.Fatal(err)
		}
		mode := &reviewMode{newPR: true, documents: []review.AttachedDocument{
			review.SnapshotDocument(prOverviewID, review.GitHubOverviewName, "PR"),
			review.SnapshotDocument(ciOverviewID, review.GitHubCIOverviewName, "CI"),
		}}
		if err := prepareDocuments(mode); err != nil {
			t.Fatal(err)
		}
		if err := resolveFocus(mode); err != nil {
			t.Fatal(err)
		}
		docs := mode.documents
		if len(docs) != 4 || docs[0].ID != prOverviewID || docs[1].ID != ciOverviewID ||
			!docs[2].Story || mode.focusPath != docs[2].Path() || mode.focusLine != 2 || docs[3].Filename() != "notes.md" {
			t.Fatalf("%s: unexpected focus or document order: %s, %+v", name, mode.focusPath, docs)
		}
	}
}
