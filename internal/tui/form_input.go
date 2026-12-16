package tui

import (
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v3/internal/form"
)

func (m *AppModel) pathInputType() form.InputType {
	if m.modal == formTextModal {
		if _, item := m.editingFormItem(); item != nil {
			return item.Type
		}
	}
	return ""
}

// Path values have one logical line; long names can wrap within the editor.
func (m *AppModel) resizePathInput() {
	m.modalTextarea.SetHeight(min(6, max(1, m.modalTextarea.LineInfo().Height)))
}

func (m *AppModel) updateModalTextarea(msg tea.Msg) tea.Cmd {
	defer m.recordTextareaEdit(m.textareaSnapshot())
	return m.applyTextareaInput(msg)
}

func (m *AppModel) applyTextareaInput(msg tea.Msg) tea.Cmd {
	if _, ok := msg.(tea.PasteMsg); ok {
		m.editorMark = false
	}
	pathInput := m.pathInputType() != ""
	if press, ok := msg.(tea.KeyPressMsg); ok && isPathBackspace(press, m.modalTextarea.HasSelection()) &&
		m.backspaceTextareaPath(pathInput) {
		if pathInput {
			m.resizePathInput()
		}
		return nil
	}
	if pathInput {
		if press, ok := msg.(tea.KeyPressMsg); ok {
			if key.Matches(press, m.modalTextarea.KeyMap.InsertNewline) {
				m.modalSubmit()
				return nil
			}
		}
		if paste, ok := msg.(tea.PasteMsg); ok {
			text, valid := singleLinePath(paste.Content)
			if !valid {
				m.clipboardStatus = "Path must be a single line"
				return nil
			}
			msg = tea.PasteMsg{Content: text}
		}
	}
	var cmd tea.Cmd
	handled := false
	if press, ok := msg.(tea.KeyPressMsg); ok {
		cmd, handled = m.moveTextareaJapaneseWord(press)
		handled = handled || m.endTextareaOnLastRow(press)
	}
	if !handled {
		m.modalTextarea, cmd = m.modalTextarea.Update(msg)
	}
	if pathInput {
		m.resizePathInput()
	}
	return cmd
}

// endTextareaOnLastRow moves down from the last row to the end of the text,
// as Emacs does when there is no line below.
func (m *AppModel) endTextareaOnLastRow(msg tea.KeyPressMsg) bool {
	editor := &m.modalTextarea
	if !editor.Focused() || !key.Matches(msg, editor.KeyMap.LineNext) {
		return false
	}
	if info := editor.LineInfo(); editor.Line() < editor.LineCount()-1 || info.RowOffset < info.Height-1 {
		return false
	}
	editor.CursorEnd()
	return true
}

func (m *AppModel) moveTextareaJapaneseWord(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	editor := &m.modalTextarea
	if !editor.Focused() {
		return nil, false
	}
	bindings := editor.KeyMap
	selecting := key.Matches(msg, bindings.SelectWordBackward, bindings.SelectWordForward)
	step, arrow := 1, tea.KeyRight
	switch {
	case key.Matches(msg, bindings.WordBackward, bindings.SelectWordBackward):
		step, arrow = -1, tea.KeyLeft
	case !key.Matches(msg, bindings.WordForward, bindings.SelectWordForward):
		return nil, false
	}

	row, col := editor.Line(), editor.Column()
	value := editor.Value()
	lines := strings.Split(value, "\n")
	cursor := col
	for _, line := range lines[:row] {
		cursor += utf8.RuneCountInString(line) + 1
	}
	target, ok := japaneseEditorWordTarget([]rune(value), cursor, step)
	if !ok {
		return nil, false
	}
	targetRow, targetCol := 0, target
	for _, line := range lines {
		length := utf8.RuneCountInString(line)
		if targetCol <= length {
			break
		}
		targetRow++
		targetCol -= length + 1
	}
	if !selecting {
		editor.ClearSelection()
		if row == targetRow {
			editor.SetCursorColumn(targetCol)
		} else {
			setTextareaCursorAt(editor, targetRow, targetCol)
		}
		var cmd tea.Cmd
		*editor, cmd = editor.Update(nil)
		return cmd, true
	}

	// Shift-arrow updates the textarea's selection anchor and head
	// while keeping its grapheme and viewport handling.
	movement := tea.KeyPressMsg{Code: arrow, Mod: tea.ModShift}
	var cmd tea.Cmd
	for cmp.Or(cmp.Compare(row, targetRow), cmp.Compare(col, targetCol)) == -step {
		*editor, cmd = editor.Update(movement)
		nextRow, nextCol := editor.Line(), editor.Column()
		if nextRow == row && nextCol == col {
			break
		}
		row, col = nextRow, nextCol
	}
	return cmd, true
}

func isPathBackspace(msg tea.KeyPressMsg, selected bool) bool {
	return msg.Code == tea.KeyBackspace && msg.Mod == 0 && !selected
}

func (m *AppModel) backspaceTextareaPath(pathInput bool) bool {
	value, row, cursor := m.modalTextarea.Value(), m.modalTextarea.Line(), m.modalTextarea.Column()
	if pathInput {
		if parent, ok := deletePathComponent(value, cursor); ok {
			m.setTextareaValueAt(parent, row, utf8.RuneCountInString(parent))
			return true
		}
		return false
	}
	lines := strings.Split(value, "\n")
	line := []rune(lines[row])
	if cursor == 0 || line[cursor-1] != '/' || cursor < len(line) && !unicode.IsSpace(line[cursor]) {
		return false
	}
	token, ok := findCompletionToken(line, cursor)
	if !ok || token.dir == "~/" {
		return false
	}
	parent, ok := deletePathComponent(token.raw, cursor-token.start-1)
	if !ok {
		return false
	}
	lines[row] = string(line[:token.start+1]) + parent + string(line[cursor:])
	m.setTextareaValueAt(strings.Join(lines, "\n"), row, token.start+1+utf8.RuneCountInString(parent))
	return true
}

// deletePathComponent finds the parent path when the cursor follows a trailing slash.
func deletePathComponent(value string, cursor int) (string, bool) {
	if !strings.HasSuffix(value, "/") || cursor != utf8.RuneCountInString(value) {
		return "", false
	}
	path := strings.TrimRight(value, "/")
	if path == "~" || path == filepath.VolumeName(value) {
		return "", false
	}
	return path[:strings.LastIndexByte(path, '/')+1], true
}

// Clipboard and external editors commonly append a final line ending.
func singleLinePath(text string) (string, bool) {
	text = strings.TrimRight(text, "\r\n")
	return text, !strings.ContainsAny(text, "\r\n")
}

type formPathInfo struct {
	missing       bool
	parentMissing bool
	directory     bool
	err           error
}

type formPathState struct {
	value, cwd string
	checked    bool
	info       formPathInfo
}

func (m *AppModel) formPathLookup(path string) (string, error) {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	return m.sourcePath(path), nil
}

func (m *AppModel) inspectFormPath(path string) formPathInfo {
	lookup, err := m.formPathLookup(path)
	if err != nil {
		return formPathInfo{err: err}
	}
	info, err := os.Stat(lookup)
	if err == nil {
		return formPathInfo{directory: info.IsDir()}
	}
	if !os.IsNotExist(err) {
		return formPathInfo{err: err}
	}
	_, parentErr := os.Stat(filepath.Dir(lookup))
	return formPathInfo{missing: true, parentMissing: os.IsNotExist(parentErr)}
}

func (m *AppModel) refreshPathInfo() {
	if m.pathInputType() == "" {
		m.pathInfo = formPathState{}
		return
	}
	value := m.modalTextarea.Value()
	cwd := m.session.Meta.WorkingDirectory()
	if m.pathInfo.checked && m.pathInfo.value == value && m.pathInfo.cwd == cwd {
		return
	}
	m.pathInfo = formPathState{value: value, cwd: cwd, checked: true}
	if value != "" && !strings.ContainsAny(value, "\r\n") {
		m.pathInfo.info = m.inspectFormPath(value)
	}
}

func missingPathNotice(kind form.InputType, info formPathInfo) string {
	if info.parentMissing {
		return "Parent directory does not exist"
	}
	switch kind {
	case form.InputFile:
		return "File does not exist"
	case form.InputDirectory:
		return "Directory does not exist"
	default:
		return "Path does not exist"
	}
}

func (m AppModel) pathNotice() (string, color.Color) {
	if m.pathInputType() == "" {
		return "", nil
	}
	if m.clipboardStatus != "" {
		return m.clipboardStatus, lipgloss.Red
	}
	_, item := m.editingFormItem()
	if item == nil || item.Type == "" || !m.pathInfo.info.missing {
		return "", nil
	}
	tint := textColors.cyan
	if m.pathInfo.info.parentMissing {
		tint = warning
	}
	if item.Existing {
		tint = lipgloss.Red
	}
	return missingPathNotice(item.Type, m.pathInfo.info), tint
}

// New paths are valid unless the field explicitly requires an existing one.
func (m *AppModel) validateFormPath(item form.Item, path string) error {
	if strings.ContainsAny(path, "\r\n") {
		return fmt.Errorf("Path must be a single line")
	}
	if path == "" {
		return nil
	}
	if item.Type == form.InputFile && strings.HasSuffix(path, "/") {
		return fmt.Errorf("File path must not end with /")
	}
	info := m.inspectFormPath(path)
	if info.err != nil {
		return fmt.Errorf("Cannot check path: %w", info.err)
	}
	if info.missing {
		if item.Existing {
			return errors.New(missingPathNotice(item.Type, info))
		}
		return nil
	}
	if item.Type == form.InputFile && info.directory {
		return fmt.Errorf("File path points to a directory")
	}
	if item.Type == form.InputDirectory && !info.directory {
		return fmt.Errorf("Directory path points to a file")
	}
	return nil
}
