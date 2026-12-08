package cli

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/crittylabs/critty/v2/internal/github"
	"github.com/crittylabs/critty/v2/internal/review"
)

const ciOverviewID = "github-ci-overview"

type ciFrontmatter struct {
	URL     string    `yaml:"url"`
	HeadSHA string    `yaml:"head_sha"`
	State   string    `yaml:"state,omitempty"`
	Checks  []ciCheck `yaml:"checks,omitempty"`
}

type ciCheck struct {
	Name     string `yaml:"name"`
	State    string `yaml:"state"`
	Required bool   `yaml:"required,omitempty"`
	URL      string `yaml:"url,omitempty"`
}

func newCIOverview(pr github.PullRequest) (review.AttachedDocument, error) {
	metadata := ciFrontmatter{
		URL:     pr.Snapshot.Ref.URL() + "/checks",
		HeadSHA: pr.Snapshot.Version.HeadRefOID,
	}
	if rollup := pr.HeadChecks(); rollup != nil {
		metadata.State = strings.ToLower(rollup.State)
		for _, check := range rollup.Contexts.Nodes {
			if check.Name == "" && check.Context == "" {
				continue
			}
			metadata.Checks = append(metadata.Checks, ciCheck{
				Name:     firstNonempty(check.Name, check.Context),
				State:    strings.ToLower(firstNonempty(check.Conclusion, check.Status, check.State)),
				Required: check.IsRequired,
				URL:      firstNonempty(check.DetailsURL, check.TargetURL, check.Permalink),
			})
		}
	}
	data, err := yaml.Marshal(metadata)
	if err != nil {
		return review.AttachedDocument{}, fmt.Errorf("encoding CI overview frontmatter: %w", err)
	}
	content := "---\n" + string(data) + "---\n\n# CI checks\n"
	if len(metadata.Checks) == 0 {
		content += "\nGitHub reported no checks for this revision.\n"
	}
	return review.SnapshotDocument(ciOverviewID, review.GitHubCIOverviewName, content), nil
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
