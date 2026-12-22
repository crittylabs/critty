package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
)

const diffColumnMinimum = gutterWidth + 12

type diffLine struct {
	ref     lineRef
	oldLine int // nonzero for unchanged lines shared by both sides
	text    string
	styled  string
	changed bool
	inline  []gitpkg.InlineSegment
	before  *diffLine // original text of a whitespace-equivalent replacement
}

type diffRow struct{ before, after *diffLine }
type diffHunk []diffRow

type diffMouseRow struct {
	left, right contentMouseTarget
	split       int
}

// navigableDiffRows includes a selectable row for each omitted run in a PR patch.
func (m *AppModel) navigableDiffRows(t *FileTab) []diffRow {
	var rows []diffRow
	next := 1
	for _, hunk := range diffHunks(t) {
		if m.expandableContext(t) && !t.doc.HasLine(next) {
			for _, action := range m.contextRow(t, next) {
				rows = append(rows, diffRow{after: &diffLine{ref: action}})
			}
		}
		for _, row := range hunk {
			if row.before != nil && (row.before.ref.side != "old" || t.foldLineHidden(row.before.ref, m.searchingFoldedText())) {
				row.before = nil
			}
			if row.after != nil && t.foldLineHidden(row.after.ref, m.searchingFoldedText()) {
				row.after = nil
			}
			if row.before != nil || row.after != nil {
				rows = append(rows, row)
			}
		}
		next = afterHunk(hunk, next)
	}
	if m.expandableContext(t) {
		for _, action := range m.contextRow(t, t.doc.LineCount()+1) {
			rows = append(rows, diffRow{after: &diffLine{ref: action}})
		}
	}
	return rows
}

func afterHunk(hunk diffHunk, next int) int {
	for _, row := range hunk {
		if row.after != nil {
			next = row.after.ref.line + 1
		}
	}
	return next
}

func (m *AppModel) diffVisualLines(t *FileTab) []lineRef {
	return diffRowRefs(m.navigableDiffRows(t))
}

func diffRowRefs(rows []diffRow) []lineRef {
	var lines []lineRef
	for _, row := range rows {
		if row.before != nil && row.before.ref.side == "old" {
			lines = append(lines, row.before.ref)
		}
		if row.after != nil {
			lines = append(lines, row.after.ref)
		}
	}
	return lines
}

func (m *AppModel) adjacentDiffLine(t *FileTab, step int) (lineRef, bool) {
	rows := m.navigableDiffRows(t)
	var stops map[lineRef]lineRef
	if len(t.markdownImages) > 0 {
		stops = t.previewNavigationRepresentatives(diffRowRefs(rows))
	}
	current := lineRef{line: t.cursorLine, side: t.cursorSide}
	index := -1
	for i, row := range rows {
		if row.before != nil && row.before.ref == current || row.after != nil && row.after.ref == current {
			index = i
			break
		}
	}
	if index < 0 && t.cursorLine != 0 {
		return lineRef{}, false
	}
	for next := index + step; next >= 0 && next < len(rows); next += step {
		row := rows[next]
		line := row.after
		if current.side == "old" && row.before != nil || line == nil {
			line = row.before
		}
		if m.previewNavigationStop(t, current, line.ref, stops) {
			return line.ref, true
		}
	}
	return lineRef{}, false
}

func (m *AppModel) moveDiffSide(before bool) tea.Cmd {
	t := m.tab()
	current := lineRef{line: t.cursorLine, side: t.cursorSide}
	for _, hunk := range diffHunks(t) {
		for _, row := range hunk {
			if row.before != nil && row.before.ref == current || row.after != nil && row.after.ref == current {
				line := row.after
				if before {
					line = row.before
				}
				if line != nil {
					if t.selecting {
						if warning := t.extendingLineSelection(line.ref); warning != "" {
							return m.flashWarning(warning)
						}
						return nil
					}
					t.cursorLine, t.cursorSide = line.ref.line, line.ref.side
					t.cursorOnAnnotation, t.cursorOnForm = false, false
					m.rebuildContent()
					m.scrollToCursor()
				}
				return nil
			}
		}
	}
	return nil
}

func (m *AppModel) contentMouseTargetAt(x, y int) (contentMouseTarget, bool) {
	if y >= 0 && y < len(m.contentLayout.columns) {
		row := m.contentLayout.columns[y]
		if row.split > 0 {
			target := row.left
			if x >= row.split+3 {
				target = row.right
			} else if x >= row.split {
				return contentMouseTarget{}, false
			}
			return target, target.line > 0
		}
	}
	target, ok := m.contentMouseTarget(y)
	return target, ok && (target.line > 0 || target.annotation || target.drifted)
}

func (m *AppModel) contentColumnOffset(x, y int) int {
	if y >= 0 && y < len(m.contentLayout.columns) {
		if split := m.contentLayout.columns[y].split; split > 0 && x >= split+3 {
			return x - split - 3
		}
	}
	return x
}

func (m *AppModel) alternateDiff(t *FileTab) bool {
	return (t.roundDiff != nil || m.multiFile && (t.diff != nil || t.status == "untracked")) && t.doc != nil && !t.isBinary &&
		m.split && m.wrappingViewportWidth() >= 2*diffColumnMinimum+3
}

func (m AppModel) supportsSplit() bool {
	return !m.treeReview() && (m.multiFile || len(m.tabs) > 0 && (m.tab().roundDiff != nil || m.documentPatch(m.tab()) != nil))
}

func (m AppModel) splitButton() string {
	if !m.supportsSplit() {
		return ""
	}
	glyph := m.icons.Glyph(icons.UnifiedDiff, "▤")
	if m.split {
		glyph = m.icons.Glyph(icons.SplitDiff, "◨")
	}
	return diffControlStyle().Render(glyph)
}

func diffControlStyle() lipgloss.Style {
	return reviewBarStyle.Bold(true)
}

type diffHeaderControls struct {
	prefix, split, whitespaceMarker, scope, commit string
	whitespace                                     bool
}

func (c diffHeaderControls) text() string {
	return c.prefix + c.split + c.whitespaceMarker + c.scope + c.commit
}

func (m AppModel) diffControls() diffHeaderControls {
	if m.treeReview() {
		return diffHeaderControls{}
	}
	c := diffHeaderControls{split: m.splitButton(), whitespace: m.whitespaceButton() != ""}
	c.scope = m.scopeButton()
	c.commit = m.commitButton()
	if !c.whitespace && c.split == "" && c.scope == "" {
		return c
	}
	style := diffControlStyle()
	c.prefix = style.Render("Diff:")
	if c.whitespace && c.split != "" {
		marker := " "
		if m.ignoreWhitespace {
			marker = "↹"
		}
		c.whitespaceMarker = style.Render(marker)
	}
	return c
}

func (m AppModel) layoutDiffControls(header string, layout *renderedScreenLayout) {
	c := m.diffControls()
	control := c.text()
	if control == "" {
		return
	}
	for y, line := range strings.Split(header, "\n") {
		before, _, found := strings.Cut(line, control)
		if !found {
			continue
		}
		x := lipgloss.Width(before)
		region := func(label string) mouseRect {
			left := x
			x += lipgloss.Width(label)
			return mouseRect{left: left, right: x, top: y, bottom: y + 1}
		}
		layout.place(buttonWhitespace, region(c.prefix), c.whitespace)
		layout.place(buttonSplit, region(c.split), c.split != "")
		layout.place(buttonWhitespaceMarker, region(c.whitespaceMarker), c.whitespace && c.whitespaceMarker != "")
		layout.place(buttonScope, region(c.scope), c.scope != "")
		layout.place(buttonCommit, region(c.commit), c.commit != "")
		return
	}
}

type diffAttention struct {
	target          contentMouseTarget
	screenRow       int
	valid           bool
	cursor          lineRef
	onAnnotation    bool
	annotationIndex int
	tab             int
	focus           pane
	offset          int
}

// captureDiffAttention prefers the focused source or thread when visible,
// otherwise the first visible source.  It also works across a resize.
func (m *AppModel) captureDiffAttention() diffAttention {
	if len(m.tabs) == 0 || m.tab().state == nil {
		return diffAttention{}
	}
	t := m.tab()
	// Compression can bring an offscreen cursor into view without a user
	// move.  Continue anchoring the same visible source across consecutive
	// format changes until the cursor, focus, or scroll position changes.
	if previous := m.viewAttention; previous != nil && previous.valid && previous.tab == m.activeTab &&
		previous.cursor == (lineRef{side: t.cursorSide, line: t.cursorLine}) && previous.onAnnotation == t.cursorOnAnnotation &&
		previous.annotationIndex == t.cursorAnnoIdx && previous.focus == m.focused && previous.offset == m.contentViewport.YOffset() {
		if row, found := m.diffAnchorRow(previous.target); found && row-previous.offset == previous.screenRow {
			return *previous
		}
	}
	anchor := contentMouseTarget{line: t.cursorLine, side: t.cursorSide,
		annotation: t.cursorOnAnnotation, annotationIndex: t.cursorAnnoIdx}
	row, ok := m.diffAnchorRow(anchor)
	offset := m.contentViewport.YOffset()
	if !ok || row < offset || row >= offset+m.contentViewport.Height() {
		ok = false
		for y := offset; y < min(len(m.contentLayout.rows), offset+m.contentViewport.Height()); y++ {
			candidate := m.contentLayout.rows[y]
			if candidate.line > 0 || candidate.annotation {
				anchor, row, ok = candidate, y, true
				break
			}
		}
	}
	return diffAttention{target: anchor, screenRow: row - offset, valid: ok}
}

func (m *AppModel) restoreDiffAttention(attention diffAttention) {
	if !attention.valid {
		return
	}
	next, found := m.diffAnchorRow(attention.target)

	if found {
		m.contentViewport.SetYOffset(max(0, next-attention.screenRow))
		t := m.tab()
		attention.screenRow = next - m.contentViewport.YOffset()
		attention.cursor = lineRef{side: t.cursorSide, line: t.cursorLine}
		attention.onAnnotation, attention.annotationIndex = t.cursorOnAnnotation, t.cursorAnnoIdx
		attention.tab, attention.focus, attention.offset = m.activeTab, m.focused, m.contentViewport.YOffset()
		m.viewAttention = &attention
	}
}

func (m *AppModel) toggleSplit() {
	if len(m.tabs) == 0 || !m.supportsSplit() {
		return
	}
	attention := m.captureDiffAttention()
	m.split = !m.split
	m.rebuildContent()
	m.updateCommentSidebar()
	m.restoreDiffAttention(attention)
}

func (m *AppModel) diffAnchorRow(anchor contentMouseTarget) (int, bool) {
	if anchor.annotation {
		for i, row := range m.contentLayout.rows {
			if row.annotation && row.side == anchor.side && row.line == anchor.line && row.annotationIndex == anchor.annotationIndex {
				return i, true
			}
		}
	}
	r, ok := m.contentRenderedRange(anchor.side, anchor.line, anchor.line)
	return r.start, ok
}

// diffHunks pairs before/after rows within each change hunk using only known
// source lines.  Unavailable patch context separates the hunks.
func diffHunks(t *FileTab) []diffHunk {
	if t.doc == nil {
		return nil
	}
	var groups [][]*diffLine
	var lines []*diffLine
	flush := func() {
		if len(lines) > 0 {
			groups = append(groups, lines)
			lines = nil
		}
	}
	info := t.displayDiff()
	old := 1
	originalDeletions := make(map[int]gitpkg.DeletedLine)
	if info != nil {
		for _, deleted := range info.DeletedAfter {
			for _, line := range deleted {
				originalDeletions[line.OldLineNum] = line
			}
		}
	}
	sourceLines := t.doc.SourceLineCount()
	for n := 0; n <= t.doc.LineCount(); n++ {
		for i, del := range t.deletedAfter[n] {
			line := &diffLine{ref: lineRef{side: "old", line: del.OldLineNum},
				text: del.Content, changed: true, inline: del.Inline}
			if cached := t.deletedLineCache[n]; i < len(cached) {
				line.styled = cached[i]
			}
			lines = append(lines, line)
		}
		// Use the original diff for coordinate accounting even when whitespace
		// filtering hides some deletions and additions.
		if info != nil {
			for _, del := range info.DeletedAfter[n] {
				old = del.OldLineNum + 1
			}
		}
		next := n + 1
		if !t.doc.HasLine(next) {
			// Omitted context advances both line numbers.
			old++
			flush()
			continue
		}
		if next > sourceLines {
			continue
		}
		line := &diffLine{ref: lineRef{line: next}, text: t.doc.Lines[n],
			styled:  documentDisplayLine(t, n, t.doc.Lines[n]),
			changed: t.changedLines[next] || t.roundDiff == nil && t.status == "untracked", inline: t.inlineChanges[next]}
		if mapped := t.commonLines[next]; mapped > 0 {
			line.oldLine, old = mapped, mapped+1
		} else if !line.changed && (info == nil || !info.ChangedLines[next]) {
			line.oldLine = old
			old++
		}
		if info != nil && info.ChangedLines[next] && !line.changed {
			if original, ok := originalDeletions[line.oldLine]; ok {
				before := *line
				before.text, before.styled = original.Content, displaySourceText(original.Content)
				line.before = &before
			}
		}

		lines = append(lines, line)
	}
	flush()
	hunks := make([]diffHunk, 0, len(groups))
	for _, group := range groups {
		var hunk diffHunk
		for i := 0; i < len(group); {
			line := group[i]
			if line.ref.side == "old" {
				var before, after []*diffLine
				for i < len(group) && group[i].ref.side == "old" {
					before = append(before, group[i])
					i++
				}
				for i < len(group) && group[i].ref.side == "" && group[i].changed {
					after = append(after, group[i])
					i++
				}

				hunk = append(hunk, alignDiffRows(before, after, t.pairedLines)...)
			} else {
				row := diffRow{after: line}
				if !line.changed {
					row.before = line
					if line.before != nil {
						row.before = line.before
					}
				}
				hunk = append(hunk, row)
				i++
			}
		}
		hunks = append(hunks, hunk)
	}
	return hunks
}

func alignDiffRows(before, after []*diffLine, pairs map[int]int) []diffRow {
	known := false
	for _, line := range after {
		if _, ok := pairs[line.ref.line]; ok {
			known = true
			break
		}
	}
	var rows []diffRow
	if !known {
		// Older saved diffs have no explicit alignment.
		for j := 0; j < max(len(before), len(after)); j++ {
			var row diffRow
			if j < len(before) {
				row.before = before[j]
			}
			if j < len(after) {
				row.after = after[j]
			}
			rows = append(rows, row)
		}
		return rows
	}
	old := 0
	for _, line := range after {
		target := pairs[line.ref.line]
		if target == 0 {
			rows = append(rows, diffRow{after: line})
			continue
		}
		for old < len(before) && before[old].ref.line < target {
			rows = append(rows, diffRow{before: before[old]})
			old++
		}
		row := diffRow{after: line}
		if old < len(before) && before[old].ref.line == target {
			row.before = before[old]
			old++
		}
		rows = append(rows, row)
	}
	for ; old < len(before); old++ {
		rows = append(rows, diffRow{before: before[old]})
	}
	return rows
}

func (m AppModel) diffContentWidth() int {
	return m.contentViewport.Width() - m.commentMarkerColumns(m.commentMarkerGroups())
}

func (m *AppModel) rebuildDiffContent() {
	t := m.tab()
	layout := newRenderedContentLayout()
	layout.gutter = m.sourceGutterWidth()
	var b strings.Builder
	m.appendRoundNotice(&b, &layout)
	m.appendTextFilePreview(&b, &layout)
	width := m.diffContentWidth()
	groups := m.commentMarkerGroups()
	appendAnnotations := func(ref lineRef) {
		for idx, ann := range m.annotationsAfterLine(ref.line, ref.side) {
			focused := m.focused == contentPane && t.cursorOnAnnotation && t.cursorLine == ref.line && t.cursorSide == ref.side && t.cursorAnnoIdx == idx
			if m.viewMode || ann.drifted && m.threadCollapsed(ann.id, ann.resolved, true, focused) {
				continue
			}
			box, button := m.renderAnnotationBox(ann, max(1, m.wrappingViewportWidth()-m.sourceGutterWidth()), focused)
			button.translate(0, len(layout.rows))
			button.id = ann.id
			layout.actions = append(layout.actions, button)
			layout.appendBlock(&b, box, contentMouseTarget{line: ref.line, side: ref.side, annotation: true, annotationIndex: idx})
		}
	}
	appendExtras := func(line *diffLine) {
		if line == nil || t.foldLineHidden(line.ref, m.searchingFoldedText()) {
			return
		}
		if images := m.renderMarkdownImages(line.ref.line, line.ref.side == "old"); images != "" {
			layout.appendBlock(&b, images, contentMouseTarget{line: line.ref.line, side: line.ref.side})
		}
		appendAnnotations(line.ref)
	}
	if len(groups[lineRef{}]) > 0 {
		layout.appendBlock(&b, "", contentMouseTarget{drifted: true})
	}
	appendAnnotations(lineRef{})
	hunks := diffHunks(t)
	gutter := m.diffGutter(t)
	leftWidth, rightWidth := splitDiffWidth(width)
	leftWrap, rightWrap := splitDiffWidth(m.wrappingContentWidth(width))
	leftText, rightText := m.diffCellTextWidth(leftWrap), m.diffCellTextWidth(rightWrap)
	searchPanels := m.searchingFoldedText()
	leftPanelEnds := t.panelFooters(true, searchPanels)
	rightPanelEnds := t.panelFooters(false, searchPanels)
	if t.isMarkdown && !t.markdownSourceView && len(hunks) > 0 {
		t.ensureMarkdownCache()
		gutter.beforeTables = wrappedMarkdownTables(t.markdown.before, leftText, func(line int) int { return t.panelInset(line, true) })
		gutter.afterTables = wrappedMarkdownTables(t.markdown.after, rightText, func(line int) int { return t.panelInset(line, false) })
		layout.appendBlock(&b, fitDiffCell(helpHeadingStyle.Render("Before"), leftWidth)+" │ "+helpHeadingStyle.Render("After"), contentMouseTarget{})
	}
	if len(hunks) == 0 {
		layout.appendBlock(&b, "  No textual changes.", contentMouseTarget{})
	}
	frontmatter := m.compactFrontmatter()
	next := 1
	for hi, hunk := range hunks {
		if hi > 0 || t.doc.Known != nil && (!m.expandableContext(t) || !t.doc.HasLine(next)) {
			m.renderContextGap(&layout, &b, "       ⋯ context not shown", next, width)
		}

		next = afterHunk(hunk, next)
		for _, row := range hunk {
			if frontmatter != nil && row.after != nil && row.after.ref.line <= frontmatter.end {
				if row.after.ref.line == 1 {
					m.appendCompactFrontmatter(&b, &layout, frontmatter, width)
				}
				continue
			}
			left, before := m.diffCell(row.before, leftWidth, leftText, true, gutter)
			right, after := m.diffCell(row.after, rightWidth, rightText, false, gutter)
			for i := 0; i < max(len(left), len(right)); i++ {
				var l, r diffCellRow
				var lt, rt contentMouseTarget
				if i < len(left) {
					l, lt = left[i], before
				}
				if i < len(right) {
					r, rt = right[i], after
				}
				start := len(layout.rows)
				target := rt
				if target.line == 0 {
					target = lt
				}
				sourceTarget := lt
				if lt.passive {
					sourceTarget.side, sourceTarget.line = "old", row.before.oldLine
				}
				layout.addDiffCellSpans(start, i, 0, 0, leftWidth, l, sourceTarget, row.before)
				layout.addDiffCellSpans(start, i, leftWidth+3, 1, rightWidth, r, rt, row.after)
				layout.appendBlock(&b, l.fit(leftWidth)+" │ "+r.fit(rightWidth), target)
				for len(layout.columns) <= start {
					layout.columns = append(layout.columns, diffMouseRow{})
				}
				layout.columns[start] = diffMouseRow{left: lt, right: rt, split: leftWidth}
				if lt.line > 0 && !lt.passive {
					updateDiffRange(layout.oldRanges, lt.line, start)
				}
			}
			m.appendSplitFencePreviews(&b, &layout, row, before, after, leftWidth, rightWidth)
			if row.before != nil && row.before.ref.side == "old" {
				appendExtras(row.before)
			}
			appendExtras(row.after)
			var leftEnds, rightEnds []*markdownPanel
			if before.line > 0 {
				line := before.line
				if before.passive {
					line = row.before.oldLine
				}
				leftEnds = leftPanelEnds[line]
			}
			if after.line > 0 {
				rightEnds = rightPanelEnds[after.line]
			}
			for i := range max(len(leftEnds), len(rightEnds)) {
				var l, r string
				if i < len(leftEnds) {
					l = panelFooter(leftEnds[i], layout.gutter, leftWidth)
				}
				if i < len(rightEnds) {
					r = panelFooter(rightEnds[i], layout.gutter, rightWidth)
				}
				layout.appendBlock(&b, fitDiffCell(l, leftWidth)+" │ "+r, contentMouseTarget{})
			}
		}
	}
	if t.doc.Known != nil && !t.noFinalNewline(t.doc.LineCount(), false) {
		m.renderContextGap(&layout, &b, "       ⋯ remaining context not included in diff", t.doc.LineCount()+1, width)
	}
	m.mapMathRanges(&layout)
	m.contentLayout = layout
	m.setRenderedSourceContent(b.String(), width, groups)
}

func (m *AppModel) appendSplitFencePreviews(b *strings.Builder, layout *renderedContentLayout, row diffRow, before, after contentMouseTarget, leftWidth, rightWidth int) {
	oldRef := lineRef{side: "old", line: before.line}
	newRef := lineRef{line: after.line}
	var left []string
	if before.passive {
		oldRef.line = row.before.oldLine
	} else {
		left = m.markdownFencePreviewRows(oldRef, leftWidth-before.panelInset)
	}
	right := m.markdownFencePreviewRows(newRef, rightWidth-after.panelInset)
	for i := range max(len(left), len(right)) {
		var l, r string
		if i < len(left) {
			l = left[i]
		} else {
			l = m.frameMarkdownPreviewRow(oldRef, "", leftWidth-before.panelInset)
		}
		if i < len(right) {
			r = right[i]
		} else {
			r = m.frameMarkdownPreviewRow(newRef, "", rightWidth-after.panelInset)
		}
		start := len(layout.rows)
		target := after
		if target.line == 0 {
			target = before
		}
		layout.appendBlock(b, fitDiffCell(l, leftWidth)+" │ "+fitDiffCell(r, rightWidth), target)
		for len(layout.columns) <= start {
			layout.columns = append(layout.columns, diffMouseRow{})
		}
		layout.columns[start] = diffMouseRow{left: before, right: after, split: leftWidth}
		if before.line > 0 && !before.passive {
			updateDiffRange(layout.oldRanges, before.line, start)
		}
	}
}

func updateDiffRange(ranges map[int]renderedRange, line, row int) {
	r, ok := ranges[line]
	if !ok {
		r.start = row
	}
	r.end = row + 1
	ranges[line] = r
}

func fitDiffCell(text string, width int) string {
	return ansi.Truncate(text, max(1, width), "") + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
}

// diffCellRow is one display row of a diff cell.  plain and width are set
// when the row was not wrapped, so the layout needs no ANSI passes for it.
type diffCellRow struct {
	text, plain  string
	width        int
	hanging      int
	panelInset   int
	table        *diffTableRow
	decoration   bool
	continues    bool
	wrapsAtFence bool
	wikiEmbed    string
	eof          string
}

type diffTableRow struct {
	line    *markdownLine
	widths  []int
	columns [][]tableCellFragment
}

func (r diffCellRow) fit(width int) string {
	if r.eof != "" {
		return fitDiffCell(decorateEndOfFile(r.text, 0, 0, width-r.panelInset, r.eof), width)
	}
	if r.continues && !r.wrapsAtFence {
		return fitDiffCell(markSourceWrap(r.text, width-r.panelInset), width)
	}
	if r.plain == "" || r.width > width {
		return fitDiffCell(r.text, width)
	}
	return r.text + strings.Repeat(" ", width-r.width)
}

// addCellSpan records the row's selectable text, using the known plain text
// when the cell row was not wrapped.
func (l *renderedContentLayout) addCellSpan(row, left, column int, cell diffCellRow, target contentMouseTarget) {
	if cell.plain == "" || target.line <= 0 || target.annotation {
		before := len(l.textSpans)
		l.addTextSpan(row, left, column, cell.text, target)
		if len(l.textSpans) > before {
			l.textSpans[len(l.textSpans)-1].hanging = cell.hanging
			l.textSpans[len(l.textSpans)-1].wrapsAtFence = cell.wrapsAtFence
		}
		return
	}
	l.textSpans = append(l.textSpans, contentTextSpan{row: row, left: left + l.gutter + target.panelInset, column: column, panelInset: target.panelInset,
		ref: lineRef{line: target.line, side: target.side}, text: cell.plain})
}

func (l *renderedContentLayout) addDiffCellSpans(row, rowInCell, left, column, width int, cell diffCellRow, target contentMouseTarget, line *diffLine) {
	if cell.wikiEmbed != "" && line != nil {
		left += l.gutter + target.panelInset + wikiEmbedIndent
		l.addWikiEmbedSpan(row, left, column, cell.wikiEmbed, line.text, target)
		return
	}
	if line == nil || cell.text == "" || cell.decoration {
		return
	}
	if table := cell.table; table != nil {
		if rowInCell == 0 && table.columns != nil {
			viewport := horizontalBlockViewport{left: left + l.gutter + target.panelInset,
				window: horizontalViewport{width: width - l.gutter - 2*target.panelInset}}
			l.addTableSpans(row, column, table.columns, table.widths, table.line, target, viewport)
		}
		return
	}
	first := len(l.textSpans)
	l.addCellSpan(row, left, column, cell, target)
	if len(l.textSpans) > first {
		l.textSpans[first].source = line.text
	}
}

// diffGutter holds the gutter renderings and unresolved markers shared by every
// cell of one diff rebuild.
type diffGutter struct {
	markers      gutterMarkers
	comments     map[lineRef]bool
	selectedLine func(int, string) bool
	hlStart      int
	hlEnd        int
	hlSide       string
	beforeTables map[int]*tableBlock
	afterTables  map[int]*tableBlock
}

func (m *AppModel) diffCellTextWidth(width int) int {
	return max(1, width-m.sourceGutterWidth()-1)
}

func splitDiffWidth(width int) (left, right int) {
	left = (width - 3) / 2
	return max(1, left), max(1, width-3-left)
}

func (m *AppModel) diffGutter(t *FileTab) diffGutter {
	g := diffGutter{markers: renderGutterMarkers(m.icons), comments: commentGutterLines(t)}
	g.selectedLine = m.selectedLineAt()
	g.hlStart, g.hlEnd, g.hlSide = m.highlightedCommentLines()
	return g
}

func (m *AppModel) diffCell(line *diffLine, width, textWidth int, before bool, gutter diffGutter) ([]diffCellRow, contentMouseTarget) {
	if line == nil {
		return nil, contentMouseTarget{}
	}
	t := m.tab()
	ref := line.ref
	passive := before && ref.side != "old"
	target := contentMouseTarget{line: ref.line, side: ref.side, passive: passive}
	n := ref.line
	if passive {
		n = line.oldLine
	}
	numberRef := lineRef{line: n, side: ref.side}
	if before {
		numberRef.side = "old"
	}
	n = t.previewCursorRef(numberRef).line
	selected := !passive && gutter.selectedLine(ref.line, ref.side)
	highlighted := gutter.hlSide == ref.side && gutter.hlStart > 0 && ref.line >= gutter.hlStart && ref.line <= gutter.hlEnd
	cursor := !passive && t.sourceCursorOn(ref)
	highlighted = highlighted && !selected && !(cursor && m.focused == contentPane && !t.cursorOnAnnotation)
	marker := " "
	if line.changed {
		marker = gutter.markers.added
		if ref.side == "old" {
			marker = gutter.markers.deleted
		}
	}
	if !passive {
		marker = gutter.markers.forLine(gutter.comments[ref], false, marker)
	}
	var num string
	switch {
	case cursor:
		num = cursorLineNumStyle.Render(strconv.Itoa(n))
	case selected:
		num = selectedLineNumStyle.Render(strconv.Itoa(n))
	case line.changed && ref.side == "old":
		num = diffDeletedLineNum.Render(strconv.Itoa(n))
	default:
		num = t.renderLineNumber(n)
	}
	decorate := m.sourceLineDecorator(t, ref, line.text)
	var rows []string
	var tableRow *diffTableRow
	plain, plainWidth := "", 0 // known for an unwrapped row only
	sourceLine, oldSide := ref.line, before || ref.side == "old"
	if passive {
		sourceLine = line.oldLine
	}
	if t.isMarkdown {
		target.panelInset = t.panelInset(sourceLine, oldSide)
		textWidth = max(1, textWidth-2*target.panelInset)
		width = max(1, width-target.panelInset)
		foldRef := lineRef{line: sourceLine}
		if oldSide {
			foldRef.side = "old"
		}
		if t.foldLineHidden(foldRef, m.searchingFoldedText()) {
			return nil, contentMouseTarget{}
		}
		if t.previewLineHidden(sourceLine, oldSide) {
			return nil, target
		}
		tables := gutter.afterTables
		if oldSide {
			tables = gutter.beforeTables
		}
		inline := line.inline
		raw := t.markdownSourceAt(sourceLine, oldSide)
		if !raw {
			inline = nil
		}
		if embedded := m.wikiEmbedRows(sourceLine, oldSide, max(1, m.diffCellTextWidth(width)-target.panelInset), inline); len(embedded) > 0 {
			cells := make([]diffCellRow, len(embedded))
			for i, text := range embedded {
				prefix := strings.Repeat(" ", m.sourceGutterWidth()+target.panelInset)
				if i == 0 {
					prefix = m.sourceRowGutter(sourceLine, oldSide, 0, marker, num)
				}
				cells[i] = diffCellRow{text: wikiEmbedRowText(text, prefix), wikiEmbed: text, decoration: true}
			}
			return cells, target
		}
		if table := tables[sourceLine]; table != nil && !raw {
			rows, tableRow = m.diffMarkdownTableRows(t.formattedMarkdownSource(oldSide), lineRef{line: sourceLine, side: target.side}, table, oldSide)
		} else {
			content, contentPlain, contentWidth, measured := t.markdownDisplayLineInfo(sourceLine, oldSide, line.text, inline, m.imageSpans(sourceLine, oldSide))
			rows = t.markdownWrapRows(sourceLine, oldSide, content, textWidth, decorate)
			if measured && decorate == nil && len(rows) == 1 && contentWidth <= textWidth {
				plain, plainWidth = contentPlain, contentWidth
			}
		}
		if line.changed && len(inline) == 0 && !t.markdownParsedLine(sourceLine, oldSide).hasOwnBackground() {
			background := diffChangedLineBg
			if oldSide {
				background = diffDeletedLineBg
			}
			for i := range rows {
				rows[i] = inlineDiffBackground(background, rows[i])
			}
		}
	} else if ref.side == "old" {
		rows = deletedDisplayLines(line.text, line.styled, line.inline, textWidth, t.inlineDiffCommonStyle(true), decorate)
	} else if len(line.inline) > 0 {
		rows = inlineDiffDisplayLines(line.inline, textWidth, t.inlineDiffCommonStyle(false), diffAddedTextBg, decorate)
	} else {
		text := line.styled
		if decorate != nil {
			text, _ = decorate(text)
		}
		if linePlain, lineWidth, ok := t.displayLineInfo(ref.line - 1); ok && decorate == nil && lineWidth <= textWidth {
			rows = []string{text}
			plain, plainWidth = linePlain, lineWidth
		} else {
			rows = strings.Split(lipgloss.Wrap(text, textWidth, ""), "\n")
		}
		if line.changed {
			for i := range rows {
				rows[i] = inlineDiffBackground(diffChangedLineBg, rows[i])
			}
		}
	}
	cells := make([]diffCellRow, len(rows))
	for i, text := range rows {
		if highlighted {
			text = sourceLineHighlight(sidebarHighlightBg, text)
		}
		cells[i] = diffCellRow{text: m.sourceRowGutter(sourceLine, oldSide, i, marker, num) + text, table: tableRow,
			continues: tableRow == nil && t.sourceRowContinues(sourceLine, oldSide, i, len(rows)), panelInset: target.panelInset}
		if t.isMarkdown && tableRow == nil {
			cells[i].hanging = t.markdownHanging(sourceLine, oldSide, i, textWidth)
			cells[i].wrapsAtFence = cells[i].continues && t.markdownFenceIndent(sourceLine, oldSide, textWidth) > 0
		}
		if i == 0 {
			cells[i].plain, cells[i].width = plain, m.sourceGutterWidth()+target.panelInset+plainWidth
		}
	}
	if len(cells) > 0 && t.noFinalNewline(sourceLine, oldSide) {
		cells[len(cells)-1].eof = m.icons.EOF()
	}
	gutterWidth := m.sourceGutterWidth() + target.panelInset
	if tail := m.markdownHeadingTail(sourceLine, oldSide, width-gutterWidth); tail != "" {
		cells = append(cells, diffCellRow{text: strings.Repeat(" ", gutterWidth) + tail, decoration: true})
	}
	return cells, target
}

func (m *AppModel) diffMarkdownTableRows(source *markdownSource, ref lineRef, table *tableBlock, before bool) ([]string, *diffTableRow) {
	if before {
		ref.side = "old"
	}
	line := &source.lines[ref.line-1]
	row := &diffTableRow{line: line, widths: table.colWidths}
	if line.tableSep {
		return []string{formatTableSep(table.colWidths)}, row
	}
	changed := diffAddedTextBg
	if before {
		changed = diffDeletedTextBg
	}
	cells := line.renderTableCells(nil, lipgloss.Style{}, changed, m.documentLinkSpans(ref.line, before))
	m.highlightTableCells(source, ref, cells)
	row.columns = wrapTableCells(cells, table.colWidths, line)
	rows := make([]string, tableRowHeight(row.columns))
	for i := range rows {
		rows[i] = formatTableRow(tableRowCells(row.columns, i), table.colWidths, ref.line == table.startLine)
	}
	return rows, row
}
