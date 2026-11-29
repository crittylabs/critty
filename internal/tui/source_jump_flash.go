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
}

type sourceJumpFlashExpiredMsg uint64

func (m *AppModel) startSourceJumpFlash() {
	tab := m.tab()
	m.sourceFlash = sourceJumpFlash{path: tab.path, line: tab.cursorLine,
		generation: m.sourceFlash.generation + 1, active: true}
}

func (f sourceJumpFlash) matches(tab *FileTab) bool {
	return f.active && tab.path == f.path && tab.cursorLine == f.line &&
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
	background := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#F8F9A5"), lipgloss.Color("#F4F66D"))
	columnBackground := sourceJumpColumnStyle().GetBackground()
	for i, row := range rows {
		y := i + m.contentViewport.YOffset()
		target, ok := m.contentMouseTargetAt(width-1, y)
		if !ok || target.line != flash.line || target.side != "" || target.annotation || target.passive || target.endOfFile ||
			strings.ContainsRune(row, kitty.Placeholder) {
			continue
		}
		left := width - 1 - m.contentColumnOffset(width-1, y)
		lines := uv.NewStyledString(row).Lines(ansi.GraphemeWidth)
		if len(lines) == 0 {
			continue
		}
		cells := lines[0]
		for column, cell := range cells {
			if column < left || cell.Width == 0 || cell.Style.Bg == columnBackground ||
				cell.Style.Bg == isearchCurrentStyle.GetBackground() ||
				cell.Style.Bg == textSelectionBg.GetBackground() {
				continue
			}
			cells[column].Style.Fg = lipgloss.Black
			cells[column].Style.Bg = background
		}
		rows[i] = cells.Render()
	}
	return strings.Join(rows, "\n")
}
