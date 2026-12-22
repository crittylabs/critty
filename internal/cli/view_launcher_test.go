package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crittylabs/critty/v4/internal/git"
)

func TestViewLauncherScript(t *testing.T) {
	const patch = "diff --git a/example b/example\n"
	const quoted = "a 'file' $(exit 7)\n--launcher"
	for _, tc := range []struct {
		name       string
		mode       reviewMode
		args, want []string
		fail       bool
	}{
		{"document", reviewMode{docPath: quoted, trustFlag: "--trusted"}, []string{"+2:3", quoted}, []string{"--trusted", "--", "+2:3", quoted}, false},
		{"scope", reviewMode{source: &git.ReviewSource{Scope: "range", Range: "base..head"}}, nil, []string{"--scope", "base..head"}, true},
		{"diff", reviewMode{patch: &git.Patch{Raw: patch}}, []string{"original.diff"}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			mode := tc.mode
			mode.viewScript = filepath.Join(dir, "view.sh")
			if err := writeViewScript(dir, &mode, tc.args); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "args")
			viewer := launcherScript(t, filepath.Join(dir, "viewer"), `
test "$CRITTY_VIEW_CHILD" = 1 || exit 2
printf '%s\0' "$@" > "$ARGS_FILE"
exit "${VIEW_STATUS:-0}"
`)
			status := "0"
			if tc.fail {
				status = "7"
			}
			cmd := exec.Command("/bin/sh", mode.viewScript, viewer)
			cmd.Env = append(os.Environ(), "ARGS_FILE="+path, "VIEW_STATUS="+status)
			if err := cmd.Run(); (err != nil) != tc.fail {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			err := waitView(ctx, dir)
			if tc.fail {
				if err == nil || !strings.Contains(err.Error(), "status 7") {
					t.Fatalf("exit: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := append([]string{"view"}, tc.want...)
			if mode.patch != nil {
				diff := filepath.Join(dir, "input.diff")
				content, err := os.ReadFile(diff)
				if err != nil || string(content) != patch {
					t.Fatalf("diff: %q, %v", content, err)
				}
				want = append(want, "--diff="+diff)
			}
			if got := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00"); !slices.Equal(got, want) {
				t.Fatalf("arguments: %q, want %q", got, want)
			}
		})
	}
}

func TestWaitViewCanceledBeforeStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := waitView(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
