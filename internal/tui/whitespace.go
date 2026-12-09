package tui

import (
	"sort"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
)

func (m AppModel) whitespaceButton() string {
	if !m.multiFile && (len(m.tabs) == 0 || m.tab().roundDiff == nil) {
		return ""
	}
	return diffControlStyle().Render("Diff:")
}

func (m *AppModel) toggleWhitespace() {
	m.ignoreWhitespace = !m.ignoreWhitespace
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.displayDiff() == nil || t.doc == nil {
			continue
		}
		t.applyWhitespace(m.ignoreWhitespace)
		t.ensureHighlightCache()
		if t.cursorSide == "old" {
			visible := false
			for _, lines := range t.deletedAfter {
				for _, line := range lines {
					visible = visible || line.OldLineNum == t.cursorLine
				}
			}
			if !visible {
				for anchor, lines := range t.displayDiff().DeletedAfter {
					for _, line := range lines {
						if line.OldLineNum == t.cursorLine {
							t.cursorLine = min(anchor+1, t.doc.LineCount())
							t.cursorSide = ""
							t.cursorOnAnnotation = false
							break
						}
					}
					if t.cursorSide == "" {
						break
					}
				}
			}
		}
		// A selection may include old lines that are no longer displayed.
		if t.selectSide == "old" {
			t.selecting = false
		}
	}
	m.rebuildContent()
	m.updateCommentSidebar()
	m.scrollToCursor()
}

func (t *FileTab) applyWhitespace(ignore bool) {
	info := t.displayDiff()
	if !ignore || info == nil {
		t.setDisplayLines(info)
		return
	}
	filtered := info.IgnoreWhitespace(t.doc.Lines)
	t.setDisplayLines(filtered)
	if t.roundDiff == nil {
		keepCommentedDeletions(t, filtered)
	}
}

// Keep the old-side context for existing threads, even when the replacement
// itself is ignored.  These retained lines are not change-navigation targets.
func keepCommentedDeletions(t *FileTab, info *gitpkg.DiffInfo) {
	if t.state == nil {
		return
	}
	visible := make(map[int]bool)
	for _, lines := range info.DeletedAfter {
		for _, line := range lines {
			visible[line.OldLineNum] = true
		}
	}
	for anchor, lines := range t.diff.DeletedAfter {
		for _, line := range lines {
			if visible[line.OldLineNum] {
				continue
			}
			for _, c := range t.state.Comments {
				if t.matchesCommit(c) && c.Scope != "file" && c.Side == "old" && c.StartLine <= line.OldLineNum && c.EndAt() >= line.OldLineNum {
					line.Inline = nil
					info.DeletedAfter[anchor] = append(info.DeletedAfter[anchor], line)
					break
				}
			}
		}
		sort.Slice(info.DeletedAfter[anchor], func(i, j int) bool {
			return info.DeletedAfter[anchor][i].OldLineNum < info.DeletedAfter[anchor][j].OldLineNum
		})
	}
}
