package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// The CLI enters this directory before launching any probe, including
// helpers started by renderers, terminal detection and the pager.
func enterDoctorDirectory(cwd string) (func() error, error) {
	base, err := filepath.Abs(os.TempDir())
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(base, "critty-doctor-")
	if err != nil {
		return nil, err
	}
	path := os.Getenv("PATH")
	pwd, hadPWD := os.LookupEnv("PWD")
	restore := func() error {
		err := os.Chdir(cwd)
		if hadPWD {
			err = errors.Join(err, os.Setenv("PWD", pwd))
		} else {
			err = errors.Join(err, os.Unsetenv("PWD"))
		}
		return errors.Join(err, os.Setenv("PATH", path), os.RemoveAll(dir))
	}
	safePath := doctorPath(path, cwd)
	if err := os.Chdir(dir); err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	if err := errors.Join(os.Setenv("PWD", dir), os.Setenv("PATH", safePath)); err != nil {
		return nil, errors.Join(err, restore())
	}
	return restore, nil
}

// A shell test can search relative PATH entries even when exec.LookPath
// would reject them.  Also exclude bins inside the current checkout.
func doctorPath(path, cwd string) string {
	root, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		root = cwd
	}
	home, _ := os.UserHomeDir()
	home, _ = filepath.EvalSymlinks(home)
	for parent := root; parent != home && parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
		if _, err := os.Lstat(filepath.Join(parent, ".git")); err == nil {
			root = parent
			break
		}
	}
	var dirs []string
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		if root != home && root != filepath.Dir(root) {
			if rel, err := filepath.Rel(root, resolved); err == nil && filepath.IsLocal(rel) {
				continue
			}
		}
		dirs = append(dirs, dir)
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}
