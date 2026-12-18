package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v4/internal/review"
)

var attachmentPaths []string
var storyPath string
var clearAttachments bool
var resultPath string
var summaryPath string
var answersMode, noAnswersMode bool

func addAttachmentFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&resultPath, "result", "", "Save the self-contained form result as JSON")
	cmd.Flags().StringVar(&summaryPath, "summary", "", "Save verdict, all threads, and attachment identities as JSON")
	addDocumentInputFlags(cmd)
	cmd.Flags().BoolVar(&clearAttachments, "clear-attachments", false, "remove all attached documents from a saved review")
	cmd.Flags().BoolVar(&answersMode, "answers", false, "label Comment as Confirm answers for rounds that collect form answers")
	cmd.Flags().BoolVar(&noAnswersMode, "no-answers", false, "restore the Comment label after --answers")
}

func addDocumentInputFlags(cmd *cobra.Command) {
	usage := "Attach a text document or supported image before the review (repeatable)"
	if cmd == rootCmd || cmd == viewCmd {
		usage = "Attach a document or image, or pin it in a directory view (repeatable)"
	}
	cmd.Flags().StringArrayVar(&attachmentPaths, "attachment", nil, usage)
	addStoryFlag(cmd)
}

func addStoryFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&storyPath, "story", "", "Attach a Markdown walkthrough and show it beside the diff")
}

func prepareDocuments(mode *reviewMode) error {
	if mode.documentsPrepared {
		return nil
	}
	if len(attachmentPaths) > 0 && clearAttachments {
		return fmt.Errorf("--attachment cannot be combined with --clear-attachments")
	}
	if storyPath != "" && clearAttachments {
		return fmt.Errorf("--story cannot be combined with --clear-attachments")
	}
	if answersMode && noAnswersMode {
		return fmt.Errorf("--answers cannot be combined with --no-answers")
	}
	if clearAttachments && mode.sessionKey == "" {
		return fmt.Errorf("--clear-attachments requires a saved review session")
	}
	if len(attachmentPaths) == 0 && storyPath == "" && !clearAttachments {
		mode.documentsPrepared = true
		return nil
	}
	paths := attachmentPaths
	if storyPath != "" {
		paths = append([]string{storyPath}, attachmentPaths...)
	}
	docs, err := review.ReadAttachedDocuments(paths)
	if err != nil {
		return err
	}
	if storyPath != "" {
		if docs[0].Image != "" || strings.TrimSpace(docs[0].Content) == "" {
			return fmt.Errorf("--story requires a nonempty Markdown document")
		}
		docs[0].Story = true
	}
	var overviews []review.AttachedDocument
	for _, previous := range mode.documents {
		if previous.Removed {
			continue
		}
		switch {
		case previous.ID == prOverviewID || previous.ID == ciOverviewID || previous.ID == prDraftChangesID:
			overviews = append(overviews, previous)
		case storyPath != "" && len(attachmentPaths) == 0 && !previous.Story && previous.ID != docs[0].ID:
			docs = append(docs, previous)
		}
	}
	mode.documents, mode.replaceDocuments = append(overviews, docs...), true
	mode.documentsPrepared = true
	return nil
}

func validateResultPath(mode *reviewMode, sess *review.Session) error {
	if resultPath == "" {
		return nil
	}
	hasForms := false
	var paths []string
	for _, d := range mode.documents {
		items, err := review.ParseDocumentForm(d)
		if err != nil {
			return err
		}
		hasForms = hasForms || len(items) > 0
		paths = append(paths, d.Source)
	}
	if !hasForms {
		return fmt.Errorf("--result requires an interactive attachment form")
	}
	return validateExportPath(resultPath, "--result", mode, sess, paths)
}

func exportPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}
	if parent, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(parent, filepath.Base(path))
	}
	return path, nil
}

func validateExportPath(target, flag string, mode *reviewMode, sess *review.Session, paths []string) error {
	path, err := exportPath(target)
	if err != nil {
		return err
	}
	dir, err := exportPath(sess.Dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(dir, path)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s must be outside the review session directory", flag)
	}
	if mode.tree {
		root, err := exportPath(sess.Meta.WorkingDirectory())
		if err != nil {
			return err
		}
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				return fmt.Errorf("%s would overwrite a path in the review tree: %s", flag, target)
			}
		}
	}
	paths = append(paths, mode.docPath)
	for _, file := range mode.files {
		paths = append(paths, file.Path)
	}
	for _, target := range paths {
		if target == "" {
			continue
		}
		abs, err := exportPath(target)
		if err != nil {
			return err
		}
		if abs == path {
			return fmt.Errorf("%s would overwrite reviewed input: %s", flag, target)
		}
	}
	return nil
}
