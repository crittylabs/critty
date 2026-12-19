package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestAgentTrust(t *testing.T) {
	for _, tc := range []struct {
		name, env, defaultPath, field string
		trusted, untrusted, wrongType any
		encode                        func(any) ([]byte, error)
	}{
		{"codex", "CODEX_HOME", ".codex/config.toml", "trust_level", "trusted", "untrusted", true, toml.Marshal},
		{"claude", "CLAUDE_CONFIG_DIR", ".claude.json", "hasTrustDialogAccepted", true, false, "true", json.Marshal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv(tc.env, "")
			root, err := TrustRoot(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, filepath.FromSlash(tc.defaultPath))
			writeDecision := func(path, project string, value any) {
				t.Helper()
				data, err := tc.encode(map[string]any{"projects": map[string]any{project: map[string]any{tc.field: value}}})
				if err != nil {
					t.Fatal(err)
				}
				writeConfig(t, path, string(data))
			}
			check := func(root string, want TrustStatus, source string, failed bool) {
				t.Helper()
				decision, err := LookupProjectTrust(root)
				if err != nil || decision.Status != want || decision.Source != source || (decision.ProbeError != nil) != failed {
					t.Fatalf("decision = %+v, error = %v, want %s via %q (failed %t)", decision, err, want, source, failed)
				}
			}
			flag := "trust_" + tc.name
			writeDecision(path, root, tc.trusted)
			writeConfig(t, filepath.Join(root, ".critty.toml"), flag+" = true")
			check(root, Unknown, "", false)
			writeConfig(t, GlobalPath(), flag+" = true")
			check(root, Trusted, tc.name, false)
			if cfg, err := Load(root); err != nil || tc.name == "codex" && (cfg.TrustCodex == nil || !*cfg.TrustCodex) || tc.name == "claude" && (cfg.TrustClaude == nil || !*cfg.TrustClaude) {
				t.Fatalf("trust flag was not loaded: %v", err)
			}
			if err := SetProjectTrust(root, Untrusted); err != nil {
				t.Fatal(err)
			}
			check(root, Untrusted, "", false)
			if err := ResetProjectTrust(root); err != nil {
				t.Fatal(err)
			}
			check(root, Trusted, tc.name, false)
			for _, value := range []any{tc.untrusted, tc.wrongType} {
				writeDecision(path, root, value)
				check(root, Unknown, "", false)
			}
			writeDecision(path, filepath.Dir(root), tc.trusted)
			check(root, Unknown, "", false)
			writeDecision(path, root, tc.trusted)
			child := filepath.Join(root, "nested")
			if err := os.Mkdir(child, 0700); err != nil {
				t.Fatal(err)
			}
			check(child, Unknown, "", false)
			// An explicit later false disables the provider again.
			dropin := filepath.Join(filepath.Dir(GlobalPath()), "config.d", "local.toml")
			writeConfig(t, dropin, flag+" = false")
			check(root, Unknown, "", false)
			if err := os.Remove(dropin); err != nil {
				t.Fatal(err)
			}
			// Relocated user configuration takes precedence over the default.
			custom := t.TempDir()
			t.Setenv(tc.env, custom)
			check(root, Unknown, "", false)
			customPath := filepath.Join(custom, filepath.Base(path))
			writeDecision(customPath, root, tc.trusted)
			check(root, Trusted, tc.name, false)
			writeConfig(t, customPath, "invalid SECRET_SAMPLE [")
			check(root, Unknown, "", true)
			decision, _ := LookupProjectTrust(root)
			if strings.Contains(decision.ProbeError.Error(), "SECRET_SAMPLE") {
				t.Fatal("probe error exposed configuration contents")
			}
			if err := os.Remove(customPath); err != nil {
				t.Fatal(err)
			}
			projectConfig := filepath.Join(root, filepath.Base(path))
			writeDecision(projectConfig, root, tc.trusted)
			if err := os.Symlink(projectConfig, customPath); err != nil {
				t.Fatal(err)
			}
			check(root, Unknown, "", true)
			t.Setenv(tc.env, root)
			check(root, Unknown, "", true)
			t.Setenv(tc.env, ".")
			check(root, Unknown, "", true)
			if err := SetProjectTrust(root, Trusted); err != nil {
				t.Fatal(err)
			}
			check(root, Trusted, "", false)
		})
	}
}

func TestMultipleTrustProviders(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	codex, claude := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", codex)
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	root, err := TrustRoot(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	writeConfig(t, GlobalPath(), "trust_codex = true\ntrust_claude = true")
	writeConfig(t, filepath.Join(codex, "config.toml"), "invalid [")
	data, err := json.Marshal(map[string]any{"projects": map[string]any{root: map[string]bool{"hasTrustDialogAccepted": true}}})
	if err != nil {
		t.Fatal(err)
	}
	writeConfig(t, filepath.Join(claude, ".claude.json"), string(data))
	decision, err := LookupProjectTrust(root)
	if err != nil || decision.Status != Trusted || decision.Source != "claude" || decision.ProbeError != nil {
		t.Fatalf("decision = %+v, error = %v", decision, err)
	}
	writeConfig(t, filepath.Join(claude, ".claude.json"), "invalid [")
	decision, err = LookupProjectTrust(root)
	if err != nil || decision.Status != Unknown || decision.ProbeError == nil ||
		!strings.Contains(decision.ProbeError.Error(), "codex") || !strings.Contains(decision.ProbeError.Error(), "claude") {
		t.Fatalf("decision = %+v, error = %v", decision, err)
	}
}

func TestAgentTrustOffer(t *testing.T) {
	for _, agent := range []string{"codex", "claude"} {
		t.Run(agent, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("CRITTY_TRUST_AGENT", agent)
			codex, claude := t.TempDir(), t.TempDir()
			t.Setenv("CRITTY_TRUST_CODEX_HOME", codex)
			t.Setenv("CRITTY_TRUST_CLAUDE_CONFIG_DIR", claude)
			root, err := TrustRoot(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			writeDecision := func(path, field string, value any, encode func(any) ([]byte, error)) {
				t.Helper()
				data, err := encode(map[string]any{"projects": map[string]any{root: map[string]any{field: value}}})
				if err != nil {
					t.Fatal(err)
				}
				writeConfig(t, path, string(data))
			}
			writeDecision(filepath.Join(codex, "config.toml"), "trust_level", "trusted", toml.Marshal)
			writeDecision(filepath.Join(claude, ".claude.json"), "hasTrustDialogAccepted", true, json.Marshal)
			check := func(status TrustStatus, offer string) {
				t.Helper()
				d, err := InteractiveProjectTrust(root)
				if err != nil || d.Status != status || d.OfferAgent != offer {
					t.Fatalf("decision = %+v, error = %v, want %s offer %q", d, err, status, offer)
				}
			}
			check(Unknown, agent)
			d, err := LookupProjectTrust(root)
			if err != nil || d.Status != Unknown || d.OfferAgent != "" {
				t.Fatalf("non-interactive lookup = %+v, %v", d, err)
			}
			if err := SetProjectTrust(root, Untrusted); err != nil {
				t.Fatal(err)
			}
			check(Untrusted, "")
			if err := ResetProjectTrust(root); err != nil {
				t.Fatal(err)
			}
			writeConfig(t, GlobalPath(), "trust_"+agent+" = false")
			check(Unknown, "")
			// A choice made while the prompt was open cannot override false.
			if err := SaveAgentTrustPreference(agent, true); err != nil {
				t.Fatal(err)
			}
			check(Unknown, "")
			if err := os.Remove(GlobalPath()); err != nil {
				t.Fatal(err)
			}
			if err := SaveAgentTrustPreference(agent, true); err != nil {
				t.Fatal(err)
			}
			check(Trusted, "")
			if recorded, err := recordedTrust(root); err != nil || recorded != Unknown {
				t.Fatalf("inherited decision recorded locally: %s, %v", recorded, err)
			}
			if err := SaveAgentTrustPreference(agent, false); err != nil {
				t.Fatal(err)
			}
			check(Trusted, "")
		})
	}
}

func TestAgentTrustEnvironment(t *testing.T) {
	for _, name := range []string{"CODEX_THREAD_ID", "CODEX_TOOL_CALL_ID", "CLAUDECODE", "CLAUDE_CODE_CHILD_SESSION"} {
		t.Setenv(name, "")
	}
	// The captured marker is authoritative only as an attribution hint.
	for _, name := range []string{"CRITTY_TRUST_AGENT", "CRITTY_TRUST_CODEX_HOME", "CRITTY_TRUST_CLAUDE_CONFIG_DIR"} {
		if value, ok := os.LookupEnv(name); ok {
			t.Cleanup(func() { _ = os.Setenv(name, value) })
		} else {
			t.Cleanup(func() { _ = os.Unsetenv(name) })
		}
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CODEX_THREAD_ID", "sample")
	if got := invokingAgent(); got != "codex" {
		t.Fatalf("agent = %q", got)
	}
	t.Setenv("CLAUDECODE", "1")
	if got := invokingAgent(); got != "" {
		t.Fatalf("ambiguous agent = %q", got)
	}
	t.Setenv("CODEX_THREAD_ID", "")
	if got := invokingAgent(); got != "claude" {
		t.Fatalf("agent = %q", got)
	}
	t.Setenv("CRITTY_TRUST_AGENT", "")
	if got := invokingAgent(); got != "" {
		t.Fatalf("explicit absent caller = %q", got)
	}
	t.Setenv("CODEX_HOME", "/example/codex")
	t.Setenv("CLAUDE_CONFIG_DIR", "/example/claude")
	t.Setenv("CRITTY_TRUST_CODEX_HOME", "")
	want := []string{"CRITTY_TRUST_AGENT=", "CRITTY_TRUST_CODEX_HOME=", "CRITTY_TRUST_CLAUDE_CONFIG_DIR=/example/claude"}
	if got := AgentTrustEnvironment(); !slices.Equal(got, want) {
		t.Fatalf("captured environment = %v, want %v", got, want)
	}
}
