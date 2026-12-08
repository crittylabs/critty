package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

const checkContextFields = `
		totalCount pageInfo { hasNextPage endCursor }
		nodes {
			... on CheckRun { id name status conclusion detailsUrl permalink isRequired(pullRequestNumber: $number) }
			... on StatusContext { id context state targetUrl isRequired(pullRequestNumber: $number) }
		}
`

const overviewFields = `
	title body author { login } headRefName isDraft additions deletions
	reviewRequests(first: 30) {
		totalCount
		nodes { requestedReviewer {
			... on User { login }
			... on Team { slug organization { login } }
			... on Mannequin { login }
			... on Bot { login }
		} }
	}
	latestReviews(first: 30) { totalCount nodes { author { login } state } }
	commits(last: 1) {
		totalCount
		nodes { commit {
			oid
			statusCheckRollup {
				state
				contexts(first: 100) {` + checkContextFields + `
					checkRunCountsByState { count state }
					statusContextCountsByState { count state }
				}
			}
		} }
	}
`

// Overview is the PR metadata displayed alongside the diff.
type Overview struct {
	Title          string
	Body           string
	Author         User
	HeadRefName    string
	IsDraft        bool
	Additions      int
	Deletions      int
	Files          int `json:"-"`
	ReviewRequests OverviewList[ReviewRequest]
	LatestReviews  OverviewList[Reviewer]
	Commits        OverviewList[PRCommit]
}

type OverviewList[T any] struct {
	TotalCount int
	Nodes      []T
}

type ReviewRequest struct {
	RequestedReviewer struct {
		Login        string
		Slug         string
		Organization User
	}
}

type Reviewer struct {
	Author User
	State  string
}

type PRCommit struct {
	Commit struct {
		OID               string
		StatusCheckRollup *CheckSummary
	}
}

type CheckSummary struct {
	State    string
	Contexts CheckContexts
}

type CheckContexts struct {
	CheckRunCountsByState      []CheckCount
	StatusContextCountsByState []CheckCount
	TotalCount                 int
	Nodes                      []Check
	PageInfo                   struct {
		HasNextPage bool
		EndCursor   string
	}
}

// Check contains the fields of a GitHub check run or a commit status context.
type Check struct {
	ID, Name, Status, Conclusion, DetailsURL, Permalink string
	Context, State, TargetURL                           string
	IsRequired                                          bool
}

type CheckCount struct {
	State string
	Count int
}

// HeadChecks returns the rollup for the PR revision that was fetched.
func (pr PullRequest) HeadChecks() *CheckSummary {
	for _, node := range pr.Overview.Commits.Nodes {
		if node.Commit.OID == pr.Snapshot.Version.HeadRefOID {
			return node.Commit.StatusCheckRollup
		}
	}
	return nil
}

func (c Client) completeChecks(ctx context.Context, pr PullRequest) error {
	checks := pr.HeadChecks()
	if checks == nil || !checks.Contexts.PageInfo.HasNextPage {
		return nil
	}
	const query = `query($owner: String!, $repo: String!, $number: Int!, $head: GitObjectID!, $cursor: String!) {
		repository(owner: $owner, name: $repo) { object(oid: $head) { ... on Commit {
			statusCheckRollup { contexts(first: 100, after: $cursor) {` + checkContextFields + `} }
		} } }
	}`
	ref, head := pr.Snapshot.Ref, pr.Snapshot.Version.HeadRefOID
	info := checks.Contexts.PageInfo
	cursors := make(map[string]bool)
	for info.HasNextPage {
		if info.EndCursor == "" || cursors[info.EndCursor] {
			return fmt.Errorf("GitHub returned an incomplete list of CI checks")
		}
		cursors[info.EndCursor] = true
		out, err := c.api(ctx, nil, "graphql", "-f", "query="+query, "-f", "owner="+ref.Owner, "-f", "repo="+ref.Repo,
			"-F", "number="+strconv.Itoa(ref.Number), "-f", "head="+head, "-f", "cursor="+info.EndCursor)
		if err != nil {
			return err
		}
		var page struct {
			Data struct {
				Repository struct {
					Object struct{ StatusCheckRollup *CheckSummary }
				}
			}
			Errors []struct{ Message string }
		}
		if err := json.Unmarshal(out, &page); err != nil {
			return err
		}
		for _, problem := range page.Errors {
			return fmt.Errorf("GitHub GraphQL: %s", problem.Message)
		}
		rollup := page.Data.Repository.Object.StatusCheckRollup
		if rollup == nil {
			return fmt.Errorf("GitHub returned an incomplete list of CI checks")
		}
		checks.Contexts.Nodes = append(checks.Contexts.Nodes, rollup.Contexts.Nodes...)
		info = rollup.Contexts.PageInfo
	}
	if len(checks.Contexts.Nodes) != checks.Contexts.TotalCount {
		return fmt.Errorf("GitHub CI checks changed while loading the list")
	}
	seen := make(map[string]bool, len(checks.Contexts.Nodes))
	for _, check := range checks.Contexts.Nodes {
		if check.ID == "" || seen[check.ID] {
			return fmt.Errorf("GitHub CI checks changed while loading the list")
		}
		seen[check.ID] = true
	}
	return nil
}
