package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

type sourceLocation struct {
	path              string
	line              int // zero opens the file without a line argument
	endLine           int // inclusive last line, or zero for a single line
	column, endColumn int // 1-based inclusive grapheme positions, or zero for a line jump
}

type sourceEditorReadyMsg struct {
	cleanup    func()
	cmd        *exec.Cmd
	err        error
	reloadPath string
}

type sourceEditorFinishedMsg struct {
	err        error
	reloadPath string
}

func startupLocation(cfg AppConfig) *sourceLocation {
	if cfg.FocusPath == "" {
		return nil
	}
	return &sourceLocation{path: cfg.FocusPath, line: cfg.FocusLine, column: cfg.FocusColumn, endColumn: cfg.FocusColumn}
}

func (m *AppModel) focusStartupLocation() {
	if m.initialFocus == nil || m.width <= 0 || m.height <= 0 || len(m.tabs) == 0 || m.tab().state == nil {
		return
	}
	location := *m.initialFocus
	m.initialFocus = nil
	m.previousReplyIDs = nil
	m.resumeAIThread = ""
	for i := range m.tabs {
		t := &m.tabs[i]
		if m.sourcePath(t.path) != m.sourcePath(location.path) {
			continue
		}
		changed := m.activateTab(i)
		m.focused = contentPane
		lineAvailable := t.doc != nil && t.originalMarkdownDocument().HasLine(location.line)
		if lineAvailable {
			display := location
			display.line = t.markdownDisplayLineAt(markdownLineOrigin{source: location.line})
			t.cursorLine, t.cursorSide = display.line, ""
			t.cursorOnAnnotation, t.cursorOnForm = false, false
			m.setSourceJump(t, display)
		} else if location.line > 0 {
			m.locationError = fmt.Sprintf("Line %d is not in the review.", location.line)
		}
		m.rebuildContent()
		m.updateCommentSidebar()
		if changed {
			m.positionTabViewport(1)
		}
		if location.line == 0 || lineAvailable {
			m.positionSourceJump(jumpToLine)
		} else {
			m.scrollToCursor()
		}
		return
	}
	m.locationError = "Focus file is not in the review."
}

func (m *AppModel) sourcePath(path string) string {
	if !filepath.IsAbs(path) && m.session != nil {
		path = filepath.Join(m.session.Meta.WorkingDirectory(), path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

func (m *AppModel) tabMatchesSourcePath(tab *FileTab, path string) bool {
	if m.browser != nil && tab.pinned && tab.doc == nil {
		return false
	}
	return m.sourcePath(tab.path) == path ||
		tab.attachment != nil && tab.attachment.Source != "" && m.sourcePath(tab.attachment.Source) == path
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func viewableFile(path string) bool {
	return isSymlink(path) || regularFile(path)
}

func (m *AppModel) reportLocationError(reason string) tea.Cmd {
	m.locationError = headerLabel(reason)
	return tea.Raw("\a")
}

func (m *AppModel) openFocusedSourceEditor(tab *FileTab) tea.Cmd {
	m.locationError = ""
	if tab.path == overallCommentsPath {
		return nil
	}
	before := tab.cursorSide == "old" || tab.isDeleted
	if tab.symlinkSide(before) {
		var target string
		if before && tab.displayDiff() != nil {
			target = tab.displayDiff().OldLinkTarget
		} else if !before && tab.doc != nil && tab.doc.Known == nil {
			target = tab.doc.Content
		}
		if target == "" {
			return m.reportLocationError("The complete symbolic link target is unavailable.")
		}
		name, line := tab.path, max(1, tab.cursorLine)
		return func() tea.Msg { return prepareSnapshotEditor(name, line, target) }
	}
	if tab.searchFile {
		scope, path, line := tab.searchScope, tab.path, max(1, tab.cursorLine)
		if scope.revision != "" {
			relative, err := filepath.Rel(scope.root, path)
			if err != nil || !filepath.IsLocal(relative) {
				return m.reportLocationError("File is outside the review worktree.")
			}
			source, ctx := gitpkg.RevisionFiles{Directory: scope.root, Head: scope.revision}, m.backgroundContext()
			return func() tea.Msg {
				file, cleanup, err := source.Checkout(ctx, relative, false)
				if err != nil {
					return sourceEditorReadyMsg{err: err}
				}
				return prepareSourceEditor(file, line, cleanup)
			}
		}
		if scope.index {
			return func() tea.Msg {
				msg := scope.read(path)
				if msg.err != nil {
					return sourceEditorReadyMsg{err: msg.err}
				}
				return prepareSnapshotEditor(path, line, msg.doc.Content)
			}
		}
		return m.openDiskSourceEditor(sourceLocation{path: path, line: line})
	}
	if m.revisionFiles != nil && tab.attachment == nil && !tab.outsideChanges {
		return m.openRevisionFile(tab)
	}
	line := max(1, tab.cursorLine)
	if !m.readOnly {
		return m.openSourceEditor(sourceLocation{path: tab.path, line: line})
	}
	if tab.isDeleted || tab.diff != nil && tab.cursorSide == "old" {
		if m.source == nil {
			return m.reportLocationError("The complete old revision is unavailable.")
		}
		source, path := *m.source, tab.path
		if tab.oldPath != "" {
			path = tab.oldPath
		}
		if tab.isBinary || tab.textconv.Command != "" {
			line = 0
		}
		return func() tea.Msg {
			data, err := source.BeforeContent(path)
			if err != nil {
				return sourceEditorReadyMsg{err: err}
			}
			return prepareSnapshotEditor(path, line, string(data))
		}
	}

	path := m.sourcePath(tab.path)
	staged := m.staged || m.source != nil && m.source.Scope == "staged"
	if !staged && m.patch == nil && tab.attachment == nil && m.documentSnapshot == nil && regularFile(path) {
		return m.openDiskSourceEditor(sourceLocation{path: tab.path, line: line})
	}
	if staged && tab.isBinary && m.patch == nil && tab.attachment == nil {
		indexPath := tab.path
		return func() tea.Msg {
			data, err := gitpkg.FileContentFromIndex(indexPath)
			if err != nil {
				return sourceEditorReadyMsg{err: err}
			}
			return prepareSnapshotEditor(path, 0, string(data))
		}
	}
	if tab.doc == nil || tab.doc.Known != nil {
		return m.reportLocationError("The complete file is unavailable.")
	}
	if tab.attachment != nil {
		path = tab.attachment.Name
	}
	content := tab.doc.Content
	return func() tea.Msg { return prepareSnapshotEditor(path, line, content) }
}

func (m *AppModel) openSourceEditor(location sourceLocation) tea.Cmd {
	if m.readOnly {
		return nil
	}
	return m.openDiskSourceEditor(location)
}

func (m *AppModel) openDiskSourceEditor(location sourceLocation) tea.Cmd {
	for _, tab := range m.tabs {
		if tab.path == location.path {
			if tab.attachment != nil {
				location.path = tab.attachment.Source
			}
			location.line = tab.markdownOrigin(location.line).source
			if tab.textconv.Command != "" || tab.isBinary {
				location.line = 0
			}
			break
		}
	}
	location.path = m.sourcePath(location.path)
	if !regularFile(location.path) {
		return nil
	}
	return func() tea.Msg {
		return prepareSourceEditor(location.path, location.line, nil)
	}
}

// navigateSource uses the new-side coordinates, matching the file on disk.
// Complete documents include unchanged lines; partial patches may lack them.
func (m *AppModel) navigateSource(location sourceLocation) tea.Cmd {
	if m.focusSource(location) {
		return nil
	}
	if m.revisionFiles != nil && filepath.IsLocal(location.path) {
		return m.viewRevisionPath(location.path, location.line, false)
	}
	if cmd, ok := m.openTreeReviewLocation(location); ok {
		return cmd
	}
	if regularFile(m.sourcePath(location.path)) {
		m.pendingLocation = location
		m.modal, m.modalFocus = openSourceModal, 1
		m.locationError = ""
		return nil
	}
	return m.reportLocationError("File does not exist on disk.")
}

func (m *AppModel) openTreeReviewLocation(location sourceLocation) (tea.Cmd, bool) {
	if !m.treeReview() {
		return nil, false
	}
	path := m.sourcePath(location.path)
	if !m.treeReviewContains(path) || !regularFile(path) {
		return nil, false
	}
	return m.loadViewLink(viewLinkLoadedMsg{path: path, location: &location}), true
}

func (m *AppModel) focusSource(location sourceLocation) bool {
	path := m.sourcePath(location.path)
	for i := range m.tabs {
		t := &m.tabs[i]
		if !m.tabMatchesSourcePath(t, path) || (t.outsideChanges && !t.searchFile && location.line > 0) {
			continue
		}
		if location.line > 0 && (t.doc == nil || !t.originalMarkdownDocument().HasLine(location.line)) {
			continue
		}
		display := location
		display.line = t.markdownDisplayLineAt(markdownLineOrigin{source: location.line})
		ref := lineRef{line: max(1, display.line)}
		if location.line == 0 {
			if lines := m.visualLines(t); len(lines) > 0 {
				ref = lines[0]
			}
		}
		m.setSourceJump(t, display)
		m.focusSourceRef(i, ref, jumpToLine)
		m.extendSourceJumpFlash(location.endLine)
		return true
	}
	return false
}

func (m *AppModel) focusSourceRef(index int, ref lineRef, kind jumpKind) {
	m.browsing.back = appendViewVisit(m.browsing.back, m.currentViewVisit())
	m.browsing.forward = nil
	m.folder = folderPreview{}
	changed := m.activateTab(index)
	t := m.tab()
	m.locationError = ""
	m.focused = contentPane
	t.selecting, t.cursorOnAnnotation, t.cursorOnForm = false, false, false
	t.cursorLine, t.cursorSide = ref.line, ref.side
	m.rebuildContent()
	m.updateCommentSidebar()
	if changed {
		m.positionTabViewport(1)
	}
	m.positionSourceJump(kind)
}

const gotoLinePrompt = "Line: "

func (m *AppModel) openGotoLine() tea.Cmd {
	m.lineInput = newLineEditor("", 20)
	m.modal, m.modalFocus, m.locationError = gotoLineModal, 0, ""
	return m.lineInput.Focus()
}

func (m *AppModel) handleLocationModal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.externalFilePrompt != nil && m.modal == openExternalModal {
		switch msg.String() {
		case "esc", "ctrl+c", "n", "N":
			m.dismissLocationModal()
			return m, nil
		}
	}
	if msg.String() == "esc" || msg.String() == "ctrl+c" {
		if m.lineInput.hasSelection() {
			m.lineInput.clearSelection()
			return m, nil
		}
		m.modal, m.locationError = noModal, ""
		m.lineInput.Blur()
		return m, nil
	}
	if m.modal == gotoLineModal {
		switch msg.String() {
		case "alt+w":
			return m, m.copyLineEditorSelection(&m.lineInput)
		case "enter":
			if m.modalFocus == 2 {
				m.modal = noModal
				return m, nil
			}
			return m, m.submitGotoLine()
		case "tab", "shift+tab":
			m.cycleModalFocus([]int{0, 2, 1}, msg.String() == "shift+tab")
			if m.modalFocus == 0 {
				return m, m.lineInput.Focus()
			}
			m.lineInput.Blur()
			return m, nil
		}
		if m.lineInput.Focused() {
			return m, m.editLineEditor(&m.lineInput, msg)
		}
		return m, nil
	}
	// The viewer question answers to RET and ESC alone.
	if key := msg.String(); m.modal == openViewerModal && strings.Contains("yYnN", key) && key != "" {
		return m, nil
	}
	switch msg.String() {
	case "y", "Y":
		return m, m.confirmSourceEditor()
	case "n", "N":
		m.modal = noModal
	case "left", "right", "h", "l", "tab", "shift+tab":
		m.modalFocus = 1 - m.modalFocus
	case "enter":
		if m.modalFocus == 0 {
			return m, m.confirmSourceEditor()
		}
		m.dismissLocationModal()
	}
	return m, nil
}

func (m *AppModel) submitGotoLine() tea.Cmd {
	value := strings.TrimSpace(m.lineInput.Value())
	// An empty input stands for the current line shown in its place.
	if value == "" {
		m.modal, m.locationError = noModal, ""
		m.lineInput.Blur()
		return nil
	}
	line, err := strconv.Atoi(value)
	if err != nil || line < 1 {
		m.locationError = "Enter a positive line number."
		m.modalFocus = 0
		return m.lineInput.Focus()
	}
	// A number past the end goes to the end, below the last line when the
	// file ends with a newline.  A partly known file may have more lines.
	if doc := m.tab().doc; doc != nil && doc.Known == nil {
		line = min(line, max(1, doc.LineCount()))
	}
	m.modal, m.locationError = noModal, ""
	m.lineInput.Blur()
	return m.navigateSource(sourceLocation{path: m.tab().path, line: line})
}

func (m *AppModel) handleLocationModalMouse(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	for _, region := range m.modalMouseRegions() {
		if !region.rect.contains(mouse) {
			continue
		}
		if m.modal == gotoLineModal {
			switch region.action.focus {
			case 0:
				m.modalFocus = 0
				cmd := m.lineInput.Focus()
				left, width := lineEditorColumns(gotoLinePrompt, region.rect)
				m.lineInput.click(mouse.X-left, width)
				return m, cmd
			case 1:
				return m, m.submitGotoLine()
			case 2:
				m.modal = noModal
				m.lineInput.Blur()
			}
		} else if region.action.focus == 0 {
			return m, m.confirmSourceEditor()
		} else {
			m.dismissLocationModal()
		}
		return m, nil
	}
	return m, nil
}

func (m *AppModel) dismissLocationModal() {
	m.modal = noModal
	if prompt := m.externalFilePrompt; prompt != nil {
		m.modal, m.modalFocus = prompt.modal, prompt.focus
		m.externalFilePrompt = nil
	}
}

func (m *AppModel) confirmSourceEditor() tea.Cmd {
	viewer := m.modal == openViewerModal
	if prompt := m.externalFilePrompt; m.modal == openExternalModal && prompt != nil {
		m.dismissLocationModal()
		return prompt.file.open()
	}
	m.modal = noModal
	if viewer {
		return m.openChildViewer(m.pendingLocation.path, m.pendingLocation.line, false)
	}
	cmd := m.openSourceEditor(m.pendingLocation)
	if cmd == nil {
		return m.reportLocationError("File does not exist on disk.")
	}
	return cmd
}

func (m AppModel) locationModalContent(width int) (string, []modalMouseRegion) {
	if m.modal == gotoLineModal {
		title, closeRegion := m.modalTitle("Go to line", width)
		prefix := title + "\n"
		room := width - lipgloss.Width(gotoLinePrompt)
		// The range follows the number as it grows.
		var guide string
		if doc := m.tab().doc; doc != nil && doc.Known == nil {
			guide = fmt.Sprintf(" (1-%d)", max(1, doc.SourceLineCount()))
			if room < 2*len(guide) {
				guide = ""
			}
		}
		// The current line is only a default, so it is as faint as the range.
		text, _ := m.lineInput.view(max(1, room-len(guide)), "")
		if m.lineInput.Value() == "" {
			text = footerStyle.Render(strconv.Itoa(max(1, m.tab().cursorLine)))
		}
		content := prefix + gotoLinePrompt + text + footerStyle.Render(guide) + "\n\n"
		if m.locationError != "" {
			content += lipgloss.Wrap(m.locationError, max(1, width), "") + "\n\n"
		}
		regions := []modalMouseRegion{{
			rect:   mouseRect{top: strings.Count(prefix, "\n"), bottom: strings.Count(prefix, "\n") + 1, right: width},
			action: modalMouseAction{lineInput: true},
		}}
		buttons, buttonRegions := layoutModalActions([]modalButtonSpec{
			{rendered: m.renderPrimaryModalButton(m.icons.Label(icons.GoTo, "Go"), "enter", m.modalFocus == 1), action: modalMouseAction{focus: 1}},
			{rendered: m.renderModalButton(m.icons.Label(icons.Close, "Cancel"), "esc", m.modalFocus == 2), action: modalMouseAction{focus: 2}},
		}, width, strings.Count(content, "\n"))
		return content + buttons, append(append(regions, buttonRegions...), closeRegion)
	}
	target := m.pendingLocation.path
	if m.pendingLocation.line > 0 {
		target += fmt.Sprintf(" L%d", m.pendingLocation.line)
	}
	caption, explanation := "Open in editor?", "This location is not in the review."
	openIcon := icons.Edit
	if m.modal == openExternalModal {
		caption, explanation = "Open in external application?", "Your default application will open this file."
		if prompt := m.externalFilePrompt; prompt != nil {
			pathColor := lipgloss.LightDark(terminalIsDark)(headerPathCyan, textColors.cyan)
			target = lipgloss.NewStyle().Foreground(pathColor).Render(lipgloss.Wrap(trustLabel(prompt.file.path), max(1, width), "/"))
		}
		openIcon = icons.External
	}
	title, closeRegion := m.modalTitle(caption, width)
	prefix := lipgloss.Wrap(title+"\n"+
		target+"\n"+explanation+"\n\n", max(1, width), "")
	openKey, cancelKey := "y", "n / esc"
	if m.modal == openViewerModal {
		// Leaving the project deserves attention, which the frame's color asks for.
		name := lipgloss.NewStyle().Foreground(textColors.cyan)
		title, closeRegion = m.modalTitle("Open in a viewer?", width, warning)
		outside := "this project"
		if m.childViewer.outsideTree {
			outside = "this review's file tree"
		}
		prefix = lipgloss.Wrap(title+"\n"+
			`The link "`+name.Render(m.childViewer.link)+`" points outside `+outside+".\n"+
			"Open it in the project directory "+name.Render(m.childViewer.root)+" read-only?\n\n"+
			"Closing the viewer (with "+lipgloss.NewStyle().Foreground(warning).Render("q")+") returns to this session.\n\n", max(1, width), "")
		openIcon = icons.External
		openKey, cancelKey = "enter", "esc"
	}
	buttons, regions := layoutModalActions([]modalButtonSpec{
		{rendered: m.renderPrimaryModalButton(m.icons.Label(openIcon, "Open"), openKey, m.modalFocus == 0), action: modalMouseAction{focus: 0}},
		{rendered: m.renderModalButton(m.icons.Label(icons.Close, "Cancel"), cancelKey, m.modalFocus == 1), action: modalMouseAction{focus: 1}},
	}, width, strings.Count(prefix, "\n"))
	return prefix + buttons, append(regions, closeRegion)
}
