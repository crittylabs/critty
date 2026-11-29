package tui

import (
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/form"
	gitpkg "github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/icons"
)

func expandDisplayTabs(s string) string {
	return strings.ReplaceAll(s, "\t", strings.Repeat(" ", displayTabWidth))
}

// displaySourceText makes a source line safe to render as fixed-width rows:
// tabs become spaces, and other C0 control characters and DEL become caret
// notation such as ^M so a stray CR cannot overwrite the row.  ESC passes
// through so syntax highlighting survives; apply this before adding
// hyperlinks, whose OSC terminator is BEL.
func displaySourceText(s string) string {
	if strings.IndexFunc(s, needsDisplayEscape) < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString(strings.Repeat(" ", displayTabWidth))
		case r == 0x7f:
			b.WriteString("^?")
		case needsDisplayEscape(r):
			b.WriteByte('^')
			b.WriteByte(byte(r) + 0x40)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func needsDisplayEscape(r rune) bool {
	return r == 0x7f || r < 0x20 && r != '\n' && r != 0x1b
}

func documentDisplayLine(t *FileTab, index int, fallback string) string {
	if !t.isMarkdown && t.chromaLines != nil && index < len(t.chromaLines) {
		if index < len(t.plainLines) {
			return t.chromaLines[index] // already display-ready from highlightSource
		}
		return displaySourceText(t.chromaLines[index])
	}
	return displaySourceText(fallback)
}

// rebuildContent renders the document line-by-line with cursor, selection,
// line numbers, and bordered inline annotations.
func (m *AppModel) rebuildContent() {
	if len(m.tabs) == 0 {
		m.sourceJump = sourceJumpHighlight{}
		m.textSelection = contentTextSelection{}
		m.contentViewport.SetContent("")
		return
	}
	t := m.tab()
	m.sourceJump.clearIfMoved(t)
	if !m.sourceFlash.matches(t) {
		m.sourceFlash.active = false
	}
	t.ensureHighlightCache()
	m.syncOutline()
	m.prepareRenderedDisplay()
	t.unread = false
	if m.splitPatchDocument(t) {
		m.rebuildPatchDocument(m.documentPatch(t))
		return
	}
	if m.alternateDiff(t) {

		m.rebuildDiffContent()
		return
	}
	m.rebuildDocumentContent()
}

func (m *AppModel) rebuildDocumentContent() {
	t := m.tab()
	m.contentLayout = newRenderedContentLayout()

	// Collect annotations keyed by the line they appear AFTER
	annosByEndLine := make(map[int][]annotation)
	oldAnnosByEndLine := make(map[int][]annotation)
	if t.state != nil {
		for _, c := range t.state.Comments {
			if isGeneralCommentScope(c.Scope) {
				continue
			}
			ref := commentLocation(t, c)
			if ref.line == 0 {
				continue
			}
			endAt := ref.line
			if ref.side == "old" {
				oldAnnosByEndLine[endAt] = append(oldAnnosByEndLine[endAt], tabAnnotation(t, c))
			} else {
				annosByEndLine[endAt] = append(annosByEndLine[endAt], tabAnnotation(t, c))
			}
		}
	}

	comments := commentGutterLines(t)

	selectedLine := m.selectedLineAt()
	showCursor := m.focused == contentPane && !m.viewedFocused && !t.cursorOnAnnotation

	// Determine which lines to highlight from the selected annotation.
	sidebarHighlightStart, sidebarHighlightEnd, sidebarHighlightSide := m.highlightedCommentLines()

	groups := m.commentMarkerGroups()
	contentWidth := m.contentViewport.Width()
	for _, ids := range groups {
		markers := m.icons.Join(m.icons.Glyph(icons.Checked, "☑︎"), m.icons.Join(m.icons.Glyph(icons.Comment, "💬"), strconv.Itoa(len(ids))))
		width := lipgloss.Width(markers) + commentMarkerGutterWidth + 1
		contentWidth = min(contentWidth, m.contentViewport.Width()-width)
	}
	boxWidth := contentWidth - m.sourceGutterWidth()
	if boxWidth < 20 {
		boxWidth = 20
	}

	textWidth := max(10, contentWidth-m.sourceGutterWidth()-1)
	if m.maxWrapWidth > 0 {
		textWidth = min(textWidth, m.maxWrapWidth)
	}
	markers := renderGutterMarkers()

	// Use cached syntax highlighting
	isMarkdown := t.isMarkdown
	// Detect table blocks so we can align columns across rows
	var sourceLines []string
	if t.doc != nil {
		sourceLines = t.doc.Lines
	}
	var tableBlocks []tableBlock
	if isMarkdown && !t.markdownSourceView {
		t.ensureMarkdownCache()
		if t.markdown != nil {
			tableBlocks = detectTableBlocks(t.markdown.after.lines, func(line int) []string { return t.markdownTableCells(line, nil) })
		}
	}
	tableBlockMap := make(map[int]*tableBlock)
	for i := range tableBlocks {
		tb := &tableBlocks[i]
		totalWidth := 1
		for i, width := range tb.colWidths {
			tb.colWidths[i] = max(2, min(width, tableColumnMaxWidth))
			totalWidth += tb.colWidths[i] + 3
		}
		width, left := textWidth, m.sourceGutterWidth()
		if totalWidth > width {
			width -= 2
			left++
		}
		tb.viewport = horizontalBlockViewport{startLine: tb.startLine, endLine: tb.endLine, left: left,
			window: horizontalViewport{width: width, contentWidth: totalWidth}}
		tb.viewport.window.offset = tb.viewport.window.clamp(t.horizontalOffsets[tb.startLine])
		if t.horizontalOffsets != nil {
			t.horizontalOffsets[tb.startLine] = tb.viewport.window.offset
		}
		for l := tb.startLine; l <= tb.endLine; l++ {
			tableBlockMap[l] = tb
		}
	}

	var b strings.Builder
	b.Grow(len(sourceLines) * 200) // pre-allocate to reduce allocations
	layout := newRenderedContentLayout()
	layout.gutter = m.sourceGutterWidth()
	if t.outsideChanges && t.doc != nil {
		layout.appendBlock(&b, ansi.Wrap("Saved snapshot: outside current changes.\n", max(1, contentWidth), ""), contentMouseTarget{})
	} else if m.documentSnapshot != nil && t.path == m.filePath {
		layout.appendBlock(&b, ansi.Wrap("Saved snapshot: source file unavailable in this workspace.\n", max(1, contentWidth), ""), contentMouseTarget{})
	}
	if t.attachment != nil && t.attachment.Removed {
		notice := "History (read-only): this attachment is not part of this review.\n" +
			"Checkboxes are inactive because this attachment was removed or replaced.\n" +
			"Answer forms in the current attachments section.  This snapshot is kept for comment history."
		layout.appendBlock(&b, ansi.Wrap(notice, max(1, contentWidth), ""), contentMouseTarget{})
		layout.appendBlock(&b, "", contentMouseTarget{})
	}
	appendAnnotation := func(ann annotation, focused bool, target contentMouseTarget) {
		if m.viewMode || ann.drifted && m.threadCollapsed(ann.id, ann.resolved, true, focused) {
			return
		}
		box, button := m.renderAnnotationBox(ann, boxWidth, focused)
		button.translate(0, len(layout.rows))
		button.id = ann.id
		layout.actions = append(layout.actions, button)
		layout.appendBlock(&b, box, target)
	}
	if len(groups[lineRef{}]) > 0 {
		layout.appendBlock(&b, "", contentMouseTarget{drifted: true})
	}
	for idx, ann := range m.annotationsAfterLine(0, "") {
		focused := m.focused == contentPane && t.cursorOnAnnotation && t.cursorLine == 0 && t.cursorAnnoIdx == idx
		appendAnnotation(ann, focused, contentMouseTarget{annotation: true, annotationIndex: idx})
	}
	if t.isBinary || t.doc == nil {
		if t.isBinary {
			if preview := m.renderImagePreview(); preview != "" {
				layout.appendBlock(&b, "\n  Image "+t.changeSummary(false, m.icons), contentMouseTarget{})
				layout.appendBlock(&b, preview, contentMouseTarget{})
			} else {
				layout.appendBlock(&b, "\n  Binary file "+t.changeSummary(false, m.icons)+" — cannot display content.", contentMouseTarget{})
				if dimensions := t.imageDescription(); dimensions != "" {
					layout.appendBlock(&b, dimensions, contentMouseTarget{})
				}
				if t.preview.before.failed || t.preview.after.failed {
					layout.appendBlock(&b, "  Image preview unavailable (unsupported, damaged, or too large).", contentMouseTarget{})
				}
			}
		} else if t.outsideChanges {
			layout.appendBlock(&b, "\n  Added file removed — no longer part of the changes.", contentMouseTarget{})
		}
		m.contentLayout = layout
		m.contentViewport.SetContent(m.decorateTextSelection(m.decorateCommentMarkers(b.String(), &m.contentLayout, groups)))
		return
	}
	m.appendTextFilePreview(&b, &layout)
	renderDeleted := func(afterLine int) {
		dels := t.deletedAfter[afterLine]
		cachedHL := t.deletedLineCache[afterLine]
		for di, del := range dels {
			target := contentMouseTarget{line: del.OldLineNum, side: "old"}
			isCursor := t.cursorSide == "old" && del.OldLineNum == t.cursorLine
			isSelected := selectedLine(del.OldLineNum, "old")
			isSidebarHighlight := sidebarHighlightSide == "old" && del.OldLineNum >= sidebarHighlightStart && del.OldLineNum <= sidebarHighlightEnd
			isSidebarHighlight = isSidebarHighlight && !isSelected && !(showCursor && isCursor)

			marker := markers.forLine(comments[lineRef{line: del.OldLineNum, side: "old"}], false, markers.deleted)

			numStyle := diffDeletedLineNum
			if isCursor {
				numStyle = cursorLineNumStyle
			} else if isSelected {
				numStyle = selectedLineNumStyle
			}
			num := numStyle.Render(fmt.Sprintf("%d", del.OldLineNum))
			var cached string
			if di < len(cachedHL) {
				cached = cachedHL[di]
			}
			decorate := m.isearchDecorator(lineRef{side: "old", line: del.OldLineNum})
			var rows []string
			if isMarkdown && t.previewLineHidden(del.OldLineNum, true) {
				// The closing line carries this expression's image.
			} else if isMarkdown {
				content := t.markdownDisplayLine(del.OldLineNum, true, del.Content, del.Inline, m.imageSpans(del.OldLineNum, true))
				if len(del.Inline) == 0 {
					content = inlineDiffBackground(diffDeletedLineBg, content)
				}
				rows = t.markdownWrapRows(del.OldLineNum, true, content, textWidth, decorate)
			} else {
				rows = deletedDisplayLines(del.Content, cached, del.Inline, false, textWidth, decorate)
			}
			for wi, content := range rows {
				if isSidebarHighlight {
					content = sourceLineHighlight(sidebarHighlightBg, content)
				}
				layout.appendSourceBlock(&b, m.sourceRowGutter(del.OldLineNum, true, wi, marker, num)+content, target, t.markdownHanging(del.OldLineNum, true, wi, textWidth))
			}
			if images := m.renderMarkdownImages(del.OldLineNum, true); images != "" {
				layout.appendBlock(&b, images, target)
			}
			for idx, ann := range oldAnnosByEndLine[del.OldLineNum] {
				focused := m.focused == contentPane && t.cursorOnAnnotation && isCursor && t.cursorAnnoIdx == idx
				appendAnnotation(ann, focused, contentMouseTarget{
					line: del.OldLineNum, side: "old", annotation: true, annotationIndex: idx,
				})
			}
		}
	}
	sourceLineCount := t.doc.SourceLineCount()
	formDoc := m.forms.Document(t.path)
	seenForms := map[string]bool{}
	formGroups := map[string]int{}
	var bracketRows []formBracketRow
	endOfFileRow := -1
	for _, i := range m.lineOrder(t) {
		line := t.doc.Lines[i]
		lineNum := i + 1
		lineTarget := contentMouseTarget{line: lineNum, endOfFile: lineNum > sourceLineCount}

		// Render deleted lines that appear before this line
		renderDeleted(lineNum - 1)
		if !t.doc.HasLine(lineNum) {
			if lineNum == 1 || t.doc.HasLine(lineNum-1) {
				layout.appendBlock(&b, "       ⋯ context not included in diff", contentMouseTarget{})
			}
			continue
		}

		isCursor := t.cursorSide == "" && lineNum == t.cursorLine
		isSelected := selectedLine(lineNum, "")
		isSidebarHighlight := sidebarHighlightSide == "" && sidebarHighlightStart > 0 && lineNum >= sidebarHighlightStart && lineNum <= sidebarHighlightEnd
		focus := sourceLineBackground(showCursor && isCursor, isSelected)
		isSidebarHighlight = isSidebarHighlight && focus == nil
		isChanged := t.changedLines != nil && t.changedLines[lineNum]
		inlineChanges := t.inlineChanges[lineNum]
		formItem := m.formRows[t.path][lineNum].item
		formBackground := formLineBackground(focus, isSidebarHighlight, formItem)
		if formItem != nil && m.rankDrag.contains(t.path, formItem.Line) {
			formBackground = formBackground.Foreground(formChip.rankDragForeground).
				Background(tintedBackground(formBackground.GetBackground(), 60))
		}
		decorate := m.isearchDecorator(lineRef{line: lineNum})
		highlight := func(s string) string {
			if decorate != nil {
				s, _ = decorate(s)
			}
			return s
		}

		unanswered := false
		group := -1
		if !t.markdownSourceView && formDoc != nil && formItem != nil && formItem.SelectAll == nil {
			if !seenForms[formItem.ID] {
				seenForms[formItem.ID] = true
				unanswered = !formItemAnswered(formDoc, *formItem)
			}
			if formItem.Rank || formItem.Choice {
				var seen bool
				group, seen = formGroups[formItem.ID]
				if !seen {
					group = len(formGroups)
					formGroups[formItem.ID] = group
				}
			}
		}

		fallback := " "
		if isChanged {
			fallback = markers.added
		}
		marker := markers.forLine(comments[lineRef{line: lineNum}], unanswered, fallback)

		// Line number
		numStr := t.renderLineNumber(lineNum)
		if rank := m.rankMove(t, lineNum); isCursor || isSelected || rank != 0 {
			numStyle := lineNumStyle
			if isCursor {
				numStyle = cursorLineNumStyle
			} else if isSelected {
				numStyle = selectedLineNumStyle
			}
			if focus == nil {
				switch rank {
				case -1:
					numStyle = numStyle.Background(rankMovedUp.GetBackground())
				case 1:
					numStyle = numStyle.Background(rankMovedDown.GetBackground())
				}
			}
			numStr = numStyle.Render(strconv.Itoa(lineNum))
		}

		// Check if this line is part of a table block
		firstSourceRow := len(layout.rows)
		if lineTarget.endOfFile {
			layout.appendBlock(&b, "", lineTarget)
		} else if t.previewLineHidden(lineNum, false) {
			// Preserve annotations while replacing this source with its image.
		} else if _, inTable := tableBlockMap[lineNum]; len(inlineChanges) > 0 && !isSidebarHighlight && !inTable {
			var rows []string
			if isMarkdown {
				content := t.markdownDisplayLine(lineNum, false, line, inlineChanges, m.documentLinkSpans(lineNum, false))
				rows = t.markdownWrapRows(lineNum, false, content, textWidth, decorate)
			} else {
				rows = inlineDiffDisplayLines(inlineChanges, false, textWidth, diffCommonTextBg, diffAddedTextBg, decorate)
			}
			for wi, styledLine := range rows {
				layout.appendSourceBlock(&b, m.sourceRowGutter(lineNum, false, wi, marker, numStr)+styledLine, lineTarget, t.markdownHanging(lineNum, false, wi, textWidth))
			}
		} else if tb, inTable := tableBlockMap[lineNum]; inTable {
			var rows []string
			var columns [][]tableCellFragment
			if t.markdown.after.lines[lineNum-1].tableSep {
				rows = []string{formatTableSep(tb.colWidths)}
			} else {
				isHeader := lineNum == tb.startLine
				cells := t.markdownTableCellsWithInline(lineNum, m.documentLinkSpans(lineNum, false), inlineChanges)
				m.highlightTableCells(t.markdown.after, lineRef{line: lineNum}, cells)
				columns = wrapTableCells(cells, tb.colWidths, &t.markdown.after.lines[lineNum-1])
				for row := range tableRowHeight(columns) {
					rows = append(rows, formatTableRow(tableRowCells(columns, row), tb.colWidths, isHeader))
				}
			}

			firstRow := len(layout.rows)
			var wrappedLines []string
			for _, row := range rows {
				if isSidebarHighlight {
					row = inlineBackground(sidebarHighlightBg, row)
				} else if isChanged && len(inlineChanges) == 0 {
					row = inlineDiffBackground(diffChangedLineBg, row)
				}
				wrappedLines = append(wrappedLines, row)
			}
			for wi, row := range wrappedLines {
				prefix := m.sourceRowGutter(lineNum, false, min(wi, 1), marker, numStr)
				if columns == nil {
					layout.addTextSpan(len(layout.rows), 0, 0, prefix+row, lineTarget)
					span := &layout.textSpans[len(layout.textSpans)-1]
					span.literal = true
					span.left = tb.viewport.left - tb.viewport.window.offset
					span.clipLeft, span.clipRight = tb.viewport.left, tb.viewport.left+tb.viewport.window.width
				}
				layout.appendBlock(&b, prefix+tb.viewport.render(row), lineTarget)
			}
			if columns != nil {
				layout.addTableSpans(firstRow, 0, columns, tb.colWidths, &t.markdown.after.lines[lineNum-1], lineTarget, tb.viewport)
				if match := m.tableSearchMatch(lineNum, firstRow, columns, tb.colWidths); match != nil {
					tb.viewport.match = match
				}
			}
		} else if formLine, checkboxX, interactive := m.formDisplayLine(lineNum, line, formBackground, focus != nil); interactive {
			if focus != nil || isSidebarHighlight {
				formLine = inlineBackground(formBackground, formLine)
			}
			width, left := textWidth, m.sourceGutterWidth()
			if group >= 0 {
				width--
				left++
			}
			appendFormRow := func(wi int, row string) {
				prefix := m.sourceRowGutter(lineNum, false, wi, marker, numStr)
				if group >= 0 {
					bracketRows = append(bracketRows, formBracketRow{row: len(layout.rows), offset: b.Len() + len(prefix), group: group})
					prefix += " "
				}
				layout.appendBlock(&b, prefix+row, lineTarget)
			}
			for wi, row := range strings.Split(lipgloss.Wrap(highlight(formLine), width, ""), "\n") {
				if checkboxX >= 0 {
					plain := ansi.Strip(row)
					start := lipgloss.Width(plain[:len(plain)-len(strings.TrimLeft(plain, " \t"))])
					if wi == 0 {
						start = checkboxX
					}
					end := contentWidth - left
					if start < end {
						layout.formControls = append(layout.formControls, formControl{line: lineNum,
							rect: mouseRect{left: left + start, right: contentWidth, top: len(layout.rows), bottom: len(layout.rows) + 1}})
					}
					row += formBackground.Render(strings.Repeat(" ", max(0, width-lipgloss.Width(row))))
				}
				appendFormRow(wi, row)
			}
			for _, row := range m.formTextRows(lineNum, width) {
				if item := m.formRows[t.path][lineNum].item; item != nil {
					layout.formControls = append(layout.formControls, formControl{line: item.Line,
						rect: mouseRect{left: left, right: contentWidth, top: len(layout.rows), bottom: len(layout.rows) + 1}})
				}
				appendFormRow(1, row)
			}
		} else {
			// Get the display content: Markdown, linked text, or Chroma-highlighted
			var displayLine, plain string
			var width int
			var measured bool
			if isMarkdown {
				displayLine, plain, width, measured = t.markdownDisplayLineInfo(lineNum, false, line, nil, m.documentLinkSpans(lineNum, false))
			} else if t.attachment != nil && !t.isCode {
				displayLine = linkedDisplayLine(line, m.documentLinkSpans(lineNum, false), displaySourceText)
			} else {
				displayLine = documentDisplayLine(t, i, line)
				plain, width, measured = t.displayLineInfo(i)
			}
			if !measured {
				width = ansi.StringWidth(displayLine)
			}
			if !isSidebarHighlight {
				displayLine = t.patchDisplayLine(lineNum, displayLine)
			}
			displayLine = highlight(displayLine)
			if isSidebarHighlight {
				displayLine = inlineBackground(sidebarHighlightBg, displayLine)
			} else if isChanged {
				displayLine = inlineDiffBackground(diffChangedLineBg, displayLine)
			}

			// Styling only adds escape sequences, so a line that fits needs
			// no wrapping pass and its plain text is already known.
			if width <= t.markdownCodeWrapWidth(lineNum, false, textWidth) && !strings.ContainsRune(displayLine, '\n') {
				if decorate != nil {
					plain = ""
				}
				layout.appendSourceRow(&b, m.sourceRowGutter(lineNum, false, 0, marker, numStr)+displayLine, plain, lineTarget)
			} else {
				var rows []string
				if isMarkdown {
					rows = t.markdownWrapRows(lineNum, false, displayLine, textWidth, nil)
				} else {
					rows = strings.Split(lipgloss.Wrap(displayLine, textWidth, ""), "\n")
				}
				for wi, wl := range rows {
					layout.appendSourceBlock(&b, m.sourceRowGutter(lineNum, false, wi, marker, numStr)+wl, lineTarget, t.markdownHanging(lineNum, false, wi, textWidth))
				}
			}
		}

		if lineNum == t.doc.LineCount() && t.doc.Known == nil && len(layout.rows) > firstSourceRow &&
			(!lineTarget.endOfFile || showCursor && isCursor) {
			endOfFileRow = len(layout.rows) - 1
		}
		// Render inline annotations after this line
		if images := m.renderMarkdownImages(lineNum, false); images != "" {
			layout.appendBlock(&b, images, lineTarget)
		}
		if anns, ok := annosByEndLine[lineNum]; ok {
			for idx, ann := range anns {
				focused := m.focused == contentPane && t.cursorOnAnnotation && t.cursorSide == "" && t.cursorLine == lineNum && t.cursorAnnoIdx == idx
				appendAnnotation(ann, focused, contentMouseTarget{
					line: lineNum, annotation: true, annotationIndex: idx,
				})
			}
		}
	}
	renderDeleted(t.doc.LineCount())
	for _, table := range tableBlocks {
		layout.horizontalBlocks = append(layout.horizontalBlocks, table.viewport)
	}
	if t.markdown != nil && t.markdown.after != nil {
		for _, line := range t.markdown.after.lines {
			if line.previewScroll != nil {
				layout.horizontalBlocks = append(layout.horizontalBlocks, *line.previewScroll)
			}
		}
	}
	if t.doc.Known != nil {
		layout.appendBlock(&b, "       ⋯ remaining context not included in diff", contentMouseTarget{})
	}

	m.mapMathRanges(&layout)
	m.contentLayout = layout
	content := addFormGroupBrackets(b.String(), bracketRows, len(formGroups))
	content = decorateEndOfFile(content, endOfFileRow, layout.gutter, contentWidth, m.icons.Glyph(icons.EndOfFile, "☒"))
	m.setRenderedSourceContent(content, contentWidth, groups)
}

// renderAnnotationBox renders a bordered annotation box indented under the gutter.
func (m *AppModel) renderAnnotationBox(ann annotation, maxWidth int, focused bool) (string, commentHeaderRegion) {
	collapsed := m.threadCollapsed(ann.id, ann.resolved, ann.drifted, focused)
	var lineLabel string
	if isGeneralCommentScope(ann.scope) {
		lineLabel = "File"
		if ann.scope == "review" {
			lineLabel = "Review"
		}
	} else if ann.endLine > ann.line {
		lineLabel = fmt.Sprintf("L%d-%d", ann.line, ann.endLine)
	} else {
		lineLabel = fmt.Sprintf("L%d", ann.line)
	}
	if ann.side == "old" {
		lineLabel += " (deleted)"
	}
	if ann.drifted {
		lineLabel += " (" + m.icons.Label(icons.Warning, "drifted") + ")"
	}

	var boxContent strings.Builder
	label := inlineLabelComment.Render("comment")
	lineRef := quoteLineLabel(lineLabel, ann.id, ann.hasQuote && !ann.drifted)
	header := fmt.Sprintf("%s %s", label, lineRef)
	if len(ann.replies) > 0 {
		header += commentLineStyle.Render(" · ") + inlineLabelComment.Bold(false).Render(countNoun(len(ann.replies), "reply", "replies"))
	}
	header, button := renderCommentHeader(header, ann.resolved, m.canDeleteComment(ann.id), focused && !m.readOnly, max(1, maxWidth-4), m.icons)
	boxContent.WriteString(header)
	if !collapsed {
		boxContent.WriteString("\n")
		boxContent.WriteString(m.renderThread(threadViewKey{id: ann.id}, ann.author, ann.body, ann.replies, max(1, maxWidth-4), focused))
	}
	boxStyle := inlineCommentBox

	if focused {
		boxStyle = boxStyle.BorderForeground(commentFocusedBorderColor)
	}
	box := boxStyle.Width(maxWidth).Render(boxContent.String())

	var prefix string
	if focused {
		cursor := lipgloss.NewStyle().Width(min(2, m.sourceGutterWidth())).Render(cursorMarker.Render(">"))
		prefix = cursor + strings.Repeat(" ", max(0, m.sourceGutterWidth()-2))
	} else {
		prefix = strings.Repeat(" ", m.sourceGutterWidth())
	}

	var b strings.Builder
	for row, line := range strings.Split(box, "\n") {
		gutter := prefix
		if row == 1 && !ann.resolved && isGeneralCommentScope(ann.scope) {
			column := 0
			if focused && m.sourceGutterWidth() > 1 {
				column = 1
			}
			gutter = replaceSourceCell(gutter, column, unreadGutterDot())
		}
		b.WriteString(gutter + line + "\n")
	}
	button.translate(m.sourceGutterWidth()+2, 1)
	return b.String(), button
}

func formLineBackground(focus *lipgloss.Style, highlighted bool, item *form.Item) lipgloss.Style {
	switch {
	case focus != nil:
		return formChip.label.Background(focus.GetBackground())
	case highlighted:
		return sidebarHighlightBg
	case item != nil && item.RankFixed:
		return formChip.label.Background(formChip.fixedRankBackground)
	case item != nil && item.Rank:
		return formChip.label.Background(formChip.rankBackground)
	}
	return formChip.label
}

// renderResolution renders the resolution checkbox followed by label.  With
// accessKey, the first letter of label is underlined as the toggle key.
func renderResolution(resolved bool, label string, accessKey, focused bool, symbols icons.Set) string {
	checkbox := symbols.Glyph(icons.Unchecked, "☐")
	style := inlineLabelComment.Foreground(lipgloss.Yellow)
	if resolved {
		checkbox = symbols.Glyph(icons.Checked, "☑︎")
		style = resolvedBadge
	}
	style = style.Background(buttonBackground)
	if accessKey {
		style = style.Bold(focused)
	}
	switch {
	case label == "":
		return style.Render(checkbox)
	case accessKey:
		return style.Render(symbols.Join(checkbox, "")) + renderAccessKey(label, style)
	default:
		return style.Render(symbols.Join(checkbox, label))
	}
}

// renderCommentHeader appends the right-aligned action group
// "☐ Resolve  ↑ / ↓  x" to label.  Both resolution states reserve the same
// width, and the x slot stays blank on comments that cannot be deleted, so
// the buttons line up across threads.  When the label row is too narrow,
// the arrows go first; the rest moves to its own row only when it does not
// fit either.
func renderCommentHeader(label string, resolved, deletable, focused bool, width int, symbols icons.Set) (string, commentHeaderRegion) {
	resolveLabel := "Resolve"
	if resolved {
		resolveLabel = "Resolved"
	}
	resolve := renderResolution(resolved, resolveLabel, true, focused, symbols)
	resolveWidth := max(lipgloss.Width(symbols.Join(symbols.Glyph(icons.Unchecked, "☐"), "Resolve")), lipgloss.Width(symbols.Join(symbols.Glyph(icons.Checked, "☑︎"), "Resolved")))
	group := func(arrows bool) (string, commentHeaderRegion) {
		actions := lipgloss.NewStyle().Width(resolveWidth).Render(resolve)
		region := commentHeaderRegion{resolve: mouseRect{right: resolveWidth, bottom: 1}}
		end := resolveWidth
		if arrows {
			actions += "  " + commentNavButtonStyle.Render("↑") + commentLineStyle.Render(" / ") + commentNavButtonStyle.Render("↓")
			region.up = mouseRect{left: end + 2, right: end + 4, bottom: 1}
			region.down = mouseRect{left: end + 5, right: end + 7, bottom: 1}
			end += 7
		}
		deleteButton := closeButtonStyle.Render("x")
		if deletable {
			actions += "  " + deleteButton
			region.delete = mouseRect{left: end + 2, right: end + 2 + lipgloss.Width(deleteButton), bottom: 1}
		} else {
			actions += strings.Repeat(" ", 2+lipgloss.Width(deleteButton))
		}
		return actions, region
	}

	header := lipgloss.Wrap(expandDisplayTabs(label), width, "")
	rows := strings.Split(header, "\n")
	last, y := lipgloss.Width(rows[len(rows)-1]), len(rows)-1
	actions, region := group(true)
	if last+1+lipgloss.Width(actions) > width {
		actions, region = group(false)
	}
	if last+1+lipgloss.Width(actions) > width {
		header += "\n"
		last, y = 0, y+1
		if actions, region = group(true); lipgloss.Width(actions) > width {
			actions, region = group(false)
		}
	}
	x := max(0, width-lipgloss.Width(actions))
	header += strings.Repeat(" ", x-last) + actions
	region.translate(x, y)
	return header, region
}

var (
	reListItem   = regexp.MustCompile(`^(\s*[-*+]\s)(.*)$`)
	reCheckbox   = regexp.MustCompile(`^(\s*[-*+]\s)\[([ xX])\]\s(.*)$`)
	reNumList    = regexp.MustCompile(`^(\s*\d+\.\s)(.*)$`)
	reBlockquote = regexp.MustCompile(`^(\s*>\s?)(.*)$`)
	reTableRow   = regexp.MustCompile(`^\s*\|.*\|\s*$`)
	reTableSep   = regexp.MustCompile(`^\s*\|[\s:]*[-]+[\s:|-]*\|\s*$`)
)

// highlightMarkdown applies markdown syntax highlighting to a single line.
func highlightMarkdown(line string) string {
	return highlightMarkdownWith(line, highlightInline)
}

func highlightMarkdownBlock(line string) string {
	return highlightMarkdownWith(line, func(s string) string { return s })
}

func markdownHeadingStyle(level int) lipgloss.Style {
	if level >= 1 && level <= len(mdHeadingStyles) {
		return mdHeadingStyles[level-1]
	}
	return lipgloss.NewStyle()
}

func highlightMarkdownWith(line string, inline func(string) string) string {
	trimmed := strings.TrimSpace(line)

	level := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
	if level >= 1 && level <= len(mdHeadingStyles) && level < len(trimmed) && (trimmed[level] == ' ' || trimmed[level] == '\t') {
		return markdownHeadingStyle(level).Render(inline(line))
	}

	if reTableSep.MatchString(line) {
		return mdTableSepStyle.Render(line)
	}
	if reTableRow.MatchString(line) {
		cells := strings.Split(line, "|")
		var parts []string
		for i, cell := range cells {
			if i == 0 || i == len(cells)-1 {
				parts = append(parts, cell)
			} else {
				parts = append(parts, inline(cell))
			}
		}
		return strings.Join(parts, mdTablePipe.Render("|"))
	}

	if loc := reBlockquote.FindStringSubmatchIndex(line); loc != nil {
		rest := line[loc[4]:loc[5]]
		return mdBlockquoteBar.Render("▎") + " " + mdBlockquoteStyle.Render(inline(rest))
	}

	if loc := reCheckbox.FindStringSubmatchIndex(line); loc != nil {
		indent := line[loc[2]:loc[3]]
		checked := line[loc[4]:loc[5]]
		rest := line[loc[6]:loc[7]]
		if checked == "x" || checked == "X" {
			return indent + mdCheckboxDone.Render("☑︎") + " " + mdCheckboxDoneText.Render(inline(rest))
		}
		return indent + mdCheckboxOpen.Render("☐") + " " + inline(rest)
	}

	if loc := reListItem.FindStringSubmatchIndex(line); loc != nil {
		indent := line[loc[2]:loc[3]]
		rest := line[loc[4]:loc[5]]
		return mdListMarkerStyle.Render(indent) + inline(rest)
	}
	if loc := reNumList.FindStringSubmatchIndex(line); loc != nil {
		marker := line[loc[2]:loc[3]]
		rest := line[loc[4]:loc[5]]
		return mdListMarkerStyle.Render(marker) + inline(rest)
	}

	return inline(line)
}

// gutterMarkers holds the one-column gutter markers rendered once per rebuild.
type gutterMarkers struct {
	overlap, annotated, added, deleted, pending string
}

type commentGutterLine struct {
	count   int
	pending bool
}

func commentGutterLines(t *FileTab) map[lineRef]commentGutterLine {
	lines := make(map[lineRef]commentGutterLine)
	if t.state == nil {
		return lines
	}
	for _, c := range t.state.Comments {
		if isGeneralCommentScope(c.Scope) || commentDrifted(t, c) {
			continue
		}
		side := ""
		if c.Side == "old" {
			side = "old"
		}
		for line := c.StartLine; line <= c.EndAt(); line++ {
			ref := lineRef{line: line, side: side}
			entry := lines[ref]
			entry.count++
			entry.pending = entry.pending || line == c.StartLine && !c.Resolved
			lines[ref] = entry
		}
	}
	return lines
}

func (m gutterMarkers) forLine(comments commentGutterLine, unanswered bool, fallback string) string {
	switch {
	case comments.pending || unanswered:
		return m.pending
	case comments.count > 1:
		return m.overlap
	case comments.count == 1:
		return m.annotated
	}
	return fallback
}

func unreadGutterDot() string {
	return unreadDotStyle.Render("●")
}

func renderGutterMarkers() gutterMarkers {
	return gutterMarkers{
		overlap:   gutterOverlap.Render("◆"),
		annotated: annotationGutter.Render("■"), added: diffAddedGutter.Render("+"),
		deleted: diffDeletedGutter.Render("-"),
		pending: unreadGutterDot(),
	}
}

func inlineBackground(style lipgloss.Style, content string) string {
	return inlineColors(style, content, false)
}

// inlineColors applies style's background, and its foreground when
// foreground is true, across content, restoring them after inner resets.
func inlineColors(style lipgloss.Style, content string, foreground bool) string {
	return inlineColorsWithOverride(style, content, foreground, false, false)
}

// sourceLineHighlight replaces diff colors while preserving text attributes and links.
func sourceLineHighlight(style lipgloss.Style, content string) string {
	return inlineColorsWithOverride(style, content, true, true, false)
}

func inlineColorsWithOverride(style lipgloss.Style, content string, foreground, override, adjustContrast bool) string {
	bgAnsi := bgToAnsi(style.GetBackground())
	fgAnsi := ""
	if foreground {
		fgAnsi = fgToAnsi(style.GetForeground())
	}
	if bgAnsi == "" && fgAnsi == "" {
		return style.Render(content)
	}
	var patched strings.Builder
	patched.Grow(len(content) + len(bgAnsi) + len(fgAnsi))
	reapplyBg, reapplyFg := false, false
	var pen uv.Style
	var contrastAnsi string
	var wasAdjusted bool
	parser := ansi.GetParser()
	defer ansi.PutParser(parser)
	parser.SetHandler(ansi.Handler{HandleCsi: func(cmd ansi.Cmd, params ansi.Params) {
		if cmd != 'm' {
			return
		}
		if adjustContrast {
			uv.ReadStyle(params, &pen)
			background := pen.Bg
			if background == nil {
				background = style.GetBackground()
			}
			foreground := readableDiffForeground(pen.Fg, background)
			adjusted := foreground != pen.Fg
			if adjusted || wasAdjusted {
				contrastAnsi = fgToAnsi(foreground)
			}
			wasAdjusted = adjusted
		}
		if len(params) == 0 {
			reapplyBg, reapplyFg = true, true
		}
		if override {
			reapplyBg, reapplyFg = true, true
			return
		}
		for i := 0; i < len(params); i++ {
			param, _, _ := params.Param(i, 0)
			switch {
			case param == 38 || param == 48 || param == 58:
				// RGB components and palette indices are operands, not SGR commands.
				var c color.Color
				if n := ansi.ReadStyleColor(params[i:], &c); n > 0 {
					i += n - 1
					switch param {
					case 38:
						reapplyFg = false
					case 48:
						reapplyBg = false
					}
				}
			case param == 0:
				reapplyBg, reapplyFg = true, true
			case param == 49:
				reapplyBg = true
			case param == 39:
				reapplyFg = true
			case param >= 40 && param <= 47 || param >= 100 && param <= 107:
				reapplyBg = false
			case param >= 30 && param <= 37 || param >= 90 && param <= 97:
				reapplyFg = false
			}
		}
	}})
	for i := range len(content) {
		parser.Advance(content[i])
		patched.WriteByte(content[i])
		if reapplyBg {
			patched.WriteString(bgAnsi)
			reapplyBg = false
		}
		if reapplyFg {
			patched.WriteString(fgAnsi)
			reapplyFg = false
		}
		if contrastAnsi != "" {
			patched.WriteString(contrastAnsi)
			contrastAnsi = ""
		}
	}
	return bgAnsi + fgAnsi + patched.String() + "\033[0m"
}

// inlineDiffDisplayLines renders an inline diff wrapped to width.  decorate,
// when not nil, highlights search matches before wrapping.
func inlineDiffDisplayLines(segments []gitpkg.InlineSegment, isMarkdown bool, width int, base, changed lipgloss.Style, decorate func(string) (string, bool)) []string {
	if isMarkdown {
		var source strings.Builder
		for _, segment := range segments {
			source.WriteString(segment.Content)
		}
		parsed := parseMarkdownSource([]string{source.String()}, nil)
		parsed.lines[0].previewWidth = width
		return markdownDisplayRows(parsed.lines[0].render(segments, base, changed, nil), width, decorate)
	}
	var b strings.Builder
	for _, segment := range segments {
		content := displaySourceText(segment.Content)
		style := base
		if segment.Changed {
			style = changed
		}
		b.WriteString(inlineBackground(style, content))
	}
	line := b.String()
	if decorate != nil {
		line, _ = decorate(line)
	}
	return strings.Split(lipgloss.Wrap(line, width, ""), "\n")
}

func deletedDisplayLines(content, cached string, inline []gitpkg.InlineSegment, isMarkdown bool, width int, decorate func(string) (string, bool)) []string {
	if len(inline) > 0 {
		return inlineDiffDisplayLines(inline, isMarkdown, width, diffCommonTextBg, diffDeletedTextBg, decorate)
	}
	display := content
	if cached != "" {
		display = cached
	}
	display = displaySourceText(display)
	if isMarkdown {
		display = highlightMarkdown(display)
	}
	if decorate != nil {
		display, _ = decorate(display)
	}
	lines := strings.Split(lipgloss.Wrap(inlineDiffBackground(diffDeletedLineBg, display), width, ""), "\n")
	return lines
}

// tableBlock represents a contiguous range of markdown table lines.
type tableBlock struct {
	startLine int
	endLine   int
	colWidths []int
	viewport  horizontalBlockViewport
}

func detectTableBlocks(lines []markdownLine, renderedCells func(int) []string) []tableBlock {
	var blocks []tableBlock
	inTable := false
	var current tableBlock

	for i, line := range lines {
		cells := renderedCells(i + 1)
		isTable := len(cells) > 0 || line.tableSep
		if isTable {
			if !inTable {
				inTable = true
				current = tableBlock{startLine: i + 1}
			}
			current.endLine = i + 1

			if !line.tableSep {
				for len(current.colWidths) < len(cells) {
					current.colWidths = append(current.colWidths, 0)
				}
				for ci, cell := range cells {
					if width := lipgloss.Width(cell); width > current.colWidths[ci] {
						current.colWidths[ci] = width
					}
				}
			}
		} else {
			if inTable {
				blocks = append(blocks, current)
				inTable = false
			}
		}
	}
	if inTable {
		blocks = append(blocks, current)
	}
	return blocks
}

func formatTableRow(cells []string, colWidths []int, isHeader bool) string {
	pipe := mdTablePipe.Render("│")

	var parts []string
	for ci := 0; ci < len(colWidths); ci++ {
		w := colWidths[ci]
		cell := ""
		if ci < len(cells) {
			cell = cells[ci]
		}
		padded := lipgloss.NewStyle().Width(w).Render(cell)
		if isHeader {
			parts = append(parts, mdTableHeaderStyle.Render(" "+padded+" "))
		} else {
			parts = append(parts, mdTableCellStyle.Render(" "+padded+" "))
		}
	}

	return pipe + strings.Join(parts, pipe) + pipe
}

func formatTableSep(colWidths []int) string {
	pipe := mdTablePipe.Render("│")
	var parts []string
	for _, w := range colWidths {
		parts = append(parts, mdTableSepStyle.Render(strings.Repeat("─", w+2)))
	}
	return pipe + strings.Join(parts, mdTablePipe.Render("┼")) + pipe
}

func highlightInline(line string) string {
	return highlightInlineReferences(line, mdLinkStyle, mdCodeStyle, icons.Plain, nil)
}
