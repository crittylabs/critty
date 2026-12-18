package tui

import (
	"context"
	"io"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/config"
)

// ChooseProjectTrust returns Unknown when the user cancels.
func ChooseProjectTrust(ctx context.Context, tty io.ReadWriter, root string, opts ...tea.ProgramOption) (config.TrustStatus, error) {
	p := &trustPrompt{root: root, decision: config.Unknown}
	opts = append(opts, tea.WithContext(ctx), tea.WithInput(tty), tea.WithOutput(tty))
	if _, err := tea.NewProgram(p, opts...).Run(); err != nil {
		return config.Unknown, err
	}
	return p.decision, nil
}

const (
	cancelTrust = iota
	grantTrust
	denyTrust
)

type trustPrompt struct {
	root     string
	size     tea.WindowSizeMsg
	decision config.TrustStatus
	offset   int
}

func (p *trustPrompt) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (p *trustPrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.size = msg
	case tea.BackgroundColorMsg:
		initAdaptiveStylesWithBackground(msg.IsDark(), msg.Color)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "y":
			return p.choose(grantTrust)
		case "n":
			return p.choose(denyTrust)
		case "esc", "enter", "ctrl+c":
			return p, tea.Quit
		case "down", "j":
			p.offset++
		case "up", "k":
			p.offset--
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			p.offset--
		case tea.MouseWheelDown:
			p.offset++
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			_, regions := p.layout()
			for _, r := range regions {
				if r.rect.contains(msg.Mouse()) {
					return p.choose(r.action.focus)
				}
			}
		}
	}
	return p, nil
}

func (p *trustPrompt) choose(choice int) (tea.Model, tea.Cmd) {
	switch choice {
	case grantTrust:
		p.decision = config.Trusted
	case denyTrust:
		p.decision = config.Untrusted
	}
	return p, tea.Quit
}

func (p *trustPrompt) View() tea.View {
	view, _ := p.layout()
	return view
}

func (p *trustPrompt) layout() (tea.View, []modalMouseRegion) {
	w, h := p.size.Width, p.size.Height
	if w <= 0 || h <= 0 {
		return tea.NewView(""), nil
	}
	width := min(72, w)
	buttons, regions := layoutModalActions([]modalButtonSpec{
		{rendered: renderButton("Cancel", "esc", modalBtnPrimaryLabel, modalBtnNormalKey), action: modalMouseAction{focus: cancelTrust}},
		{rendered: renderButton("Trust", "y", modalBtnNormalLabel, modalBtnNormalKey), action: modalMouseAction{focus: grantTrust}},
		{rendered: renderButton("Don't trust", "n", modalBtnNormalLabel, modalBtnNormalKey), action: modalMouseAction{focus: denyTrust}},
	}, width, 0)
	body := "Trust this project?\n" + strconv.Quote(p.root) + "\n\nCritty remembers your choice for this directory.  Cancel to keep the current decision."
	lines := strings.Split(ansi.Wrap(body, width, ""), "\n")
	available := max(0, h-lipgloss.Height(buttons))
	if len(lines) > available {
		p.offset = min(max(0, p.offset), len(lines)-available)
		lines = lines[p.offset : p.offset+available]
	} else {
		p.offset = 0
	}
	box := lipgloss.NewStyle().Width(width).Render(strings.Join(append(lines, buttons), "\n"))
	x, y := max(0, (w-lipgloss.Width(box))/2), max(0, (h-lipgloss.Height(box))/2)+len(lines)
	for i := range regions {
		regions[i].rect.translate(x, y)
	}
	v := tea.NewView(lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box))
	v.AltScreen, v.MouseMode = true, tea.MouseModeAllMotion
	return v, regions
}
