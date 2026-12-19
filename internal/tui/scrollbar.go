package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const scrollThumbGlyph = "▌"

// scrollThumb is a half-open range of rows on a frame's right border.
type scrollThumb struct {
	top, bottom   int
	track, page   int
	offset, limit int
	picks         []int // selectable item at each row in a list with headings
}

func newScrollThumb(top, total, page, offset int) scrollThumb {
	if page <= 0 || total <= page {
		return scrollThumb{}
	}
	// Keep at least one row for the thumb and, when possible, one free
	// row for it to travel. Round to the nearest cell at both steps.
	length := max(1, min(page-1, (page*page+total/2)/total))
	last := total - page
	offset = min(max(0, offset), last)
	start := top + (offset*(page-length)+last/2)/last
	return scrollThumb{top: start, bottom: start + length, track: top, page: page, offset: offset, limit: last}
}

func viewportScrollThumb(top int, view viewport.Model) scrollThumb {
	return newScrollThumb(top, view.TotalLineCount(), view.Height(), view.YOffset())
}

func (t scrollThumb) contains(row int) bool {
	return t.top <= row && row < t.bottom
}

func (t scrollThumb) translated(y int) scrollThumb {
	t.top += y
	t.bottom += y
	t.track += y
	return t
}

// paintScrollThumbs replaces the final border glyph on the indicated rows.
// The original styling, including the border's foreground, stays in place.
func paintScrollThumbs(frame string, style lipgloss.Style, thumbs ...scrollThumb) string {
	border, _, hasRight, _, _ := style.GetBorder()
	if !hasRight {
		return frame
	}
	contentTop := style.GetBorderTopSize() + style.GetPaddingTop()
	var rows []string
	for _, thumb := range thumbs {
		if thumb.top == thumb.bottom {
			continue
		}
		if rows == nil {
			rows = strings.Split(frame, "\n")
		}
		for y := max(0, contentTop+thumb.top); y < min(len(rows), contentTop+thumb.bottom); y++ {
			if x := strings.LastIndex(rows[y], border.Right); x >= 0 {
				rows[y] = rows[y][:x] + scrollThumbGlyph + rows[y][x+len(border.Right):]
			}
		}
	}
	if rows == nil {
		return frame
	}
	return strings.Join(rows, "\n")
}

// scrollRangeLabel describes the visible rows using one-based coordinates.
func scrollRangeLabel(offset, page, total int) string {
	return fmt.Sprintf("%d–%d/%d", offset+1, min(total, offset+page), total)
}

func (t scrollThumb) rangeLabel() string {
	if t.limit == 0 {
		return ""
	}
	return scrollRangeLabel(t.offset, t.page, t.page+t.limit)
}

// Keep the range at the right end of the rule, with room for a final rule
// cell or an existing horizontal scroll control.
func renderScrollRangeRail(width int, rule, label, tail string, rail lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	if label != "" {
		label = ansi.Truncate(" "+label+" ", width-1, "")
	}
	return rail.Render(strings.Repeat(rule, max(0, width-1-ansi.StringWidth(label)))) +
		mdFenceLanguageStyle.Render(label) + rail.Render(tail)
}

func renderScrollRangeBottom(width int, border lipgloss.Border, rail lipgloss.Style, label string) string {
	return rail.Render(border.BottomLeft) + renderScrollRangeRail(width-2, border.Bottom, label, border.Bottom, rail) + rail.Render(border.BottomRight)
}
