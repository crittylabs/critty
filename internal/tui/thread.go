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
	maxThreadLines   = 10
	threadQuoteInset = 1
	threadBodyInset  = threadQuoteInset + 1
)

func threadBodyWidth(width int) int {
	return max(1, width-threadBodyInset)
}

type threadLayout struct {
	lines  []string
	starts []int
}

func (m *AppModel) layoutThread(comment review.Comment, width int, original []string) threadLayout {
	return m.layoutThreadWithImages(comment, "", width, !m.images.hidden && m.modal == noModal, original)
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

func (m *AppModel) layoutThreadWithImages(comment review.Comment, editingID string, width int, showImages bool, original []string, suggestion ...chroma.Lexer) threadLayout {
	var layout threadLayout
	bodyWidth := threadBodyWidth(width)
	bodyGutter := strings.Repeat(" ", max(0, width-bodyWidth))
	appendComment := func(author, header, body string, original []string) {
		if len(layout.lines) > 0 {
			layout.lines = append(layout.lines, "")
		}
		layout.starts = append(layout.starts, len(layout.lines))
		style := m.commentAuthorStyle(author)
		header = lipgloss.Wrap(style.Bold(true).Render(header), max(1, width), "")
		for row := range strings.SplitSeq(header, "\n") {
			padding := strings.Repeat(" ", max(0, width-ansi.StringWidth(row)))
			layout.lines = append(layout.lines, inlineColorsWithOverride(threadHeaderStyle, row+padding, false, false, true))
		}
		if len(original) > 0 {
			layout.lines = append(layout.lines, original...)
			layout.lines = append(layout.lines, "")
		}
		content := m.renderMarkdownWithReferences(author, body, "", bodyWidth, showImages, suggestion...)
		for row := range strings.SplitSeq(content, "\n") {
			if row != "" {
				row = bodyGutter + row
			}
			layout.lines = append(layout.lines, row)
		}
	}
	header := m.icons.Join(m.icons.Glyph(icons.Comment, "Comment"), commentHeading(comment.Author, comment.CreatedAt, comment.ReviewRound))
	appendComment(comment.Author, header, comment.Body, original)
	for _, reply := range comment.Replies {
		if editingID != "" && reply.ID == editingID {
			continue
		}
		header := m.icons.Join(m.icons.Glyph(icons.Reply, "↳"), commentHeading(reply.Author, reply.CreatedAt, reply.ReviewRound))
		appendComment(reply.Author, header, reply.Body, nil)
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

func (m *AppModel) renderThread(key threadViewKey, author, body string, replies []review.Reply, width int, focused bool) string {
	key.path = m.tab().path
	c, drifted := m.driftedComment(key.id)
	original := m.originalSourceQuote(c, width)
	if drifted {
		if len(original) > 0 {
			c.Anchor, c.Quote = "", ""
		}
		body = driftedContext(c) + "\n\n" + body
	} else if c.CommitSHA != "" && !m.tab().matchesCommit(c) {
		body = "Comment on commit " + headerLabel(c.CommitRef()) + ".\n\n" + body
	}
	c.Author, c.Body, c.Replies = author, body, replies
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
	if !focused && len(original) == 0 && (key.sidebar || len(replies) > 0 || height < 2) {
		return m.renderLatestComment(c, width, height)
	}
	rows := append([]string(nil), layout.lines[scroll.offset:min(len(layout.lines), scroll.offset+height)]...)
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
	return strings.Join(rows, "\n")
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
