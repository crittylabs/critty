package tui

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

var (
	commitLabelStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F3FFFF")).Background(lipgloss.Color("#14686E"))
	commitIDStyle    = commitLabelStyle.Foreground(lipgloss.Color("#113C40")).Background(lipgloss.Color("#82C8C9"))
)

type commitFileLink struct {
	left, right int
	commit      int
	path        string
}

type commitLog struct {
	details []gitpkg.CommitDetails
	width   int
	dark    bool
	rows    []string
	layout  renderedContentLayout
	starts  []int
	buttons []codeCopyButton
	files   map[int]commitFileLink
}

func (log *commitLog) addRow(styled, text string, left int) {
	row := len(log.rows)
	log.layout.textSpans = append(log.layout.textSpans, contentTextSpan{row: row, left: left, text: text})
	log.rows = append(log.rows, styled)
}

// The metadata frame starts in the gutter. The stat frame is inset one cell.
func (log *commitLog) frameRow(indent int, part string, line lipgloss.Style) {
	padding := max(0, log.width-indent-2-ansi.StringWidth(part))
	log.addRow(strings.Repeat(" ", indent)+line.Render("│")+part+line.Render(strings.Repeat(" ", padding)+"│"), ansi.Strip(part), indent+1)
}

func (log *commitLog) frameBottom(indent int, line lipgloss.Style) {
	log.addRow(strings.Repeat(" ", indent)+line.Render("╰"+strings.Repeat("─", max(0, log.width-indent-2))+"╯"), "", indent+1)
}

func (m AppModel) messageRows() []string {
	log := m.comparison.log
	width := max(1, m.width-2)
	if log.width == width && log.dark == terminalIsDark {
		return log.rows
	}
	log.width, log.dark = width, terminalIsDark
	log.rows, log.starts, log.buttons, log.layout = nil, nil, nil, renderedContentLayout{}
	log.files = make(map[int]commitFileLink)
	for i, d := range log.details {
		if i > 0 {
			log.addRow("", "", 0)
		}
		log.starts = append(log.starts, len(log.rows))
		m.appendCommitMessage(log, m.comparison.commits[m.comparison.index+i], d)
	}
	return log.rows
}

func (m AppModel) appendCommitMessage(log *commitLog, commit gitpkg.Commit, d gitpkg.CommitDetails) {
	width := log.width
	line := lipgloss.NewStyle().Foreground(commentBorderColor)
	rail := "╭──" + m.icons.Glyph(icons.DividerLeft, "‹") + " "
	tail := " " + m.icons.Glyph(icons.DividerRight, "›")
	button := codeCopyButtonLabel(m.icons)
	label := "commit "
	space := width - ansi.StringWidth(rail+label+" "+button+tail+"╮")
	id := ansi.Truncate(commit.ID, max(0, space), "…")
	head := line.Render(rail) + mdHeadingStyles[1].Render(label) + mdHeadingStyles[2].Bold(false).Render(id)
	buttonX := ansi.StringWidth(head) + 1
	head += " " + renderCodeCopyButton(button, "") + line.Render(tail)
	head += line.Render(strings.Repeat("─", max(0, width-ansi.StringWidth(head)-1)) + "╮")
	if buttonX+ansi.StringWidth(button) <= width {
		row := len(log.rows)
		log.buttons = append(log.buttons, codeCopyButton{
			rect: mouseRect{left: buttonX, right: buttonX + ansi.StringWidth(button), top: row, bottom: row + 1},
			body: commit.ID,
		})
	}
	log.addRow(ansi.Truncate(head, width, ""), label+id, ansi.StringWidth(rail))
	innerWidth := max(1, width-2)
	field := func(name, value string) {
		key := mdHeadingStyles[1].Render(name+":") + strings.Repeat(" ", 7-len(name))
		for _, part := range strings.Split(ansi.Wrap(key+value, innerWidth, ""), "\n") {
			log.frameRow(0, part, line)
		}
	}
	field("author", mdHeadingStyles[4].Bold(false).Render(headerLabel(d.Author)))
	date := newCodeHighlighter(lexers.Get("yaml"))("date: " + headerLabel(d.Date))[0]
	field("date", ansi.Cut(date, 6, ansi.StringWidth(date)))
	log.frameBottom(0, line)
	lines := strings.Split(strings.TrimRight(ansi.Strip(d.Message), "\n"), "\n")
	for i, text := range lines {
		lines[i] = headerLabel(strings.ReplaceAll(text, "\t", "    "))
	}
	bodyWidth := max(1, width-1)
	message := ansi.Wrap(mdHeadingStyles[0].Bold(true).Render(lines[0]), bodyWidth, "")
	if len(lines) > 1 {
		message += "\n" + m.renderMarkdownWithReferences("", strings.Join(lines[1:], "\n"), "", bodyWidth, false, nil)
	}
	for _, row := range strings.Split(message, "\n") {
		log.addRow(" "+row, strings.TrimRight(ansi.Strip(row), " "), 1)
	}
	if len(d.Files) == 0 {
		return
	}
	log.addRow("", "", 1)
	statHeader := " " + line.Render(rail) + mdHeadingStyles[1].Render("stat") + line.Render(tail)
	log.addRow(statHeader+line.Render(strings.Repeat("─", max(0, width-ansi.StringWidth(statHeader)-1))+"╮"), "", 1)
	for _, file := range d.Files {
		m.appendCommitFile(log, file, line)
	}
	log.frameBottom(1, line)
}

func (m AppModel) appendCommitFile(log *commitLog, file gitpkg.CommitFileStat, border lipgloss.Style) {
	path := headerLabel(file.Path)
	icon := m.renderFileTypeIcon(fileIcon(file.Path, file.Binary), lipgloss.NewStyle())
	stats := renderChangeCounts(file.Status.String(), file.Added, file.Deleted, file.IsBinary() || file.IsRasterImage(), file.BinarySizes, false, m.icons)
	line := icon + mdLinkStyle.Render(path) + " " + tabCountDelimiter.Render("(") + stats + tabCountDelimiter.Render(")")
	// Only the path is clickable. Each wrapped fragment uses terminal cell coordinates.
	pathStart := ansi.StringWidth(icon)
	pathEnd := pathStart + ansi.StringWidth(path)
	offset := 0
	for _, row := range hardwrapStyledRows(line, max(1, log.width-3)) {
		width := ansi.StringWidth(row)
		left, right := max(0, pathStart-offset), min(width, pathEnd-offset)
		if left < right {
			log.files[len(log.rows)] = commitFileLink{left: 2 + left, right: 2 + right, commit: m.comparison.index + len(log.starts) - 1, path: file.Path}
		}
		log.frameRow(1, row, border)
		offset += width
	}
}

func (m *AppModel) focusCommitFile(path string) bool {
	index := m.tabIndexForPath(path)
	if index < 0 {
		return false
	}
	m.commitRequest = nil
	m.clearCommitSelection()
	m.focused = contentPane
	m.recalculateLayout()
	m.selectTab(index)
	return true
}

func (m *AppModel) openCommitFile(link commitFileLink) tea.Cmd {
	if m.focusCommitFile(link.path) {
		return nil
	}
	// A historical file can disappear from the combined diff.
	cmd := m.selectCommit(link.commit)
	if cmd != nil {
		m.commitRequest.filePath = link.path
	}
	return cmd
}

// The cap includes both outer borders. Leave space for the diff on short terminals.
func (m AppModel) messageHeight() int {
	if m.paneSizes.commitRows > 0 {
		limit := max(1, m.maxCommitRows())
		return min(limit, max(minCommitRows, m.paneSizes.commitRows))
	}
	return max(1, min(max(15, m.height/4), m.height-5)-2)
}

func (m AppModel) visibleCommitRows() int {
	height := m.messageHeight()
	if m.paneSizes.commitRows > 0 {
		return height
	}
	return min(max(minCommitRows, len(m.messageRows())), height)
}

func (m AppModel) commitViewport() (start, height int) {
	height = m.visibleCommitRows()
	return min(m.comparison.offset, len(m.messageRows())-1), height
}

func commitTabSubject(first, last string, multiple bool, width int) string {
	quote := func(s string, w int) string {
		return "«" + ansi.Truncate(headerLabel(s), max(0, w-2), "…") + "»"
	}
	if !multiple {
		return quote(first, width)
	}
	room := max(0, width-3)
	left := min(ansi.StringWidth(first)+2, max(room/2, room-ansi.StringWidth(last)-2))
	return quote(first, left) + " - " + quote(last, room-left)
}

func (m AppModel) commitPanel() string {
	c := m.comparison
	if !c.active() {
		return ""
	}
	commit := c.commits[c.index]
	rows := m.messageRows()
	start, h := m.commitViewport()
	border := m.paneBorder(commitPane)
	line := m.paneRail(commitPane)
	label, id := commitLabelStyle, commitIDStyle
	title := id.Background(lipgloss.Color("#B9E2DF"))
	tab := m.edge(icons.TabLeft, label.GetBackground(), line) +
		label.Render(m.icons.Label(icons.Commit, "Commit")) + m.headerRightDivider(label, id) +
		id.Render(" "+c.idLabel()+" ") + m.headerRightDivider(id, title)
	width := max(1, m.width-2)
	subjectWidth := max(0, width-lipgloss.Width(tab)-3)
	subject := commitTabSubject(commit.Subject, c.commits[c.last].Subject, c.last != c.index, subjectWidth)
	tab += title.Render(" "+subject+" ") + m.headerRightDivider(title, line)
	tab = ansi.Truncate(tab, width, "")
	top := line.Render(border.TopLeft) + tab + line.Render(strings.Repeat(border.Top, max(0, width-lipgloss.Width(tab)))+border.TopRight)
	content := make([]string, h)
	a, b := c.selection.bounds()
	divider := sourceSelectionDivider()
	for i := range content {
		row := ""
		if start+i < len(rows) {
			row = rows[start+i]
			if m.isearch.active && m.isearch.target == searchCommitLog && m.isearch.re != nil {
				span := c.log.layout.textSpans[start+i]
				locs := m.isearch.findMatches(span.text)
				prefix := len(ansi.Strip(ansi.Cut(row, 0, span.left)))
				for _, loc := range locs {
					loc[0] += prefix
					loc[1] += prefix
				}
				current := -1
				if m.isearch.found && m.isearch.match.index == start+i {
					current = m.isearch.match.ordinal
				}
				row, _ = highlightISearch(row, locs, current)
			}
		}
		trimmed := ansi.Truncate(row, width, "")
		selected := (c.lineSelecting || c.selection.hasText()) && start+i >= a.span && start+i <= b.span
		current := m.focused == commitPane && start+i == min(c.cursor, len(rows)-1)
		if selected {
			trimmed = replaceSourceCell(trimmed, 0, divider)
		}
		if style := sourceLineBackground(current, selected && c.lineSelecting); style != nil {
			content[i] = fillSourceBackground(trimmed, width, style)
		} else {
			content[i] = trimmed + strings.Repeat(" ", max(0, width-lipgloss.Width(trimmed)))
		}
	}
	body := strings.Join(content, "\n")
	if !c.lineSelecting {
		body = paintTextSelection(body, c.selection, start, nil)
	}
	return renderPane(top, body, border, line, newScrollThumb(0, len(rows), h, start))
}

func (m *AppModel) scrollMessage(n int) {
	start, h := m.commitViewport()
	count := len(m.messageRows())
	// A header jump can leave blank space below the last entry. Wheel-up
	// should return from that position one step at a time.
	m.comparison.offset = max(0, min(max(start, count-h), start+n))
	m.comparison.cursor = max(m.comparison.offset, min(m.comparison.cursor, m.comparison.offset+h-1))
	m.extendCommitLines()
}

func (m *AppModel) focusCommitPanel() {
	if m.focused != commitPane {
		m.comparison.previousFocus = m.focused
		m.focused = commitPane
		m.recalculateLayout()
		m.rebuildContent()
	}
}

func (m *AppModel) leaveCommitPanel() {
	m.clearCommitSelection()
	m.focused = m.comparison.previousFocus
	m.recalculateLayout()
	m.rebuildContent()
}

func (m *AppModel) copyCommitID(id string) tea.Cmd {
	return tea.Batch(m.copyText(id), m.flashNotice("Copied commit ID: "+id))
}

func (m *AppModel) clickCommitPanel(mouse tea.Mouse) (bool, tea.Cmd) {
	header, _ := m.renderFileHeader()
	y := mouse.Y - lipgloss.Height(header)
	start, h := m.commitViewport()
	if y < 0 || y > h+1 {
		return false, nil
	}
	m.focusCommitPanel()
	m.clearCommitSelection()
	if y > 0 && y <= h {
		local := tea.Mouse{X: mouse.X - 1, Y: start + y - 1}
		log := m.comparison.log
		m.comparison.cursor = min(len(log.rows)-1, local.Y)
		if local.X == 0 && local.Y < len(log.rows) {
			m.comparison.lineSelecting = true
			m.comparison.mark = local.Y
			m.extendCommitLines()
			m.comparison.selection.dragging = true
			return true, nil
		}
		for _, button := range log.buttons {
			if button.rect.contains(local) {
				rect := button.rect
				rect.translate(mouse.X-local.X, mouse.Y-local.Y)
				m.flashActionRect(rect)
				return true, m.copyCommitID(button.body)
			}
		}
		if link, ok := log.files[local.Y]; ok && local.X >= link.left && local.X < link.right {
			m.comparison.pressedFile = link.path
		}
		m.comparison.selection = log.layout.textSelectionAt(0, local.X, local.Y, log.width)
	}
	return true, nil
}

func (m *AppModel) moveCommitCursor(delta int) {
	start, h := m.commitViewport()
	row := max(0, min(len(m.messageRows())-1, m.comparison.cursor+delta))
	m.comparison.offset, m.comparison.cursor = max(0, max(row-h+1, min(start, row))), row
	m.extendCommitLines()
}

func (m *AppModel) jumpCommitMessage(step int) {
	starts := m.comparison.log.starts
	row := m.comparison.cursor
	i := sort.SearchInts(starts, row)
	if step > 0 {
		if i < len(starts) && starts[i] == row {
			i++
		}
	} else {
		i--
	}
	if i >= 0 && i < len(starts) {
		m.moveCommitCursor(starts[i] - row)
		m.comparison.offset = starts[i]
	}
}

func (m *AppModel) clearCommitSelection() {
	m.comparison.selection = contentTextSelection{}
	m.comparison.lineSelecting = false
	m.comparison.pressedFile = ""
}

func (m *AppModel) extendCommitLines() {
	c := &m.comparison
	if !c.lineSelecting {
		return
	}
	spans := c.log.layout.textSpans
	a, b := min(c.mark, c.cursor), max(c.mark, c.cursor)
	c.selection = contentTextSelection{active: true, spans: spans, anchor: textPoint{a, 0}, cursor: textPoint{b, len(spans[b].text)}}
}

func (m *AppModel) copyCommitText() tea.Cmd {
	c := &m.comparison
	if !c.lineSelecting && !c.selection.hasText() {
		i := sort.Search(len(c.log.starts), func(i int) bool { return c.log.starts[i] > c.cursor }) - 1
		return m.copyCommitID(c.commits[c.index+max(0, i)].ID)
	}
	a, b := c.selection.bounds()
	var lines []string
	for i := a.span; i <= b.span; i++ {
		line := c.selection.spans[i].text
		if i == b.span {
			line = line[:b.offset]
		}
		if i == a.span {
			line = line[a.offset:]
		}
		lines = append(lines, line)
	}
	m.clearCommitSelection()
	return m.copyText(strings.Join(lines, "\n"))
}

func (m *AppModel) dragCommitSelection(mouse tea.Mouse, release bool) bool {
	c := &m.comparison
	if !c.selection.dragging || mouse.Button != tea.MouseLeft {
		return false
	}
	header, _ := m.renderFileHeader()
	y := mouse.Y - lipgloss.Height(header) - 1
	start, h := m.commitViewport()
	if !release && (y < 0 || y >= h) {
		m.scrollMessage(max(-1, min(1, y-min(max(0, y), h-1))))
		start, _ = m.commitViewport()
	}
	c.cursor = min(len(c.log.rows)-1, start+min(max(0, y), h-1))
	if c.lineSelecting {
		m.extendCommitLines()
	} else {
		c.selection.extend(mouse.X-1, c.cursor)
	}
	c.selection.dragging = !release
	if release && !c.lineSelecting && !c.selection.hasText() {
		m.clearCommitSelection()
	}
	return true
}

func (m *AppModel) commitPanelKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	shortcut := msg.String()
	if !m.comparison.active() && shortcut != "c" {
		return false, nil
	}
	switch shortcut {
	case "alt+up":
		m.scrollMessage(-1)
	case "alt+down":
		m.scrollMessage(1)
	case "c":
		if m.story.selection.hasText() || (m.focused == commentPane && m.sidebarView == storyView && m.story.document != nil) {
			return false, nil
		}
		if !m.comparison.active() {
			if len(m.comparison.commits) == 0 {
				return true, m.flashError(commitPickerUnavailable)
			}
			return true, m.flashError("Press C to choose a commit and open the Commit panel.")
		}
		if m.focused == commitPane {
			m.leaveCommitPanel()
		} else {
			m.focusCommitPanel()
		}
	default:
		if m.focused != commitPane {
			return false, nil
		}
		if key.Matches(msg, keys.SelectVertical) {
			if !m.comparison.lineSelecting {
				m.comparison.lineSelecting = true
				m.comparison.mark = m.comparison.cursor
			}
			msg.Mod &^= tea.ModShift
		}
		switch {
		case key.Matches(msg, keys.NextTab) || msg.String() == "alt+right" || msg.String() == "alt+n":
			return true, m.stepCommit(1)
		case key.Matches(msg, keys.PrevTab) || msg.String() == "alt+left" || msg.String() == "alt+p":
			return true, m.stepCommit(-1)
		case key.Matches(msg, keys.Up):
			m.moveCommitCursor(-1)
		case key.Matches(msg, keys.Down):
			m.moveCommitCursor(1)
		case key.Matches(msg, keys.PageUp):
			m.moveCommitCursor(-m.messageHeight())
		case key.Matches(msg, keys.PageDown):
			m.moveCommitCursor(m.messageHeight())
		case key.Matches(msg, keys.HalfPageUp):
			m.moveCommitCursor(-max(1, m.messageHeight()/2))
		case key.Matches(msg, keys.HalfPageDown):
			m.moveCommitCursor(max(1, m.messageHeight()/2))
		case msg.String() == "home" || msg.String() == "g":
			m.moveCommitCursor(-len(m.messageRows()))
		case msg.String() == "end" || msg.String() == "G":
			m.moveCommitCursor(len(m.messageRows()))
			// Keep End on the last file, with the closing border in view.
			log := m.comparison.log
			if len(log.details[len(log.details)-1].Files) > 0 {
				m.moveCommitCursor(-1)
			}
		case msg.String() == "n":
			m.jumpCommitMessage(1)
		case msg.String() == "N" || msg.String() == "shift+n" || msg.String() == "shift+N":
			m.jumpCommitMessage(-1)
		case msg.String() == "o" || msg.String() == "alt+o":
			if link, ok := m.comparison.log.files[m.comparison.cursor]; ok {
				return true, m.openCommitFile(link)
			}
		case key.Matches(msg, keys.VisualMode):
			if m.comparison.lineSelecting {
				m.clearCommitSelection()
			} else {
				m.comparison.lineSelecting = true
				m.comparison.mark = m.comparison.cursor
				m.extendCommitLines()
			}
		case msg.String() == "ctrl+s" || msg.String() == "/" || msg.String() == "ctrl+r" || msg.String() == "?":
			m.clearCommitSelection()
			m.startISearch(msg.String() == "ctrl+s" || msg.String() == "/")
		case key.Matches(msg, keys.Copy):
			return true, m.copyCommitText()
		case key.Matches(msg, keys.Cancel):
			if m.comparison.selection.active {
				m.clearCommitSelection()
			} else {
				m.leaveCommitPanel()
			}
		case key.Matches(msg, keys.Help):
			m.helpOffset, m.modal = 0, helpModal
		case key.Matches(msg, keys.Quit):
			return false, nil
		}
	}
	return true, nil
}
