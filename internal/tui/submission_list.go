package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v2/internal/review"
)

type submissionItem struct {
	action, location string
	path, threadID   string
	pending          bool
	replyID          string
}

func (item submissionItem) label() string {
	if item.location == "" {
		return item.action
	}
	return item.action + " · " + item.location
}

func (m *AppModel) submissionItems(overallDraft string, pendingOnly bool) []submissionItem {
	if m.session == nil {
		return nil
	}
	cj := &m.session.CJ
	var items []submissionItem
	for _, c := range cj.ListComments(false) {
		path := overallCommentsPath
		if c.Path != nil {
			path = *c.Path
		}
		displayPath := path
		for _, tab := range m.tabs {
			if tab.path == path {
				displayPath = tab.displayPath()
				break
			}
		}
		appendItem := func(action string) {
			items = append(items, submissionItem{
				action: action, location: submissionLocation(displayPath, c),
				path: path, threadID: c.ID,
			})
		}
		if cj.GitHub != nil {
			if c.AIOnly {
				continue
			}
			appendPending := func(kind string, id int64, replyID string) {
				items = append(items, submissionItem{action: fmt.Sprintf("Pending %s #%d", kind, id), location: submissionLocation(displayPath, c), path: path, threadID: c.ID, replyID: replyID, pending: true})
			}
			if c.GitHubPending {
				appendPending("comment", c.GitHubID, "")
			}
			if c.GitHubID == 0 && c.ID != cj.RoundState.ReviewCommentID && !cj.SentInPriorPRRound(c.ID, c.ReviewRound) {
				appendItem("Comment")
			}
			for _, reply := range c.Replies {
				if reply.GitHubPending {
					appendPending("reply", reply.GitHubID, reply.ID)
				}
				if c.GitHubID != 0 && !reply.ImportedFromGitHub() && !cj.SentInPriorPRRound(reply.ID, reply.ReviewRound) && strings.TrimSpace(reply.Body) != "" {
					appendItem("Reply")
				}
			}
			if !pendingOnly && c.GitHubResolutionChanged() {
				action := "Unresolve"
				if c.Resolved {
					action = "Resolve"
				}
				appendItem(action)
			}
			continue
		}
		if m.authoredThisRound(c.Author, c.ReviewRound) {
			appendItem("Comment")
		}
		for _, reply := range c.Replies {
			if m.authoredThisRound(reply.Author, reply.ReviewRound) {
				appendItem("Reply")
			}
		}
	}
	if strings.TrimSpace(overallDraft) != "" {
		items = append(items, submissionItem{action: "Overall comment"})
	}
	if cj.GitHub != nil && !pendingOnly {
		viewed := cj.GitHubViewedChanges()
		for _, path := range slices.Sorted(maps.Keys(viewed)) {
			action := "Mark unviewed"
			if viewed[path] {
				action = "Mark viewed"
			}
			items = append(items, submissionItem{action: action, location: submissionPath(path), path: path})
		}
	}
	return items
}

func submissionLocation(path string, c review.ListedComment) string {
	switch c.Scope {
	case "review":
		return "Overall review"
	case "file":
		return submissionPath(path) + " (file)"
	}
	location := fmt.Sprintf("%s:%d", submissionPath(path), c.StartLine)
	if c.EndLine > c.StartLine {
		location += fmt.Sprintf("–%d", c.EndLine)
	}
	if c.Side == "old" {
		location += " (old)"
	}
	return location
}

func submissionPath(path string) string {
	if strings.ContainsAny(path, "\n\r\t\x1b") {
		return fmt.Sprintf("%q", path)
	}
	return path
}

func (m *AppModel) jumpToSubmissionItem(item submissionItem) {
	if item.path == "" {
		m.openFinishModal()
		return
	}
	m.leaveCommit()
	if item.path == overallCommentsPath {
		m.ensureOverallCommentsTab()
	}
	for i, tab := range m.tabs {
		if tab.path != item.path {
			continue
		}
		if item.pending {
			m.selectTab(i)
			m.focusComment(i, item.threadID)
			m.openPendingMessage(item.threadID, item.replyID)
			return
		}
		for _, target := range m.commentTargets(i) {
			if target.id == item.threadID {
				m.tabs[i].selecting = false
				m.selectComment(i, target)
				return
			}
		}
		m.selectTab(i)
		return
	}
}

func (m *AppModel) prSubmissionSummary(width int) string {
	var summary strings.Builder
	pendingOnly := m.finishVerdict == pendingVerdict
	heading := "Changes to submit"
	if pendingOnly {
		heading = "Changes to save on GitHub"
	}
	summary.WriteString(helpHeadingStyle.Render(heading))
	items := m.submissionItems(m.modalTextarea.Value(), pendingOnly)
	if m.session.CJ.GitHub.PendingReviewID != "" {
		summary.WriteString("\nIncludes your pending GitHub review.")
	} else if len(items) == 0 {
		summary.WriteString("\n" + footerStyle.Render("No comments or state changes"))
	}
	for _, item := range items {
		summary.WriteByte('\n')
		summary.WriteString(lipgloss.Wrap(item.label(), width, ""))
	}
	return summary.String()
}
