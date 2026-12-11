package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownEmojiShortcodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, source string
		emoji        []string
	}{
		{"standalone and aliases", ":smile: OK :+1: and :heart:", []string{"😄", "👍", "❤️"}},
		{"Unicode whitespace", "one\t:smile:\u3000two", []string{"😄"}},
		{"heading", "## Heading :smile:", []string{"😄"}},
		{"quote and soft break", "> Start\n> :smile:", []string{"😄"}},
		{"table cell", "| A |\n| --- |\n| :smile: |", []string{"😄"}},
		{"punctuation and adjacent text", "OK :smile:. (:smile:) 前:smile:後 :smile:word **:smile:**", nil},
		{"adjacent shortcodes", ":smile::heart: ::smile::", nil},
		{"unknown, custom and escaped", ":unknown_shortcode: :shipit: :SMILE: \\:smile:", nil},
		{"links and image labels", "https://example.org/:smile: [a :smile: b](https://example.org/:smile:) ![a :smile: b](test.png)", nil},
		{"inline code and code-like HTML", "` :smile: ` <code> :smile: </code> <kbd> :smile: </kbd> :heart:", []string{"❤️"}},
		{"fenced and indented code", "```text\n:smile:\n```\n\n    :smile:", nil},
		{"frontmatter and comments", "---\ntitle: :smile:\n---\n\n%% :smile: %% <!-- :smile: -->", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.Split(tc.source, "\n")
			source := parseMarkdownSource(input, nil)
			var got []string
			for i := range source.lines {
				line := &source.lines[i]
				for _, token := range line.tokens {
					if token.style&markdownAtomic != 0 && token.end > token.start+2 &&
						line.source[token.start] == ':' && line.source[token.end-1] == ':' {
						got = append(got, token.text)
					}
				}
				raw := line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)
				if want := displaySourceText(input[i]); ansi.Strip(raw) != want {
					t.Fatalf("line %d raw text = %q, want %q", i+1, ansi.Strip(raw), want)
				}
			}
			if !slices.Equal(got, tc.emoji) {
				t.Fatalf("rendered emoji = %q, want %q", got, tc.emoji)
			}
		})
	}
}

func TestMarkdownEmojiSourceRange(t *testing.T) {
	line := parseMarkdownSource([]string{"A :smile: B"}, nil).lines[0]
	rendered := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
	if got := ansi.Strip(rendered); got != "A 😄 B" {
		t.Fatalf("rendered line = %q", got)
	}
	start := line.sourceOffset(len("A "), false)
	end := line.sourceOffset(len("A 😄"), true)
	if got := line.source[start:end]; got != ":smile:" {
		t.Fatalf("emoji source range = %q", got)
	}
}
