package tui

import (
	"image"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/icons"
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
	scopes := m.diffScopes()
	if len(scopes) > 1 || len(m.tabs) > 0 && m.supportsSplit() {
		m.commitRequest = nil
		m.pickerCursor = slices.Index(scopes, m.scopeName())
		m.modal = diffScopeModal
	}
	if len(scopes) == 1 {
		// Keep the notice for partial patches that cannot be compared.
		return m.setRoundScope(true)
	}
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
	if m.hasDiffModes() && key.Matches(msg, keys.Split, keys.IgnoreWhitespace) {
		r, _ := m.pickerBounds()
		_, split, whitespace := m.diffModeRow(r.left, r.bottom-1)
		if key.Matches(msg, keys.Split) {
			return m.pickDiffMode(split, m.toggleSplit)
		}
		return m.pickDiffMode(whitespace, m.toggleWhitespace)
	}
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

func (m AppModel) hasDiffModes() bool {
	return m.modal == diffScopeModal && len(m.tabs) > 0 && m.supportsSplit()
}

// The buttons and their hit areas share the same glyph padding.
func (m AppModel) diffModeRow(x, y int) (string, mouseRect, mouseRect) {
	base := footerActionStyle.Padding(0).Bold(true)
	icon := func(glyph string, active bool) string {
		if active {
			return modalBtnPrimaryFocusedLabel.Padding(0).Underline(false).Render(glyph)
		}
		return base.Render(glyph)
	}
	button := func(key, symbols string) string {
		return m.headerEdge(icons.PillLeft, base.GetBackground(), lipgloss.NewStyle()) +
			modalBtnNormalKey.Render(key) + base.Render(":") + symbols +
			m.headerEdge(icons.PillRight, base.GetBackground(), lipgloss.NewStyle())
	}
	space := " "
	row := space + button(keys.Split.Help().Key, icon(m.icons.Glyph(icons.SplitDiff, "◨ "), m.split)+
		icon(m.icons.Glyph(icons.UnifiedDiff, "▤"), !m.split))
	split := mouseRect{left: x + 1, top: y, right: x + lipgloss.Width(row), bottom: y + 1}
	if m.whitespaceButton() == "" {
		return row + space, split, mouseRect{}
	}
	row += space + button(keys.IgnoreWhitespace.Help().Key, icon("↹", m.ignoreWhitespace))
	whitespace := mouseRect{left: split.right + 1, top: y, right: x + lipgloss.Width(row), bottom: y + 1}
	return row + space, split, whitespace
}

func (m *AppModel) pickDiffMode(rect mouseRect, toggle func()) tea.Cmd {
	if rect == (mouseRect{}) {
		return nil
	}
	toggle()
	m.flashActionRect(rect)
	m.modal = noModal
	return nil
}

func (m AppModel) pickerFrame() int {
	if m.width >= 3 && m.height >= 5 {
		return 1
	}
	return 0
}

func (m AppModel) pickerPageSize() int {
	available := m.height - 2 - 2*m.pickerFrame()
	if m.hasDiffModes() || m.modal == commitPickerModal {
		available -= 2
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
	if m.hasDiffModes() {
		row, _, _ := m.diffModeRow(0, 0)
		w = max(w, lipgloss.Width(row))
		h += 2
		if anchor.left == anchor.right {
			anchor = layout.whitespaceButton
		}
	}
	if m.modal == commitPickerModal {
		anchor = layout.commitButton
		cancel, save, pad := m.pickerButtons(m.width)
		w = lipgloss.Width(cancel) + 2 + lipgloss.Width(save) + 2*len(pad)
		for i := first; i < first+h; i++ {
			w = max(w, min(80, 7+ansi.StringWidth(m.pickerLabel(i))))
		}
	}
	if m.editingCommitRange() {
		h += 2
	}
	frame := m.pickerFrame()
	w = max(1, min(w, m.width-2*frame))
	x := max(frame, min(anchor.left+frame, m.width-w-frame))
	y := max(frame, min(anchor.bottom+frame, m.height-h-frame))
	return mouseRect{left: x, top: y, right: x + w, bottom: y + h}, first
}

func (m AppModel) renderPicker(background string) string {
	r, first := m.pickerBounds()
	width := r.right - r.left
	page := m.pickerPageSize()
	thumb := newScrollThumb(0, m.pickerCount(), page, first)
	bodyWidth := width
	if m.pickerFrame() == 0 && thumb.bottom > thumb.top && width > 1 {
		bodyWidth--
	}
	normal := lipgloss.NewStyle()
	focused := footerActionStyle.Padding(0).Bold(true).Foreground(textColors.cyan)
	borderStyle := lipgloss.NewStyle().Foreground(footerActionDivider)
	var rows []string
	for i := first; i < first+page; i++ {
		style, marker := normal, "  "
		if i == m.pickerCursor {
			style, marker = focused, "› "
		}
		label := m.pickerLabel(i)
		if m.modal == diffScopeModal {
			label = modalBtnNormalKey.Render(label[:1]) + style.Render(label[1:])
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
	if m.hasDiffModes() || m.editingCommitRange() {
		rows = append(rows, borderStyle.Render(strings.Repeat("─", width)))
	}
	if m.hasDiffModes() {
		row, _, _ := m.diffModeRow(r.left, r.bottom-1)
		row = ansi.Truncate(row, width, "")
		rows = append(rows, row+strings.Repeat(" ", width-lipgloss.Width(row)))
	}
	if m.editingCommitRange() {
		cancel, save, pad := m.pickerButtons(width)
		gap := strings.Repeat(" ", max(0, width-2*len(pad)-lipgloss.Width(cancel)-lipgloss.Width(save)))
		rows = append(rows, pad+cancel+gap+save+pad)
	}
	menu := strings.Join(rows, "\n")
	bounds := image.Rect(r.left, r.top, r.right, r.bottom)
	if m.pickerFrame() != 0 {
		border := lipgloss.RoundedBorder()
		top := borderStyle.Render(border.TopLeft + strings.Repeat(border.Top, width) + border.TopRight)
		menu = renderPane(top, menu, border, borderStyle, thumb)
		bounds = bounds.Inset(-1)
	}
	background = maskBackgroundImages(background, m.icons, bounds)
	return lipgloss.NewCompositor(lipgloss.NewLayer(background),
		lipgloss.NewLayer(menu).X(bounds.Min.X).Y(bounds.Min.Y).Z(1)).Render()
}

func (m AppModel) pickerButtons(width int) (string, string, string) {
	padding := ""
	if width >= 8 {
		padding = " "
		width -= 2
	}
	cancel := m.renderModalButton(m.icons.Join(m.icons.Glyph(icons.Close, "×"), "Cancel"), "ESC", false)
	save := m.renderPrimaryModalButton(m.icons.Join(m.icons.Glyph(icons.Save, "💾"), "Save"), "C-s", false)
	if lipgloss.Width(cancel)+lipgloss.Width(save) > width {
		cancel = m.renderModalButton("", "ESC", false)
		save = m.renderPrimaryModalButton("", "C-s", false)
		cancel = ansi.Truncate(cancel, max(0, width/2), "")
		save = ansi.Truncate(save, max(0, width-width/2), "")
	}
	return cancel, save, padding
}

func (m *AppModel) pickerClick(mouse tea.Mouse) tea.Cmd {
	r, first := m.pickerBounds()
	if !r.contains(mouse) {
		m.modal = noModal
		return nil
	}
	if (m.hasDiffModes() || m.editingCommitRange()) && mouse.Y == r.bottom-2 {
		return nil
	}
	if m.hasDiffModes() && mouse.Y == r.bottom-1 {
		_, split, whitespace := m.diffModeRow(r.left, r.bottom-1)
		switch {
		case split.contains(mouse):
			return m.pickDiffMode(split, m.toggleSplit)
		case whitespace.contains(mouse):
			return m.pickDiffMode(whitespace, m.toggleWhitespace)
		}
		return nil
	}
	if m.editingCommitRange() && mouse.Y == r.bottom-1 {
		cancel, save, pad := m.pickerButtons(r.right - r.left)
		r.left += len(pad)
		r.right -= len(pad)
		if !r.contains(mouse) {
			return nil
		}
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
