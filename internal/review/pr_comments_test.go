package review

import (
	"slices"
	"testing"

	"github.com/crittylabs/critty/v2/internal/github"
)

func TestUnansweredAIQuestions(t *testing.T) {
	s := &Session{CJ: NewCritJSON()}
	s.CJ.GitHub = &github.Snapshot{}
	s.SetFileComments("attachments/story.md", "", []Comment{
		{ID: "note", AIOnly: true},
		{ID: "resolved", AskAI: true, Resolved: true},
		{ID: "first", AskAI: true},
		{ID: "second", AskAI: true, Replies: []Reply{
			{ID: "answer"}, {ID: "follow-up", AskAI: true}, {ID: "another", AskAI: true},
		}},
	})
	want := []AIQuestionRef{{ThreadID: "first"}, {ThreadID: "second", ReplyID: "follow-up"}, {ThreadID: "second", ReplyID: "another"}}
	if got := s.CJ.UnansweredAIQuestions(); !slices.Equal(got, want) {
		t.Fatalf("questions = %+v, want %+v", got, want)
	}
}

func TestDelegatedDraft(t *testing.T) {
	s := &Session{CJ: NewCritJSON()}
	s.CJ.GitHub = &github.Snapshot{Viewed: map[string]bool{"src.go": false}, SentComments: map[string]bool{}}
	s.SetFileComments("src.go", "", []Comment{
		{ID: "question", AIOnly: true, Body: "Private", Scope: "line", StartLine: 4, EndLine: 5, Side: "old", Anchor: "before"},
		{ID: "imported", GitHubID: 42, Body: "Published", Replies: []Reply{{ID: "pending", Body: "Original"}, {ID: "remote", GitHubID: 43}}},
	})
	id, err := s.WritePRDraft("question", "Draft", "Agent", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []string{id, "pending"} {
		if _, err := s.WritePRDraft(edit, "Revised", "Agent", true); err != nil {
			t.Fatal(err)
		}
	}
	s.CJ.GitHub.SentComments[id] = true
	for _, protected := range []string{"question", "imported", "remote", id} {
		if _, err := s.WritePRDraft(protected, "Overwrite", "Agent", true); err == nil {
			t.Errorf("edited protected item %q", protected)
		}
	}
	got := s.FileComments("src.go")
	if len(got) != 3 || got[0].Body != "Private" || got[1].Replies[0].Body != "Revised" || got[2].AIOnly || got[2].Anchor != "before" || got[2].EndLine != 5 || got[2].Side != "old" || got[2].Body != "Revised" {
		t.Fatalf("unexpected draft state: %+v", got)
	}
}
