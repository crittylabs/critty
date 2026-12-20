package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProjectDirectoryInWorktree(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	for _, name := range []string{"component/src/tracked.go", "component/.project", "component/src/note.md", "component/scratch/deep/note.md", "component/vault/.obsidian/config", "component/vault/notes/note.md", "scratch/nested/note.md"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "component/src/tracked.go")
	for _, tc := range []struct {
		dir, want        string
		git, independent bool
	}{
		{dir: ".", want: ".", git: true},
		{dir: "component", want: "component", git: true},
		{dir: "component/src", want: "component", git: true},
		{dir: "component/scratch", want: "component/scratch", independent: true},
		{dir: "component/scratch/deep", want: "component/scratch/deep", independent: true},
		{dir: "component/vault/notes", want: "component/vault", independent: true},
		{dir: "scratch/nested", want: "scratch/nested", independent: true},
	} {
		t.Run(tc.dir, func(t *testing.T) {
			dir, want := filepath.Join(root, tc.dir), filepath.Join(root, tc.want)
			project, err := LocateProject(dir, []string{".project"})
			if err != nil || project.Root != want || project.Git != tc.git || project.Independent != tc.independent {
				t.Fatalf("project = %+v, error = %v, want root %q, Git %v, independent %v", project, err, want, tc.git, tc.independent)
			}
			physical, err := filepath.EvalSymlinks(want)
			if err != nil {
				t.Fatal(err)
			}
			if trust, err := TrustRoot(dir, []string{".project"}); err != nil || trust != physical {
				t.Fatalf("trust root = %q, %v, want %q", trust, err, physical)
			}
		})
	}
}

func TestProjectDirectoryLinkedWorktreeAndReviewRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.Mkdir(filepath.Join(root, "component"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "component", "tracked.md"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "component/tracked.md")
	run("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Initial")
	linked := filepath.Join(t.TempDir(), "linked")
	run("worktree", "add", "-qb", "fixture", linked)
	linked, err := filepath.EvalSymlinks(linked)
	if err != nil {
		t.Fatal(err)
	}
	component := filepath.Join(linked, "component")
	scratch := filepath.Join(component, "scratch")
	if err := os.Mkdir(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, GlobalPath(), `root_markers = [".project"]`)
	if err := os.WriteFile(filepath.Join(component, ".project"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ dir, want string }{{component, component}, {scratch, scratch}} {
		cfg, err := LoadForDirectoryWithTrust(tc.dir, Unknown)
		if err != nil || cfg.ProjectRoot != tc.want || cfg.TrustRoot != tc.want {
			t.Fatalf("document project = %+v, error = %v, want %q", cfg, err, tc.want)
		}
	}
	t.Chdir(component)
	cfg, err := LoadCurrent()
	if err != nil || cfg.ProjectRoot != linked || cfg.TrustRoot != linked {
		t.Fatalf("Git review project = %+v, error = %v, want %q", cfg, err, linked)
	}
}
