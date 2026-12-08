package github

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/crittylabs/critty/v2/internal/git"
)

// Commits lists the pinned PR's commits, newest first, for the review picker.
func (c Client) Commits(ctx context.Context, snapshot Snapshot) ([]git.Commit, error) {
	const query = `query($owner: String!, $repo: String!, $number: Int!, $endCursor: String) {
		repository(owner: $owner, name: $repo) { pullRequest(number: $number) {
			headRefOid baseRefOid
			commits(first: 100, after: $endCursor) {
				totalCount pageInfo { hasNextPage endCursor }
				nodes { commit { oid abbreviatedOid messageHeadline } }
			}
		} }
	}`
	ref := snapshot.Ref
	out, err := c.api(ctx, nil, "graphql", "-f", "query="+query, "-f", "owner="+ref.Owner, "-f", "repo="+ref.Repo,
		"-F", "number="+strconv.Itoa(ref.Number), "--paginate", "--slurp")
	if err != nil {
		return nil, err
	}
	var pages []struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					HeadRefOID, BaseRefOID string
					Commits                struct {
						TotalCount int
						PageInfo   struct{ HasNextPage bool }
						Nodes      []struct {
							Commit struct{ OID, AbbreviatedOID, MessageHeadline string }
						}
					}
				}
			}
		}
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(out, &pages); err != nil {
		return nil, err
	}
	var commits []git.Commit
	seen := make(map[string]bool)
	for i, page := range pages {
		for _, problem := range page.Errors {
			return nil, fmt.Errorf("GitHub GraphQL: %s", problem.Message)
		}
		pr := page.Data.Repository.PullRequest
		if pr.HeadRefOID != snapshot.Version.HeadRefOID || pr.BaseRefOID != snapshot.Version.BaseRefOID {
			return nil, fmt.Errorf("GitHub PR changed while loading its commits")
		}
		if pr.Commits.PageInfo.HasNextPage != (i+1 < len(pages)) {
			return nil, fmt.Errorf("GitHub returned an incomplete list of PR commits")
		}
		for _, node := range pr.Commits.Nodes {
			commit := node.Commit
			if !git.FullCommitID(commit.OID) || seen[commit.OID] {
				return nil, fmt.Errorf("GitHub returned an invalid or duplicate PR commit")
			}
			seen[commit.OID] = true
			commits = append(commits, git.Commit{ID: commit.OID, ShortID: commit.AbbreviatedOID, Subject: commit.MessageHeadline})
		}
	}
	if len(pages) == 0 || len(commits) != pages[0].Data.Repository.PullRequest.Commits.TotalCount || !seen[snapshot.Version.HeadRefOID] {
		return nil, fmt.Errorf("GitHub returned an incomplete list of PR commits")
	}
	slices.Reverse(commits)
	return commits, nil
}
