package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v2/internal/config"
	"github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/ipc"
	"github.com/crittylabs/critty/v2/internal/prompt"
	"github.com/crittylabs/critty/v2/internal/review"
)

func buildFinishPayload(t *testing.T, cfg *config.Config, sess *review.Session, mode *reviewMode, approved bool) ipc.FinishPayload {
	t.Helper()
	overrides := make(map[string]config.PromptOverride, len(cfg.Prompts))
	for key, value := range cfg.Prompts {
		overrides[key] = config.PromptOverride{Value: value, Source: ".critty.toml"}
	}
	rendered, err := prompt.RenderFinish(overrides, cfg.ProjectRoot, finishPromptContext(sess, mode, approved))
	if err != nil {
		t.Fatal(err)
	}
	return finishPayload(cfg, sess, mode, approved, rendered)
}

func TestShellEscape(t *testing.T) {
	tests := []struct{ in, want string }{
		{"simple", "'simple'"},
		{"with space", "'with space'"},
		{"it's", `'it'\''s'`},
	}
	for _, tt := range tests {
		if got := shellEscape(tt.in); got != tt.want {
			t.Errorf("shellEscape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTUICommandClearsNoColor(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	bin := filepath.Join(t.TempDir(), "review executable")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"${NO_COLOR-unset}\" \"$CRITTY_HOST\" \"$XDG_STATE_HOME\" \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldResolve := resolveExec
	t.Cleanup(func() { resolveExec = oldResolve })
	resolveExec = func() (string, error) { return bin, nil }
	t.Setenv("NO_COLOR", "1")
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "state's directory"))
	command, err := buildTUICommand(&reviewMode{sessionKey: "0123456789ab"}, "review host")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(sh, "-c", command).CombinedOutput()
	if err != nil {
		t.Fatalf("review command: %v: %s", err, out)
	}
	want := strings.Join([]string{"unset", "review host", os.Getenv("XDG_STATE_HOME"), "_tui", "--session", "0123456789ab", ""}, "\n")
	if string(out) != want {
		t.Fatalf("review environment and arguments = %q, want %q", out, want)
	}
}

func TestReviewModePersistedCLIArgs(t *testing.T) {
	tests := []struct {
		name string
		mode reviewMode
		want []string
	}{
		{name: "working tree", mode: reviewMode{ref: "HEAD"}},
		{name: "staged", mode: reviewMode{ref: "HEAD", staged: true}, want: []string{"--staged"}},
		{name: "document", mode: reviewMode{docPath: "plan.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.mode.persistedCLIArgs(); !slices.Equal(got, tt.want) {
				t.Errorf("persistedCLIArgs() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOpenReviewSessionPersistsStagedScope(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)
	cfg := &config.Config{Output: t.TempDir()}
	mode := &reviewMode{
		ref:    "HEAD",
		staged: true,
		files:  []git.FileChange{{Path: "staged.go", Status: git.StatusModified}},
	}

	sess, err := openReviewSession(cfg, mode)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := review.OpenSessionAt(sess.Key, sess.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.CJ.BaseRef != "HEAD" {
		t.Errorf("base_ref = %q, want HEAD", reloaded.CJ.BaseRef)
	}
	if !slices.Equal(reloaded.CJ.CliArgs, []string{"--staged"}) {
		t.Errorf("cli_args = %q, want [--staged]", reloaded.CJ.CliArgs)
	}
	if reloaded.CJ.ActiveDiffScope != "" {
		t.Errorf("active_diff_scope = %q, want empty for a working-tree scope", reloaded.CJ.ActiveDiffScope)
	}
}

func TestResolveTMUXContextFromAncestor(t *testing.T) {
	origOutput, origParent, origInspect, origLook := commandOutput, parentProcessID, inspectProcess, lookPath
	t.Cleanup(func() {
		commandOutput, parentProcessID, inspectProcess, lookPath = origOutput, origParent, origInspect, origLook
	})
	parentProcessID = func() int { return 400 }
	inspectProcess = func(pid int) (int, error) {
		if pid != 400 {
			return 0, fmt.Errorf("unexpected PID: %d", pid)
		}
		return 300, nil
	}
	lookPath = func(string) (string, error) { return "/usr/bin/tmux", nil }
	for _, tt := range []struct {
		name, panes, clients string
		want                 tmuxContext
	}{
		{"pane PID", "300\t/tmp/tmux-501/default\t100\t$2\t%7\n", "200\t/tmp/tmux-501/default\t100\t$3\n", tmuxContext{session: "/tmp/tmux-501/default,100,2", pane: "%7"}},
		{"client PID", "", "300\t/tmp/tmux-501/default\t100\t$3\n", tmuxContext{session: "/tmp/tmux-501/default,100,3"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			commandOutput = func(cmd *exec.Cmd) ([]byte, error) {
				switch cmd.Args[1] {
				case "list-panes":
					if tt.panes == "" {
						return nil, fmt.Errorf("no panes")
					}
					return []byte(tt.panes), nil
				case "list-clients":
					return []byte(tt.clients), nil
				}
				return nil, fmt.Errorf("unexpected command: %v", cmd.Args)
			}
			got, ok := walkAncestorContexts([]multiplexerDetector{tmuxDetector{}}).(tmuxContext)
			if !ok || got.session != tt.want.session || got.pane != tt.want.pane {
				t.Errorf("walkAncestorContexts() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestInspectParentProcess(t *testing.T) {
	got, err := inspectParentProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if want := os.Getppid(); got != want {
		t.Errorf("inspectParentProcess(%d) = %d, want %d", os.Getpid(), got, want)
	}
}

func TestTMUXCommandRestoresSessionEnvironment(t *testing.T) {
	t.Setenv("TMUX", "")
	cmd := tmuxCommand("/usr/bin/tmux", tmuxContext{session: "/tmp/tmux/default,100,2"}, "list-panes")

	var values []string
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "TMUX=") {
			values = append(values, entry)
		}
	}
	if want := []string{"TMUX=/tmp/tmux/default,100,2"}; !slices.Equal(values, want) {
		t.Errorf("TMUX environment = %v, want %v", values, want)
	}
}

func newPayloadSession(t *testing.T) *review.Session {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	sess, err := review.OpenSession("", "0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestBuildFinishPayloadUnresolved(t *testing.T) {
	for _, kind := range []string{"code", "plan"} {
		t.Run(kind, func(t *testing.T) {
			sess := newPayloadSession(t)
			mode := &reviewMode{ref: "HEAD", sessionKey: "0123456789ab"}
			wantNext := "critty sessions resume " + sess.Key
			file := "a.go"
			comments := []review.Comment{
				{ID: "c_1", StartLine: 3, EndLine: 3, Body: "fix this"},
				{ID: "c_2", StartLine: 9, EndLine: 9, Body: "done already", Resolved: true},
			}
			if kind == "plan" {
				sess.Meta.CWD = filepath.Join(t.TempDir(), "source worktree")
				sess.CJ.CliArgs = []string{"plan", "--name", "my-plan", "docs/plan.md"}
				mode = &reviewMode{docPath: "current.md", planSlug: "my-plan", planFile: "docs/plan.md"}
				wantNext = "critty plan --session " + sess.Key + " " + shellEscape(filepath.Join(sess.Meta.CWD, "docs/plan.md"))
				file = "current.md"
				comments = []review.Comment{{ID: "c_1", StartLine: 1, EndLine: 1, Body: "clarify"}}
			}
			sess.SetFileComments(file, "", comments)
			payload := buildFinishPayload(t, &config.Config{}, sess, mode, false)
			if payload.Approved || len(payload.Comments) != len(comments) {
				t.Errorf("unexpected unapproved payload: %+v", payload)
			}
			if payload.NextCommand != wantNext {
				t.Errorf("NextCommand = %q, want %q", payload.NextCommand, wantNext)
			}
			for _, want := range []string{
				"The review finished with 1 unresolved comment.",
				"critty comment --session " + sess.Key + " --reply-to <comment-id>",
				payload.NextCommand,
			} {
				if !strings.Contains(payload.Prompt, want) {
					t.Errorf("prompt missing %q:\n%s", want, payload.Prompt)
				}
			}
			for _, comment := range comments {
				if want := `"id": "` + comment.ID + `"`; !strings.Contains(payload.Prompt, want) {
					t.Errorf("prompt missing %q:\n%s", want, payload.Prompt)
				}
			}
		})
	}
}

func TestBuildFinishPayloadApproved(t *testing.T) {
	sess := newPayloadSession(t)
	cfg := &config.Config{}

	payload := buildFinishPayload(t, cfg, sess, &reviewMode{docPath: "doc.md"}, true)

	if !payload.Approved || len(payload.Comments) != 0 || payload.NextCommand != "" {
		t.Errorf("unexpected payload: %+v", payload)
	}
	if payload.Prompt != "Review approved with no comments — no changes requested.\n\nReview verdict: approve." {
		t.Errorf("prompt = %q", payload.Prompt)
	}

	sess.SetFileComments("a.go", "", []review.Comment{
		{ID: "c_1", StartLine: 1, EndLine: 1, Body: "Final instruction", Resolved: true, Replies: []review.Reply{{ID: "rp_1", Body: "Final reply"}}},
	})
	payload = buildFinishPayload(t, cfg, sess, &reviewMode{docPath: "doc.md"}, true)
	if len(payload.Comments) != 1 || !payload.Comments[0].Resolved || len(payload.Comments[0].Replies) != 1 {
		t.Fatalf("missing resolved thread: %+v", payload.Comments)
	}
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}
	cleanupOnApprove(cfg, sess)
	retained, err := review.OpenSession("", sess.Key)
	if err != nil {
		t.Fatal(err)
	}
	if comments := retained.FileComments("a.go"); len(comments) != 1 || len(comments[0].Replies) != 1 {
		t.Fatalf("default approval cleanup lost saved threads: %+v", comments)
	}
	cleanupOnApprove(&config.Config{CleanupOnApprove: true}, sess)
	if _, err := os.Stat(sess.Dir); !os.IsNotExist(err) {
		t.Fatalf("explicit approval cleanup retained the session: %v", err)
	}
	for _, want := range []string{"Final instruction", "Final reply", `"resolved": true`} {
		if !strings.Contains(payload.Prompt, want) {
			t.Errorf("approval output lost %q after cleanup: %s", want, payload.Prompt)
		}
	}
}

func TestReviewArgSuffixEscapesDocumentPath(t *testing.T) {
	mode := &reviewMode{docPath: "plans/it's a plan.md"}
	if got, want := reviewArgSuffix(mode), " 'plans/it'\\''s a plan.md'"; got != want {
		t.Fatalf("reviewArgSuffix = %q, want %q", got, want)
	}
}

func TestOverallSubmissionSurvivesCustomPrompts(t *testing.T) {
	for _, verdict := range []review.Verdict{review.VerdictApprove, review.VerdictReject, review.VerdictComment} {
		t.Run(string(verdict), func(t *testing.T) {
			sess := newPayloadSession(t)
			sess.SetSubmission(verdict, "Overall instructions.", "Human")
			cfg := &config.Config{Prompts: map[string]string{
				"on_finish_approved":   "inline:Custom approval for {{.session_key}}",
				"on_finish_unresolved": "inline:Custom feedback for {{.session_key}}",
			}}
			payload := buildFinishPayload(t, cfg, sess, &reviewMode{docPath: "doc.md"}, verdict == review.VerdictApprove)
			if payload.Verdict != verdict || payload.ReviewComment == nil || payload.ReviewComment.Body != "Overall instructions." {
				t.Fatalf("submission missing: %+v", payload)
			}
			if !strings.HasPrefix(payload.Prompt, "Custom ") || !strings.Contains(payload.Prompt, " for "+sess.Key) || !strings.Contains(payload.Prompt, "Overall instructions.") || !strings.Contains(payload.Prompt, "Review verdict: "+string(verdict)) {
				t.Fatalf("custom prompt hid the submission: %s", payload.Prompt)
			}
			if (payload.NextCommand == "") != (verdict == review.VerdictApprove) {
				t.Fatalf("wrong continuation: %+v", payload)
			}
		})
	}
}

func TestWrapWidthOverrideAndLaunch(t *testing.T) {
	previousWidth, previousChanged := maxWrapWidth, maxWrapWidthFlag.Changed
	t.Cleanup(func() { maxWrapWidth, maxWrapWidthFlag.Changed = previousWidth, previousChanged })
	cfg := &config.Config{MaxWrapWidth: 80}
	maxWrapWidthFlag.Changed = false
	if configuredWrapWidth(cfg) != 80 {
		t.Fatal("configuration ignored")
	}
	for _, width := range []int{0, 60} {
		maxWrapWidth, maxWrapWidthFlag.Changed = width, true
		if configuredWrapWidth(cfg) != width {
			t.Fatal("explicit CLI width ignored")
		}
		command, err := buildTUICommand(&reviewMode{sessionKey: "0123456789ab"}, "tmux")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(command, fmt.Sprintf(" --max-wrap-width %d", width)) {
			t.Fatalf("launcher lost width: %s", command)
		}
	}
}
