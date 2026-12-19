package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/searchhistory"
)

var reviewTopic string
var reviewProjectName string
var headerCommands []*cobra.Command

func addHeaderFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&reviewTopic, "topic", "", "header topic (defaults to the Git review branch; empty hides topic and branch labels)")
	cmd.Flags().StringVar(&reviewProjectName, "project", "", "header project name (defaults to the repository or directory name; empty hides it)")
	headerCommands = append(headerCommands, cmd)
}

func headerFlagSpecified(name string) bool {
	for _, cmd := range headerCommands {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

func reviewProjectLabel(root string, sess *review.Session) string {
	if sess.Meta.Project != nil {
		return *sess.Meta.Project
	}
	return reviewProject(root)
}

func applyHeaderFlags(sess *review.Session) {
	if headerFlagSpecified("topic") {
		topic := reviewTopic
		sess.Meta.Topic = &topic
	}
	if headerFlagSpecified("project") {
		project := reviewProjectName
		sess.Meta.Project = &project
	}
}

func reviewProject(root string) string {
	if project := reviewGitProject(root); project != "" {
		return project
	}
	if root == "" {
		return ""
	}
	return filepath.Base(root)
}

func reviewGitProject(root string) string {
	if common := reviewGitCommonDir(root); common != "" {
		return gitProjectName(common)
	}
	return ""
}

func reviewGitCommonDir(root string) string {
	cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	cmd.Dir = root
	if out, err := cmd.Output(); err == nil {
		common := strings.TrimSpace(string(out))
		if path, err := filepath.EvalSymlinks(common); err == nil {
			return path
		}
		return common
	}
	return ""
}

// searchHistoryStore identifies the project as `critty sessions` does, so
// worktrees of one repository share saved search queries.
func searchHistoryStore(root string, sess *review.Session) *searchhistory.Store {
	common := ""
	if gitRoot, _ := config.ProjectMarker(root, nil); gitRoot {
		if sess != nil {
			common = sess.Meta.GitCommonDir
		}
		if common == "" {
			common = reviewGitCommonDir(root)
		}
	}
	if common != "" {
		return searchhistory.Open("git:" + common)
	}
	if root == "" {
		if cwd, err := os.Getwd(); err == nil {
			root = cwd
		}
	}
	if root == "" {
		return nil
	}
	return searchhistory.Open("directory:" + canonicalProjectDirectory(root))
}

func gitProjectName(common string) string {
	if filepath.Base(common) == ".git" {
		return filepath.Base(filepath.Dir(common))
	}
	return strings.TrimSuffix(filepath.Base(common), ".git")
}

func reviewTopicLabel(sess *review.Session, mode *reviewMode) string {
	if sess.Meta.Topic != nil {
		return *sess.Meta.Topic
	}
	if !mode.code() || mode.patch != nil {
		return ""
	}
	if mode.source != nil && mode.source.Scope == "range" {
		_, head, _ := strings.Cut(mode.source.Range, "..")
		head = strings.TrimPrefix(head, ".")
		if head != "" && head != "HEAD" {
			return head
		}
	}
	if sess.Meta.Branch == "HEAD" {
		return ""
	}
	return sess.Meta.Branch
}
