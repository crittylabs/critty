package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v4/internal/config"
)

func TestDoctorCommands(t *testing.T) {
	stubDoctorTerminal(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	project := t.TempDir()
	t.Chdir(project)
	t.Setenv("CHECK_DIR", t.TempDir())
	if err := os.Mkdir("bin", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("bin/project-only", []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	path := strings.Join([]string{".", "bin", filepath.Join(project, "bin"), os.Getenv("PATH")}, string(os.PathListSeparator))
	t.Setenv("PATH", path)
	if err := os.MkdirAll(filepath.Dir(config.GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	const settings = `
		[filters.sample]
		lang = ["sample", "example"]
		command = 'touch "$CHECK_DIR/launched"'
		test = 'test ! -e .critty.toml && ! command -v project-only && pwd >> "$CHECK_DIR/checks"'
		[applications.reader]
		command = ["true"]
		test = ["false"]
		[applications.absent]
		command = ["missing-critty-test-executable"]
		[keybindings.applications]
		a = "reader"
		b = "reader"
	`
	if err := os.WriteFile(config.GlobalPath(), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".critty.toml", []byte("invalid TOML"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := newDoctorCommand()
	cmd.SetArgs([]string{"--json"})
	var out bytes.Buffer
	cmd.SetOut(&out)
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	var r doctorReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if cwd, err := os.Getwd(); err != nil || !sameSessionDirectory(cwd, project) || os.Getenv("PATH") != path {
		t.Fatalf("doctor did not restore the environment: %s, %v", cwd, err)
	}
	if d := diagnosticFor(t, r, "project/trust"); d.Status != "info" || !strings.Contains(d.Message, "unknown") {
		t.Fatalf("unexpected trust state: %+v", d)
	}
	if d := diagnosticFor(t, r, "project/config"); !strings.Contains(d.Message, "Ignored") {
		t.Fatalf("legacy configuration: %+v", d)
	}
	for _, name := range []string{"filters/preset:obsidian-base", "filters/preset:obaq-dataviewjs", "applications/preset:obsidian", "applications/preset:open"} {
		diagnosticFor(t, r, name)
	}
	if d := diagnosticFor(t, r, "applications/absent"); d.Status != "info" || !strings.Contains(d.Message, "missing-critty-test-executable") {
		t.Fatalf("missing executable: %+v", d)
	}
	if d := diagnosticFor(t, r, "applications/reader"); d.Status != "info" || !strings.Contains(d.Message, "test failed") {
		t.Fatalf("failed test: %+v", d)
	}
	if d := diagnosticFor(t, r, "filters/sample"); d.Status != "ok" {
		t.Fatalf("unused filter: %+v", d)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("CHECK_DIR"), "checks"))
	if err != nil || strings.Count(string(data), "\n") != 1 {
		t.Fatalf("expected one test per definition: %q, %v", data, err)
	}
	if _, err := os.Stat(strings.TrimSpace(string(data))); !os.IsNotExist(err) {
		t.Fatal("the probe directory was not removed")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("CHECK_DIR"), "launched")); !os.IsNotExist(err) {
		t.Fatal("doctor must not run commands or project tests")
	}
}
