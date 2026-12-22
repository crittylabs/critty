package tui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-shellwords"

	"github.com/crittylabs/critty/v4/internal/config"
)

type editorFinishedMsg struct {
	path string
	err  error
}

type configEditorFinishedMsg struct {
	changed bool
	err     error
}

const configEditorNotice = "C-x C-c r RET reboots Critty to apply configuration changes."
const configEditorNoticeDuration = 3 * time.Second

func configEditorCommand() (*exec.Cmd, error) {
	path := config.GlobalPath()
	cmd, err := externalEditorCommand(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating config directory: %w", err)
	}
	return cmd, nil
}

func openConfigEditor() tea.Cmd {
	cmd, err := configEditorCommand()
	if err != nil {
		return func() tea.Msg { return configEditorFinishedMsg{err: err} }
	}
	path := config.GlobalPath()
	before, beforeErr := configEditorSnapshot(path)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			return configEditorFinishedMsg{err: fmt.Errorf("running $EDITOR: %w", err)}
		}
		if beforeErr != nil {
			return configEditorFinishedMsg{err: fmt.Errorf("checking configuration changes: %w", beforeErr)}
		}
		changed, err := configEditorChanged(path, before)
		return configEditorFinishedMsg{changed: changed, err: err}
	})
}

func configEditorSnapshot(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}

func configEditorChanged(path string, before []byte) (bool, error) {
	after, err := configEditorSnapshot(path)
	if err != nil {
		return false, fmt.Errorf("checking configuration changes: %w", err)
	}
	return (before == nil) != (after == nil) || !bytes.Equal(before, after), nil
}

func (m *AppModel) openExternalEditor() tea.Cmd {
	file, err := os.CreateTemp("", "critty-comment-*.md")
	if err != nil {
		return func() tea.Msg { return errMsg{fmt.Errorf("creating editor file: %w", err)} }
	}
	path := file.Name()
	if _, err := file.WriteString(m.modalTextarea.Value()); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return func() tea.Msg { return errMsg{fmt.Errorf("writing editor file: %w", err)} }
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return func() tea.Msg { return errMsg{fmt.Errorf("closing editor file: %w", err)} }
	}

	cmd, err := externalEditorCommand(path)
	if err != nil {
		_ = os.Remove(path)
		return func() tea.Msg { return errMsg{err} }
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorFinishedMsg{path: path, err: err}
	})
}

func externalEditorCommand(path string) (*exec.Cmd, error) {
	return sourceEditorCommand(path, 0)
}

func prepareSourceEditor(path string, line int, cleanup func()) sourceEditorReadyMsg {
	cmd, err := sourceEditorCommand(path, line)
	reloadPath := ""
	if cleanup == nil && err == nil {
		reloadPath = path
	}
	if err != nil && cleanup != nil {
		cleanup()
		cleanup = nil
	}
	return sourceEditorReadyMsg{cmd: cmd, cleanup: cleanup, err: err, reloadPath: reloadPath}
}

func (m *AppModel) finishSourceEditor(msg sourceEditorFinishedMsg) tea.Cmd {
	var cmds []tea.Cmd
	if msg.reloadPath != "" {
		if target := m.folder.target; m.folder.pane != nil && target != nil && within(target.dir, msg.reloadPath) {
			cmds = append(cmds, m.reloadFolderPreview())
		}
		if m.folder.pane == nil || !m.readOnly {
			cmds = append(cmds, m.requestReloadMode(false, true))
		}
	}
	if msg.err != nil {
		cmds = append(cmds, m.reportLocationError(msg.err.Error()))
	}
	return tea.Batch(cmds...)
}

func prepareSnapshotEditor(name string, line int, content string) sourceEditorReadyMsg {
	dir, err := os.MkdirTemp("", "critty-editor-")
	if err != nil {
		return sourceEditorReadyMsg{err: err}
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, filepath.Base(name))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		cleanup()
		return sourceEditorReadyMsg{err: err}
	}
	return prepareSourceEditor(path, line, cleanup)
}

var (
	editorGotoCache    sync.Map
	editorProbeTimeout = 2 * time.Second
)

func sourceEditorCommand(path string, line int) (*exec.Cmd, error) {
	editor := strings.TrimSpace(os.Getenv("EDITOR"))
	if editor == "" {
		editor = "vi"
	}
	args, err := shellwords.Parse(editor)
	if err != nil {
		return nil, fmt.Errorf("parsing $EDITOR: %w", err)
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("$EDITOR is empty")
	}
	if line > 0 {
		if editorSupportsGoto(editor, args) {
			args = append(args, "--goto", fmt.Sprintf("%s:%d", path, line))
		} else {
			args = append(args, fmt.Sprintf("+%d", line), path)
		}
	} else {
		args = append(args, path)
	}
	return exec.Command(args[0], args[1:]...), nil
}

func editorSupportsGoto(editor string, args []string) bool {
	if cached, ok := editorGotoCache.Load(editor); ok {
		return cached.(bool)
	}
	ctx, cancel := context.WithTimeout(context.Background(), editorProbeTimeout)
	defer cancel()
	helpArgs := append(append([]string(nil), args[1:]...), "--help")
	cmd := exec.CommandContext(ctx, args[0], helpArgs...)
	cmd.WaitDelay = 200 * time.Millisecond
	output, _ := cmd.CombinedOutput()
	supported := ctx.Err() == nil && helpHasGoto(string(output))
	editorGotoCache.Store(editor, supported)
	return supported
}

func helpHasGoto(help string) bool {
	for _, line := range strings.Split(help, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && strings.TrimSuffix(fields[0], ",") == "-g" {
			fields = fields[1:]
		}
		if len(fields) > 0 && strings.TrimSuffix(fields[0], ",") == "--goto" {
			return true
		}
	}
	return false
}

func (m *AppModel) finishExternalEdit(msg editorFinishedMsg) {
	defer func() { _ = os.Remove(msg.path) }()
	if msg.err != nil {
		m.err = fmt.Errorf("running $EDITOR: %w", msg.err)
		return
	}
	content, err := os.ReadFile(msg.path)
	if err != nil {
		m.err = fmt.Errorf("reading editor file: %w", err)
		return
	}
	text := string(content)
	if m.pathInputType() != "" {
		var valid bool
		text, valid = singleLinePath(text)
		if !valid {
			m.err = fmt.Errorf("path must be a single line")
			return
		}
	}
	m.replaceTextareaValue(text)
	if m.pathInputType() != "" {
		m.resizePathInput()
	}
	m.modalFocus = 0
	m.modalTextarea.Focus()
}
