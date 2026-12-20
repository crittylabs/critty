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

func TestProcessProjectTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := TrustRoot(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := TrustRoot(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, saved := range []TrustStatus{Unknown, Untrusted} {
		if saved == Untrusted {
			if err := SetProjectTrust(root, saved); err != nil {
				t.Fatal(err)
			}
		}
		if err := SetProjectTrustForProcess(root, Trusted); err != nil {
			t.Fatal(err)
		}
		if decision, err := LookupProjectTrust(root); err != nil || decision.Status != Trusted || decision.Source != "session" {
			t.Fatalf("temporary decision: %+v, %v", decision, err)
		}
		if status, err := recordedTrust(root); err != nil || status != saved {
			t.Fatalf("saved decision = %s, %v; want %s", status, err, saved)
		}
		if status, err := ProjectTrust(other); err != nil || status != Unknown {
			t.Fatalf("temporary trust leaked to another project: %s, %v", status, err)
		}
		if err := SetProjectTrust(root, Untrusted); err != nil {
			t.Fatal(err)
		}
		if status, err := ProjectTrust(root); err != nil || status != Untrusted {
			t.Fatalf("explicit revocation ignored: %s, %v", status, err)
		}
	}
	if err := SetProjectTrust(root, Trusted); err != nil {
		t.Fatal(err)
	}
	if err := SetProjectTrustForProcess(root, Untrusted); err != nil {
		t.Fatal(err)
	}
	if decision, err := LookupProjectTrust(root); err != nil || decision.Status != Untrusted || decision.Source != "session" {
		t.Fatalf("temporary denial: %+v, %v", decision, err)
	}
	if status, err := recordedTrust(root); err != nil || status != Trusted {
		t.Fatalf("temporary denial changed the saved grant: %s, %v", status, err)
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

func TestMiseTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := TrustRoot(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	probe := filepath.Join(bin, "mise")
	log := filepath.Join(bin, "calls")
	t.Setenv("CALLS", log)
	script := `#!/bin/sh
printf x >> "$CALLS"
test "$1" = -C && test "$3" = trust && test "$4" = --show && test "$#" = 4 || exit 2
printf '%s: %s\n' "$2" "$DECISION"
exit "$STATUS"
`
	if err := os.WriteFile(probe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STATUS", "0")
	t.Setenv("DECISION", "trusted")
	check := func(want TrustStatus, inherited bool, calls int, probeFailed bool) {
		t.Helper()
		got, err := LookupProjectTrust(root)
		if err != nil || got.Status != want || (got.Source == "mise") != inherited || (got.ProbeError != nil) != probeFailed {
			t.Fatalf("decision = %+v, error = %v, want %s (mise %t)", got, err, want, inherited)
		}
		if data, _ := os.ReadFile(log); len(data) != calls {
			t.Fatalf("got %d probes, want %d", len(data), calls)
		}
	}
	check(Unknown, false, 0, false)
	writeConfig(t, GlobalPath(), "trust_mise = true")
	check(Trusted, true, 1, false)
	t.Setenv("DECISION", "untrusted")
	check(Unknown, false, 2, false)
	t.Setenv("DECISION", "trusted")
	t.Setenv("STATUS", "1")
	check(Unknown, false, 3, true)
	t.Setenv("STATUS", "0")
	if err := SetProjectTrust(root, Untrusted); err != nil {
		t.Fatal(err)
	}
	check(Untrusted, false, 3, false)
	if err := ResetProjectTrust(root); err != nil {
		t.Fatal(err)
	}
	check(Trusted, true, 4, false)
	if err := os.Rename(probe, filepath.Join(root, "mise")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "mise"), probe); err != nil {
		t.Fatal(err)
	}
	check(Unknown, false, 4, true)
	t.Setenv("PATH", root)
	check(Unknown, false, 4, true)
}

func TestMiseTrustReport(t *testing.T) {
	for report, want := range map[string]bool{
		"~/work/project: trusted\n":                             true,
		"/home/test/work/project: trusted\n~/work: untrusted\n": true,
		"~/work: trusted\n":                                     false,
		"~/work/project/mise.toml: trusted\n":                   false,
		"~/work/project: trusted\n~/work/project: untrusted\n":  false,
		"~/work/project: untrusted\n":                           false,
		"":                                                      false,
	} {
		if got := miseTrustsRoot(report, "/home/test/work/project", "/home/test"); got != want {
			t.Errorf("report %q: got %t, want %t", report, got, want)
		}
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
