package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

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

// GitHub and Ask AI can share a displayed thread while tracking independent work.
func (m *AppModel) threadProgress(path string, c review.Comment) (progressKind, bool, bool) {
	if !m.isPRReview() {
		return progressThreads, c.Resolved, true
	}
	if m.session.CJ.LocalPRThread(path, c) {
		_, source := m.session.CJ.GitHub.Viewed[path]
		asked := c.AskAI || c.AIOnly && (source || path == overallCommentsPath) || slices.ContainsFunc(c.Replies, func(r review.Reply) bool { return r.AskAI })
		answered := c.Resolved || len(c.Replies) > 0 && !c.Replies[len(c.Replies)-1].AskAI
		return progressAskAI, answered, asked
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

func (m *AppModel) tabIndicators() []string {
	indicators := m.tabFormIndicators()
	for i, tab := range m.tabs {
		if tab.state == nil {
			continue
		}
		open := unresolvedCommentCount(tab.state.Comments)
		if open > 0 {
			indicators[i] = m.icons.Glyph(icons.Comment, "💬") + indicators[i]
		}
		if open < len(tab.state.Comments) {
			mark := m.icons.Glyph(icons.CommentResolved, "💬✓")
			indicators[i] += lipgloss.NewStyle().Foreground(progressColors.complete).Render(mark)
		}
	}
	return indicators
}

func (m *AppModel) tabFormIndicators() []string {
	indicators := make([]string, len(m.tabs))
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
			indicators[tab] += lipgloss.NewStyle().Foreground(foreground).Render(symbol)
		}
		if indicators[tab] == "" {
			var marks string
			if fields.checked {
				marks += progressOptionalChecks.symbol(true, m.icons)
			}
			if fields.chosen {
				marks += progressOptionalChoices.symbol(true, m.icons)
			}
			if marks != "" {
				indicators[tab] = lipgloss.NewStyle().Foreground(progressColors.complete).Render(marks)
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
