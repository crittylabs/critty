package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

func codexTrust(root string) (bool, error) {
	return agentTrust(root, "CODEX_HOME", ".codex", "config.toml", "trust_level", "trusted", toml.Unmarshal)
}

func claudeTrust(root string) (bool, error) {
	return agentTrust(root, "CLAUDE_CONFIG_DIR", "", ".claude.json", "hasTrustDialogAccepted", true, json.Unmarshal)
}

// Read only the tool's user configuration and require an explicit trust
// entry for the physical project root.  Ancestors and project-local files
// cannot supply this decision.
func agentTrust(root, env, defaultDir, filename, field string, trusted any, decode func([]byte, any) error) (bool, error) {
	dir := agentConfigDir(env)
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false, err
		}
		dir = filepath.Join(home, defaultDir)
	}
	if !filepath.IsAbs(dir) {
		return false, fmt.Errorf("%s must be an absolute directory", env)
	}
	path := filepath.Join(dir, filename)
	if withinTrustRoot(root, path) {
		return false, fmt.Errorf("user configuration is inside the project")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if withinTrustRoot(root, resolved) {
		return false, fmt.Errorf("user configuration resolves inside the project")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("user configuration is not a regular file")
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return false, err
	}
	var config map[string]any
	if err := decode(data, &config); err != nil {
		// The configuration may contain credentials; parser diagnostics can
		// quote its contents, so report only which file could not be parsed.
		return false, fmt.Errorf("invalid %s", filename)
	}
	projects, _ := config["projects"].(map[string]any)
	found := false
	for path, entry := range projects {
		// On Windows the saved path may use forward slashes.  Do not resolve
		// or clean the key in a way that could transfer trust to a new target.
		if filepath.FromSlash(path) != root {
			continue
		}
		project, _ := entry.(map[string]any)
		if found || project[field] != trusted {
			return false, nil
		}
		found = true
	}
	return found, nil
}

func withinTrustRoot(root, path string) bool {
	if !strings.EqualFold(filepath.VolumeName(root), filepath.VolumeName(path)) {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err != nil || filepath.IsLocal(rel)
}

// Capture only the agent identity hint and config directory overrides at the
// launcher boundary.  Multiplexer children may inherit an unrelated shell's
// environment, including stale agent markers.
func AgentTrustEnvironment() []string {
	return []string{
		"CRITTY_TRUST_AGENT=" + invokingAgent(),
		"CRITTY_TRUST_CODEX_HOME=" + agentConfigDir("CODEX_HOME"),
		"CRITTY_TRUST_CLAUDE_CONFIG_DIR=" + agentConfigDir("CLAUDE_CONFIG_DIR"),
	}
}

func agentConfigDir(env string) string {
	if dir, ok := os.LookupEnv("CRITTY_TRUST_" + env); ok {
		return dir
	}
	return os.Getenv(env)
}

// InvokedByAgent identifies when a review can start without an interactive
// trust decision. It never grants trust.
func InvokedByAgent() bool { return invokingAgent() != "" }

// These markers only change when and how we ask a question.  They cannot grant
// trust.  Ambiguous nested agent environments give no offer.
func invokingAgent() string {
	if agent, ok := os.LookupEnv("CRITTY_TRUST_AGENT"); ok {
		if agent == "codex" || agent == "claude" {
			return agent
		}
		return ""
	}
	codex := os.Getenv("CODEX_TOOL_CALL_ID") != "" || os.Getenv("CODEX_THREAD_ID") != ""
	claude := os.Getenv("CLAUDE_CODE_CHILD_SESSION") == "1" || os.Getenv("CLAUDECODE") == "1"
	if codex && !claude {
		return "codex"
	}
	if claude && !codex {
		return "claude"
	}
	return ""
}

// SaveAgentTrustPreference records an explicitly chosen global option without
// rewriting any existing configuration.  If the preference appeared while
// the prompt was open, keep that choice.
func SaveAgentTrustPreference(agent string, enabled bool) error {
	if agent != "codex" && agent != "claude" {
		return fmt.Errorf("unknown trust provider")
	}
	cfg, err := loadTrustSettings()
	if err != nil {
		return err
	}
	if agent == "codex" && cfg.TrustCodex != nil || agent == "claude" && cfg.TrustClaude != nil {
		return nil
	}
	dir := filepath.Join(filepath.Dir(GlobalPath()), "config.d")
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("trust preferences require an absolute configuration directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := toml.Marshal(map[string]bool{"trust_" + agent: enabled})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".trust-preference-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Publish an entire new drop-in atomically and exclusively, so concurrent
	// prompts cannot overwrite an earlier answer or an existing user file.
	err = os.Link(tmp.Name(), filepath.Join(dir, "00-critty-trust-"+agent+".toml"))
	if os.IsExist(err) {
		cfg, readErr := loadTrustSettings()
		if readErr != nil {
			return readErr
		}
		if agent == "codex" && cfg.TrustCodex != nil || agent == "claude" && cfg.TrustClaude != nil {
			return nil
		}
	}
	return err
}
