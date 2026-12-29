package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type projectScope struct {
	root, glob                       string
	git, independent, includeIgnored bool
	labels                           []string
	binaryFiles                      *searchBinaryCache
}

// Check only files that produced hits, using the same first page as the viewer.
type projectViewableFiles map[string]bool

func (files projectViewableFiles) allows(scope projectScope, path string) bool {
	if allowed, ok := files[path]; ok {
		return allowed
	}
	_, _, unsupported, err := readViewPageWithCache(filepath.Join(scope.root, path), nil, scope.binaryFiles)
	allowed := err == nil && !unsupported
	files[path] = allowed
	return allowed
}

// Explicit file arguments bypass ripgrep's type filters.
func rgTypePatterns(ctx context.Context, labels []string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "rg", "--no-config", "--type-list").Output()
	if err != nil {
		return nil, err
	}
	var patterns []string
	for line := range strings.Lines(string(out)) {
		name, globs, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if ok && slices.Contains(labels, name) {
			patterns = append(patterns, strings.Split(globs, ", ")...)
		}
	}
	return patterns, nil
}

func (s projectScope) batches(ctx context.Context, rg bool, search func([]string) error) error {
	var patterns []string
	if rg && len(s.labels) > 0 {
		var err error
		patterns, err = rgTypePatterns(ctx, s.labels)
		if err != nil {
			return err
		}
	} else if !rg {
		patterns = grepTypePatterns(s.labels)
	}
	var files []string
	size := 0
	add := func(path string) error {
		if imagePath(path) || !projectGlobMatches(s.glob, path) {
			return nil
		}
		if len(s.labels) > 0 && !slices.ContainsFunc(patterns, func(p string) bool {
			ok, _ := filepath.Match(p, filepath.Base(path))
			return ok
		}) {
			return nil
		}
		if s.binaryFiles.contains(filepath.Join(s.root, path)) {
			return nil
		}
		files = append(files, "./"+path)
		size += len(path) + 3
		if size >= 64*1024 || len(files) >= 512 {
			err := search(files)
			files, size = files[:0], 0
			return err
		}
		return nil
	}
	var err error
	if s.git {
		err = s.gitFiles(ctx, func(path string, info fs.FileInfo) error {
			if info.Mode().IsRegular() {
				return add(path)
			}
			return nil
		})
	} else {
		err = filepath.WalkDir(s.root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil || path == s.root {
				return ctx.Err()
			}
			if projectExcludedName(entry.Name()) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(s.root, path)
			if err != nil {
				return err
			}
			return add(rel)
		})
	}
	if err == nil && len(files) > 0 {
		err = search(files)
	}
	return err
}

func projectExcludedName(name string) bool {
	return name == ".git"
}

func (s projectScope) gitFiles(ctx context.Context, visit func(string, fs.FileInfo) error) error {
	args := []string{"ls-files", "-z", "--cached", "--others"}
	if !s.includeIgnored {
		args = append(args, "--exclude-standard")
	}
	cmd := exec.CommandContext(ctx, "git", append(args, "--")...)
	cmd.Dir = s.root
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git ls-files: %w", err)
	}
	paths := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	slices.Sort(paths)
	dirs := make(map[string]bool)
nextPath:
	for _, path := range slices.Compact(paths) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if path == "" {
			continue
		}
		path = strings.TrimSuffix(path, "/")
		// A tracked directory may have been replaced by a symlink or file.
		for rest := path; ; {
			part, tail, more := strings.Cut(rest, "/")
			if projectExcludedName(part) {
				continue nextPath
			}
			if !more {
				break
			}
			rest = tail
			dir := path[:len(path)-len(rest)-1]
			ok, known := dirs[dir]
			if !known {
				info, err := os.Lstat(filepath.Join(s.root, dir))
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return err
				}
				ok = err == nil && info.IsDir()
				dirs[dir] = ok
			}
			if !ok {
				continue nextPath
			}
		}
		info, err := os.Lstat(filepath.Join(s.root, path))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := visit(path, info); err != nil {
			return err
		}
	}
	return nil
}
