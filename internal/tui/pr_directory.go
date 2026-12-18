package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/clipboard"
	"github.com/crittylabs/critty/v4/internal/form"
)

type PRDirectoryOptions struct {
	Directory  string
	Repository string
	Checkout   string
	Clone      bool
	Matches    func(string) bool
}

// ChoosePRDirectory returns the workspace and whether it needs a clone.
// An empty path means the user closed the dialog.
func ChoosePRDirectory(ctx context.Context, tty io.ReadWriter, options PRDirectoryOptions, programOptions ...tea.ProgramOption) (string, bool, error) {
	model := newPRDirectory(options)
	programOptions = append(programOptions, tea.WithContext(ctx), tea.WithInput(tty), tea.WithOutput(tty))
	final, err := tea.NewProgram(model, programOptions...).Run()
	if err != nil {
		return "", false, err
	}
	selected := final.(*prDirectory)
	return selected.result, selected.result != "" && selected.choice == prDirectoryCheckout && selected.Clone, nil
}

const (
	prDirectoryCheckout = iota
	prDirectoryLocal
	prDirectoryOther
	prDirectoryInput
	prDirectoryAccept
	prDirectoryCancel
	prDirectoryComplete
)

type prDirectory struct {
	PRDirectoryOptions
	home          string
	editor        lineEditor
	ring          killRing
	completion    completionState
	choice        int
	width, height int
	create        string
	notice        string
	result        string
}

func newPRDirectory(options PRDirectoryOptions) *prDirectory {
	home, _ := os.UserHomeDir()
	m := &prDirectory{PRDirectoryOptions: options, home: home, choice: prDirectoryLocal}
	m.resetEditor()
	if options.Checkout != "" {
		m.choice = prDirectoryCheckout
	}
	return m
}

func (m *prDirectory) resetEditor() {
	parent, _ := abbreviateHome(filepath.ToSlash(filepath.Dir(m.Directory)), m.home)
	if !strings.HasSuffix(parent, "/") {
		parent += "/"
	}
	m.editor = newLineEditor(parent, 0)
}

func (m *prDirectory) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m *prDirectory) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.refreshCompletion()
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		initAdaptiveStylesWithBackground(msg.IsDark(), msg.Color)
	case tea.KeyPressMsg:
		return m, m.key(msg)
	case tea.PasteMsg:
		if m.create == "" && m.editor.Focused() {
			if path, ok := singleLinePath(msg.Content); ok {
				m.editor.paste(path)
				m.notice = ""
			} else {
				m.notice = "Enter a single directory path."
			}
		}
	case lineEditorPasteMsg:
		if m.editor.Focused() && m.create == "" {
			if msg.err != nil {
				m.notice = msg.err.Error()
			} else {
				return m.Update(tea.PasteMsg{Content: msg.text})
			}
		}
	case tea.MouseClickMsg:
		if msg.Mouse().Button == tea.MouseLeft {
			return m, m.click(msg.Mouse())
		}
	case tea.MouseMotionMsg:
		if m.editor.dragging {
			_, regions := m.layout()
			for _, r := range regions {
				if r.action.focus == prDirectoryInput {
					m.editor.drag(msg.Mouse().X-r.rect.left, r.rect.right-r.rect.left)
				}
			}
		}
	case tea.MouseReleaseMsg:
		m.editor.release()
	}
	return m, nil
}

func (m *prDirectory) key(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+c", "ctrl+g":
		return tea.Quit
	}
	if m.completion.handleKey(msg, m.complete) {
		return nil
	}
	switch msg.String() {
	case "esc":
		return m.back()
	case "enter":
		return m.accept()
	}
	if m.create != "" {
		return nil
	}
	switch msg.String() {
	case "up", "shift+tab":
		return m.move(-1)
	case "down":
		return m.move(1)
	case "tab":
		if !m.editor.Focused() {
			return m.move(1)
		}
		m.complete()
	default:
		if !m.editor.Focused() {
			return nil
		}
		m.notice = ""
		if redo, ok := editHistoryKey(msg); ok {
			m.editor.restore(redo)
			m.ring.interrupt()
			return nil
		}
		if msg.String() == "ctrl+v" || msg.String() == "alt+v" {
			return func() tea.Msg {
				value, err := clipboard.ReadText()
				return lineEditorPasteMsg{text: value, err: err}
			}
		}
		if isPathBackspace(msg, m.editor.hasSelection()) {
			if value, ok := deletePathComponent(m.editor.Value(), m.editor.Position()); ok {
				m.editor.replace(value)
				m.ring.interrupt()
				return nil
			}
		}
		return m.editor.edit(msg, &m.ring)
	}
	return nil
}

func (m *prDirectory) move(delta int) tea.Cmd {
	choice := m.choice + delta
	if choice == prDirectoryCheckout && m.Checkout == "" {
		choice += delta
	}
	if choice < prDirectoryCheckout || choice > prDirectoryOther {
		return nil
	}
	return m.selectChoice(choice)
}

func (m *prDirectory) selectChoice(choice int) tea.Cmd {
	m.choice = choice
	m.notice = ""
	if choice == prDirectoryOther {
		return m.editor.Focus()
	}
	m.editor.Blur()
	return nil
}

func (m *prDirectory) back() tea.Cmd {
	if m.create != "" {
		m.create, m.notice = "", ""
		return nil
	}
	return tea.Quit
}

func (m *prDirectory) accept() tea.Cmd {
	m.notice = ""
	if m.create != "" {
		if err := os.MkdirAll(m.create, 0o755); err != nil {
			m.notice = err.Error()
			return nil
		}
		m.result = m.create
		return tea.Quit
	}
	switch m.choice {
	case prDirectoryLocal:
		m.result = m.Directory
		return tea.Quit
	case prDirectoryCheckout:
		m.result = m.Checkout
		return tea.Quit
	}
	if m.editor.Value() == "" {
		m.notice = "Enter a directory path."
		return nil
	}
	path, err := workspacePath(m.Directory, m.editor.Value())
	if err != nil {
		m.notice = err.Error()
		return nil
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		m.create = path
	case err != nil:
		m.notice = err.Error()
	case !info.IsDir():
		m.notice = "That path points to a file."
	default:
		if current, err := os.Stat(m.Directory); err == nil && os.SameFile(current, info) {
			m.result = m.Directory
			return tea.Quit
		}
		if m.Matches(path) {
			m.result = path
			return tea.Quit
		}
		m.Directory = path
		m.resetEditor()
		return m.selectChoice(prDirectoryLocal)
	}
	return nil
}

func workspacePath(cwd, path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(path, "~")), nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	return filepath.Clean(path), nil
}

func (m *prDirectory) refreshCompletion() {
	c := &m.completion
	if !m.editor.Focused() || m.create != "" {
		*c = completionState{listing: c.listing}
		return
	}
	key := completionKey{line: m.editor.Value(), column: m.editor.Position(), kind: form.InputDirectory}
	c.refresh(key, func(token completionToken) []completionItem {
		if dir, err := workspacePath(m.Directory, token.dir); err == nil {
			return c.listing.items(dir, token.query, key.kind)
		}
		return nil
	})
}

func (m *prDirectory) complete() {
	c := &m.completion
	if c.dismissed {
		c.key, c.dismissed = completionKey{}, false
	}
	m.refreshCompletion()
	if !c.active() {
		m.notice = "No matching directories."
		return
	}
	m.notice = ""
	line := []rune(c.key.line)
	end := pathCompletionEnd(line, c.key.column, true)
	label := c.items[max(0, c.selected)].label()
	m.editor.replace(string(line[:c.token.queryStart]) + label + string(line[end:]))
	m.editor.SetCursor(c.token.queryStart + len([]rune(label)))
}

func (m *prDirectory) click(mouse tea.Mouse) tea.Cmd {
	_, regions := m.layout()
	for _, r := range regions {
		if !r.rect.contains(mouse) {
			continue
		}
		if r.action.pick {
			m.completion.click(mouse, r.rect, r.action.pickIndex, m.complete)
			return nil
		}
		switch r.action.focus {
		case prDirectoryLocal, prDirectoryCheckout, prDirectoryOther:
			return m.selectChoice(r.action.focus)
		case prDirectoryInput:
			cmd := m.selectChoice(prDirectoryOther)
			m.editor.click(mouse.X-r.rect.left, r.rect.right-r.rect.left)
			return cmd
		case prDirectoryAccept:
			return m.accept()
		case prDirectoryCancel:
			return m.back()
		case prDirectoryComplete:
			m.complete()
			return nil
		}
	}
	return nil
}

func (m *prDirectory) View() tea.View {
	view, _ := m.layout()
	return view
}

func (m *prDirectory) placeCompletion(view *tea.View, x, y, buttonTop, buttonLeft int) (modalMouseRegion, bool) {
	c := &m.completion
	if !c.active() {
		return modalMouseRegion{}, false
	}
	bottom, width := buttonTop, m.width
	rows := min(completionMenuRows, max(y, bottom-y-1)-2)
	if room := buttonLeft - x; room >= 12 && m.height-y-3 > 0 {
		bottom, width = m.height, room
		rows = min(completionMenuRows, m.height-y-3)
	}
	if rows < 1 || width < 5 {
		return modalMouseRegion{}, false
	}
	offset := max(c.offset, c.selected-rows+1)
	menu := renderCompletionMenuRows(c.items, c.selected, offset, width, rows)
	menu, rect := placeCompletionMenu(menu, x, y, m.width, bottom)
	if menu == "" {
		return modalMouseRegion{}, false
	}
	view.Content = lipgloss.NewCompositor(lipgloss.NewLayer(view.Content),
		lipgloss.NewLayer(menu).X(rect.left).Y(rect.top).Z(1)).Render()
	return modalMouseRegion{rect: rect, action: modalMouseAction{pick: true, pickIndex: offset}}, true
}

func wrapPRDirectoryPath(path string, width int) []string {
	var lines []string
	var line string
	for component := range strings.SplitAfterSeq(path, "/") {
		if line != "" && ansi.StringWidth(line+component) > width {
			lines = append(lines, line)
			line = ""
		}
		if ansi.StringWidth(component) > width {
			parts := strings.Split(ansi.Hardwrap(component, width, true), "\n")
			lines = append(lines, parts[:len(parts)-1]...)
			component = parts[len(parts)-1]
		}
		line += component
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func (m *prDirectory) layout() (tea.View, []modalMouseRegion) {
	if m.width < 5 || m.height < 5 {
		return tea.NewView(""), nil
	}
	spacious := m.height >= 19
	compact := m.height < 13
	padX, padY := modalStyle.GetPaddingLeft(), 0
	if spacious {
		padY = 1
	}
	width := max(1, min(120, m.width-2*padX-2))
	const pathIndent = "    "
	pathWidth := max(1, width-len(pathIndent))
	var lines []string
	var regions []modalMouseRegion
	wrap := func(value string) string {
		if compact {
			return ansi.Truncate(value, width, "…")
		}
		return lipgloss.Wrap(value, width, "")
	}
	row := func(content string, action int) {
		y := len(lines)
		lines = append(lines, strings.Split(content, "\n")...)
		regions = append(regions, modalMouseRegion{
			rect:   mouseRect{left: 0, top: y, right: width, bottom: len(lines)},
			action: modalMouseAction{focus: action},
		})
	}
	add := func(content string) {
		lines = append(lines, strings.Split(content, "\n")...)
	}
	space := func() {
		if spacious {
			lines = append(lines, "")
		}
	}
	ld := lipgloss.LightDark(terminalIsDark)
	pathStyle := lipgloss.NewStyle().Foreground(ld(headerPathCyan, textColors.cyan))
	inactivePathStyle := lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#68737d"), lipgloss.Color("#87919b")))
	warnStyle := lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#805600"), warning))
	titleStyle := warnStyle.Bold(true)
	titleText := "Repository mismatch"
	accept, cancel := "Continue", "Cancel"
	if m.create != "" {
		titleText, accept, cancel = "Create directory?", "Create", "Back"
	}
	dialog := AppModel{}
	title, closeRegion := dialog.modalTitleRow(titleStyle.Render(titleText), width)
	closeRegion.action.focus = prDirectoryCancel
	regions = append(regions, closeRegion)
	add(title)
	space()
	if m.create != "" {
		path, _ := abbreviateHome(m.create, m.home)
		add(pathStyle.Render(wrap(sanitizeLineText(path))))
	} else {
		if m.height >= 10 {
			add(warnStyle.Render(wrap("This directory has no Git remote for " + m.Repository + ".")))
		}
		space()
		choiceStyle := func(choice int) lipgloss.Style {
			if m.choice == choice {
				return pathStyle.Bold(true)
			}
			return inactivePathStyle
		}
		choiceRow := func(choice int, label, path string) {
			mark := "○ "
			selected := m.choice == choice
			if selected {
				mark = "● "
			}
			label = ansi.Truncate(mark+label, width, "")
			if selected {
				label = lipgloss.NewStyle().Bold(true).Render(label)
			}
			if path != "" {
				path, _ = abbreviateHome(path, m.home)
				path = sanitizeLineText(path)
				pathLines := []string{path}
				if excess := ansi.StringWidth(path) - pathWidth; excess > 0 {
					if compact || pathWidth < 4 {
						pathLines[0] = ansi.TruncateLeft(path, excess+1, "…")
					} else {
						pathLines = wrapPRDirectoryPath(path, pathWidth-1)
					}
				}
				style := choiceStyle(choice)
				for i, line := range pathLines {
					indent := pathIndent
					if i > 0 {
						indent = pathIndent[:len(pathIndent)-1] + inactivePathStyle.Render("↪")
					}
					label += "\n" + indent + style.Render(line)
					if i+1 < len(pathLines) {
						label += inactivePathStyle.Render("↩")
					}
				}
			}
			row(label, choice)
		}
		if m.Checkout != "" {
			label := "Existing checkout"
			if m.Clone {
				label = "New checkout"
				if m.choice == prDirectoryCheckout {
					accept = "Clone"
				}
			}
			choiceRow(prDirectoryCheckout, label, m.Checkout)
		}
		choiceRow(prDirectoryLocal, "Current directory", m.Directory)
		choiceRow(prDirectoryOther, "Choose directory", "")
		fieldWidth := pathWidth
		field, _ := m.editor.view(fieldWidth, "Directory path")
		fieldStyle := inactivePathStyle
		if m.editor.Focused() {
			fieldStyle = pathStyle.Background(buttonBackground)
		}
		field += strings.Repeat(" ", max(0, fieldWidth-lipgloss.Width(field)))
		row(pathIndent+fieldStyle.Render(field), prDirectoryInput)
		rect := &regions[len(regions)-1].rect
		rect.left, rect.right = len(pathIndent), len(pathIndent)+fieldWidth
	}
	if m.notice != "" {
		add(warnStyle.Render(ansi.Truncate(sanitizeLineText(m.notice), width, "…")))
	}
	space()
	specs := []modalButtonSpec{
		{rendered: renderButton(accept, "enter", modalBtnPrimaryLabel, modalBtnNormalKey), action: modalMouseAction{focus: prDirectoryAccept}},
	}
	if m.create == "" && m.editor.Focused() {
		specs = append(specs, modalButtonSpec{
			rendered: renderButton("Complete", "tab", modalBtnNormalLabel, modalBtnNormalKey),
			action:   modalMouseAction{focus: prDirectoryComplete},
		})
	}
	specs = append(specs, modalButtonSpec{
		rendered: renderButton(cancel, "esc", modalBtnNormalLabel, modalBtnNormalKey),
		action:   modalMouseAction{focus: prDirectoryCancel},
	})
	buttons, actions := layoutModalActions(specs, width, len(lines))
	lines = append(lines, buttons)
	regions = append(regions, actions...)

	content := lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n"))
	frame := modalStyle.UnsetWidth().Padding(padY, padX)
	if len(lines)+strings.Count(buttons, "\n")+frame.GetVerticalFrameSize()-1 > m.height {
		frame = frame.BorderTop(false).BorderBottom(false)
	}
	box := frame.Render(content)
	box, headerRows := dialog.embedModalHeader(box, frame, regions)
	// Place puts the extra cell on the right or bottom when centering.
	x := max(0, (m.width-lipgloss.Width(box))/2) + padX + 1
	y := max(0, (m.height-lipgloss.Height(box))/2) + padY + frame.GetBorderTopSize() - headerRows
	view := tea.NewView(lipgloss.Place(max(1, m.width), max(1, m.height), lipgloss.Center, lipgloss.Center, box))
	view.AltScreen, view.MouseMode = true, tea.MouseModeAllMotion
	input := mouseRect{}
	for i := range regions {
		r := &regions[i]
		r.rect.translate(x, y)
		if r.action.focus == prDirectoryInput {
			input = r.rect
			if cursor := m.editor.cursor(r.rect.right - r.rect.left); cursor != nil {
				cursor.X, cursor.Y = cursor.X+r.rect.left, r.rect.top
				view.Cursor = cursor
			}
		}
	}
	if view.Cursor != nil {
		buttonTop, buttonLeft := m.height, m.width
		for _, action := range actions {
			buttonTop = min(buttonTop, y+action.rect.top)
			buttonLeft = min(buttonLeft, x+action.rect.left)
		}
		if popup, ok := m.placeCompletion(&view, input.left, input.top, buttonTop, buttonLeft); ok {
			regions = append([]modalMouseRegion{popup}, regions...)
		}
	}
	return view, regions
}
