package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	for _, path := range []string{".git", "src", "nested/.project"} {
		if err := os.MkdirAll(filepath.Join(project, path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	resolve := func(path string) string {
		t.Helper()
		root, err := TrustRoot(filepath.Join(project, path), []string{".project"})
		if err != nil {
			t.Fatal(err)
		}
		return root
	}
	check := func(path string, want TrustStatus) {
		t.Helper()
		if got, err := ProjectTrust(resolve(path)); err != nil || got != want {
			t.Fatalf("%s: %s, %v, want %s", path, got, err, want)
		}
	}
	check("src", Unknown)
	if err := SetProjectTrust(resolve("."), Trusted); err != nil {
		t.Fatal(err)
	}
	check("src", Trusted)
	check("nested", Unknown)
	if err := os.Symlink(project, filepath.Join(project, "alias")); err != nil {
		t.Fatal(err)
	}
	check("alias", Trusted)
	if err := SetProjectTrust(resolve("alias"), Untrusted); err != nil {
		t.Fatal(err)
	}
	check(".", Untrusted)
	if _, err := os.Stat(GlobalPath()); !os.IsNotExist(err) {
		t.Fatal("trust touched the global config")
	}
}

func TestLoadTrustRootIgnoresProjectConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "work")
	sub := filepath.Join(dir, "source")
	writeConfig(t, filepath.Join(dir, ".project"), "")
	writeConfig(t, filepath.Join(sub, ".other"), "")
	writeConfig(t, filepath.Join(sub, ".critty.toml"), "invalid [")
	writeConfig(t, filepath.Join(filepath.Dir(GlobalPath()), "config.d", "markers.toml"), `root_markers = [".project"]`)
	root, err := LoadTrustRoot(sub)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil || root != want {
		t.Fatalf("root = %q, want %q: %v", root, want, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(GlobalPath()), "trust")); !os.IsNotExist(err) {
		t.Fatal("root lookup created trust storage")
	}
}

func TestProjectTrustInvalidRecord(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := TrustRoot(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetProjectTrust(root, Unknown); err == nil {
		t.Fatal("saved an invalid decision")
	}
	path, err := trustPath(root)
	if err != nil {
		t.Fatal(err)
	}
	writeConfig(t, path, "trusted\ninvalid\n")
	if status, err := ProjectTrust(root); err == nil || status != Unknown {
		t.Fatalf("invalid record returned %s, %v", status, err)
	}
}
