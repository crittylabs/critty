package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

type ReviewThread struct {
	ID          string
	IsResolved  bool
	DiffSide    string
	SubjectType string
	Comments    struct{ Nodes []struct{ ID string } }
}

// ReviewThreads maps the first review comment's node ID to its thread.
func (c Client) ReviewThreads(ctx context.Context, snapshot Snapshot) (map[string]ReviewThread, error) {
	query := "query($owner: String!, $repo: String!, $number: Int!, $endCursor: String) { viewer { login } repository(owner: $owner, name: $repo) { pullRequest(number: $number) { " +
		versionFields + " reviewThreads(first: 100, after: $endCursor) { totalCount pageInfo { hasNextPage endCursor } nodes { id isResolved diffSide subjectType comments(first: 1) { nodes { id } } } } } } }"
	ref := snapshot.Ref
	out, err := c.api(ctx, nil, "graphql", "-f", "query="+query, "-f", "owner="+ref.Owner, "-f", "repo="+ref.Repo, "-F", "number="+strconv.Itoa(ref.Number), "--paginate", "--slurp")
	if err != nil {
		return nil, err
	}
	var pages []queryResult
	if err := json.Unmarshal(out, &pages); err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("GitHub returned no review thread pages")
	}
	threads := make(map[string]ReviewThread)
	total := pages[0].Data.Repository.PullRequest.ReviewThreads.TotalCount
	count := 0
	for i, page := range pages {
		pr, err := page.pullRequest()
		if err != nil {
			return nil, err
		}
		if err := snapshot.Version.Check(pr.Version); err != nil {
			return nil, err
		}
		connection := pr.ReviewThreads
		if connection.TotalCount != total || connection.PageInfo.HasNextPage != (i+1 < len(pages)) {
			return nil, fmt.Errorf("GitHub returned an incomplete review thread list")
		}
		for _, thread := range connection.Nodes {
			count++
			if len(thread.Comments.Nodes) > 0 && thread.ID != "" {
				threads[thread.Comments.Nodes[0].ID] = thread
			}
		}
	}
	if count != total {
		return nil, fmt.Errorf("GitHub returned an incomplete review thread list")
	}
	return threads, nil
}

func (c Client) SetThreadResolved(ctx context.Context, threadID string, resolved bool) error {
	action, inputType := "unresolveReviewThread", "UnresolveReviewThreadInput"
	if resolved {
		action, inputType = "resolveReviewThread", "ResolveReviewThreadInput"
	}
	query := "mutation($input: " + inputType + "!) { " + action + "(input: $input) { thread { id isResolved } } }"
	input, err := json.Marshal(map[string]any{
		"query": query,
		"variables": map[string]any{
			"input": map[string]string{"threadId": threadID},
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
		Data   map[string]struct{ Thread ReviewThread }
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return err
	}
	for _, problem := range result.Errors {
		return fmt.Errorf("GitHub GraphQL: %s", problem.Message)
	}
	thread := result.Data[action].Thread
	if thread.ID != threadID || thread.IsResolved != resolved {
		return fmt.Errorf("GitHub did not confirm resolution for thread %s", threadID)
	}
	return nil
}
