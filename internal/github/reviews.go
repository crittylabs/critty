package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

type User struct {
	Login string
}

type Comment struct {
	Pending           bool `json:"pending,omitempty"`
	ID                int64
	NodeID            string `json:"node_id"`
	InReplyTo         int64  `json:"in_reply_to_id"`
	ReviewID          int64  `json:"pull_request_review_id"`
	Path              string
	Body              string
	User              User
	Line              int
	StartLine         int `json:"start_line"`
	OriginalLine      int `json:"original_line"`
	OriginalStartLine int `json:"original_start_line"`
	Side              string
	SubjectType       string `json:"subject_type"`
	DiffHunk          string `json:"diff_hunk"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

type Review struct {
	NodeID string `json:"node_id"`
	ID     int64
	Body   string
	User   User
}

type Inline struct {
	Path      string `json:"path"`
	Body      string `json:"body"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide string `json:"start_side,omitempty"`
}

type ReviewDraft struct {
	CommitID string   `json:"commit_id"`
	Event    string   `json:"event,omitempty"`
	Body     string   `json:"body,omitempty"`
	Comments []Inline `json:"comments,omitempty"`
}

func readPages[T any](ctx context.Context, c Client, endpoint string) ([]T, error) {
	out, err := c.api(ctx, nil, endpoint, "--paginate", "--slurp")
	if err != nil {
		return nil, err
	}
	var pages [][]T
	if err := json.Unmarshal(out, &pages); err != nil {
		return nil, err
	}
	var items []T
	for _, page := range pages {
		items = append(items, page...)
	}
	return items, nil
}

func (c Client) Comments(ctx context.Context, ref Ref) ([]Comment, error) {
	return readPages[Comment](ctx, c, ref.endpoint()+"/comments?per_page=100")
}

func (c Client) Reviews(ctx context.Context, ref Ref) ([]Review, error) {
	return readPages[Review](ctx, c, ref.endpoint()+"/reviews?per_page=100")
}

func (c Client) write(ctx context.Context, endpoint string, payload any) error {
	input, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.api(ctx, input, endpoint, "--method", "POST", "--input", "-")
	return err
}

func (c Client) Submit(ctx context.Context, ref Ref, draft ReviewDraft) error {
	return c.write(ctx, ref.endpoint()+"/reviews", draft)
}

func (c Client) Reply(ctx context.Context, ref Ref, id int64, body string) error {
	return c.write(ctx, ref.endpoint()+"/comments/"+strconv.FormatInt(id, 10)+"/replies", map[string]string{"body": body})
}

func (c Client) FileComment(ctx context.Context, snapshot Snapshot, path, body string) error {
	return c.write(ctx, snapshot.Ref.endpoint()+"/comments", map[string]string{
		"commit_id": snapshot.Version.HeadRefOID, "path": path, "body": body, "subject_type": "file",
	})
}

func (c Client) SetViewed(ctx context.Context, snapshot Snapshot, path string, viewed bool) error {
	action, inputType := "unmarkFileAsViewed", "UnmarkFileAsViewedInput"
	if viewed {
		action, inputType = "markFileAsViewed", "MarkFileAsViewedInput"
	}
	query := "mutation($input: " + inputType + "!) { " + action + "(input: $input) { pullRequest { id } } }"
	input, err := json.Marshal(map[string]any{
		"query": query,
		"variables": map[string]any{
			"input": map[string]string{"pullRequestId": snapshot.Version.ID, "path": path},
		},
	})
	if err != nil {
		return err
	}
	out, err := c.api(ctx, input, "graphql", "--method", "POST", "--input", "-")
	if err != nil {
		return err
	}
	var result struct {
		Data map[string]struct {
			PullRequest struct{ ID string }
		}
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return err
	}
	for _, problem := range result.Errors {
		return fmt.Errorf("GitHub GraphQL: %s", problem.Message)
	}
	if result.Data[action].PullRequest.ID != snapshot.Version.ID {
		return fmt.Errorf("GitHub did not confirm Viewed update for %q", path)
	}
	return nil
}
