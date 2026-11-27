package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestImageProbeRequiresSelectedTMUXPane(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("tmux requires a Unix host")
	}
	dir := t.TempDir()
	const script = `#!/bin/sh
[ "$*" = '-S /socket,with,commas show-options -A -p -v -t %1 allow-passthrough ; display-message -p -t %1 #{window_id} ; list-clients -F #{pane_id} #{window_id} #{W:#{window_id} }' ] || exit 99
printf 'on\n@1\n%%1 @1 @1\n'
exit "$TMUX_TEST_STATUS"
`
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TMUX", "/socket,with,commas,123,0")
	t.Setenv("TMUX_PANE", "%1")
	t.Setenv("TMUX_TEST_STATUS", "0")
	if imageProbeStatus() != imageProbeReady {
		t.Fatal("selected pane cannot probe")
	}
	t.Setenv("TMUX_PANE", "")
	if imageProbeStatus() != imageProbeBlocked {
		t.Fatal("unknown pane allowed a probe")
	}
	t.Setenv("TMUX_PANE", "%1")
	t.Setenv("TMUX_TEST_STATUS", "1")
	if imageProbeStatus() != imageProbeBlocked {
		t.Fatal("failed query allowed a probe")
	}
}

func TestTMUXImageProbeStatus(t *testing.T) {
	for _, tc := range []struct {
		name, mode, clients string
		want                imageProbeAvailability
	}{
		{"selected", "on", "@1\n%1 @1 @1\n", imageProbeReady},
		{"selected with all", "all", "@1\n%1 @1 @1\n", imageProbeReady},
		{"disabled", "off", "@1\n%1 @1 @1\n", imageProbeBlocked},
		{"unknown mode", "unknown", "@1\n%1 @1 @1\n", imageProbeBlocked},
		{"missing mode", "", "@1\n%1 @1 @1\n", imageProbeBlocked},
		{"background", "on", "@1\n%2 @1 @1\n", imageProbeDeferred},
		{"no clients", "on", "@1\n", imageProbeDeferred},
		{"unrelated session", "all", "@1\n%1 @1 @1\n%2 @2 @2\n", imageProbeReady},
		{"multiple windows", "all", "@1\n%2 @2 @2 @3\n%1 @1 @3 @1\n", imageProbeReady},
		{"hidden linked window with on", "on", "@1\n%1 @1 @1\n%2 @2 @2 @1\n", imageProbeReady},
		{"hidden linked window with all", "all", "@1\n%1 @1 @1\n%2 @2 @2 @1\n", imageProbeBlocked},
		{"shared pane", "on", "@1\n%1 @1 @1\n%1 @1 @1\n", imageProbeBlocked},
		{"shared pane with all", "all", "@1\n%1 @1 @1\n%1 @1 @1\n", imageProbeBlocked},
		{"hidden window", "on", "@1\n%2 @2 @1 @2\n", imageProbeDeferred},
		{"hidden window with all", "all", "@1\n%2 @2 @1 @2\n", imageProbeDeferred},
		{"unattached window", "all", "@1\n%2 @2 @2\n", imageProbeDeferred},
		{"missing window", "on", "\n%1 @1 @1\n", imageProbeBlocked},
		{"missing client windows", "all", "@1\n%1 @1\n", imageProbeBlocked},
		{"window ID prefix", "on", "@1\n%1 @10 @10\n", imageProbeDeferred},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tmuxImageProbeStatus("%1", tc.mode+"\n"+tc.clients); got != tc.want {
				t.Fatalf("probe status = %v, want %v", got, tc.want)
			}
		})
	}
}
