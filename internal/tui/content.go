package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/form"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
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

type wrappedCodeLine struct {
	content string
	width   int
	rows    []string
}

// Keep one wrapped rendering per source line.  Its styled text and width
// identify the result, including syntax colors, search marks and resizing.
func (t *FileTab) wrapCodeLine(index int, content string, width int) []string {
	if cached, ok := t.wrappedCodeLines[index]; ok && cached.content == content && cached.width == width {
		return cached.rows
	}
	rows := wrapTextRows(content, width)
	if t.wrappedCodeLines == nil {
		t.wrappedCodeLines = make(map[int]wrappedCodeLine)
	}
	t.wrappedCodeLines[index] = wrappedCodeLine{content: content, width: width, rows: rows}
	return rows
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
	if t.needsMarkdownProjection() && !t.selecting && !m.hasTextSelection() {
		attention := m.captureDiffAttention()
		origin := t.markdownOrigin(attention.target.line)
		t.syncMarkdownProjection()
		if attention.valid {
			attention.target.line = t.markdownDisplayLineAt(origin)
			defer m.restoreDiffAttention(attention)
		}
	}
	if ref := t.markdownLineOverride; ref.line != t.cursorLine || ref.side != t.cursorSide || t.cursorOnAnnotation || t.cursorOnForm {
		t.markdownLineOverride = lineRef{}
	}
	m.sourceJump.clearIfMoved(t)
	if !m.sourceFlash.story && !m.sourceFlash.matches(t) {
		m.sourceFlash.active = false
	}
	t.ensureHighlightCache()
	if !m.embedded {
		m.syncOutline()
	}
	m.prepareRenderedDisplay()
	t.moveOffHiddenMarkdownComment()
	if !m.searchingFoldedText() {
		t.revealCursorFolds()
	}
	ref := lineRef{line: t.cursorLine, side: t.cursorSide}
	if t.cursorOnAnnotation || t.cursorOnForm {
		ref = lineRef{}
	}
	t.markdown.leaveFootnote(ref)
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
		for _, c := range m.visibleThreads(t) {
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
	contentWidth := m.contentViewport.Width() - m.commentMarkerColumns(groups)
	boxWidth := m.wrappingViewportWidth() - m.sourceGutterWidth()
	if boxWidth < 20 {
		boxWidth = 20
	}

	textWidth := max(10, m.wrappingContentWidth(contentWidth)-m.sourceGutterWidth()-1)
	if m.maxWrapWidth > 0 {
		textWidth = min(textWidth, m.maxWrapWidth)
	}
	embedWidth := max(1, contentWidth-m.sourceGutterWidth()-1)
	markers := renderGutterMarkers(m.icons)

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
			tableBlocks = detectTableBlocks(t.markdown.after.lines)
		}
	}
	tableBlockMap := make(map[int]*tableBlock)
	for i := range tableBlocks {
		tb := &tableBlocks[i]
		inset := t.panelInset(tb.startLine, false)
		width, left := max(1, textWidth-2*inset), m.sourceGutterWidth()+inset
		naturalWidths := slices.Clone(tb.colWidths)
		totalWidth := tb.fitColumns(width, scrollableTableColumnLimit)
		widthKey := t.tableWidthKey(tb.startLine)
		if t.tableRowRules[widthKey] {
			tb.ruledUntil = tb.endLine
			if sort, sorted := t.markdown.tableSorts[tb.startLine]; sorted && len(sort.order) > 0 {
				// The order holds zero-based line indices.
				tb.ruledUntil = sort.order[len(sort.order)-1] + 1
			}
		}
		for col, size := range t.tableColumnWidths[widthKey] {
			if col < len(tb.colWidths) && size > 0 {
				totalWidth += size - tb.colWidths[col]
				tb.colWidths[col] = size
			}
		}
		if totalWidth > width {
			width -= 2
			left++
		}
		tb.viewport = horizontalBlockViewport{startLine: tb.startLine, endLine: tb.endLine, left: left,
			window: horizontalViewport{width: width, contentWidth: totalWidth}}
		tb.viewport.window.offset = tb.viewport.window.clamp(t.horizontalOffsets[tb.startLine])
		if !t.markdownSourceAt(tb.startLine, false) {
			tb.viewport.tableWidths = tb.colWidths
			tb.viewport.tableNaturalWidths = naturalWidths
		}
		if t.horizontalOffsets != nil {
			t.horizontalOffsets[tb.startLine] = tb.viewport.window.offset
		}
		for l := tb.startLine; l <= tb.endLine; l++ {
			if !t.markdownSourceAt(l, false) {
				tableBlockMap[l] = tb
			}
		}
	}

	var b strings.Builder
	b.Grow(len(sourceLines) * 200) // pre-allocate to reduce allocations
	layout := newRenderedContentLayout()
	layout.gutter = m.sourceGutterWidth()
	appendWrappedRow := func(row string, target contentMouseTarget, index, count int) {
		before := target.side == "old"
		textWidth := max(1, textWidth-2*target.panelInset)
		wrapWidth := 0
		continues := t.sourceRowContinues(target.line, before, index, count)
		wrapsAtFence := continues && t.markdownFenceIndent(target.line, before, textWidth) > 0
		if continues && !wrapsAtFence {
			wrapWidth = min(contentWidth-target.panelInset, textWidth+layout.gutter+target.panelInset+1)
		}
		spans := len(layout.textSpans)
		layout.appendWrappedSourceBlock(&b, row, target, wrapWidth, t.markdownHanging(target.line, before, index, textWidth))
		if wrapsAtFence && len(layout.textSpans) > spans {
			layout.textSpans[spans].wrapsAtFence = true
		}
	}
	m.appendRoundNotice(&b, &layout)
	if t.searchFile {
		notice := "Reference file: outside current changes.\n"
		if t.doc != nil && t.loadErr != nil {
			notice = "Saved reference snapshot: source unavailable.\n"
		}
		layout.appendBlock(&b, ansi.Wrap(notice, max(1, contentWidth), ""), contentMouseTarget{})
	} else if t.outsideChanges && t.doc != nil {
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
			m.appendBinaryPreview(&b, &layout)
		} else if t.searchFile {
			message := "Loading search result…"
			if t.loadErr != nil {
				message = t.loadErr.Error()
			}
			layout.appendBlock(&b, ansi.Wrap(message, max(1, contentWidth), ""), contentMouseTarget{})
		} else if t.outsideChanges {
			layout.appendBlock(&b, "\n  Added file removed — no longer part of the changes.", contentMouseTarget{})
		}
		m.contentLayout = layout
		m.contentViewport.SetContent(m.decorateTextSelection(m.decorateCommentMarkers(b.String(), &m.contentLayout, groups)))
		return
	}
	m.appendTextFilePreview(&b, &layout)
	searchPanels := m.searchingFoldedText()
	panelEnds := t.panelFooters(false, searchPanels)
	oldPanelEnds := t.panelFooters(true, searchPanels)
	appendPanelFooters := func(panels []*markdownPanel) {
		for _, panel := range panels {
			layout.appendBlock(&b, panelFooter(panel, layout.gutter, contentWidth), contentMouseTarget{})
		}
	}
	oldEndOfFileRow := -1
	renderDeleted := func(afterLine int) {
		dels := t.deletedAfter[afterLine]
		cachedHL := t.deletedLineCache[afterLine]
		for di, del := range dels {
			if t.foldLineHidden(lineRef{line: del.OldLineNum, side: "old"}, m.searchingFoldedText()) {
				continue
			}
			inset := t.panelInset(del.OldLineNum, true)
			target := contentMouseTarget{line: del.OldLineNum, side: "old", panelInset: inset}
			textWidth := max(1, textWidth-2*inset)
			embedWidth := max(1, embedWidth-2*inset)
			contentWidth := max(1, contentWidth-inset)
			isCursor := t.sourceCursorOn(lineRef{line: del.OldLineNum, side: "old"})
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
			num := numStyle.Render(fmt.Sprintf("%d", t.previewCursorRef(lineRef{line: del.OldLineNum, side: "old"}).line))
			var cached string
			if di < len(cachedHL) {
				cached = cachedHL[di]
			}
			decorate := m.sourceLineDecorator(t, lineRef{side: "old", line: del.OldLineNum}, del.Content)
			var rows []string
			if embedded := m.wikiEmbedRows(del.OldLineNum, true, embedWidth, del.Inline); len(embedded) > 0 {
				layout.appendWikiEmbedRows(&b, embedded, m.sourceRowGutter(del.OldLineNum, true, 0, marker, num), del.Content, target)
			} else if isMarkdown && t.previewLineHidden(del.OldLineNum, true) {
				// The closing line carries this expression's image.
			} else if isMarkdown {
				content := t.markdownDisplayLine(del.OldLineNum, true, del.Content, del.Inline, m.imageSpans(del.OldLineNum, true))
				if len(del.Inline) == 0 && !t.markdownParsedLine(del.OldLineNum, true).hasOwnBackground() {
					content = inlineDiffBackground(diffDeletedLineBg, content)
				}
				rows = t.markdownWrapRows(del.OldLineNum, true, content, textWidth, decorate)
			} else {
				rows = deletedDisplayLines(del.Content, cached, del.Inline, textWidth, t.inlineDiffCommonStyle(true), decorate)
			}
			for wi, content := range rows {
				if isSidebarHighlight {
					content = sourceLineHighlight(sidebarHighlightBg, content)
				}
				appendWrappedRow(m.sourceRowGutter(del.OldLineNum, true, wi, marker, num)+content, target, wi, len(rows))
			}
			if len(rows) > 0 && t.noFinalNewline(del.OldLineNum, true) {
				oldEndOfFileRow = len(layout.rows) - 1
			}
			if tail := m.markdownHeadingTail(del.OldLineNum, true, contentWidth-layout.gutter-inset); tail != "" {
				layout.appendBlock(&b, strings.Repeat(" ", layout.gutter+inset)+tail, target)
			}
			if rows := m.markdownFencePreviewRows(lineRef{line: del.OldLineNum, side: "old"}, contentWidth); len(rows) > 0 {
				layout.appendBlock(&b, strings.Join(rows, "\n"), target)
			}
			if images := m.renderMarkdownImages(del.OldLineNum, true); images != "" {
				layout.appendBlock(&b, images, target)
			}
			appendPanelFooters(oldPanelEnds[del.OldLineNum])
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
	var firstFormLine formDisplay
	endOfFileRow := -1
	frontmatter := m.compactFrontmatter()
	for slot, i := range m.lineOrder(t) {
		line := t.doc.Lines[i]
		lineNum := i + 1
		inset := t.panelInset(lineNum, false)
		lineTarget := contentMouseTarget{line: lineNum, endOfFile: lineNum > sourceLineCount, panelInset: inset}
		if t.viewPage != nil && lineTarget.endOfFile {
			continue
		}

		// Render deleted lines that appear before this line
		renderDeleted(lineNum - 1)
		if frontmatter != nil && lineNum <= frontmatter.end {
			if lineNum == 1 {
				m.appendCompactFrontmatter(&b, &layout, frontmatter, contentWidth)
			}
			continue
		}
		if !t.doc.HasLine(lineNum) {
			if lineNum == 1 || t.doc.HasLine(lineNum-1) {
				m.renderContextGap(&layout, &b, "       ⋯ context not included in diff", lineNum, contentWidth)
			}
			continue
		}

		if t.foldLineHidden(lineRef{line: lineNum}, m.searchingFoldedText()) || t.markdownCommentLineHidden(lineNum) {
			continue
		}
		textWidth := max(1, textWidth-2*inset)
		embedWidth := max(1, embedWidth-2*inset)
		contentWidth := max(1, contentWidth-inset)

		isCursor := t.sourceCursorOn(lineRef{line: lineNum})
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
		decorate := m.sourceLineDecorator(t, lineRef{line: lineNum}, line)
		highlight := func(s string) string {
			if decorate != nil {
				s, _ = decorate(s)
			}
			return s
		}

		unanswered := false
		group := -1
		if !t.markdownSourceAt(lineNum, false) && formDoc != nil && formItem != nil && formItem.SelectAll == nil {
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
		sourceNumber := t.markdownOrigin(t.previewCursorRef(lineRef{line: lineNum}).line).source
		if t.folderIndex {
			sourceNumber = t.folderLineNumber(sourceNumber)
		}
		var numStr string
		if sourceNumber > 0 {
			numStr = t.renderLineNumber(sourceNumber)
		} else {
			numStr = lineNumStyle.Render("")
		}
		rank := m.rankMove(t, lineNum)
		if tableBlockMap[lineNum] != nil {
			rank = min(1, max(-1, slot-i))
		}
		if sourceNumber > 0 && (isCursor || isSelected || rank != 0) {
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
			numStr = numStyle.Render(strconv.Itoa(sourceNumber))
		}

		// Check if this line is part of a table block
		firstSourceRow := len(layout.rows)
		if lineTarget.endOfFile {
			layout.appendBlock(&b, "", lineTarget)
		} else if t.previewLineHidden(lineNum, false) {
			// Preserve annotations while replacing this source with its image.
		} else if embedded := m.wikiEmbedRows(lineNum, false, embedWidth, inlineChanges); len(embedded) > 0 {
			layout.appendWikiEmbedRows(&b, embedded, m.sourceRowGutter(lineNum, false, 0, marker, numStr), line, lineTarget)
		} else if _, inTable := tableBlockMap[lineNum]; len(inlineChanges) > 0 && !isSidebarHighlight && !inTable {
			var rows []string
			if isMarkdown {
				content := t.markdownDisplayLine(lineNum, false, line, inlineChanges, m.documentLinkSpans(lineNum, false))
				rows = t.markdownWrapRows(lineNum, false, content, textWidth, decorate)
			} else {
				rows = inlineDiffDisplayLines(inlineChanges, textWidth, t.inlineDiffCommonStyle(false), diffAddedTextBg, decorate)
			}
			for wi, styledLine := range rows {
				appendWrappedRow(m.sourceRowGutter(lineNum, false, wi, marker, numStr)+styledLine, lineTarget, wi, len(rows))
			}
		} else if tb, inTable := tableBlockMap[lineNum]; inTable {
			var rows []string
			var columns [][]tableCellFragment
			ruled := false
			if t.markdown.after.lines[lineNum-1].tableSep {
				rows = []string{formatTableSep(tb.colWidths)}
			} else {
				isHeader := lineNum == tb.startLine
				cells := t.markdownTableCells(lineNum, m.documentLinkSpans(lineNum, false), inlineChanges)
				m.highlightTableCells(t.markdown.after, lineRef{line: lineNum}, cells)
				columns = wrapTableCells(cells, tb.colWidths, &t.markdown.after.lines[lineNum-1])
				focusColumn := m.tableFocusColumn(t, tb, lineNum)
				for row := range tableRowHeight(columns) {
					cells := tableRowCells(columns, row)
					if !isHeader {
						rows = append(rows, formatTableRowWithMarker(cells, tb.colWidths, false, -1, "", focusColumn))
						continue
					}
					var sorted *tableSort
					if sort, ok := t.markdown.tableSorts[lineNum]; ok && row == 0 {
						sorted = &sort
					}
					rows = append(rows, formatHeaderRow(cells, tb.colWidths, sorted, m.icons, focusColumn))
				}
				if ruled = !isHeader && tb.ruledUntil != 0 && lineNum != tb.ruledUntil; ruled {
					rows = append(rows, formatTableSep(tb.colWidths))
				}
			}

			firstRow := len(layout.rows)
			var wrappedLines []string
			divider := m.tableResizeDivider(t, tb)
			for _, row := range rows {
				if divider > 0 {
					row = replaceSourceCell(row, divider, sourceSelectionDivider())
				}
				if isSidebarHighlight {
					row = inlineBackground(sidebarHighlightBg, row)
				} else if isChanged && len(inlineChanges) == 0 {
					row = inlineDiffBackground(diffChangedLineBg, row)
				}
				if columns != nil && (!ruled || len(wrappedLines) < len(rows)-1) {
					row = m.paintTableSelection(t, tb, lineNum, row)
				}
				wrappedLines = append(wrappedLines, row)
			}
			for wi, row := range wrappedLines {
				target := lineTarget
				prefix := m.sourceRowGutter(lineNum, false, min(wi, 1), marker, numStr)
				if ruled && wi == len(wrappedLines)-1 {
					// The line between rows continues no text.
					prefix = strings.Repeat(" ", ansi.StringWidth(prefix))
					target.tableRule = true
				}
				if columns == nil {
					layout.addTextSpan(len(layout.rows), 0, 0, prefix+row, lineTarget)
					span := &layout.textSpans[len(layout.textSpans)-1]
					span.literal = true
					span.left = tb.viewport.left - tb.viewport.window.offset
					span.clipLeft, span.clipRight = tb.viewport.left, tb.viewport.left+tb.viewport.window.width
				}
				layout.appendBlock(&b, prefix+tb.viewport.render(row), target)
			}
			if columns != nil {
				layout.addTableSpans(firstRow, 0, columns, tb.colWidths, &t.markdown.after.lines[lineNum-1], lineTarget, tb.viewport)
				if match := m.tableSearchMatch(lineNum, firstRow, columns, tb.colWidths); match != nil {
					tb.viewport.match = match
				}
			}
		} else if formLine, interactive := m.formDisplayLine(lineNum, line, formBackground, showCursor && isCursor, firstFormLine); interactive {
			if formItem != nil && lineNum == formItem.Line {
				firstFormLine = formLine
			}
			width, left := textWidth, m.sourceGutterWidth()+inset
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
			rows := (proseLayout{}).indentedRows(highlight(formLine.content), width, formLine.labelX, func(string) string {
				return firstFormLine.labelIndent(formLine.labelX, formBackground)
			})
			for wi, row := range rows {
				if focus != nil || isSidebarHighlight {
					row = inlineBackground(formBackground, row)
				}
				if formLine.controlX >= 0 {
					plain := ansi.Strip(row)
					start := lipgloss.Width(plain[:len(plain)-len(strings.TrimLeft(plain, " \t"))])
					if wi == 0 {
						start = formLine.controlX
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
				if t.markdownBreak > 0 && t.markdownOrigin(lineNum).source == t.markdownBreak+1 && !t.markdownSourceAt(lineNum, false) {
					displayLine = m.folderNoteSeparator(t.path, ansi.StringWidth(displayLine))
					plain, measured = "", false
				}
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
			if decorate != nil {
				width = ansi.StringWidth(displayLine)
			}
			if isSidebarHighlight {
				displayLine = inlineBackground(sidebarHighlightBg, displayLine)
			} else if isChanged && !t.markdownParsedLine(lineNum, false).hasOwnBackground() {
				displayLine = inlineDiffBackground(diffChangedLineBg, displayLine)
			}

			// Reuse the measured line when it fits the available width.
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
					rows = t.wrapCodeLine(i, displayLine, textWidth)
				}
				for wi, wl := range rows {
					appendWrappedRow(m.sourceRowGutter(lineNum, false, wi, marker, numStr)+wl, lineTarget, wi, len(rows))
				}
			}
		}

		if (lineNum == t.doc.LineCount() && t.doc.Known == nil || t.noFinalNewline(lineNum, false)) && len(layout.rows) > firstSourceRow &&
			(!lineTarget.endOfFile || showCursor && isCursor) {
			endOfFileRow = len(layout.rows) - 1
		}
		if tail := m.markdownHeadingTail(lineNum, false, contentWidth-layout.gutter-inset); tail != "" {
			layout.appendBlock(&b, strings.Repeat(" ", layout.gutter+inset)+tail, lineTarget)
		}
		// Render inline annotations after this line
		if rows := m.markdownFencePreviewRows(lineRef{line: lineNum}, contentWidth); len(rows) > 0 {
			layout.appendBlock(&b, strings.Join(rows, "\n"), lineTarget)
		}
		if images := m.renderMarkdownImages(lineNum, false); images != "" {
			layout.appendBlock(&b, images, lineTarget)
		}
		appendPanelFooters(panelEnds[lineNum])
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
	if t.doc.Known != nil && !t.noFinalNewline(t.doc.LineCount(), false) {
		m.renderContextGap(&layout, &b, "       ⋯ remaining context not included in diff", t.doc.LineCount()+1, contentWidth)
	}
	if t.viewPage != nil {
		line := t.viewMoreLine()
		label := "Load more"
		if m.browsing.pendingPage == t.viewPage {
			label = "Loading more…"
		}
		m.renderExpandableGap(&layout, &b, label, line, contentWidth, m.contextActions(t, line))
	}

	m.mapMathRanges(&layout)
	m.contentLayout = layout
	content := addFormGroupBrackets(b.String(), bracketRows, len(formGroups))
	content = decorateEndOfFile(content, oldEndOfFileRow, layout.gutter, contentWidth, m.icons.EOF())
	if t.viewPage == nil {
		content = decorateEndOfFile(content, endOfFileRow, layout.gutter, contentWidth, m.icons.EOF())
	}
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

	border := lipgloss.RoundedBorder()
	showLocalBadge := false
	var borderColor color.Color = commentBorderColor
	if focused {
		borderColor = commentFocusedBorderColor
	}
	if m.isPRReview() {
		if c, _ := m.driftedComment(ann.id); m.session.CJ.LocalPRThread(m.tab().path, c) {
			showLocalBadge = collapsed
			borderColor = aiThreadStyle().GetForeground()
			if focused {
				border.Top, border.Bottom = "━", "━"
			}
		}
	}
	rail := lipgloss.NewStyle().Foreground(borderColor)
	if collapsed {
		border.TopLeft, border.TopRight = "╶", "╴"
		if ann.resolved {
			border.TopLeft, border.Top, border.TopRight = "╺", "━", "╸"
		}
	}
	if maxWidth < 4 {
		return strings.Repeat(" ", m.sourceGutterWidth()) + rail.Render(border.TopLeft) + "\n", commentHeaderRegion{}
	}
	header, button := m.renderInlineCommentHeader(m.inlineCommentLabels(ann, lineLabel, showLocalBadge), ann, focused, collapsed, maxWidth, border, rail)
	box := header
	if !collapsed {
		key := threadViewKey{path: m.tab().path, id: ann.id}
		width := maxWidth - 2
		thread := m.renderThread(key, ann.author, ann.body, ann.replies, max(1, width), focused)
		scroll := m.threadScrolls[key]
		var thumb scrollThumb
		if thread.rangeLabel != "" {
			page := scroll.height
			thumb = newScrollThumb(0, scroll.maxOffset+scroll.height, page, scroll.offset)
			button.scrollbar = mouseRect{left: maxWidth - 1, right: maxWidth, top: 1, bottom: 1 + page}
		}
		for i := range thread.actions {
			thread.actions[i].rect.translate(1, 1)
		}
		button.threadActions = thread.actions
		rows := strings.Split(thread.text, "\n")
		for i, row := range rows {
			row = ansi.Truncate(row, width, "")
			rows[i] = row + strings.Repeat(" ", width-lipgloss.Width(row))
		}
		bottom := renderScrollRangeBottom(maxWidth, border, rail, thread.rangeLabel)
		box = renderPaneWithBottom(header, strings.Join(rows, "\n"), bottom, border, rail, thumb)
	}

	var prefix string
	if focused {
		cursor := lipgloss.NewStyle().Width(min(2, m.sourceGutterWidth())).Render(cursorMarker.Render(">"))
		prefix = cursor + strings.Repeat(" ", max(0, m.sourceGutterWidth()-2))
	} else {
		prefix = strings.Repeat(" ", m.sourceGutterWidth())
	}

	var b strings.Builder
	for line := range strings.SplitSeq(box, "\n") {
		b.WriteString(prefix + line + "\n")
	}
	button.translate(m.sourceGutterWidth(), 0)
	return b.String(), button
}

func (m AppModel) inlineCommentLabels(ann annotation, lineLabel string, showLocalBadge bool) []string {
	ld := lipgloss.LightDark(terminalIsDark)
	style := lipgloss.NewStyle().
		Foreground(ld(lipgloss.Color("#34485B"), lipgloss.Color("#B6C5D3"))).
		Background(inlineCommentHeaderBackground())
	divider := style.Foreground(ld(lipgloss.Color("#617589"), lipgloss.Color("#8393A4"))).Render(m.icons.Glyph(icons.DividerRight, "›"))
	label := m.icons.Join(m.icons.Glyph(icons.CommentDiscussion, "💬"), "")
	start := m.edge(icons.PillLeft, style.GetBackground(), lipgloss.NewStyle()) + style.Render(label)
	if len(ann.replies) > 0 {
		count := strconv.Itoa(len(ann.replies) + 1)
		if m.icons {
			badge := style.Background(ld(lipgloss.Color("#C4D4E7"), lipgloss.Color("#43546A")))
			start += renderPill(m.icons, badge.GetBackground(), style, badge.Render(count))
		} else {
			start += style.Render("(" + count + ")")
		}
		start += style.Render(" ")
	}
	end := m.headerRightDivider(style, lipgloss.NewStyle())
	if showLocalBadge {
		end = m.localCommentBadge(style)
	}
	lineText := style.Render(lineLabel)
	if ann.hasQuote && !ann.drifted {
		color := readableDiffForeground(quoteLinkColor(), style.GetBackground())
		lineText = linkedText(commentNavigationURI("quote", ann.id), style.Foreground(color).Underline(true).Render(lineLabel))
	}
	location := start + divider + style.Render(" ") + lineText + style.Render(" ")
	commentOnly := start + end
	lineOnly := location + end
	full := lineOnly
	if ann.round > 0 {
		full = location + divider + style.Render(fmt.Sprintf(" Round %d ", ann.round)) + end
	}
	return []string{full, lineOnly, commentOnly}
}

func (m *AppModel) renderInlineCommentHeader(labels []string, ann annotation, focused, collapsed bool, width int, border lipgloss.Border, rail lipgloss.Style) (string, commentHeaderRegion) {
	background := inlineCommentHeaderBackground()
	pill := func(body string) string { return renderPill(m.icons, background, rail, body) }
	resolveStyle := resolutionStyle(ann.resolved).Background(background)
	navStyle := commentNavButtonStyle.Background(background)
	deleteStyle := closeButtonStyle.Background(background)
	if !terminalIsDark {
		resolveStyle = resolveStyle.Foreground(lipgloss.Color("#685000"))
		if ann.resolved {
			resolveStyle = resolveStyle.Foreground(lipgloss.Color("#2B5E3C"))
		}
		navStyle = navStyle.Foreground(lipgloss.Color("#315473"))
		deleteStyle = deleteStyle.Foreground(lipgloss.Color("#893E43"))
	}
	resolve := func(text string) string {
		return pill(renderResolutionWithStyle(ann.resolved, text, true, focused && !m.readOnly, m.icons, resolveStyle))
	}
	up := pill(navStyle.Render("↑"))
	down := pill(navStyle.Render("↓"))
	deleteButton := pill(deleteStyle.Render(m.icons.Trash()))
	resolution := resolve("Resolve")
	actionsWidth := lipgloss.Width(resolution) + 1 + lipgloss.Width(deleteButton)
	arrowsWidth := 2 + lipgloss.Width(up) + lipgloss.Width(down)
	arrows := lipgloss.Width(labels[0])+actionsWidth+arrowsWidth+5 <= width
	if arrows {
		actionsWidth += arrowsWidth
	}
	if actionsWidth > width-4 {
		resolution = resolve("")
		actionsWidth = lipgloss.Width(resolution) + 1 + lipgloss.Width(deleteButton)
	}
	if actionsWidth > width-4 {
		return fillTabRow(labels[len(labels)-1], width, 1, border, rail), commentHeaderRegion{}
	}
	var label string
	for _, option := range labels {
		if lipgloss.Width(option) <= width-4-actionsWidth {
			label = option
			break
		}
	}
	railLine := rail.Render(border.Top)
	header := rail.Render(border.TopLeft)
	if collapsed || m.icons == icons.Plain || label == "" {
		header += railLine
	}
	header += label
	header += rail.Render(strings.Repeat(border.Top, width-lipgloss.Width(header)-actionsWidth-2))
	var region commentHeaderRegion
	appendAction := func(action string, hit *mouseRect) {
		x := lipgloss.Width(header)
		*hit = mouseRect{left: x, right: x + lipgloss.Width(action), bottom: 1}
		header += action
	}
	appendAction(resolution, &region.resolve)
	if arrows {
		header += railLine
		appendAction(up, &region.up)
		header += railLine
		appendAction(down, &region.down)
	}
	header += railLine
	if m.canDeleteComment(ann.id) {
		appendAction(deleteButton, &region.delete)
	} else {
		header += rail.Render(strings.Repeat(border.Top, lipgloss.Width(deleteButton)))
	}
	return header + rail.Render(border.Top+border.TopRight), region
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

// renderResolution renders the thread status followed by label.  With
// accessKey, the first letter of label is underlined as the toggle key.
func renderResolution(resolved bool, label string, accessKey, focused bool, symbols icons.Set) string {
	return renderResolutionWithStyle(resolved, label, accessKey, focused, symbols, resolutionStyle(resolved).Background(buttonBackground))
}

func resolutionStyle(resolved bool) lipgloss.Style {
	if resolved {
		return resolvedBadge
	}
	return inlineLabelComment.Foreground(lipgloss.Yellow)
}

func renderResolutionWithStyle(resolved bool, label string, accessKey, focused bool, symbols icons.Set, style lipgloss.Style) string {
	// Match the two-cell resolved mark so the button stays put when toggled.
	mark := symbols.Glyph(icons.Unchecked, " ☐")
	if resolved {
		mark = symbols.ResolvedComment()
	}
	if accessKey {
		style = style.Bold(focused)
	}
	switch {
	case label == "":
		return style.Render(mark)
	case accessKey:
		return style.Render(symbols.Join(mark, "")) + renderAccessKey(label, style)
	default:
		return style.Render(symbols.Join(mark, label))
	}
}

// renderCommentHeader appends the right-aligned action group
// "☐ Resolve ↑ / ↓ x" to label.  Both resolution states reserve the same
// width, and the delete slot stays blank on comments that cannot be deleted, so
// the buttons line up across threads.  When the label row is too narrow,
// the arrows go first; the rest moves to its own row only when it does not
// fit either.
func renderCommentHeader(label string, resolved, deletable, focused bool, width int, symbols icons.Set) (string, commentHeaderRegion) {
	resolveLabel := "Resolve"
	if resolved {
		resolveLabel = "Resolved"
	}
	resolve := renderResolution(resolved, resolveLabel, true, focused, symbols)
	resolveWidth := lipgloss.Width(symbols.Join(symbols.ResolvedComment(), "Resolved"))
	group := func(arrows bool) (string, commentHeaderRegion) {
		actions := lipgloss.NewStyle().Width(resolveWidth).Render(resolve)
		region := commentHeaderRegion{resolve: mouseRect{right: resolveWidth, bottom: 1}}
		end := resolveWidth
		if arrows {
			actions += " " + commentNavButtonStyle.Render("↑") + commentLineStyle.Render(" / ") + commentNavButtonStyle.Render("↓")
			region.up = mouseRect{left: end + 1, right: end + 3, bottom: 1}
			region.down = mouseRect{left: end + 4, right: end + 6, bottom: 1}
			end += 6
		}
		deleteButton := closeButtonStyle.Render(symbols.Trash())
		if deletable {
			actions += " " + deleteButton
			region.delete = mouseRect{left: end + 1, right: end + 1 + lipgloss.Width(deleteButton), bottom: 1}
		} else {
			actions += strings.Repeat(" ", 1+lipgloss.Width(deleteButton))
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

func markdownHeadingStyle(level int) lipgloss.Style {
	if level >= 1 && level <= len(mdHeadingStyles) {
		return mdHeadingStyles[level-1]
	}
	return lipgloss.NewStyle()
}

// gutterMarkers holds the left gutter markers rendered once per rebuild.
type gutterMarkers struct {
	added, deleted, pending, comment string
}

func commentGutterLines(t *FileTab) map[lineRef]bool {
	lines := make(map[lineRef]bool)
	if t.state != nil {
		for _, c := range t.state.Comments {
			if !c.Resolved && !isGeneralCommentScope(c.Scope) && !commentDrifted(t, c) {
				lines[commentLocation(t, c)] = true
			}
		}
	}
	return lines
}

func (m gutterMarkers) forLine(unresolved, unanswered bool, fallback string) string {
	if unanswered {
		return m.pending
	}
	if unresolved {
		return m.comment
	}
	return fallback
}

func unreadGutterDot() string {
	return unreadDotStyle.Render("●")
}

func renderGutterMarkers(symbols icons.Set) gutterMarkers {
	return gutterMarkers{
		added:   diffAddedGutter.Render("+"),
		deleted: diffDeletedGutter.Render("-"),
		pending: unreadGutterDot(),
		comment: unreadDotStyle.Render(symbols.CommentBubble()),
	}
}

func inlineBackground(style lipgloss.Style, content string) string {
	return inlineColors(style, content, false)
}

// inlineColors applies style's background, and its foreground when
// foreground is true, across content, restoring them after inner resets.
func inlineColors(style lipgloss.Style, content string, foreground bool) string {
	return paintInlineColors(style, content, inlineColorOptions{foreground: foreground})
}

// sourceLineHighlight replaces diff colors while preserving text attributes and links.
func sourceLineHighlight(style lipgloss.Style, content string) string {
	return paintInlineColors(style, content, inlineColorOptions{foreground: true, override: true})
}

type inlineColorOptions struct {
	foreground, override, adjustContrast, markdownCursor, underline bool
}

func paintInlineColors(style lipgloss.Style, content string, opts inlineColorOptions) string {
	bgAnsi := bgToAnsi(style.GetBackground())
	fgAnsi := ""
	if opts.foreground {
		fgAnsi = fgToAnsi(style.GetForeground())
	}
	underlineAnsi := ""
	if opts.underline {
		underlineAnsi = ansi.Style{}.Underline(true).String()
	}
	if bgAnsi == "" && fgAnsi == "" && underlineAnsi == "" {
		return style.Render(content)
	}
	var patched strings.Builder
	patched.Grow(len(content) + len(bgAnsi) + len(fgAnsi))
	var nextBg, nextFg, nextUnderline string
	var focusedCode color.Color
	var focusedCodeFg string
	if opts.markdownCursor {
		focusedCode = focusedInlineCodeBackground()
		focusedCodeFg = fgToAnsi(focusedCode)
	}
	var pen uv.Style
	var contrastAnsi string
	var wasAdjusted bool
	var offset int
	parser := ansi.GetParser()
	defer ansi.PutParser(parser)
	parser.SetHandler(ansi.Handler{HandleCsi: func(cmd ansi.Cmd, params ansi.Params) {
		if cmd != 'm' {
			return
		}
		nextUnderline = underlineAnsi
		next := content[offset+1:]
		if opts.adjustContrast || opts.markdownCursor || opts.override {
			uv.ReadStyle(params, &pen)
		}
		codeEdge := isInlineCodeEdge(next, pen)
		if opts.adjustContrast {
			background := pen.Bg
			// Code edges and swatch markers use the foreground as a fill.
			adjust := !codeEdge && !isSwatchMarker(next)
			if opts.markdownCursor {
				focused := focusedMarkdownBackground(background, style.GetBackground(), focusedCode)
				adjust = adjust && background != nil && focused != background
				background = focused
			} else if opts.override || background == nil {
				background = style.GetBackground()
			}
			foreground := pen.Fg
			if adjust {
				foreground = readableDiffForeground(foreground, background)
			}
			adjusted := foreground != pen.Fg
			if adjusted || wasAdjusted {
				contrastAnsi = fgToAnsi(foreground)
			}
			wasAdjusted = adjusted
		}
		if len(params) == 0 {
			nextBg, nextFg = bgAnsi, fgAnsi
		}
		if opts.override {
			nextBg, nextFg = bgAnsi, fgAnsi
			if codeEdge && opts.foreground {
				nextBg = ansi.Style{}.DefaultBackgroundColor().String()
				nextFg = fgToAnsi(style.GetBackground())
			}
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
						nextFg = ""
						if opts.markdownCursor && codeEdge && mdCodeStyle.GetBackground() == color.RGBAModel.Convert(c) {
							nextFg = focusedCodeFg
						}
					case 48:
						nextBg = ""
						if opts.markdownCursor {
							if focused := focusedMarkdownBackground(c, style.GetBackground(), focusedCode); focused != c {
								nextBg = bgToAnsi(focused)
							}
						}
					}
				}
			case param == 0:
				nextBg, nextFg = bgAnsi, fgAnsi
			case param == 49:
				nextBg = bgAnsi
			case param == 39:
				nextFg = fgAnsi
			case param >= 40 && param <= 47 || param >= 100 && param <= 107:
				nextBg = ""
			case param >= 30 && param <= 37 || param >= 90 && param <= 97:
				nextFg = ""
			}
		}
	}})
	for offset = range len(content) {
		parser.Advance(content[offset])
		patched.WriteByte(content[offset])
		if nextBg != "" || nextFg != "" || nextUnderline != "" {
			patched.WriteString(nextBg)
			patched.WriteString(nextFg)
			patched.WriteString(nextUnderline)
			nextBg, nextFg, nextUnderline = "", "", ""
		}
		if contrastAnsi != "" {
			patched.WriteString(contrastAnsi)
			contrastAnsi = ""
		}
	}
	return bgAnsi + fgAnsi + underlineAnsi + patched.String() + "\033[0m"
}

// inlineDiffDisplayLines renders an inline diff wrapped to width.  decorate,
// when not nil, highlights search matches before wrapping.
func inlineDiffDisplayLines(segments []gitpkg.InlineSegment, width int, base, changed lipgloss.Style, decorate func(string) (string, bool)) []string {
	var b strings.Builder
	for _, segment := range segments {
		content := displaySourceText(strings.ReplaceAll(segment.Content, "\x1b", "^["))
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
	return wrapTextRows(line, width)
}

func deletedDisplayLines(content, cached string, inline []gitpkg.InlineSegment, width int, base lipgloss.Style, decorate func(string) (string, bool)) []string {
	if len(inline) > 0 {
		return inlineDiffDisplayLines(inline, width, base, diffDeletedTextBg, decorate)
	}
	display := content
	if cached != "" {
		display = cached
	}
	display = displaySourceText(display)
	if decorate != nil {
		display, _ = decorate(display)
	}
	return wrapTextRows(inlineDiffBackground(diffDeletedLineBg, display), width)
}
