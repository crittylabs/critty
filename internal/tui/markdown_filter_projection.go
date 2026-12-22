package tui

import (
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
)

// A block's displayed rows share the opening fence's source position and
// have distinct offsets within the block for navigation and refresh.
type markdownLineOrigin struct {
	source  int
	closing int
	offset  int
}

type markdownFilterProjection struct {
	doc     *document.Document
	origins []markdownLineOrigin // indexed by displayed line minus one
	display []int                // indexed by original source line minus one
	splits  []int                // parse each expansion as independent Markdown
}

func (s *markdownFilterState) project() *markdownFilterProjection {
	if len(s.raw) == 0 {
		return nil
	}
	source := s.source.Lines
	next := &markdownFilterProjection{display: make([]int, len(source))}
	lines := make([]string, 0, len(source))
	start := 0
	appendOriginal := func(end int) {
		for i := start; i < end; i++ {
			next.display[i] = len(lines) + 1
			lines = append(lines, source[i])
			next.origins = append(next.origins, markdownLineOrigin{source: i + 1})
		}
	}
	for _, fence := range s.fences {
		result, ok := s.raw[fence.line]
		if !ok {
			continue
		}
		appendOriginal(fence.line - 1)
		next.splits = append(next.splits, len(lines))
		rows := strings.Split(strings.ReplaceAll(result, "\r\n", "\n"), "\n")
		if len(rows) == 1 {
			rows = append(rows, "")
		}
		for i := fence.line - 1; i < fence.closing; i++ {
			next.display[i] = len(lines) + 1 + min(i-(fence.line-1), len(rows)-1)
		}
		for i, row := range rows {
			lines = append(lines, row)
			next.origins = append(next.origins, markdownLineOrigin{source: fence.line, closing: fence.closing, offset: i})
		}
		next.splits = append(next.splits, len(lines))
		start = fence.closing
	}
	appendOriginal(len(source))
	if s.split > 0 {
		next.splits = append(next.splits, next.display[s.split]-1)
	}
	next.doc = document.FromContent(s.source.Path, []byte(strings.Join(lines, "\n")))
	next.doc.LineEnding = s.source.LineEnding
	return next
}

func (t *FileTab) originalMarkdownDocument() *document.Document {
	if t.markdownProjection != nil {
		return t.markdownFilterState.source
	}
	return t.doc
}

func (t *FileTab) markdownOrigin(line int) markdownLineOrigin {
	if p := t.markdownProjection; p != nil && line > 0 && line <= len(p.origins) {
		return p.origins[line-1]
	}
	return markdownLineOrigin{source: line}
}

func (t *FileTab) markdownDisplayLineAt(origin markdownLineOrigin) int {
	p := t.markdownProjection
	if p == nil || origin.source < 1 || origin.source > len(p.display) {
		return origin.source
	}
	line := p.display[origin.source-1]
	if origin.closing > 0 {
		for step := 0; step < origin.offset && line < len(p.origins) && p.origins[line].source == origin.source; step++ {
			line++
		}
	}
	return line
}

func (t *FileTab) desiredMarkdownProjection() *markdownFilterProjection {
	if t.markdownSourceView || t.markdownFilterState == nil {
		return nil
	}
	return t.markdownFilterState.projection
}

func (t *FileTab) needsMarkdownProjection() bool {
	return t.markdownProjection != t.desiredMarkdownProjection()
}

func (t *FileTab) syncMarkdownProjection() {
	origin := t.markdownOrigin(t.cursorLine)
	t.markdownProjection = t.desiredMarkdownProjection()
	t.doc = t.markdownFilterState.source
	if t.markdownProjection != nil {
		t.doc = t.markdownProjection.doc
	}
	t.cursorLine = t.markdownDisplayLineAt(origin)
	t.markdownLineOverride = lineRef{}
	t.markdown = nil
	t.markdownImagesPending, t.previewBlocked = false, false
	t.ensureMarkdownCache()
}

// Use visual order so sorting, folding and wrapping cannot split the
// bracket or displace the source number from the center.
func (m *AppModel) bracketMarkdownProjection(content string) string {
	tab := m.tab()
	if tab.markdownProjection == nil {
		return content
	}
	layout := &m.contentLayout
	rows := strings.Split(content, "\n")
	for start := 0; start < len(layout.rows); {
		origin := tab.markdownOrigin(layout.rows[start].line)
		if origin.closing == 0 {
			start++
			continue
		}
		end := start + 1
		for end < len(layout.rows) && tab.markdownOrigin(layout.rows[end].line).source == origin.source {
			end++
		}
		for i := start; i < end; i++ {
			gutter := m.previewBracketGutter(i-start, end-start)
			if gutter == "" {
				if m.hideLineNumbers {
					gutter = lineNumStyle.Width(m.sourceMarkerWidth()).Render("⎜")
				} else {
					gutter = m.sourceLinePrefix(" ", tab.renderLineNumber(origin.closing))
				}
			}
			rows[i] = gutter + ansi.Cut(rows[i], layout.gutter, ansi.StringWidth(rows[i]))
		}
		start = end
	}
	return strings.Join(rows, "\n")
}

func (t *FileTab) markdownSelectionBounds(line int) (int, int) {
	p := t.markdownProjection
	i := sort.SearchInts(p.splits, line)
	first, last := 1, p.doc.SourceLineCount()
	if i > 0 {
		first = p.splits[i-1] + 1
	}
	if i < len(p.splits) {
		last = p.splits[i]
	}
	return first, min(last, p.doc.SourceLineCount())
}

func (m *AppModel) shadeMarkdownProjection(content string, width int) string {
	tab := m.tab()
	if tab.markdownProjection == nil {
		return content
	}
	color := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#EDF4FF"), lipgloss.Color("#1E3047"))
	style := lipgloss.NewStyle().Background(color)
	rows := strings.Split(content, "\n")
	left := m.contentLayout.gutter
	for i, target := range m.contentLayout.rows {
		if tab.markdownOrigin(target.line).closing == 0 || m.sourceCursorVisible() && target.line == tab.cursorLine {
			continue
		}
		row := rows[i]
		rows[i] = ansi.Cut(row, 0, left) + fillSourceBackground(ansi.Cut(row, left, ansi.StringWidth(row)), width-left, &style)
	}
	return strings.Join(rows, "\n")
}
