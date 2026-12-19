package tui

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

type sourceJumpFlash struct {
	path       string
	line       int
	endLine    int
	generation uint64
	active     bool
	story      bool
	// An outline jump flashes in the heading color family, to tell it
	// from a followed link.
	outline bool
}

type sourceJumpFlashExpiredMsg uint64

func (m *AppModel) startSourceJumpFlash() {
	tab := m.tab()
	m.sourceFlash.start(tab.path, tab.cursorLine, false)
}

func (m *AppModel) extendSourceJumpFlash(endLine int) {
	if endLine > 0 && m.sourceFlash.matches(m.tab()) {
		m.sourceFlash.endLine = m.tab().markdownDisplayLineAt(markdownLineOrigin{source: endLine})
	}
}

func (f *sourceJumpFlash) start(path string, line int, story bool) {
	*f = sourceJumpFlash{path: path, line: line, generation: f.generation + 1, active: true, story: story}
}

func (f sourceJumpFlash) matches(tab *FileTab) bool {
	return f.active && !f.story && tab.path == f.path && tab.cursorLine == f.line &&
		tab.cursorSide == "" && !tab.cursorOnAnnotation
}

func (f sourceJumpFlash) schedule(previous sourceJumpFlash) tea.Cmd {
	if f.generation == previous.generation || !f.active {
		return nil
	}
	return tea.Tick(600*time.Millisecond, func(time.Time) tea.Msg { return sourceJumpFlashExpiredMsg(f.generation) })
}

// Paint only the visible destination rows and keep existing column highlights.
func (m *AppModel) renderSourceJumpFlash(content string, width int) string {
	flash := m.sourceFlash
	if width <= 0 || !flash.matches(m.tab()) {
		return content
	}
	rows := strings.Split(content, "\n")
	for i, row := range rows {
		y := i + m.contentViewport.YOffset()
		target, ok := m.contentMouseTargetAt(width-1, y)
		if !ok || target.line < flash.line || target.line > max(flash.line, flash.endLine) || target.side != "" || target.annotation || target.passive || target.endOfFile {
			continue
		}
		left := width - 1 - m.contentColumnOffset(width-1, y)
		rows[i] = paintSourceJumpRow(row, left, flash.background())
	}
	return strings.Join(rows, "\n")
}

func (f sourceJumpFlash) background() color.Color {
	pick := lipgloss.LightDark(terminalIsDark)
	if f.outline {
		return pick(lipgloss.Color("#F6C6F1"), lipgloss.Color("#E58BE0"))
	}
	return pick(lipgloss.Color("#F8F9A5"), lipgloss.Color("#F4F66D"))
}

func (m *AppModel) renderStoryJumpFlash(view string) string {
	flash, story := m.sourceFlash, &m.story
	if !flash.active || !flash.story || m.focused != commentPane ||
		story.tab.path != flash.path || story.sourceLine(story.cursor) != flash.line {
		return view
	}
	rows := strings.Split(view, "\n")
	for i, row := range rows {
		y := i + story.viewport.YOffset()
		if y >= len(story.layout.rows) {
			break
		}
		target := story.layout.rows[y]
		if target.line == flash.line && !target.annotation && !target.passive && !target.endOfFile {
			rows[i] = paintSourceJumpRow(row, storyGutterWidth, flash.background())
		}
	}
	return strings.Join(rows, "\n")
}

func paintSourceJumpRow(row string, left int, background color.Color) string {
	if strings.ContainsRune(row, kitty.Placeholder) {
		return row
	}
	lines := uv.NewStyledString(row).Lines(ansi.GraphemeWidth)
	if len(lines) == 0 {
		return row
	}
	columnBackground := sourceJumpColumnStyle().GetBackground()
	cells := lines[0]
	for column := range cells {
		cell := &cells[column]
		if column < left || cell.Width == 0 {
			continue
		}
		fill := cell.Style.Bg
		if isInlineCodeEdge(cell.Content, cell.Style) {
			fill = cell.Style.Fg
		}
		if fill == columnBackground || fill == isearchCurrentStyle.GetBackground() || fill == textSelectionBg.GetBackground() {
			continue
		}
		// A color swatch keeps the color it shows.
		if fillCell(cell, background, true) && cell.Content != markdownColorDot {
			cell.Style.Fg = lipgloss.Black
		}
	}
	return cells.Render()
}
