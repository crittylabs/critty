package tui

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

type imageProbeAvailability uint8

const (
	imageProbeBlocked imageProbeAvailability = iota
	imageProbeDeferred
	imageProbeReady
)

func imageProbeStatus() imageProbeAvailability {
	value := os.Getenv("TMUX")
	if value == "" {
		return imageProbeReady
	}
	pane := os.Getenv("TMUX_PANE")
	if pane == "" {
		return imageProbeBlocked
	}
	for range 2 {
		i := strings.LastIndexByte(value, ',')
		if i < 0 {
			return imageProbeBlocked
		}
		value = value[:i]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	output, err := exec.CommandContext(ctx, "tmux", "-S", value,
		"show-options", "-A", "-p", "-v", "-t", pane, "allow-passthrough", ";",
		"display-message", "-p", "-t", pane, "#{window_id}", ";",
		"list-clients", "-F", "#{pane_id} #{window_id} #{W:#{window_id} }").Output()
	if err != nil {
		return imageProbeBlocked
	}
	return tmuxImageProbeStatus(pane, string(output))
}

// Passthrough replies go to the client's selected pane, not the querying pane.
// With allow-passthrough=on, only clients displaying the window receive queries.
// With all, include clients whose sessions contain linked or hidden windows.
func tmuxImageProbeStatus(pane, output string) imageProbeAvailability {
	mode, outputText, ok := strings.Cut(output, "\n")
	if !ok || mode != "on" && mode != "all" {
		return imageProbeBlocked
	}
	window, clients, ok := strings.Cut(outputText, "\n")
	if !ok || !strings.HasPrefix(window, "@") {
		return imageProbeBlocked
	}
	var receiver string
	for line := range strings.Lines(clients) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			return imageProbeBlocked
		}
		windows := fields[2:]
		if mode == "on" {
			windows = fields[1:2]
		}
		if !slices.Contains(windows, window) {
			continue
		}
		if receiver != "" {
			return imageProbeBlocked
		}
		receiver = fields[0]
	}
	if receiver != pane {
		return imageProbeDeferred
	}
	return imageProbeReady
}
