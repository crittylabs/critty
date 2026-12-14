package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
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
