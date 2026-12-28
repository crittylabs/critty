package tui

import (
	"image"
	"image/draw"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

func sourceLineBackground(current, selected bool) *lipgloss.Style {
	switch {
	case current:
		style := lipgloss.NewStyle().Background(buttonBackground)
		return &style
	case selected:
		return &selectedLineBg
	default:
		return nil
	}
}

func (m *AppModel) setRenderedSourceContent(content string, width int, groups map[lineRef][]string) {
	layout := &m.contentLayout
	content = m.decorateCommentMarkers(content, layout, groups)
	if m.canRepaintCodeCursor() {
		layout.codeCursorBase, layout.codeCursorWidth = content, width
		layout.codeCursorRef = lineRef{line: m.tab().cursorLine, side: m.tab().cursorSide}
	}
	if m.textSelection.dragging {
		layout.selectionBase, layout.selectionWidth = content, width
	}
	m.renderSourceDecorations(m.decorateTextSelection(content), width)
}

// Plain unified code has stable source rows while the line cursor moves.
// Everything that can change the rows or their decorations uses a full rebuild.
func (m *AppModel) canRepaintCodeCursor() bool {
	t := m.tab()
	return t.isCode && !t.isMarkdown && !t.hasSymlink() && t.attachment == nil && t.doc != nil && t.doc.Known == nil &&
		!m.alternateDiff(t) && !m.splitPatchDocument(t) && t.state != nil && len(t.state.Comments) == 0 &&
		len(m.formRows[t.path]) == 0 && !t.selecting && !m.hasTextSelection() && !m.isearch.active && m.isearch.re == nil &&
		m.sourceJump.path == "" && !m.sourceFlash.active && m.hoveredCommentAdd == nil && m.sourceCursorVisible() && !t.cursorOnForm
}

func (m *AppModel) repaintCodeCursor() bool {
	layout := &m.contentLayout
	if layout.codeCursorBase == "" || !m.canRepaintCodeCursor() || layout.gutter != m.sourceGutterWidth() {
		return false
	}
	t := m.tab()
	current := lineRef{line: t.cursorLine, side: t.cursorSide}
	previous := layout.codeCursorRef
	if current == previous {
		return true
	}
	rowFor := func(ref lineRef) (int, bool) {
		ranges := layout.lineRanges
		if ref.side == "old" {
			ranges = layout.oldRanges
		}
		r, ok := ranges[ref.line]
		if !ok || r.start >= len(layout.rows) {
			return 0, false
		}
		target := layout.rows[r.start]
		return r.start, target.line == ref.line && target.side == ref.side && !target.endOfFile && !target.annotation && !target.passive && !contextSide(target.side)
	}
	oldRow, oldOK := rowFor(previous)
	newRow, newOK := rowFor(current)
	if !oldOK || !newOK {
		return false
	}
	rows := strings.Split(layout.codeCursorBase, "\n")
	if !m.hideLineNumbers {
		markers := renderGutterMarkers(m.icons)
		gutter := func(ref lineRef, focused bool) string {
			marker, number := " ", t.renderLineNumber(ref.line)
			if ref.side == "old" {
				marker, number = markers.deleted, diffDeletedLineNum.Render(strconv.Itoa(ref.line))
			} else if t.changedLines[ref.line] {
				marker = markers.added
			}
			if focused {
				number = cursorLineNumStyle.Render(strconv.Itoa(ref.line))
			}
			return m.sourceRowGutter(ref.line, ref.side == "old", 0, marker, number)
		}
		rows[oldRow] = gutter(previous, false) + ansi.Cut(rows[oldRow], layout.gutter, ansi.StringWidth(rows[oldRow]))
		rows[newRow] = gutter(current, true) + ansi.Cut(rows[newRow], layout.gutter, ansi.StringWidth(rows[newRow]))
	}
	layout.codeCursorBase, layout.codeCursorRef = strings.Join(rows, "\n"), current
	if !m.embedded {
		m.syncOutline()
	}
	m.renderSourceDecorations(layout.codeCursorBase, layout.codeCursorWidth)
	return true
}

func (m *AppModel) renderSourceDecorations(content string, width int) {
	layout := &m.contentLayout
	layout.codeCopyButtons = nil
	content = m.bracketMarkdownProjection(content)
	content = m.highlightSourceRows(content, layout, width)
	content = m.shadeMarkdownHeadings(content, layout, width)
	content = m.shadeMarkdownCodeBlocks(content, layout, width)
	content = m.shadeMarkdownProjection(content, width)
	content = m.decorateMarkdownFences(content, width)
	content = m.decorateMarkdownPanels(content, width)
	content = m.decorateSourceJump(content)
	if tab := m.tab(); tab.state != nil {
		content = m.decorateCommentQuotes(content, width, tab.state.Comments, m.explicitBacklinks(tab))
	}
	m.contentViewport.SetContent(content + strings.Repeat("\n", m.tab().contextPadding))
}

// noFinalNewline identifies the last text line when no newline follows it.
func (t *FileTab) noFinalNewline(line int, before bool) bool {
	if line <= 0 {
		return false
	}
	diff := t.displayDiff()
	if before {
		return diff != nil && diff.OldNoFinalNewline == line
	}
	if t.doc.Known != nil {
		return diff != nil && diff.NewNoFinalNewline == line
	}
	return line == t.doc.SourceLineCount() && !strings.HasSuffix(t.doc.Content, "\n")
}

// Place the marker after measuring the source so it has no selectable span.
func decorateEndOfFile(content string, row, gutter, width int, marker string) string {
	if row < 0 {
		return content
	}
	rows := strings.Split(content, "\n")
	rowWidth := ansi.StringWidth(rows[row])
	if max(gutter, rowWidth)+ansi.StringWidth(marker) > width {
		return content
	}
	rows[row] += strings.Repeat(" ", max(0, gutter-rowWidth)) + endOfFileStyle.Render(marker)
	return strings.Join(rows, "\n")
}

func markSourceWrap(row string, width int) string {
	if ansi.StringWidth(row) >= width {
		return row
	}
	return row + endOfFileStyle.Render("↩")
}

func (t *FileTab) sourceRowContinues(line int, before bool, row, count int) bool {
	parsed := t.markdownParsedLine(line, before)
	return row+1 < count && (parsed == nil || parsed.previewTokens == nil)
}

func (m *AppModel) sourceCursorVisible() bool {
	return m.focused == contentPane && !m.viewedFocused && !m.tab().cursorOnAnnotation
}

func (m *AppModel) sourceRowHighlights() func(contentMouseTarget) (*lipgloss.Style, bool) {
	t := m.tab()
	showCursor := m.sourceCursorVisible()
	if !showCursor && !t.selecting {
		return nil
	}
	selectedLine := m.selectedLineAt()
	return func(target contentMouseTarget) (*lipgloss.Style, bool) {
		if target.line <= 0 || target.annotation || target.passive || target.tableRule || contextSide(target.side) {
			return nil, false
		}
		current := showCursor && t.sourceCursorOn(lineRef{line: target.line, side: target.side})
		if current && target.side == "" && m.tableFocusOnLine(t, target.line) {
			current = false
		}
		if target.endOfFile {
			return sourceLineBackground(current, false), false
		}
		selected := selectedLine(target.line, target.side)
		return sourceLineBackground(current, selected), selected
	}
}

// Paint after recording text spans so the padding never becomes source text.
// Existing syntax, diff and search backgrounds remain visible.
func (m *AppModel) highlightSourceRows(content string, layout *renderedContentLayout, width int) string {
	highlightAt := m.sourceRowHighlights()
	button := m.hoveredCommentAdd
	if button != nil {
		if _, ok := m.commentAddAt(button.X, button.Y); !ok {
			button = nil
		}
	}
	if highlightAt == nil && button == nil {
		return content
	}
	rows := strings.Split(content, "\n")
	if button != nil {
		glyph := commentAddStyle.Render(m.icons.Glyph(icons.AddComment, "⊞"))
		row := rows[button.Y]
		if m.hideLineNumbers && layout.gutter == 2 {
			// Replace the whole bubble when the add button occupies its second cell.
			rows[button.Y] = ansi.Cut(row, 0, button.X-1) + " " + glyph + ansi.Cut(row, button.X+1, ansi.StringWidth(row))
		} else {
			rows[button.Y] = replaceSourceCell(row, button.X, glyph)
		}
	}
	if highlightAt == nil {
		return strings.Join(rows, "\n")
	}
	divider := sourceSelectionDivider()
	tab := m.tab()
	before := tab.cursorSide == "old"
	// Form labels already apply their own focused code palette.
	focusedDiffCursor := tab.hasSymlink() && tab.displayDiff() != nil || tab.isMarkdown && !tab.markdownSourceAt(tab.cursorLine, before) &&
		(tab.displayDiff() != nil || m.formRows[tab.path][tab.cursorLine].item == nil && tab.markdownParsedLine(tab.cursorLine, before).hasInlineCode())
	paint := func(row string, width int, style *lipgloss.Style, selected bool, x, y int, target contentMouseTarget) string {
		hasButton := button != nil && button.Y == y && button.X == x+layout.gutter-1
		if selected && !m.hideLineNumbers && !hasButton {
			row = replaceSourceCell(row, layout.gutter-1, divider)
		}
		// Preserve the compact edge of a horizontally scrolled formula.
		if parsed := tab.markdownParsedLine(target.line, target.side == "old"); parsed != nil && parsed.previewScroll != nil && parsed.previewScroll.compactEdges {
			width = min(width, ansi.StringWidth(row))
		}
		if focusedDiffCursor && style != nil && style.GetBackground() == buttonBackground {
			return fillMarkdownCursor(row, width)
		}
		return fillSourceBackground(row, width, style)
	}
	for i, target := range layout.rows {
		if i < len(layout.columns) && layout.columns[i].split > 0 {
			columns := layout.columns[i]
			left, leftSelected := highlightAt(columns.left)
			right, rightSelected := highlightAt(columns.right)
			if left != nil || right != nil {
				row := rows[i]
				rightStart := columns.split + 3
				rows[i] = paint(ansi.Cut(row, 0, columns.split), columns.split, left, leftSelected, 0, i, columns.left) +
					ansi.Cut(row, columns.split, rightStart) +
					paint(ansi.Cut(row, rightStart, width), width-rightStart, right, rightSelected, rightStart, i, columns.right) +
					ansi.Cut(row, width, ansi.StringWidth(row))
			}
		} else if style, selected := highlightAt(target); style != nil {
			row := rows[i]
			rows[i] = paint(ansi.Cut(row, 0, width), width, style, selected, 0, i, target) +
				ansi.Cut(row, width, ansi.StringWidth(row))
		}
	}
	return strings.Join(rows, "\n")
}

func sourceSelectionDivider() string {
	return lipgloss.NewStyle().Foreground(commentFocusedBorderColor).Render("┃")
}

func replaceSourceCell(row string, column int, replacement string) string {
	return ansi.Cut(row, 0, column) + replacement + ansi.Cut(row, column+1, ansi.StringWidth(row))
}

// Wrapping limits the text without moving the pane edges or the comment rail.
func (m *AppModel) wrappingViewportWidth() int {
	width := m.contentViewport.Width()
	gutter := m.sourceGutterWidth() + 1
	if m.maxWrapWidth > 0 && m.maxWrapWidth < width-gutter {
		return m.maxWrapWidth + gutter
	}
	return width
}

func (m AppModel) wrappingContentWidth(width int) int {
	return width - (m.contentViewport.Width() - m.wrappingViewportWidth())
}

func fillSourceBackground(content string, width int, style *lipgloss.Style) string {
	if style == nil {
		return content
	}
	padding := strings.Repeat(" ", max(0, width-ansi.StringWidth(content)))
	return inlineBackground(*style, content+padding)
}

func (line *markdownLine) displayTokens() []markdownToken {
	if line.previewTokens != nil {
		return line.previewTokens
	}
	return line.tokens
}

func (m *AppModel) markdownPreviewSize(ref markdownImage, img *inlineImage) (int, int) {
	if ref.renderBody == "" {
		if ref.size.X == 0 {
			return m.markdownImageSize(img)
		}
		cell := m.images.cell
		if !cell.known() {
			cell = nominalCell
		}
		width := m.wrappingViewportWidth() - m.sourceGutterWidth()
		if m.alternateDiff(m.tab()) {
			left, right := splitDiffWidth(m.wrappingContentWidth(m.diffContentWidth()))
			width = right - m.sourceGutterWidth()
			if ref.before {
				width = left - m.sourceGutterWidth()
			}
		}
		cols := min(40, width-4, (ref.size.X-1)/cell.width+1)
		rows := min(16, max(5, m.contentViewport.Height())-3)
		if ref.size.Y > 0 {
			rows = min(rows, (ref.size.Y-1)/cell.height+1)
		}
		return img.fitAspect(cols, rows, cell)
	}
	wrapWidth := m.wrappingViewportWidth()
	width := max(1, wrapWidth-m.sourceGutterWidth()-1)
	if m.alternateDiff(m.tab()) {
		width = max(1, (wrapWidth-3)/2-m.sourceGutterWidth()-1)
	}
	if ref.renderKind == renderedMermaid {
		return img.fit(width, max(5, m.contentViewport.Height()-2), m.images.cell)
	}
	if ref.renderBelow {
		side := ""
		previewWidth := m.wrappingContentWidth(m.diffContentWidth())
		if ref.before {
			side = "old"
		}
		if m.alternateDiff(m.tab()) {
			left, right := splitDiffWidth(previewWidth)
			previewWidth = right
			if ref.before {
				previewWidth = left
			}
		}
		_, left := m.markdownFencePreviewEdge(lineRef{side: side, line: ref.line})
		return img.mathFit(max(1, previewWidth-left-4), min(19, max(5, m.contentViewport.Height())), m.images.cell)
	}
	if ref.renderInline {
		return img.mathFit(width, 5, m.images.cell)
	}
	if m.tab().doc != nil && !ref.before {
		cols, rows := img.mathNativeCells(m.images.cell)
		return min(cols, maxPlaceholderCells), min(rows, maxPlaceholderCells)
	}
	return img.mathFit(width, min(19, max(5, m.contentViewport.Height())), m.images.cell)
}

func (m *AppModel) pendingMarkdownPreviewSize(ref markdownImage) (int, int) {
	if ref.info.Width <= 0 || ref.info.Height <= 0 {
		return ref.columns, ref.rows
	}
	size := image.Pt(ref.info.Width, ref.info.Height)
	if ref.renderBody != "" && ref.renderKind == renderedMath {
		size = mathCanvasSize(size, m.images.cell, ref.renderInline)
	}
	return m.markdownPreviewSize(ref, &inlineImage{width: size.X, height: size.Y})
}

// A 32-pixel math em occupies two thirds of a text line.
const mathLineHeight = 48

func mathCell(cell cellSize) cellSize {
	if !cell.known() {
		return cellSize{width: 24, height: mathLineHeight}
	}
	return cell
}

// Keep the terminal aspect ratio exact.  Rounding a reference cell's width
// makes long formulas and their placement rectangles diverge, adding margins.
func (img inlineImage) mathGeometry(cell cellSize) (inlineImage, cellSize) {
	cell = mathCell(cell)
	img.width *= cell.height
	img.height *= cell.height
	return img, cellSize{width: mathLineHeight * cell.width, height: mathLineHeight * cell.height}
}

func (img inlineImage) mathNativeCells(cell cellSize) (int, int) {
	img, grid := img.mathGeometry(cell)
	return img.nativeCells(grid)
}

func (img inlineImage) mathFit(width, height int, cell cellSize) (int, int) {
	img, grid := img.mathGeometry(cell)
	cols, rows := img.nativeCells(grid)
	if cols <= width && rows <= height {
		return cols, rows
	}
	return img.fit(width, height, grid)
}

// An odd number of complete cell rows gives inline math a center text row.
// Center the pixels too, so a fraction does not sit half a row below prose.
func centerMath(img image.Image, cell cellSize, inline bool) image.Image {
	bounds := img.Bounds()
	size := mathCanvasSize(bounds.Size(), cell, inline)
	canvas := image.NewNRGBA(image.Rectangle{Max: size})
	offset := image.Pt((size.X-bounds.Dx())/2, (size.Y-bounds.Dy())/2)
	draw.Draw(canvas, bounds.Sub(bounds.Min).Add(offset), img, bounds.Min, draw.Src)
	return canvas
}

func mathCanvasSize(size image.Point, cell cellSize, inline bool) image.Point {
	cell = mathCell(cell)
	geometry := inlineImage{width: size.X, height: size.Y}
	cols, rows := geometry.mathNativeCells(cell)
	if inline {
		rows |= 1
	}
	return image.Pt(cols*mathLineHeight*cell.width/cell.height, rows*mathLineHeight)
}

type previewDisplaySpan struct {
	start, end int
	token      markdownToken
	offset     int
}

type previewDisplayBand struct{ start, height int }

func (m *AppModel) sourceRowGutter(line int, before bool, row int, marker, number string) string {
	return m.sourceRowGutterBase(line, before, row, marker, number) +
		strings.Repeat(" ", m.tab().panelInset(line, before))
}

func (m *AppModel) sourceRowGutterBase(line int, before bool, row int, marker, number string) string {
	t := m.tab()
	if t.markdown != nil {
		source := t.markdown.after
		if before {
			source = t.markdown.before
		}
		if source != nil && line > 0 && line <= len(source.lines) {
			parsed := &source.lines[line-1]
			if parsed.previewTokens != nil {
				for _, band := range parsed.previewBands {
					if row < band.start || row >= band.start+band.height {
						continue
					}
					if gutter := m.previewBracketGutter(row-band.start, band.height); gutter != "" {
						return gutter
					}
					row = band.start
					break
				}
			}
		}
	}
	if row == 0 {
		return m.sourceLinePrefix(marker, number)
	}
	if m.hideLineNumbers {
		return lineNumStyle.Width(m.sourceMarkerWidth()).Render("↪")
	}
	return strings.Repeat(" ", m.sourceMarkerWidth()) + continuationGutter
}

func (m *AppModel) sourceLinePrefix(marker, number string) string {
	if m.sourceMarkerWidth() == 2 && ansi.StringWidth(marker) == 1 {
		marker += " "
	}
	if m.hideLineNumbers {
		return marker
	}
	return marker + number + " "
}

func (m *AppModel) previewBracketGutter(position, height int) string {
	if position == height/2 && (!m.hideLineNumbers || height == 1) {
		return ""
	}
	bracket := "⎜"
	if position == 0 {
		bracket = "⎛"
	} else if position == height-1 {
		bracket = "⎝"
	}
	if m.hideLineNumbers {
		return lineNumStyle.Width(m.sourceMarkerWidth()).Render(bracket)
	}
	return m.sourceLinePrefix(" ", lineNumStyle.Render(bracket))
}

// Compose text and image boxes around the same center row.  Each image keeps
// its rows and columns contiguous instead of shrinking tall formulas to one
// terminal cell or letting surrounding prose shift the image's later rows.
func (line *markdownLine) renderPreview(inline []gitpkg.InlineSegment, base, changed lipgloss.Style, links []linkSpan) string {
	type box struct {
		rows          []string
		width, offset int
		token         markdownToken
	}
	var band []box
	used := 0
	width := line.previewWidth
	if width < 1 {
		width = 1 << 20
	}
	line.previewMap = nil
	line.previewBands = nil
	displayRow := 0
	var output strings.Builder
	offset := 0
	flush := func() {
		if len(band) == 0 {
			return
		}
		if output.Len() > 0 {
			output.WriteByte('\n')
			offset++
		}
		height := 1
		for _, box := range band {
			height = max(height, len(box.rows))
		}
		height |= 1
		line.previewBands = append(line.previewBands, previewDisplayBand{displayRow, height})
		displayRow += height
		for row := range height {
			for _, box := range band {
				i := row - (height-len(box.rows))/2
				var value string
				if i >= 0 && i < len(box.rows) {
					value = box.rows[i]
					plain := ansi.Strip(value)
					line.previewMap = append(line.previewMap, previewDisplaySpan{offset, offset + len(plain), box.token, box.offset})
					value += strings.Repeat(" ", max(0, box.width-ansi.StringWidth(value)))
				} else {
					value = strings.Repeat(" ", box.width)
				}
				output.WriteString(value)
				offset += len(ansi.Strip(value))
			}
			if row+1 < height {
				output.WriteByte('\n')
				offset++
			}
		}
		band = nil
		used = 0
	}
	for _, token := range line.previewTokens {
		if token.text == "" {
			continue
		}
		if token.style&markdownRendered != 0 {
			size := lipgloss.Width(token.text)
			if used+size > width && used > 0 {
				flush()
			}
			band = append(band, box{rows: strings.Split(token.text, "\n"), width: size, token: token})
			used += size
			continue
		}
		part := markdownLine{source: line.source, literal: true, headingLevel: line.headingLevel, tokens: []markdownToken{token}, changedLinks: line.changedLinks}
		content := part.render(inline, base, changed, links)
		consumed := 0
		for ansi.StringWidth(content) > 0 {
			if used >= width {
				flush()
			}
			fragment := ansi.Truncate(content, width-used, "")
			size := ansi.StringWidth(fragment)
			if size == 0 {
				if used > 0 {
					flush()
					continue
				}
				fragment = ansi.Truncate(content, 2, "")
				size = ansi.StringWidth(fragment)
				if size == 0 {
					break
				}
			}
			band = append(band, box{rows: []string{fragment}, width: size, offset: consumed, token: token})
			used += size
			consumed += len(ansi.Strip(fragment))
			content = ansi.Cut(content, size, ansi.StringWidth(content))
			if ansi.StringWidth(content) > 0 {
				flush()
			}
		}
	}
	flush()
	return output.String()
}

func (line *markdownLine) previewSourceOffset(offset int, end bool) int {
	if offset == 0 && !end {
		start := 0
		for _, span := range line.previewMap {
			start = min(start, span.token.start)
		}
		return start
	}
	last := 0
	for _, span := range line.previewMap {
		last = max(last, span.token.end)
		if offset < span.end || end && offset == span.end && span.end > span.start {
			if span.token.style&markdownRendered != 0 {
				if end {
					return span.token.end
				}
				return span.token.start
			}
			stop := span.token.sourceEnd
			if stop == 0 {
				stop = span.token.end
			}
			return span.token.start + rawTextOffset(line.source[span.token.start:stop], span.token.text, span.offset+max(0, offset-span.start), end)
		}
	}
	return last
}

func (line *markdownLine) previewSourceRange(start, end int) (int, int, bool) {
	from, to, found := len(line.source), 0, false
	for _, span := range line.previewMap {
		if span.end <= start || span.start >= end {
			continue
		}
		a, b := span.token.start, span.token.end
		if span.token.style&markdownRendered == 0 {
			stop := span.token.sourceEnd
			if stop == 0 {
				stop = b
			}
			raw := line.source[a:stop]
			a += rawTextOffset(raw, span.token.text, span.offset+max(0, start-span.start), false)
			b = span.token.start + rawTextOffset(raw, span.token.text, span.offset+min(span.end-span.start, end-span.start), true)
		}
		from, to, found = min(from, a), max(to, b), true
	}
	return from, to, found
}

func previewPlaceholder(img *inlineImage) string {
	if img.id == 0 {
		return strings.TrimSuffix(strings.Repeat(strings.Repeat(" ", img.columns)+"\n", img.rows), "\n")
	}
	rows := strings.Split(img.placeholder(), "\n")
	for i := range rows {
		rows[i] = strings.TrimPrefix(rows[i], "  ")
	}
	return strings.Join(rows, "\n")
}

type previewDisplayEdit struct {
	start, end int
	token      *markdownToken
}

func (t *FileTab) previewLineHidden(line int, before bool) bool {
	if t.markdown == nil || t.markdownSourceAt(line, before) {
		return false
	}
	source := t.markdown.after
	if before {
		source = t.markdown.before
	}
	return source != nil && line > 0 && line <= len(source.lines) && source.lines[line-1].previewHidden
}

// A rendered diagram occupies the position of the first source line it
// replaces. Keep actual source coordinates for copying and review anchors.
func (t *FileTab) previewCursorRef(ref lineRef) lineRef {
	if contextSide(ref.side) {
		return ref
	}
	if line := t.markdownParsedLine(ref.line, ref.side == "old"); line != nil && line.previewFirst > 0 {
		ref.line = line.previewFirst
	}
	return ref
}

func (t *FileTab) sourceCursorOn(ref lineRef) bool {
	cursor := lineRef{line: t.cursorLine, side: t.cursorSide}
	if t.cursorOnAnnotation || t.cursorOnForm {
		return ref == cursor
	}
	return t.previewCursorRef(ref) == t.previewCursorRef(cursor)
}

// A partial diff may omit the opening line on one side. In that case use
// the first available source line in the rendered range as its stop.
func (t *FileTab) previewNavigationRepresentatives(lines []lineRef) map[lineRef]lineRef {
	if t.markdown == nil || len(t.markdownImages) == 0 || t.markdownSourceView || t.selecting {
		return nil
	}
	stops := make(map[lineRef]lineRef)
	for _, ref := range lines {
		if contextSide(ref.side) {
			continue
		}
		line := t.markdownParsedLine(ref.line, ref.side == "old")
		if line == nil || line.previewFirst == 0 {
			continue
		}
		first := lineRef{line: line.previewFirst, side: ref.side}
		if _, ok := stops[first]; !ok || ref == first {
			stops[first] = ref
		}
	}
	return stops
}

// Build a display-only token projection.  Parsed tokens and source offsets
// remain unchanged; an image is an atomic selection of its original source.
func (m *AppModel) prepareRenderedDisplay() {
	t := m.tab()
	t.ensureMarkdownCache()
	t.syncBlockSelection()
	if t.markdown == nil {
		return
	}
	hideComments := m.hidesMarkdownComments(t)
	for _, source := range []*markdownSource{t.markdown.after, t.markdown.before} {
		if source == nil {
			continue
		}
		before := source == t.markdown.before
		if !t.markdownSourceView && len(source.imageMarkLines) > 0 {
			images := make(map[string]*markdownImage)
			for i := range t.markdownImages {
				ref := &t.markdownImages[i]
				if ref.before != before {
					continue
				}
				key := ref.url
				if key == "" {
					key = ref.destination
				}
				if key == "" {
					continue
				}
				current := images[key]
				if current == nil || current.image == nil && (ref.image != nil || ref.failed) {
					images[key] = ref
				}
			}
			source.updateImageMarks(func(uri string, local bool) string {
				if local {
					if ref := images[uri]; ref != nil {
						return localImageSuffix(t.symbols, &ref.previewSide)
					}
					return ""
				}
				url, _ := webImageURL(uri)
				if ref := images[url]; ref != nil {
					return remoteImageMark(m.icons, m.imagePreviewClient(ref.project).Allows(url), &ref.previewSide)
				}
				return remoteImageMark(m.icons, m.remoteImages.Allows(url), nil)
			})
		}
		wrapWidth := m.wrappingViewportWidth()
		for i := range source.lines {
			source.lines[i].previewTokens = nil
			source.lines[i].previewHidden = false
			source.lines[i].previewFirst = 0
			source.lines[i].commentHidden = false
			source.lines[i].previewBands = nil
			source.lines[i].previewScroll = nil
			source.lines[i].previewWidth = max(1, wrapWidth-m.sourceGutterWidth()-1)
			if m.alternateDiff(t) {
				source.lines[i].previewWidth = max(1, (wrapWidth-3)/2-m.sourceGutterWidth()-1)
			}
		}
		if !t.markdownSourceView && m.images.enabled && !m.images.hidden && !m.isearch.active && !t.selecting {
			var refs []markdownImage
			for _, ref := range t.markdownImages {
				if ref.before == before {
					override := t.markdownLineOverride
					if (override.side == "old") == before && override.line >= ref.renderFirst && override.line <= ref.line && ref.renderBody != "" {
						continue
					}
					ref.renderOffset = t.horizontalOffsets[ref.renderFirst]
					if ref.renderBody != "" && !ref.renderBelow && (ref.image == nil || !ref.image.ready) {
						ref.columns, ref.rows = m.pendingMarkdownPreviewSize(ref)
					}
					refs = append(refs, ref)
				}
			}
			projectRenderedDisplay(source, refs, m.sourceGutterWidth())
		}
		if hideComments {
			for i := range source.lines {
				source.lines[i].hideComments()
			}
			// Keep the matched row reachable even when the whole comment is hidden.
			if n := m.sourceJump.line; m.browser != nil && n > 0 && n <= len(source.lines) {
				source.lines[n-1].commentHidden = false
			}
		}
	}
}

func projectRenderedDisplay(source *markdownSource, refs []markdownImage, gutter int) {
	edits := make(map[int][]previewDisplayEdit)
	var projected []markdownImage
	for _, ref := range refs {
		if ref.renderBody == "" || ref.renderBelow || ref.failed || ref.renderFirst < 1 || ref.line > len(source.lines) {
			continue
		}
		if ref.image == nil || !ref.image.ready {
			if ref.columns <= 0 || ref.rows <= 0 {
				continue
			}
			ref.image = &inlineImage{columns: ref.columns, rows: ref.rows}
		}
		blockMath := !ref.renderInline && ref.renderKind != renderedMermaid
		if width := source.lines[ref.line-1].previewWidth; width > 0 && ref.image.columns > width && !blockMath {
			continue
		}
		start := source.offsets[ref.renderFirst-1] + ref.renderColumn
		end := source.offsets[ref.line-1] + ref.renderStop
		if start < 0 || end > len(source.source) || start >= end || source.source[start:end] != ref.renderSource {
			continue
		}
		projected = append(projected, ref)
		for line := ref.renderFirst; line <= ref.line; line++ {
			from, to := 0, len(source.lines[line-1].source)
			if line == ref.renderFirst {
				from = ref.renderColumn
			}
			var token *markdownToken
			if line == ref.line {
				to = ref.renderStop
				preview := previewPlaceholder(ref.image)
				width := source.lines[line-1].previewWidth
				if blockMath && width > 2 && ref.image.columns > width {
					viewport := &horizontalBlockViewport{startLine: ref.renderFirst, endLine: ref.line, left: gutter, compactEdges: true,
						window: horizontalViewport{width: width, contentWidth: ref.image.columns}}
					viewport.window.offset = max(0, min(ref.renderOffset, ref.image.columns-width+1))
					if viewport.window.offset > 0 {
						viewport.left++
						viewport.window.width--
					}
					if viewport.window.offset+viewport.window.width < ref.image.columns {
						viewport.window.width--
					}
					rows := strings.Split(preview, "\n")
					for i := range rows {
						rows[i] = viewport.render(rows[i])
					}
					preview = strings.Join(rows, "\n")
					source.lines[line-1].previewScroll = viewport
				}
				token = &markdownToken{start: start - source.offsets[line-1], end: to, text: preview, style: markdownRendered}
			}
			edits[line-1] = append(edits[line-1], previewDisplayEdit{from, to, token})
		}
	}
	for index, replacements := range edits {
		line := &source.lines[index]
		sort.Slice(replacements, func(i, j int) bool { return replacements[i].start < replacements[j].start })
		line.previewTokens = make([]markdownToken, 0, len(line.tokens))
		appendSource := func(from, to int) {
			for _, token := range line.tokens {
				a, b := max(from, token.start), min(to, token.end)
				if a >= b {
					continue
				}
				part := token
				if len(token.text) == token.end-token.start {
					part.text = token.text[a-token.start : b-token.start]
				}
				part.start, part.end = a, b
				line.previewTokens = append(line.previewTokens, part)
			}
		}
		pos := 0
		rendered := false
		for _, edit := range replacements {
			if edit.start < pos {
				continue
			}
			appendSource(pos, edit.start)
			if edit.token != nil {
				rendered = true
				line.previewTokens = append(line.previewTokens, *edit.token)
			}
			pos = edit.end
		}
		appendSource(pos, len(line.source))
		line.previewHidden = !rendered && strings.TrimSpace(ansi.Strip(line.render(nil, diffCommonTextBg, diffAddedTextBg, nil))) == ""
	}
	for _, ref := range projected {
		first := ref.line
		for first > ref.renderFirst && source.lines[first-2].previewHidden {
			first--
		}
		if first < ref.line {
			for line := first; line <= ref.line; line++ {
				source.lines[line-1].previewFirst = first
			}
		}
	}
}

// Hidden source lines still navigate to the replacement image.  Keep any
// annotations already laid out for a hidden line in its reachable range.
func (m AppModel) mapMathRanges(layout *renderedContentLayout) {
	t := m.tab()
	if t.markdown == nil {
		return
	}
	for _, ref := range t.markdownImages {
		if ref.renderBody == "" || ref.renderBelow {
			continue
		}
		source, ranges := t.markdown.after, layout.lineRanges
		if ref.before {
			source, ranges = t.markdown.before, layout.oldRanges
		}
		if source == nil || ref.line > len(source.lines) || source.lines[ref.line-1].previewTokens == nil {
			continue
		}
		anchor, ok := ranges[ref.line]
		if !ok {
			continue
		}
		for line := ref.renderFirst; line < ref.line; line++ {
			if !source.lines[line-1].previewHidden {
				continue
			}
			r := anchor
			if old, ok := ranges[line]; ok {
				r.start = min(old.start, r.start)
				r.end = max(old.end, r.end)
			}
			ranges[line] = r
		}
	}
}
