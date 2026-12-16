package tui

import (
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/crittylabs/critty/v3/internal/icons"
)

// fillCell paints a cell with a feedback fill and reports whether the cell
// holds text, whose ink the caller then picks.  Inline code edges and caps
// are shapes that take the fill as their ink.  A cap at the end of a filled
// button keeps the surface behind it; within a filled row it blends in.
func fillCell(cell *uv.Cell, fill color.Color, row bool) bool {
	if isInlineCodeEdge(cell.Content, cell.Style) {
		cell.Style.Fg, cell.Style.Bg = fill, nil
		return false
	}
	if cell.Style.Attrs&uv.AttrReverse != 0 {
		cell.Style.Fg, cell.Style.Bg = cell.Style.Bg, cell.Style.Fg
		cell.Style.Attrs &^= uv.AttrReverse
	}
	if icons.IsTabEdge(cell.Content) {
		cell.Style.Fg = fill
		if row {
			cell.Style.Bg = fill
		}
		return false
	}
	cell.Style.Bg = fill
	return true
}
