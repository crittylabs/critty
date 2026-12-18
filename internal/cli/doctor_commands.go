package cli

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/crittylabs/critty/v3/internal/config"
	"github.com/crittylabs/critty/v3/internal/tui"
)

func (r *doctorReport) checkCommands(ctx context.Context) {
	cfg, err := config.Load("")
	if err != nil {
		r.add("integrations/commands", "warn", err.Error(), "Check the global configuration.")
		return
	}

	// Run a bounded number of tests at once and keep the report in name order.
	type probe struct {
		name string
		test bool
		run  func() error
	}
	var probes []probe
	for _, name := range slices.Sorted(maps.Keys(cfg.FilterDefinitions)) {
		filter := cfg.FilterDefinitions[name]
		probes = append(probes, probe{"filters/" + name, len(filter.Test) > 0, func() error {
			return tui.CheckCommand(ctx, cfg.ProjectRoot, filter.Filter[0], filter.Test)
		}})
	}
	apps := cfg.AllApplications()
	for _, id := range slices.Sorted(maps.Keys(apps)) {
		app := apps[id]
		probes = append(probes, probe{"applications/" + id, len(app.Test) > 0, func() error {
			return tui.CheckApplication(ctx, cfg.ProjectRoot, app)
		}})
	}
	results := make([]diagnostic, len(probes))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, p := range probes {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			d := diagnostic{Check: p.name, Status: "ok", Message: "available (executable found)"}
			if err := p.run(); err != nil {
				d.Status = "info"
				d.Message = "unavailable: " + err.Error()
			} else if p.test {
				d.Message = "available (test passed)"
			}
			results[i] = d
		})
	}
	wg.Wait()
	r.Checks = append(r.Checks, results...)
}

func (r *doctorReport) checkProjectSettings(cwd string) {
	root, err := config.LoadTrustRoot(cwd)
	if err != nil {
		r.add("project/trust", "warn", err.Error(), "Check the user settings and project directory.")
		return
	}
	decision, err := config.LookupProjectTrust(root)
	if err != nil {
		r.add("project/trust", "warn", err.Error(), "Project features are restricted.")
	} else if decision.Status == config.Trusted {
		r.add("project/trust", "ok", formatProjectTrust(decision, root), "Use `critty untrust` to revoke trust.")
	} else {
		message := formatProjectTrust(decision, root) + ", Markdown filters and registered applications disabled"
		if decision.ProbeError != nil {
			message += ".  Cannot check mise trust: " + decision.ProbeError.Error()
		}
		r.add("project/trust", "info", message, "Use `critty trust` to review this decision.")
	}
	if _, err := os.Lstat(filepath.Join(root, ".critty.toml")); err == nil {
		r.add("project/config", "info", "Ignored .critty.toml.  Project TOML is no longer supported.", "Move only reviewed settings to your user configuration.")
	}
}
