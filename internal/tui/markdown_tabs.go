package tui

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

type markdownPanel struct {
	parent    *markdownPanel
	bar, last int
	initial   int
	tabs      []markdownPanelTab
}

type markdownPanelTab struct {
	label       string
	first, last int
}

func (p *markdownPanel) tabAt(line int) int {
	return slices.IndexFunc(p.tabs, func(tab markdownPanelTab) bool {
		return tab.first <= line && line <= tab.last
	})
}

func (p *markdownPanel) depth() int {
	depth := 0
	for p = p.parent; p != nil; p = p.parent {
		depth++
	}
	return depth
}

// Mask syntax-only bytes for the parser while keeping every source offset.
func maskMarkdownRow(data []byte, first, last int) {
	for i := first; i < last; i++ {
		if data[i] != '\n' && data[i] != '\r' {
			data[i] = ' '
		}
	}
}

func (m *markdownSource) projectPanelFences(data []byte, root ast.Node, context parser.Context, offsets []int, start int, lineAt func(int) int) []*markdownPanel {
	bounds, _ := context.Get(markdownFenceBounds).(map[ast.Node]fenceBounds)
	var panels []*markdownPanel
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		fence, ok := node.(*ast.CodeBlock)
		if !ok || fence.CodeBlockKind != ast.CodeBlockKindFenced {
			continue
		}
		language, _ := fence.Language(data)
		pos := bounds[node]
		if language != "tabs" || pos.end <= pos.start {
			continue
		}
		opening, closing := lineAt(pos.start), lineAt(pos.end)
		if closing <= opening+1 {
			continue
		}
		bodyStart, bodyEnd := offsets[opening+1], offsets[closing]
		body := data[bodyStart:bodyEnd]
		bodyContext := parser.NewContext()
		markdownBlockParser.Parse(body, parser.WithContext(bodyContext))
		codeFences, _ := bodyContext.Get(markdownFenceBounds).(map[ast.Node]fenceBounds)
		insideCode := make([]bool, closing-opening-1)
		for _, inner := range codeFences {
			last := closing - 1
			if inner.end > inner.start {
				last = lineAt(bodyStart + inner.end)
			}
			for row := lineAt(bodyStart + inner.start); row <= last; row++ {
				insideCode[row-opening-1] = true
			}
		}

		panel := &markdownPanel{bar: start + opening + 1, last: start + closing + 1}
		var separators []int
		for row := opening + 1; row < closing; row++ {
			raw := m.lines[start+row].source
			if insideCode[row-opening-1] {
				continue
			}
			if label, found := strings.CutPrefix(raw, "--- "); found && strings.TrimSpace(label) != "" {
				label, preferred := strings.CutSuffix(strings.TrimSpace(label), " (default)")
				if preferred {
					panel.initial = len(panel.tabs)
				}
				panel.tabs = append(panel.tabs, markdownPanelTab{label: label, first: start + row + 1, last: start + closing})
				separators = append(separators, row)
			} else if len(separators) == 0 && strings.TrimSpace(raw) != "" {
				break
			}
		}
		if len(separators) == 0 {
			continue
		}
		for i, row := range separators {
			if i > 0 {
				panel.tabs[i-1].last = start + row
			}
			maskMarkdownRow(data, offsets[row], offsets[row+1])
			m.lines[start+row].panelDelimiter = true
		}
		maskMarkdownRow(data, offsets[opening], bodyStart)
		maskMarkdownRow(data, bodyEnd, pos.end)
		m.lines[start+opening].panelDelimiter = true
		m.lines[start+closing].panelDelimiter = true
		panels = append(panels, panel)
	}
	return panels
}

type panelHeading struct {
	row, level int
	label, id  string
	classes    []string
	unnumbered bool
	from, to   int
}

func (h *panelHeading) readAttributes(raw string, offset int) {
	if !strings.HasSuffix(raw, "}") {
		return
	}
	for i := strings.IndexByte(raw, '{'); i >= 0; {
		if i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t' {
			suffix := []byte(raw[i:])
			reader := text.NewReader(suffix, text.NewDecoder())
			if attrs, ok := parser.ParseAttributes(reader); ok && reader.Peek() == text.EOF {
				h.from, h.to = offset+i, offset+len(raw)
				h.label = strings.TrimSpace(strings.TrimSuffix(h.label, raw[i:]))
				for _, attr := range attrs {
					switch attr.Name {
					case "class":
						h.classes = strings.Fields(attr.Value.Str(suffix))
					case "id":
						h.id = attr.Value.Str(suffix)
					case "-":
						h.unnumbered = true
					}
				}
				return
			}
		}
		next := strings.IndexByte(raw[i+1:], '{')
		if next < 0 {
			break
		}
		i += next + 1
	}
}

func (m *markdownSource) projectTabsetHeadings(data []byte, root ast.Node, fences []*markdownPanel, start, end int, lineAt func(int) int, omit func(int, int)) []*markdownPanel {
	var headings []panelHeading
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		heading, ok := node.(*ast.Heading)
		if !ok {
			continue
		}
		h := panelHeading{row: start + lineAt(heading.Pos()) + 1, level: heading.Level, label: outlineHeadingText(heading, data)}
		segs := heading.Source()
		if heading.HeadingKind == ast.HeadingKindATX && len(segs) == 1 {
			seg := segs[0]
			raw := strings.TrimRight(string(data[seg.Start:seg.Stop]), " \t\r\n")
			h.readAttributes(raw, seg.Start)
		}
		headings = append(headings, h)
	}

	var panels []*markdownPanel
	for i, heading := range headings {
		if !slices.Contains(heading.classes, "tabset") {
			continue
		}
		panel := &markdownPanel{last: end}
		for _, enclosing := range fences {
			if index := enclosing.tabAt(heading.row); index >= 0 {
				panel.last = enclosing.tabs[index].last
				break
			}
		}
		var children []panelHeading
		for _, next := range headings[i+1:] {
			if next.row > panel.last {
				break
			}
			if next.level <= heading.level {
				panel.last = next.row - 1
				if len(children) > 0 && next.label == "" && next.unnumbered {
					m.lines[next.row-1].panelDelimiter = true
				}
				break
			}
			if next.level == heading.level+1 {
				children = append(children, next)
			}
		}
		if len(children) == 0 {
			continue
		}
		panel.bar = children[0].row
		for j, child := range children {
			if slices.Contains(child.classes, "active") {
				panel.initial = j
			}
			last := panel.last
			if j+1 < len(children) {
				last = children[j+1].row - 1
			}
			panel.tabs = append(panel.tabs, markdownPanelTab{label: child.label, first: child.row, last: last})
			if child.from < child.to {
				maskMarkdownRow(data, child.from, child.to)
				omit(child.from, child.to)
			}
			indexMarkdownAnchor(&m.anchors, child.id, child.row)
		}
		maskMarkdownRow(data, heading.from, heading.to)
		omit(heading.from, heading.to)
		indexMarkdownAnchor(&m.anchors, heading.id, heading.row)
		panels = append(panels, panel)
	}
	return panels
}

func (m *markdownSource) assignPanels(panels []*markdownPanel) {
	slices.SortStableFunc(panels, func(a, b *markdownPanel) int {
		return a.bar - b.bar
	})
	m.panels = append(m.panels, panels...)
	for _, panel := range panels {
		panel.parent = m.lines[panel.bar-1].panel
		for line := panel.bar; line <= panel.last; line++ {
			m.lines[line-1].panel = panel
		}
		for _, tab := range panel.tabs {
			m.lines[tab.first-1].panelDelimiter = true
		}
	}
}

func (t *FileTab) panelFooters(before, search bool) map[int][]*markdownPanel {
	var footers map[int][]*markdownPanel
	source := t.formattedMarkdownSource(before)
	if source == nil {
		return nil
	}
	side := ""
	if before {
		side = "old"
	}
	for i := len(source.panels) - 1; i >= 0; i-- {
		panel := source.panels[i]
		header := t.panelHeaderLine(panel)
		if t.foldLineHidden(lineRef{line: header, side: side}, search) {
			continue
		}
		last := panel.last
		if !search {
			last = panel.tabs[t.activePanelTab(panel)].last
		}
		if !before {
			last = min(last, t.doc.SourceLineCount())
		}
		for last > header && (t.foldLineHidden(lineRef{line: last, side: side}, search) ||
			!before && t.markdownCommentLineHidden(last)) {
			last--
		}
		if footers == nil {
			footers = make(map[int][]*markdownPanel)
		}
		last = max(last, header)
		footers[last] = append(footers[last], panel)
	}
	return footers
}

func panelFrameStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(mdHrStyle.GetForeground())
}

func panelFooter(panel *markdownPanel, gutter, width int) string {
	left := max(0, gutter-1)
	depth := panel.depth()
	fill := width - left - 2*depth - 2
	if fill < 0 {
		return ""
	}
	rails := strings.Repeat("│", depth)
	return strings.Repeat(" ", left) + panelFrameStyle().Render(rails+"╰"+strings.Repeat("─", fill)+"╯"+rails)
}

func (m *AppModel) decorateMarkdownPanels(content string, width int) string {
	t := m.tab()
	after, before := t.formattedMarkdownSource(false), t.formattedMarkdownSource(true)
	if (after == nil || len(after.panels) == 0) && (before == nil || len(before.panels) == 0) {
		return content
	}
	layout := &m.contentLayout
	rows := strings.Split(content, "\n")
	seen := make(map[*markdownPanel]bool)
	paint := func(row string, target contentMouseTarget, left, right int) string {
		ref := lineRef{line: target.line, side: target.side}
		if target.passive {
			if info := t.displayDiff(); info != nil {
				ref = lineRef{line: info.CommonLines[ref.line], side: "old"}
			}
		}
		line := t.markdownParsedLine(ref.line, ref.side == "old")
		if line == nil || line.panel == nil || target.annotation {
			return row
		}
		depth := line.panel.depth()
		if right-left-2*depth < 3 {
			return row
		}
		cells := terminalRowCells(row, right)
		style := panelFrameStyle()
		glyph := func(x int, mark string) {
			cell := cells.At(x)
			if cell == nil || cell.Width > 1 || cell.Width == 0 && cell.Content != "" {
				return
			}
			cell.Content, cell.Width = mark, 1
			cell.Style.Fg = style.GetForeground()
		}
		paintBlank := func(x int, mark string) {
			if cell := cells.At(x); cell != nil && strings.TrimSpace(cell.Content) == "" {
				glyph(x, mark)
			}
		}
		for range depth {
			paintBlank(left, "│")
			paintBlank(right-1, "│")
			left++
			right--
		}
		if ref.line == t.panelHeaderLine(line.panel) && !seen[line.panel] {
			seen[line.panel] = true
			paintBlank(left, "╭")
			for x := right - 2; x > left; x-- {
				if cell := cells.At(x); cell == nil || cell.Link.URL != "" || strings.TrimSpace(cell.Content) != "" {
					break
				}
				glyph(x, "─")
			}
			paintBlank(right-1, "╮")
		} else {
			paintBlank(left, "│")
			paintBlank(right-1, "│")
		}
		return cells.Render()
	}
	for row, target := range layout.rows {
		if row >= len(rows) {
			break
		}
		left := max(0, layout.gutter-1)
		if row < len(layout.columns) && layout.columns[row].split > 0 {
			columns := layout.columns[row]
			rows[row] = paint(rows[row], columns.left, left, columns.split)
			rows[row] = paint(rows[row], columns.right, columns.split+3+left, width)
		} else {
			rows[row] = paint(rows[row], target, left, width)
		}
	}
	return strings.Join(rows, "\n")
}

func (t *FileTab) activePanelTab(panel *markdownPanel) int {
	if index, ok := t.markdown.panelStates[panel]; ok {
		return index
	}
	return panel.initial
}

func (t *FileTab) setPanelTab(panel *markdownPanel, index int) {
	if t.activePanelTab(panel) == index {
		return
	}
	if t.markdown.panelStates == nil {
		t.markdown.panelStates = make(map[*markdownPanel]int)
	}
	t.markdown.panelStates[panel] = index
}

func (t *FileTab) panelHeaderLine(panel *markdownPanel) int {
	return panel.tabs[t.activePanelTab(panel)].first
}

func (t *FileTab) panelInset(line int, before bool) int {
	if parsed := t.markdownParsedLine(line, before); parsed != nil && parsed.panel != nil {
		inset := parsed.panel.depth()
		if line != t.panelHeaderLine(parsed.panel) {
			inset++
		}
		return inset
	}
	return 0
}

func (t *FileTab) panelBar(ref lineRef) *markdownPanel {
	parsed := t.markdownParsedLine(ref.line, ref.side == "old")
	if parsed != nil && parsed.panel != nil && ref.line == t.panelHeaderLine(parsed.panel) {
		return parsed.panel
	}
	return nil
}

func (t *FileTab) stepPanelTab(ref lineRef, direction int) bool {
	panel := t.panelBar(ref)
	if panel == nil {
		return false
	}
	t.switchPanelTab(panel, (t.activePanelTab(panel)+direction+len(panel.tabs))%len(panel.tabs), ref.side)
	return true
}

func (t *FileTab) switchPanelTab(panel *markdownPanel, index int, side string) {
	previous := t.panelHeaderLine(panel)
	t.setPanelTab(panel, index)
	line := t.panelHeaderLine(panel)
	if t.selecting {
		if line == previous || t.extendingLineSelection(lineRef{line: line, side: side}) != "" || panel.tabAt(t.cursorLine) < 0 {
			return
		}
		t.panelSelectionEnd.line = t.selectionCursorLine()
		t.panelSelectionEnd.cursor = lineRef{line: line, side: side}
	}
	t.cursorLine, t.cursorSide = line, side
	t.cursorOnAnnotation, t.cursorOnForm = false, false
}

func markdownTabStep(key string) int {
	switch key {
	case "left":
		return -1
	case "right", "enter":
		return 1
	default:
		return 0
	}
}

func (m *AppModel) stepFocusedMarkdownPanel(key string) bool {
	step := markdownTabStep(key)
	if step == 0 || m.modal != noModal || m.isearch.active || key == "enter" && m.rangeSelecting() {
		return false
	}
	if m.storyFocused() {
		story := &m.story
		if key == "enter" && story.reference >= 0 || !story.tab.stepPanelTab(lineRef{line: story.sourceLine(story.cursor)}, step) {
			return false
		}
		story.selection.retainForPanelSwitch(story.tab.doc)
		m.layoutStory()
		return true
	}
	if m.focused != contentPane || len(m.tabs) == 0 {
		return false
	}
	t := m.tab()
	if t.cursorOnAnnotation || t.cursorOnForm || !t.stepPanelTab(lineRef{line: t.cursorLine, side: t.cursorSide}, step) {
		return false
	}
	if m.hasTextSelection() {
		m.textSelection.retainForPanelSwitch(t.doc)
	}
	m.rebuildContent()
	m.scrollToCursor()
	return true
}

const panelTabPrefix = "critty://panel-tab?"

func panelTabURI(line, tab int, before bool) string {
	if before {
		line = -line
	}
	return panelTabPrefix + strconv.Itoa(line) + "," + strconv.Itoa(tab)
}

func (t *FileTab) activatePanelTab(uri string) bool {
	value, ok := strings.CutPrefix(uri, panelTabPrefix)
	if !ok {
		return false
	}
	lineText, indexText, _ := strings.Cut(value, ",")
	line, lineErr := strconv.Atoi(lineText)
	index, indexErr := strconv.Atoi(indexText)
	if lineErr != nil || indexErr != nil {
		return false
	}
	ref := lineRef{line: line}
	if line < 0 {
		ref = lineRef{line: -line, side: "old"}
	}
	parsed := t.markdownParsedLine(ref.line, ref.side == "old")
	if parsed == nil || parsed.panel == nil || parsed.panel.bar != ref.line || index < 0 || index >= len(parsed.panel.tabs) {
		return false
	}
	t.switchPanelTab(parsed.panel, index, ref.side)
	return true
}

func (t *FileTab) renderPanelTabs(panel *markdownPanel, before bool) string {
	active := t.activePanelTab(panel)
	var bar strings.Builder
	for i, tab := range panel.tabs {
		style := markdownInactiveTabStyle
		if i == active {
			style = markdownActiveTabStyle
		}
		label := strings.TrimSpace(headerLabel(tab.label))
		if label == "" {
			label = strconv.Itoa(i + 1)
		}
		bar.WriteString(ansi.SetHyperlink(panelTabURI(panel.bar, i, before)))
		bar.WriteString(renderTabLabel(t.symbols, style, " "+label+" "))
		bar.WriteString(ansi.ResetHyperlink())
	}
	return bar.String()
}
