package tui

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/color"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func (m *AppModel) canMarkViewed(tab *FileTab) bool {
	if m.session == nil || m.readOnly || m.treeReview() || m.comparison.active() || tab.outsideChanges || tab.path == overallCommentsPath {
		return false
	}
	if tab.attachment != nil {
		form := m.forms.Document(tab.path)
		return !tab.attachment.Removed && (form == nil || len(form.Items) == 0)
	}
	if m.session.IsGitHubFile(tab.path) {
		return true
	}
	if tab.isBinary && m.patch != nil {
		file := m.patch.File(tab.path)
		return file != nil && file.BinaryRevision != ""
	}
	return tab.doc != nil || tab.isBinary || tab.isDeleted
}

// Compare source and the original diff, independent of display options.
func (m *AppModel) viewedRevision(tab *FileTab) (string, error) {
	if m.session != nil && m.session.IsGitHubFile(tab.path) && tab.attachment == nil {
		return m.session.CJ.GitHub.ViewedRevision(), nil
	}
	revision := struct {
		Content       [32]byte
		Known         map[int]bool
		Diff          *gitpkg.DiffInfo
		Textconv      gitpkg.Textconv
		Status        string
		OldPath       string
		Before, After string
		OldSymlink    bool `json:",omitempty"`
		Symlink       bool `json:",omitempty"`
	}{
		Diff: tab.diff, Textconv: tab.textconv, Status: tab.status, OldPath: tab.oldPath,
		OldSymlink: tab.oldSymlink, Symlink: tab.symlinkSide(false),
	}
	switch {
	case tab.attachment != nil:
		revision.After = tab.attachment.Revision
		revision.Content = sha256.Sum256([]byte(tab.attachment.Content))
	case (tab.isBinary || tab.binaryTransition) && m.patch != nil:
		revision.After = m.patch.File(tab.path).BinaryRevision
		if tab.binaryTransition && tab.doc != nil {
			revision.Content = sha256.Sum256([]byte(tab.doc.Content))
		}
	case tab.isBinary || tab.binaryTransition:
		source := m.imageSource()
		if tab.status != "" && tab.status != "added" && tab.status != "untracked" && !tab.oldSymlink {
			path := tab.oldPath
			if path == "" {
				path = tab.path
			}
			id, err := source.PreviewObjectID(path, true)
			if err != nil {
				return "", err
			}
			revision.Before = id
		}
		if !tab.isDeleted && !tab.symlink {
			id, err := source.PreviewObjectID(tab.path, false)
			if err != nil {
				return "", err
			}
			revision.After = id
		}
		if tab.binaryTransition && tab.doc != nil {
			revision.Content = sha256.Sum256([]byte(tab.doc.Content))
		}
	case tab.doc != nil:
		revision.Content = sha256.Sum256([]byte(tab.doc.Content))
		revision.Known = tab.doc.Known
	}
	data, err := json.Marshal(revision)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("v1:%x", sha256.Sum256(data)), nil
}

func (m *AppModel) pruneViewed() error {
	viewed := m.session.CJ.RoundState.Viewed
	if len(viewed) == 0 {
		return nil
	}
	stale := make(map[string]string)
	for path, revision := range viewed {
		stale[path] = revision
	}
	for i := range m.tabs {
		tab := &m.tabs[i]
		previous, marked := stale[tab.path]
		if !marked || !m.canMarkViewed(tab) {
			continue
		}
		if current, err := m.viewedRevision(tab); err == nil && current == previous {
			delete(stale, tab.path)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	return m.session.Update(func(s *review.Session) error {
		for path, revision := range stale {
			if s.CJ.RoundState.Viewed[path] == revision {
				delete(s.CJ.RoundState.Viewed, path)
			}
		}
		return nil
	})
}

func (m *AppModel) isViewed(path string) bool {
	return !m.comparison.active() && m.session != nil && m.session.CJ.RoundState.Viewed[path] != ""
}

func (m *AppModel) toggleViewed(tab *FileTab) tea.Cmd {
	if !m.canMarkViewed(tab) {
		return nil
	}
	path := tab.path
	var revision string
	if !m.isViewed(path) {
		if !m.session.IsGitHubFile(path) && tab.state != nil && unresolvedCommentCount(tab.state.Comments) > 0 {
			return m.flashWarning("Resolve this file's open threads before marking it Viewed")
		}
		var err error
		revision, err = m.viewedRevision(tab)
		if err != nil {
			return m.flashWarning("Cannot identify the reviewed file: " + err.Error())
		}
	}
	if err := m.session.Update(func(s *review.Session) error {
		if revision == "" {
			delete(s.CJ.RoundState.Viewed, path)
		} else {
			if !s.IsGitHubFile(path) && unresolvedCommentCount(s.FileComments(path)) > 0 {
				return fmt.Errorf("resolve this file's open threads first")
			}
			if s.CJ.RoundState.Viewed == nil {
				s.CJ.RoundState.Viewed = make(map[string]string)
			}
			s.CJ.RoundState.Viewed[path] = revision
		}
		return nil
	}); err != nil {
		return m.flashWarning("Viewed mark not saved: " + err.Error())
	}
	m.refreshSavedComments()
	m.updateCommentSidebar()
	return nil
}

func (m *AppModel) toggleFileButton() tea.Cmd {
	if m.browser != nil || m.tab().searchFile {
		cmd := m.toggleProjectFilePin(m.tab().path)
		m.rebuildContent()
		return cmd
	}
	path := m.tab().path
	wasViewed := m.isViewed(path)
	cmd := m.toggleViewed(m.tab())
	if !wasViewed && m.isViewed(path) {
		m.afterCheckbox(func(app *AppModel) tea.Cmd {
			if app.focused == contentPane && app.isViewed(path) {
				return app.nextUnviewed()
			}
			return nil
		})
	}
	return cmd
}

func viewedBackground(active bool) color.Color {
	choose := lipgloss.LightDark(terminalIsDark)
	if active {
		return choose(lipgloss.Color("#DFEAF7"), lipgloss.Color("#162339"))
	}
	return choose(lipgloss.Color("#EFF4FA"), lipgloss.Color("#0E1725"))
}

func viewedForeground() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#596A80"), lipgloss.Color("#8192AA"))
}

func viewedColor() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#0969da"), lipgloss.Color("#468be6"))
}

func viewedMutedColor(dark bool) color.Color {
	return lipgloss.LightDark(dark)(lipgloss.Color("#656d76"), lipgloss.Color("#9198a1"))
}

func (m *AppModel) viewedMark(path string, checked color.Color) string {
	if m.isViewed(path) {
		return lipgloss.NewStyle().Foreground(checked).Render(m.icons.Glyph(icons.Checked, "☑"))
	}
	return lipgloss.NewStyle().Foreground(viewedMutedColor(terminalIsDark)).Render(m.icons.Glyph(icons.Unchecked, "☐"))
}

func (m *AppModel) viewedButton() (mouseRect, string) {
	if m.tab().selecting || m.browser == nil && !m.tab().searchFile && !m.canMarkViewed(m.tab()) {
		return mouseRect{}, ""
	}
	left, _, right, bottom := m.contentBounds()
	style := lipgloss.NewStyle().Foreground(textPrimary).Background(buttonBackground)
	if m.viewedFocused {
		style = style.Background(textPrimary).Foreground(buttonBackground).Bold(true)
	}
	var label string
	if m.browser != nil || m.tab().searchFile {
		if m.viewedFocused && !m.tab().pinned {
			style = style.Background(lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#454545"), lipgloss.Color("#bbbbbb")))
		}
		mark := m.pinMark(m.tab().pinned, terminalIsDark != m.viewedFocused)
		label = inlineBackground(style, " "+mark+" ")
	} else {
		mark := m.viewedMark(m.tab().path, viewedColor())
		if m.isViewed(m.tab().path) {
			style = style.Foreground(viewedColor())
		}
		label = inlineBackground(style, style.Render(" ")+m.icons.Join(mark, style.Render("Viewed ")))
	}
	width := ansi.StringWidth(label)
	if bottom <= 0 || m.contentViewport.Height() == 0 || right-left < width {
		return mouseRect{}, ""
	}
	return mouseRect{left: right - width, right: right, top: bottom - 1, bottom: bottom}, label
}

func (m *AppModel) sourceRevealHeight() int {
	height := m.contentViewport.Height()
	if _, button := m.viewedButton(); height > 1 && button != "" {
		return height - 1
	}
	return height
}

func (m *AppModel) renderViewedButton(content string) string {
	rect, button := m.viewedButton()
	if button == "" {
		return content
	}
	left, top, _, _ := m.contentBounds()
	rows := strings.Split(content, "\n")
	row := rect.top - top
	if row >= len(rows) {
		rows = append(rows, make([]string, row-len(rows)+1)...)
	}
	width := rect.left - left
	prefix := ansi.Cut(rows[row], 0, width)
	rows[row] = prefix + strings.Repeat(" ", max(0, width-ansi.StringWidth(prefix))) + button
	return strings.Join(rows, "\n")
}

func (m *AppModel) handleViewedFocusKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.focused != contentPane || m.browser == nil && !m.tab().searchFile && !m.canMarkViewed(m.tab()) {
		m.viewedFocused = false
		return nil, false
	}
	if !m.viewedFocused {
		return nil, false
	}
	switch {
	case key.Matches(msg, keys.Confirm) || msg.String() == "space" || msg.String() == " ":
		return m.toggleFileButton(), true
	case key.Matches(msg, keys.Down):
		return nil, true
	case key.Matches(msg, keys.Up, keys.Cancel):
		m.viewedFocused = false
		m.rebuildContent()
		return nil, true
	default:
		m.viewedFocused = false
		m.rebuildContent()
		return nil, false
	}
}

func (m *AppModel) focusViewedButton() bool {
	if _, button := m.viewedButton(); button == "" {
		return false
	}
	m.viewedFocused = true
	m.rebuildContent()
	return true
}

func (m *AppModel) nextUnviewed() tea.Cmd {
	for step := 1; step < len(m.tabs); step++ {
		index := (m.activeTab + step) % len(m.tabs)
		tab := &m.tabs[index]
		if m.canMarkViewed(tab) && !m.isViewed(tab.path) {
			m.selectTab(index)
			return nil
		}
	}
	return m.flashNotice("All review files viewed")
}
