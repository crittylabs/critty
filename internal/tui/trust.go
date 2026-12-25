package tui

import (
	"context"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v4/internal/config"
)

// ChooseProjectTrust returns Unknown when the user cancels.
func ChooseProjectTrust(ctx context.Context, tty io.ReadWriter, root string, cfg *config.Config, opts ...tea.ProgramOption) (config.TrustStatus, error) {
	p := newTrustPrompt(root, cfg.RootMarkers, cfg.MarkdownFilters)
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
	grantTrustOnce
)

type trustPrompt struct {
	app                    *AppModel
	err                    error
	root                   string
	examples               []string
	size                   tea.WindowSizeMsg
	decision               config.TrustStatus
	current                config.TrustStatus
	offerAgent             string
	requireTrust           bool
	offset                 int
	help                   *helpOverlay
	configNotice           string
	configNoticeGeneration uint64
	exitPrefix             bool
	exitMenu               *exitMenuState
	reboot                 RebootRequest
}

// Trust persists across visits, including modes that do not run filters.
// Show examples from the project configuration without probing any commands.
func newTrustPrompt(root string, markers []string, filters config.MarkdownFilters) *trustPrompt {
	p := &trustPrompt{root: root, decision: config.Unknown}
	if root == "" || len(filters) == 0 {
		return p
	}
	location, _ := config.LocateProject(root, markers)
	project := projectAccess{root: root, markers: markers, git: location.Git}
	assignments := filters.ForTree(root)
	for _, dir := range slices.Sorted(maps.Keys(assignments)) {
		if !project.containsDirectory(dir, true) {
			continue
		}
		for _, filter := range assignments[dir] {
			if filter.Name == "" || slices.Contains(p.examples, filter.Name) {
				continue
			}
			p.examples = append(p.examples, filter.Name)
			if len(p.examples) == 3 {
				return p
			}
		}
	}
	return p
}

func (p *trustPrompt) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (p *trustPrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if press, ok := msg.(tea.KeyPressMsg); ok && key.Matches(press, keys.EditConfig) {
		return p, openConfigEditor()
	}
	if result, ok := msg.(configEditorFinishedMsg); ok {
		return p, p.finishConfigEdit(result, p.app != nil)
	}
	p.dismissConfigNotice(msg)
	if p.app != nil {
		if handled, cmd := p.handleExitMenu(msg); handled {
			return p, cmd
		}
	}
	if p.help != nil {
		if handled, close, cmd := p.help.input(p.helpContext(), msg, p.helpBackground); handled {
			if close {
				p.help = nil
			}
			return p, cmd
		}
		if size, ok := msg.(tea.WindowSizeMsg); ok {
			p.size = size
			p.help.resize(p.helpContext())
			return p, nil
		}
	} else if press, ok := msg.(tea.KeyPressMsg); ok && key.Matches(press, keys.Help) {
		m := p.helpContext()
		p.help = newHelpOverlay(&m)
		return p, nil
	} else if _, ok := msg.(helpLineEditorPasteMsg); ok {
		return p, nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "ctrl+c" {
		return p, tea.Quit
	}
	if choice, ok := p.input(msg); ok {
		return p.choose(choice)
	}
	return p, nil
}

type trustConfigNoticeExpiredMsg struct {
	prompt     *trustPrompt
	generation uint64
}

func (p *trustPrompt) finishConfigEdit(result configEditorFinishedMsg, canReboot bool) tea.Cmd {
	p.configNotice = ""
	if !result.changed && result.err == nil {
		return nil
	}
	p.configNotice = "Reopen Critty to apply configuration changes."
	if canReboot {
		p.configNotice = configEditorNotice
	}
	p.configNoticeGeneration++
	generation := p.configNoticeGeneration
	expire := tea.Tick(configEditorNoticeDuration, func(time.Time) tea.Msg {
		return trustConfigNoticeExpiredMsg{p, generation}
	})
	if result.err != nil {
		p.configNotice = "Config editor: " + result.err.Error()
		return tea.Batch(tea.Raw("\a"), expire)
	}
	return expire
}

func (p *trustPrompt) dismissConfigNotice(msg tea.Msg) {
	expired, ok := msg.(trustConfigNoticeExpiredMsg)
	if noticeDismissedBy(msg) || ok && expired.prompt == p && expired.generation == p.configNoticeGeneration {
		p.configNotice = ""
	}
}

func (p *trustPrompt) RebootRequest() RebootRequest { return p.reboot }

func (p *trustPrompt) handleExitMenu(msg tea.Msg) (bool, tea.Cmd) {
	if paste, ok := msg.(rebootEditorPasteMsg); ok {
		return true, p.exitMenu.finishRebootPaste(paste)
	}
	if completion, ok := msg.(rebootCompletionMsg); ok {
		return true, p.exitMenu.finishRebootCompletion(completion)
	}
	if menu := p.exitMenu; menu != nil && p.help == nil {
		if press, ok := msg.(tea.KeyPressMsg); ok && key.Matches(press, keys.Help) && menu.help != nil {
			return true, nil
		}
		handled, action, cmd := menu.handle(msg, func() []modalMouseRegion {
			_, regions := p.renderExitMenu()
			return regions
		}, p.size.Width, p.size.Height)
		if action == exitNoAction {
			return handled, cmd
		}
		switch action {
		case exitReboot:
			return true, menu.openReboot(p.app.defaultReboot, p.app.killRing)
		case exitCancelReboot:
			menu.reboot = nil
			return true, nil
		case exitConfirmReboot:
			dialog := menu.reboot
			resolve := p.app.resolveReboot
			if resolve == nil {
				return true, dialog.fail("Reboot is unavailable in this session.")
			}
			path, err := resolve(dialog.input.Value())
			if err != nil {
				return true, dialog.fail(err.Error())
			}
			p.exitMenu, p.help = nil, menu.help
			p.reboot.Executable = path
			return true, tea.Quit
		}
		p.exitMenu, p.help = nil, menu.help
		switch action {
		case exitSubmit, exitAbort:
			return true, tea.Quit
		}
		return true, nil
	}
	switch input := msg.(type) {
	case tea.KeyPressMsg:
		if p.exitPrefix {
			p.exitPrefix = false
			if input.String() == "ctrl+c" && p.exitMenu == nil {
				p.exitMenu = &exitMenuState{focus: exitCancel, help: p.help}
				p.help = nil
			}
			return true, nil
		}
		if input.String() == "ctrl+x" {
			p.exitPrefix = true
			return true, nil
		}
	case tea.MouseClickMsg, tea.PasteMsg, tea.BlurMsg:
		p.exitPrefix = false
	}
	return false, nil
}

func (p *trustPrompt) canTrustOnce() bool {
	return p.offerAgent == "" && (p.app != nil || p.current == config.Untrusted)
}

func (p *trustPrompt) input(msg tea.Msg) (int, bool) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.size = msg
	case tea.BackgroundColorMsg:
		initAdaptiveStylesWithBackground(msg.IsDark(), msg.Color)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "y":
			return grantTrust, true
		case "t":
			if p.canTrustOnce() {
				return grantTrustOnce, true
			}
		case "n":
			return denyTrust, true
		case "esc", "enter", "ctrl+c", "ctrl+g":
			return cancelTrust, true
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
					return r.action.focus, true
				}
			}
		}
	}
	return cancelTrust, false
}

func (p *trustPrompt) choose(choice int) (tea.Model, tea.Cmd) {
	if p.offerAgent != "" {
		return p.chooseAgentTrust(choice)
	}
	switch choice {
	case grantTrust, grantTrustOnce:
		p.decision = config.Trusted
	case denyTrust:
		p.decision = config.Untrusted
	}
	if p.app == nil {
		return p, tea.Quit
	}
	if choice != cancelTrust {
		if err := p.saveChoice(choice, p.decision); err != nil {
			p.err, p.offset = err, 0
			return p, tea.Raw("\a")
		}
	} else {
		p.decision = config.Untrusted
	}
	return p.startReview()
}

func (p *trustPrompt) saveChoice(choice int, status config.TrustStatus) error {
	if choice == grantTrustOnce {
		return config.SetProjectTrustForProcess(p.root, status)
	}
	return config.SetProjectTrust(p.root, status)
}

func (p *trustPrompt) chooseAgentTrust(choice int) (tea.Model, tea.Cmd) {
	status, err := p.readAgentTrustChoice(choice)
	if err != nil {
		p.err = err
		return p, tea.Raw("\a")
	}
	p.err = nil
	if status == config.Unknown {
		return p, nil
	}
	p.decision = status
	return p.startReview()
}

func (p *trustPrompt) readAgentTrustChoice(choice int) (config.TrustStatus, error) {
	if choice != cancelTrust {
		if err := config.SaveAgentTrustPreference(p.offerAgent, choice == grantTrust); err != nil {
			p.offset = 0
			return config.Unknown, err
		}
	}
	p.offerAgent, p.offset = "", 0
	// Re-read the current decision after the user chooses an option.  The
	// source record or a Critty override might have changed while asking.
	return config.ProjectTrust(p.root)
}

func (p *trustPrompt) startReview() (tea.Model, tea.Cmd) {
	if p.requireTrust && p.decision != config.Trusted {
		return p, tea.Quit
	}
	p.app.setProjectAccess(p.root, p.decision)
	return *p.app, tea.Batch(p.app.Init(), tea.RequestWindowSize)
}

func (m *AppModel) openTrustDialog() {
	if m.access == nil {
		return
	}
	p := newTrustPrompt(m.access.root, m.rootMarkers, m.reviewModel().trustFilters)
	p.size = tea.WindowSizeMsg{Width: m.width, Height: m.height}
	p.current = config.Untrusted
	if m.access.trusted {
		p.current = config.Trusted
	} else if config.InvokedByAgent() {
		decision, err := config.InteractiveProjectTrust(p.root)
		p.offerAgent, p.err = decision.OfferAgent, err
	}
	m.trustDialog = p
}

func (m *AppModel) updateTrustDialog(msg tea.Msg) tea.Cmd {
	p := m.trustDialog
	choice, ok := p.input(msg)
	if !ok {
		return nil
	}
	if p.offerAgent != "" {
		status, err := p.readAgentTrustChoice(choice)
		p.err = err
		if err != nil {
			return tea.Raw("\a")
		}
		if status != config.Trusted {
			return nil
		}
		m.trustDialog = nil
		return m.changeProjectTrust(status)
	}
	if choice == cancelTrust {
		m.trustDialog = nil
		return nil
	}
	status := config.Untrusted
	if choice == grantTrust || choice == grantTrustOnce {
		status = config.Trusted
	}
	if err := p.saveChoice(choice, status); err != nil {
		p.err, p.offset = err, 0
		return tea.Raw("\a")
	}
	m.trustDialog = nil
	if status == p.current {
		return nil
	}
	return m.changeProjectTrust(status)
}

func (p *trustPrompt) helpContext() AppModel {
	m := AppModel{readOnly: true}
	if p.app != nil {
		m = *p.app
	}
	m.width, m.height = p.size.Width, p.size.Height
	return m
}

func (p *trustPrompt) helpBackground() tea.View {
	if p.exitMenu != nil {
		view, _ := p.renderExitMenu()
		return view
	}
	view, _ := p.layout()
	return view
}

func (p *trustPrompt) renderExitMenu() (tea.View, []modalMouseRegion) {
	view, _ := p.layout()
	m := p.helpContext()
	if p.exitMenu.help != nil {
		view = p.exitMenu.help.view(m, view)
	}
	m.exitMenu, m.readOnly = p.exitMenu, true
	content, regions := m.renderExitMenu(view.Content)
	view.Content, view.Cursor = content, nil
	m.placeRebootCursor(&view, regions)
	return view, regions
}

func (p *trustPrompt) View() tea.View {
	view := p.helpBackground()
	if p.help != nil {
		return p.help.view(p.helpContext(), view)
	}
	return view
}

func trustLabel(text string) string {
	quoted := strconv.Quote(text)
	return quoted[1 : len(quoted)-1]
}

func (p *trustPrompt) layout() (tea.View, []modalMouseRegion) {
	w, h := p.size.Width, p.size.Height
	if w <= 0 || h <= 0 {
		return tea.NewView(""), nil
	}
	width := min(72, w)
	cancel := "Cancel"
	if p.app != nil {
		cancel = "Untrust once"
	}
	grant, deny := "Trust", "Untrust"
	if p.offerAgent != "" {
		cancel, grant, deny = "Decide project", "Inherit", "Don't inherit"
	}
	actions := []modalButtonSpec{
		{rendered: renderButton(cancel, "esc", modalBtnPrimaryLabel, modalBtnNormalKey), action: modalMouseAction{focus: cancelTrust}},
	}
	if p.canTrustOnce() {
		actions = append(actions, modalButtonSpec{rendered: renderButton("Trust once", "t", modalBtnNormalLabel, modalBtnNormalKey), action: modalMouseAction{focus: grantTrustOnce}})
	}
	actions = append(actions,
		modalButtonSpec{rendered: renderButton(grant, "y", modalBtnNormalLabel, modalBtnNormalKey), action: modalMouseAction{focus: grantTrust}},
		modalButtonSpec{rendered: renderButton(deny, "n", modalBtnNormalLabel, modalBtnNormalKey), action: modalMouseAction{focus: denyTrust}},
	)
	buttons, regions := layoutModalActions(actions, width, 0)
	pathStyle := lipgloss.NewStyle().Foreground(lipgloss.LightDark(terminalIsDark)(headerPathCyan, textColors.cyan))
	code := func(text string) string {
		return inlineCodeEdgeStyle(mdCodeStyle, true).Render(inlineCodeOpenBlock) +
			mdCodeStyle.Render(text) + inlineCodeEdgeStyle(mdCodeStyle, false).Render(inlineCodeCloseBlock)
	}
	title := "Trust this project?"
	switch p.current {
	case config.Trusted:
		title = "Change project trust (currently trusted)"
	case config.Untrusted:
		title = "Change project trust (currently restricted)"
	}
	intro := ""
	if p.offerAgent != "" {
		name := "Codex"
		if p.offerAgent == "claude" {
			name = "Claude Code"
		}
		title = "Inherit " + name + " project trust?"
		intro = "\n\n" + name + " has a saved trust decision for this project.  Enable " + code("trust_"+p.offerAgent) + " in your Critty user settings to inherit its trust for this and other projects.  Don't inherit saves false.  Decide project leaves the setting unset."
	}
	body := modalTitleStyle.Render(title) + "\n" + pathStyle.Render(trustLabel(p.root)) + intro +
		"\n\nTrust lets Critty run filter commands automatically when you view matching Markdown code blocks.  This includes filters you enable later."
	if len(p.examples) > 0 {
		body += "\n\n" + mdBoldStyle.Render("Examples of filters enabled here")
		for _, name := range p.examples {
			body += "\n  " + mdListMarkerStyle.Render("-") + " " + code(trustLabel(name))
		}
	}
	body += "\n\nTrust also allows LaTeX, remote images, project prompts and registered applications.  You can use " + code("$EDITOR") + " either way."
	if p.offerAgent == "" {
		body += "\n\nTrust and Untrust save the decision for this directory.  Change it with " + code("M-T") + " in the viewer, " + code("critty trust") + " or " + code("critty untrust") + "."
		if p.canTrustOnce() {
			body += "  Trust once applies only until this process ends."
		}
		if p.app != nil {
			body += "  Untrust once leaves the saved decision as it is."
		}
	}
	if p.requireTrust {
		body += "\n\nTrust is required to open this image from another project."
		if p.offerAgent == "" {
			body += "  Untrust or Untrust once returns to the previous viewer."
		}
	}
	if p.err != nil {
		body = footerErrorStyle.Render("Trust error: "+trustLabel(p.err.Error())) + "\n" + body
	}
	if p.configNotice != "" {
		body = footerErrorStyle.Render(trustLabel(p.configNotice)) + "\n" + body
	}
	lines := strings.Split(lipgloss.Wrap(body, width, ""), "\n")
	available := max(0, h-lipgloss.Height(buttons))
	gap := available > 1
	if gap {
		available--
	}
	if len(lines) > available {
		p.offset = min(max(0, p.offset), len(lines)-available)
		lines = lines[p.offset : p.offset+available]
	} else {
		p.offset = 0
	}
	if gap {
		lines = append(lines, "")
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
