package tui

import (
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/form"
	"github.com/crittylabs/critty/v4/internal/icons"
)

const footerMinHeight = 22
const footerHelpPrompt = "M-? (Meta+Shift+?) opens Help"

func (m AppModel) footerHeight() int {
	if footer := m.renderFooter(); footer != "" {
		return lipgloss.Height(footer)
	}
	return 0
}

func (m AppModel) footerEchoWidth() int {
	if len(m.footerActions()) == 0 {
		return m.width
	}
	return m.width / 2
}

func (m AppModel) renderFooter() string {
	footer, _ := m.renderFooterLayout(0)
	return footer
}

type footerKeyRegion struct {
	rect mouseRect
	key  tea.KeyPressMsg
}

func (l renderedScreenLayout) footerKeyAt(mouse tea.Mouse) (footerKeyRegion, bool) {
	for _, region := range l.modalRegions {
		if region.rect.contains(mouse) {
			return footerKeyRegion{}, false
		}
	}
	for _, region := range l.footerKeys {
		if region.rect.contains(mouse) {
			return region, true
		}
	}
	return footerKeyRegion{}, false
}

// footerRegions holds the clickable parts of a rendered footer.
type footerRegions struct {
	keys    []footerKeyRegion
	buttons []placedButton
}

// placedButton is a screen button with the rectangle it was drawn in.
type placedButton struct {
	id   screenButton
	rect mouseRect
}

// footerButton is a footer action and the screen button it triggers.
type footerButton struct {
	id   screenButton
	text string
}

// renderFooterLayout renders the footer for screen row top and reports where
// its keys and buttons were drawn.
func (m AppModel) renderFooterLayout(top int) (string, footerRegions) {
	footer, keys, buttons := m.renderFooterParts(top)
	return footer, footerRegions{keys: keys, buttons: buttons}
}

func (m AppModel) renderFooterParts(top int) (string, []footerKeyRegion, []placedButton) {
	if m.width <= 0 {
		return "", nil, nil
	}
	if resize := m.tableResize; resize != nil && !resize.dragging && m.activePaneSearch() == nil {
		hint := "Table · `←``↓``↑``→` cell · S-arrows select · `s` sort · `w` width · `-` row lines · `g` reset · `q` done"
		if footerGuideWidth(hint) > m.width {
			hint = "Table · `←``↓``↑``→` · S-arrows select · `s` sort · `w` width · `-` lines · `g` reset · `q`"
		}
		if resize.selection != nil {
			hint = "Table · `S-↑``S-↓``S-←``S-→` select cells · `M-w` copy table · `ESC` cancel"
		} else if m.notice.text == "Copied table" {
			hint = "Copied table · `←``↓``↑``→` cell · `q` done"
		} else if view := m.tablePane(resize.area); view != nil && view.caretMode {
			hint = "Table Caret · `F7` cells · `M-h` select cell · `M-w` copy · `q` done"
		} else if m.hasTextSelection() || m.story.selection.hasText() || m.folder.pane != nil && m.folder.pane.hasTextSelection() {
			hint = "Table · `M-w` copy cell · `←``↓``↑``→` move · `q` done"
		}
		if resize.sizing {
			hint = "Column width · `←``→` width · `Tab` next · `S-Tab` previous · `=` fit · `g` reset · `q` done"
			if footerGuideWidth(hint) > m.width {
				hint = "Width · `←``→` · `Tab` next · `=` fit · `g` reset · `q` done"
			}
		}
		footer, keys := renderFooterKeys(hint, footerNoticeStyle, m.width, top)
		return footer, keys, nil
	}
	if m.linkNav != nil && m.modal == noModal && m.notice.text == "" {
		footer, keys := renderFooterKeys(m.linkNavGuide(), footerNoticeStyle, m.width, top)
		return footer, keys, nil
	}
	if m.resizeStart != nil {
		hint := "Resize · `←``↓``↑``→` / `h``j``k``l` / `C-b`/`C-n`/`C-p`/`C-f` move border · `RET` apply · `C-c`/`C-g` cancel"
		if footerGuideWidth(hint) > m.width {
			hint = "Resize · `←``↓``↑``→` move · `RET` apply · `C-c`/`C-g` cancel"
		}
		footer, keys := renderFooterKeys(hint, footerNoticeStyle, m.width, top)
		return footer, keys, nil
	}
	if m.isearch.active && m.modal == noModal {
		return m.renderISearchPrompt() + strings.Repeat("\n ", max(0, m.isearch.echoRows-1)), nil, nil
	}
	if p := m.story.viewer; p != nil && p.isearch.active && m.modal == noModal {
		return p.renderISearchPrompt() + strings.Repeat("\n ", max(0, p.isearch.echoRows-1)), nil, nil
	}
	if p := m.folder.pane; p != nil && m.modal == noModal && !m.controlXPending {
		if p.isearch.active {
			return p.renderISearchPrompt(), nil, nil
		}
		if m.notice.text == "" && m.locationError == "" {
			actions := ""
			if m.folder.note != nil {
				actions += " · `I` images"
			}
			if len(m.applications) > 0 {
				actions += " · `a` applications · `M-e` edit"
			}
			if m.focused == contentPane {
				if guide := p.footerSourceGuide(false); guide != "" {
					footer, keys := renderFooterKeys(guide+actions+" · `Esc` close", footerStyle, m.width, top)
					return appendFooterProblem(footer, p.currentCommandProblem(), m.width), keys, nil
				}
			}
			footer, keys := renderFooterKeys(" Local folder preview"+actions+" · `Tab` switch panes · `Esc` close", footerStyle, m.width, top)
			if m.focused == contentPane {
				footer = appendFooterProblem(footer, p.currentCommandProblem(), m.width)
			}
			return footer, keys, nil
		}
	}

	echo, style, wrap, guide := m.footerEcho()
	buttons := m.footerActions()
	echoWidth := m.width
	if len(buttons) > 0 {
		echoWidth /= 2
	}
	if echo == footerHelpPrompt && echoWidth < ansi.StringWidth(echo) {
		echo = "M-? Help"
	}
	if echo == footerHelpPrompt || echo == "M-? Help" {
		echo = strings.Replace(echo, "M-?", "`M-?`", 1)
		guide = true
	}
	var keys []footerKeyRegion
	var left string
	if guide {
		left, keys = renderFooterKeys(echo, style, echoWidth, top)
		left = appendFooterProblem(left, m.currentCommandProblem(), echoWidth)
	} else {
		left = renderFooterEcho(echo, style, echoWidth, wrap)
	}
	if len(buttons) == 0 {
		if left == "" && m.modal == noModal && (m.browser != nil || len(m.tabs) > 0 || m.comparison.active()) {
			left = " "
		}
		return left, keys, nil
	}
	left = lipgloss.NewStyle().Width(echoWidth).Render(left)
	right, placed := m.renderFooterButtons(buttons, m.width-echoWidth)
	for i := range placed {
		placed[i].rect = placed[i].rect.shifted(echoWidth, top)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right), keys, placed
}

// Only guide text authored here marks keys with backticks.  Notices and
// errors are rendered separately and cannot introduce mouse actions.
func renderFooterKeys(guide string, style lipgloss.Style, width, top int) (string, []footerKeyRegion) {
	if guide == "" || width <= 0 {
		return "", nil
	}
	var rows []string
	var regions []footerKeyRegion
	for i, line := range strings.Split(guide, "\n") {
		row, keys := renderFooterKeyLine(line, style, width, top+i)
		rows = append(rows, row)
		regions = append(regions, keys...)
	}
	return strings.Join(rows, "\n"), regions
}

func renderFooterKeyLine(guide string, style lipgloss.Style, width, top int) (string, []footerKeyRegion) {
	var out strings.Builder
	var regions []footerKeyRegion
	x := 0
	if footerGuideWidth(guide) > width {
		width--
	}
	keyStyle := keyLabelStyle()
	targetStyle := lipgloss.NewStyle().Foreground(mixColors(subtle, textColors.cyan, 50))
	follow := tea.KeyPressMsg{Code: 'o', Text: "o"}
	for i, part := range strings.Split(guide, "`") {
		if i%2 == 1 {
			end := x + ansi.StringWidth(part)
			if end > width {
				out.WriteString(style.Render("…"))
				break
			}
			out.WriteString(keyStyle.Render(part))
			if key, ok := footerGuideKey(part); ok {
				regions = append(regions, footerKeyRegion{mouseRect{left: x, right: end, top: top, bottom: top + 1}, key})
			}
			x = end
			continue
		}
		// Text between keys may hold a link's destination between marks.
		for _, text := range footerGuideText(part) {
			textStyle := style
			if text.target {
				textStyle = targetStyle.Underline(text.url)
			}
			end := x + ansi.StringWidth(text.text)
			cut := end > width
			if cut {
				text.text, end = ansi.Cut(text.text, 0, max(0, width-x)), width
			}
			out.WriteString(textStyle.Render(text.text))
			if text.url && end > x {
				regions = append(regions, footerKeyRegion{mouseRect{left: x, right: end, top: top, bottom: top + 1}, follow})
			}
			if cut {
				out.WriteString(style.Render("…"))
				return out.String(), regions
			}
			x = end
		}
	}
	return out.String(), regions
}

// The marks set off a link's destination in a guide: one pair for a URL,
// which is underlined and follows the link on a click, and the other for
// any other destination.
const (
	footerURLMark    = "\x1e"
	footerTargetMark = "\x1f"
)

type footerGuideSpan struct {
	text        string
	target, url bool
}

func footerGuideText(part string) []footerGuideSpan {
	var spans []footerGuideSpan
	for part != "" {
		start := strings.IndexAny(part, footerURLMark+footerTargetMark)
		if start < 0 {
			break
		}
		mark := part[start : start+1]
		length := strings.Index(part[start+1:], mark)
		if length < 0 {
			break
		}
		if start > 0 {
			spans = append(spans, footerGuideSpan{text: part[:start]})
		}
		spans = append(spans, footerGuideSpan{text: part[start+1 : start+1+length], target: true, url: mark == footerURLMark})
		part = part[start+length+2:]
	}
	if part != "" {
		spans = append(spans, footerGuideSpan{text: part})
	}
	return spans
}

var footerGuideMarks = strings.NewReplacer("`", "", footerURLMark, "", footerTargetMark, "")

func footerGuideWidth(guide string) int {
	return ansi.StringWidth(footerGuideMarks.Replace(guide))
}

// keyLabelStyle marks a key name within running text, as in the footer guide
// and Help.  Keys attached to a button use the button keycap styles.
func keyLabelStyle() lipgloss.Style {
	ld := lipgloss.LightDark(terminalIsDark)
	return lipgloss.NewStyle().
		Foreground(ld(lipgloss.Color("#694B12"), lipgloss.Color("#E5C489"))).
		Background(ld(lipgloss.Color("#F0E2C6"), lipgloss.Color("#42351F")))
}

func footerGuideKey(label string) (tea.KeyPressMsg, bool) {
	var key tea.KeyPressMsg
	switch {
	case strings.HasPrefix(label, "M-"):
		key.Mod, label = tea.ModAlt, label[2:]
	case strings.HasPrefix(label, "C-"):
		key.Mod, label = tea.ModCtrl, label[2:]
	case strings.HasPrefix(label, "S-"):
		key.Mod, label = tea.ModShift, label[2:]
	}
	switch strings.ToUpper(label) {
	case "RET":
		key.Code = tea.KeyEnter
	case "SPC", "SPACE":
		key.Code = tea.KeySpace
	case "ESC":
		key.Code = tea.KeyEscape
	case "TAB":
		key.Code = tea.KeyTab
	case "BACKSPACE":
		key.Code = tea.KeyBackspace
	case "DEL":
		key.Code = tea.KeyDelete
	case "←":
		key.Code = tea.KeyLeft
	case "→":
		key.Code = tea.KeyRight
	case "↑":
		key.Code = tea.KeyUp
	case "↓":
		key.Code = tea.KeyDown
	default:
		r, n := utf8.DecodeRuneInString(label)
		if n == 0 || n != len(label) {
			return key, false
		}
		key.Code = r
		if key.Mod == 0 {
			key.Text = label
		}
	}
	return key, true
}

func renderFooterEcho(text string, style lipgloss.Style, width int, wrap bool) string {
	if text == "" || width <= 0 {
		return ""
	}
	if !wrap {
		return style.Render(ansi.Truncate(text, width, "…"))
	}
	first, rest, _ := strings.Cut(lipgloss.Wrap(text, width, ""), "\n")
	if rest == "" {
		return style.Render(first)
	}
	return style.Render(first) + "\n" + style.Render(ansi.Truncate(strings.ReplaceAll(rest, "\n", " "), width, "…"))
}

func appendFooterProblem(guide, problem string, width int) string {
	if problem == "" {
		return guide
	}
	problem = headerLabel(problem)
	if guide == "" {
		return renderFooterEcho(problem, footerErrorStyle, width, true)
	}
	if !strings.Contains(guide, "\n") && ansi.StringWidth(guide)+3+ansi.StringWidth(problem) <= width {
		return guide + " · " + footerErrorStyle.Render(problem)
	}
	return guide + "\n" + renderFooterEcho(problem, footerErrorStyle, width, true)
}

func (m AppModel) footerEcho() (string, lipgloss.Style, bool, bool) {
	switch {
	case m.prCheck.loading:
		return "Reloading GitHub PR…  ESC cancel", footerNoticeStyle, false, false
	case m.prCheck.cancel != nil:
		return "Checking GitHub PR…  ESC cancel", footerNoticeStyle, false, false
	case m.prCheck.problem != "":
		return headerLabel(m.prCheck.problem), footerErrorStyle, true, false
	case m.reload.err != nil:
		return m.renderReloadStatus(), footerErrorStyle, true, false
	case m.locationError != "":
		if m.locationError == copiedTextNotice || strings.HasPrefix(m.locationError, "Opened ") {
			return headerLabel(m.locationError), footerNoticeStyle, false, false
		}
		return headerLabel(m.locationError), footerErrorStyle, true, false
	case m.modal == noModal && m.prCheck.watchProblem != "":
		return headerLabel(m.prCheck.watchProblem), footerNoticeStyle, true, false
	case m.modal == noModal && m.prCheck.changed:
		return "PR head or base changed. Reload? M-r or click Reload PR", footerNoticeStyle, true, false
	case m.modal == noModal && m.prCheck.polling:
		return "Watch: checking GitHub PR…", footerNoticeStyle, false, false
	case m.finishPromptWarning != "" && m.modal == noModal:
		return headerLabel(m.finishPromptWarning), footerErrorStyle, true, false
	case m.controlXPending:
		if m.canProjectSearch() && m.modal == noModal {
			if m.canStartTreeReview() {
				return "C-x · `C-c` exit · `↑``↓``←``→` focus · `w` resize · `/` search · `C-q` tree review · `C-g` cancel", footerStyle, false, true
			}
			return "C-x · `C-c` exit · `↑``↓``←``→` focus · `w` resize · `/` project search · `C-g` cancel", footerStyle, false, true
		}
		if m.modal == noModal {
			if m.focused == contentPane && len(m.tabs) > 0 && m.tab().doc != nil && !m.tab().isBinary {
				return "C-x · `C-c` exit · `↑``↓``←``→` focus · `w` resize · `h` select all · `C-g` cancel", footerStyle, false, true
			}
			return "C-x · `C-c` exit · `↑``↓``←``→` focus · `w` resize · `C-g` cancel", footerStyle, false, true
		}
		return "C-x · `C-c` exit · `h` select all · `C-g` cancel", footerStyle, false, true
	case m.metaSPending:
		if m.canToggleIgnored() {
			return "M-s · `s` SmartCase · `h` ignored · `C-g` cancel", footerStyle, false, true
		}
		return "M-s · `s` SmartCase · `C-g` cancel", footerStyle, false, true
	case m.search != nil && m.sidebarView == projectSearchView && m.search.prefix:
		hint := "M-s · `i` case · `s` SmartCase · `w` word · `r` regexp"
		if m.canToggleIgnored() {
			hint += " · `h` ignored"
		}
		return hint, footerStyle, false, true
	// A dialog echoes a notice itself; a warning also stays here, undimmed.
	case m.notice.text != "" && (m.notice.warning || !m.noticeInDialog()):
		if m.notice.warning {
			return headerLabel(m.notice.text), footerErrorStyle, true, false
		}
		return headerLabel(m.notice.text), footerNoticeStyle, false, false
	case m.editorMark && m.isTextModal() && m.modalTextarea.Focused() && !m.modalTextarea.HasSelection():
		return "Mark set · move to select", footerStyle, false, true
	case m.modal != noModal && m.modal != helpModal && m.modalSelectedText() != "":
		return "`C-c`/`C-g` · `ESC` cancel selection", footerStyle, false, true
	case m.height < footerMinHeight:
		return "", footerStyle, false, true
	case m.projectSearchFocused():
		hint := "`Tab` fields · `M-s` mode · `RET` search · `Esc` Files"
		switch m.search.field {
		case typeField:
			s := m.search
			switch {
			case s.labelFocus != 0:
				hint = "`←`/`→` move · `Backspace`/`Del`/`C-d` remove type"
			case s.menu.active():
				hint = "`↑`/`↓` select · `Tab` add · `Esc` dismiss"
			case s.inputs[2].Value() != "" && !s.menu.dismissed:
				hint = "No completion"
			case len(s.labels) > 0:
				hint = "Prefix + `Tab` · `←` select · `Backspace` remove"
			default:
				hint = "Prefix + `Tab` to add a type · Empty for all"
			}
		case hitsField:
			hint = "`↑``↓` preview · `RET` open · `/` edit · `Esc` Files"
		}
		return hint, footerStyle, false, true
	case m.modal == commitPickerModal && m.editingCommitRange():
		return "`RET` save range · `ESC` cancel", footerStyle, false, true
	case m.modal == commitPickerModal:
		if m.reviewModel().comparison.loadRemote != nil {
			return "`RET` view commit · `ESC` cancel", footerStyle, false, true
		}
		return "`RET` view commit · `SPC` edit range", footerStyle, false, true
	case m.modal == helpModal:
		return "`M-?` close Help", footerStyle, false, true
	case m.modal != noModal:
		return footerHelpPrompt, footerStyle, false, false
	}
	guide := m.footerFocusGuide()
	if len(m.applications) > 0 && (m.focused == contentPane || m.focused == commentPane && m.sidebarView == filesView) {
		if guide == footerHelpPrompt {
			guide = "`a` applications · `M-e` edit · `M-?` Help"
		} else if m.focused == commentPane {
			guide += " · `a` applications · `M-e` edit"
		}
	}
	return guide, footerStyle, false, true
}

// Keep command diagnostics out of the key guide parser.
func (m AppModel) currentCommandProblem() string {
	if m.modal != noModal || m.controlXPending || m.metaSPending || m.focused != contentPane || m.viewedFocused || len(m.tabs) == 0 || m.hasTextSelection() {
		return ""
	}
	t := m.tab()
	if t.selecting || t.cursorOnAnnotation || t.cursorOnForm || contextSide(t.cursorSide) {
		return ""
	}
	line, before := t.cursorLine, t.cursorSide == "old"
	if problem := t.preview.side(before).problem; problem != "" || !t.isMarkdown {
		return problem
	}
	var opening int
	if parsed := t.markdownSourceLine(line, before); parsed != nil {
		opening = parsed.fenceOpening
	}
	if state := t.markdownFilterState; state != nil && !before && opening > 0 {
		if problem := state.problems[t.markdownOrigin(opening).source]; problem != "" {
			return problem
		}
	}
	for i := range t.markdownImages {
		ref := &t.markdownImages[i]
		if ref.before != before || ref.problem == "" {
			continue
		}
		if line == ref.line || ref.renderFirst > 0 && line >= ref.renderFirst && line <= ref.line {
			return ref.problem
		}
		if opening > 0 && ref.renderFirst > 0 {
			if start := t.markdownSourceLine(ref.renderFirst, before); start != nil && start.fenceOpening == opening {
				return ref.problem
			}
		}
	}
	return ""
}

func (m AppModel) footerFocusGuide() string {
	if m.comparison.selection.hasText() || m.focused == commitPane && m.comparison.lineSelecting {
		return "`M-w` copy · `ESC` cancel selection"
	}
	if m.story.selection.hasText() {
		if !m.readOnly {
			return "`M-w` copy · `RET` comment · `ESC` cancel"
		}
		return "`M-w` copy · `ESC` cancel selection"
	}
	if m.storyFocused() {
		guide := "`F7` Caret · `C-s` search"
		if block := m.story.layout.horizontalBlockAtLine(m.story.sourceLine(m.story.cursor)); block != nil && len(block.tableWidths) > 0 {
			guide = "`T` table · " + guide
		}
		return guide
	}
	if m.focused == commitPane {
		return "`M-n`/`M-p` switch commit · `n`/`N` jump to message"
	}
	if len(m.tabs) == 0 {
		return footerHelpPrompt
	}
	t := m.tab()
	if m.focused == contentPane && (t.selecting || m.hasTextSelection()) {
		if m.readOnly {
			return "`M-w` copy · `@` ref · `ESC` cancel"
		}
		return "`M-w` copy · `@` ref · `RET` comment · `ESC` cancel"
	}
	if m.focused == contentPane && m.viewedFocused {
		if m.browser != nil || t.searchFile {
			if t.pinned {
				return "`SPC` unpin this file"
			}
			return "`SPC` pin this file"
		}
		if m.canMarkViewed(t) {
			if m.isViewed(t.path) {
				return "`SPC` mark as unviewed"
			}
			return "`SPC` mark as viewed"
		}
	}
	if id := m.selectedCommentID(); id != "" {
		return m.footerThreadGuide(id)
	}
	guide := m.footerLineGuide(t)
	if m.focused != contentPane || m.caretMode || t.cursorOnAnnotation || t.doc == nil || t.cursorLine < 1 {
		return guide
	}
	// Down enters the first visible thread on this side of the line.
	anns := m.annotationsAfterLine(t.cursorLine, t.cursorSide)
	if len(anns) == 0 || !anns[0].resolved {
		return guide
	}
	hint := "`j` view resolved thread"
	if m.threadCollapsed(anns[0].id, true, anns[0].drifted, true) {
		hint = "`j` focus resolved thread"
	}
	if guide == footerHelpPrompt {
		return hint
	}
	return hint + " · " + guide
}

func (m AppModel) footerLineGuide(t *FileTab) string {
	if m.focused == contentPane && !m.readOnly && !t.markdownSourceView && t.cursorSide == "" && !t.cursorOnAnnotation {
		if item := m.formRows[t.path][t.cursorLine].item; item != nil {
			switch {
			case item.RankFixed:
				return "`SPC` confirm order · fixed item"
			case item.Rank:
				return "`SPC` confirm · `M-↑`/`M-↓` move · `M-←`/`M-→` level"
			case item.SelectAll != nil:
				return "`SPC` select or clear all"
			case form.IsTextField(*item):
				return "`SPC` edit answer"
			case item.Choice:
				return "`SPC` choose option"
			default:
				return "`SPC` toggle answer"
			}
		}
	}
	if m.focused == commentPane && m.sidebarView == filesView && m.outline.focused {
		return "`↑`/`↓` jump to entry · `RET` return to source"
	}
	if guide := m.footerSourceGuide(true); guide != "" {
		return guide
	}
	if m.focused == contentPane && (m.textFilePreview() || t.isBinary && imagePath(t.path)) && len(t.imageTargets()) > 0 &&
		!(mermaidFilePath(t.path) && (!m.images.enabled || m.images.hidden)) {
		return "`o` open image"
	}
	if m.caretMode && m.focused == contentPane {
		return "`M-b`/`M-f` move by word · `v`/`C-SPC` select text"
	}
	return footerHelpPrompt
}

func (m AppModel) footerThreadGuide(id string) string {
	comment, drifted := m.driftedComment(id)
	open := "`RET` open"
	if m.threadCollapsed(id, comment.Resolved, drifted, true) {
		open = "`RET` unfold"
	}
	var actions string
	switch {
	case m.readOnly:
		if open == "`RET` open" {
			actions = " · `←` fold"
		}
	case comment.Resolved:
		actions = " · `r` reopen"
	default:
		actions = " · `r` resolve · `R` resolve+next"
	}
	if !m.readOnly && m.canDeleteComment(id) {
		actions += " · `d` delete"
	}
	width := m.footerEchoWidth()
	guide := open + actions
	const threads = " · `[`/`]` threads"
	const shortThreads = " · `[`/`]`"
	for _, nav := range []string{" · `[` prev · `]` next thread", threads, shortThreads} {
		if footerGuideWidth(guide+nav) <= width {
			guide += nav
			for _, pending := range []string{" · `{` prev · `}` next unresolved", " · `{`/`}` unresolved"} {
				if footerGuideWidth(guide+pending) <= width {
					return guide + pending
				}
			}
			return guide
		}
	}
	if m.height >= 30 && footerGuideWidth(threads) <= width {
		return guide + "\n" + strings.TrimPrefix(threads, " · ")
	}
	return strings.TrimPrefix(shortThreads, " · ") + " · " + guide
}

func (m AppModel) footerSourceGuide(links bool) string {
	if m.focused != contentPane || len(m.tabs) == 0 || m.viewedFocused {
		return ""
	}
	t := m.tab()
	if t.doc == nil || t.cursorLine < 1 || t.selecting || t.cursorOnAnnotation || t.cursorOnForm {
		return ""
	}
	if contextSide(t.cursorSide) {
		return m.footerContextGuide(t)
	}
	line, before := t.cursorLine, t.cursorSide == "old"
	if t.panelBar(lineRef{line: line, side: t.cursorSide}) != nil {
		return "`←`/`→` switch Markdown tab"
	}
	table := m.currentSortableTable() != nil
	block := m.horizontalBlockAtLine(line)
	scroll := t.cursorSide == "" && block != nil && block.window.maxOffset() > 0
	var preview, skippedFilter, skippedLaTeX bool
	var opening int
	if parsed := t.markdownSourceLine(line, before); parsed != nil {
		opening = parsed.fenceOpening
		if state := t.markdownFilterState; state != nil && !before {
			skippedFilter = state.restricted[opening]
		}
	}
	// Distinct destinations decide between "link" and "links" in the guide.
	linkURIs := map[string]bool{}
	if parsed := t.markdownParsedLine(line, before); parsed != nil {
		preview = parsed.previewTokens != nil || parsed.previewHidden || len(parsed.wikiEmbeds) > 0
		for _, span := range parsed.frontmatterLinks {
			linkURIs[span.uri] = true
		}
		for _, token := range parsed.tokens {
			if token.uri != "" && !strings.HasPrefix(token.uri, foldPrefix) {
				linkURIs[token.uri] = true
			}
		}
	}
	for _, ref := range t.markdownImages {
		if ref.before != before {
			continue
		}
		if ref.renderBody != "" {
			onFormula := line >= ref.renderFirst && line <= ref.line
			preview = preview || onFormula
			if ref.latexRestricted {
				start := t.markdownSourceLine(ref.renderFirst, before)
				if onFormula || opening > 0 && start != nil && start.fenceOpening == opening {
					skippedLaTeX = true
				}
			}
		} else if line == ref.line {
			preview = true
			linkURIs[ref.target().uri()] = true
		}
	}
	source := t.isMarkdown && (preview || t.markdownLineOverride == (lineRef{line: line, side: t.cursorSide}))
	if links {
		for _, span := range m.documentLinkSpans(line, before) {
			linkURIs[span.uri] = true
		}
	}
	link := links && len(linkURIs) > 0
	var hints []string
	switch {
	case skippedFilter && skippedLaTeX:
		hints = append(hints, "Filter and LaTeX skipped (untrusted project)")
	case skippedFilter:
		hints = append(hints, "Filter skipped (untrusted project)")
	case skippedLaTeX:
		hints = append(hints, "LaTeX skipped (untrusted project)")
	}
	if parsed := t.markdownParsedLine(line, before); parsed != nil && parsed.fold != nil && parsed.fold.first == line {
		if t.foldOpen(parsed.fold) {
			hints = append(hints, "`RET` fold")
		} else {
			hints = append(hints, "`RET` unfold")
		}
	}
	if table {
		hints = append(hints, "`T` table")
	}
	if source {
		hint := "`u` line source · `M-u` file source"
		if table || link || scroll {
			hint = "`u`/`M-u` source"
		}
		hints = append(hints, hint)
	}
	if links {
		ref := lineRef{line: line, side: t.cursorSide}
		backlinks := len(quoteIDsOnLine(t, ref))
		if explicit := len(m.explicitBacklinks(t)[ref]); explicit > 0 {
			backlinks += explicit
		}
		_, code := t.markdownCodeChoice(line, before)
		// A lone link says where it leads.
		var target string
		if len(linkURIs) == 1 && backlinks == 0 && !code {
			for uri := range linkURIs {
				if !strings.HasPrefix(uri, "critty://") || isWikiLinkURI(uri) || markdownFootnoteLine(uri) > 0 {
					target = m.linkDestinationLabel(uri)
				}
			}
		}
		if hint := openKeyHint(len(linkURIs), backlinks, code, len(hints) > 0 || scroll, target); hint != "" {
			hints = append(hints, hint)
		}
	}
	if scroll {
		hints = append(hints, "`(`/`)` scroll")
	}
	if t.cursorSide == "" && block != nil && len(block.tableWidths) > 0 && !t.markdownSourceAt(line, false) {
		if !table {
			hints = append(hints, "`T` table")
		}
	}
	return strings.Join(hints, " · ")
}

// footerLinkTargetWidth bounds a link's destination in the guide, so the
// hints after it keep their room.
const footerLinkTargetWidth = 60

// footerLinkTarget marks a link's destination for the guide, where an
// absolute URL is underlined and can be clicked to follow it.
func footerLinkTarget(target string) string {
	target = strings.ReplaceAll(headerLabel(target), "`", "'")
	if target == "" {
		return ""
	}
	mark := footerTargetMark
	if u, err := url.Parse(target); err == nil && len(u.Scheme) > 1 && (u.Host != "" || u.Opaque != "") {
		mark = footerURLMark
	}
	return mark + ansi.Truncate(target, footerLinkTargetWidth, "…") + mark
}

// openKeyHint says what `o` does on a line with the given destinations.  One
// destination is followed at once and several open a menu, so the nouns
// agree in number with what the key will offer.  A lone link names target,
// its destination, when one is given.
func openKeyHint(links, backlinks int, code, compact bool, target string) string {
	if target = footerLinkTarget(target); target != "" {
		return "`o` follow link: " + target
	}
	plural := func(n int, noun string) string {
		if n > 1 {
			return noun + "s"
		}
		return noun
	}
	var nouns []string
	if links > 0 {
		nouns = append(nouns, plural(links, "link"))
	}
	if backlinks > 0 {
		nouns = append(nouns, plural(backlinks, "backlink"))
	}
	var actions []string
	if len(nouns) > 0 {
		actions = append(actions, "follow "+strings.Join(nouns, " or "))
	}
	if code {
		actions = append(actions, "copy code")
	}
	if len(actions) == 0 {
		return ""
	}
	hint := "`o` " + strings.Join(actions, " or ")
	if len(nouns) > 0 && !code && !compact {
		hint += " on this line"
	}
	return hint
}

// footerContextGuide names the keys of a row that stands for unchanged or
// unread lines.
func (m AppModel) footerContextGuide(t *FileTab) string {
	actions := m.contextActions(t, t.cursorLine)
	switch {
	case len(actions) == 0:
		return ""
	case t.viewPage != nil && t.cursorLine == t.viewMoreLine():
		return "`RET` load more"
	case len(actions) == 2:
		return "`RET` show more lines · `←`/`→` choose direction"
	}
	return "`RET` show more lines"
}

func (m AppModel) footerActions() []footerButton {
	copyText := footerButton{buttonCopyText, m.copyTextButton()}
	askAI := footerButton{buttonAskAI, renderFooterAction("Ask AI")}
	switch {
	case m.modal != noModal && m.modal != helpModal && m.modalSelectedText() != "":
		return []footerButton{copyText}
	case m.modal == noModal && m.hasSelectedSourceText():
		buttons := []footerButton{copyText}
		if !m.readOnly {
			buttons = append(buttons, footerButton{buttonQuoteComment, m.quoteCommentButton()})
			if m.canAskAI() {
				buttons = append(buttons, askAI)
			}
		}
		return buttons
	case m.height < footerMinHeight || m.modal == commitPickerModal:
		return nil
	case m.focused == commitPane && m.comparison.selection.hasText():
		return []footerButton{copyText}
	case len(m.tabs) == 0:
		return nil
	}
	buttons := []footerButton{
		{buttonSmartCase, m.renderFooterStatus(m.footerToggle(smartCase), "SmartCase")},
		{buttonLineNumbers, m.lineNumbersButton()},
		{buttonCaret, m.caretButton()},
		{buttonImages, m.imagesButton()},
	}
	if m.modal == noModal && m.canAskAI() {
		buttons = append([]footerButton{askAI}, buttons...)
	}
	if m.showPRReload() {
		buttons = append([]footerButton{{buttonReloadPR, renderFooterAction("Reload PR")}}, buttons...)
	}
	return buttons
}

func (m AppModel) showPRReload() bool {
	return m.prCheck.check != nil && m.modal == noModal && !m.comparison.active() && m.prCheck.changed && m.prCheck.cancel == nil
}

func renderFooterAction(label string) string {
	return footerActionStyle.Render(label + " ")
}

func (m AppModel) footerToggle(enabled bool) string {
	ld := lipgloss.LightDark(terminalIsDark)
	style := footerActionStyle.Padding(0).Width(2)
	if enabled {
		return style.Foreground(ld(lipgloss.Color("#246627"), lipgloss.Color("#82C899"))).
			Render(m.icons.Glyph(icons.ToggleOn, "☑︎"))
	}
	return style.Foreground(ld(lipgloss.Color("#646464"), lipgloss.Color("#A5A5A5"))).
		Render(m.icons.Glyph(icons.ToggleOff, "☐"))
}

func (m AppModel) renderFooterStatus(mark, label string) string {
	style := footerActionStyle.Padding(0)
	if m.icons {
		label = " " + label
	}
	return style.Render(" ") + mark + style.Render(label+" ")
}

// Wrap between whole actions so a visible button always has a complete hit area.
// renderFooterButtons lays the buttons out right-aligned in width columns and
// reports where each one was drawn, relative to the block.
func (m AppModel) renderFooterButtons(buttons []footerButton, width int) (string, []placedButton) {
	footer, placed, omitted := m.layoutFooterButtons(buttons, width)
	// SmartCase is the first to go, since M-s s also flips it.
	if i := slices.IndexFunc(buttons, func(b footerButton) bool { return b.id == buttonSmartCase }); omitted && i >= 0 {
		footer, placed, _ = m.layoutFooterButtons(slices.Delete(slices.Clone(buttons), i, i+1), width)
	}
	return footer, placed
}

func (m AppModel) layoutFooterButtons(buttons []footerButton, width int) (string, []placedButton, bool) {
	if width <= 0 {
		return "", nil, false
	}
	maxRows := 1
	if m.height >= 30 {
		maxRows = 2
	}
	separator := footerActionStyle.Padding(0).Foreground(footerActionDivider).Render(m.icons.Glyph(icons.DividerLeft, "‹"))
	leading := m.edge(icons.TabLeft, footerActionStyle.GetBackground(), lipgloss.NewStyle())

	var rows []string
	var placed []placedButton
	var row string
	rowWidth := 0
	omitted := false
	for _, button := range buttons {
		partWidth := lipgloss.Width(separator + button.text)
		if partWidth > width {
			omitted = true
			continue
		}
		if row != "" && rowWidth+partWidth > width {
			if len(rows)+1 == maxRows {
				omitted = true
				break
			}
			rows = append(rows, row)
			row, rowWidth = "", 0
		}
		if row == "" {
			row = leading
		} else {
			row += separator
		}
		left := lipgloss.Width(row)
		row += button.text
		rowWidth += partWidth
		placed = append(placed, placedButton{button.id, mouseRect{left: left, right: lipgloss.Width(row), top: len(rows), bottom: len(rows) + 1}})
	}
	if row != "" {
		rows = append(rows, row)
	}
	if omitted {
		if len(rows) == 0 {
			rows = append(rows, "…")
		} else if last := len(rows) - 1; lipgloss.Width(rows[last]) < width {
			rows[last] += footerStyle.Render("…")
		}
	}
	for i := range placed {
		// Each row is right-aligned on its own.
		placed[i].rect = placed[i].rect.shifted(width-lipgloss.Width(rows[placed[i].rect.top]), 0)
	}
	align := lipgloss.NewStyle().Width(width).Align(lipgloss.Right)
	return align.Render(strings.Join(rows, "\n")), placed, omitted
}
