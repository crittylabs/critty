package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/crittylabs/critty/v3/internal/icons"
)

const actionFlashDuration = 50 * time.Millisecond

// Keep the activation frame briefly even when the action changes the screen.
// Changes to the model can take effect immediately. Commands that open an
// external app or close Critty wait for the activation frame.
type actionFlash struct {
	frame string
	modal modalType
	path  string
}

type actionFlashExpiredMsg struct{ flash *actionFlash }

func (f *actionFlash) schedule(previous *actionFlash) tea.Cmd {
	if f == nil || f == previous {
		return nil
	}
	return tea.Tick(actionFlashDuration, func(time.Time) tea.Msg { return actionFlashExpiredMsg{f} })
}

func (m *AppModel) flashActionRect(rect mouseRect) {
	if !m.actionInput || m.width <= 0 || m.height <= 0 || rect.left >= rect.right || rect.top >= rect.bottom {
		return
	}
	screen, _ := m.renderReviewScreen()
	m.flashActionRegions(screen, []mouseRect{rect})
}

func (m *AppModel) flashActionRegions(screen string, rects []mouseRect) {
	if !m.actionInput || len(rects) == 0 {
		return
	}
	rows := strings.Split(screen, "\n")
	fill := headerSelection
	painted := false
	for _, rect := range rects {
		for y := max(0, rect.top); y < min(rect.bottom, len(rows)); y++ {
			row := rows[y]
			if strings.ContainsRune(row, kitty.Placeholder) {
				continue
			}
			cells := terminalRowCells(row, 0)
			for x := max(0, rect.left); x < min(rect.right, len(cells)); x++ {
				cell := &cells[x]
				if cell.Width == 0 {
					continue
				}
				if isInlineCodeEdge(cell.Content, cell.Style) {
					cell.Style.Fg, cell.Style.Bg = fill, nil
					painted = true
					continue
				}
				if cell.Style.Attrs&uv.AttrReverse != 0 {
					cell.Style.Fg, cell.Style.Bg = cell.Style.Bg, cell.Style.Fg
					cell.Style.Attrs &^= uv.AttrReverse
				}
				// The cap's ink is the button fill. Its background belongs to
				// the surrounding surface.
				if icons.IsTabEdge(cell.Content) {
					cell.Style.Fg = fill
				} else {
					fg := cell.Style.Fg
					if fg == nil {
						fg = textPrimary
					}
					cell.Style.Fg = readableDiffForeground(fg, fill)
					cell.Style.Bg = fill
				}
				painted = true
			}
			rows[y] = cells.Render()
		}
	}
	if painted {
		m.actionFlash = &actionFlash{frame: strings.Join(rows, "\n"), modal: m.modal, path: m.actionFile()}
	}
}

func (m AppModel) actionFile() string {
	if len(m.tabs) > 0 {
		return m.tab().path
	}
	return ""
}

func actionLinkRects(screen, uri string, bounds mouseRect, point *tea.Mouse) []mouseRect {
	if uri == "" {
		return nil
	}
	var rects []mouseRect
	for y, row := range strings.Split(screen, "\n") {
		if y < bounds.top || y >= bounds.bottom || point != nil && y != point.Y {
			continue
		}
		cells := terminalRowCells(row, 0)
		right := min(bounds.right, len(cells))
		for x := max(0, bounds.left); x < right; {
			if cells[x].Link.URL != uri {
				x += max(1, cells[x].Width)
				continue
			}
			left := x
			for x < right && cells[x].Link.URL == uri {
				x += max(1, cells[x].Width)
			}
			rect := mouseRect{left: left, top: y, right: x, bottom: y + 1}
			if point == nil || rect.contains(*point) {
				rects = append(rects, rect)
			}
		}
	}
	return rects
}

func (m *AppModel) flashClickedLink(uri string, point tea.Mouse) {
	if !m.actionInput || uri == "" {
		return
	}
	screen, _ := m.renderReviewScreen()
	bounds := mouseRect{right: m.width, top: point.Y, bottom: point.Y + 1}
	m.flashActionRegions(screen, actionLinkRects(screen, uri, bounds, &point))
}

func (m *AppModel) flashClickedButton(mouse tea.Mouse) {
	if !m.actionInput || m.width <= 0 || m.height <= 0 {
		return
	}
	if m.modal == noModal && mouse.Y >= m.headerHeight() && mouse.Y < m.height-m.footerHeight() {
		return
	}
	screen, layout := m.renderReviewScreen()
	if m.modal != noModal {
		for _, region := range layout.modalRegions {
			action := region.action
			if region.rect.contains(mouse) && (region.button || action.close || action.resolve ||
				action.openImage || action.toggleImages || action.search == isearchStart ||
				m.modal == referenceMenuModal && action.pick) {
				m.flashActionRegions(screen, []mouseRect{region.rect})
				return
			}
		}
		// The modal selection Copy button is in the footer.
		if !layout.copyTextButton.contains(mouse) {
			return
		}
	}
	buttons := []mouseRect{
		layout.copyTextButton, layout.askAIButton, layout.quoteCommentButton, layout.reloadPRButton,
		layout.finishButton, layout.backButton, layout.forwardButton, layout.watchIndicator,
		layout.scopeButton, layout.commitButton, layout.whitespaceButton, layout.whitespaceMarker,
		layout.splitButton, layout.imagesButton, layout.caretButton, layout.lineNumbersButton,
		layout.markdownViewButton,
	}
	for _, rect := range buttons {
		if rect.contains(mouse) {
			m.flashActionRegions(screen, []mouseRect{rect})
			return
		}
	}
	for _, region := range layout.progressRegions {
		if region.rect.contains(mouse) {
			m.flashActionRegions(screen, []mouseRect{region.rect})
			return
		}
	}
}

func (m *AppModel) flashModalAction(match func(modalMouseAction) bool) {
	if !m.actionInput || m.width <= 0 || m.height <= 0 {
		return
	}
	screen, layout := m.renderReviewScreen()
	for _, region := range layout.modalRegions {
		if match(region.action) {
			m.flashActionRegions(screen, []mouseRect{region.rect})
			return
		}
	}
}

func (m *AppModel) flashFormControl(line int) {
	left, top, _, bottom := m.contentBounds()
	for _, control := range m.contentLayout.formControls {
		if control.line == line {
			rect := control.rect
			rect.translate(left, top-m.contentViewport.YOffset())
			rect.top = max(top, rect.top)
			rect.bottom = min(bottom, rect.bottom)
			m.flashActionRect(rect)
			return
		}
	}
}

func (m *AppModel) flashReferenceChoice(choice referenceChoice, story bool) {
	if !m.actionInput || m.width <= 0 || m.height <= 0 || len(m.tabs) == 0 {
		return
	}
	left, top, right, bottom := m.contentBounds()
	offset := m.contentViewport.YOffset()
	buttons := m.contentLayout.codeCopyButtons
	rows, ok := m.contentRenderedRange(m.tab().cursorSide, m.tab().cursorLine, m.tab().cursorLine)
	if story {
		left, top, right, bottom = m.commentBounds()
		left += paneHorizontalPadding
		offset, buttons = m.story.viewport.YOffset(), m.story.layout.codeCopyButtons
		rows, ok = m.story.layout.lineRanges[m.story.sourceLine(m.story.cursor)]
	}
	if choice.copyCode != "" {
		for _, button := range buttons {
			rect := button.rect
			rect.translate(left, top-offset)
			if button.ref == choice.codeRef && rect.top >= top && rect.bottom <= bottom {
				m.flashActionRect(rect)
				return
			}
		}
		return
	}
	if !ok {
		return
	}
	bounds := mouseRect{left: left, top: max(top, top+rows.start-offset), right: right, bottom: min(bottom, top+rows.end-offset)}
	screen, _ := m.renderReviewScreen()
	m.flashActionRegions(screen, actionLinkRects(screen, choice.uri, bounds, nil))
}

func (m *AppModel) flashReviewKeyButton(msg tea.KeyPressMsg) {
	if !m.actionInput || m.width <= 0 || m.height <= 0 || m.modal != noModal || m.isearch.active {
		return
	}
	var target func(renderedScreenLayout) mouseRect
	switch {
	case key.Matches(msg, keys.CommitPicker):
		target = func(layout renderedScreenLayout) mouseRect { return layout.commitButton }
	case key.Matches(msg, keys.RoundScope):
		target = func(layout renderedScreenLayout) mouseRect { return layout.scopeButton }
	case key.Matches(msg, keys.Reload):
		target = func(layout renderedScreenLayout) mouseRect { return layout.reloadPRButton }
	case key.Matches(msg, keys.Watch):
		target = func(layout renderedScreenLayout) mouseRect { return layout.watchIndicator }
	case key.Matches(msg, keys.Quit):
		target = func(layout renderedScreenLayout) mouseRect { return layout.finishButton }
	case key.Matches(msg, keys.Copy):
		target = func(layout renderedScreenLayout) mouseRect { return layout.copyTextButton }
	case key.Matches(msg, keys.CaretMode):
		target = func(layout renderedScreenLayout) mouseRect { return layout.caretButton }
	case key.Matches(msg, keys.MarkdownSource):
		target = func(layout renderedScreenLayout) mouseRect { return layout.markdownViewButton }
	case key.Matches(msg, keys.IgnoreWhitespace):
		target = func(layout renderedScreenLayout) mouseRect { return layout.whitespaceButton }
	case msg.String() == "#":
		target = func(layout renderedScreenLayout) mouseRect { return layout.lineNumbersButton }
	case key.Matches(msg, keys.Split):
		target = func(layout renderedScreenLayout) mouseRect { return layout.splitButton }
	case key.Matches(msg, keys.Images):
		target = func(layout renderedScreenLayout) mouseRect { return layout.imagesButton }
	default:
		return
	}
	screen, layout := m.renderReviewScreen()
	m.flashActionRegions(screen, []mouseRect{target(layout)})
}

func (m *AppModel) flashModalKeyButton(msg tea.KeyPressMsg) {
	if !m.actionInput || m.width <= 0 || m.height <= 0 {
		return
	}
	switch msg.String() {
	case "esc":
		m.flashModalAction(func(action modalMouseAction) bool { return action.close })
	case "enter", "ctrl+s":
		if m.modal == referenceMenuModal {
			return
		}
		focus := m.modalFocus
		if msg.String() == "ctrl+s" {
			if !m.isTextModal() || m.modal == finishModal {
				return
			}
			focus = 1
		}
		screen, layout := m.renderReviewScreen()
		for _, region := range layout.modalRegions {
			if region.button && !region.action.pick && region.action.focus == focus {
				m.flashActionRegions(screen, []mouseRect{region.rect})
				return
			}
		}
	}
}
