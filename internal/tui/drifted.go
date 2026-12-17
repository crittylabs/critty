package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v3/internal/review"
)

// commentLocation is a display location only; saved coordinates and scope stay intact.
func commentLocation(t *FileTab, c review.Comment) lineRef {
	sameSource := t.matchesCommit(c) || t.searchFile && c.CommitSHA != "" && c.CommitSHA == t.searchScope.revision
	if !sameSource || isGeneralCommentScope(c.Scope) || t.doc == nil || t.isBinary {
		return lineRef{}
	}
	if c.Side == "old" {
		if t.roundDiff != nil && t.roundDiff != t.diff {
			return lineRef{}
		}
		for _, lines := range t.deletedAfter {
			for _, line := range lines {
				if line.OldLineNum == c.EndAt() {
					return lineRef{side: c.Side, line: c.EndAt()}
				}
			}
		}
	} else if t.doc.HasLine(c.EndAt()) {
		return lineRef{line: c.EndAt()}
	}
	return lineRef{}
}

func commentDrifted(t *FileTab, c review.Comment) bool {
	return !isGeneralCommentScope(c.Scope) && (c.Drifted || commentLocation(t, c).line == 0 || c.Quote != "" && len(quoteSourceRanges(t, c)) == 0)
}

func tabAnnotation(t *FileTab, c review.Comment) annotation {
	ann := newAnnotation(c)
	ann.drifted = commentDrifted(t, c)
	return ann
}

func driftedContext(c review.Comment) string {
	quote := c.Quote
	if quote == "" {
		quote = c.Anchor
	}
	context := "Position could not be tracked."
	if c.CommitSHA != "" {
		context = "Comment on commit " + headerLabel(c.CommitRef()) + "."
	}
	if quote != "" {
		context += "\nOriginal text:\n> " + strings.ReplaceAll(quote, "\n", "\n> ")
	}
	return context
}

func (m *AppModel) driftedComment(id string) (review.Comment, bool) {
	if m.tab().state != nil {
		for _, c := range m.tab().state.Comments {
			if c.ID == id {
				return c, commentDrifted(m.tab(), c)
			}
		}
	}
	return review.Comment{}, false
}

type commentMarker struct {
	rect mouseRect
	ids  []string
}

func (m *AppModel) commentMarkerGroups() map[lineRef][]string {
	groups := make(map[lineRef][]string)
	anchored := make(map[lineRef][]string)
	if m.tab().state != nil {
		for _, c := range m.tab().state.Comments {
			ref := commentLocation(m.tab(), c)
			if m.viewMode || !isGeneralCommentScope(c.Scope) && commentDrifted(m.tab(), c) {
				groups[ref] = append(groups[ref], c.ID)
			} else if ref.line > 0 {
				anchored[ref] = append(anchored[ref], c.ID)
			}
		}
	}
	for ref, ids := range anchored {
		if len(groups[ref]) == 0 {
			groups[ref] = ids
		}
	}
	return groups
}

func (m AppModel) commentMarkerColumns(groups map[lineRef][]string) int {
	if len(groups) == 0 || m.contentViewport.Width() <= m.sourceGutterWidth()+10 {
		return 0
	}
	// Reserve both cells even for open threads so resolving one keeps the text in place.
	return lipgloss.Width(m.icons.ResolvedComment())
}

type commentRangeRail struct {
	start, continuation, unresolved bool
}

func commentRangeRails(t *FileTab) map[lineRef]commentRangeRail {
	rails := make(map[lineRef]commentRangeRail)
	if t.state == nil {
		return rails
	}
	for _, c := range t.state.Comments {
		if isGeneralCommentScope(c.Scope) || commentDrifted(t, c) {
			continue
		}
		for n := c.StartLine; n < c.EndAt(); n++ {
			ref := lineRef{side: c.Side, line: n}
			rail := rails[ref]
			rail.start = rail.start || n == c.StartLine
			rail.continuation = rail.continuation || n > c.StartLine
			rail.unresolved = rail.unresolved || !c.Resolved
			rails[ref] = rail
		}
	}
	return rails
}

// decorateCommentMarkers draws the range and its clickable endpoint at the right edge.
func (m *AppModel) decorateCommentMarkers(content string, layout *renderedContentLayout, groups map[lineRef][]string) string {
	columns := m.commentMarkerColumns(groups)
	if columns == 0 {
		return content
	}
	rows := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	first, last := make(map[lineRef]int), make(map[lineRef]int)
	rails := commentRangeRails(m.tab())
	type commentSourceRow struct {
		ref lineRef
		y   int
	}
	var sourceRows []commentSourceRow
	mark := func(target contentMouseTarget, y int) {
		if target.annotation || target.passive || target.endOfFile || (target.line <= 0 && !target.drifted) {
			return
		}
		ref := lineRef{side: target.side, line: target.line}
		if _, hasRail := rails[ref]; !hasRail && len(groups[ref]) == 0 {
			return
		}
		if _, seen := first[ref]; !seen {
			first[ref] = y
		}
		last[ref] = y
		sourceRows = append(sourceRows, commentSourceRow{ref, y})
	}
	for y, target := range layout.rows {
		if y < len(layout.columns) && layout.columns[y].split > 0 {
			mark(layout.columns[y].left, y)
			mark(layout.columns[y].right, y)
		} else {
			mark(target, y)
		}
	}
	type gutterRow struct {
		commentRangeRail
		ids []string
	}
	marks := make(map[int]gutterRow)
	for _, source := range sourceRows {
		rail := rails[source.ref]
		row := marks[source.y]
		if source.y == last[source.ref] {
			row.ids = append(row.ids, groups[source.ref]...)
		}
		row.start = row.start || rail.start && source.y == first[source.ref]
		row.continuation = row.continuation || rail.continuation || rail.start && source.y > first[source.ref]
		row.unresolved = row.unresolved || rail.unresolved
		marks[source.y] = row
	}
	x := m.contentViewport.Width() - columns
	bubble := m.icons.CommentBubble()
	selected := m.selectedCommentID()
	for y := range rows {
		row := marks[y]
		glyph := ""
		unresolved := row.unresolved
		switch {
		case len(row.ids) > 0:
			glyph, unresolved = bubble, false
			for _, id := range row.ids {
				c, _ := m.driftedComment(id)
				unresolved = unresolved || !c.Resolved
			}
			if slices.Contains(row.ids, selected) {
				c, _ := m.driftedComment(selected)
				unresolved = !c.Resolved
			}
			if !unresolved {
				glyph = m.icons.ResolvedComment()
			}
			layout.markers = append(layout.markers, commentMarker{
				rect: mouseRect{left: x, right: x + columns, top: y, bottom: y + 1}, ids: row.ids,
			})
		case row.start && row.continuation:
			glyph = "┤"
		case row.start:
			glyph = "┐"
		case row.continuation:
			glyph = "│"
		}
		if glyph != "" {
			fg := textColors.green
			if unresolved {
				fg = unreadDotStyle.GetForeground()
			}
			rows[y] = fitDiffCell(rows[y], x) + lipgloss.NewStyle().Width(columns).Foreground(quoteForeground(fg, nil)).Render(glyph)
		}
	}
	return strings.Join(rows, "\n") + "\n"
}

func (m *AppModel) selectMarker(ids []string) {
	id := ids[0]
	selected := m.selectedCommentID()
	for _, candidate := range ids {
		if candidate == selected {
			id = selected
			break
		}
	}
	if m.viewMode || m.openAll {
		m.openCommentThread(id)
		return
	}
	if _, drifted := m.driftedComment(id); !drifted {
		if len(ids) > 1 && m.followQuotedThreads(ids) {
			return
		}
		m.navigateCommentReference(commentNavigationURI("comment", id))
		return
	}
	if len(ids) > 1 {
		t := m.tab()
		if t.expandedDrifted == nil {
			t.expandedDrifted = make(map[string]bool)
		}
		expand := false
		for _, id := range ids {
			c, _ := m.driftedComment(id)
			expand = expand || m.threadCollapsed(id, c.Resolved, true, id == selected)
		}
		for _, id := range ids {
			t.expandedDrifted[id] = expand
			delete(t.foldedComments, id)
		}
	}
	for _, target := range m.commentTargets(m.activeTab) {
		if target.id == id {
			m.selectComment(m.activeTab, target)
			if len(ids) == 1 {
				m.toggleDrifted(id)
			}
			return
		}
	}
}

func (m *AppModel) driftedExpanded(id string, resolved bool) bool {
	if m.viewMode {
		return false
	}
	if m.openAll {
		return true
	}
	if expanded, ok := m.tab().expandedDrifted[id]; ok {
		return expanded
	}
	return !resolved
}

func (m *AppModel) toggleDrifted(id string) {
	if m.viewMode || m.openAll {
		m.openCommentThread(id)
		return
	}
	if c, _ := m.driftedComment(id); c.Resolved {
		m.openCommentThread(id)
		return
	}
	t := m.tab()
	if t.expandedDrifted == nil {
		t.expandedDrifted = make(map[string]bool)
	}
	t.expandedDrifted[id] = m.threadCollapsed(id, false, true, m.selectedCommentID() == id)
	delete(t.foldedComments, id)
	m.rebuildContent()
	m.updateCommentSidebar()
	m.scrollToCursor()
}
