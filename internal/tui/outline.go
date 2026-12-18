package tui

import (
	"bytes"
	"image/color"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/v2/ast"

	"github.com/crittylabs/critty/v4/internal/icons"
)

type outlineHeading struct {
	line, level int
	label       string
}

type outlineSymbol struct {
	outlineHeading
	kind   icons.Kind
	name   string
	tokens []chroma.Token
}

func (s outlineSymbol) displayLabel(symbols icons.Set, style lipgloss.Style, palette *outlinePalette) string {
	label := s.label
	if symbols && s.name != "" {
		label = s.name
	}
	if palette != nil && len(s.tokens) > 0 {
		label = s.renderTokens(label, style, palette)
	} else {
		label = style.Render(label)
	}
	if symbols {
		icon := style.Foreground(mdCodeStyle.GetForeground()).Render(symbols.Glyph(s.kind, ""))
		return symbols.Join(icon, label)
	}
	return label
}

// Tokenize the full label once so hiding the keyword with Nerd Fonts does
// not change the lexer context for the name.
func (s *outlineSymbol) tokenize(lexer chroma.Lexer, goSource bool) {
	text := s.label
	if s.kind == icons.Function || s.kind == icons.Method {
		// Some lexers require an opening parenthesis to identify a function.
		text += "("
	}
	iter, err := lexer.Tokenise(text, chroma.WithEnsureLF(false))
	if err != nil {
		return
	}
	remaining := len(s.label)
	ok := scanTokens(iter, func(token chroma.Token) bool {
		token.Value = token.Value[:min(remaining, len(token.Value))]
		remaining -= len(token.Value)
		if goSource && token.Value == "*" {
			token.Type = chroma.Punctuation
		}
		s.tokens = append(s.tokens, token)
		return remaining > 0
	})
	if !ok && remaining > 0 {
		s.tokens = nil
	}
}

func (s outlineSymbol) renderTokens(label string, style lipgloss.Style, palette *outlinePalette) string {
	start := strings.LastIndex(s.label, label)
	if start < 0 {
		return style.Render(label)
	}
	end := start + len(label)
	var b strings.Builder
	pos := 0
	for _, token := range s.tokens {
		next := pos + len(token.Value)
		if from, to := max(start, pos), min(end, next); from < to {
			part := style
			if fg := palette.foreground(token.Type); fg != nil {
				part = part.Foreground(fg)
			}
			b.WriteString(part.Render(s.label[from:to]))
		}
		pos = next
		if pos >= end {
			break
		}
	}
	if pos < end {
		b.WriteString(style.Render(s.label[max(start, pos):end]))
	}
	return b.String()
}

type outlinePalette struct {
	style  *chroma.Style
	colors map[chroma.TokenType]color.Color
}

func (p *outlinePalette) foreground(kind chroma.TokenType) color.Color {
	if fg, ok := p.colors[kind]; ok {
		return fg
	}
	var pen uv.Style
	var foreground color.Color
	var output bytes.Buffer
	// Quantize through the same formatter as the source pane, then keep
	// the foreground so the outline still controls bold and background.
	if err := formatters.Get("terminal256").Format(&output, p.style, chroma.Literator(chroma.Token{Type: kind, Value: "x"})); err == nil {
		parser := ansi.GetParser()
		defer ansi.PutParser(parser)
		parser.SetHandler(ansi.Handler{
			Print: func(rune) { foreground = pen.Fg },
			HandleCsi: func(cmd ansi.Cmd, params ansi.Params) {
				if cmd == 'm' {
					uv.ReadStyle(params, &pen)
				}
			},
		})
		for _, c := range output.Bytes() {
			parser.Advance(c)
		}
	}
	p.colors[kind] = foreground
	return foreground
}

type documentOutline struct {
	rows                []outlineSymbol
	tree                *outlineTree
	active              int
	focused             bool
	dragging            bool
	proportion          int // requested percentage, zero means automatic
	scrollLine, hscroll int
	viewport            viewport.Model
	palette             outlinePalette
}

func newDocumentOutline() documentOutline {
	return documentOutline{active: -1, viewport: viewport.New()}
}

func outlineHeadingLabel(n ast.Node, source []byte) string {
	label := strings.Join(strings.Fields(outlineHeadingText(n, source)), " ")
	if label == "" {
		return "(untitled)"
	}
	return label
}

func outlineHeadingText(n ast.Node, source []byte) string {
	var b strings.Builder
	var visit func(ast.Node)
	visit = func(n ast.Node) {
		switch n := n.(type) {
		case *wikiLinkNode:
			b.Write(source[n.span.contentStart:n.span.contentEnd])
			return
		case *markdownHighlightNode:
			n.stripMarker()
		case *ast.Text:
			b.WriteString(n.Value.Value(source))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
			return
		case *ast.CodeSpan:
			b.WriteString(n.Value.Value(source))
			return
		case *ast.AutoLink:
			b.WriteString(n.Label.Value(source))
			return
		case *ast.RawHTML:
			return
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
	}
	visit(n)
	return strings.TrimSpace(ansi.Strip(b.String()))
}

// The title and heading rows share at most two thirds of the Files body.
// Short outlines give unused space back to the file tree.
func (m *AppModel) layoutFilesSidebar() {
	height := m.commentViewport.Height()
	if m.singleFileView() {
		if len(m.outline.rows) == 0 {
			height = 0
		}
		m.fileTree.viewport.SetWidth(m.commentViewport.Width())
		m.fileTree.viewport.SetHeight(0)
		m.outline.viewport.SetWidth(m.commentViewport.Width())
		m.outline.viewport.SetHeight(height)
		m.outline.focused = height > 0
		m.outline.dragging = false
		return
	}
	size := 0
	if len(m.outline.rows) > 0 && height >= 6 {
		requested := height / 2
		if m.outline.proportion > 0 {
			requested = height * m.outline.proportion / 100
		}
		size = min(len(m.outline.rows)+1, max(2, min(requested, height*2/3)))
	}
	m.fileTree.viewport.SetWidth(m.commentViewport.Width() + paneHorizontalPadding)
	m.fileTree.viewport.SetHeight(height - size)
	m.outline.viewport.SetWidth(m.commentViewport.Width())
	m.outline.viewport.SetHeight(max(0, size-1))
	if size == 0 {
		m.outline.focused = false
		m.outline.dragging = false
	}
}

func (m *AppModel) syncOutline() {
	o := &m.outline
	var tree *outlineTree
	if len(m.tabs) > 0 {
		t := m.tab()
		var source any
		var rows []outlineSymbol
		if t.isMarkdown && t.doc != nil {
			t.ensureMarkdownCache()
			source, rows = t.markdown.after, t.markdown.after.headings
		} else if t.doc != nil && strings.EqualFold(filepath.Ext(t.path), ".go") {
			cache := t.ensureGoOutline()
			source, rows = cache, cache.rows
		} else if t.doc != nil && !t.isBinary {
			if cache := t.ensureCodeOutline(); cache != nil {
				source, rows = cache, cache.rows
			}
		}
		if source == nil {
			t.outlineTree = nil
		} else if t.outlineTree == nil || t.outlineTree.source != source {
			t.outlineTree = newOutlineTree(source, rows)
		}
		tree = t.outlineTree
	}
	changed := tree != o.tree
	hadOutline := len(o.rows) > 0
	previous := o.active
	previousHeight := o.viewport.Height()
	o.tree, o.rows, o.active = tree, nil, -1
	if tree != nil {
		o.rows = tree.rows
	}
	if m.singleFileView() {
		m.sidebarView = filesView
		if len(o.rows) == 0 && m.focused == commentPane {
			m.focused = contentPane
		}
		if hadOutline != (len(o.rows) > 0) && m.width > 0 {
			m.recalculateLayout()
		}
	}
	if tree != nil {
		line := m.tab().cursorLine
		if m.tab().cursorSide == "old" {
			line = m.outlineNewLine(line)
		}
		o.active = sort.Search(len(o.rows), func(i int) bool { return o.rows[i].line > line }) - 1
	}
	if changed || previous != o.active {
		o.hscroll = 0
	}
	if changed {
		o.viewport.SetYOffset(0)
	}
	m.layoutFilesSidebar()
	m.renderOutline()
	if changed || previous != o.active || previousHeight != o.viewport.Height() {
		m.revealOutlineHeading()
		m.scrollToTreeCursor()
	}
}

// Deleted lines belong to the section at their insertion point on the new side.
func (m *AppModel) outlineNewLine(old int) int {
	for after, lines := range m.tab().deletedAfter {
		for _, line := range lines {
			if line.OldLineNum == old {
				return after
			}
		}
	}
	return 0
}

func (m *AppModel) renderOutline() {
	o := &m.outline
	if style := codeHighlightStyle(); o.palette.style != style {
		o.palette = outlinePalette{style: style, colors: make(map[chroma.TokenType]color.Color)}
	}
	lines := make([]string, len(o.rows))
	for i, heading := range o.rows {
		index := o.tree.indices[i]
		node := o.tree.nodes[index]
		prefix := "  "
		style := lipgloss.NewStyle().Foreground(textSecondary)
		if i == o.active {
			style = style.Foreground(textPrimary).Bold(true)
			if o.focused && m.focused == commentPane {
				prefix = cursorMarker.Render(">") + " "
			}
		}
		if heading.kind == icons.Heading {
			style = style.Foreground(markdownHeadingStyle(heading.level).GetForeground())
		}
		prefix += strings.Repeat(" ", node.depth*treeIndent)
		if node.end > index+1 {
			prefix += disclosureStyle.Render(disclosureGlyph(node.collapsed))
		} else {
			prefix += strings.Repeat(" ", ansi.StringWidth(disclosureGlyph(false)))
		}
		label := heading.displayLabel(m.icons, style, &o.palette)
		width := max(0, o.viewport.Width()-ansi.StringWidth(prefix))
		if m.isearch.active && m.isearch.target == searchOutline {
			label = m.isearch.sidebarHighlight(searchOutline, i, label, width)
		} else if o.hscroll > 0 && heading.line == o.scrollLine {
			label = scrollTreeLabel(label, width, &o.hscroll)
		}
		line := prefix + label
		line = ansi.Truncate(line, o.viewport.Width(), "…")
		if i == o.active {
			padding := strings.Repeat(" ", max(0, o.viewport.Width()-ansi.StringWidth(line)))
			line += lipgloss.NewStyle().Foreground(buttonBackground).Background(buttonBackground).Reverse(true).Render(padding)
			line = inlineBackground(lipgloss.NewStyle().Background(buttonBackground), line)
		}
		lines[i] = line
	}
	o.viewport.SetContent(strings.Join(lines, "\n"))
}

func (m *AppModel) revealOutlineHeading() {
	o := &m.outline
	if o.active < o.viewport.YOffset() {
		o.viewport.SetYOffset(max(0, o.active))
	} else if o.active >= o.viewport.YOffset()+o.viewport.Height() {
		o.viewport.SetYOffset(o.active - o.viewport.Height() + 1)
	}
}

func (m AppModel) renderFilesSidebar() string {
	if m.singleFileView() {
		return m.outline.viewport.View()
	}
	view := m.fileTree.viewport.View()
	if m.outline.viewport.Height() == 0 {
		return view
	}
	title := "─ " + m.icons.Label(icons.Outline, "Outline") + " "
	title += strings.Repeat("─", max(0, m.outline.viewport.Width()-ansi.StringWidth(title)))
	title = ansi.Truncate(title, m.outline.viewport.Width(), "")
	return view + "\n" + m.paneRail(commentPane).Render(title) + "\n" + m.outline.viewport.View()
}

func (m *AppModel) jumpOutline(i int) {
	o := &m.outline
	if i < 0 || i >= len(o.rows) {
		return
	}
	m.jumpOutlineLine(o.rows[i].line)
}

func (m *AppModel) jumpOutlineLine(line int) {
	t := m.tab()
	t.cursorLine, t.cursorSide = line, ""
	t.cursorOnAnnotation, t.cursorOnForm, t.selecting = false, false, false
	m.clearTextSelection()
	m.updateCommentSidebar()
	m.rebuildContent()
	m.revealOutlineHeading()
	m.revealCursorJump(jumpToSection)
	m.startSourceJumpFlash()
	m.sourceFlash.outline = true
}

func (m *AppModel) focusOutline() {
	m.syncOutline()
	if len(m.outline.rows) == 0 {
		return
	}
	m.viewMode = false
	m.sidebarView = filesView
	m.recalculateLayout()
	m.updateCommentSidebar()
	if m.outline.viewport.Height() > 0 {
		m.focused = commentPane
		m.outline.focused = true
	}
	m.rebuildContent()
	m.renderFileTree()
	m.renderOutline()
	m.revealOutlineHeading()
}

func (m *AppModel) scrollOutlineRow(row, direction int) {
	o := &m.outline
	if row < 0 || row >= len(o.rows) {
		return
	}
	line := o.rows[row].line
	if line != o.scrollLine {
		o.scrollLine, o.hscroll = line, 0
	}
	o.hscroll = max(0, o.hscroll+direction*max(1, o.viewport.Width()/2))
	m.renderOutline()
}

func (m *AppModel) handleFilesSidebarKey(msg tea.KeyPressMsg) bool {
	o := &m.outline
	if !m.singleFileView() && o.viewport.Height() > 0 {
		switch msg.String() {
		case "ctrl+down", "ctrl+up":
			o.focused = msg.String() == "ctrl+down"
			m.renderOutline()
			m.renderFileTree()
			m.revealOutlineHeading()
			return true
		case "ctrl+shift+up", "ctrl+shift+down":
			delta := 1
			if msg.String() == "ctrl+shift+down" {
				delta = -1
			}
			m.setOutlineHeight(o.viewport.Height() + 1 + delta)
			return true
		}
	}
	if !o.focused {
		return m.handleFileTreeKey(msg)
	}
	if m.handleOutlineTreeKey(msg) {
		return true
	}
	next := o.active
	switch {
	case key.Matches(msg, keys.ScrollLeft):
		m.scrollOutlineRow(next, -1)
		return true
	case key.Matches(msg, keys.ScrollRight):
		m.scrollOutlineRow(next, 1)
		return true
	case key.Matches(msg, keys.Down):
		next++
	case key.Matches(msg, keys.Up):
		next--
	case key.Matches(msg, keys.Top):
		next = 0
	case key.Matches(msg, keys.Bottom):
		next = len(o.rows) - 1
	case key.Matches(msg, keys.HalfPageDown, keys.PageDown):
		next += max(1, o.viewport.Height()/2)
	case key.Matches(msg, keys.HalfPageUp, keys.PageUp):
		next -= max(1, o.viewport.Height()/2)
	case key.Matches(msg, keys.Confirm, keys.Cancel):
		m.focused = contentPane
		m.updateCommentSidebar()
		m.rebuildContent()
		return true
	default:
		return false
	}
	m.jumpOutline(max(0, min(next, len(o.rows)-1)))
	return true
}

func (m *AppModel) clickOutline(column, row int) {
	o := &m.outline
	i := row + o.viewport.YOffset()
	if row < 0 || row >= o.viewport.Height() || i >= len(o.rows) {
		return
	}
	index := o.tree.indices[i]
	node := &o.tree.nodes[index]
	if column == 2+node.depth*treeIndent && node.end > index+1 {
		node.collapsed = !node.collapsed
		o.tree.rebuildRows()
		m.updateCommentSidebar()
		return
	}
	m.jumpOutlineLine(o.tree.symbols[index].line)
}

func (m *AppModel) handleFilesSidebarClick(column, row int) tea.Cmd {
	o := &m.outline
	if m.singleFileView() {
		m.focused, o.focused = commentPane, true
		m.clickOutline(column, row)
		return nil
	}
	treeHeight := m.fileTree.viewport.Height()
	if o.viewport.Height() > 0 && row >= treeHeight {
		m.focused, o.focused = commentPane, true
		if row == treeHeight {
			o.dragging = true
			m.renderOutline()
			m.renderFileTree()
			return nil
		}
		m.clickOutline(column, row-treeHeight-1)
		return nil
	}
	index := row + m.fileTree.viewport.YOffset()
	if m.clickTreeDirIcon(index, column) {
		return nil
	}
	o.focused = false
	if column >= m.fileTree.viewport.Width()-2 && column < m.fileTree.viewport.Width() &&
		index >= 0 && index < len(m.fileTree.rows) && m.fileTree.rows[index].browserFile() {
		path := m.fileTree.rows[index].path
		if m.browser != nil || m.canPinReviewSearchFile(path) {
			return m.toggleProjectFilePin(path)
		}
	}
	if column == 0 && index >= 0 && index < len(m.fileTree.rows) {
		selected := m.fileTree.rows[index]
		if !selected.isDir && selected.tabIndex >= 0 && m.canMarkViewed(&m.tabs[selected.tabIndex]) {
			return m.toggleViewed(&m.tabs[selected.tabIndex])
		}
	}
	m.handleFileTreeClick(index)
	return nil
}

func (m *AppModel) scrollFilesSidebar(row, delta int) {
	vp := &m.fileTree.viewport
	if m.singleFileView() || m.outline.viewport.Height() > 0 && row > m.fileTree.viewport.Height() {
		vp = &m.outline.viewport
	}
	if delta < 0 {
		vp.ScrollUp(-delta)
	} else {
		vp.ScrollDown(delta)
	}
}

func (m *AppModel) setOutlineHeight(height int) {
	total := m.commentViewport.Height()
	if total < 6 {
		return
	}
	height = max(2, min(height, total*2/3, len(m.outline.rows)+1))
	// Round up so converting the percentage back to rows preserves height.
	m.outline.proportion = (height*100 + total - 1) / total
	m.layoutFilesSidebar()
	m.scrollToTreeCursor()
	m.revealOutlineHeading()
}

func (m *AppModel) resizeOutlineAt(y int) {
	_, _, _, bottom := m.commentBounds()
	m.setOutlineHeight(bottom - y)
}
