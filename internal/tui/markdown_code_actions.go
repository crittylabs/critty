package tui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/icons"
)

const fenceCopyRailWidth = 5 // label separator, a horizontal rule, and the right corner

func codeCopyButtonLabel(symbols icons.Set) string {
	return symbols.Edge(icons.PillLeft) + symbols.Glyph(icons.FenceCopy, "Copy") + symbols.Edge(icons.PillRight)
}

func renderCodeCopyButton(label, underlay string) string {
	style := modalBtnNormalLabel.Padding(0)
	width := ansi.StringWidth(label)
	cells := fenceRowCells(underlay, width)
	style = style.Foreground(readableDiffForeground(mdHrStyle.GetForeground(), style.GetBackground()))
	edge := lipgloss.NewStyle().Foreground(style.GetForeground())
	return edge.Background(fenceCellBackground(cells[0].Style)).Render(ansi.Cut(label, 0, 1)) +
		style.Reverse(true).Render(ansi.Cut(label, 1, width-1)) +
		edge.Background(fenceCellBackground(cells[width-1].Style)).Render(ansi.Cut(label, width-1, width))
}

func fenceCellBackground(style uv.Style) color.Color {
	if style.Attrs&uv.AttrReverse != 0 {
		return style.Fg
	}
	return style.Bg
}

type codeCopyButton struct {
	rect mouseRect
	body string
}

type markdownFenceEdge struct {
	start, width int
	opening      bool
	label        string
}

func (t *FileTab) markdownCodeWrapWidth(line int, before bool, width int) int {
	if parsed := t.markdownParsedLine(line, before); parsed != nil && parsed.copyCode != "" {
		reserve := ansi.StringWidth(codeCopyButtonLabel(t.symbols))
		if width >= reserve+fenceCopyRailWidth+4 {
			reserve += fenceCopyRailWidth
		}
		if width >= reserve+4 {
			return width - reserve
		}
	}
	return width
}

func (m *AppModel) sourceColumnRight(span contentTextSpan, width int) int {
	if span.column == 0 && span.row < len(m.contentLayout.columns) && m.contentLayout.columns[span.row].split > 0 {
		return m.contentLayout.columns[span.row].split
	}
	return width
}

// Add the frame and copy controls after recording the source spans.
func (m *AppModel) decorateMarkdownFences(content string, width int) string {
	t := m.tab()
	if t.markdown == nil || t.markdownSourceView {
		return content
	}
	label := codeCopyButtonLabel(m.icons)
	buttonWidth := ansi.StringWidth(label)
	var rows []string
	type opening struct {
		ref    lineRef
		column int
	}
	placed := make(map[opening]bool)
	for _, span := range m.contentLayout.textSpans {
		line := t.markdownParsedLine(span.ref.line, span.ref.side == "old")
		if line == nil || line.previewTokens != nil || (line.fenceEdge.width == 0 && line.fenceOpening == 0) {
			continue
		}
		key := opening{span.ref, span.column}
		if rows == nil {
			rows = strings.Split(content, "\n")
		}
		right := m.sourceColumnRight(span, width)
		left := m.contentLayout.gutter - 1
		if span.column == 1 {
			left += m.contentLayout.columns[span.row].split + 3
		}
		buttonRight := right
		textRight := span.left + ansi.StringWidth(span.text)
		railRight := right
		hasButton := line.copyCode != "" && !placed[key]
		if hasButton {
			railRight -= buttonWidth + 2
		}
		row := rows[span.row]
		framedEdge := false
		if edge := line.fenceEdge; edge.width > 0 && span.offset == 0 && textRight+3 <= railRight {
			marker := line.displayOffset(edge.start)
			markerEnd := line.displayOffset(edge.start + edge.width)
			if markerEnd <= len(span.text) {
				markerLeft := span.left + ansi.StringWidth(span.text[:marker])
				markerWidth := ansi.StringWidth(span.text[marker:markerEnd])
				if markerWidth >= 3 {
					row = m.frameMarkdownFence(row, line, markerLeft, markerWidth, textRight, railRight, right)
					buttonRight = railRight + buttonWidth
					framedEdge = true
				}
			}
		}
		if !framedEdge && line.fenceOpening > 0 && (line.fenceEdge.width == 0 || span.offset > 0) {
			start := t.markdownParsedLine(line.fenceOpening, span.ref.side == "old")
			if start != nil && textRight < right {
				cells := fenceRowCells(row, right)
				background := codeFenceBackground(cells, right)
				line.paintFence(cells, left+start.fenceInset(), "│", false, background)
				line.paintFence(cells, right-1, "│", false, background)
				row = cells.Render()
			}
		}
		if hasButton {
			buttonLeft := buttonRight - buttonWidth
			if textRight <= buttonLeft {
				row += strings.Repeat(" ", max(0, buttonRight-ansi.StringWidth(row)))
				button := renderCodeCopyButton(label, ansi.Cut(row, buttonLeft, buttonRight))
				row = ansi.Cut(row, 0, buttonLeft) + button + ansi.Cut(row, buttonRight, ansi.StringWidth(row))
				rect := mouseRect{left: buttonLeft, right: buttonRight, top: span.row, bottom: span.row + 1}
				m.contentLayout.codeCopyButtons = append(m.contentLayout.codeCopyButtons, codeCopyButton{rect, line.copyCode})
				placed[key] = true
			}
		}
		rows[span.row] = row
	}
	if rows == nil {
		return content
	}
	return strings.Join(rows, "\n")
}

func (line *markdownLine) fenceInset() int {
	inset := 0
	for i, token := range line.tokens {
		if token.start >= line.fenceEdge.start {
			break
		}
		inset += ansi.StringWidth(line.displayTokenText(i))
	}
	return inset
}

func fenceRowCells(row string, width int) uv.Line {
	// Draw into terminal columns so wide characters occupy more than one cell.
	screen := uv.NewScreenBuffer(max(width, ansi.StringWidth(row)), 1)
	screen.Method = ansi.GraphemeWidth
	uv.NewStyledString(row).Draw(screen, screen.Bounds())
	return screen.Line(0)
}

func codeFenceBackground(cells uv.Line, right int) color.Color {
	if cell := cells.At(right - 1); cell != nil && cell.Style.Bg != nil {
		return cell.Style.Bg
	}
	return codeBlockBackground()
}

// Fence borders yield to marks and real source text already in a cell.
func (line *markdownLine) paintFence(cells uv.Line, column int, text string, replace bool, reverseBackground color.Color) {
	for _, glyph := range text {
		if cell := cells.At(column); cell != nil && (replace || cell.Content == " ") {
			cell.Content = string(glyph)
			cell.Style.Fg = mdHrStyle.GetForeground()
			if line.codeBlock && cell.Style.Bg == nil {
				cell.Style.Bg = codeBlockBackground()
			}
			if reverseBackground != nil {
				cell.Style.Fg, cell.Style.Bg = reverseBackground, terminalBackground
				cell.Style.Attrs |= uv.AttrReverse
			}
		}
		column++
	}
}

func (m *AppModel) frameMarkdownFence(row string, line *markdownLine, left, markerWidth, textRight, railRight, right int) string {
	cells := fenceRowCells(row, right)
	background := codeFenceBackground(cells, right)
	edge := line.fenceEdge
	start, end := "╰", "╯"
	markerEnd := left + markerWidth
	if edge.opening {
		start, end = "╭", "╮"
	}
	if edge.label != "" {
		labelStart := textRight + 1
		labelEnd := labelStart + ansi.StringWidth(edge.label)
		if labelEnd+3 <= railRight {
			for _, ch := range edge.label {
				if cell := cells.At(labelStart); cell != nil {
					cell.Content = string(ch)
					cell.Style.Fg = mdFenceLanguageStyle.GetForeground()
				}
				labelStart++
			}
			textRight = labelEnd
		}
	}
	line.paintFence(cells, left-1, start, false, background)
	if edge.opening && textRight > markerEnd {
		lead := m.icons.Glyph(icons.DividerLeft, "─")
		tail := " " + m.icons.Glyph(icons.DividerRight, "")
		line.paintFence(cells, left, strings.Repeat("─", markerWidth-1)+lead, true, background)
		line.paintFence(cells, textRight, tail, false, background)
		textRight += ansi.StringWidth(tail)
	} else {
		line.paintFence(cells, left, strings.Repeat("─", markerWidth), true, background)
	}
	if right == railRight {
		line.paintFence(cells, textRight, strings.Repeat("─", right-textRight-1)+end, false, background)
	} else {
		line.paintFence(cells, textRight, strings.Repeat("─", railRight-textRight), false, background)
		line.paintFence(cells, right-2, "─"+end, false, background)
	}
	return cells.Render()
}

func (m *AppModel) clickCodeCopyButton(mouse tea.Mouse) tea.Cmd {
	left, top, right, bottom := m.contentBounds()
	if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
		return nil
	}
	mouse.X -= left
	mouse.Y += m.contentViewport.YOffset() - top
	return m.copyMarkdownCodeAt(m.contentLayout.codeCopyButtons, mouse)
}

func (m *AppModel) copyMarkdownCodeAt(buttons []codeCopyButton, mouse tea.Mouse) tea.Cmd {
	for _, button := range buttons {
		if button.rect.contains(mouse) {
			m.textSelection = contentTextSelection{}
			return tea.Batch(m.copyText(button.body), m.flashNotice(copiedTextNotice))
		}
	}
	return nil
}
