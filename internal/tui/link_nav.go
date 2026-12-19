package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
)

const (
	noMoreLinks     = "No more links found"
	noPreviousLinks = "No previous links found"
)

// linkFocus names one link by its line and its place among that line's
// links.  An index of -1 means the mode is on with no link to focus.
// backward records the direction that reached the link.
type linkFocus struct {
	path     string
	ref      lineRef
	index    int
	backward bool
}

// startLinkNavKey enters link navigation when `L` is pressed in the file.
func (m *AppModel) startLinkNavKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	if msg.String() != "L" || m.modal != noModal || m.isearch.active || m.activePaneSearch() != nil ||
		m.focused != contentPane || m.folder.pane != nil || len(m.tabs) == 0 {
		return false, nil
	}
	t := m.tab()
	if t.doc == nil || t.selecting {
		return false, nil
	}
	m.locationError, m.clipboardStatus = "", ""
	return true, m.startLinkNav()
}

// startLinkNav focuses the first link at or after the position in the
// cursor line, else the next link below the line.  The position is where a
// search, the caret, or an earlier visit to this mode stopped, so `L`
// continues from there.
func (m *AppModel) startLinkNav() tea.Cmd {
	t := m.tab()
	focus := linkFocus{path: t.path, ref: lineRef{line: t.cursorLine, side: t.cursorSide}, index: -1}
	var cmd tea.Cmd
	if !t.cursorOnAnnotation {
		column := m.cursorColumn()
		focus.index = slices.IndexFunc(m.lineLinks(focus.ref), func(link referenceChoice) bool { return link.end >= column })
	}
	if focus.index < 0 {
		if next, ok := m.adjacentLink(focus, 1); ok {
			focus = next
		} else {
			cmd = m.flashNotice(noMoreLinks)
		}
	}
	m.linkNav = &focus
	m.focusLink()
	return cmd
}

// lineLinks lists a line's links from left to right.
func (m *AppModel) lineLinks(ref lineRef) []referenceChoice {
	t := m.tab()
	if t.doc == nil || t.isCode || t.isBinary || ref.line <= 0 {
		return nil
	}
	var links []referenceChoice
	for _, link := range m.markdownDestinations(ref.line, ref.side == "old") {
		if !slices.ContainsFunc(links, func(seen referenceChoice) bool {
			return seen.uri == link.uri && seen.start == link.start && seen.end == link.end
		}) {
			links = append(links, link)
		}
	}
	slices.SortStableFunc(links, func(a, b referenceChoice) int { return a.start - b.start })
	return links
}

// adjacentLink finds the link after or before from.  It stops at the ends
// of the file.
func (m *AppModel) adjacentLink(from linkFocus, step int) (linkFocus, bool) {
	if from.index >= 0 {
		if index := from.index + step; index >= 0 && index < len(m.lineLinks(from.ref)) {
			from.index, from.backward = index, step < 0
			return from, true
		}
	}
	lines := m.visualLines(m.tab())
	at := slices.Index(lines, from.ref)
	if at < 0 {
		// A cursor off the listed lines starts from the nearest one.
		at = slices.IndexFunc(lines, func(ref lineRef) bool { return ref.line >= from.ref.line })
		if at < 0 {
			at = len(lines)
		}
		if step > 0 {
			at--
		}
	}
	for i := at + step; i >= 0 && i < len(lines); i += step {
		if links := m.lineLinks(lines[i]); len(links) > 0 {
			next := linkFocus{path: from.path, ref: lines[i], backward: step < 0}
			if step < 0 {
				next.index = len(links) - 1
			}
			return next, true
		}
	}
	return from, false
}

func (m *AppModel) focusedLink() (referenceChoice, bool) {
	focus := m.linkNav
	if focus == nil || focus.index < 0 {
		return referenceChoice{}, false
	}
	links := m.lineLinks(focus.ref)
	if focus.index >= len(links) {
		return referenceChoice{}, false
	}
	return links[focus.index], true
}

// focusLink moves the cursor to the focused link and highlights it.
func (m *AppModel) focusLink() {
	t := m.tab()
	focus := m.linkNav
	m.sourceJump = sourceJumpHighlight{}
	link, ok := m.focusedLink()
	if !ok {
		m.rebuildContent()
		return
	}
	t.cursorLine, t.cursorSide = focus.ref.line, focus.ref.side
	t.cursorOnAnnotation, t.cursorOnForm, t.selecting = false, false, false
	m.clearTextSelection()
	raw := t.lineSourceText(focus.ref)
	if link.start >= 0 && link.start <= link.end && link.end <= len(raw) {
		m.sourceJump = sourceJumpHighlight{path: t.path, text: raw, side: focus.ref.side,
			line: focus.ref.line, start: link.start, end: link.end}
		if link.start == link.end {
			m.sourceJump.uri = link.uri
		}
	}
	m.rebuildContent()
	m.updateCommentSidebar()
	// Leave the position past the link's text in the direction of travel,
	// as a search does with its match.
	column := link.end
	if focus.backward {
		column = link.start
	}
	m.setCursorColumn(column)
	m.sourceJumpRow()
	m.scrollToCursor()
}

// stopLinkNav leaves the mode.  The position in the line stays behind.
func (m *AppModel) stopLinkNav() {
	if m.linkNav == nil {
		return
	}
	m.linkNav = nil
	m.sourceJump = sourceJumpHighlight{}
	m.rebuildContent()
}

func (m *AppModel) handleLinkNavInput(msg tea.Msg) (bool, tea.Cmd) {
	if len(m.tabs) == 0 || m.tab().path != m.linkNav.path || m.modal != noModal {
		m.stopLinkNav()
		return false, nil
	}
	switch input := msg.(type) {
	case tea.KeyPressMsg:
		switch input.String() {
		case "ctrl+s", "ctrl+r", "/", "?":
			// A search starts from the focused link's position.
			m.stopLinkNav()
			return false, nil
		}
		return true, m.linkNavKey(input.String())
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		// The mouse leaves the mode and then acts as usual.  Clicks on the
		// mode's buttons and on the footer guide arrive as key presses.
		m.stopLinkNav()
		return false, nil
	case tea.PasteMsg:
		return true, nil
	}
	return false, nil
}

func (m *AppModel) linkNavKey(key string) tea.Cmd {
	step := 0
	switch key {
	case "q", "esc", "ctrl+c", "ctrl+g":
		m.stopLinkNav()
		return nil
	case "down", "j", "ctrl+n", "right", "l", "ctrl+f", "n", "L", "tab":
		step = 1
	case "up", "k", "ctrl+p", "left", "h", "ctrl+b", "N", "shift+tab":
		step = -1
	case "enter", "o", "alt+o":
		link, ok := m.focusedLink()
		if !ok {
			return m.flashNotice("No link to open")
		}
		m.stopLinkNav()
		cmd, _ := m.openLineDestinations([]referenceChoice{link}, false)
		return cmd
	case "alt+w":
		link, ok := m.focusedLink()
		if !ok || !copyableLink(link) {
			return m.flashNotice("No link to copy")
		}
		text := referenceChoiceText(link)
		m.flashLinkCopy(true)
		return tea.Batch(m.copyText(text), m.flashNotice("Copied reference: "+text))
	case "alt+W", "alt+shift+w", "alt+shift+W":
		link, ok := m.focusedLink()
		if !ok || !copyableLink(link) || link.text == "" {
			return m.flashNotice("No link text to copy")
		}
		m.flashLinkCopy(false)
		return tea.Batch(m.copyText(link.text), m.flashNotice("Copied text: "+link.text))
	default:
		return nil
	}
	next, ok := m.adjacentLink(*m.linkNav, step)
	if !ok {
		if step > 0 {
			return m.flashNotice(noMoreLinks)
		}
		return m.flashNotice(noPreviousLinks)
	}
	*m.linkNav = next
	m.focusLink()
	return nil
}

// copyableLink reports whether a link has a destination worth copying.
// Footnote references and their return marks lead only within the file.
func copyableLink(link referenceChoice) bool {
	return !strings.HasPrefix(link.uri, footnoteLinkPrefix)
}

// linkNavGuide lists the mode's keys.  The destination is shown beside the
// link itself, so that stepping through links keeps the eyes in the text.
func (m AppModel) linkNavGuide() string {
	link, ok := m.focusedLink()
	if !ok {
		return "Links · no link here · `↑``↓` find a link · `q` done"
	}
	if !copyableLink(link) {
		return "Links · `o` follow · `↑``↓` link · `q` done"
	}
	guide := "Links · `o` follow · `M-w` copy URL · `M-W` copy text · `↑``↓` link · `q` done"
	if footerGuideWidth(guide) > m.width {
		guide = "`o` follow · `M-w`/`M-W` copy · `↑``↓` · `q`"
	}
	return guide
}

// linkTipStyles paint the destination shown under the focused link to go
// with the link's highlight: an arrow in the highlight's orange and a dark
// cyan destination on a dark shade of the orange.  On a light background the
// highlight is too pale to read as a mark, so a dark orange stands in.
func linkTipStyles() (arrow, text lipgloss.Style) {
	ld := lipgloss.LightDark(terminalIsDark)
	surface := lipgloss.NewStyle().Background(ld(lipgloss.Color("#FBE9CC"), lipgloss.Color("#3D2609")))
	return surface.Foreground(ld(lipgloss.Color("#9A5200"), sourceJumpColumnStyle().GetBackground())),
		surface.Foreground(ld(lipgloss.Color("#00657A"), lipgloss.Color("#3FB3C2")))
}

// renderLinkNavTip shows the focused link's destination in one row under
// the link, like a completion menu without a frame.  It starts under the
// link, moves left when the destination would not fit before the pane's
// right edge, and goes above the link on the pane's last row.  A click on
// it follows the link.
func (m AppModel) renderLinkNavTip(screen string, layout *renderedScreenLayout) string {
	link, ok := m.focusedLink()
	if !ok || m.modal != noModal {
		return screen
	}
	target := headerLabel(m.linkDestinationLabel(link.uri))
	if target == "" {
		target = headerLabel(link.uri)
	}
	p, ok := m.columnPoint(m.linkNav.ref, link.start)
	if !ok || target == "" {
		return screen
	}
	span := m.contentLayout.textSpans[p.span]
	left, top, right, bottom := m.contentBounds()
	row := top + span.row - m.contentViewport.YOffset()
	if row < top || row >= bottom {
		return screen
	}
	at := row + 1
	if at >= bottom {
		at = row - 1
	}
	rows := strings.Split(screen, "\n")
	if at < top || at >= len(rows) {
		return screen
	}
	const arrow = "↳ "
	text := ansi.Truncate(target, max(1, right-left-ansi.StringWidth(arrow)-1), "…")
	width := ansi.StringWidth(arrow) + ansi.StringWidth(text) + 1
	// The arrow sits under the link's first character.
	x := left + span.left + ansi.StringWidth(span.text[:min(p.offset, len(span.text))]) - span.clipLeft
	start := max(left, min(x, right-width))
	arrowStyle, textStyle := linkTipStyles()
	before := ansi.Cut(rows[at], 0, start)
	before += strings.Repeat(" ", max(0, start-ansi.StringWidth(before)))
	after := ansi.Cut(rows[at], start+width, m.width)
	after = strings.Repeat(" ", max(0, m.width-start-width-ansi.StringWidth(after))) + after
	rows[at] = before + arrowStyle.Render(arrow) + textStyle.Render(text+" ") + after
	layout.linkTip = mouseRect{left: start + ansi.StringWidth(arrow), right: start + width - 1, top: at, bottom: at + 1}
	layout.footerKeys = append(layout.footerKeys, footerKeyRegion{
		mouseRect{left: start, right: start + width, top: at, bottom: at + 1},
		tea.KeyPressMsg{Code: tea.KeyEnter},
	})
	return strings.Join(rows, "\n")
}

// renderLinkNavFrame puts the mode's buttons on the file pane's lower
// border.  A click on one arrives as its key.
func (m AppModel) renderLinkNavFrame(screen string, footerTop int, layout *renderedScreenLayout) string {
	if m.linkNav == nil || m.modal != noModal {
		return screen
	}
	left, width, row := 1, m.contentPaneWidth()-2, footerTop-1
	rows := strings.Split(screen, "\n")
	if width <= 0 || row < 0 || row >= len(rows) {
		return screen
	}
	link, focused := m.focusedLink()
	copyable := focused && copyableLink(link)
	// Each symbol fills its pill alone, without the space that follows a
	// symbol set before a label.
	glyph := func(kind icons.Kind, fallback string) string {
		return strings.TrimRight(m.icons.Glyph(kind, fallback), " ")
	}
	buttons := []struct {
		label   string
		key     tea.KeyPressMsg
		enabled bool
	}{
		{"↑", tea.KeyPressMsg{Code: tea.KeyUp}, true},
		{"↓", tea.KeyPressMsg{Code: tea.KeyDown}, true},
		{glyph(icons.LinkExternal, "↗"), tea.KeyPressMsg{Code: tea.KeyEnter}, focused},
		{glyph(icons.LinkCopy, "URL"), tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt}, copyable},
		{glyph(icons.Copy, "Copy"), tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt | tea.ModShift}, copyable && link.text != ""},
		{glyph(icons.Close, "×"), tea.KeyPressMsg{Code: 'q', Text: "q"}, true},
	}
	rail := m.paneRail(contentPane)
	background := inlineCommentHeaderBackground()
	style := commentNavButtonStyle.Background(background)
	// A button with nothing to act on is dimmed.  Its click still arrives
	// as the key, which says why nothing happened.
	dimmed := lipgloss.NewStyle().Foreground(textSecondary).Background(background).Faint(true)
	render := func(i int) string {
		if buttons[i].enabled {
			return style.Render(buttons[i].label)
		}
		return dimmed.Render(buttons[i].label)
	}
	labels := make([]string, len(buttons))
	total := 0
	for i := range buttons {
		labels[i] = renderPill(m.icons, background, rail, render(i))
		total += ansi.StringWidth(labels[i])
	}
	if total+len(labels)-1 > width {
		total = 0
		for i, button := range buttons {
			labels[i] = render(i)
			total += ansi.StringWidth(button.label)
		}
	}
	line, rects := placeBorderButtons(labels, total, width, row, m.paneBorder(contentPane).Bottom, rail)
	rows[row] = ansi.Cut(rows[row], 0, left) + line + ansi.Cut(rows[row], left+width, m.width)
	for i, rect := range rects {
		rect.translate(left, 0)
		layout.footerKeys = append(layout.footerKeys, footerKeyRegion{rect, buttons[i].key})
	}
	return strings.Join(rows, "\n")
}
