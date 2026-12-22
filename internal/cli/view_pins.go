package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/crittylabs/critty/v4/internal/review"
)

var viewPinPaths []string

func addViewPinFlag(cmd *cobra.Command) {
	cmd.Flags().StringArrayVar(&viewPinPaths, "pin", nil, "pin a live file in Files (repeatable)")
}

func viewPins(mode *reviewMode) ([]review.AttachedDocument, error) {
	if len(viewPinPaths) == 0 {
		return nil, nil
	}
	if mode.code() || reviewDemo || storyPath != "" {
		return nil, fmt.Errorf("--pin requires a file or directory browser")
	}
	dir := mode.docPath
	if !mode.docDirectory {
		dir = filepath.Dir(dir)
	}
	seen := make(map[string]bool, len(viewPinPaths)+len(mode.documents))
	for _, doc := range mode.documents {
		seen[doc.Source] = true
	}
	var pins []review.AttachedDocument
	for _, pin := range viewPinPaths {
		path, err := resolveBrowserPin(dir, pin)
		if err != nil {
			return nil, err
		}
		if !seen[path] {
			pins = append(pins, review.AttachedDocument{Source: path})
			seen[path] = true
		}
	}
	return pins, nil
}

func resolveBrowserPin(dir, path string) (string, error) {
	if !filepath.IsAbs(path) {
		inTree := filepath.Join(dir, path)
		if _, err := os.Lstat(inTree); err == nil {
			path = inTree
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return "", fmt.Errorf("--pin: %w", err)
	}
	if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return "", fmt.Errorf("--pin requires a regular file: %s", path)
	}
	return abs, nil
}
