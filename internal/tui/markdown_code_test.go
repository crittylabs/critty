package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/v2/text"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/syntax"
)

func TestMarkdownKeepsOriginalTokensOnLexerFailure(t *testing.T) {
	const source = "value"
	doc := parseMarkdownSource([]string{source}, nil)
	before := slices.Clone(doc.lines[0].tokens)
	projection := projectMarkdownSegments([]byte(source), []text.Segment{{Stop: len(source)}})
	doc.highlightSyntaxSegments(projection, 0, func(yield func(chroma.Token) bool) {
		if yield(chroma.Token{Type: chroma.Keyword, Value: source}) {
			panic("lexer timeout")
		}
	}, 0)
	if !slices.Equal(doc.lines[0].tokens, before) {
		t.Fatalf("failed lexer changed tokens: %+v", doc.lines[0].tokens)
	}
}

func TestMarkdownCodeBlocks(t *testing.T) {
	for _, tc := range []struct {
		name, source, highlighted string
		language                  string
		known                     bool
	}{
		{"go and longer closing fence", "```go\nvar count = 42\n````", "var", "go", true},
		{"alias and info", "~~~js title=\"Example code\"\nconst count = 42;\n~~~~", "const", "js", true},
		{"Obsidian Bases", "```base\nviews:\n  - type: table\n```", "views", "base", true},
		{"Obsidian Dataview", "```dataviewjs\nconst pages = dv.pages();\n```", "const", "dataviewjs", true},
		{"attributes", "```{#example .go .numberLines startFrom=\"10\"}\nvar count = 42\n```", "var", "go", true},
		{"quoted attributes", "```{title=\".python and spaces\" .go .numberLines}\nvar count = 42\n```", "var", "go", true},
		{"invalid attributes", "```{.go title=\"unclosed}\nvar count = 42\n```", "", "", false},
		{"quote", "> ```python\n> count = 42\n> ```", "42", "python", true},
		{"CRLF", "```go\r\nvar count = 42\r\n```\r", "var", "go", true},
		{"quote and CRLF", "> ```go\r\n> var count = 42\r\n> ````\r", "var", "go", true},
		{"list", "- Example\n\n  ```go\n  var count = 42\n  ```", "var", "go", true},
		{"Unicode and tabs", "```go\n\tvar café = \"é\"\n```", "var", "go", true},
		{"unclosed", "```go\nvar count = 42", "var", "go", true},
		{"empty", "```go\n```", "", "go", true},
		{"unknown", "```unknown-language\n**literal** &amp;\n```", "", "unknown-language", false},
		{"unknown class", "```{.unknown-language #example}\n**literal** &amp;\n```", "", "unknown-language", false},
		{"no language", "```\n**literal** &amp;\n```", "", "", false},
		{"indented", "    **literal** &amp;", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := parseMarkdownSource(strings.Split(tc.source, "\n"), nil)
			foundHighlight, foundLanguage := false, false
			for _, line := range source.lines {
				for _, token := range line.tokens {
					if token.decoration == noDecoration && token.style&markdownAtomic == 0 && line.source[token.start:token.end] != token.text {
						t.Fatalf("token lost source coordinates: %+v", token)
					}
					if token.syntax != 0 && strings.Contains(token.text, tc.highlighted) {
						foundHighlight = true
					}
					if tc.language != "" && token.text == tc.language && token.syntax == 0 {
						want := markdownDelimiter
						if tc.known {
							want = markdownFenceLanguage
						}
						if token.style != want {
							t.Fatalf("language style = %d, want %d", token.style, want)
						}
						foundLanguage = true
					}
					if (strings.HasPrefix(token.text, "```") || strings.HasPrefix(token.text, "~~~")) && token.style != markdownDelimiter {
						t.Fatalf("fence is not muted: %+v", token)
					}
					if tc.language != "" && strings.Contains(token.text, "title=") && token.style != markdownFenceAttribute {
						t.Fatalf("attribute is not muted: %+v", token)
					}
				}
				if want := displaySourceText(line.source); ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)) != want {
					t.Fatalf("source rendering changed %q", want)
				}
			}
			if foundHighlight != (tc.highlighted != "") {
				t.Fatalf("syntax highlighting = %t, want %q", foundHighlight, tc.highlighted)
			}
			if tc.language != "" && !foundLanguage {
				t.Fatal("language source span missing")
			}
		})
	}
}

func TestMarkdownCodeBlockMultiline(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { terminalIsDark = previous })
	const source = "```go\n/* comment\ncontinued */\nvar count = 42\n```\n\n```go\nvar next = 1\n```"
	parsed := parseMarkdownSource(strings.Split(source, "\n"), nil)
	for _, row := range []int{1, 2} {
		if tokens := parsed.lines[row].tokens; !tokens[1].syntax.InCategory(chroma.Comment) {
			t.Fatalf("line %d lost multiline comment state: %+v", row+1, tokens)
		}
	}
	for _, dark := range []bool{false, true} {
		terminalIsDark = dark
		line := &parsed.lines[3]
		rendered := line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
		if rendered == line.source || ansi.Strip(rendered) != line.source {
			t.Fatalf("dark=%t: highlighting missing or changed source: %q", dark, rendered)
		}
		inline := []gitpkg.InlineSegment{{Content: "var count = "}, {Content: "42", Changed: true}}
		diff := line.render(inline, diffCommonTextBg, diffAddedTextBg, nil)
		if ansi.Strip(diff) != line.source || !strings.Contains(diff, bgToAnsi(diffAddedTextBg.GetBackground())) {
			t.Fatalf("word diff lost source or changed background: %q", diff)
		}
	}
}

func TestMarkdownCodeBlockPatchGaps(t *testing.T) {
	const source = "missing\n```go\nvar count = 42\n```\nmissing\n/* unknown context\nvar next = 1\n```"
	parsed := parseMarkdownSource(strings.Split(source, "\n"), map[int]bool{2: true, 3: true, 4: true, 6: true, 7: true, 8: true})
	for _, row := range []int{2, 6} {
		for _, token := range parsed.lines[row].tokens {
			if token.syntax != 0 {
				t.Fatalf("patch boundary invented a code context: %+v", token)
			}
		}
	}
}

func TestCodeFenceLanguageResolution(t *testing.T) {
	rules, err := syntax.Compile(syntax.Config{Aliases: map[string]string{
		"go": "text", "custom": "python", "suggestion": "ruby",
	}}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                                                    string
		rules                                                   *syntax.Rules
		suggestion                                              chroma.Lexer
		wantGo, wantCustom, wantSuggestion, wantUpperSuggestion string
	}{
		{name: "built-in", wantGo: "Go"},
		{name: "inherited", suggestion: lexers.Get("python"), wantGo: "Go", wantSuggestion: "Python"},
		{name: "overrides", rules: rules, suggestion: lexers.Get("python"), wantGo: "plaintext", wantCustom: "Python", wantSuggestion: "Ruby", wantUpperSuggestion: "Ruby"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := markdownSource{syntax: tc.rules, suggestionLexer: tc.suggestion}
			for range 2 {
				for _, lookup := range []struct{ name, want string }{
					{"go", tc.wantGo}, {"GO", tc.wantGo}, {"h", "C"}, {"H", "C++"},
					{"custom", tc.wantCustom}, {"no-such-language", ""}, {"", ""},
					{"suggestion", tc.wantSuggestion}, {"SUGGESTION", tc.wantUpperSuggestion},
				} {
					got := ""
					if lexer := source.codeFenceLexer(lookup.name); lexer != nil {
						got = lexer.Config().Name
					}
					if got != lookup.want {
						t.Errorf("language %q = %q, want %q", lookup.name, got, lookup.want)
					}
				}
			}
		})
	}
}
