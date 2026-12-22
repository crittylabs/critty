package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRebootKeepsInvocationPath(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first"), filepath.Join(dir, "second")
	for _, path := range []string{first, second, filepath.Join(dir, "critty")} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	entry := filepath.Join(dir, "entrypoint")
	if err := os.Symlink(first, entry); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv(rebootOriginEnv, "")
	old := rebootOrigin
	t.Cleanup(func() { rebootOrigin = old })
	rebootOrigin = captureRebootOrigin(entry)
	if rebootOrigin != entry {
		t.Fatalf("entrypoint was resolved to %q", rebootOrigin)
	}
	// The launcher may have pinned a different physical executable path.
	t.Setenv(rebootOriginEnv, entry)
	if origin := captureRebootOrigin(first); origin != entry || os.Getenv(rebootOriginEnv) != "" {
		t.Fatalf("launcher origin was not retained and consumed: %q", origin)
	}
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(second, entry); err != nil {
		t.Fatal(err)
	}
	if path, err := findRebootExecutable(); err != nil || path != entry {
		t.Fatalf("reboot did not follow the updated entrypoint: %q, %v", path, err)
	}
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	if path, err := findRebootExecutable(); err != nil || path != filepath.Join(dir, "critty") {
		t.Fatalf("missing entrypoint did not fall back to PATH: %q, %v", path, err)
	}
}
