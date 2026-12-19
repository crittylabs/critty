package tui

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

func TestRevisionContextActivation(t *testing.T) {
	t.Setenv("EDITOR", "vi")
	editorGotoCache.Store("vi", false)
	t.Cleanup(func() { editorGotoCache.Delete("vi") })
	repo := newGitRepo(t)
	content := strings.Repeat("omitted above\n", 40) + "added\n" + strings.Repeat("omitted below\n", 80)
	if err := os.WriteFile("sample.txt", []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, repo, "add", "sample.txt")
	runGitIn(t, repo, "commit", "-qm", "Add sample")
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	source := &gitpkg.RevisionFiles{Directory: repo, Head: strings.TrimSpace(string(head))}
	if err := os.WriteFile("sample.txt", []byte("local changes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, split := range []bool{false, true} {
		m := patchApp(t, "diff --git a/sample.txt b/sample.txt\n--- a/sample.txt\n+++ b/sample.txt\n@@ -41 +41 @@\n-old\n+added\n@@ -91 +91 @@\n-second old\n+omitted below\n")
		m.revisionFiles = source
		m.split = split
		m.icons = icons.Set(split)
		m.focused = contentPane
		m.rebuildContent()
		if !strings.Contains(ansi.Strip(m.contentViewport.GetContent()), "Unchanged lines continue") {
			t.Fatal("missing continuation label at the end of the partial diff")
		}
		gap := lineRef{side: expandUp, line: 1}
		if !slices.Contains(m.visualLines(m.tab()), gap) {
			t.Fatalf("gap unavailable, split %v", split)
		}
		r, ok := m.contentRenderedRange(gap.side, gap.line, gap.line)
		if !ok {
			t.Fatal("no rendered gap")
		}
		screenRow := r.start - m.contentViewport.YOffset()
		var cmd tea.Cmd
		if split {
			left, top, _, _ := m.contentBounds()
			button := m.contentLayout.contextButtons[0]
			if button.action != gap {
				t.Fatalf("first button: %v", button)
			}
			if button.right-button.left != 3 {
				t.Fatalf("button spans %d cells", button.right-button.left)
			}
			m, cmd = clickMouseCmd(m, left+button.right-1, top+r.start-m.contentViewport.YOffset())
		} else {
			m.tab().cursorLine, m.tab().cursorSide = gap.line, gap.side
			m, cmd = pressKeyCmd(m, tea.KeyEnter)
		}
		if cmd == nil {
			t.Fatalf("no expand command, split %v", split)
		}
		m, _ = updateApp(m, cmd())
		if got := m.tab().doc.Content; m.tab().doc.HasLine(20) || !m.tab().doc.HasLine(21) || m.tab().doc.LineAt(40) != "omitted above" {
			t.Fatalf("expanded content %q, split %v; %s", got, split, m.locationError)
		}
		anchor, ok := m.contentRenderedRange("", 40, 40)
		if !ok || anchor.start-m.contentViewport.YOffset() != screenRow || m.tab().cursorLine != 40 {
			t.Fatalf("context row moved from %d to %d (line %d, split %v)", screenRow, anchor.start-m.contentViewport.YOffset(), m.tab().cursorLine, split)
		}
		up, down := "↥", "↧"
		action, first, last := expandDown, 42, 61
		if split {
			up, down = "󰞙", "󰞖"
			action, first, last = expandUp, 71, 90
		}
		view := ansi.Strip(m.contentViewport.GetContent())
		left, right := m.icons.Edge(icons.PillLeft), m.icons.Edge(icons.PillRight)
		if !strings.Contains(view, "49 unchanged lines") || !strings.Contains(view, left+up+right) || !strings.Contains(view, left+down+right) {
			t.Fatalf("missing context controls %q and %q", up, down)
		}
		actions := m.contextActions(m.tab(), 42)
		if !slices.Equal(actions, []lineRef{{side: expandDown, line: 42}, {side: expandUp, line: 42}}) {
			t.Fatalf("middle controls: %v", actions)
		}
		m.tab().cursorLine, m.tab().cursorSide = 42, expandDown
		if guide := m.footerSourceGuide(true); guide != "`RET` show more lines · `←`/`→` choose direction" {
			t.Fatalf("gap guide = %q", guide)
		}
		m.tab().cursorLine, m.tab().cursorSide = 41, ""
		for range 3 {
			m = pressKey(m, tea.KeyDown)
			if contextSide(m.tab().cursorSide) {
				break
			}
		}
		if m.tab().cursorLine != 42 || m.tab().cursorSide != expandDown {
			t.Fatalf("enter from above: %d %s", m.tab().cursorLine, m.tab().cursorSide)
		}
		m = pressKey(m, tea.KeyRight)
		if m.tab().cursorSide != expandUp {
			t.Fatal("Right did not select the upper expansion")
		}
		m = pressKey(m, tea.KeyDown)
		m = pressKey(m, tea.KeyUp)
		if m.tab().cursorLine != 42 || m.tab().cursorSide != expandUp {
			t.Fatalf("enter from below: %d %s", m.tab().cursorLine, m.tab().cursorSide)
		}
		if action == expandDown {
			m = pressKey(m, tea.KeyLeft)
		}
		m, cmd = pressKeyCmd(m, tea.KeyEnter)
		m, _ = updateApp(m, cmd())
		for n := 42; n <= 90; n++ {
			if m.tab().doc.HasLine(n) != (n >= first && n <= last) {
				t.Fatalf("%s revealed wrong part of the gap at %d", action, n)
			}
		}
		m, cmd = updateApp(m, tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
		ready := cmd().(sourceEditorReadyMsg)
		if ready.err != nil {
			t.Fatal(ready.err)
		}
		if ready.reloadPath != "" {
			t.Fatal("opening a temporary revision requested a reload")
		}
		if ready.cmd.Args[0] != "vi" || ready.cmd.Args[1] != fmt.Sprintf("+%d", m.tab().cursorLine) {
			t.Fatal(ready.cmd.Args)
		}
		file := ready.cmd.Args[len(ready.cmd.Args)-1]
		got, err := os.ReadFile(file)
		ready.cleanup()
		if err != nil || string(got) != content {
			t.Fatalf("viewing %q, %v", got, err)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("temporary revision survived cleanup: %v", err)
		}
	}
}
