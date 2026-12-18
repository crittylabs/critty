package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/crittylabs/critty/v3/internal/toolexec"
)

// Ask mise for its effective decision, including worktree and paranoid-mode
// rules.  Keep both the executable and its helper search path out of the
// project.  Only mise receives the directory to inspect.
func miseTrust(root string) TrustDecision {
	decision := TrustDecision{Status: Unknown}
	home, err := os.UserHomeDir()
	if err != nil || root == home || root == filepath.Dir(root) ||
		!utf8.ValidString(root) || strings.IndexFunc(root, unicode.IsControl) >= 0 {
		return decision
	}
	ctx := toolexec.Restrict(context.Background(), root)
	probe := toolexec.Command{Env: []string{"NO_COLOR=1", "MISE_OFFLINE=1"}}
	out, err := probe.Output(ctx, "mise", "-C", root, "trust", "--show")
	if err != nil {
		decision.ProbeError = err
	} else if miseTrustsRoot(string(out), root, home) {
		decision.Status, decision.ViaMise = Trusted, true
	}
	return decision
}

// The report includes ancestors and may list individual files.  Neither
// grants trust to a whole project.  Reject ambiguous or unfamiliar results.
func miseTrustsRoot(report, root, home string) bool {
	short := root
	if rel, err := filepath.Rel(home, root); err == nil && filepath.IsLocal(rel) {
		short = filepath.Join("~", rel)
	}
	trusted := false
	for line := range strings.Lines(report) {
		line = strings.TrimSuffix(line, "\n")
		i := strings.LastIndex(line, ": ")
		if i < 0 || line[:i] != root && line[:i] != short {
			continue
		}
		if trusted || line[i+2:] != "trusted" {
			return false
		}
		trusted = true
	}
	return trusted
}
