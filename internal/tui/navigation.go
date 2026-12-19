package tui

import (
	"math"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/form"
)

type blockLineSelection struct {
	doc               *document.Document
	line, first, last int
	mark              *markdownMark
	source            *markdownSource
}

func (m *AppModel) selectSourceBlock() bool {
	t := m.tab()
	if m.focused != contentPane || t.doc == nil || t.isBinary || t.cursorOnAnnotation || t.cursorOnForm {
		return false
	}
	var selection blockLineSelection
	if t.isMarkdown {
		selection = t.markdownBlockSelection()
	} else {
		selection = t.paragraphSelection()
	}
	if selection.line == 0 {
		return false
	}
	t.selecting, t.selectSide = true, t.cursorSide
	t.panelSelectionEnd.line = 0
	t.selectAnchor = selection.first
	t.blockSelection = selection
	m.rebuildContent()
	return true
}

func (m *AppModel) selectAllSource() {
	t := m.tab()
	side := ""
	first, last := 1, t.doc.LineCount()
	// Partial diffs may begin or end outside the available source.
	if t.cursorSide == "old" {
		side = "old"
		first, last = math.MaxInt, 0
		for line := range t.beforeSourceLines() {
			first, last = min(first, line), max(last, line)
		}
	} else if t.doc.Known != nil {
		first, last = math.MaxInt, 0
		for line, known := range t.doc.Known {
			if known {
				first, last = min(first, line), max(last, line)
			}
		}
	}
	if t.markdownProjection != nil {
		start, end := t.markdownSelectionBounds(t.cursorLine)
		first, last = max(first, start), min(last, end)
	}
	if first > last {
		return
	}
	m.textSelection = contentTextSelection{}
	m.lineDrag = mouseLineDrag{}
	m.viewedFocused = false
	t.cursorLine, t.cursorSide = min(max(t.cursorLine, first), last), side
	if side == "" && !t.doc.HasLine(t.cursorLine) {
		t.cursorLine = first
	}
	t.cursorOnAnnotation, t.cursorOnForm, t.cursorAnnoIdx = false, false, 0
	t.selecting, t.selectAnchor, t.selectSide = true, first, side
	t.panelSelectionEnd.line = 0
	t.blockSelection = blockLineSelection{doc: t.doc, line: t.cursorLine, first: first, last: last}
	m.rebuildContent()
	m.scrollToCursor()
}

func (t *FileTab) paragraphSelection() blockLineSelection {
	hasText := func(line int) bool {
		return t.doc.HasLine(line) && strings.TrimSpace(t.doc.LineAt(line)) != ""
	}
	if t.cursorSide == "old" {
		before := t.beforeSourceLines()
		hasText = func(line int) bool { return strings.TrimSpace(before[line]) != "" }
	}
	line := t.cursorLine
	if !hasText(line) {
		return blockLineSelection{}
	}
	first, last := line, line
	for hasText(first - 1) {
		first--
	}
	for hasText(last + 1) {
		last++
	}
	return blockLineSelection{doc: t.doc, line: line, first: first, last: last}
}

// A review comment can anchor only one contiguous source range.
func (s blockLineSelection) rangeAtCursor() (int, int) {
	if s.mark == nil || !s.mark.list {
		return s.first, s.last
	}
	first, last := s.line-1, s.line-1
	for s.mark.contains(s.source, first-1) {
		first--
	}
	for s.mark.contains(s.source, last+1) {
		last++
	}
	return first + 1, last + 1
}

func (t *FileTab) syncBlockSelection() {
	cursorLine := t.selectionCursorLine()
	if cursorLine == t.cursorLine {
		t.panelSelectionEnd.line = 0
	}
	s := t.blockSelection
	if s.line == 0 {
		return
	}
	switch {
	case !t.selecting:
		// The caller already ended line selection.
	case t.selectSide != t.cursorSide || s.doc != t.doc ||
		(s.source != nil && s.source != t.formattedMarkdownSource(t.selectSide == "old")):
		t.selecting = false
	case cursorLine != s.line:
		start, end := s.rangeAtCursor()
		t.selectAnchor = start
		if cursorLine < s.line {
			t.selectAnchor = end
		}
	default:
		return
	}
	t.blockSelection = blockLineSelection{}
}

func (t *FileTab) selectionCursorLine() int {
	if end := t.panelSelectionEnd; t.selecting && end.line != 0 &&
		end.cursor == (lineRef{line: t.cursorLine, side: t.cursorSide}) {
		return end.line
	}
	return t.cursorLine
}

// selectionRange returns the contiguous range containing the selection cursor.
// If not selecting, returns cursorLine, cursorLine.
func (m *AppModel) selectionRange() (int, int) {
	t := m.tab()
	if !t.selecting {
		return t.cursorLine, t.cursorLine
	}
	if t.blockSelection.line > 0 {
		return t.blockSelection.rangeAtCursor()
	}
	cursorLine := t.selectionCursorLine()
	start, end := t.selectAnchor, cursorLine
	if start > end {
		start, end = end, start
	}
	if t.selectSide != "" {
		return start, end
	}
	// Source ranges inside a reordered region are not contiguous on screen,
	// so a selection there names one line, and a selection entering one
	// covers the whole region.
	for _, block := range reorderedRegions(m.lineOrder(t)) {
		inside := func(line int) bool { return line >= block[0] && line <= block[1] }
		if inside(t.selectAnchor) && inside(cursorLine) {
			return cursorLine, cursorLine
		}
		if inside(start) {
			start = block[0]
		}
		if inside(end) {
			end = block[1]
		}
	}
	if t.markdownProjection != nil {
		first, last := t.markdownSelectionBounds(t.selectAnchor)
		return max(start, first), min(end, last)
	}
	return start, end
}

func (m *AppModel) selectedLineAt() func(int, string) bool {
	t := m.tab()
	side := t.selectSide
	if s := t.blockSelection; t.selecting && s.mark != nil {
		return func(line int, targetSide string) bool {
			return targetSide == side && s.mark.contains(s.source, line-1)
		}
	}
	start, end := m.selectionRange()
	return func(line int, targetSide string) bool {
		return t.selecting && targetSide == side && line >= start && line <= end
	}
}

func (m *AppModel) selectionSide() string {
	t := m.tab()
	if t.selecting {
		return t.selectSide
	}
	return t.cursorSide
}

// reorderedRegions returns the first and last source lines of each
// smallest run of display positions whose lines are displayed out of
// source order.  order lists zero-based line indices in display order.
func reorderedRegions(order []int) [][2]int {
	var regions [][2]int
	start, last := -1, -1
	for i, line := range order {
		if start < 0 && line != i {
			start = i
		}
		last = max(last, line)
		if start >= 0 && last == i {
			regions = append(regions, [2]int{start + 1, i + 1})
			start = -1
		}
	}
	return regions
}

type lineRef struct {
	side string
	line int
}

func lineSelectionBoundary(side, destination string) string {
	switch {
	case contextSide(destination):
		return "Expand the hidden lines before extending the selection"
	case side != destination:
		return "Cannot select deleted and current lines together"
	default:
		return ""
	}
}

func (t *FileTab) lineSelectionBoundary(anchor, destination lineRef) string {
	if warning := lineSelectionBoundary(anchor.side, destination.side); warning != "" {
		return warning
	}
	if t.markdownProjection != nil {
		first, last := t.markdownSelectionBounds(anchor.line)
		if destination.line < first || destination.line > last {
			return "Cannot extend a line selection across a Markdown filter boundary"
		}
	}
	return ""
}

func (t *FileTab) extendingLineSelection(destination lineRef) string {
	return t.lineSelectionBoundary(lineRef{line: t.selectAnchor, side: t.selectSide}, destination)
}

func (m *AppModel) toggleLineSelection() tea.Cmd {
	t := m.tab()
	if m.focused == contentPane && t.selecting {
		t.selecting = false
		m.rebuildContent()
		return nil
	}
	if m.focused != contentPane || t.doc == nil || t.isBinary || contextSide(t.cursorSide) {
		return m.flashError("Line selection requires a source line")
	}
	if t.cursorSide == "old" {
		if _, ok := t.beforeSourceLines()[t.cursorLine]; !ok {
			return m.flashError("Deleted source line unavailable")
		}
	} else if !t.doc.HasLine(t.cursorLine) || t.cursorLine > t.doc.SourceLineCount() {
		return m.flashError("Line selection requires a source line")
	}
	t.selecting = true
	t.panelSelectionEnd.line = 0
	t.selectAnchor, t.selectSide = t.cursorLine, t.cursorSide
	t.blockSelection = blockLineSelection{}
	t.cursorOnAnnotation, t.cursorAnnoIdx = false, 0
	m.rebuildContent()
	return nil
}

func (m *AppModel) visualLines(t *FileTab) []lineRef {
	if t.doc == nil {
		return nil
	}
	t.ensureMarkdownCache()
	if m.splitPatchDocument(t) {
		var lines []lineRef
		for _, row := range m.documentPatch(t).rows {
			if row.left > 0 && !t.foldLineHidden(lineRef{line: row.left}, m.searchingFoldedText()) {
				lines = append(lines, lineRef{line: row.left})
			}
			if row.right > 0 && row.right != row.left && !t.foldLineHidden(lineRef{line: row.right}, m.searchingFoldedText()) {
				lines = append(lines, lineRef{line: row.right})
			}
		}
		return lines
	}
	if m.alternateDiff(t) {
		return m.diffVisualLines(t)
	}
	lines := make([]lineRef, 0, t.doc.LineCount()+len(t.deletedAfter))
	for _, index := range m.lineOrder(t) {
		line := index + 1
		if t.viewPage != nil && line == t.viewMoreLine() {
			continue
		}
		for _, del := range t.deletedAfter[line-1] {
			ref := lineRef{side: "old", line: del.OldLineNum}
			if !t.foldLineHidden(ref, m.searchingFoldedText()) {
				lines = append(lines, ref)
			}
		}
		if t.doc.HasLine(line) {
			ref := lineRef{line: line}
			if !t.foldLineHidden(ref, m.searchingFoldedText()) && !t.markdownCommentLineHidden(line) {
				lines = append(lines, ref)
			}
		} else if m.expandableContext(t) && (line == 1 || t.doc.HasLine(line-1)) {
			lines = append(lines, m.contextRow(t, line)...)
		}
	}
	for _, del := range t.deletedAfter[t.doc.LineCount()] {
		ref := lineRef{side: "old", line: del.OldLineNum}
		if !t.foldLineHidden(ref, m.searchingFoldedText()) {
			lines = append(lines, ref)
		}
	}
	if m.expandableContext(t) {
		lines = append(lines, m.contextRow(t, t.doc.LineCount()+1)...)
	}
	if t.viewPage != nil {
		lines = append(lines, m.contextRow(t, t.viewMoreLine())...)
	}
	return lines
}

func (m *AppModel) adjacentLine(t *FileTab, step int) (lineRef, bool) {
	ref, ok := m.adjacentVisualLine(t, step)
	if ok && contextSide(ref.side) {
		actions := m.contextActions(t, ref.line)
		if step < 0 {
			return actions[len(actions)-1], true
		}
		return actions[0], true
	}
	return ref, ok
}

func (m *AppModel) adjacentVisualLine(t *FileTab, step int) (lineRef, bool) {
	if m.alternateDiff(t) {
		return m.adjacentDiffLine(t, step)
	}
	lines := m.visualLines(t)
	stops := t.previewNavigationRepresentatives(lines)
	if t.cursorLine == 0 && step > 0 && len(lines) > 0 {
		return lines[0], true
	}
	current := lineRef{line: t.cursorLine, side: t.cursorSide}
	for i, ref := range lines {
		if ref != current {
			continue
		}
		for next := i + step; next >= 0 && next < len(lines); next += step {
			if m.previewNavigationStop(t, current, lines[next], stops) {
				return lines[next], true
			}
		}
		break
	}
	return lineRef{}, false
}

// The first line represents a rendered range during line movement. Keep
// lines with annotations reachable and allow explicit source jumps to land
// on any of the original lines.
func (m *AppModel) previewNavigationStop(t *FileTab, current, next lineRef, stops map[lineRef]lineRef) bool {
	first := t.previewCursorRef(next)
	stop, ok := stops[first]
	if !ok {
		stop = first
	}
	if next != stop {
		return len(m.annotationsAfterLine(next.line, next.side)) > 0
	}
	return first != t.previewCursorRef(current) || len(m.annotationsAfterLine(current.line, current.side)) > 0
}

func (m *AppModel) previewFocusRef(ref lineRef) lineRef {
	t := m.tab()
	first := t.previewCursorRef(ref)
	if first == ref || ref.side != "old" {
		return first
	}
	if stop, ok := t.previewNavigationRepresentatives(m.visualLines(t))[first]; ok {
		return stop
	}
	return ref
}

func (m *AppModel) visualLineIndex(t *FileTab, target lineRef) int {
	for i, ref := range m.visualLines(t) {
		if ref == target {
			return i
		}
	}
	return -1
}

func (m *AppModel) moveCursorBy(t *FileTab, step, count int) string {
	for range count {
		next, ok := m.adjacentLine(t, step)
		if !ok {
			break
		}
		if t.selecting {
			if warning := t.extendingLineSelection(next); warning != "" {
				return warning
			}
		}
		t.cursorLine, t.cursorSide = next.line, next.side
	}
	return ""
}

// commentTargets lists a tab's comments in navigation order: file comments
// first in insertion order, then line
// comments in visual order.
func (m *AppModel) commentTargets(tabIndex int) []commentTarget {
	t := &m.tabs[tabIndex]
	if t.state == nil {
		return nil
	}

	indices := make(map[lineRef]int)
	var fileTargets, lineTargets []commentTarget
	for _, c := range m.visibleThreads(t) {
		ref := commentLocation(t, c)
		if ref.line == 0 {
			fileTargets = append(fileTargets, commentTarget{id: c.ID, scope: c.Scope, resolved: c.Resolved, annoIdx: len(fileTargets)})
			continue
		}
		line := ref.line
		lineTargets = append(lineTargets, commentTarget{id: c.ID, resolved: c.Resolved, line: line, side: c.Side, annoIdx: indices[ref]})
		indices[ref]++
	}
	if len(lineTargets) < 2 {
		return append(fileTargets, lineTargets...)
	}
	positions := make(map[lineRef]int)
	for i, ref := range m.visualLines(t) {
		positions[ref] = i
	}
	position := func(target commentTarget) int {
		if index, ok := positions[lineRef{side: target.side, line: target.line}]; ok {
			return index
		}
		return -1
	}
	sort.SliceStable(lineTargets, func(i, j int) bool {
		return position(lineTargets[i]) < position(lineTargets[j])
	})
	return append(fileTargets, lineTargets...)
}

// targetPosition orders a target against the content cursor.  File comments
// sit before the first line.
func (m *AppModel) targetPosition(t *FileTab, target commentTarget) int {
	if target.line == 0 {
		if isGeneralCommentScope(target.scope) && m.viewMode {
			m.viewMode = false
			m.recalculateLayout()
		}
		return -1
	}
	return m.visualLineIndex(t, lineRef{side: target.side, line: target.line})
}

// reviewTargets adds form controls to the comment stops in display order.
// Required choices share a resolution state and one unresolved stop per group.
func (m *AppModel) reviewTargets(tabIndex int) []commentTarget {
	targets := m.commentTargets(tabIndex)
	if m.forms == nil {
		return targets
	}
	t := &m.tabs[tabIndex]
	d := m.forms.Document(t.path)
	if d == nil || len(d.Items) == 0 {
		return targets
	}
	seen := map[string]bool{}
	for _, item := range d.Items {
		targets = append(targets, commentTarget{
			formID: item.ID, line: item.Line,
			resolved: !item.Required || form.Satisfied(item, d.Answers[item.ID]),
			first:    !seen[item.ID],
		})
		seen[item.ID] = true
	}
	positions := map[lineRef]int{}
	for i, ref := range m.visualLines(t) {
		positions[ref] = i
	}
	position := func(target commentTarget) int {
		if target.line == 0 {
			return -1
		}
		if pos, ok := positions[lineRef{side: target.side, line: target.line}]; ok {
			return pos
		}
		return -1
	}
	sort.SliceStable(targets, func(i, j int) bool {
		left, right := targets[i], targets[j]
		if left.line == right.line && left.side == right.side {
			// Controls are in the source row; comments follow that row.
			return left.formID != "" && right.formID == ""
		}
		return position(left) < position(right)
	})
	return targets
}

func (target commentTarget) unresolved() bool {
	return !target.resolved && (target.formID == "" || target.first)
}

func (m *AppModel) fileTreeFocused() bool {
	return m.focused == commentPane && m.sidebarView == filesView && !m.outline.focused && !m.singleFileView()
}

func (m *AppModel) restoreFileTreeFocus() {
	m.focused = commentPane
	m.renderFileTree()
	if m.modal == noModal {
		m.rebuildContent()
		m.scrollToCursor()
	}
}

func (m *AppModel) handleReviewNavigationKey(msg tea.KeyPressMsg) bool {
	step, comments, includeResolved := 1, true, false
	switch {
	case key.Matches(msg, keys.NextChange):
		comments = false
	case key.Matches(msg, keys.PrevChange):
		step, comments = -1, false
	case key.Matches(msg, keys.NextUnresolved):
	case key.Matches(msg, keys.PrevUnresolved):
		step = -1
	case key.Matches(msg, keys.NextComment):
		includeResolved = true
	case key.Matches(msg, keys.PrevComment):
		step, includeResolved = -1, true
	default:
		return false
	}
	inFiles := m.fileTreeFocused()
	if comments && m.focused != contentPane && !inFiles {
		return false
	}
	if inFiles {
		m.focused = contentPane
	}
	if comments {
		m.jumpToCommentOrFinish(step, includeResolved)
	} else {
		m.jumpToChange(step)
	}
	if inFiles {
		m.restoreFileTreeFocus()
	}
	return true
}

// currentCommentTarget returns the index of the target the user is on: the
// selected sidebar item when the sidebar has focus, otherwise the focused
// inline annotation or form control.
func (m *AppModel) currentCommentTarget(targets []commentTarget) int {
	t := m.tab()
	if m.focused == commentPane {
		if t.sidebarCursor < len(t.sidebarItems) {
			id := t.sidebarItems[t.sidebarCursor].id
			for i, target := range targets {
				if target.id == id {
					return i
				}
			}
		}
		return -1
	}
	if t.cursorOnAnnotation {
		for i, target := range targets {
			if target.formID == "" && target.line == t.cursorLine && target.side == t.cursorSide && target.annoIdx == t.cursorAnnoIdx {
				return i
			}
		}
	}
	if m.focused == contentPane && t.cursorOnForm && !t.cursorOnAnnotation && t.cursorSide == "" {
		for i, target := range targets {
			if target.formID != "" && target.line == t.cursorLine {
				return i
			}
		}
	}
	return -1
}

// jumpToComment moves to the adjacent thread or form control in display
// order, wrapping across the entire review.
func (m *AppModel) jumpToComment(step int, includeResolved bool) bool {
	tabIndex, target, ok := m.adjacentComment(step, includeResolved)
	if ok {
		m.selectCommentTarget(tabIndex, target, step)
	}
	return ok
}

// jumpToCommentOrFinish moves like jumpToComment, except that forward from
// the last matching target it opens the finish dialog instead of wrapping
// around to the first.  Without any matching target, the dialog is the only
// stop, so either direction opens it.
func (m *AppModel) jumpToCommentOrFinish(step int, includeResolved bool) {
	if step > 0 && !m.isViewed(m.tab().path) && m.currentCommentTarget(m.reviewTargets(m.activeTab)) >= 0 {
		if _, _, ok := m.adjacentCommentNoWrap(1, includeResolved); !ok {
			m.openFinishModal()
			return
		}
	}
	if !m.jumpToComment(step, includeResolved) {
		m.openFinishModal()
	}
}

// jumpFromFinish treats the finish dialog as the stop after the last target:
// moving forward wraps to the first target of the review, and moving backward
// returns to the last one.  Without any matching target, the dialog closes
// and the cursor stays where it was.
func (m *AppModel) jumpFromFinish(step int, includeResolved bool) {
	inFiles := m.fileTreeFocused()
	tabIndex, target, ok := m.endComment(step, includeResolved)
	m.closeFinishModal()
	if !ok || m.modal != noModal {
		return
	}
	m.tabs[tabIndex].selecting = false
	m.selectCommentTarget(tabIndex, target, step)
	if inFiles {
		m.restoreFileTreeFocus()
	}
}

// endComment returns the first matching target of the review for a forward
// step and the last one for a backward step.
func (m *AppModel) endComment(step int, includeResolved bool) (int, commentTarget, bool) {
	for offset := range m.tabs {
		tabIndex := offset
		if step < 0 {
			tabIndex = len(m.tabs) - 1 - offset
		}
		if m.isViewed(m.tabs[tabIndex].path) {
			continue
		}
		targets := m.reviewTargets(tabIndex)
		start := 0
		if step < 0 {
			start = len(targets) - 1
		}
		for i := start; i >= 0 && i < len(targets); i += step {
			if includeResolved || targets[i].unresolved() {
				return tabIndex, targets[i], true
			}
		}
	}
	return 0, commentTarget{}, false
}

func (m *AppModel) adjacentComment(step int, includeResolved bool) (int, commentTarget, bool) {
	return m.findAdjacentComment(step, includeResolved, true)
}

func (m *AppModel) adjacentCommentNoWrap(step int, includeResolved bool) (int, commentTarget, bool) {
	return m.findAdjacentComment(step, includeResolved, false)
}

// findAdjacentComment searches from the current position in the given
// direction, continuing into the other tabs.  With wrap, the search continues
// from the opposite end of the review until it returns to the current tab.
func (m *AppModel) findAdjacentComment(step int, includeResolved, wrap bool) (int, commentTarget, bool) {
	t := m.tab()
	var targets []commentTarget
	if !m.isViewed(t.path) {
		targets = m.reviewTargets(m.activeTab)
	}
	current := m.currentCommentTarget(targets)

	if current >= 0 {
		for adjacent := current + step; adjacent >= 0 && adjacent < len(targets); adjacent += step {
			if !includeResolved && !targets[adjacent].unresolved() {
				continue
			}
			return m.activeTab, targets[adjacent], true
		}
	} else {
		cursor := m.visualLineIndex(t, lineRef{side: t.cursorSide, line: t.cursorLine})
		if step > 0 {
			for _, target := range targets {
				if (includeResolved || target.unresolved()) && m.targetPosition(t, target) >= cursor {
					return m.activeTab, target, true
				}
			}
		} else {
			for i := len(targets) - 1; i >= 0; i-- {
				if (includeResolved || targets[i].unresolved()) && m.targetPosition(t, targets[i]) <= cursor {
					return m.activeTab, targets[i], true
				}
			}
		}
	}

	for offset := 1; offset <= len(m.tabs); offset++ {
		tabIndex := m.activeTab + step*offset
		if wrap {
			tabIndex = (tabIndex + len(m.tabs)) % len(m.tabs)
		} else if tabIndex < 0 || tabIndex >= len(m.tabs) {
			break
		}
		if m.isViewed(m.tabs[tabIndex].path) {
			continue
		}
		targets = m.reviewTargets(tabIndex)
		if len(targets) == 0 {
			continue
		}
		start := 0
		if step < 0 {
			start = len(targets) - 1
		}
		for i := start; i >= 0 && i < len(targets); i += step {
			if !includeResolved && !targets[i].unresolved() {
				continue
			}
			return tabIndex, targets[i], true
		}
	}
	return 0, commentTarget{}, false
}

func (m *AppModel) selectComment(tabIndex int, target commentTarget) {
	m.selectCommentTarget(tabIndex, target, 0)
}

func (m *AppModel) selectCommentTarget(tabIndex int, target commentTarget, step int) {
	changed := m.activateTab(tabIndex)
	t := m.tab()
	if isGeneralCommentScope(target.scope) && m.viewMode {
		m.viewMode = false
		m.recalculateLayout()
	}
	m.focused = contentPane
	t.cursorLine, t.cursorSide = target.line, target.side
	t.cursorOnAnnotation = target.formID == ""
	t.cursorOnForm = target.formID != ""
	t.cursorAnnoIdx = target.annoIdx
	m.rebuildContent()
	m.updateCommentSidebar()
	if changed {
		m.positionTabViewport(step)
	}
	m.scrollToCursor()
}

type changeTarget struct {
	position int
	chunk    changeChunk
	comment  commentTarget
}

func (m *AppModel) changeTargets(tabIndex int) []changeTarget {
	t := &m.tabs[tabIndex]
	lines := m.visualLines(t)
	positions := make(map[lineRef]int, len(lines))
	for i, line := range lines {
		positions[line] = i
	}
	var targets []changeTarget
	if t.isBinary && !t.outsideChanges {
		// Binary changes have no source lines, but still need a navigation stop.
		targets = append(targets, changeTarget{position: 0})
	}
	for _, chunk := range t.changeChunks {
		position, ok := positions[m.changeCursor(t, chunk)]
		if !ok {
			position = len(lines) // A trailing deletion can anchor past EOF.
		}
		targets = append(targets, changeTarget{position: position, chunk: chunk})
	}
	for _, comment := range m.reviewTargets(tabIndex) {
		position := -1
		if comment.line != 0 {
			var ok bool
			position, ok = positions[lineRef{side: comment.side, line: comment.line}]
			if !ok {
				continue
			}
		}
		targets = append(targets, changeTarget{position: position, comment: comment})
	}
	if len(targets) == 0 {
		chunk := changeChunk{}
		if t.doc != nil && t.doc.HasLine(1) {
			chunk = changeChunk{startLine: 1, endLine: 1}
		}
		targets = append(targets, changeTarget{position: 0, chunk: chunk})
	}
	sort.SliceStable(targets, func(i, j int) bool {
		return targets[i].position < targets[j].position
	})
	return targets
}

// jumpToChange visits changes, all threads and form controls, stopping at
// the beginning and end of the review.
func (m *AppModel) jumpToChange(step int) bool {
	currentID := m.selectedCommentID()
	t := m.tab()
	reviewTargets := m.reviewTargets(m.activeTab)
	currentReview := m.currentCommentTarget(reviewTargets)
	cursor := m.visualLineIndex(t, lineRef{side: t.cursorSide, line: t.cursorLine})
	if t.isBinary && !t.cursorOnAnnotation {
		cursor = 0
	}
	if cursor < 0 && !t.cursorOnAnnotation && t.cursorLine == 0 && len(t.changeChunks) == 0 {
		cursor = 0
	}
	if cursor < 0 && t.cursorSide == "" && t.doc != nil && t.cursorLine > t.doc.LineCount() {
		cursor = len(m.visualLines(t))
	}
	for tabIndex := m.activeTab; tabIndex >= 0 && tabIndex < len(m.tabs); tabIndex += step {
		if m.isViewed(m.tabs[tabIndex].path) {
			continue
		}
		targets := m.changeTargets(tabIndex)
		current := -1
		if tabIndex == m.activeTab && (currentID != "" || currentReview >= 0) {
			for i, target := range targets {
				if currentID != "" && target.comment.id == currentID ||
					currentReview >= 0 && target.comment.formID != "" && target.comment == reviewTargets[currentReview] {
					current = i
					break
				}
			}
		}
		start := 0
		if step < 0 {
			start = len(targets) - 1
		}
		for i := start; i >= 0 && i < len(targets); i += step {
			target := targets[i]
			if tabIndex == m.activeTab {
				if current >= 0 {
					if (i-current)*step <= 0 {
						continue
					}
				} else if step > 0 {
					if target.position < cursor || (target.position == cursor && target.comment.id == "" && target.comment.formID == "") {
						continue
					}
				} else if target.position >= cursor {
					continue
				}
			}
			if target.comment.id != "" || target.comment.formID != "" {
				if target.comment.formID == "" && m.viewMode {
					m.viewMode = false
					m.recalculateLayout()
				}
				m.selectCommentTarget(tabIndex, target.comment, step)
			} else {
				m.focused = contentPane
				m.selectChange(tabIndex, target.chunk, step)
			}
			return true
		}
	}
	return false
}

func (m *AppModel) changeCursor(t *FileTab, chunk changeChunk) lineRef {
	if m.patch != nil && t.doc != nil && !t.doc.HasLine(chunk.startLine) {
		if dels := t.deletedAfter[chunk.startLine-1]; len(dels) > 0 {
			return lineRef{line: dels[0].OldLineNum, side: "old"}
		}
	}
	return lineRef{line: chunk.startLine}
}

func (m *AppModel) selectChange(tabIndex int, chunk changeChunk, step int) {
	changed := m.activateTab(tabIndex)
	t := m.tab()
	cursor := m.changeCursor(t, chunk)
	t.cursorLine, t.cursorSide = cursor.line, cursor.side
	t.cursorOnAnnotation = false
	t.cursorOnForm = false
	t.cursorAnnoIdx = 0
	m.rebuildContent()
	m.updateCommentSidebar()
	if changed {
		m.positionTabViewport(step)
	}
	m.scrollToChunk(chunk)
	if t.isBinary {
		m.contentViewport.SetYOffset(0)
	}
	if t.cursorSide == "old" {
		m.scrollToCursor()
	}
}

func pageScrollRows(height int, halfPage bool) int {
	if halfPage {
		return max(1, height/2)
	}
	return max(1, height-2)
}

// scrollFilePage keeps the cursor visible, using the second rendered row from
// the edge where the cursor scrolled out.  At a scroll limit, a half page
// moves the cursor by lines and a full page moves it to the edge.
func (m *AppModel) scrollFilePage(direction int, halfPage bool) tea.Cmd {
	height := m.contentViewport.Height()
	rows := pageScrollRows(height, halfPage)
	previousTop := m.contentViewport.YOffset()
	// The viewport may count the trailing newline as an extra blank row.
	if direction < 0 || previousTop+height < len(m.contentLayout.rows) {
		m.contentViewport.SetYOffset(previousTop + direction*rows)
	}
	top := m.contentViewport.YOffset()
	scrolled := top != previousTop
	t := m.tab()
	if !scrolled && halfPage {
		line, side := t.cursorLine, t.cursorSide
		warning := m.moveCursorBy(t, direction, rows)
		if line != t.cursorLine || side != t.cursorSide || t.cursorOnAnnotation || t.cursorOnForm {
			t.cursorOnAnnotation, t.cursorOnForm, t.cursorAnnoIdx = false, false, 0
			m.rebuildContent()
			m.contentViewport.SetYOffset(top)
		}
		if warning != "" {
			return m.setFooterNotice(warning, true)
		}
		return nil
	}
	step, inset := direction, 1
	if !scrolled {
		step, inset = -direction, 0
	}
	edge := top
	if step < 0 {
		edge = top + height - 1
	}
	var nearest contentMouseTarget
	var warning string
	bestDistance := height + 1
	for offset := range height {
		row := edge + step*offset
		xPositions := []int{0}
		if row < len(m.contentLayout.columns) && m.contentLayout.columns[row].split > 0 {
			// Visit the preferred column last so it wins ties for this row.
			xPositions = []int{0, m.contentLayout.columns[row].split + 3}
			if t.cursorSide == "old" {
				xPositions[0], xPositions[1] = xPositions[1], xPositions[0]
			}
		}
		distance := max(inset-offset, offset-inset)
		for _, x := range xPositions {
			target, ok := m.contentMouseTargetAt(x, row)
			if !ok || t.selecting && target.annotation {
				continue
			}
			if !target.annotation && !t.selecting {
				target.line = m.previewFocusRef(lineRef{line: target.line, side: target.side}).line
			}
			if t.selecting {
				if blocked := t.extendingLineSelection(lineRef{line: target.line, side: target.side}); blocked != "" {
					if warning == "" {
						warning = blocked
					}
					continue
				}
			}
			if scrolled && target.line == t.cursorLine && target.side == t.cursorSide && target.annotation == t.cursorOnAnnotation &&
				(!target.annotation || target.annotationIndex == t.cursorAnnoIdx) {
				if bestDistance == height+1 && warning != "" {
					return m.setFooterNotice(warning, true)
				}
				return nil
			}
			if distance <= bestDistance {
				nearest, bestDistance = target, distance
			}
		}
	}
	if bestDistance == height+1 || (nearest.line == t.cursorLine && nearest.side == t.cursorSide &&
		nearest.annotation == t.cursorOnAnnotation && nearest.annotationIndex == t.cursorAnnoIdx) {
		if warning != "" {
			return m.setFooterNotice(warning, true)
		}
		return nil
	}
	t.cursorLine, t.cursorSide = nearest.line, nearest.side
	t.cursorOnAnnotation, t.cursorAnnoIdx = nearest.annotation, nearest.annotationIndex
	t.cursorOnForm = false
	m.rebuildContent()
	m.contentViewport.SetYOffset(top)
	return nil
}

func (m *AppModel) scrollToCursor() {
	t := m.tab()
	height := m.sourceRevealHeight()
	if t.cursorOnAnnotation {
		id := m.selectedCommentID()
		if c, drifted := m.driftedComment(id); (m.viewMode || drifted) && m.threadCollapsed(id, c.Resolved, drifted, m.focused == contentPane) {
			for _, marker := range m.contentLayout.markers {
				for _, candidate := range marker.ids {
					if candidate == id {
						top := m.contentViewport.YOffset()
						if marker.rect.top < top {
							m.contentViewport.SetYOffset(marker.rect.top)
						}
						if marker.rect.bottom > top+height {
							m.contentViewport.SetYOffset(marker.rect.bottom - height)
						}
						return
					}
				}
			}
		}
	}
	if t.cursorLine == 0 && t.cursorOnAnnotation {
		start, end := -1, 0
		for row, target := range m.contentLayout.rows {
			if target.line == 0 && target.annotation && target.annotationIndex == t.cursorAnnoIdx {
				if start < 0 {
					start = row
				}
				end = row + 1
			}
		}
		if start >= 0 {
			m.contentViewport.SetYOffset(max(0, min(start, end-height)))
		}
		return
	}
	if t.doc == nil {
		return
	}
	r, ok := m.contentRenderedRange(t.cursorSide, t.cursorLine, t.cursorLine)
	if !ok {
		return
	}

	currentTop := m.contentViewport.YOffset()

	if r.start < currentTop {
		m.contentViewport.SetYOffset(r.start)
	}
	if r.end > currentTop+height {
		m.contentViewport.SetYOffset(r.end - height)
	}
}

const chunkScrollPadding = 4

// scrollToChunk scrolls the viewport to show the entire change chunk
// plus padding lines above and below for context.
func (m *AppModel) scrollToChunk(chunk changeChunk) {
	t := m.tab()
	if t.doc == nil {
		return
	}

	startLine := chunk.startLine - chunkScrollPadding
	if startLine < 1 {
		startLine = 1
	}
	endLine := chunk.endLine + chunkScrollPadding
	if endLine > t.doc.LineCount() {
		endLine = t.doc.LineCount()
	}
	r, ok := m.contentRenderedRange("", startLine, endLine)
	if !ok {
		return
	}

	m.contentViewport.SetYOffset(r.start)
}

func (m *AppModel) scrollToAnnotation(side string, startLine, endLine int) {
	t := m.tab()
	if t.doc == nil {
		return
	}
	if endLine == 0 {
		endLine = startLine
	}

	r, ok := m.contentRenderedRange(side, startLine, endLine)
	if !ok {
		return
	}

	vpHeight := m.contentViewport.Height()

	offset := r.end - vpHeight
	if offset < 0 {
		offset = 0
	}
	if offset > r.start {
		offset = r.start
	}

	m.contentViewport.SetYOffset(offset)
}

func (m *AppModel) contentRenderedRange(side string, startLine, endLine int) (renderedRange, bool) {
	if contextSide(side) {
		for i, target := range m.contentLayout.rows {
			if contextSide(target.side) && target.line == startLine {
				return renderedRange{start: i, end: i + 1}, true
			}
		}
		return renderedRange{}, false
	}
	ranges := m.contentLayout.lineRanges
	if side == "old" {
		ranges = m.contentLayout.oldRanges
	}
	start, startOK := ranges[startLine]
	end, endOK := ranges[endLine]
	if !startOK || !endOK {
		return renderedRange{}, false
	}
	return renderedRange{start: start.start, end: end.end}, true
}

func (m *AppModel) scrollToSidebarCursor() {
	start, end := -1, 0
	for row, index := range m.sidebarTargets {
		if index == m.tab().sidebarCursor {
			if start < 0 {
				start = row
			}
			end = row + 1
		}
	}
	if start < 0 {
		return
	}
	height, offset := m.commentViewport.Height(), m.commentViewport.YOffset()
	if start < offset {
		m.commentViewport.SetYOffset(start)
	} else if end > offset+height {
		m.commentViewport.SetYOffset(min(start, end-height))
	}
}
