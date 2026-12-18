package tui

import (
	"image/color"
	"net/url"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func quoteSourceRanges(tab *FileTab, comment review.Comment) []sourceTextRange {
	if comment.Quote == "" || comment.StartLine <= 0 || commentLocation(tab, comment).line == 0 {
		return nil
	}
	anchor := anchorText(tab, comment.Side, comment.StartLine, comment.EndAt())
	lines := strings.Split(anchor, "\n")
	if len(lines) != comment.EndAt()-comment.StartLine+1 {
		return nil
	}
	start, end, ok := review.QuoteRange(anchor, comment)
	if !ok {
		return nil
	}
	var ranges []sourceTextRange
	offset := 0
	for i, line := range lines {
		first, last := max(0, start-offset), min(len(line), end-offset)
		if first < last {
			ranges = append(ranges, sourceTextRange{
				ref:  lineRef{line: comment.StartLine + i, side: comment.Side},
				text: line, start: first, end: last,
			})
		}
		offset += len(line) + 1
	}
	return ranges
}

func quoteLinkColor() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#995000"), lipgloss.Color("#FFB66B"))
}

func commentNavigationURI(kind, id string) string {
	u := url.URL{Scheme: "critty", Host: kind, RawQuery: url.Values{"id": {id}}.Encode()}
	return u.String()
}

func commentNavigationID(uri, kind string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "critty" || u.Host != kind {
		return ""
	}
	return u.Query().Get("id")
}

func quoteLineLabel(text, id string, link bool) string {
	if !link {
		return commentLineStyle.Foreground(lipgloss.Cyan).Render(text)
	}
	style := commentLineStyle.Foreground(quoteLinkColor()).Underline(true)
	return linkedText(commentNavigationURI("quote", id), style.Render(text))
}

type quoteGutterCell struct{ x, row int }

func (m *AppModel) quoteGutterGlyph() string {
	return m.icons.Glyph(icons.QuoteBacklink, "»")
}

func (layout renderedContentLayout) hasQuoteGutter(x, row int) bool {
	_, ok := layout.quoteGutters[quoteGutterCell{x, row}]
	return ok
}

func (m *AppModel) navigateQuotedSource(id string) bool {
	index, ok := m.commentReferenceTab(id)
	if !ok {
		return false
	}
	tab := &m.tabs[index]
	for _, comment := range tab.state.Comments {
		if comment.ID != id || comment.Drifted {
			continue
		}
		ranges := quoteSourceRanges(tab, comment)
		if len(ranges) == 0 {
			return false
		}
		ref := ranges[0].ref
		m.sourceJump = sourceJumpHighlight{path: tab.path, line: ref.line, side: ref.side, quoteID: id}
		m.focusSourceRef(index, ref, jumpToLine)
		return true
	}
	return false
}

func quoteIDsOnLine(tab *FileTab, ref lineRef) []string {
	if tab.state == nil {
		return nil
	}
	var ids []string
	for _, comment := range tab.state.Comments {
		if comment.Drifted || ref.side != comment.Side || ref.line < comment.StartLine || ref.line > comment.EndAt() {
			continue
		}
		for _, quote := range quoteSourceRanges(tab, comment) {
			if quote.ref == ref {
				ids = append(ids, comment.ID)
				break
			}
		}
	}
	return ids
}

// Underline the quoted source using the mapped text spans. An existing URL
// keeps its mouse action when a quote covers a link.
func (m *AppModel) decorateCommentQuotes(content string, width int, comments []review.Comment, backlinks map[lineRef][]sourceBacklink) string {
	type mappedQuote struct {
		text, id string
		ranges   [][2]int
		focused  bool
	}
	tab := m.tab()
	var byLine map[lineRef][]mappedQuote
	threads := make(map[lineRef][]string)
	for _, comment := range comments {
		if comment.Drifted {
			continue
		}
		for _, span := range quoteSourceRanges(tab, comment) {
			threads[span.ref] = append(threads[span.ref], comment.ID)
			ranges := sourceDisplayRanges(tab, span)
			if len(ranges) == 0 {
				continue
			}
			if byLine == nil {
				byLine = make(map[lineRef][]mappedQuote)
			}
			byLine[span.ref] = append(byLine[span.ref], mappedQuote{
				text: span.text, id: comment.ID,
				ranges: ranges, focused: m.sourceJump.quoteID == comment.ID,
			})
		}
	}
	if len(threads) == 0 && len(backlinks) == 0 {
		return content
	}
	rows := strings.Split(content, "\n")
	painted := make(map[int]*quotedCodeRow)
	foreground := quoteLinkColor()
	focus := sourceJumpColumnStyle()
	rowAt := func(index int) *quotedCodeRow {
		if row := painted[index]; row != nil {
			return row
		}
		lines := uv.NewStyledString(rows[index]).Lines(ansi.GraphemeWidth)
		if len(lines) == 0 {
			return nil
		}
		row := &quotedCodeRow{cells: lines[0], ids: make(map[int][]string)}
		painted[index] = row
		return row
	}
	for _, span := range m.contentLayout.textSpans {
		for _, quote := range byLine[span.ref] {
			if quote.text != span.source {
				continue
			}
			for _, displayRange := range quote.ranges {
				rect := sourceSpanRect(span, displayRange)
				x, y := rect.left, rect.right
				if quote.focused && m.sourceJump.target.bottom == 0 && x < y {
					m.sourceJump.target = rect
				}
				if span.clipRight > 0 {
					x, y = max(x, span.clipLeft), min(y, span.clipRight)
				}
				if x >= y {
					continue
				}
				if row := rowAt(span.row); row != nil {
					row.paintQuoteCells(x, y, quote.id, foreground, focus, quote.focused)
				}
			}
		}
	}
	glyph := m.quoteGutterGlyph()
	gutter := make(map[lineRef]string, len(threads)+len(backlinks))
	for ref, ids := range threads {
		gutter[ref] = quotedThreadsURI(ids)
	}
	for ref := range backlinks {
		gutter[ref] = sourceBacklinksURI(tab.path, ref)
	}
	m.contentLayout.markQuoteGutters(width, gutter, func(x, y int, uri string) bool {
		if row := rowAt(y); row != nil {
			return row.paintQuoteGutter(x, glyph, uri, foreground)
		}
		return false
	})
	for row, code := range painted {
		for cell, ids := range code.ids {
			code.cells[cell].Link.URL = quotedThreadsURI(ids)
		}
		rows[row] = code.cells.Render()
	}
	return strings.Join(rows, "\n")
}

func (layout *renderedContentLayout) markQuoteGutters(width int, links map[lineRef]string, paint func(int, int, string) bool) {
	layout.quoteGutters = make(map[quoteGutterCell]struct{})
	marked := make(map[lineRef]struct{})
	mark := func(x, row int, target contentMouseTarget) {
		if target.annotation || target.passive || target.endOfFile {
			return
		}
		ref := lineRef{line: target.line, side: target.side}
		uri := links[ref]
		if _, ok := marked[ref]; ok || uri == "" {
			return
		}
		if paint(x, row, uri) {
			marked[ref] = struct{}{}
			layout.quoteGutters[quoteGutterCell{x, row}] = struct{}{}
		}
	}
	right := width - 1
	for row, target := range layout.rows {
		if row < len(layout.columns) && layout.columns[row].split > 0 {
			columns := layout.columns[row]
			mark(columns.split-1, row, columns.left)
			mark(right, row, columns.right)
		} else {
			mark(right, row, target)
		}
	}
}

type quotedCodeRow struct {
	cells uv.Line
	ids   map[int][]string
}

func (row *quotedCodeRow) paintQuoteGutter(x int, glyph, uri string, foreground color.Color) bool {
	for i := range row.cells {
		cell := &row.cells[i]
		if x == 0 && cell.Width == 1 && cell.Content == " " && cell.Link.URL == "" {
			cell.Content = glyph
			cell.Link.URL = uri
			cell.Style.Fg = quoteForeground(foreground, cell.Style.Bg)
			return true
		}
		x -= cell.Width
		if x < 0 {
			return false
		}
	}
	for range x {
		row.cells = append(row.cells, uv.Cell{Content: " ", Width: 1})
	}
	cell := uv.Cell{Content: glyph, Width: 1}
	cell.Link.URL = uri
	cell.Style.Fg = quoteForeground(foreground, nil)
	row.cells = append(row.cells, cell)
	return true
}

func quoteForeground(foreground, background color.Color) color.Color {
	if background == nil {
		background = terminalBackground
	}
	return readableDiffForeground(foreground, background)
}

func (row *quotedCodeRow) paintQuoteCells(start, end int, id string, foreground color.Color, focus lipgloss.Style, focused bool) {
	column := 0
	for i := range row.cells {
		cell := &row.cells[i]
		if column >= end {
			break
		}
		column += cell.Width
		if cell.Width == 0 || column <= start {
			continue
		}
		if cell.Link.URL == "" && !slices.Contains(row.ids[i], id) {
			row.ids[i] = append(row.ids[i], id)
		}
		cell.Style.Underline = uv.UnderlineSingle
		if isInlineCodeEdge(cell.Content, cell.Style) {
			if focused {
				cell.Style.Fg, cell.Style.Bg = focus.GetBackground(), nil
			}
			continue
		}
		if focused {
			cell.Style.Fg, cell.Style.Bg = focus.GetForeground(), focus.GetBackground()
			continue
		}
		if cell.Style.Bg != focus.GetBackground() {
			cell.Style.Fg = quoteForeground(foreground, cell.Style.Bg)
		}
	}
}
