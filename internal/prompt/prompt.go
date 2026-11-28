// Package prompt renders the templated agent prompts emitted when a review
// finishes, following crit's hook naming, resolution order, and template
// variables (https://github.com/tomasz-tomczyk/crit).
package prompt

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/crittylabs/critty/v2/internal/config"
	"github.com/crittylabs/critty/v2/internal/xdg"
)

//go:embed stock/*.md
var stockFS embed.FS

// StockTemplates returns the embedded stock template file names and contents,
// for `critty install prompts` and staleness checking.
func StockTemplates() map[string][]byte {
	entries, err := stockFS.ReadDir("stock")
	if err != nil {
		return nil
	}
	out := make(map[string][]byte, len(entries))
	for _, e := range entries {
		if data, err := stockFS.ReadFile("stock/" + e.Name()); err == nil {
			out[e.Name()] = data
		}
	}
	return out
}

// Context carries the values exposed to finish templates.
type Context struct {
	ReviewPath        string
	SessionKey        string
	Mode              string // "diff" (git) or "files"
	InternalMode      string // "git", "diff", "files", or "plan"
	PlanSlug          string
	UnresolvedCount   int
	TotalCount        int
	FilesWithComments []string
	UnresolvedJSON    string
	CommentsJSON      string
	Approved          bool
	NextRoundCmd      string
}

// TemplateData returns the snake_case variable map, matching crit's names.
func (c Context) TemplateData() map[string]any {
	internalMode := c.InternalMode
	if internalMode == "" {
		if c.Mode == "diff" {
			internalMode = "git"
		} else {
			internalMode = "files"
		}
	}
	return map[string]any{
		"review_path":              c.ReviewPath,
		"session_key":              c.SessionKey,
		"mode":                     c.Mode,
		"internal_session_mode":    internalMode,
		"plan_slug":                c.PlanSlug,
		"unresolved_count":         c.UnresolvedCount,
		"total_count":              c.TotalCount,
		"files_with_comments":      c.FilesWithComments,
		"comments_unresolved_json": c.UnresolvedJSON,
		"comments_json":            c.CommentsJSON,
		"approved":                 c.Approved,
		"next_round_cmd":           c.NextRoundCmd,
		"comments_cmd":             fmt.Sprintf("critty comments --json --session %s", c.SessionKey),
		"comments_all_cmd":         fmt.Sprintf("critty comments --json --all --session %s", c.SessionKey),
	}
}

// HookForFinish names the hook that fires for a finish result.
func HookForFinish(approved bool) string {
	if approved {
		return "on_finish_approved"
	}
	return "on_finish_unresolved"
}

// RenderFinish resolves the active template and renders it with the round's data.
func RenderFinish(prompts map[string]config.PromptOverride, projectRoot string, ctx Context) (string, error) {
	hook := HookForFinish(ctx.Approved)
	text, source, err := resolveTemplateText(prompts, projectRoot, hook, ctx.Mode)
	if err == nil {
		text, err = render(text, ctx.TemplateData())
	}
	if err != nil {
		return "", fmt.Errorf("finish prompt %s (%s): %w", hook, source, err)
	}
	return strings.TrimRight(text, "\n"), nil
}

// CheckFinish tries both templates for the review mode with sample data.
func CheckFinish(prompts map[string]config.PromptOverride, projectRoot string, ctx Context) []error {
	ctx.TotalCount = 1
	ctx.CommentsJSON = `[{"id":"c_example","body":"Review this change."}]`
	nextRound := ctx.NextRoundCmd
	var problems []error
	for _, approved := range []bool{false, true} {
		ctx.Approved = approved
		ctx.NextRoundCmd = ""
		ctx.UnresolvedCount, ctx.FilesWithComments, ctx.UnresolvedJSON = 0, nil, ""
		if !approved {
			ctx.NextRoundCmd = nextRound
			ctx.UnresolvedCount, ctx.FilesWithComments, ctx.UnresolvedJSON = 1, []string{"example.md"}, ctx.CommentsJSON
		}
		if _, err := RenderFinish(prompts, projectRoot, ctx); err != nil {
			problems = append(problems, err)
		}
	}
	return problems
}

// resolveTemplateText applies crit's precedence: config prompts entry
// (mode-specific, then generic; project entries already win in the merged
// map), then project and global prompt directories, then the stock template.
// Project prompts take precedence over global prompts.
func resolveTemplateText(prompts map[string]config.PromptOverride, projectRoot, hook, mode string) (text, source string, err error) {
	for _, key := range []string{hook + ":" + mode, hook} {
		if override, ok := prompts[key]; ok {
			source := fmt.Sprintf("%s [prompts.%q]", override.Source, key)
			return loadTemplateValue(override.Value, projectRoot, source)
		}
	}

	names := []string{
		fmt.Sprintf("%s.%s.md", hook, mode),
		hook + ".md",
	}
	var dirs []string
	if projectRoot != "" {
		dirs = append(dirs, filepath.Join(projectRoot, ".critty", "prompts"))
	}
	dirs = append(dirs, filepath.Join(xdg.ConfigHome(), "prompts"))
	for _, dir := range dirs {
		for _, name := range names {
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if !os.IsNotExist(err) {
				return string(data), path, err
			}
		}
	}

	path := "stock/" + hook + ".md"
	data, err := stockFS.ReadFile(path)
	return string(data), path, err
}

// loadTemplateValue interprets crit's "inline:" and "file:" value forms.
func loadTemplateValue(v, projectRoot, source string) (string, string, error) {
	switch {
	case strings.HasPrefix(v, "inline:"):
		return strings.TrimPrefix(v, "inline:"), source, nil
	case strings.HasPrefix(v, "file:"):
		path := strings.TrimPrefix(v, "file:")
		if !filepath.IsAbs(path) && projectRoot != "" {
			path = filepath.Join(projectRoot, path)
		}
		data, err := os.ReadFile(path)
		return string(data), path + " via " + source, err
	default:
		return "", source, fmt.Errorf("prompt value must start with inline: or file:")
	}
}

func render(text string, data map[string]any) (string, error) {
	tmpl, err := template.New("prompt").Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	if err := checkFields(tmpl.Tree.Root, data, true); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
