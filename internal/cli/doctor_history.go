package cli

import (
	"fmt"
	"strings"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/history"
)

func (r *doctorReport) checkHistory(cwd string) {
	cfg, err := config.Load("")
	if err != nil {
		r.add("history/policy", "error", err.Error(), "Check the global history settings and working directory before maintenance.")
		return
	}
	report := history.New(cwd).Inspect(cfg.History)
	for _, check := range []struct{ kind, healthy, advice string }{
		{"capacity", fmt.Sprintf("registered original reviews in this directory use %d of %d allocated bytes", report.Storage.Bytes, report.Storage.MaxBytes), "Use `critty history usage` for this directory's measured roots. `critty history clean` applies start policy; auto rotation protects archives and ongoing or busy work. Use `critty history archives list` for separately saved archives."},
		{"age", "no idle tasks or ungrouped reviews beyond keep_days", "Inspect `critty history list` and `critty status`. Save a task with `critty history export <task-id>`, defer questions with `critty history defer <task-id>`, or select a finish action. For an ungrouped review, use `critty history start <name>` and `critty history add <task-id> --session <id>` before saving it. Age alone does not authorize removal."},
		{"recovery", "no interrupted task cleanup", "Inspect `critty history list`; resume only the recorded task/action with `critty history finish <task-id> --action <recorded-action>`."},
		{"incomplete", "known history locations inspected", "Use `critty history list`, `critty status`, and reported CLI recovery commands. Retain unavailable records and report blockers the CLI cannot resolve; do not edit metadata by hand. Archives and external copies are outside the backup estimate."},
	} {
		status, message := "ok", check.healthy
		if issue := report.Issues[check.kind]; issue != "" {
			status, message = "warn", issue
		}
		advice := ""
		if status == "warn" || check.kind == "capacity" {
			advice = check.advice
		}
		if check.kind == "incomplete" && len(report.Storage.Warnings) != 0 {
			advice += " " + strings.Join(report.Storage.Warnings, "; ")
		}
		r.add("history/"+check.kind, status, message, advice)
	}
}
