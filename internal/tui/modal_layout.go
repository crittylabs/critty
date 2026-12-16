package tui

import (
	tea "charm.land/bubbletea/v2"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// embedModalHeader moves the first content row into the top rail. Header hit
// regions stay relative to the body origin, which moves up by one row.
func (m AppModel) embedModalHeader(box string, frame lipgloss.Style, regions []modalMouseRegion) (string, int) {
	if frame.GetBorderTopSize() == 0 {
		return box, 0
	}
	closeIndex := slices.IndexFunc(regions, func(region modalMouseRegion) bool {
		return region.action.close && region.rect.top == 0
	})
	if closeIndex < 0 {
		return box, 0
	}
	lines := strings.Split(box, "\n")
	bodyX := frame.GetBorderLeftSize() + frame.GetPaddingLeft()
	bodyY := frame.GetBorderTopSize() + frame.GetPaddingTop()
	if bodyY >= len(lines) {
		return box, 0
	}
	width := lipgloss.Width(lines[0])
	close := regions[closeIndex].rect
	buttonLeft := close.left
	for _, region := range regions {
		if region.action.resolve && region.rect.top == 0 {
			buttonLeft = region.rect.left
		}
	}
	row := lines[bodyY]
	buttons := ansi.Cut(row, bodyX+buttonLeft, bodyX+close.right)
	railEnd := width - frame.GetBorderRightSize()
	railStart := frame.GetBorderLeftSize()
	buttonX := railEnd - lipgloss.Width(buttons)
	if buttonX < railStart {
		return box, 0
	}
	for i := range regions {
		region := &regions[i]
		if region.rect.top == 0 && (region.action.close || region.action.resolve) {
			region.rect.translate(buttonX-bodyX-buttonLeft, 1-bodyY)
		}
	}

	title := ansi.Cut(row, bodyX, bodyX+buttonLeft)
	title = ansi.Cut(title, 0, lipgloss.Width(strings.TrimRight(ansi.Strip(title), " ")))
	titleRoom := buttonX - railStart - 1
	if titleRoom >= 5 && title != "" {
		title = ansi.Truncate(title, titleRoom-4, "…")
		title = m.renderTabLabel(activeTabStyle.UnsetForeground(), " "+title+" ")
	} else {
		title = ansi.Truncate(title, max(0, titleRoom), "")
	}
	border := frame.GetBorderStyle()
	rail := lipgloss.NewStyle().Foreground(frame.GetBorderTopForeground())
	lines[0] = rail.Render(border.TopLeft) + title +
		rail.Render(strings.Repeat(border.Top, buttonX-railStart-lipgloss.Width(title))) +
		buttons + rail.Render(border.TopRight)
	return strings.Join(slices.Delete(lines, bodyY, bodyY+1), "\n"), 1
}

// trimModalButtonPadding drops the frame's bottom padding when the dialog
// ends with its action buttons, which already read as its lower edge.
func trimModalButtonPadding(box string, frame lipgloss.Style, regions []modalMouseRegion) string {
	padding := frame.GetPaddingBottom()
	if padding == 0 {
		return box
	}
	lines := strings.Split(box, "\n")
	end := len(lines) - frame.GetBorderBottomSize() - padding
	rows := end - frame.GetBorderTopSize() - frame.GetPaddingTop()
	if end < 0 || !slices.ContainsFunc(regions, func(region modalMouseRegion) bool {
		return region.button && region.rect.bottom == rows
	}) {
		return box
	}
	return strings.Join(slices.Delete(lines, end, end+padding), "\n")
}

// noticeInDialog reports whether the open dialog echoes the notice itself.
// Pickers draw their own frames, and a search prompt takes the echo's row.
func (m AppModel) noticeInDialog() bool {
	return m.notice.text != "" && m.modal != noModal && m.modal != diffScopeModal &&
		m.modal != commitPickerModal && !m.isearch.active
}

// embedModalEcho writes echo on the dialog's last row.  Bottom padding
// serves as that row; a dialog that ends in buttons grows by one row below
// them, and the second result is that growth.
func embedModalEcho(box string, frame lipgloss.Style, echo string, style lipgloss.Style) (string, int) {
	lines := strings.Split(box, "\n")
	row := len(lines) - 1 - frame.GetBorderBottomSize()
	if row < frame.GetBorderTopSize() || echo == "" {
		return box, 0
	}
	width := lipgloss.Width(lines[row])
	left := frame.GetBorderLeftSize() + frame.GetPaddingLeft()
	right := width - frame.GetBorderRightSize() - frame.GetPaddingRight()
	if right <= left {
		return box, 0
	}
	echo = ansi.Truncate(echo, right-left, "…")
	text := style.Render(echo) + strings.Repeat(" ", right-left-ansi.StringWidth(echo))
	if strings.TrimSpace(ansi.Strip(ansi.Cut(lines[row], left, right))) == "" {
		lines[row] = ansi.Cut(lines[row], 0, left) + text + ansi.Cut(lines[row], right, width)
		return strings.Join(lines, "\n"), 0
	}
	// The row above the border holds controls, so the echo gets its own,
	// framed like a padding row.
	side := lines[frame.GetBorderTopSize()]
	if frame.GetPaddingTop() == 0 {
		side = lines[row]
	}
	added := ansi.Cut(side, 0, frame.GetBorderLeftSize()) + strings.Repeat(" ", frame.GetPaddingLeft()) + text +
		strings.Repeat(" ", frame.GetPaddingRight()) + ansi.Cut(side, width-frame.GetBorderRightSize(), width)
	return strings.Join(slices.Insert(lines, row+1, added), "\n"), 1
}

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
	key             *tea.KeyPressMsg // a key named in the dialog's guide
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
