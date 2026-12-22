package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestRebootExecutableCompletion(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	root := t.TempDir()
	bin, other := filepath.Join(root, "bin"), filepath.Join(root, "other")
	for _, dir := range []string{bin, other, filepath.Join(bin, "subdir")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{filepath.Join(bin, "critty-next"), filepath.Join(other, "critty-next"), filepath.Join(bin, "critty-stable"), filepath.Join(bin, "tool with space")} {
		if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "critty-doc"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", strings.Join([]string{bin, other}, string(os.PathListSeparator)))
	app.defaultReboot = func() string { return "critty" }
	app = openExitMenuForTest(t, app)
	app = pressKey(app, 'r')
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
	app, _ = updateApp(app, browserTestMessage[rebootCompletionMsg](t, cmd))
	d := app.exitMenu.reboot
	var names []string
	for _, item := range d.completion.items {
		names = append(names, item.name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"critty-next", "critty-stable"}) || !strings.Contains(ansi.Strip(app.View().Content), "critty-next") {
		t.Fatalf("unexpected command candidates: %v", names)
	}
	_, regions := app.renderExitMenu(app.exitMenuBackground().Content)
	_, rect, offset := d.completionLayout(regions, app.width, app.height)
	index := slices.IndexFunc(d.completion.items, func(item completionItem) bool { return item.name == "critty-next" })
	app = clickMouse(app, rect.left+2, rect.top+1+index-offset)
	if d.input.Value() != "critty-next" || app.RebootRequest().Executable != "" {
		t.Fatal("clicking completion did not select the executable without rebooting")
	}
	app = ctrlKey(app, 'x')
	app = pressKey(app, 'h')
	app, cmd = updateApp(app, tea.PasteMsg{Content: filepath.Join(root, "bi")})
	app, _ = updateApp(app, browserTestMessage[rebootCompletionMsg](t, cmd))
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyTab})
	if d.input.Value() != bin+"/" {
		t.Fatalf("directory candidate was not accepted: %q", d.input.Value())
	}
	app, _ = updateApp(app, browserTestMessage[rebootCompletionMsg](t, cmd))
	app, _ = updateApp(app, tea.PasteMsg{Content: "tool"})
	app = pressKey(app, tea.KeyTab)
	if d.input.Value() != filepath.Join(bin, "tool with space") {
		t.Fatalf("path completion changed the literal file name: %q", d.input.Value())
	}
}
