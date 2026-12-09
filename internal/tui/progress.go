package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v2/internal/form"
	"github.com/crittylabs/critty/v2/internal/icons"
	"github.com/crittylabs/critty/v2/internal/review"
)

type progressKind int

const (
	progressThreads progressKind = iota
	progressAskAI
	progressRequiredChecks
	progressRequiredChoices
	progressOptionalChecks
	progressOptionalChoices
)

type progressCount struct {
	kind            progressKind
	complete, total int
}

type progressRegion struct {
	rect mouseRect
	kind progressKind
}

func (p *progressCount) add(complete bool) {
	p.total++
	if complete {
		p.complete++
	}
}

func formProgressKind(item form.Item) progressKind {
	kind := progressOptionalChecks
	if item.Required {
		kind = progressRequiredChecks
	}
	if item.Choice {
		kind++
	}
	return kind
}

// The caller has already identified a local discussion in a PR review.
func (m *AppModel) isAskAIThread(path string, c review.Comment) bool {
	_, source := m.session.CJ.GitHub.Viewed[path]
	return c.AskAI || c.AIOnly && (source || path == overallCommentsPath) || slices.ContainsFunc(c.Replies, func(r review.Reply) bool { return r.AskAI })
}

// GitHub and Ask AI can share a displayed thread while tracking independent work.
func (m *AppModel) threadProgress(path string, c review.Comment) (progressKind, bool, bool) {
	if !m.isPRReview() {
		return progressThreads, c.Resolved, true
	}
	if m.session.CJ.LocalPRThread(path, c) {
		answered := c.Resolved || len(c.Replies) > 0 && !c.Replies[len(c.Replies)-1].AskAI
		return progressAskAI, answered, m.isAskAIThread(path, c)
	}
	return progressThreads, c.Resolved, c.GitHubID != 0
}

func (m *AppModel) progressCounts() []progressCount {
	var counts [progressOptionalChoices + 1]progressCount
	for i := range counts {
		counts[i].kind = progressKind(i)
	}
	addThread := func(path string, c review.Comment) {
		if kind, complete, ok := m.threadProgress(path, c); ok {
			counts[kind].add(complete)
		}
	}
	for _, tab := range m.tabs {
		if tab.path == overallCommentsPath || tab.state == nil {
			continue
		}
		for _, comment := range tab.state.Comments {
			addThread(tab.path, comment)
		}
	}
	if m.session != nil {
		for _, comment := range m.session.CJ.ReviewComments {
			addThread(overallCommentsPath, comment)
		}
	}
	for _, field := range m.formReviewItems() {
		counts[formProgressKind(field.item)].add(field.answered)
	}
	var result []progressCount
	for _, count := range counts {
		if count.kind == progressThreads || count.total > 0 || count.kind == progressAskAI && m.isPRReview() {
			result = append(result, count)
		}
	}
	return result
}

// Each entry is one status mark, including any check or reserved font cell.
type fileIndicators struct {
	pending, complete []string
}

// Keep outstanding work first.  Omit completed marks silently when they no
// longer fit.  A spare cell can flag hidden pending work with an ellipsis.
func (marks fileIndicators) fit(width int) string {
	var b strings.Builder
	bounded := width >= 0
	for i, group := range [][]string{marks.pending, marks.complete} {
		for _, mark := range group {
			if bounded {
				cells := lipgloss.Width(mark)
				if cells > width {
					if i == 0 && width > 0 {
						b.WriteString("…")
					}
					return b.String()
				}
				width -= cells
			}
			b.WriteString(mark)
		}
	}
	return b.String()
}

func (m *AppModel) tabIndicators() []fileIndicators {
	indicators := m.tabFormIndicators()
	for i := range m.tabs {
		tab, marks := &m.tabs[i], &indicators[i]
		viewed := m.isViewed(tab.path)
		plain := lipgloss.NewStyle()
		resolved := plain.Foreground(progressColors.complete)
		if viewed {
			plain = plain.Foreground(viewedForeground())
			resolved = plain
			for _, group := range [][]string{marks.pending, marks.complete} {
				for j, mark := range group {
					group[j] = plain.Render(ansi.Strip(mark))
				}
			}
		}
		if tab.state == nil || len(tab.state.Comments) == 0 {
			continue
		}
		var ordinary, bubbles progressCount
		var privateResolved bool
		for _, c := range m.visibleThreads(tab) {
			switch {
			case !m.isPRReview():
				ordinary.add(c.Resolved)
			case !m.session.CJ.LocalPRThread(tab.path, c):
				// Linked PR drafts and imported comments are the visible roots.
				bubbles.add(c.Resolved)
			case m.isAskAIThread(tab.path, c):
				if c.Resolved {
					privateResolved = true
				} else {
					bubbles.add(false)
				}
			default:
				ordinary.add(c.Resolved)
			}
		}
		var pending []string
		if ordinary.total > ordinary.complete {
			pending = append(pending, plain.Render(progressThreads.symbol(false, m.icons)))
		}
		purple := lipgloss.NewStyle().Foreground(aiThreadStyle().GetForeground())
		bubble := purple.Render(m.icons.Glyph(icons.LocalDiscussion, "🗨︎"))
		if bubbles.total > bubbles.complete {
			pending = append(pending, bubble)
		} else if bubbles.complete > 0 {
			marks.complete = append(marks.complete, bubble)
		}
		marks.pending = append(pending, marks.pending...)
		if ordinary.complete > 0 {
			marks.complete = append(marks.complete, resolved.Render(m.icons.Glyph(icons.CommentResolved, "💬✓")))
		}
		if privateResolved {
			marks.complete = append(marks.complete, purple.Render(m.icons.Glyph(icons.Check, "✓")))
		}
	}
	return indicators
}

func (m *AppModel) tabFormIndicators() []fileIndicators {
	indicators := make([]fileIndicators, len(m.tabs))
	type tabForms struct {
		pending [progressOptionalChoices + 1]bool
		checked bool
		chosen  bool
	}
	forms := make([]tabForms, len(m.tabs))
	for _, field := range m.formReviewItems() {
		tab := &forms[field.tab]
		switch {
		case !field.answered:
			tab.pending[formProgressKind(field.item)] = true
		case field.item.Choice:
			tab.chosen = true
		default:
			tab.checked = true
		}
	}
	for tab, fields := range forms {
		for kind := progressRequiredChecks; kind <= progressOptionalChoices; kind++ {
			if !fields.pending[kind] {
				continue
			}
			symbol := kind.symbol(false, m.icons)
			foreground := progressColors.pending
			if kind <= progressRequiredChoices {
				foreground = progressColors.required
			}
			indicators[tab].pending = append(indicators[tab].pending, lipgloss.NewStyle().Foreground(foreground).Render(symbol))
		}
		if len(indicators[tab].pending) == 0 {
			done := lipgloss.NewStyle().Foreground(progressColors.complete)
			if fields.checked {
				indicators[tab].complete = append(indicators[tab].complete, done.Render(progressOptionalChecks.symbol(true, m.icons)))
			}
			if fields.chosen {
				indicators[tab].complete = append(indicators[tab].complete, done.Render(progressOptionalChoices.symbol(true, m.icons)))
			}
		}
	}
	return indicators
}

func (k progressKind) symbol(complete bool, symbols icons.Set) string {
	switch k {
	case progressAskAI:
		return symbols.Glyph(icons.LocalDiscussion, "💭")
	case progressThreads:
		return symbols.Glyph(icons.Comment, "💬")
	case progressRequiredChoices, progressOptionalChoices:
		if complete {
			return symbols.Glyph(icons.RadioChecked, "●")
		}
		return symbols.Glyph(icons.RadioUnchecked, "○")
	default:
		if complete {
			return symbols.Glyph(icons.Checked, "☑")
		}
		return symbols.Glyph(icons.Unchecked, "☐")
	}
}

func (m AppModel) renderProgressCount(p progressCount, focused bool) string {
	fill := progressColors.pending
	switch {
	case p.kind == progressAskAI:
		fill = lipgloss.Color("#DF87D7")
	case p.total == 0:
		fill = lipgloss.Color("#B8B8B8")
	case p.kind <= progressRequiredChoices && p.complete == p.total:
		fill = progressColors.complete
	case p.kind <= progressRequiredChoices:
		fill = progressColors.required
	}
	symbol := p.kind.symbol(p.total > 0 && p.complete == p.total, m.icons)
	label := fmt.Sprintf("%d/%d %s", p.complete, p.total, strings.TrimRight(symbol, " "))
	style := lipgloss.NewStyle().Foreground(fill).Bold(true).Underline(focused)
	return m.renderTag(label, style, lipgloss.Color("#101010"))
}

func (m *AppModel) layoutProgressCounts(width, top int, focused progressKind) (string, []progressRegion) {
	var specs []modalButtonSpec
	counts := m.progressCounts()
	gap := 0
	if m.icons {
		gap = 1
	}
	unwrappedWidth := 0
	for _, count := range counts {
		rendered := m.renderProgressCount(count, count.kind == focused)
		unwrappedWidth += lipgloss.Width(rendered)
		specs = append(specs, modalButtonSpec{rendered: rendered, action: modalMouseAction{focus: int(count.kind)}})
	}
	if width <= 0 {
		width = unwrappedWidth + gap*(len(counts)-1)
	}
	text, buttons := layoutButtonRow(specs, width, top, gap)
	var regions []progressRegion
	for _, button := range buttons {
		for _, count := range counts {
			if int(count.kind) == button.action.focus && count.total > 0 {
				regions = append(regions, progressRegion{rect: button.rect, kind: count.kind})
				break
			}
		}
	}
	return text, regions
}

func (m *AppModel) jumpToProgress(kind progressKind) bool {
	hasTarget := false
	for _, count := range m.progressCounts() {
		if count.kind == kind && count.total > 0 {
			hasTarget = true
			break
		}
	}
	if !hasTarget {
		return false
	}
	if m.modal == finishModal || m.modal == finishFormsModal || m.modal == finishResolveModal {
		m.closeFinishModal()
		if m.modal != noModal {
			return false
		}
	}
	if kind == progressThreads || kind == progressAskAI {
		m.ensureOverallCommentsTab()
	}
	tab, target, ok := m.firstProgressTarget(kind)
	if !ok {
		return false
	}
	if target.messageID != "" {
		if m.threadScrolls == nil {
			m.threadScrolls = make(map[threadViewKey]threadScroll)
		}
		m.threadScrolls[threadViewKey{path: m.tabs[tab].path, id: target.id}] = threadScroll{revealReply: target.messageID}
	}
	m.tabs[tab].selecting = false
	m.selectComment(tab, target)
	return true
}

// firstProgressTarget prefers unfinished items, falling back to the first
// completed item when a count is complete.
func (m *AppModel) firstProgressTarget(kind progressKind) (int, commentTarget, bool) {
	firstTab := -1
	var first commentTarget
	if kind == progressThreads || kind == progressAskAI {
		for tab := range m.tabs {
			t := &m.tabs[tab]
			if t.state == nil {
				continue
			}
			groups := m.discussions(t)
			type member struct {
				id       string
				complete bool
			}
			members := map[string]member{}
			for _, c := range t.state.Comments {
				if category, done, include := m.threadProgress(t.path, c); include && category == kind {
					id := groups.visibleID(c.ID)
					if previous, exists := members[id]; !exists || previous.complete && !done {
						messageID := c.ID
						if kind == progressAskAI && len(c.Replies) > 0 {
							messageID = c.Replies[len(c.Replies)-1].ID
						}
						members[id] = member{messageID, done}
					}
				}
			}
			for _, target := range m.commentTargets(tab) {
				msg, matches := members[target.id]
				if !matches {
					continue
				}
				if kind == progressAskAI {
					target.messageID = msg.id
				}
				if !msg.complete {
					return tab, target, true
				}
				if firstTab < 0 {
					firstTab, first = tab, target
				}
			}
		}
	} else {
		for _, field := range m.formReviewItems() {
			if formProgressKind(field.item) != kind {
				continue
			}
			target := commentTarget{formID: field.item.ID, line: field.item.Line}
			if !field.answered {
				return field.tab, target, true
			}
			if firstTab < 0 {
				firstTab, first = field.tab, target
			}
		}
	}
	return firstTab, first, firstTab >= 0
}
