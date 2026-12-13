package tui

import (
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
	generation uint64
	active     bool
	story      bool
}

type sourceJumpFlashExpiredMsg uint64

func (m *AppModel) startSourceJumpFlash() {
	tab := m.tab()
	m.sourceFlash.start(tab.path, tab.cursorLine, false)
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
		if !ok || target.line != flash.line || target.side != "" || target.annotation || target.passive || target.endOfFile {
			continue
		}
		left := width - 1 - m.contentColumnOffset(width-1, y)
		rows[i] = paintSourceJumpRow(row, left)
	}
	return strings.Join(rows, "\n")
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
			rows[i] = paintSourceJumpRow(row, storyGutterWidth)
		}
	}
	return strings.Join(rows, "\n")
}

func paintSourceJumpRow(row string, left int) string {
	if strings.ContainsRune(row, kitty.Placeholder) {
		return row
	}
	lines := uv.NewStyledString(row).Lines(ansi.GraphemeWidth)
	if len(lines) == 0 {
		return row
	}
	background := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#F8F9A5"), lipgloss.Color("#F4F66D"))
	columnBackground := sourceJumpColumnStyle().GetBackground()
	cells := lines[0]
	for column, cell := range cells {
		if column < left || cell.Width == 0 {
			continue
		}
		edge := isInlineCodeEdge(cell.Content, cell.Style)
		fill := cell.Style.Bg
		if edge {
			fill = cell.Style.Fg
		}
		if fill == columnBackground || fill == isearchCurrentStyle.GetBackground() || fill == textSelectionBg.GetBackground() {
			continue
		}
		if edge {
			cells[column].Style.Fg, cells[column].Style.Bg = background, nil
		} else {
			cells[column].Style.Fg, cells[column].Style.Bg = lipgloss.Black, background
		}
	}
	return cells.Render()
}
