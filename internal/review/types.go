package review

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/github"
)

// The types in this file mirror the review.json ("CritJSON") format of
// tomasz-tomczyk/crit so that reviews, prompts, and agent tooling written
// for crit work against Critty reviews unchanged.  Fields Critty does not
// produce (forge sync, sharing) are kept so files round-trip losslessly.

// Reply represents a single reply in a comment thread.
type Reply struct {
	PendingEditBase *string `json:"github_pending_edit_base,omitempty"`
	GitHubPending   bool    `json:"github_pending,omitempty"`
	AskAI           bool    `json:"ask_ai,omitempty"`
	GitHubID        int64   `json:"github_id,omitempty"`
	ID              string  `json:"id"`
	Body            string  `json:"body"`
	Author          string  `json:"author,omitempty"`
	UserID          string  `json:"user_id,omitempty"`
	CreatedAt       string  `json:"created_at"`
	// ReviewRound is the review round during which this reply was authored.
	ReviewRound int `json:"review_round,omitempty"`
	// ResolvedRound mirrors Comment.ResolvedRound for per-reply resolution.
	ResolvedRound int `json:"resolved_round,omitempty"`
}

func (r Reply) ImportedFromGitHub() bool {
	return r.GitHubID != 0 || strings.HasPrefix(r.ID, "github-reply-")
}

// Comment represents a single review comment: line-level, file-level, or
// review-level depending on Scope.
type Comment struct {
	PendingEditBase *string `json:"github_pending_edit_base,omitempty"`
	GitHubPending   bool    `json:"github_pending,omitempty"`
	// AIOnly keeps the whole discussion, including future replies, local.
	AskAI          bool   `json:"ask_ai,omitempty"`
	AIOnly         bool   `json:"ai_only,omitempty"`
	ContextID      string `json:"context_id,omitempty"`
	ContextReplyID string `json:"context_reply_id,omitempty"`
	ID             string `json:"id"`
	StartLine      int    `json:"start_line"`
	EndLine        int    `json:"end_line"`
	Side           string `json:"side,omitempty"`
	Body           string `json:"body"`
	Quote          string `json:"quote,omitempty"`
	QuoteOffset    *int   `json:"quote_offset,omitempty"`
	// Anchor is the full text of lines StartLine..EndLine at authoring time,
	// used to re-locate the comment when line numbers drift across rounds.
	Anchor string `json:"anchor,omitempty"`
	// AnchorStartLine is the first line of Anchor before round-to-round remapping.
	AnchorStartLine int  `json:"anchor_start_line,omitempty"`
	Drifted         bool `json:"drifted,omitempty"`
	// DriftedOnRound is the round that newly classified this comment as
	// drifted; preserved for crit compatibility.
	DriftedOnRound int    `json:"drifted_on_round,omitempty"`
	Author         string `json:"author,omitempty"`
	UserID         string `json:"user_id,omitempty"`
	// Scope is "line", "file", or "review".  Empty means "line".
	Scope     string `json:"scope,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Resolved  bool   `json:"resolved,omitempty"`
	// ResolvedRound is the review round during which Resolved transitioned
	// false -> true; cleared to 0 when it transitions back.
	ResolvedRound  int     `json:"resolved_round,omitempty"`
	CarriedForward bool    `json:"carried_forward,omitempty"`
	ReviewRound    int     `json:"review_round,omitempty"`
	Replies        []Reply `json:"replies,omitempty"`

	// Forge-sync fields shared with crit.
	GitHubID           int64  `json:"github_id,omitempty"`
	GitHubThreadID     string `json:"github_thread_id,omitempty"`
	GitHubResolved     *bool  `json:"github_resolved,omitempty"`
	GitLabNoteID       int64  `json:"gitlab_note_id,omitempty"`
	GitLabDiscussionID string `json:"gitlab_discussion_id,omitempty"`
	GitLabResolved     *bool  `json:"gitlab_resolved,omitempty"`
	LastPushedBodyHash string `json:"last_pushed_body_hash,omitempty"`

	// CommitSHA identifies the newer tree of a selected commit comparison.
	CommitSHA string `json:"commit_sha,omitempty"`
	// CommitBase is the old tree of a multi-commit diff (possibly the empty tree).
	CommitBase string `json:"commit_base,omitempty"`
	// Textconv records the representation of a commit-pinned line.
	Textconv git.Textconv `json:"textconv,omitzero"`

	HeadSHA string `json:"head_sha,omitempty"`
	// DiffScope is "layer" or "full_stack" for Crit range-focus comments.
	// Working-tree filters such as staged and unstaged intentionally leave it empty.
	DiffScope string `json:"diff_scope,omitempty"`
	FocusKey  string `json:"focus_key,omitempty"`
}

// GitHubResolutionChanged reports a local change to an imported thread.
func (c Comment) GitHubResolutionChanged() bool {
	return c.GitHubThreadID != "" && c.GitHubResolved != nil && c.Resolved != *c.GitHubResolved
}

// CommitRef identifies the Git comparison used for this comment.
func (c Comment) CommitRef() string {
	if c.CommitBase != "" {
		return c.CommitBase + ".." + c.CommitSHA
	}
	return c.CommitSHA
}

// EndAt returns the effective last line of the comment's range.
func (c *Comment) EndAt() int {
	if c.EndLine > c.StartLine {
		return c.EndLine
	}
	return c.StartLine
}

// CritJSONFile is the per-file section in review files.
type CritJSONFile struct {
	Textconv git.Textconv `json:"textconv,omitzero"`
	Status   string       `json:"status"`
	FileHash string       `json:"file_hash,omitempty"`
	Comments []Comment    `json:"comments"`
}

// CritJSON is the top-level review.json document.
type CritJSON struct {
	GitHub         *github.Snapshot        `json:"critty_github,omitempty"`
	RoundState     RoundState              `json:"critty_state,omitempty"`
	Branch         string                  `json:"branch"`
	BaseRef        string                  `json:"base_ref"`
	UpdatedAt      string                  `json:"updated_at"`
	ReviewRound    int                     `json:"review_round"`
	ReviewComments []Comment               `json:"review_comments,omitempty"`
	CliArgs        []string                `json:"cli_args,omitempty"`
	Files          map[string]CritJSONFile `json:"files"`

	// Sharing fields written by crit; preserved but unused by Critty.
	ShareURL        string `json:"share_url,omitempty"`
	DeleteToken     string `json:"delete_token,omitempty"`
	ShareScope      string `json:"share_scope,omitempty"`
	ShareOrg        string `json:"share_org,omitempty"`
	ShareOrgName    string `json:"share_org_name,omitempty"`
	ShareVisibility string `json:"share_visibility,omitempty"`
	LastShareHash   string `json:"last_share_hash,omitempty"`
	// ActiveDiffScope mirrors Crit's current range focus ("layer" or
	// "full_stack").  It is empty for working-tree reviews, including staged.
	ActiveDiffScope string `json:"active_diff_scope,omitempty"`
}

// LocalPRThread also protects comments in older attachment snapshots.
func (cj *CritJSON) LocalPRThread(path string, c Comment) bool {
	if cj.GitHub == nil {
		return false
	}
	_, inDiff := cj.GitHub.Viewed[path]
	return c.AIOnly || (!inDiff && strings.HasPrefix(path, "attachments/"))
}

// GitHubViewedChanges compares the saved GitHub baseline with the local marks.
func (cj *CritJSON) GitHubViewedChanges() map[string]bool {
	changes := make(map[string]bool)
	if cj.GitHub != nil {
		for path, before := range cj.GitHub.Viewed {
			after := cj.RoundState.Viewed[path] == cj.GitHub.ViewedRevision()
			if before != after {
				changes[path] = after
			}
		}
	}
	return changes
}

// SentInPriorPRRound reports whether a prior round published this comment.
func (cj *CritJSON) SentInPriorPRRound(id string, round int) bool {
	return cj.GitHub != nil && round > 0 && round < cj.ReviewRound && cj.GitHub.SentComments[id]
}

// NewCritJSON returns an empty review document at round 1.
func NewCritJSON() CritJSON {
	return CritJSON{
		ReviewRound: 1,
		Files:       map[string]CritJSONFile{},
	}
}

// TotalComments counts review-level and per-file comments.
func (cj *CritJSON) TotalComments() int {
	n := len(cj.ReviewComments)
	for _, f := range cj.Files {
		n += len(f.Comments)
	}
	return n
}

// Touch stamps UpdatedAt with the current UTC time.
func (cj *CritJSON) Touch() {
	cj.UpdatedAt = Now()
}

// Now returns the current UTC time in the RFC 3339 format used throughout
// review.json.
func Now() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func randomID(prefix string) string {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}

// RandomCommentID returns a random line/file comment ID (e.g. "c_a3f8b2").
func RandomCommentID() string { return randomID("c_") }

// RandomReviewCommentID returns a random review-level comment ID (e.g. "r_b4c9e1").
func RandomReviewCommentID() string { return randomID("r_") }

// RandomReplyID returns a random reply ID (e.g. "rp_d7e2a0").
func RandomReplyID() string { return randomID("rp_") }
