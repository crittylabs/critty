package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type PendingReview struct {
	ID     string
	Body   string
	Author User
}

// Discussion loads both published feedback and the authenticated viewer's pending comments.
func (c Client) Discussion(ctx context.Context, snapshot Snapshot, pending PendingReview) ([]Comment, map[string]ReviewThread, error) {
	comments, err := c.Comments(ctx, snapshot.Ref)
	if err != nil {
		return nil, nil, err
	}
	threads, err := c.ReviewThreads(ctx, snapshot)
	if err != nil {
		return nil, nil, err
	}
	comments, err = c.includePending(ctx, comments, threads, pending)
	return comments, threads, err
}

// includePending merges the reviewer's unpublished comments with the PR-wide
// REST list. The thread owns its diff side and file/line subject in GraphQL.
func (c Client) includePending(ctx context.Context, comments []Comment, threads map[string]ReviewThread, pending PendingReview) ([]Comment, error) {
	if pending.ID == "" {
		return comments, nil
	}
	const query = `query($id: ID!, $endCursor: String) { node(id: $id) { ... on PullRequestReview {
 id state comments(first: 100, after: $endCursor) { totalCount pageInfo { endCursor hasNextPage } nodes {
 id fullDatabaseId replyTo { fullDatabaseId } path body author { login } line startLine originalLine originalStartLine diffHunk createdAt updatedAt
 } } } } }`
	out, err := c.api(ctx, nil, "graphql", "-f", "query="+query, "-f", "id="+pending.ID, "--paginate", "--slurp")
	if err != nil {
		return nil, err
	}
	var pages []struct {
		Data struct {
			Node struct {
				ID, State string
				Comments  struct {
					TotalCount int
					PageInfo   struct{ HasNextPage bool }
					Nodes      []struct {
						ID                                               string
						FullDatabaseID                                   json.Number
						ReplyTo                                          *struct{ FullDatabaseID json.Number }
						Path, Body, DiffHunk, CreatedAt, UpdatedAt       string
						Author                                           User
						Line, StartLine, OriginalLine, OriginalStartLine int
					}
				}
			}
		}
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(out, &pages); err != nil {
		return nil, err
	}
	byID := make(map[int64]int, len(comments))
	for i, item := range comments {
		byID[item.ID] = i
	}
	total, count := -1, 0
	for i, page := range pages {
		if len(page.Errors) > 0 {
			return nil, fmt.Errorf("loading pending review: %s", page.Errors[0].Message)
		}
		n := page.Data.Node
		if total < 0 {
			total = n.Comments.TotalCount
		}
		if n.ID != pending.ID || n.State != "PENDING" || total != n.Comments.TotalCount || n.Comments.PageInfo.HasNextPage != (i+1 < len(pages)) {
			return nil, fmt.Errorf("pending review changed while loading its comments")
		}
		for _, node := range n.Comments.Nodes {
			id, err := node.FullDatabaseID.Int64()
			if err != nil || id <= 0 {
				return nil, fmt.Errorf("invalid GitHub pending comment ID %q", node.FullDatabaseID)
			}
			item := Comment{Pending: true, ID: id, NodeID: node.ID, Path: node.Path, Body: node.Body, User: node.Author, Line: node.Line, StartLine: node.StartLine, OriginalLine: node.OriginalLine, OriginalStartLine: node.OriginalStartLine, DiffHunk: node.DiffHunk, CreatedAt: node.CreatedAt, UpdatedAt: node.UpdatedAt}
			if node.ReplyTo != nil {
				item.InReplyTo, err = node.ReplyTo.FullDatabaseID.Int64()
				if err != nil || item.InReplyTo <= 0 {
					return nil, fmt.Errorf("invalid pending reply parent for #%d", id)
				}
			} else if t, ok := threads[node.ID]; ok {
				item.Side = t.DiffSide
				item.SubjectType = strings.ToLower(t.SubjectType)
			} else if old, ok := byID[id]; ok {
				item.Side = comments[old].Side
				item.SubjectType = comments[old].SubjectType
			} else {
				return nil, fmt.Errorf("missing GitHub thread for pending comment #%d", id)
			}
			if old, ok := byID[id]; ok {
				comments[old] = item
			} else {
				byID[id] = len(comments)
				comments = append(comments, item)
			}
			count++
		}
	}
	if count != total {
		return nil, fmt.Errorf("incomplete GitHub pending review comments")
	}
	return comments, nil
}

// pendingMutation validates the returned node so a missing or partial result
// never counts as a successful draft write.
func (c Client) pendingMutation(ctx context.Context, action, result string, input map[string]any) (string, error) {
	inputType := strings.ToUpper(action[:1]) + action[1:] + "Input"
	query := "mutation($input: " + inputType + "!) { " + action + "(input: $input) { " + result + " { id } } }"
	payload, err := json.Marshal(map[string]any{"query": query, "variables": map[string]any{"input": input}})
	if err != nil {
		return "", err
	}
	out, err := c.api(ctx, payload, "graphql", "--method", "POST", "--input", "-")
	if err != nil {
		return "", err
	}
	var response struct {
		Data   map[string]map[string]struct{ ID string }
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(out, &response); err != nil {
		return "", err
	}
	if len(response.Errors) > 0 {
		return "", fmt.Errorf("%s: %s", action, response.Errors[0].Message)
	}
	id := response.Data[action][result].ID
	if id == "" {
		return "", fmt.Errorf("GitHub did not confirm %s", action)
	}
	return id, nil
}

func (c Client) StartPending(ctx context.Context, s Snapshot) (string, error) {
	return c.pendingMutation(ctx, "addPullRequestReview", "pullRequestReview", map[string]any{"pullRequestId": s.Version.ID, "commitOID": s.Version.HeadRefOID})
}

func (c Client) AddPending(ctx context.Context, id string, item Inline, threadID string) error {
	input := map[string]any{"pullRequestReviewId": id, "body": item.Body}
	if threadID != "" {
		input["pullRequestReviewThreadId"] = threadID
		_, err := c.pendingMutation(ctx, "addPullRequestReviewThreadReply", "comment", input)
		return err
	}
	input["path"] = item.Path
	if item.Line == 0 {
		input["subjectType"] = "FILE"
	} else {
		input["line"], input["side"] = item.Line, item.Side
		if item.StartLine != 0 {
			input["startLine"], input["startSide"] = item.StartLine, item.StartSide
		}
	}
	_, err := c.pendingMutation(ctx, "addPullRequestReviewThread", "thread", input)
	return err
}

func (c Client) EditPendingComment(ctx context.Context, id, body string) error {
	got, err := c.pendingMutation(ctx, "updatePullRequestReviewComment", "pullRequestReviewComment", map[string]any{"pullRequestReviewCommentId": id, "body": body})
	if err == nil && got != id {
		return fmt.Errorf("GitHub returned a different comment after updating %s", id)
	}
	return err
}

func (c Client) FinishPending(ctx context.Context, id, event, body string) error {
	input := map[string]any{"pullRequestReviewId": id, "body": body}
	action := "updatePullRequestReview"
	if event != "" {
		action = "submitPullRequestReview"
		input["event"] = event
	}
	got, err := c.pendingMutation(ctx, action, "pullRequestReview", input)
	if err == nil && got != id {
		return fmt.Errorf("GitHub returned a different review for %s", action)
	}
	return err
}
