package tui

import (
	"image"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/icons"
)

// commitSpan uses inclusive row indices in the newest-first picker.
type commitSpan struct {
	index, last int
}

func singleCommit(index int) commitSpan { return commitSpan{index, index} }

func (s commitSpan) toggle(row int) commitSpan {
	switch {
	case s.index < 0:
		return singleCommit(row)
	case row < s.index:
		s.index = row
	case row == s.index:
		if row == s.last {
			return singleCommit(-1)
		}
		s.index++
	case row <= s.last:
		s.last = row - 1
	default:
		s.last = row
	}
	return s
}

type commitComparison struct {
	commitSpan
	review        *AppModel
	commits       []gitpkg.Commit
	loadRemote    func(string) (*gitpkg.Patch, gitpkg.CommitDetails, error)
	log           *commitLog
	selection     contentTextSelection
	lineSelecting bool
	pressedFile   string
	mark          int
	offset        int
	cursor        int // row in the visible message window
	previousFocus pane
}

func (c commitComparison) active() bool { return c.review != nil }

func (c commitComparison) idLabel() string {
	return c.commitSpan.label(c.commits)
}

func (s commitSpan) label(commits []gitpkg.Commit) string {
	if s.index < 0 {
		return "all"
	}
	label := commits[s.index].ShortID
	if s.last != s.index {
		label += "-" + commits[s.last].ShortID
	}
	return label
}

func (m *AppModel) reviewModel() *AppModel {
	if m.comparison.active() {
		return m.comparison.review
	}
	return m
}

func (m AppModel) diffScopes() []string {
	scopes := []string{"all"}
	if m.reviewModel().roundTarget() >= 0 {
		scopes = append(scopes, "round")
	}
	if len(m.comparison.commits) > 0 {
		scopes = append(scopes, "commit")
	}
	return scopes
}

func (m AppModel) scopeName() string {
	if m.comparison.active() || m.modal == commitPickerModal {
		return "commit"
	}
	if m.showRound {
		return "round"
	}
	return "all"
}

func (m AppModel) scopeButton() string {
	if len(m.diffScopes()) < 2 {
		return ""
	}
	return headerPathStyle.Padding(0, 1).Render(m.scopeName() + " ▾")
}

func (m *AppModel) openDiffScope() tea.Cmd {
	if m.scopeButton() == "" {
		return m.setRoundScope(true)
	}
	m.commitRequest = nil
	m.pickerCursor = slices.Index(m.diffScopes(), m.scopeName())
	m.modal = diffScopeModal
	return nil
}

func (m AppModel) commitButton() string {
	if m.scopeName() != "commit" {
		return ""
	}
	span := m.comparison.commitSpan
	if m.editingCommitRange() {
		span = *m.pickerRange
	} else if m.modal == commitPickerModal {
		span = singleCommit(m.pickerCursor)
	}
	return commitIDStyle.Padding(0, 1).Render(span.label(m.comparison.commits) + " ▾")
}

const commitPickerUnavailable = "Commit selection requires a Git range with commits."

func (m *AppModel) openCommitPicker() tea.Cmd {
	if len(m.comparison.commits) == 0 {
		return m.flashError(commitPickerUnavailable)
	}
	m.commitRequest = nil
	m.modal, m.pickerCursor = commitPickerModal, m.comparison.index
	m.pickerRange = nil
	if m.comparison.active() && m.reviewModel().comparison.loadRemote == nil {
		draft := m.comparison.commitSpan
		m.pickerRange = &draft
	}
	return nil
}

func (m AppModel) pickerCount() int {
	if m.modal == commitPickerModal {
		return len(m.comparison.commits)
	}
	return len(m.diffScopes())
}

func (m AppModel) pickerLabel(i int) string {
	if m.modal == commitPickerModal {
		c := m.comparison.commits[i]
		return c.ShortID + "  " + headerLabel(c.Subject)
	}
	return m.diffScopes()[i]
}

func (m *AppModel) pickDiffItem() tea.Cmd {
	i := m.pickerCursor
	if m.modal == commitPickerModal {
		m.modal = noModal
		return m.applyCommitPicker(singleCommit(i))
	}
	scope := m.pickerLabel(i)
	if scope == "commit" {
		return m.openCommitPicker()
	}
	m.modal = noModal
	m.leaveCommit()
	return m.setRoundScope(scope == "round")
}

func (m *AppModel) togglePickerRow() {
	if m.pickerRange == nil {
		draft := singleCommit(m.pickerCursor)
		m.pickerRange = &draft
	} else {
		*m.pickerRange = m.pickerRange.toggle(m.pickerCursor)
	}
}

func (m *AppModel) savePickerRange() tea.Cmd {
	m.modal = noModal
	if m.pickerRange.index < 0 {
		m.leaveCommit()
		return m.setRoundScope(false)
	}
	return m.applyCommitPicker(*m.pickerRange)
}

func (m *AppModel) applyCommitPicker(span commitSpan) tea.Cmd {
	cmd := m.selectCommitSpan(span)
	if m.commitRequest == nil {
		m.focusCommitPanel()
	} else {
		m.commitRequest.focusPanel = true
	}
	return cmd
}

func (m AppModel) editingCommitRange() bool {
	return m.modal == commitPickerModal && m.pickerRange != nil
}

func (m *AppModel) pickerKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "a", "r", "c":
		if m.modal == diffScopeModal {
			for i, scope := range m.diffScopes() {
				if strings.HasPrefix(scope, msg.String()) {
					m.pickerCursor = i
					return m.pickDiffItem()
				}
			}
		}
	case "esc", "q", "D", "ctrl+c":
		m.modal = noModal
	case "up", "k":
		m.pickerCursor--
	case "down", "j":
		m.pickerCursor++
	case "home", "g":
		m.pickerCursor = 0
	case "end", "G":
		m.pickerCursor = m.pickerCount() - 1
	case "pgup":
		m.pickerCursor -= m.pickerPageSize()
	case "pgdown":
		m.pickerCursor += m.pickerPageSize()
	case "ctrl+s", "enter":
		if m.editingCommitRange() {
			return m.savePickerRange()
		}
		if msg.Code == tea.KeyEnter {
			return m.pickDiffItem()
		}
	case "space", " ":
		if m.modal == commitPickerModal && m.reviewModel().comparison.loadRemote == nil {
			m.togglePickerRow()
			return nil
		}
		return m.pickDiffItem()
	}
	m.pickerCursor = max(0, min(m.pickerCount()-1, m.pickerCursor))
	return nil
}

func (m AppModel) pickerPageSize() int {
	available := m.height - 2
	if m.modal == commitPickerModal {
		available--
	}
	return min(m.pickerCount(), max(1, min(12, available)))
}

// Use the same rectangle to draw and hit-test the visible menu rows.
func (m AppModel) pickerBounds() (mouseRect, int) {
	var layout renderedScreenLayout
	m.layoutDiffControls(m.renderReviewBar(), &layout)
	h := m.pickerPageSize()
	first := max(0, min(m.pickerCursor-h/2, m.pickerCount()-h))
	anchor, w := layout.scopeButton, 10
	if m.modal == commitPickerModal {
		anchor = layout.commitButton
		cancel, save := m.pickerButtons(m.width)
		w = lipgloss.Width(cancel) + 2 + lipgloss.Width(save)
		for i := first; i < first+h; i++ {
			w = max(w, min(80, 7+ansi.StringWidth(m.pickerLabel(i))))
		}
	}
	if m.editingCommitRange() {
		h++
	}
	w = max(1, min(w, m.width))
	x := max(0, min(anchor.left, m.width-w))
	y := max(0, min(anchor.bottom, m.height-h))
	return mouseRect{left: x, top: y, right: x + w, bottom: y + h}, first
}

func (m AppModel) renderPicker(background string) string {
	r, first := m.pickerBounds()
	width := r.right - r.left
	page := m.pickerPageSize()
	thumb := newScrollThumb(0, m.pickerCount(), page, first)
	bodyWidth := width
	if thumb.bottom > thumb.top && width > 1 {
		bodyWidth--
	}
	var rows []string
	for i := first; i < first+page; i++ {
		normal := headerPathStyle
		focused := selectedLineBg.Bold(true).Foreground(mdHeadingStyles[0].GetForeground())
		if m.modal == commitPickerModal {
			normal, focused = commitIDStyle, commitLabelStyle
		}
		style, marker := normal, "  "
		if i == m.pickerCursor {
			style, marker = focused, "› "
		}
		label := m.pickerLabel(i)
		if m.modal == diffScopeModal {
			label = renderAccessKey(label, style)
		} else {
			checked := m.editingCommitRange() && m.pickerRange.index <= i && i <= m.pickerRange.last
			tint := lipgloss.Cyan
			if checked {
				tint = lipgloss.Green
			}
			box := m.renderFormBadge(m.icons.Checkbox(checked), "", tint, style).content
			if !m.editingCommitRange() {
				box = style.Render(strings.Repeat(" ", lipgloss.Width(box)))
			}
			label = box + style.Render(label)
		}
		row := style.Render(marker) + label
		row = ansi.Truncate(row, bodyWidth, "…")
		row += style.Render(strings.Repeat(" ", bodyWidth-ansi.StringWidth(row)))
		if bodyWidth < width {
			edge := "│"
			if thumb.contains(i - first) {
				edge = scrollThumbGlyph
			}
			row += normal.Render(edge)
		}
		rows = append(rows, row)
	}
	if m.editingCommitRange() {
		cancel, save := m.pickerButtons(width)
		gap := strings.Repeat(" ", max(0, width-lipgloss.Width(cancel)-lipgloss.Width(save)))
		rows = append(rows, cancel+commitIDStyle.Render(gap)+save)
	}
	background = maskBackgroundImages(background, m.icons, image.Rect(r.left, r.top, r.right, r.bottom))
	return lipgloss.NewCompositor(lipgloss.NewLayer(background),
		lipgloss.NewLayer(strings.Join(rows, "\n")).X(r.left).Y(r.top).Z(1)).Render()
}

func (m AppModel) pickerButtons(width int) (string, string) {
	cancel := m.renderModalButton(m.icons.Join(m.icons.Glyph(icons.Close, "×"), "Cancel"), "ESC", false)
	save := m.renderPrimaryModalButton(m.icons.Join(m.icons.Glyph(icons.Save, "💾"), "Save"), "C-s", false)
	if lipgloss.Width(cancel)+lipgloss.Width(save) > width {
		cancel = m.renderModalButton("", "ESC", false)
		save = m.renderPrimaryModalButton("", "C-s", false)
		cancel = ansi.Truncate(cancel, max(0, width/2), "")
		save = ansi.Truncate(save, max(0, width-width/2), "")
	}
	return cancel, save
}

func (m *AppModel) pickerClick(mouse tea.Mouse) tea.Cmd {
	r, first := m.pickerBounds()
	if !r.contains(mouse) {
		m.modal = noModal
		return nil
	}
	if m.editingCommitRange() && mouse.Y == r.bottom-1 {
		cancel, save := m.pickerButtons(r.right - r.left)
		if mouse.X >= r.right-lipgloss.Width(save) {
			return m.savePickerRange()
		}
		if mouse.X < r.left+lipgloss.Width(cancel) {
			m.modal = noModal
		}
		return nil
	}
	m.pickerCursor = first + mouse.Y - r.top
	if m.editingCommitRange() {
		m.togglePickerRow()
		return nil
	}
	return m.pickDiffItem()
}

func (m *AppModel) scrollCommitControl(mouse tea.Mouse) bool {
	n := 0
	switch mouse.Button {
	case tea.MouseWheelUp:
		n = -1
	case tea.MouseWheelDown:
		n = 1
	default:
		return false
	}
	if m.modal == diffScopeModal || m.modal == commitPickerModal {
		m.pickerCursor = max(0, min(m.pickerCount()-1, m.pickerCursor+n))
		return true
	}
	if m.modal == noModal && m.comparison.active() {
		header, _ := m.renderFileHeader()
		if mouse.Y >= lipgloss.Height(header) && mouse.Y < m.headerHeight() {
			m.scrollMessage(3 * n)
			return true
		}
	}
	return false
}
