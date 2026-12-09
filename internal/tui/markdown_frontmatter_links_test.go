package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestMarkdownFrontmatterLinksAndMentionBadges(t *testing.T) {
	const source = "---\nurl: https://github.com/example/pull/1\nstate: 'open'\nchecks: {state: \"pending\"}\n" +
		"reviewers: ['@someone', '@example/core-team', '@checks[bot]', 'staff@example.org']\n" +
		"mirror: [https://example.org, 'https://[::1]:443/path']\n" +
		"note: \"Ask '@someone' for help\"\n---\n# Body\n"

	app := setupPrivateAppWithDoc(t, source)
	tab := app.tab()
	tab.symbols = icons.Nerd
	tab.markdown = nil
	destinations := func(line int) []string {
		var urls []string
		for _, choice := range app.markdownDestinations(line, false) {
			urls = append(urls, choice.uri)
		}
		return urls
	}
	if got := destinations(2); !slices.Equal(got, []string{"https://github.com/example/pull/1"}) {
		t.Fatalf("frontmatter URL destinations = %v", got)
	}
	if got := destinations(5); !slices.Equal(got, []string{
		"https://github.com/someone", "https://github.com/orgs/example/teams/core-team", "https://github.com/apps/checks",
	}) {
		t.Fatalf("GitHub frontmatter mentions = %v", got)
	}
	if got := destinations(6); !slices.Equal(got, []string{"https://example.org", "https://[::1]:443/path"}) {
		t.Fatalf("frontmatter URL list = %v", got)
	}

	previous := terminalIsDark
	t.Cleanup(func() { terminalIsDark = previous })
	for _, dark := range []bool{false, true} {
		terminalIsDark = dark
		parsed := tab.markdown.after.lines
		line := &parsed[4]
		reviewers := line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
		want := "reviewers: [󰊤 someone, 󰊤 example/core-team, 󰊤 checks[bot], 'staff@example.org']"
		badge := yamlStateStyle(yamlGitHubMention)
		if ansi.Strip(reviewers) != want || !strings.Contains(reviewers, ansi.SetHyperlink("https://github.com/someone")) ||
			!strings.Contains(reviewers, badge.Render("someone")) {
			t.Errorf("dark=%t: reviewer badges = %q", dark, reviewers)
		}
		if got := badge.GetBackground(); badge.GetBold() || dark && got != lipgloss.Color("#C8C8C1") || !dark && got != lipgloss.Color("#1F2328") {
			t.Errorf("dark=%t: reviewer badge background = %v, bold = %v", dark, got, badge.GetBold())
		}
		iconOffset := strings.Index(want, "󰊤")
		if got := line.sourceOffset(iconOffset, false); got != strings.Index(line.source, "@someone") {
			t.Errorf("reviewer icon source offset = %d", got)
		}
		raw := line.renderTokens(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil, true)
		if ansi.Strip(raw) != line.source {
			t.Errorf("raw review metadata = %q", raw)
		}
		prose := parsed[6].render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
		if !strings.Contains(ansi.Strip(prose), "'󰊤 someone'") {
			t.Errorf("quoted prose lost its literal quotes: %q", prose)
		}
	}

	for _, address := range []string{"https://gitlab.com/example", "https://github.com.example.org", "https://example.org/github.com"} {
		other := strings.Replace(source, "https://github.com/example/pull/1", address, 1)
		parsed := parseMarkdownSource(strings.Split(other, "\n"), nil)
		if parsed.lines[4].frontmatterLinks != nil {
			t.Errorf("unexpected GitHub mentions in %s document: %v", address, parsed.lines[4].frontmatterLinks)
		}
	}
}

func TestMarkdownFrontmatterDocumentLinkPrecedence(t *testing.T) {
	const github = "https://github.com/example/project/pull/1"
	for _, tc := range []struct {
		fields string
		linked bool
	}{
		{"link: " + github, true},
		{"permalink: " + github, true},
		{"url: /local\nlink: " + github, true},
		{"url: https://gitlab.com/example\nlink: " + github, false},
		{"link: https://gitlab.com/example\npermalink: " + github, false},
		{"metadata: {link: " + github + "}", false},
	} {
		lines := strings.Split("---\n"+tc.fields+"\nauthor: '@someone'\n---", "\n")
		parsed := parseMarkdownSource(lines, nil)
		links := parsed.lines[len(lines)-2].frontmatterLinks
		if got := len(links) == 1 && links[0].uri == "https://github.com/someone"; got != tc.linked {
			t.Errorf("%q: mention links = %v, want link = %t", tc.fields, links, tc.linked)
		}
	}
}
