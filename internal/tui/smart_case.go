package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/crittylabs/critty/v4/internal/icons"
)

// smartCase is the SmartCase switch shared by every search: a query matches
// case sensitively only when it has an uppercase letter.  Turned off, every
// query matches case sensitively.  Views nested in one another share it, so
// it lives outside the model, as the terminal's color scheme does.
var smartCase = true

// toggleSmartCase flips the switch, says so, and repeats the searches that
// are showing results.
func (m *AppModel) toggleSmartCase() tea.Cmd {
	smartCase = !smartCase
	return m.smartCaseChanged()
}

func (m *AppModel) smartCaseChanged() tea.Cmd {
	state := "off: searches match case"
	if smartCase {
		state = "on: lowercase searches ignore case"
	}
	cmds := []tea.Cmd{m.flashNotice("SmartCase " + state)}
	if m.isearch.active && !m.isearch.editing {
		m.refreshISearchLayout()
		m.isearchFromOrigin()
	}
	if s := m.search; s != nil && s.inputs[0].Value() != "" {
		cmds = append(cmds, s.schedule())
	}
	return tea.Batch(cmds...)
}

// handleMetaS takes M-s s, which flips SmartCase from anywhere.  Searches
// take it among their own M-s keys.
func (m *AppModel) handleMetaS(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	pending := m.metaSPending
	m.metaSPending = false
	if pending {
		if msg.String() == "s" {
			return true, m.toggleSmartCase()
		}
		if msg.String() == "h" && m.modal == noModal && m.canToggleIgnored() {
			m.flashActionRect(m.ignoredButtonRect())
			return true, m.toggleIgnoredFiles()
		}
		return true, nil
	}
	if msg.String() != "alt+s" || m.activePaneSearch() != nil {
		return false, nil
	}
	if m.modal == noModal && m.canProjectSearch() && m.sidebarView == projectSearchView && m.sidebarVisible() {
		return false, nil
	}
	m.metaSPending = true
	return true, nil
}

// ripgrepCase gives ripgrep the case options: it applies smart case itself.
// git grep and grep have no such option, so their callers pass -i for a
// query that caseSensitive reports as insensitive.
func (o isearchOptions) ripgrepCase() []string {
	switch {
	case o.caseFold:
		return []string{"-i"}
	case smartCase:
		return []string{"--smart-case"}
	}
	return nil
}

// caseMode is how a search treats case.
type caseMode int

const (
	caseExact caseMode = iota
	caseSmart
	caseIgnore
)

func (o isearchOptions) caseMode() caseMode {
	switch {
	case o.caseFold:
		return caseIgnore
	case smartCase:
		return caseSmart
	}
	return caseExact
}

// renderCaseMark draws the case mark of a search.  Smart case underlines the
// capital, which is what makes a query match case; ignoring case strikes the
// mark out.  The Nerd Font mark keeps its trailing space, and has a glyph of
// its own for the underlined capital.
func renderCaseMark(symbols icons.Set, base lipgloss.Style, mode caseMode) string {
	if symbols {
		switch mode {
		case caseSmart:
			return base.Render(symbols.Glyph(icons.SearchSmartCase, ""))
		case caseIgnore:
			return base.Strikethrough(true).Render(symbols.Glyph(icons.SearchCase, ""))
		}
		return base.Render(symbols.Glyph(icons.SearchCase, ""))
	}
	switch mode {
	case caseSmart:
		return base.Underline(true).Render("A") + base.Render("a")
	case caseIgnore:
		return base.Strikethrough(true).Render("Aa")
	}
	return base.Render("Aa")
}
