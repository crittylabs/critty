package config

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ProjectDirectory describes the project containing a directory.  Root is
// empty when no project is marked outside a Git worktree.
type ProjectDirectory struct {
	Root        string
	Git         bool
	Independent bool // a directory without tracked files inside a worktree
}

// LocateProject finds the nearest marker, stopping at the first tracked
// ancestor when starting in a directory that has no tracked files.
func LocateProject(dir string, markers []string) (ProjectDirectory, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ProjectDirectory{}, err
	}
	home, _ := os.UserHomeDir()
	var marker, worktree string
	for path := dir; ; path = filepath.Dir(path) {
		git, marked, err := projectMarker(path, markers)
		if err != nil {
			return ProjectDirectory{}, err
		}
		if marker == "" && marked {
			marker = path
		}
		if git {
			worktree = path
			break
		}
		if path == home || path == filepath.Dir(path) {
			break
		}
	}
	if worktree == "" {
		return ProjectDirectory{Root: marker}, nil
	}
	if dir == worktree {
		return ProjectDirectory{Root: worktree, Git: true}, nil
	}
	tracked, err := trackedDirectory(dir)
	if err != nil {
		// A .git marker can exist without a usable Git installation or index.
		// Retain marker discovery in those cases, as outside a worktree.
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, errNotWorktree) {
			return ProjectDirectory{Root: marker, Git: true}, nil
		}
		return ProjectDirectory{}, err
	}
	if tracked {
		return ProjectDirectory{Root: marker, Git: true}, nil
	}
	// A directory with no tracked descendants cannot have a tracked
	// descendant directory. Checking the nearest marker therefore also
	// checks whether a tracked ancestor separates it from the starting point.
	if marker != dir && marker != worktree {
		tracked, err = trackedDirectory(marker)
		if err != nil {
			return ProjectDirectory{}, err
		}
		if !tracked {
			return ProjectDirectory{Root: marker, Independent: true}, nil
		}
	}
	return ProjectDirectory{Root: dir, Independent: true}, nil
}

// ProjectMarker checks the built-in project markers and configured names.
func ProjectMarker(dir string, markers []string) (git, marked bool) {
	git, marked, _ = projectMarker(dir, markers)
	return
}

func projectMarker(dir string, markers []string) (git, marked bool, err error) {
	for _, name := range append([]string{".git", ".obsidian"}, markers...) {
		info, err := os.Stat(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false, false, err
		}
		if info.IsDir() || name != ".obsidian" && info.Mode().IsRegular() {
			return name == ".git", true, nil
		}
	}
	return false, false, nil
}

var errNotWorktree = errors.New("not a Git worktree")

func trackedDirectory(dir string) (bool, error) {
	// Inspect only the index. Disable fsmonitor before trusting the project.
	cmd := exec.Command("git", "-c", "core.fsmonitor=false", "ls-files", "--cached", "-z", "--", ".")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && (strings.HasPrefix(string(exit.Stderr), "fatal: not a git repository") ||
			strings.HasPrefix(string(exit.Stderr), "fatal: this operation must be run in a work tree")) {
			return false, errNotWorktree
		}
		return false, fmt.Errorf("checking tracked files in %s: %w", dir, err)
	}
	return len(out) != 0, nil
}
