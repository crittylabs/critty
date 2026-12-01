package tui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/icons"
	"github.com/crittylabs/critty/v2/internal/review"
)

func (m AppModel) canCompareRound(t *FileTab) bool {
	if m.session == nil || m.session.CJ.RoundState.PreviousFiles == nil || t.doc == nil || t.isBinary || t.doc.Known != nil ||
		t.attachment != nil || t.path == overallCommentsPath || t.outsideChanges {
		return false
	}
	snapshot, found := m.previousSnapshot(t)
	if found {
		return !snapshot.Partial && snapshot.Textconv == t.textconv
	}
	return m.filePath == "" && m.patch == nil
}

func (m AppModel) previousSnapshot(t *FileTab) (review.SnapshotFile, bool) {
	files := m.session.CJ.RoundState.PreviousFiles
	snapshot, found := files[t.path]
	if !found && t.oldPath != "" {
		snapshot, found = files[t.oldPath]
	}
	return snapshot, found
}

// The scope control belongs to the review header, including on auxiliary tabs.
func (m AppModel) roundTarget() int {
	if m.session == nil || m.session.CJ.RoundState.PreviousFiles == nil {
		return -1
	}
	if len(m.tabs) > 0 && m.canCompareRound(m.tab()) {
		return m.activeTab
	}
	for i := range m.tabs {
		if m.canCompareRound(&m.tabs[i]) {
			return i
		}
	}
	return -1
}

// Files that left the selected Git scope have no current review coordinate.
func (m AppModel) departedRoundPaths() string {
	if m.filePath != "" {
		return ""
	}
	state := m.session.CJ.RoundState
	var paths []string
	renamed := make(map[string]bool)
	for _, t := range m.tabs {
		if t.oldPath != "" && !t.outsideChanges {
			renamed[t.oldPath] = true
		}
	}
	for path := range state.PreviousFiles {
		if !m.roundAttachmentPaths[path] && !renamed[path] && state.Files[path].OutsideScope {
			paths = append(paths, headerLabel(path))
		}
	}
	if len(paths) == 0 {
		return ""
	}
	sort.Strings(paths)
	return "Left the review since the last submission: " + strings.Join(paths, ", ")
}

func (m *AppModel) applyRoundDiff(t *FileTab) {
	t.roundDiff = nil
	t.enteredRound = false
	if m.showRound {
		snapshot, found := m.previousSnapshot(t)
		t.enteredRound = !found
		if !found && t.diff != nil {
			// A newly reviewed tracked file contributes its ordinary Git patch.
			t.roundDiff = t.diff
		} else {
			t.roundDiff = gitpkg.CompareText(snapshot.Content, t.doc.Content)
		}
	}
	t.applyWhitespace(m.ignoreWhitespace)
}

func (m *AppModel) setRoundScope(round bool) tea.Cmd {
	index := m.roundTarget()
	if index < 0 && m.session != nil && m.session.CJ.RoundState.PreviousFiles != nil {
		return m.flashNotice("No comparable files. Round comparison needs complete text.")
	}
	if index < 0 || m.showRound == round {
		return nil
	}
	if round && index != m.activeTab {
		for i := range m.tabs {
			t := &m.tabs[i]
			if m.canCompareRound(t) {
				snapshot, found := m.previousSnapshot(t)
				if !found || snapshot.Content != t.doc.Content {
					index = i
					break
				}
			}
		}
		m.selectTab(index)
	}
	attention := m.captureDiffAttention()
	m.showRound = round
	for i := range m.tabs {
		t := &m.tabs[i]
		if !m.canCompareRound(t) {
			continue
		}
		t.leaveDiffSide()
		m.applyRoundDiff(t)
	}
	m.textSelection = contentTextSelection{}
	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
	if attention.target.side == "old" {
		m.scrollToCursor()
	} else {
		m.restoreDiffAttention(attention)
	}
	return nil
}

func (t *FileTab) leaveDiffSide() {
	if t.cursorSide == "old" {
		for anchor, lines := range t.deletedAfter {
			for _, line := range lines {
				if line.OldLineNum == t.cursorLine {
					t.cursorLine = min(anchor+1, max(1, t.doc.LineCount()))
					t.cursorSide = ""
					break
				}
			}
			if t.cursorSide == "" {
				break
			}
		}
		t.cursorOnAnnotation, t.cursorOnForm = false, false
	}
	if t.selectSide == "old" {
		t.selecting = false
	}
}

func (m *AppModel) appendRoundNotice(b *strings.Builder, layout *renderedContentLayout) {
	t := m.tab()
	if m.roundDepartures != "" && (m.showRound || m.roundTarget() < 0) {
		layout.appendBlock(b, ansi.Wrap(m.roundDepartures, max(1, m.contentViewport.Width()), ""), contentMouseTarget{})
	}
	if m.showRound && t.roundDiff == nil && t.attachment == nil && t.path != overallCommentsPath && !t.outsideChanges {
		layout.appendBlock(b, "Round comparison unavailable for this file.", contentMouseTarget{})
	}
	if t.enteredRound {
		layout.appendBlock(b, "Added to the review since the last submission.", contentMouseTarget{})
	} else if t.roundDiff != nil && len(t.changeChunks) == 0 {
		layout.appendBlock(b, "No changes since the last submission.", contentMouseTarget{})
	}
}

func (m AppModel) roundScopeSegments() (all, round string) {
	if m.roundTarget() < 0 {
		return "", ""
	}
	base := reviewBarStyle
	active := modalBtnFocusedLabel.Padding(0)
	left, right := " ", " "
	if m.icons {
		left, right = "", ""
	}
	edge := base.Foreground(active.GetBackground())
	if m.showRound {
		return base.Render(left + "all"), edge.Render("▐") + active.Render("round") + edge.Render(m.icons.Edge(icons.PillRight))
	}
	return edge.Render(m.icons.Edge(icons.PillLeft)) + active.Render("all") + edge.Render("▌"), base.Render("round" + right)
}
