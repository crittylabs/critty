package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type compactFrontmatter struct {
	end, marker, limit int
	lines              []int
}

type compactFrontmatterViewport struct {
	track mouseRect
	thumb scrollThumb
}

func (t *FileTab) resetFrontmatterScroll() {
	t.frontmatterOffset = 0
	if t.markdown != nil && t.markdown.after != nil && t.markdown.after.frontmatterEnd > 0 {
		delete(t.horizontalOffsets, 1)
	}
}

func (m *AppModel) compactFrontmatter() *compactFrontmatter {
	t := m.tab()
	if t.markdown == nil || t.markdown.after == nil || t.markdown.after.frontmatterEnd == 0 {
		return nil
	}
	source := t.markdown.after
	end, marker := source.frontmatterEnd, source.frontmatterMarker
	limit := 5
	if m.maxFrontmatterLines != nil {
		limit = *m.maxFrontmatterLines
	}
	if limit > 0 {
		limit = max(limit, marker-2)
	}
	cursorInside := m.sourceCursorVisible() && t.cursorSide == "" && t.cursorLine > 1 && t.cursorLine < end ||
		m.frontmatterCursor > 1 && m.frontmatterCursor < end
	searchInside := m.isearch.active && m.isearch.found && m.isearch.match.tab == m.activeTab && m.isearch.match.ref.side == "" && m.isearch.match.ref.line > 1 && m.isearch.match.ref.line < end
	if limit <= 0 || t.markdownSourceView || cursorInside || searchInside || t.markdownSourceAt(1, false) || t.frontmatterChanged(end) {
		t.resetFrontmatterScroll()
		return nil
	}
	// Keep inline review threads visible even when their source is unchanged.
	if t.state != nil {
		for _, comment := range m.visibleThreads(t) {
			ref := commentLocation(t, comment)
			if ref.side == "" && ref.line > 0 && ref.line <= end {
				t.resetFrontmatterScroll()
				return nil
			}
		}
	}
	if end-2 <= limit {
		t.resetFrontmatterScroll()
		return nil
	}
	compact := &compactFrontmatter{end: end, marker: marker, limit: limit}
	for line := 2; line < end; line++ {
		if line != marker {
			compact.lines = append(compact.lines, line)
		}
	}
	compact.limit = min(compact.limit, len(compact.lines))
	return compact
}

func (t *FileTab) frontmatterChanged(end int) bool {
	if t.roundDiff == nil && t.status == "untracked" {
		return true
	}
	for line := 1; line <= end; line++ {
		if t.changedLines[line] {
			return true
		}
	}
	if info := t.displayDiff(); info != nil {
		for line := 1; line <= end; line++ {
			if info.ChangedLines[line] {
				return true
			}
		}
		oldEnd := 0
		if t.markdown.before != nil {
			oldEnd = t.markdown.before.frontmatterEnd
		}
		for after, deleted := range info.DeletedAfter {
			for _, line := range deleted {
				if after < end || line.OldLineNum <= oldEnd {
					return true
				}
			}
		}
	}
	return false
}

// Render an unchanged frontmatter block once, including when it appears as
// shared context in a split diff. All source references retain their line numbers.
func (m *AppModel) appendCompactFrontmatter(b *strings.Builder, layout *renderedContentLayout, block *compactFrontmatter, width int) {
	t := m.tab()
	gutter := layout.gutter
	if width <= gutter+4 {
		width = gutter + 5
	}
	rail := lipgloss.NewStyle().Foreground(mdHrStyle.GetForeground())
	prefix := func(line int) string {
		number := t.renderLineNumber(t.markdownOrigin(line).source)
		return m.sourceRowGutter(line, false, 0, " ", number)
	}
	// The frame occupies the last gutter cell and the rightmost content cell.
	framePrefix := func(line int, edge string) string {
		return ansi.Cut(prefix(line), 0, gutter-1) + rail.Render(edge)
	}
	opening := t.markdownDisplayLine(1, false, t.doc.LineAt(1), nil, m.documentLinkSpans(1, false))
	layout.appendSourceRow(b, prefix(1)+opening, "", contentMouseTarget{line: 1})

	rows := make([]string, len(block.lines))
	naturalWidth := 0
	for i, line := range block.lines {
		rows[i] = t.markdownDisplayLine(line, false, t.doc.LineAt(line), nil, m.documentLinkSpans(line, false))
		naturalWidth = max(naturalWidth, ansi.StringWidth(rows[i]))
	}
	view := horizontalBlockViewport{startLine: 1, endLine: block.end, left: gutter,
		window: horizontalViewport{width: width - gutter - 1, contentWidth: naturalWidth}, preserveFocus: true}
	if view.window.maxOffset() > 0 {
		view.left++
		view.window.width -= 2
	}
	view.window.offset = view.window.clamp(t.horizontalOffsets[1])
	if t.horizontalOffsets != nil {
		t.horizontalOffsets[1] = view.window.offset
	}
	if view.window.maxOffset() > 0 {
		layout.horizontalBlocks = append(layout.horizontalBlocks, view)
	}
	offset := min(max(t.frontmatterOffset, 0), len(rows)-block.limit)
	t.frontmatterOffset = offset
	firstRow := len(layout.rows)
	thumb := newScrollThumb(firstRow, len(rows), block.limit, offset)
	layout.frontmatter = &compactFrontmatterViewport{track: mouseRect{left: width - 1, right: width, top: firstRow, bottom: firstRow + block.limit}, thumb: thumb}
	for i := offset; i < offset+block.limit; i++ {
		line := block.lines[i]
		body := view.window.render(rows[i])
		if view.window.maxOffset() > 0 {
			// The block uses a shared offset, but only rows with clipped
			// text need a continuation indicator in that direction.
			rowView := view
			rowView.window.contentWidth = ansi.StringWidth(rows[i])
			body = rowView.renderWindow(rows[i])
		}
		if block.marker > 0 && line > block.marker {
			foreground := lipgloss.Color("#000000")
			if terminalIsDark {
				foreground = lipgloss.Color("#ffffff")
			}
			body = inlineBackground(lipgloss.NewStyle().Background(tintedBackground(foreground, 9)), body)
		}
		edge := "│"
		if thumb.contains(len(layout.rows)) {
			edge = scrollThumbGlyph
		}
		target := contentMouseTarget{line: line}
		layout.addTextSpan(len(layout.rows), 0, 0, prefix(line)+rows[i], target)
		span := &layout.textSpans[len(layout.textSpans)-1]
		span.left = view.left - view.window.offset
		span.clipLeft, span.clipRight = view.left, view.left+view.window.width
		span.compactFrontmatter = true
		layout.appendBlock(b, framePrefix(line, "│")+body+rail.Render(edge), target)
	}
	footer := fmt.Sprintf(" %d–%d/%d ", offset+1, offset+block.limit, len(rows))
	footer = ansi.Truncate(footer, max(0, width-gutter-3), "")
	middle := width - gutter - 1
	leftArrow, rightArrow := view.scrollEdges()
	if leftArrow == " " {
		leftArrow = "─"
	}
	if rightArrow == " " {
		rightArrow = "─"
	}
	row := rail.Render(leftArrow+strings.Repeat("─", max(0, middle-2-ansi.StringWidth(footer)))) + mdFenceLanguageStyle.Render(footer) + rail.Render(rightArrow+"╯")
	layout.appendBlock(b, framePrefix(block.end, "╰")+row, contentMouseTarget{line: block.end})
}

func (m *AppModel) frontmatterScrollbarAt(mouse tea.Mouse) *scrollbarDrag {
	pick := func(layout renderedContentLayout, x, y int, target scrollTarget) *scrollbarDrag {
		f := layout.frontmatter
		if f == nil || f.thumb.limit == 0 || !f.track.shifted(x, y).contains(mouse) {
			return nil
		}
		return &scrollbarDrag{target: target, modal: m.modal, origin: mouse, thumb: f.thumb.translated(y)}
	}
	left, top, _, bottom := m.contentBounds()
	if mouse.Y >= top && mouse.Y < bottom {
		if p := m.folder.pane; p != nil {
			if d := pick(p.contentLayout, left, top-p.contentViewport.YOffset(), scrollFolderFrontmatter); d != nil {
				return d
			}
		} else if d := pick(m.contentLayout, left, top-m.contentViewport.YOffset(), scrollFrontmatter); d != nil {
			return d
		}
	}
	if m.sidebarView == storyView && m.sidebarVisible() {
		left, top, _, bottom := m.commentBounds()
		if mouse.Y >= top && mouse.Y < bottom {
			return pick(m.story.layout, left+paneHorizontalPadding, top-m.story.viewport.YOffset(), scrollStoryFrontmatter)
		}
	}
	return nil
}
