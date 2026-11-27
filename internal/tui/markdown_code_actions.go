package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/icons"
)

const codeCopyLabel = " Copy "

func codeCopyButtonLabel(symbols icons.Set) string {
	if symbols {
		return " " + symbols.Glyph(icons.Copy, "") + " "
	}
	return codeCopyLabel
}

type codeCopyButton struct {
	rect mouseRect
	body string
}

func (t *FileTab) markdownCodeWrapWidth(line int, before bool, width int) int {
	if parsed := t.markdownParsedLine(line, before); parsed != nil && parsed.copyCode != "" {
		reserve := ansi.StringWidth(codeCopyButtonLabel(t.symbols))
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

// Add buttons after recording source spans. Padding and controls must not
// participate in mouse selection or the mapping back to Markdown source.
func (m *AppModel) decorateCodeCopyButtons(content string, width int) string {
	t := m.tab()
	if t.markdown == nil || t.markdownSourceView {
		return content
	}
	label := codeCopyButtonLabel(m.icons)
	buttonWidth := ansi.StringWidth(label)
	button := modalBtnNormalLabel.Padding(0).Render(label)
	var rows []string
	type opening struct {
		ref    lineRef
		column int
	}
	placed := make(map[opening]bool)
	for _, span := range m.contentLayout.textSpans {
		line := t.markdownParsedLine(span.ref.line, span.ref.side == "old")
		if line == nil || line.copyCode == "" {
			continue
		}
		key := opening{span.ref, span.column}
		if placed[key] {
			continue
		}
		if rows == nil {
			rows = strings.Split(content, "\n")
		}
		right := m.sourceColumnRight(span, width) - 1
		left := right - buttonWidth
		if span.left+ansi.StringWidth(span.text) > left {
			continue
		}
		row := rows[span.row]
		row += strings.Repeat(" ", max(0, right-ansi.StringWidth(row)))
		rows[span.row] = ansi.Cut(row, 0, left) + button + ansi.Cut(row, right, ansi.StringWidth(row))
		rect := mouseRect{left: left, right: right, top: span.row, bottom: span.row + 1}
		m.contentLayout.codeCopyButtons = append(m.contentLayout.codeCopyButtons, codeCopyButton{rect, line.copyCode})
		placed[key] = true
	}
	if rows == nil {
		return content
	}
	return strings.Join(rows, "\n")
}

func (m *AppModel) clickCodeCopyButton(mouse tea.Mouse) tea.Cmd {
	left, top, right, bottom := m.contentBounds()
	if mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom {
		return nil
	}
	mouse.X -= left
	mouse.Y += m.contentViewport.YOffset() - top
	for _, button := range m.contentLayout.codeCopyButtons {
		if button.rect.contains(mouse) {
			m.textSelection = contentTextSelection{}
			return tea.Batch(m.copyText(button.body), m.flashNotice(copiedTextNotice))
		}
	}
	return nil
}
