package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v3/internal/icons"
)

// renderEdge draws the one-cell cap at an end of a filled label.  The cap's
// ink is the label's fill; surface is what the cap sits on.
func renderEdge(symbols icons.Set, kind icons.Kind, fill color.Color, surface lipgloss.Style) string {
	return surface.Foreground(fill).Render(symbols.Edge(kind))
}

// renderPill rounds both ends of body, which is already painted with fill.
func renderPill(symbols icons.Set, fill color.Color, surface lipgloss.Style, body string) string {
	return renderEdge(symbols, icons.PillLeft, fill, surface) + body + renderEdge(symbols, icons.PillRight, fill, surface)
}

func (m AppModel) edge(kind icons.Kind, fill color.Color, surface lipgloss.Style) string {
	return renderEdge(m.icons, kind, fill, surface)
}

// pill rounds both ends of body, which is already painted with fill, on the
// terminal's own background.
func (m AppModel) pill(fill color.Color, body string) string {
	return renderPill(m.icons, fill, lipgloss.NewStyle(), body)
}

// pillLabel renders text as a pill in style's colors.
func (m AppModel) pillLabel(style lipgloss.Style, text string) string {
	return m.pill(style.GetBackground(), style.Render(text))
}
