package tui

import tea "charm.land/bubbletea/v2"

type scrollTarget int

const (
	scrollFile scrollTarget = iota
	scrollFolder
	scrollComments
	scrollTree
	scrollOutline
	scrollStory
	scrollResults
	scrollCommit
	scrollDialog
	scrollReference
	scrollThreadBody
	scrollFrontmatter
	scrollFolderFrontmatter
	scrollStoryFrontmatter
	scrollCompletion
	scrollTypeMenu
)

type scrollbarDrag struct {
	target  scrollTarget
	modal   modalType
	origin  tea.Mouse
	thumb   scrollThumb
	thread  threadViewKey
	moved   bool
	lastY   int
	applied bool
}

func (m *AppModel) scrollbarAt(mouse tea.Mouse) *scrollbarDrag {
	hit := func(target scrollTarget, thumb scrollThumb) *scrollbarDrag {
		if thumb.page < 2 || mouse.Y < thumb.track || mouse.Y >= thumb.track+thumb.page {
			return nil
		}
		return &scrollbarDrag{target: target, modal: m.modal, origin: mouse, thumb: thumb}
	}
	if m.modal != noModal {
		return m.dialogScrollbarAt(mouse, hit)
	}
	if m.projectSearchFocused() && m.search.menu.active() {
		panel := m.projectLayout()
		if r := panel.menuRect; r.contains(mouse) {
			if mouse.X == r.right-1 {
				return hit(scrollTypeMenu, newScrollThumb(r.top+1, len(m.search.menu.items), r.bottom-r.top-2, panel.menuOffset))
			}
			return nil
		}
	}
	if drag := m.frontmatterScrollbarAt(mouse); drag != nil {
		return drag
	}
	return m.paneScrollbarAt(mouse, hit)
}

type scrollbarHit func(scrollTarget, scrollThumb) *scrollbarDrag

func (m *AppModel) dialogScrollbarAt(mouse tea.Mouse, hit scrollbarHit) *scrollbarDrag {
	switch m.modal {
	case diffScopeModal, commitPickerModal:
		r, first := m.pickerBounds()
		if mouse.X == r.right-1+m.pickerFrame() && r.right-r.left > 1 {
			return hit(scrollDialog, newScrollThumb(r.top, m.pickerCount(), m.pickerPageSize(), first))
		}
		return nil
	default:
		_, layout := m.renderReviewScreen()
		_, menu := m.completionLayout(layout.modalRegions, m.width, m.height)
		if menu.contains(mouse) {
			if mouse.X == menu.right-1 {
				return hit(scrollCompletion, newScrollThumb(menu.top+1, len(m.completion.items), menu.bottom-menu.top-2, m.completion.offset))
			}
			return nil
		}
		for _, region := range layout.modalRegions {
			r, a := region.rect, region.action
			if mouse.X != r.right-1 {
				continue
			}
			if a.scrollbar != nil {
				return hit(scrollDialog, *a.scrollbar)
			}
			if a.scrollable && a.scrollMaxOffset > 0 {
				page := r.bottom - r.top - 2
				return hit(scrollReference, newScrollThumb(r.top+1, page+a.scrollMaxOffset, page, a.scrollOffset))
			}
		}
		return nil
	}
}

func (m *AppModel) paneScrollbarAt(mouse tea.Mouse, hit scrollbarHit) *scrollbarDrag {
	if mouse.X != m.width-1 && mouse.X != m.contentPaneWidth()-1 {
		return nil
	}
	_, top, right, _ := m.contentBounds()
	if mouse.X == m.width-1 && m.comparison.active() && mouse.Y < top {
		offset, page := m.commitViewport()
		return hit(scrollCommit, newScrollThumb(m.headerHeight()-1-page, len(m.messageRows()), page, offset))
	}
	if mouse.X == right {
		if p := m.folder.pane; p != nil {
			return hit(scrollFolder, viewportScrollThumb(top, p.contentViewport))
		}
		if len(m.tabs) > 0 {
			return hit(scrollFile, viewportScrollThumb(top, m.contentViewport))
		}
	}
	if mouse.X != m.width-1 || !m.sidebarVisible() {
		return nil
	}
	switch m.sidebarView {
	case filesView:
		if !m.singleFileView() {
			if mouse.Y < top+m.fileTree.viewport.Height() {
				return hit(scrollTree, viewportScrollThumb(top, m.fileTree.viewport))
			}
			top += m.fileTree.viewport.Height() + 1
		}
		return hit(scrollOutline, viewportScrollThumb(top, m.outline.viewport))
	case storyView:
		return hit(scrollStory, viewportScrollThumb(top, m.story.viewport))
	case projectSearchView:
		return hit(scrollResults, m.projectLayout().thumb.translated(top))
	default:
		return hit(scrollComments, viewportScrollThumb(top, m.commentViewport))
	}
}

// The file scrollbar shares a column with the resize handle.  Lock the
// gesture on the first movement, before queuing a resize frame.
func (m *AppModel) chooseBorderDrag(mouse tea.Mouse) {
	d := m.scrollDrag
	if m.paneResize.divider == noDivider || mouse.Button != tea.MouseLeft {
		return
	}
	dx, dy := mouse.X-d.origin.X, mouse.Y-d.origin.Y
	if max(dx, -dx) > max(dy, -dy) {
		m.scrollDrag = nil
	} else if dy != 0 {
		m.paneResize = paneResizeDrag{}
	}
}

func (d *scrollbarDrag) position(y int) int {
	t := d.thumb
	if t.page == 1 {
		return min(t.limit, max(0, t.offset+y-d.origin.Y))
	}
	pos, travel := y-t.track, t.page-1
	// Keep the grabbed cell under the pointer.  A click instead maps the
	// entire track to the full scroll range, including both endpoints.
	if d.moved && t.contains(d.origin.Y) {
		if y == d.origin.Y {
			return t.offset
		}
		pos -= d.origin.Y - t.top
		travel = t.page - (t.bottom - t.top)
	}
	return (min(travel, max(0, pos))*t.limit + travel/2) / travel
}

func (m *AppModel) dragScrollbar(mouse tea.Mouse, release bool) tea.Cmd {
	d := m.scrollDrag
	if release || m.modal != d.modal {
		m.scrollDrag = nil
		m.paneResize = paneResizeDrag{}
	}
	if mouse.Button != tea.MouseLeft || m.modal != d.modal {
		return nil
	}
	if mouse.Y != d.origin.Y {
		d.moved = true
	}
	if d.applied && mouse.Y == d.lastY {
		return nil
	}
	if !release && !d.moved && (m.paneResize.divider != noDivider || d.thumb.contains(mouse.Y)) {
		return nil
	}
	d.lastY, d.applied = mouse.Y, true
	offset := d.position(mouse.Y)
	switch d.target {
	case scrollFile:
		m.contentViewport.SetYOffset(offset)
	case scrollFolder:
		if p := m.folder.pane; p != nil {
			p.contentViewport.SetYOffset(offset)
		}
	case scrollComments:
		m.commentViewport.SetYOffset(offset)
	case scrollTree:
		m.fileTree.viewport.SetYOffset(offset)
	case scrollOutline:
		m.outline.viewport.SetYOffset(offset)
	case scrollStory:
		m.story.scroll(offset - m.story.viewport.YOffset())
	case scrollCommit:
		m.scrollMessage(offset - m.comparison.offset)
	case scrollResults:
		s := m.search
		if len(s.hits) > 0 {
			index := (offset*(len(s.hits)-1) + d.thumb.limit/2) / d.thumb.limit
			if index != s.selected {
				return m.previewProjectHit(index)
			}
		}
	case scrollReference:
		m.modalReferenceOffset = offset
	case scrollCompletion:
		m.completion.scrollTo(offset, d.thumb.page)
	case scrollTypeMenu:
		m.search.menu.scrollTo(offset, d.thumb.page)
	case scrollFrontmatter:
		m.tab().frontmatterOffset = offset
		m.rebuildContent()
	case scrollFolderFrontmatter:
		if p := m.folder.pane; p != nil {
			p.tab().frontmatterOffset = offset
			p.rebuildContent()
		}
	case scrollStoryFrontmatter:
		m.story.tab.frontmatterOffset = offset
		m.layoutStory()
	case scrollThreadBody:
		if scroll, ok := m.threadScrolls[d.thread]; ok {
			scroll.offset, scroll.manual = offset, true
			m.threadScrolls[d.thread] = scroll
			m.rebuildContent()
			m.updateCommentSidebar()
		}
	case scrollDialog:
		m.scrollDialogTo(offset, d.thumb)
	}
	return nil
}

func (c *completionState) scrollTo(offset, page int) {
	c.offset = min(offset, max(0, len(c.items)-page))
	c.selected = min(max(c.selected, c.offset), c.offset+page-1, len(c.items)-1)
}

func (m *AppModel) scrollDialogTo(offset int, thumb scrollThumb) {
	center := offset + thumb.page/2
	if len(thumb.picks) > 0 {
		for center < len(thumb.picks) && thumb.picks[center] < 0 {
			center++
		}
		if center == len(thumb.picks) {
			return
		}
		center = thumb.picks[center]
	}
	switch m.modal {
	case helpModal:
		m.helpOffset = offset
	case diffScopeModal, commitPickerModal:
		m.pickerCursor = center
	case fileSelectModal:
		m.fileSelect.selected = center
	case formListModal:
		m.formList.selected = center
	case referenceMenuModal:
		m.linkChoices.selected = center
	default:
		// The textarea scrolls to reveal its cursor.  Place it on the
		// leading or trailing row of the requested page.
		ta := &m.modalTextarea
		delta := offset - ta.ScrollYOffset()
		if delta == 0 {
			return
		}
		if delta > 0 {
			delta += ta.Height() - 1
		}
		ta.BeginSelection(0, delta)
		ta.EndSelection()
		ta.SetHeight(ta.Height())
	}
}
