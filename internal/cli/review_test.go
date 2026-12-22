package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/ipc"
	"github.com/crittylabs/critty/v4/internal/prompt"
	"github.com/crittylabs/critty/v4/internal/review"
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

func TestReviewTrustOverride(t *testing.T) {
	oldTrusted, oldUntrusted, oldRoot := reviewTrusted, reviewUntrusted, reviewTrustRoot
	t.Cleanup(func() {
		reviewTrusted, reviewUntrusted, reviewTrustRoot = oldTrusted, oldUntrusted, oldRoot
	})
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(config.GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.GlobalPath(), []byte(`textconv_drivers = ["example"]`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flag        string
		saved, want config.TrustStatus
	}{
		{"--trusted", config.Untrusted, config.Trusted},
		{"--untrusted", config.Trusted, config.Untrusted},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			root, err := config.TrustRoot(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := config.SetProjectTrust(root, tc.saved); err != nil {
				t.Fatal(err)
			}
			reviewTrusted, reviewUntrusted, reviewTrustRoot = tc.want == config.Trusted, tc.want == config.Untrusted, ""
			t.Chdir(root)
			cfg, err := loadCurrentReviewConfig()
			if err != nil || cfg.TrustRoot != root || (len(cfg.TextconvDrivers) != 0) != (tc.want == config.Trusted) {
				t.Fatalf("config did not apply trust before text conversion: %+v, %v", cfg, err)
			}
			if decision, err := config.LookupProjectTrust(root); err != nil || decision.Status != tc.want || decision.Source != "session" {
				t.Fatalf("effective trust = %+v, %v", decision, err)
			}
			flag := reviewTrustLaunchFlag(cfg)
			if flag != tc.flag {
				t.Fatalf("launch flag = %q, want %q", flag, tc.flag)
			}
			command, err := buildTUICommand(&reviewMode{sessionKey: "0123456789ab", trustFlag: flag}, "test")
			if err != nil || !strings.Contains(command, " "+tc.flag) {
				t.Fatalf("launcher missing trust flag: %q, %v", command, err)
			}
			other, err := loadDirectoryReviewConfig(t.TempDir())
			if err != nil || reviewTrustLaunchFlag(other) != "" {
				t.Fatalf("trust flag leaked to another project: %+v, %v", other, err)
			}
			if status, err := config.ProjectTrust(other.TrustRoot); err != nil || status != config.Unknown {
				t.Fatalf("other project trust = %s, %v", status, err)
			}
			if err := config.SetProjectTrust(root, tc.saved); err != nil {
				t.Fatal(err)
			}
			if _, err := loadCurrentReviewConfig(); err != nil {
				t.Fatal(err)
			}
			if status, err := config.ProjectTrust(root); err != nil || status != tc.saved {
				t.Fatalf("later trust change was overridden: %s, %v", status, err)
			}
		})
	}
}

func TestOpenReviewSessionPersistsScope(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, tc := range []struct {
		name   string
		staged bool
		args   []string
	}{
		{"working tree", false, nil},
		{"staged", true, []string{"--staged"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := &reviewMode{ref: "HEAD", staged: tc.staged,
				files: []git.FileChange{{Path: "change.go", Status: git.StatusModified}}}
			sess, err := openReviewSession(&config.Config{Output: t.TempDir()}, mode)
			if err != nil {
				t.Fatal(err)
			}
			reloaded, err := review.OpenSessionAt(sess.Key, sess.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if cj := reloaded.CJ; cj.BaseRef != "HEAD" || !slices.Equal(cj.CliArgs, tc.args) || cj.ActiveDiffScope != "" {
				t.Errorf("resolved review scope = %q, %q, %q, want HEAD, %q, and no active diff scope",
					cj.BaseRef, cj.CliArgs, cj.ActiveDiffScope, tc.args)
			}
		})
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
				"1 unresolved comment",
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
	if !strings.Contains(payload.Prompt, "no changes requested") || !strings.Contains(payload.Prompt, "Review verdict: approve.") {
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

func TestReviewProjectRoots(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(config.GlobalPath(), `root_markers = [".project"]`)
	component := filepath.Join(root, "component")
	scratch := filepath.Join(component, "scratch")
	write(filepath.Join(component, "tracked.md"), "tracked\n")
	write(filepath.Join(component, ".project"), "")
	write(filepath.Join(scratch, "note.md"), "independent\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "component/tracked.md"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	t.Chdir(component)
	for _, tc := range []struct {
		name, want string
		mode       reviewMode
	}{
		{name: "Git diff", want: root, mode: reviewMode{source: &git.ReviewSource{Scope: "staged"}}},
		{name: "tracked component document", want: component, mode: reviewMode{docPath: "tracked.md"}},
		{name: "independent document", want: scratch, mode: reviewMode{docPath: "scratch/note.md"}},
		{name: "independent tree", want: scratch, mode: reviewMode{docPath: "scratch", docDirectory: true, tree: true}},
		{name: "attachment review", want: component, mode: reviewMode{patch: &git.Patch{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadReviewConfig(&tc.mode)
			if err != nil || cfg.ProjectRoot != tc.want || cfg.TrustRoot != tc.want {
				t.Fatalf("configuration = %+v, err = %v, want project %q", cfg, err, tc.want)
			}
		})
	}
	oldFocus := reviewFocus
	t.Cleanup(func() { reviewFocus = oldFocus })
	reviewFocus = "tracked.md:1"
	if err := withGitReviewDirectory(root, nil, func([]string) error {
		cwd, err := os.Getwd()
		if err != nil || cwd != root || reviewFocus != filepath.Join(component, "tracked.md")+":1" {
			t.Fatalf("cwd = %q, focus = %q, err = %v", cwd, reviewFocus, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestLinkedViewFileProject(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project, vault := filepath.Join(root, "project"), filepath.Join(root, "vault")
	for _, dir := range []string{filepath.Join(project, ".project"), filepath.Join(vault, ".obsidian")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(config.GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.GlobalPath(), []byte("root_markers = [\".project\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(vault, "note.md")
	if err := os.WriteFile(target, []byte("# Note\nsecond line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(project, "link.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	args := []string{link + ":2:3"}
	mode, err := resolveReviewMode([]string{link})
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := loadReviewConfig(mode); err != nil || cfg.TrustRoot != project {
		t.Fatalf("review configuration = %+v, %v", cfg, err)
	}
	args, err = resolveViewFile(args)
	if err != nil {
		t.Fatal(err)
	}
	mode, err = resolveReviewMode(args)
	if err != nil || !slices.Equal(args, []string{target, "+2:3"}) || mode.docPath != target || mode.focusPath != target {
		t.Fatalf("viewer mode = %+v, arguments = %v, error = %v", mode, args, err)
	}
	if cfg, err := loadReviewConfig(mode); err != nil || cfg.TrustRoot != vault || cfg.ProjectRoot != vault {
		t.Fatalf("viewer configuration = %+v, %v", cfg, err)
	}
}
