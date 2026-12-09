package tui

import "github.com/crittylabs/critty/v2/internal/review"

// Link records by identity so two unrelated reviews on the same line remain separate.
type prDiscussions struct {
	root    map[string]string
	members map[string][]review.Comment
}

func (m *AppModel) discussions(t *FileTab) prDiscussions {
	var groups prDiscussions
	if !m.isPRReview() || t.state == nil || t.attachment != nil {
		return groups
	}
	linked := false
	for _, c := range t.state.Comments {
		if c.ContextID != "" {
			linked = true
			break
		}
	}
	if !linked {
		return groups
	}
	parents := make(map[string]string)
	for _, c := range t.state.Comments {
		parents[c.ID] = c.ID
	}
	root := func(id string) string {
		for id != parents[id] {
			id = parents[id]
		}
		return id
	}
	for _, c := range t.state.Comments {
		if _, ok := parents[c.ContextID]; c.ContextID != "" && ok {
			parents[root(c.ID)] = root(c.ContextID)
		}
	}
	// Prefer a public comment as the navigation and GitHub resolution target.
	representatives := make(map[string]review.Comment)
	for _, c := range t.state.Comments {
		key := root(c.ID)
		rep := representatives[key]
		if rep.ID == "" || rep.AIOnly && !c.AIOnly || rep.GitHubID == 0 && c.GitHubID != 0 {
			representatives[key] = c
		}
	}
	groups.root = make(map[string]string, len(parents))
	groups.members = make(map[string][]review.Comment)
	for _, c := range t.state.Comments {
		key := representatives[root(c.ID)].ID
		groups.root[c.ID] = key
		groups.members[key] = append(groups.members[key], c)
	}
	return groups
}

func (g prDiscussions) visibleID(id string) string {
	if root := g.root[id]; root != "" {
		return root
	}
	return id
}

func (m *AppModel) visibleThreads(t *FileTab) []review.Comment {
	g := m.discussions(t)
	if len(g.members) == 0 || len(g.members) == len(t.state.Comments) {
		return t.state.Comments
	}
	threads := make([]review.Comment, 0, len(g.members))
	for _, c := range t.state.Comments {
		if g.visibleID(c.ID) == c.ID {
			threads = append(threads, c)
		}
	}
	return threads
}
