package tui

import (
	"regexp"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"go.yaml.in/yaml/v3"

	"github.com/crittylabs/critty/v2/internal/icons"
)

var frontmatterURL = regexp.MustCompile(`https?://(?:\[[0-9A-Fa-f:.]+\])?[^\s<>"'{}\[\],]*`)
var githubYAMLMention = regexp.MustCompile(`@[A-Za-z0-9][A-Za-z0-9-]*(?:/[A-Za-z0-9][A-Za-z0-9_-]*|\[bot\])?`)

const yamlGitHubMention = "\x00github-mention"

func (m *markdownSource) decorateFrontmatterLinks(root *yaml.Node, end int, github bool) {
	quoted := make(map[[2]int]int)
	if github {
		m.quotedYAMLMentions(root, end, quoted)
	}
	for i := 1; i < end-1; i++ {
		line := &m.lines[i]
		line.frontmatterLinks = yamlWebLinks(line.source, github)
		line.tokens = linkedMarkdownTokens(line.tokens, line.frontmatterLinks)
		for _, link := range line.frontmatterLinks {
			if line.source[link.start] == '@' {
				if quoted[[2]int{i, link.start}] == link.end {
					line.editYAMLTokens(link.start-1, link.start, hideYAMLQuote)
					line.editYAMLTokens(link.end, link.end+1, hideYAMLQuote)
				}
				line.markYAMLBadge(link.start, link.end, yamlGitHubMention, m.symbols)
				if m.symbols == icons.Nerd {
					line.replaceMentionPrefix(link.start)
				}
			}
		}
	}
}

func (line *markdownLine) replaceMentionPrefix(start int) {
	for i, token := range line.tokens {
		if token.start != start || token.end <= start {
			continue
		}
		icon := token
		icon.end, icon.text = start+1, icons.Nerd.Glyph(icons.GitHub, "@")
		icon.style |= markdownAtomic
		if icon.end == token.end {
			line.tokens[i] = icon
		} else {
			token.start, token.text = icon.end, token.text[1:]
			line.tokens = slices.Replace(line.tokens, i, i+1, icon, token)
		}
		return
	}
}

func yamlMentionStyle() lipgloss.Style {
	foreground, background := lipgloss.Color("#FFFFFF"), lipgloss.Color("#1F2328")
	if terminalIsDark {
		foreground, background = lipgloss.Color("#16181D"), lipgloss.Color("#C8C8C1")
	}
	return lipgloss.NewStyle().Foreground(foreground).Background(background)
}

func (m *markdownSource) quotedYAMLMentions(node *yaml.Node, end int, mentions map[[2]int]int) {
	if node.Kind == yaml.ScalarNode && node.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 &&
		node.Line >= 2 && node.Line < end && strings.HasPrefix(node.Value, "@") {
		line := &m.lines[node.Line-1]
		start := line.yamlColumnOffset(node.Column)
		if start >= 0 {
			stop := start + 1 + len(node.Value)
			if stop < len(line.source) && line.source[stop] == line.source[start] && line.source[start+1:stop] == node.Value {
				mentions[[2]int{node.Line - 1, start + 1}] = stop
			}
		}
	}
	for _, child := range node.Content {
		m.quotedYAMLMentions(child, end, mentions)
	}
}

func yamlWebLinks(source string, linkGitHubMentions bool) []linkSpan {
	var links []linkSpan
	for _, match := range frontmatterURL.FindAllStringIndex(source, -1) {
		start, end := match[0], match[1]
		text := strings.TrimRight(source[start:end], ".,;")
		for strings.HasSuffix(text, ")") && strings.Count(text, ")") > strings.Count(text, "(") {
			text = strings.TrimSuffix(text, ")")
		}
		if uri, ok := webImageURL(text); ok {
			links = append(links, linkSpan{start: start, end: start + len(text), uri: uri})
		}
	}
	if linkGitHubMentions {
		for _, match := range githubYAMLMention.FindAllStringIndex(source, -1) {
			start, end := match[0], match[1]
			if start > 0 && githubMentionNeighbor(source[start-1]) ||
				end < len(source) && (githubMentionNeighbor(source[end]) || source[end] == '#') ||
				slices.ContainsFunc(links, func(link linkSpan) bool { return start < link.end && end > link.start }) {
				continue
			}
			mention := source[start+1 : end]
			destination := "https://github.com/" + mention
			if org, team, ok := strings.Cut(mention, "/"); ok {
				destination = "https://github.com/orgs/" + org + "/teams/" + team
			} else if app, ok := strings.CutSuffix(mention, "[bot]"); ok {
				destination = "https://github.com/apps/" + app
			}
			links = append(links, linkSpan{start: start, end: end, uri: destination})
		}
	}
	slices.SortFunc(links, func(a, b linkSpan) int { return a.start - b.start })
	return links
}

func githubMentionNeighbor(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		strings.ContainsRune("@./_+-", rune(c))
}
