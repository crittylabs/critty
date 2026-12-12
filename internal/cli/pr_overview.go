package cli

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"go.yaml.in/yaml/v4"

	"github.com/crittylabs/critty/v3/internal/github"
	"github.com/crittylabs/critty/v3/internal/review"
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
	fmt.Fprintf(&content, "---\n\n# %s\n", prMarkdownText(title, overview.Body))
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

var prTitleParser = parser.New(parser.WithExtensions(extension.NewStrikethroughParser()))

// Render plain GitHub metadata safely within the Markdown body.
func prMarkdownText(value, description string) string {
	var escaped strings.Builder
	value = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' {
			return ' '
		}
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, value))
	// Keep plain titles verbatim, including bracketed ticket numbers. A link
	// reference in the PR description can give a title label a destination.
	if strings.Count(value, "$") < 2 {
		input := "# " + value
		if strings.Contains(value, "[") && strings.Contains(description, "]:") {
			input += "\n\n" + description
		}
		source := []byte(input)
		heading, ok := prTitleParser.Parse(source).FirstChild().(*ast.Heading)
		if ok {
			var plain strings.Builder
			for node := heading.FirstChild(); node != nil; node = node.NextSibling() {
				literal, ok := node.(*ast.Text)
				if !ok {
					break
				}
				plain.WriteString(literal.Value.Value(source))
			}
			if plain.String() == value {
				return value
			}
		}
	}
	// An ATX heading treats a final, space-delimited run of hashes as a closing marker.
	hashes := len(strings.TrimRight(value, "#"))
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for i, r := range value {
		prev, _ := utf8.DecodeLastRuneInString(value[:i])
		next, _ := utf8.DecodeRuneInString(value[i+utf8.RuneLen(r):])
		if strings.ContainsRune("\\`[*<$~", r) || r == '&' && (word(next) || next == '#') ||
			r == '_' && !(word(prev) && word(next)) ||
			r == '#' && i == hashes && (i == 0 || unicode.IsSpace(prev)) {
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
	}
	return escaped.String()
}
