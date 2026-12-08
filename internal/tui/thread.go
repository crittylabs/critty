package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/icons"
	"github.com/crittylabs/critty/v2/internal/review"
)

const (
	maxThreadLines = 10
	threadPadding  = 1
)

func threadBodyWidth(width int) int {
	return max(1, width-2*(1+threadPadding))
}

func (m *AppModel) isCommentPending(id string, round int, imported bool) bool {
	if id == "" || imported || m.session == nil {
		return false
	}
	if pr := m.session.CJ.GitHub; pr != nil {
		return !pr.SentComments[id]
	}
	return round > 0 && round == m.reviewRound() && !m.session.CJ.RoundState.Finished
}

func pendingCommentBadgeStyle() lipgloss.Style {
	pick := lipgloss.LightDark(terminalIsDark)
	return lipgloss.NewStyle().
		Foreground(pick(lipgloss.Color("#795500"), lipgloss.Color("#E4B543"))).
		Background(pick(lipgloss.Color("#FFF0C7"), lipgloss.Color("#403218")))
}

func (m AppModel) pendingCommentBadge() string {
	style := pendingCommentBadgeStyle()
	return m.headerRightDivider(threadHeaderStyle, style) + style.Render(" ● Pending ") +
		m.headerRightDivider(style, lipgloss.NewStyle())
}

type threadDeleteRegion struct {
	rect    mouseRect
	replyID string
}

type threadLayout struct {
	lines   []string
	starts  []int
	deletes []threadDeleteRegion
}

type renderedThread struct {
	text    string
	deletes []threadDeleteRegion
}

func (m *AppModel) layoutThread(comment review.Comment, width int, original []string) threadLayout {
	return m.layoutThreadWithImages(comment, "", width, !m.images.hidden && m.modal == noModal, !m.readOnly, original)
}

func commentRoundLabel(round int) string {
	if round <= 0 {
		return ""
	}
	return commentLineStyle.Bold(false).Render(fmt.Sprintf(" · Round %d", round))
}

func commentHeading(author, createdAt string, round int) string {
	if author == "" {
		author = "anonymous"
	}
	var meta string
	if created, err := time.Parse(time.RFC3339, createdAt); err == nil {
		meta = " on " + created.Local().Format("2006-01-02 15:04")
	}
	if round > 0 {
		meta += fmt.Sprintf(" in Round %d", round)
	}
	return author + commentLineStyle.Bold(false).Render(meta)
}

func (m *AppModel) layoutThreadWithImages(comment review.Comment, editingID string, width int, showImages, showDelete bool, original []string, suggestion ...chroma.Lexer) threadLayout {
	var layout threadLayout
	bodyWidth := threadBodyWidth(width)
	border := lipgloss.RoundedBorder()
	ld := lipgloss.LightDark(terminalIsDark)
	rail := lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#EEF2F7"), lipgloss.Color("#202B3D")))
	edge := lipgloss.NewStyle().Foreground(threadHeaderStyle.GetBackground())
	left := edge.Render(icons.Plain.Edge(icons.PillLeft))
	right := edge.Render(m.icons.Edge(icons.TabRight))
	headerGap := " "
	if m.icons == icons.Nerd {
		headerGap = ""
	}
	appendComment := func(author, createdAt string, round int, body string, original []string, pending, deletable bool, replyID string) {
		border, rail := border, rail
		if pending {
			border.Top, border.Bottom, border.Left, border.Right = "╌", "╌", "┆", "┆"
			rail = lipgloss.NewStyle().Foreground(pendingCommentBadgeStyle().GetBackground())
		}
		layout.starts = append(layout.starts, len(layout.lines))
		mark := m.icons.Glyph(icons.Comment, "💬")
		if author != "" && author == m.author {
			mark = m.icons.Glyph(icons.Edit, "✏️")
		}
		header := m.commentAuthorStyle(author).Bold(true).
			Render(m.icons.Join(mark, commentHeading(author, createdAt, round)))
		content := m.renderMarkdownWithReferences(author, body, "", bodyWidth, showImages, suggestion...)
		var rows []string
		if len(original) > 0 {
			rows = append(rows, original...)
			rows = append(rows, "")
		}
		rows = append(rows, strings.Split(content, "\n")...)
		if width < 6 {
			layout.lines = append(layout.lines, hardwrapStyledRows(header, max(1, width))...)
			layout.lines = append(layout.lines, rows...)
			return
		}
		trailing, headerWidth := right, width-5
		var deleteButton string
		if pending {
			badge := m.pendingCommentBadge()
			extra := lipgloss.Width(badge) - lipgloss.Width(right)
			if headerWidth > extra {
				trailing, headerWidth = badge, headerWidth-extra
				if showDelete && deletable {
					style := pendingCommentBadgeStyle()
					fill := style.GetBackground()
					button := m.headerEdge(icons.PillLeft, fill, lipgloss.NewStyle()) +
						style.Render(" "+m.icons.Trash()+" ") +
						m.headerEdge(icons.PillRight, fill, lipgloss.NewStyle())
					if buttonWidth := lipgloss.Width(button); headerWidth > buttonWidth {
						deleteButton = button
						headerWidth -= buttonWidth
					}
				}
			}
		}
		title := left + paintInlineColors(threadHeaderStyle, ansi.Truncate(header, headerWidth, "…"), inlineColorOptions{adjustContrast: true}) + trailing
		ruleWidth := width - 1 - lipgloss.Width(title) - len(headerGap) - lipgloss.Width(deleteButton)
		top := title + headerGap
		if deleteButton != "" {
			top += rail.Render(strings.Repeat(border.Top, ruleWidth-1))
			x, y := lipgloss.Width(top), len(layout.lines)
			layout.deletes = append(layout.deletes, threadDeleteRegion{
				rect:    mouseRect{left: x, right: x + lipgloss.Width(deleteButton), top: y, bottom: y + 1},
				replyID: replyID,
			})
			top += deleteButton
			ruleWidth = 1
		}
		top += rail.Render(strings.Repeat(border.Top, ruleWidth) + border.TopRight)
		padding := strings.Repeat(" ", threadPadding)
		for i, row := range rows {
			row = ansi.Truncate(row, bodyWidth, "")
			rows[i] = padding + row + strings.Repeat(" ", bodyWidth-lipgloss.Width(row)) + padding
		}
		for line := range strings.SplitSeq(renderPane(top, strings.Join(rows, "\n"), border, rail), "\n") {
			layout.lines = append(layout.lines, line)
		}
	}
	appendComment(comment.Author, comment.CreatedAt, comment.ReviewRound, comment.Body, original,
		m.isCommentPending(comment.ID, comment.ReviewRound, comment.GitHubID != 0),
		len(comment.Replies) == 0 && m.authoredThisRound(comment.Author, comment.ReviewRound), "")
	for _, reply := range comment.Replies {
		if editingID != "" && reply.ID == editingID {
			continue
		}
		appendComment(reply.Author, reply.CreatedAt, reply.ReviewRound, reply.Body, nil,
			m.isCommentPending(reply.ID, reply.ReviewRound, reply.ImportedFromGitHub()),
			m.authoredThisRound(reply.Author, reply.ReviewRound), reply.ID)
	}
	return layout
}

func (t threadLayout) initialOffset(height int) int {
	if len(t.starts) == 0 {
		return 0
	}
	return min(t.starts[len(t.starts)-1], max(0, len(t.lines)-height))
}

type threadViewKey struct {
	path    string
	id      string
	sidebar bool
}

type threadScroll struct {
	offset, maxOffset, height int
	manual                    bool
	lastReply                 string
	replies                   int
	revealReply               string
}

func (m *AppModel) threadHeight(sidebar bool) int {
	height := m.contentViewport.Height()
	if sidebar {
		height = m.commentViewport.Height()
	}
	if height == 0 {
		return maxThreadLines
	}
	return max(1, min(maxThreadLines, height-4))
}

func (m *AppModel) renderThread(key threadViewKey, author, body string, replies []review.Reply, width int, focused bool) renderedThread {
	key.path = m.tab().path
	c, drifted := m.driftedComment(key.id)
	original := m.originalSourceQuote(c, threadBodyWidth(width))
	if drifted {
		if len(original) > 0 {
			c.Anchor, c.Quote = "", ""
		}
		body = driftedContext(c) + "\n\n" + body
	} else if c.CommitSHA != "" && !m.tab().matchesCommit(c) {
		body = "Comment on commit " + headerLabel(c.CommitRef()) + ".\n\n" + body
	}
	c.ID, c.Author, c.Body, c.Replies = key.id, author, body, replies
	layout := m.layoutThread(c, width, original)
	height := min(m.threadHeight(key.sidebar), len(layout.lines))
	initial := layout.initialOffset(height)
	lastReply := ""
	if len(replies) > 0 {
		lastReply = replies[len(replies)-1].ID
	}
	if m.threadScrolls == nil {
		m.threadScrolls = make(map[threadViewKey]threadScroll)
	}
	scroll := m.threadScrolls[key]
	if !focused || scroll.replies != len(replies) || scroll.lastReply != lastReply {
		scroll.manual = false
	}
	scroll.height = height
	scroll.maxOffset = max(0, len(layout.lines)-height)
	scroll.replies, scroll.lastReply = len(replies), lastReply
	if focused && scroll.revealReply != "" {
		for i, reply := range replies {
			if reply.ID == scroll.revealReply {
				scroll.offset = min(layout.starts[i+1], scroll.maxOffset)
				scroll.manual = true
				break
			}
		}
		scroll.revealReply = ""
	}
	if scroll.manual {
		scroll.offset = min(scroll.offset, scroll.maxOffset)
	} else {
		scroll.offset = initial
	}
	m.threadScrolls[key] = scroll
	if !focused && len(original) == 0 && (key.sidebar || height < 3) {
		return renderedThread{text: m.renderLatestComment(c, width, height)}
	}
	end := min(len(layout.lines), scroll.offset+height)
	rows := append([]string(nil), layout.lines[scroll.offset:end]...)
	var deletes []threadDeleteRegion
	for _, button := range layout.deletes {
		if button.rect.top >= scroll.offset && button.rect.top < end {
			button.rect.top -= scroll.offset
			button.rect.bottom -= scroll.offset
			deletes = append(deletes, button)
		}
	}
	if scroll.maxOffset > 0 {
		up, down := " ", " "
		if scroll.offset > 0 {
			up = "↑"
		}
		if scroll.offset+height < len(layout.lines) {
			down = "↓"
		}
		status := fmt.Sprintf("%s %d–%d/%d %s", up, scroll.offset+1,
			min(len(layout.lines), scroll.offset+height), len(layout.lines), down)
		rows = append(rows, footerStyle.Render(ansi.Truncate(status, max(1, width), "")))
	}
	return renderedThread{text: strings.Join(rows, "\n"), deletes: deletes}
}

func (m *AppModel) renderLatestComment(comment review.Comment, width, height int) string {
	author, body, createdAt, round := comment.Author, comment.Body, comment.CreatedAt, comment.ReviewRound
	if n := len(comment.Replies); n > 0 {
		latest := comment.Replies[n-1]
		author, body, createdAt, round = latest.Author, latest.Body, latest.CreatedAt, latest.ReviewRound
	}
	prefix := ansi.Strip(commentHeading(author, createdAt, round)) + ": "
	lines := strings.Split(m.renderCommentContent(author, body, prefix, width), "\n")
	if len(lines) > height {
		lines = append(lines[:height], footerStyle.Render("↓"))
	}
	return strings.Join(lines, "\n")
}

func (m *AppModel) scrollThread(key threadViewKey, direction int, page bool) bool {
	key.path = m.tab().path
	scroll, ok := m.threadScrolls[key]
	if !ok || scroll.maxOffset == 0 {
		return false
	}
	delta := 3
	if page {
		delta = scroll.height
	}
	offset := max(0, min(scroll.maxOffset, scroll.offset+direction*delta))
	if offset == scroll.offset {
		return false
	}
	scroll.offset = offset
	scroll.manual = true
	m.threadScrolls[key] = scroll
	m.rebuildContent()
	m.updateCommentSidebar()
	return true
}
