package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// Ripgrep deliberately omits symlinks. Inventory their names separately,
// without walking into directory links or opening their targets.
func (files *browserRGFiles) readSymlinks(ctx context.Context) {
	type ignoreRules [2][]gitignore.Pattern // .rgignore takes precedence over .ignore
	load := func(dir string, rules ignoreRules) ignoreRules {
		domain := strings.Split(filepath.ToSlash(dir), "/")
		for i, name := range []string{".ignore", ".rgignore"} {
			path := filepath.Join(dir, name)
			if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			for line := range strings.Lines(string(data)) {
				line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
				if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
					rules[i] = append(rules[i], gitignore.ParsePattern(line, domain))
				}
			}
		}
		return rules
	}
	ignored := func(path string, directory bool, rules ignoreRules) bool {
		parts := strings.Split(filepath.ToSlash(path), "/")
		for i := len(rules) - 1; i >= 0; i-- {
			for j := len(rules[i]) - 1; j >= 0; j-- {
				if match := rules[i][j].Match(parts, directory); match != gitignore.NoMatch {
					return match == gitignore.Exclude
				}
			}
		}
		return false
	}
	var parents []string
	for dir := filepath.Dir(files.root); ; dir = filepath.Dir(dir) {
		parents = append(parents, dir)
		if dir == filepath.Dir(dir) {
			break
		}
	}
	var rules ignoreRules
	for i := len(parents) - 1; i >= 0; i-- {
		rules = load(parents[i], rules)
	}
	var walk func(string, ignoreRules)
	walk = func(dir string, rules ignoreRules) {
		if ctx.Err() != nil {
			return
		}
		if !files.independent && dir != files.root && hasGitMarker(dir) {
			// The nested worktree uses Git's own visibility rules when opened.
			scope := projectScope{root: dir, hidden: true, git: true}
			_ = scope.gitFiles(ctx, func(path string, info os.FileInfo) error {
				if info.Mode()&os.ModeSymlink != 0 {
					files.addPath(filepath.Join(dir, path))
				}
				return nil
			})
			return
		}
		rules = load(dir, rules)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return
			}
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			if entry.Name() == ".git" || ignored(path, entry.IsDir(), rules) {
				continue
			}
			if entry.Type()&os.ModeSymlink != 0 {
				files.addPath(path)
			} else if entry.IsDir() {
				walk(path, rules)
			}
		}
	}
	walk(files.root, rules)
}
