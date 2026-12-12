package tui

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"
	"github.com/crittylabs/critty/v3/internal/document"
	"github.com/crittylabs/critty/v3/internal/icons"
)

const (
	expandUp    = "context-up"
	expandDown  = "context-down"
	contextStep = 20
)

func contextSide(side string) bool { return side == expandUp || side == expandDown }

func (m *AppModel) revisionContext() context.Context {
	if m.reload.context != nil {
		return m.reload.context
	}
	return context.Background()
}

func (m *AppModel) openRevisionFile(t *FileTab) tea.Cmd {
	path, line := t.path, max(1, t.cursorLine)
	before := t.cursorSide == "old" || t.isDeleted
	if before && t.oldPath != "" {
		path = t.oldPath
	}
	if t.textconv.Command != "" || t.isBinary {
		line = 0
	}
	source, ctx := *m.revisionFiles, m.revisionContext()
	return func() tea.Msg {
		file, cleanup, err := source.Checkout(ctx, path, before)
		if err != nil {
			return sourceEditorReadyMsg{err: err}
		}
		return prepareSourceEditor(file, line, cleanup)
	}
}

func (m *AppModel) viewRevisionPath(path string, line int, before bool) tea.Cmd {
	source, ctx := *m.revisionFiles, m.revisionContext()
	return func() tea.Msg {
		binary, err := os.Executable()
		if err != nil {
			return sourceEditorReadyMsg{err: err}
		}
		file, cleanup, err := source.Checkout(ctx, path, before)
		if err != nil {
			return sourceEditorReadyMsg{err: err}
		}
		cmd := exec.Command(binary, "view", "--focus", fmt.Sprintf("%s:%d", file, max(1, line)), "--", file)
		return sourceEditorReadyMsg{cmd: cmd, cleanup: cleanup}
	}
}

type expandedContextMsg struct {
	previous *document.Document
	document *document.Document
	action   lineRef
	err      error
}

func (m *AppModel) expandContext(action lineRef) tea.Cmd {
	t := m.tab()
	if t.viewPage != nil {
		if action != (lineRef{side: expandDown, line: t.viewMoreLine()}) {
			return nil
		}
		t.cursorLine, t.cursorSide = action.line, action.side
		cmd := m.loadMoreViewFile(nil)
		m.rebuildContent()
		return cmd
	}
	source, ctx := *m.revisionFiles, m.revisionContext()
	path, previous, full := t.path, t.doc, t.revisionDocument
	return func() tea.Msg {
		msg := expandedContextMsg{previous: previous, action: action, document: full}
		if full != nil {
			return msg
		}
		file, cleanup, err := source.Checkout(ctx, path, false)
		if err != nil {
			msg.err = err
			return msg
		}
		defer cleanup()
		msg.document, msg.err = document.Load(file)
		if msg.err == nil {
			msg.document.Path = path
		}
		return msg
	}
}

func (m *AppModel) finishContext(msg expandedContextMsg) tea.Cmd {
	t := m.tab()
	if t.doc != msg.previous {
		return nil
	}
	if msg.err != nil {
		return m.reportLocationError(msg.err.Error())
	}
	action := msg.action
	gap, visible := m.contentRenderedRange(action.side, action.line, action.line)
	screenRow := gap.start - m.contentViewport.YOffset()
	t.revisionDocument = msg.document
	first, last := action.line, action.line
	count := msg.document.SourceLineCount()
	if action.side == expandUp {
		for last < t.doc.LineCount() && !t.doc.HasLine(last+1) {
			last++
		}
		last = min(last, count)
		first = max(first, last-contextStep+1)
	} else {
		for last < min(count, first+contextStep-1) && !t.doc.HasLine(last+1) {
			last++
		}
		last = min(last, count)
	}
	known := maps.Clone(t.doc.Known)
	for n := first; n <= last; n++ {
		known[n] = true
	}
	if len(known) >= count {
		t.doc = msg.document
	} else {
		lines := make([]string, min(count, max(last, t.doc.LineCount())))
		for n := range known {
			if n <= len(lines) {
				lines[n-1] = msg.document.LineAt(n)
			}
		}
		t.doc = document.FromContent(t.path, []byte(strings.Join(lines, "\n")))
		t.doc.Known = known
	}
	t.cursorLine, t.cursorSide = min(first, max(1, count)), ""
	if action.side == expandUp {
		t.cursorLine = max(1, last)
	}
	t.cursorOnAnnotation, t.cursorOnForm = false, false
	t.markdown = nil
	t.contextPadding = 0
	t.resetHighlightCache()
	t.ensureHighlightCache()
	m.rebuildContent()
	if anchor, ok := m.contentRenderedRange("", t.cursorLine, t.cursorLine); ok && visible {
		row := anchor.start
		if action.side == expandUp {
			row = anchor.end - 1
		}
		offset := max(0, row-screenRow)
		// A short remaining diff may need blank rows below it to keep
		// the chosen hunk anchored even when the viewport is very tall.
		if missing := offset + m.contentViewport.Height() - m.contentViewport.TotalLineCount(); offset > 0 && missing > 0 {
			t.contextPadding = missing
			m.contentViewport.SetContent(m.contentViewport.GetContent() + strings.Repeat("\n", missing))
		}
		m.contentViewport.SetYOffset(offset)
	} else {
		m.scrollToCursor()
	}
	return nil
}

func (m *AppModel) expandableContext(t *FileTab) bool {
	return m.revisionFiles != nil && t.doc != nil && t.doc.Known != nil && !t.isDeleted
}

// contextActions returns the controls in screen order.  The upper hunk
// extends downward, then the lower hunk extends upward.
func (m *AppModel) contextActions(t *FileTab, line int) []lineRef {
	if t.viewPage != nil && line == t.viewMoreLine() {
		return []lineRef{{side: expandDown, line: line}}
	}
	if !m.expandableContext(t) {
		return nil
	}
	trailing := line > t.doc.LineCount()
	if trailing && t.revisionDocument != nil && line > t.revisionDocument.SourceLineCount() {
		return nil
	}
	var actions []lineRef
	if line > 1 || trailing {
		actions = append(actions, lineRef{side: expandDown, line: line})
	}
	if !trailing {
		actions = append(actions, lineRef{side: expandUp, line: line})
	}
	return actions
}

// contextRow represents both buttons as one vertical navigation stop.
func (m *AppModel) contextRow(t *FileTab, line int) []lineRef {
	actions := m.contextActions(t, line)
	if len(actions) == 2 && (t.cursorLine > line || t.cursorLine == line && t.cursorSide == expandUp) {
		return actions[1:]
	}
	return actions[:min(1, len(actions))]
}

type contextButton struct {
	mouseRect
	action lineRef
}

type gapColors struct{ text, buttonBG, focusBG, focusFG string }

func gapColorScheme(dark bool) gapColors {
	if dark {
		return gapColors{"#91B7B0", "#293C38", "#93CCC1", "#16332E"}
	}
	return gapColors{"#41655E", "#DFEBE7", "#35665C", "#F0FBF7"}
}

func formatGap(width int, symbols icons.Set, label, focus string, down, up bool, colors gapColors) (string, []contextButton) {
	style := func(value string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(value)) }
	downIcon, upIcon := symbols.Glyph(icons.ExpandDown, "↧"), symbols.Glyph(icons.ExpandUp, "↥")
	// The arrow and its two half-block caps each occupy one terminal cell.
	const slot = 3
	middle := ""
	if room := width - 2*slot; room >= 2 {
		middle = " " + ansi.Truncate(label, room-2, "") + " "
	}
	left := max(0, (width-2*slot-ansi.StringWidth(middle))/2)
	var buttons []contextButton
	button := func(icon, side string, show bool, start int) string {
		if !show {
			return strings.Repeat(" ", slot)
		}
		fg, bg := colors.text, colors.buttonBG
		if focus == side {
			fg, bg = colors.focusFG, colors.focusBG
		}
		capStyle := style(bg)
		arrowStyle := style(fg).Background(lipgloss.Color(bg))
		buttons = append(buttons, contextButton{mouseRect: mouseRect{left: start, right: min(width, start+slot)}, action: lineRef{side: side}})
		return capStyle.Render(icons.Plain.Edge(icons.PillLeft)) + arrowStyle.Render(icon) + capStyle.Render(icons.Plain.Edge(icons.PillRight))
	}
	l := button(downIcon, expandDown, down, left)
	r := button(upIcon, expandUp, up, left+slot+ansi.StringWidth(middle))
	row := strings.Repeat(" ", left) + l + style(colors.text).Render(middle) + r
	return ansi.Truncate(row, width, ""), buttons
}

func (m *AppModel) renderContextGap(layout *renderedContentLayout, b *strings.Builder, text string, line, width int) {
	t := m.tab()
	if !m.expandableContext(t) {
		layout.appendBlock(b, text, contentMouseTarget{})
		return
	}
	actions := m.contextActions(t, line)
	if len(actions) == 0 {
		return
	}
	count := -1
	if line <= t.doc.LineCount() {
		end := line
		for end <= t.doc.LineCount() && !t.doc.HasLine(end) {
			end++
		}
		if end <= t.doc.LineCount() {
			count = end - line
		}
	} else if t.revisionDocument != nil {
		count = t.revisionDocument.SourceLineCount() - line + 1
	}
	label := "Unchanged lines continue"
	if count == 1 {
		label = "1 unchanged line"
	} else if count >= 0 {
		label = fmt.Sprintf("%d unchanged lines", count)
	}
	m.renderExpandableGap(layout, b, label, line, width, actions)
}

func (m *AppModel) renderExpandableGap(layout *renderedContentLayout, b *strings.Builder, label string, line, width int, actions []lineRef) {
	t := m.tab()
	focus := ""
	if m.focused == contentPane && t.cursorLine == line && contextSide(t.cursorSide) {
		focus = t.cursorSide
	}
	row, buttons := formatGap(width, m.icons, label, focus, actions[0].side == expandDown, actions[len(actions)-1].side == expandUp, gapColorScheme(terminalIsDark))
	for _, button := range buttons {
		button.top = len(layout.rows)
		button.bottom = button.top + 1
		button.action.line = line
		layout.contextButtons = append(layout.contextButtons, button)
	}
	layout.appendBlock(b, row, contentMouseTarget{line: line, side: m.contextRow(t, line)[0].side})
}
