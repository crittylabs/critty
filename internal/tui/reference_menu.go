package tui

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

type referenceChoice struct {
	shortcut                string
	uri, label, destination string
	heading                 string
	copyCode                string
	codeRef                 lineRef
	// text is the link as shown, and start and end its bytes in the line.
	// Link navigation uses them; the menu compares choices without them.
	text       string
	start, end int
}

type referenceMenu struct {
	rows        []referenceChoice
	selected    int
	story       bool
	title       string
	wiki        *wikiLinkResolvedMsg
	application *applicationTarget
}

func quotedThreadsURI(ids []string) string {
	if len(ids) == 1 {
		return commentNavigationURI("comment", ids[0])
	}
	u := url.URL{Scheme: "critty", Host: "quote-threads", RawQuery: url.Values{"id": ids}.Encode()}
	return u.String()
}

func quotedThreadIDs(uri string) []string {
	if !strings.HasPrefix(uri, "critty://quote-threads?") {
		return nil
	}
	u, err := url.Parse(uri)
	if err != nil {
		return nil
	}
	return u.Query()["id"]
}

func (m *AppModel) followQuotedThreads(ids []string) bool {
	menu := referenceMenu{title: "Quoted comments"}
	for _, id := range ids {
		if row, ok := m.commentDestination(id, true); ok {
			menu.rows = append(menu.rows, row)
		}
	}
	_, ok := m.openDestinationList(menu)
	return ok
}

func (m *AppModel) commentDestination(id string, quoteLocation bool) (referenceChoice, bool) {
	index, ok := m.commentReferenceTab(id)
	if !ok {
		return referenceChoice{}, false
	}
	tab := &m.tabs[index]
	for _, comment := range tab.state.Comments {
		if comment.ID != id {
			continue
		}
		label := strings.Join(strings.Fields(comment.Body), " ")
		if comment.Author != "" {
			label = comment.Author + " · " + label
		}
		if comment.Resolved {
			label = "✓ " + label
		}
		row := referenceChoice{uri: commentNavigationURI("comment", id), destination: headerLabel(label)}
		if quoteLocation {
			if comment.StartLine > 0 {
				row.label = referenceLineRangeLabel(comment.StartLine, comment.EndAt())
			}
			if ranges := quoteSourceRanges(tab, comment); len(ranges) > 0 {
				first, last := ranges[0], ranges[len(ranges)-1]
				start := uniseg.GraphemeClusterCount(first.text[:first.start]) + 1
				end := uniseg.GraphemeClusterCount(last.text[:last.end])
				if first.ref.line == last.ref.line {
					row.label = referenceColumnRangeLabel(comment.Quote, start, end)
					row.heading = highlightedReferenceHeading(row.label, referenceExcerpt(tab, first))
				} else {
					row.label = fmt.Sprintf("%s (%s)", headerLabel(strings.Join(strings.Fields(comment.Quote), " ")), referenceRangeLabel(first.ref.line, start, last.ref.line, end))
				}
			}
		}
		return row, true
	}
	return referenceChoice{}, false
}

func referenceLineRangeLabel(line, endLine int) string {
	if endLine > line {
		return fmt.Sprintf("L%d-%d", line, endLine)
	}
	return fmt.Sprintf("L%d", line)
}

func referenceRangeLabel(line, column, endLine, endColumn int) string {
	switch {
	case column == 0 && endLine > line:
		return fmt.Sprintf("L%d-L%d", line, endLine)
	case column == 0:
		return fmt.Sprintf("L%d", line)
	case endLine != line:
		return fmt.Sprintf("L%d:%d-L%d:%d", line, column, endLine, endColumn)
	case endColumn != column:
		return fmt.Sprintf("L%d:%d-%d", line, column, endColumn)
	default:
		return fmt.Sprintf("L%d:%d", line, column)
	}
}

func (m *AppModel) referencePathLabel(path string) string {
	if doc, ok := m.attachments[path]; ok && doc.Name != "" {
		return doc.Name
	}
	return path
}

// linkDestinationLabel names where a link leads, or returns "" for a URI that
// stands for something other than a destination.
func (m *AppModel) linkDestinationLabel(uri string) string {
	if path, ok := symlinkDestinationPath(uri); ok {
		return path
	}
	if location, ok := m.linkedSource(uri); ok {
		target := m.referencePathLabel(location.path)
		if location.line > 0 {
			target += " " + referenceRangeLabel(location.line, location.column, max(location.line, location.endLine), location.endColumn)
		}
		return target
	}
	if target, ok := imageLink(uri); ok {
		return target.label()
	}
	if line := markdownFootnoteLine(uri); line > 0 {
		if footnoteReturnLink(uri) {
			return "Footnote reference"
		}
		return "Footnote " + referenceRangeLabel(line, 0, line, 0)
	}
	if link, ok := wikiLinkFromURI(uri); ok {
		if link.fragment != "" {
			return link.path + "#" + link.fragment
		}
		return link.path
	}
	return uri
}

func (m *AppModel) openLineDestinations(destinations []referenceChoice, story bool) (tea.Cmd, bool) {
	menu := referenceMenu{title: "Links on this line", story: story}
	add := func(row referenceChoice) {
		row.destination = headerLabel(row.destination)
		row.text, row.start, row.end = "", 0, 0
		if !slices.Contains(menu.rows, row) {
			menu.rows = append(menu.rows, row)
		}
	}
	for _, destination := range destinations {
		uri, label := destination.uri, destination.label
		if destination.copyCode != "" {
			add(destination)
		} else if id := commentNavigationID(uri, "comment"); id != "" {
			if row, ok := m.commentDestination(id, true); ok {
				if label != "" {
					row.label = label
					row.heading = destination.heading
				}
				add(row)
			}
		} else if ids := quotedThreadIDs(uri); len(ids) > 0 {
			for _, id := range ids {
				if row, ok := m.commentDestination(id, true); ok {
					add(row)
				}
			}
		} else if path, ref, ok := backlinkSource(uri); ok {
			for _, row := range m.backlinkChoices(path, ref) {
				add(row)
			}
		} else if target := m.linkDestinationLabel(uri); target != "" {
			destination.destination = target
			add(destination)
		}
	}
	return m.openDestinationList(menu)
}

func highlightedReferenceHeading(label, styled string) string {
	text := ansi.Strip(styled)
	if text == "" {
		return label
	}
	if strings.HasPrefix(label, text+" (") {
		return styled + label[len(text):]
	}
	return label
}

func shadeReferenceHeading(heading string) string {
	plain := ansi.Strip(heading)
	end := strings.LastIndex(plain, " (")
	if end <= 0 {
		return heading
	}
	width := ansi.StringWidth(plain[:end])
	background := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#EDEDED"), lipgloss.Color("#303030"))
	quote := paintInlineColors(lipgloss.NewStyle().Background(background), ansi.Cut(heading, 0, width), inlineColorOptions{override: true, adjustContrast: true})
	var italic strings.Builder
	for _, line := range uv.NewStyledString(quote).Lines(ansi.GraphemeWidth) {
		for i := range line {
			line[i].Style.Attrs |= uv.AttrItalic
		}
		italic.WriteString(line.Render())
	}
	return mdBlockquoteBar.Render("▎") + " " + italic.String() + ansi.Cut(heading, width, ansi.StringWidth(heading))
}

func referenceExcerpt(tab *FileTab, source sourceTextRange) string {
	if source.ref.line <= 0 {
		return ""
	}
	tab.ensureHighlightCache()
	before := source.ref.side == "old"
	styled := displaySourceText(source.text)
	if tab.isMarkdown {
		styled = tab.markdownDisplayLine(source.ref.line, before, source.text, nil, nil)
	} else if !before {
		styled = documentDisplayLine(tab, source.ref.line-1, source.text)
	} else {
		for after, deleted := range tab.deletedAfter {
			for i, line := range deleted {
				cache := tab.deletedLineCache[after]
				if line.OldLineNum == source.ref.line && i < len(cache) {
					styled = displaySourceText(cache[i])
				}
			}
		}
	}
	plain := ansi.Strip(styled)
	var excerpt strings.Builder
	for _, span := range sourceDisplayRanges(tab, source) {
		if span[0] < 0 || span[0] >= span[1] || span[1] > len(plain) {
			continue
		}
		excerpt.WriteString(ansi.Cut(styled, ansi.StringWidth(plain[:span[0]]), ansi.StringWidth(plain[:span[1]])))
	}
	var result strings.Builder
	for _, line := range uv.NewStyledString(excerpt.String()).Lines(ansi.GraphemeWidth) {
		for i := range line {
			line[i].Link = uv.Link{}
		}
		result.WriteString(line.Render())
	}
	return result.String()
}

func referenceColumnLabel(line, label string, start, end int) string {
	if start < 0 || start >= end || end > len(line) {
		return ""
	}
	return referenceColumnRangeLabel(label, uniseg.GraphemeClusterCount(line[:start])+1, uniseg.GraphemeClusterCount(line[:end]))
}

func referenceColumnRangeLabel(label string, column, endColumn int) string {
	columns := fmt.Sprintf("C%d", column)
	if endColumn != column {
		columns += fmt.Sprintf("-%d", endColumn)
	}
	if label == "" {
		return "(" + columns + ")"
	}
	return fmt.Sprintf("%s (%s)", headerLabel(label), columns)
}

func (m *AppModel) openDestinationList(menu referenceMenu) (tea.Cmd, bool) {
	switch len(menu.rows) {
	case 0:
		return nil, false
	case 1:
		return m.openListedDestination(menu.rows[0], menu.story)
	}
	groups := make(map[string]int)
	var order [][]referenceChoice
	for _, row := range menu.rows {
		index, ok := groups[row.label]
		if !ok {
			index = len(order)
			groups[row.label] = index
			order = append(order, nil)
		}
		order[index] = append(order[index], row)
	}
	menu.rows = slices.Concat(order...)
	m.linkChoices = menu
	m.modal = referenceMenuModal
	return nil, true
}

func (m *AppModel) openListedDestination(choice referenceChoice, story bool) (tea.Cmd, bool) {
	if m.actionFlash == nil {
		m.flashReferenceChoice(choice, story)
	}
	if choice.copyCode != "" {
		m.flashCodeCopy(choice.codeRef, story)
		return m.copyMarkdownCode(choice.copyCode), true
	}
	if story {
		return m.focusStoryReference(choice.uri), true
	}
	return m.activateReference(choice.uri)
}

func (menu *referenceMenu) move(step int) {
	menu.selected = max(0, min(menu.selected+step, len(menu.rows)-1))
}

func (m *AppModel) chooseReference(index int) tea.Cmd {
	menu := m.linkChoices
	if m.actionFlash == nil && index >= 0 && index < len(menu.rows) {
		m.flashModalAction(func(action modalMouseAction) bool {
			return action.pick && action.pickIndex == index
		})
	}
	m.linkChoices = referenceMenu{}
	m.modal = noModal
	if index >= 0 && index < len(menu.rows) {
		if menu.application != nil {
			if !m.allowsProjectPath(menu.application.path) {
				return m.reportLocationError(restrictedMessage)
			}
			return menu.application.launch(menu.rows[index].shortcut)
		}
		if menu.wiki != nil {
			return m.chooseWikiFile(*menu.wiki, index)
		}
		cmd, _ := m.openListedDestination(menu.rows[index], menu.story)
		return cmd
	}
	return nil
}

func (m *AppModel) handleReferenceMenuKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if menu := &m.linkChoices; menu.application != nil {
		key := msg.String()
		if msg.Text != "" && msg.Mod & ^tea.ModShift == 0 {
			key = msg.Text
		}
		if target := menu.application; target.pending > 0 {
			// Keep a fast second keystroke until the chosen application passes.
			if _, bound := target.bindings[key]; bound {
				if target.shortcut == "" {
					target.shortcut = key
				}
				return m, nil
			}
			if key != "esc" && key != "ctrl+c" && key != "q" {
				return m, nil
			}
		}
		for i, row := range menu.rows {
			if row.shortcut == key {
				return m, m.chooseReference(i)
			}
		}
	}
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.chooseReference(-1)
	case "enter":
		return m, m.chooseReference(m.linkChoices.selected)
	case "alt+w":
		menu := m.linkChoices
		if menu.application != nil || menu.selected < 0 || menu.selected >= len(menu.rows) {
			return m, nil
		}
		text := referenceChoiceText(menu.rows[menu.selected])
		return m, tea.Batch(m.copyText(text), m.flashNotice("Copied reference: "+text))
	case "down", "j", "ctrl+n":
		m.linkChoices.move(1)
	case "up", "k", "ctrl+p":
		m.linkChoices.move(-1)
	}
	return m, nil
}

// referenceChoiceText is what copying a choice yields: the reference as it
// would be written, or the code of a copy action.
func referenceChoiceText(row referenceChoice) string {
	if path, ok := symlinkDestinationPath(row.uri); ok {
		return path
	}
	if row.copyCode != "" {
		return row.copyCode
	}
	if id := commentNavigationID(row.uri, "comment"); id != "" {
		return id
	}
	if link, ok := wikiLinkFromURI(row.uri); ok {
		if link.fragment != "" {
			return "[[" + link.path + "#" + link.fragment + "]]"
		}
		return "[[" + link.path + "]]"
	}
	if target, ok := imageLink(row.uri); ok && target.url != "" {
		return target.url
	}
	if row.uri == "" || strings.HasPrefix(row.uri, "critty://") {
		return row.destination
	}
	return row.uri
}

func (m *AppModel) handleReferenceMenuMouse(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	for _, region := range m.modalMouseRegions() {
		if !region.rect.contains(mouse) {
			continue
		}
		switch {
		case region.action.key != nil:
			return m.handleReferenceMenuKey(*region.action.key)
		case region.action.close:
			m.chooseReference(-1)
		case region.action.pick:
			return m, m.chooseReference(region.action.pickIndex)
		}
		return m, nil
	}
	return m, nil
}

func (m AppModel) referenceMenuContent(width, height int) (string, []modalMouseRegion, scrollThumb) {
	title, closeRegion := m.modalTitle(m.linkChoices.title, width)
	rows := []string{title, "", ""}
	regions := []modalMouseRegion{closeRegion}
	menu := m.linkChoices
	guideText := referenceMenuGuide
	if menu.application != nil {
		rows[1] = ansi.Truncate(headerLabel(menu.application.relative), width, "…")
		guideText = "Press a key or click · `↑`/`↓` choose · `RET` open · `ESC` close"
		if menu.application.pending > 0 {
			rows[2] = ansi.Truncate("Checking applications…", width, "…")
			guideText = "`ESC` cancel"
		}
	}
	type entry struct {
		text string
		pick int
	}
	var entries []entry
	var selected int
	lastLabel := ""
	const arrow = " ↳ "
	for i, row := range menu.rows {
		if row.shortcut != "" {
			label := ansi.Truncate(row.shortcut+" "+row.destination, width, "…")
			style := lipgloss.NewStyle().Foreground(textPrimary).Reverse(i == menu.selected)
			entries = append(entries, entry{text: style.Render(label), pick: i})
			selected = menu.selected
			continue
		}
		if row.label != "" && row.label != lastLabel {
			heading := row.heading
			if heading == "" {
				heading = row.label
			}
			entries = append(entries, entry{text: ansi.Truncate(shadeReferenceHeading(plainLinkText(heading)), width, "…"), pick: -1})
		}
		lastLabel = row.label
		if i == menu.selected {
			selected = len(entries)
		}
		suffix := externalLinkSuffix(row.uri, m.icons)
		if target, ok := imageLink(row.uri); ok {
			suffix = externalLinkSuffix(target.url, m.icons)
		}
		suffix = strings.TrimRight(suffix, " ")
		indent := ""
		if row.label != "" {
			indent = arrow
		}
		room := max(1, width-ansi.StringWidth(indent))
		target := row.destination
		if excess := ansi.StringWidth(target+suffix) - room; excess > 0 {
			target = ansi.TruncateLeft(target, excess+1, "…")
		}
		style := ansi.NewStyle().ForegroundColor(mdLinkStyle.GetForeground()).Underline(true)
		target = ansi.Truncate(target, max(1, room-ansi.StringWidth(suffix)), "…")
		entries = append(entries, entry{text: indent + style.Reverse(i == menu.selected).Styled(target) + style.Styled(suffix), pick: i})
	}
	start, end := fileSelectWindow(len(entries), selected, height)
	thumb := newScrollThumb(len(rows), len(entries), height, start)
	if thumb.limit > 0 {
		for _, entry := range entries {
			thumb.picks = append(thumb.picks, entry.pick)
		}
	}
	for _, entry := range entries[start:end] {
		if entry.pick >= 0 {
			top := len(rows)
			left := 0
			if menu.rows[entry.pick].label != "" {
				left = ansi.StringWidth(arrow)
			}
			regions = append(regions, modalMouseRegion{
				rect:   mouseRect{left: left, top: top, bottom: top + 1, right: width},
				action: modalMouseAction{pick: true, pickIndex: entry.pick},
			})
		}
		rows = append(rows, entry.text)
	}
	guide, keys := renderFooterKeyLine(guideText, footerStyle, width, len(rows)+1)
	for _, key := range keys {
		regions = append(regions, modalMouseRegion{rect: key.rect, action: modalMouseAction{key: &key.key}})
	}
	rows = append(rows, "", guide)
	return strings.Join(rows, "\n"), regions, thumb
}

const referenceMenuGuide = "`↑`/`↓` choose · `RET` open · `M-w` copy · `ESC` close"

// plainLinkText shows link text in a heading as ordinary text.  The
// destinations below it carry the link color.
func plainLinkText(heading string) string {
	var plain strings.Builder
	for _, line := range uv.NewStyledString(heading).Lines(ansi.GraphemeWidth) {
		for i := range line {
			if line[i].Style.Underline != uv.UnderlineNone {
				line[i].Style.Underline, line[i].Style.Fg = uv.UnderlineNone, nil
			}
		}
		plain.WriteString(line.Render())
	}
	return plain.String()
}
