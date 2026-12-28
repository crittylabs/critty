package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func openExitMenuForTest(t *testing.T, app AppModel) AppModel {
	t.Helper()
	app = ctrlKey(app, 'x')
	app = ctrlKey(app, 'c')
	if app.exitMenu == nil || !strings.Contains(ansi.Strip(app.View().Content), "Exit menu") {
		t.Fatal("C-x C-c did not open Exit menu")
	}
	return app
}

func TestExitMenuActions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key  tea.KeyPressMsg
		want modalType
		quit bool
	}{
		{tea.KeyPressMsg{Code: 'y'}, finishModal, false},
		{tea.KeyPressMsg{Code: 'q'}, finishModal, false},
		{tea.KeyPressMsg{Code: 'n'}, noModal, false},
		{tea.KeyPressMsg{Code: tea.KeyEscape}, noModal, false},
		{tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, noModal, false},
		{tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}, noModal, false},
		{tea.KeyPressMsg{Code: 'a'}, noModal, true},
	} {
		t.Run(tc.key.String(), func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 54, Height: 16})
			app = openExitMenuForTest(t, app)
			app, cmd := updateApp(app, tc.key)
			if app.exitMenu != nil || app.modal != tc.want || isQuit(cmd) != tc.quit {
				t.Fatalf("unexpected exit action: modal=%v quit=%t", app.modal, isQuit(cmd))
			}
		})
	}
}

func TestExitMenuShortcut(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app = pressKey(app, 'Q')
	if app.exitMenu == nil {
		t.Fatal("Q did not open Exit menu")
	}
	app = pressKey(app, 'n')
	app.openFileComment()
	app, _ = updateApp(app, tea.KeyPressMsg{Code: 'Q', Text: "Q"})
	if app.exitMenu != nil || app.modalTextarea.Value() != "Q" {
		t.Fatal("Q did not remain available for text input")
	}
}

func TestExitMenuEditorDraft(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.openFileComment()
	app.modalTextarea.SetValue("Draft comment")
	app.modalTextarea.CursorStart()
	app = openExitMenuForTest(t, app)
	app = ctrlKey(app, 'g')
	if app.modal != fileCommentModal || app.modalTextarea.Value() != "Draft comment" || app.modalTextarea.Column() != 0 {
		t.Fatal("cancel changed the draft editor")
	}
	app = openExitMenuForTest(t, app)
	app = pressKey(app, 'y')
	if app.modal != discardChangesModal {
		t.Fatal("Submit bypassed the unsaved draft confirmation")
	}
	app = pressKey(app, 'n')
	if app.modal != fileCommentModal || app.modalTextarea.Value() != "Draft comment" {
		t.Fatal("cancelling discard lost the draft")
	}
	app.defaultReboot = func() string { return "/original/critty" }
	app.resolveReboot = func(path string) (string, error) {
		if path != "/updated/critty" {
			return "", fmt.Errorf("executable not found")
		}
		return path, nil
	}
	app = openExitMenuForTest(t, app)
	app = pressKey(app, 'r')
	if app.exitMenu.reboot == nil || app.exitMenu.reboot.input.Value() != "/original/critty" || app.View().Cursor == nil {
		t.Fatal("Reboot did not open the executable path editor")
	}
	app = pressKey(app, tea.KeyEscape)
	if app.exitMenu == nil || app.exitMenu.reboot != nil {
		t.Fatal("Escape did not return to the Exit menu")
	}
	app = pressKey(app, 'r')
	app, cmd := updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if isQuit(cmd) || app.exitMenu.reboot == nil || app.exitMenu.reboot.problem == "" {
		t.Fatal("invalid executable did not leave the Reboot dialog open")
	}
	app = ctrlKey(app, 'x')
	app = pressKey(app, 'h')
	app, _ = updateApp(app, tea.PasteMsg{Content: "/updated/critty"})
	app = pressAltKey(app, '?')
	app = pressAltKey(app, '?')
	if app.exitMenu.reboot.input.Value() != "/updated/critty" {
		t.Fatal("Help changed the executable path")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !isQuit(cmd) || app.RebootRequest().Executable != "/updated/critty" {
		t.Fatal("Reboot did not request execution of the replacement binary")
	}
	if data, err := os.ReadFile(app.draftPath()); err != nil || !strings.Contains(string(data), "Draft comment") {
		t.Fatalf("reboot did not checkpoint the draft: %s, %v", data, err)
	}
}

func TestExitMenuHelpAndMouse(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "source\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 54, Height: 16})
	app = openExitMenuForTest(t, app)
	app = pressAltKey(app, '?')
	if app.dialogHelp == nil || !strings.Contains(ansi.Strip(app.View().Content), "Keyboard Help") {
		t.Fatal("M-? did not open Help over Exit menu")
	}
	app = pressAltKey(app, '?')
	if app.dialogHelp != nil || app.exitMenu == nil {
		t.Fatal("closing Help did not return to Exit menu")
	}
	_, regions := app.renderExitMenu(app.exitMenuBackground().Content)
	for _, region := range regions {
		if !region.action.dialog && !region.action.close && region.action.focus == exitCancel {
			app = clickMouse(app, region.rect.left, region.rect.top)
			if app.exitMenu != nil || app.modal != noModal {
				t.Fatal("Cancel button did not close Exit menu")
			}
			return
		}
	}
	t.Fatal("Cancel button not found")
}

func TestRebootClearedExecutableUsesDefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, executable string
		prepare          func(AppModel) AppModel
		clear            tea.KeyPressMsg
	}{
		{"backward word", "critty", nil, tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl}},
		{"forward word", "critty", func(app AppModel) AppModel { return ctrlKey(app, 'a') }, tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt}},
		{"selected path", "/original/critty", func(app AppModel) AppModel { return pressKey(ctrlKey(app, 'x'), 'h') }, tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "source\n")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			app.defaultReboot = func() string { return tc.executable }
			app.resolveReboot = func(path string) (string, error) {
				if path != "critty" {
					return "", fmt.Errorf("unexpected executable %q", path)
				}
				return path, nil
			}
			app = pressKey(openExitMenuForTest(t, app), 'r')
			if tc.prepare != nil {
				app = tc.prepare(app)
			}
			app, _ = updateApp(app, tc.clear)
			dialog := app.exitMenu.reboot
			if value := dialog.input.Value(); value != "" {
				t.Fatalf("executable was not cleared: %q", value)
			}
			view := ansi.Strip(app.View().Content)
			app, cmd := updateApp(app, tea.KeyPressMsg{Code: tea.KeyEnter})
			if !isQuit(cmd) || app.RebootRequest().Executable != "critty" {
				t.Fatalf("Enter did not reboot with critty: %s", dialog.problem)
			}
			if !strings.Contains(view, "> critty") || !strings.Contains(view, "default from PATH") {
				t.Fatal("the empty field did not identify critty as the PATH default")
			}
		})
	}
}

func TestRebootExecutablePlaceholderIsFaint(t *testing.T) {
	wasDark, background := terminalIsDark, terminalBackground
	t.Cleanup(func() { initAdaptiveStylesWithBackground(wasDark, background) })
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			initAdaptiveStyles(dark)
			app := setupPrivateAppWithDoc(t, "source\n")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			app = pressKey(openExitMenuForTest(t, app), 'r')
			fieldStyle := func(app AppModel) uv.Style {
				for line := range strings.SplitSeq(app.View().Content, "\n") {
					if strings.Contains(ansi.Strip(line), "> critty") {
						return sourceWordStyle(t, line, "critty")
					}
				}
				t.Fatal("missing executable field")
				return uv.Style{}
			}
			if style := fieldStyle(app); style.Attrs&uv.AttrFaint != 0 {
				t.Fatal("the executable input was faint")
			}
			app = ctrlKey(app, 'w')
			if style := fieldStyle(app); style.Attrs&uv.AttrFaint == 0 {
				t.Fatal("the executable placeholder was not faint")
			}
		})
	}
}

func TestExitMenuStartupTrust(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "source\n")
	app.defaultReboot = func() string { return "/updated/critty" }
	app.resolveReboot = func(path string) (string, error) { return path, nil }
	p := &trustPrompt{app: &app, root: "/project", size: tea.WindowSizeMsg{Width: 100, Height: 30}}
	open := func() {
		p.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
		p.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if p.exitMenu == nil || !strings.Contains(ansi.Strip(p.View().Content), "Exit menu") {
			t.Fatal("missing exit menu over the trust prompt")
		}
	}
	open()
	p.Update(tea.KeyPressMsg{Code: 'n'})
	if p.exitMenu != nil || !strings.Contains(ansi.Strip(p.View().Content), "Trust this project?") {
		t.Fatal("Cancel did not restore the trust prompt")
	}
	open()
	p.Update(tea.KeyPressMsg{Code: 'r'})
	if p.exitMenu.reboot == nil || !strings.Contains(ansi.Strip(p.View().Content), "Reboot Critty") {
		t.Fatal("missing Reboot dialog over the trust prompt")
	}
	_, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !isQuit(cmd) || p.RebootRequest().Executable != "/updated/critty" {
		t.Fatal("Reboot did not leave the startup prompt for the new executable")
	}
}
