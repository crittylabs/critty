package tui

import (
	"net/url"
	"strings"

	"charm.land/lipgloss/v2"
	"go.yaml.in/yaml/v4"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/syntax"
)

// Only a complete block at the document start is frontmatter.  Patch gaps
// cannot establish its boundary, so leave those runs to the Markdown parser.
func (m *markdownSource) parseFrontmatter(known map[int]bool) int {
	if len(m.lines) == 0 || strings.TrimRight(strings.TrimPrefix(m.lines[0].source, "\ufeff"), " \t\r") != "---" {
		return 0
	}
	end := 0
	for i, line := range m.lines {
		if known != nil && !known[i+1] {
			return 0
		}
		marker := strings.TrimRight(line.source, " \t\r")
		if i > 0 && (marker == "---" || marker == "...") {
			end = i + 1
			break
		}
	}
	if end == 0 {
		return 0
	}
	m.frontmatterEnd = end
	for i := 1; i < end-1; i++ {
		if strings.TrimRight(m.lines[i].source, " \t\r") == "# ..." {
			m.frontmatterMarker = i + 1
			break
		}
	}
	m.markMarkdownRows(0, end-1, nil, true)
	for i := range end {
		m.lines[i].fenceOpening = 1
		m.lines[i].frontmatter = true
	}
	if end > 2 {
		mark := m.markMarkdownRows(1, end-2, nil, true)
		mark.body = m.source[m.offsets[1]:m.offsets[end-1]]
		m.lines[0].copyCode = mark.body
	}
	for _, i := range []int{0, end - 1} {
		line := &m.lines[i]
		line.tokens = []markdownToken{{end: len(line.source), text: line.source, style: markdownDelimiter}}
		line.fenceEdge = markdownFenceEdge{start: len(line.source) - len(strings.TrimPrefix(line.source, "\ufeff")), width: 3, opening: i == 0}
	}
	m.lines[0].fenceEdge.label = "frontmatter"
	stop := m.offsets[end-1] + len(m.lines[end-1].source)
	defer m.decorateFrontmatter(end, stop)
	iterator, err := syntax.Tokenise(lexers.Get("yaml"), m.source[:stop])
	if err != nil {
		return end
	}
	tokens := make([][]markdownToken, end)
	row, column := 0, 0
	ok := scanTokens(iterator, func(token chroma.Token) bool {
		for i, part := range strings.Split(token.Value, "\n") {
			if i > 0 {
				row++
				column = 0
			}
			if row >= end || !strings.HasPrefix(m.lines[row].source[column:], part) {
				return false
			}
			kind := token.Type
			if kind == chroma.Error {
				kind = chroma.Text
			}
			if part != "" {
				tokens[row] = append(tokens[row], markdownToken{start: column, end: column + len(part), text: part, syntax: kind})
				column += len(part)
			}
		}
		return true
	})
	if !ok || row != end-1 || column != len(m.lines[row].source) {
		return end
	}
	for i := 1; i < end-1; i++ {
		m.lines[i].tokens = tokens[i]
	}
	return end
}

func (m *markdownSource) decorateFrontmatter(end, stop int) {
	var doc yaml.Node
	var root *yaml.Node
	if err := yaml.Unmarshal([]byte(m.source[:stop]), &doc); err == nil && len(doc.Content) == 1 {
		root = doc.Content[0]
	}
	address := frontmatterDocumentURL(root)
	github := address != nil && strings.EqualFold(address.Hostname(), "github.com")
	m.decorateFrontmatterLinks(root, end, github)
	if root != nil {
		issue := false
		if github {
			parts := strings.Split(strings.Trim(address.Path, "/"), "/")
			issue = len(parts) == 4 && parts[2] == "issues"
		}
		issueReason := frontmatterScalar(root, "state_reason")
		if issueReason == "" {
			issueReason = frontmatterScalar(root, "stateReason")
		}
		m.decorateYAMLStates(root, end, issue, strings.ToLower(issueReason))
	}
}

// The document's top-level URL identifies the forge. A URL elsewhere in
// the YAML can still be opened, but does not determine where mentions point.
func frontmatterDocumentURL(root *yaml.Node) *url.URL {
	for _, key := range []string{"url", "link", "permalink"} {
		u, err := url.Parse(frontmatterScalar(root, key))
		if err == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") {
			return u
		}
	}
	return nil
}

func frontmatterScalar(root *yaml.Node, name string) string {
	if root != nil && root.Kind == yaml.MappingNode {
		for i := 0; i < len(root.Content); i += 2 {
			key, value := root.Content[i], root.Content[i+1]
			if key.Value == name && value.Kind == yaml.ScalarNode {
				return value.Value
			}
		}
	}
	return ""
}

func (m *markdownSource) decorateYAMLStates(node *yaml.Node, end int, issue bool, reason string) {
	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			isState := key.Value == "state" || issue && (key.Value == "state_reason" || key.Value == "stateReason")
			if isState && value.Kind == yaml.ScalarNode && value.Tag == "!!str" &&
				value.Value != "" && value.Line >= 2 && value.Line < end {
				state := strings.ToLower(value.Value)
				if issue {
					switch state {
					case "closed":
						state = "issue_completed"
						if reason == "not_planned" || reason == "duplicate" {
							state = reason
						}
					case "completed":
						state = "issue_completed"
					}
				}
				m.lines[value.Line-1].markYAMLState(value.Column, value.Value, state, m.symbols)
			}
			m.decorateYAMLStates(value, end, false, "")
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			m.decorateYAMLStates(child, end, false, "")
		}
	}
}

func (line *markdownLine) yamlColumnOffset(column int) int {
	for i := range line.source {
		if column == 1 {
			return i
		}
		column--
	}
	return -1
}

func hideYAMLQuote(token *markdownToken) { token.text = "" }

func (line *markdownLine) editYAMLTokens(start, end int, edit func(*markdownToken)) {
	if start >= end {
		return
	}
	var tokens []markdownToken
	for _, token := range line.tokens {
		if token.end <= start || token.start >= end {
			tokens = append(tokens, token)
			continue
		}
		for _, part := range [][2]int{{token.start, start}, {max(start, token.start), min(end, token.end)}, {end, token.end}} {
			from, to := part[0], part[1]
			if from < to {
				piece := token
				piece.start, piece.end, piece.text = from, to, line.source[from:to]
				if from >= start && to <= end {
					edit(&piece)
				}
				tokens = append(tokens, piece)
			}
		}
	}
	line.tokens = tokens
}

func (line *markdownLine) markYAMLState(column int, value, state string, symbols icons.Set) {
	start := line.yamlColumnOffset(column)
	if start < 0 {
		return
	}
	quote := line.source[start]
	quoted := quote == '"' || quote == '\''
	if quoted {
		start++
	}
	if !strings.HasPrefix(line.source[start:], value) {
		return
	}
	end := start + len(value)
	if quoted && end < len(line.source) && line.source[end] == quote {
		line.editYAMLTokens(start-1, start, hideYAMLQuote)
		line.editYAMLTokens(end, end+1, hideYAMLQuote)
	}
	line.markYAMLBadge(start, end, state, symbols)
}

func (line *markdownLine) markYAMLBadge(start, end int, state string, symbols icons.Set) {
	edge := func(offset int, glyph icons.Kind, decoration markdownDecoration, uri string) markdownToken {
		return markdownToken{start: offset, end: offset, text: symbols.Edge(glyph), uri: uri, yamlState: state, decoration: decoration}
	}
	tokens := make([]markdownToken, 0, len(line.tokens)+4)
	for _, token := range line.tokens {
		if token.end <= start || token.start >= end {
			tokens = append(tokens, token)
			continue
		}
		for _, part := range [][2]int{{token.start, start}, {max(start, token.start), min(end, token.end)}, {end, token.end}} {
			from, to := part[0], part[1]
			if from < to {
				piece := token
				piece.start, piece.end, piece.text = from, to, line.source[from:to]
				if from >= start && to <= end {
					if from == start {
						tokens = append(tokens, edge(start, icons.PillLeft, openingDecoration, piece.uri))
					}
					piece.yamlState = state
				}
				tokens = append(tokens, piece)
				if piece.yamlState != "" && to == end {
					tokens = append(tokens, edge(end, icons.PillRight, closingDecoration, piece.uri))
				}
			}
		}
	}
	line.tokens = tokens
}

// GitHub's standard light and dark themes use white on StateLabel's
// emphasis backgrounds. The same colors distinguish check results.
func yamlStateStyle(state string) lipgloss.Style {
	if state == yamlGitHubMention {
		return yamlMentionStyle()
	}
	var light, dark string
	switch state {
	case "open", "reopened", "success", "approved":
		light, dark = "#1F883D", "#238636"
	case "closed", "failure", "error", "action_required", "timed_out", "startup_failure", "changes_requested":
		light, dark = "#CF222E", "#DA3633"
	case "merged", "issue_completed":
		light, dark = "#8250DF", "#8957E5"
	case "pending", "expected", "queued", "in_progress", "waiting", "requested":
		light, dark = "#9A6700", "#9E6A03"
	// Draft, unavailable, not-planned, duplicate and inconclusive checks
	// share the neutral background with any unrecognized states.
	default:
		light, dark = "#59636E", "#656C76"
	}
	pick := lipgloss.LightDark(terminalIsDark)
	return lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).
		Background(pick(lipgloss.Color(light), lipgloss.Color(dark)))
}
