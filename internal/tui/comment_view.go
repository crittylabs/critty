package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/document"
	gitpkg "github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/review"
)

func (m *AppModel) threadCollapsed(id string, resolved, drifted, focused bool) bool {
	if m.viewMode {
		return true
	}
	if folded, ok := m.tab().foldedComments[id]; ok {
		return folded
	}
	if drifted {
		return !m.driftedExpanded(id, resolved) && (!focused || !resolved)
	}
	return m.commentCollapsed(resolved, focused)
}

func (m *AppModel) setCommentFolded(id string, folded bool) {
	if !folded && m.viewMode {
		m.viewMode = false
		m.recalculateLayout()
	}
	t := m.tab()
	if t.foldedComments == nil {
		t.foldedComments = make(map[string]bool)
	}
	t.foldedComments[id] = folded
	m.rebuildContent()
	m.updateCommentSidebar()
	m.scrollToCursor()
}

func (m *AppModel) handleCommentKey(msg tea.KeyPressMsg) bool {
	id := m.selectedCommentID()
	if id == "" || m.tab().selecting {
		return false
	}
	c, drifted := m.driftedComment(id)
	folded := m.threadCollapsed(id, c.Resolved, drifted, true)
	switch msg.String() {
	case "enter":
		if folded {
			m.setCommentFolded(id, false)
		} else {
			m.openCommentThread(id)
		}
	case "right", "l":
		if !folded {
			return false
		}
		m.setCommentFolded(id, false)
	case "left", "h":
		if folded {
			return false
		}
		m.setCommentFolded(id, true)
	case "e":
		if !drifted {
			return false
		}
		m.openCommentThread(id)
	default:
		return false
	}
	return true
}

type originalSourceKey struct {
	doc          *document.Document
	diff         *gitpkg.DiffInfo
	start        int
	anchor, side string
	dark         bool
}

func (m *AppModel) originalSourceQuote(comment review.Comment, width int) []string {
	t := m.tab()
	if comment.Anchor == "" || comment.StartLine <= 0 || comment.ReviewRound <= 0 || comment.ReviewRound >= m.reviewRound() ||
		!t.matchesCommit(comment) || anchorText(t, comment.Side, comment.StartLine, comment.EndAt()) == comment.Anchor {
		return nil
	}
	key := originalSourceKey{t.doc, t.displayDiff(), comment.StartLine, comment.Anchor, comment.Side, terminalIsDark}
	lines := t.originalSources[key]
	if lines == nil {
		lines = t.originalSourceLines(comment)
		if t.originalSources == nil || len(t.originalSources) >= 64 {
			t.originalSources = make(map[originalSourceKey][]string)
		}
		t.originalSources[key] = lines
	}
	start := comment.AnchorStartLine
	if start <= 0 {
		start = comment.StartLine
	}
	bar := strings.Repeat(" ", threadQuoteInset) + mdBlockquoteBar.Render("▎") + " "
	numberWidth := min(max(4, len(strconv.Itoa(start+len(lines)-1))), max(0, width-ansi.StringWidth(bar)-2))
	var rows []string
	for i, line := range lines {
		prefix, continuation := bar, bar
		if numberWidth > 0 {
			prefix += commentLineStyle.Render(ansi.Truncate(fmt.Sprintf("%*d", numberWidth, start+i), numberWidth, "")) + " "
			continuation += strings.Repeat(" ", numberWidth+1)
		}
		for j, row := range hardwrapStyledRows(line, max(1, width-lipgloss.Width(prefix))) {
			if j == 0 {
				rows = append(rows, prefix+row)
			} else {
				rows = append(rows, continuation+row)
			}
		}
	}
	return rows
}

func (t *FileTab) originalSourceLines(comment review.Comment) []string {
	var prefix []string
	if t.doc != nil {
		if comment.Side == "old" {
			before := t.beforeSourceLines()
			for n := comment.StartLine - 1; n > 0; n-- {
				line, known := before[n]
				if !known {
					break
				}
				prefix = append(prefix, line)
			}
		} else {
			for n := comment.StartLine - 1; t.doc.HasLine(n); n-- {
				prefix = append(prefix, t.doc.LineAt(n))
			}
		}
		slices.Reverse(prefix)
	}
	lines := append(prefix, strings.Split(comment.Anchor, "\n")...)
	for i, line := range lines {
		lines[i] = strings.ReplaceAll(line, "\x1b", "^[")
	}
	source := strings.Join(lines, "\n") + "\n"
	lexer, markdown := t.codeLexer(source), t.markdownFile()
	if comment.Side == "old" && t.oldPath != "" {
		lexer = codeLexer(t.oldPath, source, t.syntax)
		markdown = lexer != nil && lexer.Config().Name == "markdown"
	}
	var highlighted []string
	if markdown {
		highlighted = t.highlightMarkdownSource(lines)
	} else if isCodeLexer(lexer) {
		highlighted = newCodeHighlighter(lexer)(source)
	}
	// A lexer may normalize input. Keep the saved text and its line breaks.
	result := lines[len(prefix):]
	for i, line := range result {
		line = displaySourceText(line)
		if len(highlighted) == len(lines) {
			if styled := displaySourceText(highlighted[len(prefix)+i]); ansi.Strip(styled) == line {
				line = styled
			}
		}
		result[i] = line
	}
	return slices.Clone(result)
}

// View temporarily overrides expansion without changing the saved preference.
func (m AppModel) commentCollapsed(resolved, focused bool) bool {
	return m.viewMode || resolved && !m.openAll && !focused
}

func (m *AppModel) toggleOpenAll() {
	m.locationError = ""
	for i := range m.tabs {
		clear(m.tabs[i].foldedComments)
	}
	if m.viewMode {
		m.viewMode = false
		m.openAll = true
		m.recalculateLayout()
	} else {
		m.openAll = !m.openAll
	}
	m.updateCommentSidebar()
	m.rebuildContent()
	m.scrollToCursor()
}

func (m *AppModel) toggleCommentView() {
	m.locationError = ""
	m.viewMode = !m.viewMode
	if m.viewMode {
		m.focused = contentPane
		m.tab().cursorOnAnnotation = false
		if m.tab().cursorLine == 0 {
			m.moveCursorBy(m.tab(), 1, 1)
		}
	}
	m.recalculateLayout()
	m.updateCommentSidebar()
	m.rebuildContent()
	m.scrollToCursor()
}
