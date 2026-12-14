package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

type modalMouseAction struct {
	resolve         bool
	openImage       bool
	toggleImages    bool
	dialog          bool // the whole dialog frame
	scrollbar       *scrollThumb
	close           bool
	lineInput       bool
	pick            bool
	pickIndex       int
	focus           int
	deleteIndex     int
	textarea        bool
	search          isearchMouseAction
	scrollable      bool
	scrollOffset    int
	scrollMaxOffset int
}

type modalMouseRegion struct {
	rect   mouseRect
	action modalMouseAction
	button bool
}

type modalButtonSpec struct {
	rendered string
	action   modalMouseAction
}

func layoutModalButtonRow(specs []modalButtonSpec, width, top int) (string, []modalMouseRegion) {
	return layoutButtonRow(specs, width, top, 2)
}

func layoutButtonRow(specs []modalButtonSpec, width, top, gap int) (string, []modalMouseRegion) {
	separator := strings.Repeat(" ", gap)
	var row strings.Builder
	regions := make([]modalMouseRegion, 0, len(specs))
	x, y := 0, top
	for _, spec := range specs {
		buttonWidth := lipgloss.Width(spec.rendered)
		if x > 0 && x+gap+buttonWidth > width {
			row.WriteByte('\n')
			x = 0
			y++
		}
		if x > 0 {
			row.WriteString(separator)
			x += gap
		}
		row.WriteString(spec.rendered)
		regions = append(regions, modalMouseRegion{
			rect: mouseRect{
				left: x, top: y,
				right: x + buttonWidth, bottom: y + lipgloss.Height(spec.rendered),
			},
			action: spec.action,
			button: true,
		})
		x += buttonWidth
	}
	return row.String(), regions
}

// layoutModalActions places secondary actions before the first (primary)
// action and right-aligns each wrapped row, including its mouse targets.
func layoutModalActions(specs []modalButtonSpec, width, top int) (string, []modalMouseRegion) {
	if len(specs) == 0 {
		return "", nil
	}
	ordered := slices.Concat(specs[1:], specs[:1])
	content, regions := layoutModalButtonRow(ordered, width, top)
	rows := strings.Split(content, "\n")
	nextRegion := 0
	for i, row := range rows {
		offset := max(0, width-lipgloss.Width(row))
		// Regions follow row order; reuse this row's offset for every target.
		for nextRegion < len(regions) && regions[nextRegion].rect.top == top+i {
			region := &regions[nextRegion]
			region.rect.left += offset
			region.rect.right += offset
			nextRegion++
		}
		rows[i] = strings.Repeat(" ", offset) + row
	}
	return strings.Join(rows, "\n"), regions
}

func (m *AppModel) cycleModalFocus(order []int, backward bool) {
	step := 1
	if backward {
		step = -1
	}
	index := max(0, slices.Index(order, m.modalFocus))
	m.modalFocus = order[(index+step+len(order))%len(order)]
}
