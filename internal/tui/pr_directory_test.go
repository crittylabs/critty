package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestPRDirectorySelection(t *testing.T) {
	cwd := t.TempDir()
	other := filepath.Join(cwd, "other checkout")
	match := filepath.Join(other, "matching checkout")
	if err := os.MkdirAll(match, 0o755); err != nil {
		t.Fatal(err)
	}
	options := PRDirectoryOptions{
		Directory: cwd, Repository: "example/project",
		Matches: func(dir string) bool { return dir == match },
	}

	t.Run("select current directory through the path field", func(t *testing.T) {
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(cwd, alias); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{".", cwd, alias} {
			m := newPRDirectory(options)
			m.selectChoice(prDirectoryOther)
			m.editor.SetValue(path)
			if cmd := m.accept(); cmd == nil || m.result != cwd {
				t.Fatalf("choosing %q selected %q, want %q", path, m.result, cwd)
			}
		}
	})

	t.Run("follow a mismatched directory then complete a matching checkout", func(t *testing.T) {
		m := newPRDirectory(options)
		m.width, m.height = 55, 17
		m.selectChoice(prDirectoryOther)
		m.editor.SetValue("other checkout")
		if cmd := m.accept(); cmd != nil || m.Directory != other || m.editor.Focused() || m.result != "" {
			t.Fatalf("after mismatch: directory=%q selected=%q", m.Directory, m.result)
		}
		if got := m.editor.Value(); got != filepath.ToSlash(cwd)+"/" {
			t.Fatalf("initial path after changing directory = %q", got)
		}
		m.selectChoice(prDirectoryOther)
		m.editor.SetValue("match")
		m.complete()
		if got := m.editor.Value(); got != "matching checkout/" {
			t.Fatalf("completion = %q", got)
		}
		if cmd := m.accept(); cmd == nil || m.result != match {
			t.Fatalf("matching checkout: selected=%q cmd=%v", m.result, cmd != nil)
		}
	})

	t.Run("ghq suggestion is selected and accepts by mouse", func(t *testing.T) {
		options.Checkout = match
		for _, size := range [][2]int{{49, 13}, {73, 21}, {32, 9}} {
			m := newPRDirectory(options)
			m.width, m.height = size[0], size[1]
			view, regions := m.layout()
			if !strings.Contains(ansi.Strip(view.Content), "● Existing checkout") || view.Cursor != nil {
				t.Fatalf("suggestion was not focused at %v:\n%s", size, view.Content)
			}
			for _, region := range regions {
				if region.action.focus != prDirectoryAccept {
					continue
				}
				line := strings.Split(ansi.Strip(view.Content), "\n")[region.rect.top]
				if !strings.HasPrefix(strings.TrimSpace(ansi.Cut(line, region.rect.left, region.rect.right)), "Continue") {
					t.Fatalf("mouse target does not start at Continue at %v: %q", size, line)
				}
				cmd := m.click(tea.Mouse{X: region.rect.left, Y: region.rect.top, Button: tea.MouseLeft})
				if cmd == nil || m.result != match {
					t.Fatalf("mouse accepted %q", m.result)
				}
			}
			if m.result == "" {
				t.Fatal("missing Continue button")
			}
		}
	})

	t.Run("new checkout is first and only the directory input has a completion button", func(t *testing.T) {
		options.Checkout = filepath.Join(cwd, "new checkout")
		options.Clone = true
		m := newPRDirectory(options)
		m.width, m.height = 73, 21
		m.home = cwd
		m.Directory = filepath.Join(cwd, "project")
		m.resetEditor()
		view := ansi.Strip(m.View().Content)
		checkout := strings.Index(view, "● New checkout")
		current := strings.Index(view, "○ Current directory")
		if checkout < 0 || current < checkout || !strings.Contains(view, "Clone RET") || strings.Contains(view, "Complete") {
			t.Fatalf("unexpected choices:\n%s", view)
		}
		lines := strings.Split(view, "\n")
		for i, line := range lines {
			if !strings.Contains(line, "● New checkout") {
				continue
			}
			marker := ansi.StringWidth(line[:strings.Index(line, "●")])
			for offset, path := range map[int]string{1: "~/new checkout", 3: "~/project", 5: "~/"} {
				if got := strings.TrimRight(ansi.Cut(lines[i+offset], marker, ansi.StringWidth(lines[i+offset])), " │"); got != "    "+path {
					t.Fatalf("path on row %d = %q, want %q", offset, got, path)
				}
			}
		}
		m.Checkout = filepath.Join(cwd, strings.Repeat("subdirectory/", 6), "project")
		view = ansi.Strip(m.View().Content)
		if !strings.Contains(view, "/↩") || !strings.Contains(view, "│"+strings.Repeat(" ", modalStyle.GetPaddingLeft()+3)+"↪") {
			t.Fatalf("missing wrap markers at the path indent:\n%s", view)
		}
		m.move(1)
		if view := ansi.Strip(m.View().Content); !strings.Contains(view, "● Current directory") || strings.Contains(view, "Complete") {
			t.Fatalf("current directory not selected:\n%s", view)
		}
		m.move(1)
		if !m.editor.Focused() || m.editor.Value() != "~/" {
			t.Fatalf("directory input focused=%v, value=%q", m.editor.Focused(), m.editor.Value())
		}
		if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Complete TAB") {
			t.Fatalf("directory input has no completion button:\n%s", view)
		}
	})
}

func TestPRDirectoryCreationWaitsForConfirmation(t *testing.T) {
	cwd := t.TempDir()
	m := newPRDirectory(PRDirectoryOptions{
		Directory: cwd, Matches: func(string) bool { return false },
	})
	m.selectChoice(prDirectoryOther)
	m.editor.SetValue("new/directory")
	path := filepath.Join(cwd, "new", "directory")
	if cmd := m.accept(); cmd != nil || m.create != path || m.result != "" {
		t.Fatalf("creation prompt: path=%q result=%q", m.create, m.result)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory already exists: %v", err)
	}
	if cmd := m.back(); cmd != nil || m.create != "" || m.editor.Value() != "new/directory" {
		t.Fatal("Back did not restore the directory input")
	}
	m.accept()
	if cmd := m.accept(); cmd == nil || m.result != path {
		t.Fatalf("created directory: selected=%q", m.result)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("directory was not created: %v", err)
	}
}

func TestPRDirectoryPathWrappingPreservesComponentsAndSpaces(t *testing.T) {
	const path = "~/projects/sample checkout/README"
	lines := wrapPRDirectoryPath(path, 17)
	if got := strings.Join(lines, "\n"); got != "~/projects/\nsample checkout/\nREADME" {
		t.Fatalf("wrapped path = %q", got)
	}
	const wide = "~/projects/長い フォルダ名/"
	lines = wrapPRDirectoryPath(wide, 9)
	if got := strings.Join(lines, ""); got != wide {
		t.Fatalf("wrapped path lost characters: %q", lines)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 9 {
			t.Fatalf("wrapped line exceeds width: %q", line)
		}
	}
}

func TestPRDirectoryCompletionMenuMouseAndKeyboard(t *testing.T) {
	cwd := t.TempDir()
	for _, dir := range []string{"Alpha", "Beta"} {
		if err := os.Mkdir(filepath.Join(cwd, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := newPRDirectory(PRDirectoryOptions{Directory: cwd})
	m.width, m.height = 73, 21
	m.selectChoice(prDirectoryOther)
	m.editor.SetValue("")
	m.refreshCompletion()
	view, regions := m.layout()
	if len(regions) == 0 || !regions[0].action.pick || !strings.Contains(ansi.Strip(view.Content), "Beta/") {
		t.Fatalf("completion menu is missing:\n%s", view.Content)
	}
	r := regions[0].rect
	m.Update(tea.MouseClickMsg{X: r.left + 1, Y: r.top + 2, Button: tea.MouseLeft})
	if got := m.editor.Value(); got != "Beta/" {
		t.Fatalf("mouse completion = %q", got)
	}
	m.editor.SetValue("")
	m.refreshCompletion()
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := m.editor.Value(); got != "Beta/" || m.result != "" {
		t.Fatalf("keyboard completion = %q, submitted %q", got, m.result)
	}
}

func TestPRDirectoryBackspaceReturnsToParentCandidates(t *testing.T) {
	cwd := t.TempDir()
	project := filepath.Join(cwd, "My Project")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	m := newPRDirectory(PRDirectoryOptions{Directory: cwd})
	m.selectChoice(prDirectoryOther)
	m.editor.SetValue(project + "/")
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := m.editor.Value(); got != cwd+"/" {
		t.Fatalf("backspace left %q", got)
	}
	if items := m.completion.items; len(items) != 1 || items[0].label() != "My Project/" {
		t.Fatalf("expected parent candidates, got %v", items)
	}
}
