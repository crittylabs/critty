package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/crittylabs/critty/v4/internal/xdg"
)

type TrustStatus string

const (
	Unknown   TrustStatus = "unknown"
	Untrusted TrustStatus = "untrusted"
	Trusted   TrustStatus = "trusted"
)

// Temporary decisions are scoped to a physical project and this process only.
var processTrust sync.Map

// LoadTrustRoot resolves the project without evaluating project configuration or trust providers.
func LoadTrustRoot(dir string) (string, error) {
	if !filepath.IsAbs(xdg.ConfigHome()) {
		return "", fmt.Errorf("trust requires an absolute configuration directory")
	}
	cfg, err := loadTrustSettings()
	if err != nil {
		return "", err
	}
	return TrustRoot(dir, cfg.RootMarkers)
}

func (cfg *Config) applyTrustSettings(fc *fileConfig) {
	cfg.RootMarkers = appendUnique(cfg.RootMarkers, fc.RootMarkers)
	override(&cfg.TrustMise, fc.TrustMise)
	if fc.TrustCodex != nil {
		cfg.TrustCodex = fc.TrustCodex
	}
	if fc.TrustClaude != nil {
		cfg.TrustClaude = fc.TrustClaude
	}
}

// Only global settings can opt in to a trust provider.
func loadTrustSettings() (*Config, error) {
	paths, err := globalPaths()
	if err != nil {
		return nil, err
	}
	cfg := &Config{}
	for _, path := range paths {
		fc, err := readFile(path)
		if err != nil {
			return nil, err
		}
		if fc != nil {
			cfg.applyTrustSettings(fc)
		}
	}
	return cfg, nil
}

// TrustRoot identifies a project by its physical directory.  Never inherit
// trust from the home directory or filesystem root as a browser fallback.
func TrustRoot(dir string, markers []string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	start, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	home, _ = filepath.EvalSymlinks(home)
	project, err := LocateProject(start, markers)
	if err != nil {
		return "", err
	}
	if project.Root != "" && project.Root != home && project.Root != filepath.Dir(project.Root) {
		return project.Root, nil
	}
	return start, nil
}

func trustPath(root string) (string, error) {
	dir := filepath.Join(xdg.ConfigHome(), "trust")
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("trust records require an absolute configuration directory")
	}
	// Never transfer a decision if a symlink replaces the displayed root.
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(root) || real != root {
		return "", fmt.Errorf("expected physical project directory, got %q", root)
	}
	return filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(root)))), nil
}

// ProjectTrust returns the effective decision for a physical project root.
func ProjectTrust(root string) (TrustStatus, error) {
	decision, err := LookupProjectTrust(root)
	return decision.Status, err
}

type TrustDecision struct {
	Status     TrustStatus
	Source     string
	OfferAgent string // an unset provider with saved trust, offered only by interactive lookup
	// A failed optional probe leaves the normal interactive decision available.
	ProbeError error
}

// LookupProjectTrust never copies an inherited decision into Critty's records.
func LookupProjectTrust(root string) (TrustDecision, error) {
	return lookupProjectTrust(root, "")
}

// InteractiveProjectTrust can offer to inherit trust from the invoking agent.
func InteractiveProjectTrust(root string) (TrustDecision, error) {
	return lookupProjectTrust(root, invokingAgent())
}

func lookupProjectTrust(root, agent string) (TrustDecision, error) {
	if status, ok := processTrust.Load(root); ok {
		if _, err := trustPath(root); err != nil {
			return TrustDecision{Status: Unknown}, err
		}
		return TrustDecision{Status: status.(TrustStatus), Source: "session"}, nil
	}
	status, err := recordedTrust(root)
	if err != nil || status != Unknown {
		return TrustDecision{Status: status}, err
	}
	cfg, err := loadTrustSettings()
	if err != nil {
		return TrustDecision{Status: Unknown}, err
	}
	decision := TrustDecision{Status: Unknown}
	home, _ := os.UserHomeDir()
	physicalHome, _ := filepath.EvalSymlinks(home)
	if root == home || root == physicalHome || root == filepath.Dir(root) {
		return decision, nil
	}
	providers := []struct {
		enabled *bool
		name    string
		check   func(string) (bool, error)
	}{
		{cfg.TrustCodex, "codex", codexTrust},
		{cfg.TrustClaude, "claude", claudeTrust},
		{&cfg.TrustMise, "mise", miseTrust},
	}
	for _, provider := range providers {
		if provider.enabled == nil || !*provider.enabled {
			continue
		}
		trusted, err := provider.check(root)
		if trusted {
			return TrustDecision{Status: Trusted, Source: provider.name}, nil
		}
		if err != nil {
			decision.ProbeError = errors.Join(decision.ProbeError, fmt.Errorf("cannot check %s trust: %w", provider.name, err))
		}
	}
	for _, provider := range providers {
		if provider.name == agent && provider.enabled == nil {
			if trusted, err := provider.check(root); err == nil && trusted {
				decision.OfferAgent = agent
			}
			break
		}
	}
	return decision, nil
}

// SetProjectTrustForProcess sets a temporary decision for this process
// without changing the saved decision or passing it to child processes.
func SetProjectTrustForProcess(root string, status TrustStatus) error {
	if status != Trusted && status != Untrusted {
		return fmt.Errorf("invalid trust decision %q", status)
	}
	if _, err := trustPath(root); err != nil {
		return err
	}
	processTrust.Store(root, status)
	return nil
}

func recordedTrust(root string) (TrustStatus, error) {
	path, err := trustPath(root)
	if err != nil {
		return Unknown, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Unknown, nil
	}
	if err != nil {
		return Unknown, err
	}
	switch string(data) {
	case "trusted\n":
		return Trusted, nil
	case "untrusted\n":
		return Untrusted, nil
	default:
		return Unknown, fmt.Errorf("invalid trust record for %q", root)
	}
}

// ResetProjectTrust removes only the Critty override for this root.
func ResetProjectTrust(root string) error {
	path, err := trustPath(root)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	processTrust.Delete(root)
	return nil
}

// SetProjectTrust atomically replaces one decision without rewriting others.
func SetProjectTrust(root string, status TrustStatus) error {
	if status != Trusted && status != Untrusted {
		return fmt.Errorf("invalid trust decision %q", status)
	}
	path, err := trustPath(root)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".trust-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(string(status) + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	processTrust.Delete(root)
	return nil
}
