package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/git"
)

var reviewFocus string

const documentPositionHelp = "Use +LINE[:COLUMN] before or after a document path to open at a position."

func addFocusFlag(cmd *cobra.Command) {
	usage := "focus a reviewed file at an optional line and column: PATH[:LINE[:COLUMN]]"
	if cmd == viewCmd || cmd == rootCmd {
		usage = "focus PATH[:LINE[:COLUMN]] or expand a folder (absolute or relative to the working directory or DIR)"
	}
	cmd.Flags().StringVar(&reviewFocus, "focus", "", usage)
}

func parseFocus(value string) (path string, line, column int, err error) {
	path, lineText := splitFocusSuffix(value)
	if file, preceding := splitFocusSuffix(path); lineText != "" && preceding != "" {
		path = file
		column, err = strconv.Atoi(lineText)
		if err != nil || column < 1 {
			return "", 0, 0, fmt.Errorf("column number must be positive")
		}
		lineText = preceding
	}
	if lineText != "" {
		line, err = strconv.Atoi(lineText)
		if err != nil || line < 1 {
			return "", 0, 0, fmt.Errorf("line number must be positive")
		}
	}
	if path == "" {
		return "", 0, 0, fmt.Errorf("file path required")
	}
	return path, line, column, nil
}

func splitFocusSuffix(value string) (path, number string) {
	if i := strings.LastIndexByte(value, ':'); i >= 0 {
		if suffix := value[i+1:]; suffix != "" && strings.Trim(suffix, "+-0123456789") == "" {
			return value[:i], suffix
		}
	}
	return value, ""
}

func plusDocumentPosition(arg string) bool {
	position, ok := strings.CutPrefix(arg, "+")
	return ok && position != "" && strings.Trim(position, "0123456789:") == ""
}

func validateReviewInputArgs(cmd *cobra.Command, args []string) error {
	if len(args) != 2 || reviewDiff != "" || reviewCode || rootSession != "" {
		return cobra.MaximumNArgs(1)(cmd, args)
	}
	_, _, _, err := documentFocus(args)
	return err
}

func documentFocus(args []string) (path string, line, column int, err error) {
	switch len(args) {
	case 1:
		if _, err := os.Lstat(args[0]); err == nil {
			return args[0], 0, 0, nil
		}
		return parseFocus(args[0])
	case 2:
		first, second := plusDocumentPosition(args[0]), plusDocumentPosition(args[1])
		if first != second {
			path, position := args[0], args[1]
			if first {
				path, position = position, path
			}
			if path == "" {
				return "", 0, 0, fmt.Errorf("file path required")
			}
			lineText, columnText, hasColumn := strings.Cut(position[1:], ":")
			line, err = strconv.Atoi(lineText)
			if err != nil || line < 1 {
				return "", 0, 0, fmt.Errorf("line number must be positive")
			}
			if hasColumn {
				column, err = strconv.Atoi(columnText)
				if err != nil || column < 1 {
					return "", 0, 0, fmt.Errorf("column number must be positive")
				}
			}
			return path, line, column, nil
		}
	}
	return "", 0, 0, fmt.Errorf("expected one file and an optional +LINE[:COLUMN]")
}

func resolveFocus(mode *reviewMode) error {
	if reviewFocus == "" {
		return nil
	}
	if _, suffix := splitFocusSuffix(reviewFocus); suffix != "" {
		if err := resolveFocusLocation(mode, reviewFocus, 0, 0); err == nil {
			return nil
		}
	}
	path, line, column, err := parseFocus(reviewFocus)
	if err != nil {
		return err
	}
	return resolveFocusLocation(mode, path, line, column)
}

func resolveFocusLocation(mode *reviewMode, path string, line, column int) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	entryPath := func(name string) string {
		full, err := filepath.Abs(name)
		if err != nil {
			return ""
		}
		return filepath.Join(canonicalProjectDirectory(filepath.Dir(full)), filepath.Base(full))
	}
	entry := entryPath(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	match := func(candidate string) bool {
		full, err := filepath.Abs(candidate)
		if resolved, resolveErr := filepath.EvalSymlinks(full); resolveErr == nil {
			full = resolved
		}
		return err == nil && full == abs
	}
	for _, doc := range mode.documents {
		if doc.Removed || (path != doc.Path() && (doc.Source == "" || !match(doc.Source))) {
			continue
		}
		if line > 0 && !document.FromContent(doc.Path(), []byte(doc.Content)).HasLine(line) {
			return fmt.Errorf("focus line %d is not in the review: %s", line, path)
		}
		mode.focusPath, mode.focusLine, mode.focusColumn = doc.Path(), line, column
		if mode.docDirectory && !mode.tree {
			mode.focusPath = doc.Source
		}
		return nil
	}
	if mode.docDirectory {
		return resolveDirectoryFocus(mode, path, line, column)
	}
	var data []byte
	if !mode.code() {
		if !match(mode.docPath) && (mode.planFile == "" || !match(mode.planFile)) {
			return fmt.Errorf("focus file is not in the review: %s", path)
		}
		path = mode.docPath
		if line > 0 {
			if mode.planContent != nil {
				data = mode.planContent
			} else if mode.documentSnapshot != nil {
				data = []byte(mode.documentSnapshot.Content)
			} else {
				exists, err := document.FileHasLine(path, line)
				if err != nil {
					return err
				}
				if !exists {
					return fmt.Errorf("focus line %d is not in the review: %s", line, path)
				}
				mode.focusPath, mode.focusLine, mode.focusColumn = path, line, column
				return nil
			}
		}
	} else {
		found := false
		for _, file := range mode.files {
			if entryPath(file.Path) != entry {
				continue
			}
			found, path = true, file.Path
			if line == 0 {
				break
			}
			if file.IsBinary() || file.Status == git.StatusDeleted {
				return fmt.Errorf("focus line is unavailable in %s", path)
			}
			switch {
			case mode.patch != nil:
				file := mode.patch.File(path)
				doc := document.FromContent(path, []byte(file.Content))
				doc.Known = file.Known
				if !doc.HasLine(line) {
					return fmt.Errorf("focus line %d is not in the review: %s", line, path)
				}
				data = []byte(file.Content)
			case mode.source != nil:
				data, err = mode.source.TextContent(path, file.Textconv)
			case mode.staged:
				data, err = git.FileContentFromIndex(path)
			default:
				data, err = os.ReadFile(path)
			}
			break
		}
		if !found {
			for candidate, snapshot := range mode.historyFiles {
				if match(candidate) && (!snapshot.Partial || line == 0) {
					found, path, data = true, candidate, []byte(snapshot.Content)
					break
				}
			}
		}
		if !found {
			return fmt.Errorf("focus file is not in the review: %s", path)
		}
	}
	if err != nil {
		return err
	}
	if line > 0 && !document.FromContent(path, data).HasLine(line) {
		return fmt.Errorf("focus line %d is not in the review: %s", line, path)
	}
	mode.focusPath, mode.focusLine, mode.focusColumn = path, line, column
	return nil
}

func resolveDirectoryFocus(mode *reviewMode, path string, line, column int) error {
	dir, err := filepath.Abs(mode.docPath)
	if err != nil {
		return err
	}
	// Accept the same path the caller used to derive DIR.  A shorter
	// path such as a basename can also be relative to DIR.
	target, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(path) {
		rel, err := filepath.Rel(dir, target)
		_, statErr := os.Lstat(target)
		if err != nil || !filepath.IsLocal(rel) || os.IsNotExist(statErr) {
			target = filepath.Join(dir, path)
		}
	}
	rel, err := filepath.Rel(dir, target)
	if err != nil || !filepath.IsLocal(rel) {
		// The caller and the viewer may use different aliases for the same
		// directory.  Keep the tree's spelling when revealing the target.
		rel, err = filepath.Rel(canonicalProjectDirectory(dir), canonicalProjectDirectory(target))
	}
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("focus file is outside the selected directory: %s", path)
	}
	path = filepath.Join(dir, rel)
	directory, err := validateDocumentPath(path, line)
	if err != nil {
		return err
	}
	if directory {
		mode.focusDir = path
	} else {
		mode.focusPath, mode.focusLine, mode.focusColumn = path, line, column
	}
	return nil
}

func validateDocumentPath(path string, line int) (directory bool, err error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, fmt.Errorf("file not found: %s", path)
	}
	if err != nil {
		return false, err
	}
	if info.IsDir() {
		if line > 0 {
			return false, fmt.Errorf("a directory has no line or column: %s", path)
		}
		return true, nil
	}
	if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return false, fmt.Errorf("not a regular file: %s", path)
	}
	if line > 0 {
		exists, err := document.FileHasLine(path, line)
		if err != nil {
			return false, err
		}
		if !exists {
			return false, fmt.Errorf("focus line %d is not in the review: %s", line, path)
		}
	}
	return false, nil
}
