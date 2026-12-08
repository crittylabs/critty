package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/util"
	"go.yaml.in/yaml/v3"

	"github.com/crittylabs/critty/v2/internal/github"
	"github.com/crittylabs/critty/v2/internal/review"
)

const prOverviewID = "github-pr-overview"

type prFrontmatter struct {
	URL                string            `yaml:"url"`
	Title              string            `yaml:"title"`
	Number             int               `yaml:"number"`
	State              string            `yaml:"state"`
	Author             string            `yaml:"author,omitempty"`
	Base               string            `yaml:"base"`
	Head               string            `yaml:"head,omitempty"`
	HeadSHA            string            `yaml:"head_sha"`
	Changes            prChanges         `yaml:"changes,flow"`
	RequestedReviewers []string          `yaml:"requested_reviewers,omitempty,flow"`
	MoreRequested      int               `yaml:"more_requested_reviewers,omitempty"`
	LatestReviews      map[string]string `yaml:"latest_reviews,omitempty,flow"`
	MoreReviews        int               `yaml:"more_reviews,omitempty"`
	Checks             yaml.Node         `yaml:"checks,omitempty"`
}

type prChanges struct {
	Files     int `yaml:"files"`
	Additions int `yaml:"additions"`
	Deletions int `yaml:"deletions"`
	Commits   int `yaml:"commits"`
}

func newPROverview(pr github.PullRequest) (review.AttachedDocument, error) {
	ref, version, overview := pr.Snapshot.Ref, pr.Snapshot.Version, pr.Overview
	state := strings.ToLower(version.State)
	if overview.IsDraft {
		state = "draft"
	}
	requested, reviews := prReviewers(overview)
	checks, err := prChecks(pr.HeadChecks())
	if err != nil {
		return review.AttachedDocument{}, err
	}
	author := ""
	if overview.Author.Login != "" {
		author = "@" + overview.Author.Login
	}
	metadata, err := yaml.Marshal(prFrontmatter{
		URL: ref.URL(), Title: overview.Title, Number: ref.Number, State: state, Author: author,
		Base: version.BaseRefName, Head: overview.HeadRefName, HeadSHA: version.HeadRefOID,
		Changes:            prChanges{overview.Files, overview.Additions, overview.Deletions, overview.Commits.TotalCount},
		RequestedReviewers: requested, MoreRequested: max(0, overview.ReviewRequests.TotalCount-len(requested)),
		LatestReviews: reviews, MoreReviews: max(0, overview.LatestReviews.TotalCount-len(reviews)),
		Checks: checks,
	})
	if err != nil {
		return review.AttachedDocument{}, fmt.Errorf("encoding PR overview frontmatter: %w", err)
	}
	var content strings.Builder
	content.WriteString("---\n")
	content.Write(metadata)
	title := overview.Title
	if title == "" {
		title = fmt.Sprintf("PR #%d", ref.Number)
	}
	fmt.Fprintf(&content, "---\n\n# %s\n", prMarkdownText(title))
	if strings.TrimSpace(overview.Body) != "" {
		content.WriteString("\n")
		content.WriteString(overview.Body)
		if !strings.HasSuffix(overview.Body, "\n") {
			content.WriteByte('\n')
		}
	}
	return review.SnapshotDocument(prOverviewID, review.GitHubOverviewName, content.String()), nil
}

func prReviewers(overview github.Overview) ([]string, map[string]string) {
	requested := make([]string, 0, len(overview.ReviewRequests.Nodes))
	for _, node := range overview.ReviewRequests.Nodes {
		reviewer := node.RequestedReviewer
		switch {
		case reviewer.Login != "":
			requested = append(requested, "@"+reviewer.Login)
		case reviewer.Slug != "" && reviewer.Organization.Login != "":
			requested = append(requested, "@"+reviewer.Organization.Login+"/"+reviewer.Slug)
		}
	}
	submitted := make(map[string]string, len(overview.LatestReviews.Nodes))
	for _, reviewer := range overview.LatestReviews.Nodes {
		if reviewer.Author.Login != "" {
			submitted["@"+reviewer.Author.Login] = strings.ToLower(reviewer.State)
		}
	}
	return requested, submitted
}

func prChecks(checks *github.CheckSummary) (yaml.Node, error) {
	if checks == nil {
		return yaml.Node{}, nil
	}
	counts := make(map[string]int)
	for _, count := range slices.Concat(checks.Contexts.CheckRunCountsByState, checks.Contexts.StatusContextCountsByState) {
		if count.Count > 0 {
			counts[strings.ToLower(count.State)] += count.Count
		}
	}
	var rollup yaml.Node
	if err := rollup.Encode(counts); err != nil {
		return yaml.Node{}, fmt.Errorf("encoding GitHub check counts: %w", err)
	}
	rollup.Content = append([]*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "state"},
		{Kind: yaml.ScalarNode, Value: strings.ToLower(checks.State)},
	}, rollup.Content...)
	rollup.Style = yaml.FlowStyle
	return rollup, nil
}

// Render plain GitHub metadata safely within the Markdown body.
func prMarkdownText(value string) string {
	var escaped strings.Builder
	for _, r := range value {
		switch {
		case r == '\n' || r == '\r':
			escaped.WriteByte(' ')
			continue
		case r < 32 || r == 127:
			continue
		case r < 128 && util.IsPunct(byte(r)):
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
	}
	return escaped.String()
}
