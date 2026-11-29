package tui

import (
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
)

// Read the virtual placement coordinates from the composed Kitty cell. They
// survive wrapping, pane offsets, clipping and scrolling.
func (m *AppModel) jumpMermaidNode(cell *uv.Cell) bool {
	if cell == nil || cell.Style.Fg == nil || m.modal != noModal {
		return false
	}
	r, n := utf8.DecodeRuneInString(cell.Content)
	if r != kitty.Placeholder {
		return false
	}
	rowRune, k := utf8.DecodeRuneInString(cell.Content[n:])
	colRune, _ := utf8.DecodeRuneInString(cell.Content[n+k:])
	row, okRow := kittyDiacritics[rowRune]
	col, okCol := kittyDiacritics[colRune]
	if !okRow || !okCol {
		return false
	}
	red, green, blue, _ := cell.Style.Fg.RGBA()
	id := int(red>>8)<<16 | int(green>>8)<<8 | int(blue>>8)
	t := m.tab()
	if t.doc == nil {
		return false
	}
	locate := func(img *inlineImage) int {
		if img == nil || img.id != id || !img.ready {
			return 0
		}
		return img.nodes.LineAtCell(col, row, img.columns, img.rows)
	}
	line, before := 0, false
	if t.isMarkdown {
		for _, ref := range t.markdownImages {
			if n := locate(ref.image); n > 0 && ref.renderKind == renderedMermaid {
				line, before = ref.renderFirst+n, ref.before
				break
			}
		}
	} else if mermaidFilePath(t.path) {
		line = locate(t.preview.after.image)
		if line == 0 {
			line, before = locate(t.preview.before.image), true
		}
	}
	if line == 0 {
		return false
	}
	dest := lineRef{line: line}
	if before {
		var ok bool
		dest, ok = t.beforeNodeLine(line)
		if !ok {
			return false
		}
	} else if !t.doc.HasLine(line) {
		return false
	}
	origin := m.currentViewVisit()
	t.markdownSourceView = t.isMarkdown
	t.mermaidSourceView = !t.isMarkdown
	m.sourceJump = sourceJumpHighlight{}
	m.focusSourceRefFrom(m.activeTab, dest, origin)
	return true
}

func (t *FileTab) beforeNodeLine(line int) (lineRef, bool) {
	for _, hunk := range diffHunks(t) {
		for _, row := range hunk {
			b := row.before
			if b != nil && (b.ref.side == "old" && b.ref.line == line || b.oldLine == line) {
				return b.ref, true
			}
		}
	}
	return lineRef{}, false
}
