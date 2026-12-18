package config

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"github.com/crittylabs/critty/v3/internal/xdg"
)

type TrustStatus string

const (
	Unknown   TrustStatus = "unknown"
	Untrusted TrustStatus = "untrusted"
	Trusted   TrustStatus = "trusted"
)

// LoadTrustRoot uses only the user's root markers.  Resolving trust must
// work without reading project configuration or invoking Git.
func LoadTrustRoot(dir string) (string, error) {
	if !filepath.IsAbs(xdg.ConfigHome()) {
		return "", fmt.Errorf("trust requires an absolute configuration directory")
	}
	paths, err := globalPaths()
	if err != nil {
		return "", err
	}
	var markers []string
	for _, path := range paths {
		fc, err := readFile(path)
		if err != nil {
			return "", err
		}
		if fc != nil {
			markers = appendUnique(markers, fc.RootMarkers)
		}
	}
	return TrustRoot(dir, markers)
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
	names := append([]string{".git", ".obsidian"}, markers...)
	for path := start; path != home && path != filepath.Dir(path); path = filepath.Dir(path) {
		for _, name := range names {
			fi, err := os.Stat(filepath.Join(path, name))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return "", err
			}
			if fi.IsDir() || name != ".obsidian" && fi.Mode().IsRegular() {
				return path, nil
			}
		}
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

// ProjectTrust returns the recorded decision for a physical project root.
func ProjectTrust(root string) (TrustStatus, error) {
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
	return os.Rename(tmp.Name(), path)
}
