package syntax

import (
	"bytes"
	"iter"
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters"
	"github.com/alecthomas/chroma/v3/lexers"
)

// Tokenise preserves source line endings and shares YAML timestamp styling
// between source files, fenced code, frontmatter and commit metadata.
func Tokenise(lexer chroma.Lexer, source string) (iter.Seq[chroma.Token], error) {
	yaml := lexer.Config().Name == "YAML"
	if yaml {
		lexer = chroma.RemappingLexer(lexer, yamlDateTokens)
	}
	tokens, err := lexer.Tokenise(source, chroma.WithEnsureLF(false))
	if yaml && err == nil {
		tokens = highlightYAMLFlow(source, tokens)
	}
	return tokens, err
}

func yamlDateTokens(t chroma.Token) []chroma.Token {
	if t.Type != chroma.LiteralDate {
		return []chroma.Token{t}
	}
	date, clock, ok := strings.Cut(t.Value, "T")
	if !ok {
		return []chroma.Token{t}
	}
	// Numeric offsets usually arrive as separate Literal tokens. The YAML
	// lexer keeps Z (and some offset forms) in the LiteralDate token.
	zone := ""
	if i := strings.IndexAny(clock, "Z+-"); i >= 0 {
		clock, zone = clock[:i], clock[i:]
	}
	parts := []chroma.Token{
		{Type: chroma.LiteralDate, Value: date},
		{Type: chroma.Literal, Value: "T"},
		{Type: chroma.LiteralDate, Value: clock},
	}
	if zone != "" {
		parts = append(parts, chroma.Token{Type: chroma.Literal, Value: zone})
	}
	return parts
}

// NewHighlighter reuses the selected lexer.  Each call independently
// tokenises content and returns lines with ANSI styling.  Observers receive
// every token of the pass, including errors before restyling.
// The caller must supply a non-nil style.
//
// On tokenisation/formatting failure or a line-count mismatch, the result is
// unstyled strings.Split(content, "\n"), including any trailing empty element.
// Observers may already have received some or all tokens when this happens.
// Successful output omits the trailing empty element.
func NewHighlighter(lexer chroma.Lexer, style *chroma.Style, observers ...func(chroma.Token)) func(string) []string {
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)

	// Tokens marked None use the terminal foreground. Chroma otherwise falls
	// back to the syntax theme's Text entry for these tokens.
	if plain, err := style.Builder().Add(chroma.None, "noinherit").Build(); err == nil {
		style = plain
	}
	formatter := formatters.Get("terminal256")

	return func(content string) []string {
		raw := strings.Split(content, "\n")
		iterator, err := Tokenise(lexer, content)
		if err != nil {
			return raw
		}

		// Lexer failures can flag valid constructs, such as TOML multiline
		// strings.  Render them as text rather than syntax diagnostics.
		readable := func(yield func(chroma.Token) bool) {
			for token := range iterator {
				for _, observe := range observers {
					observe(token)
				}
				if token.Type == chroma.Error {
					token.Type = chroma.Text
				}
				if !yield(token) {
					return
				}
			}
		}
		var buf bytes.Buffer
		if err := formatter.Format(&buf, style, readable); err != nil {
			return raw
		}

		// Split the ANSI output by newlines
		lines := strings.Split(buf.String(), "\n")

		// Chroma sometimes adds a trailing empty line from the final newline
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}

		// A lexer that merges or splits lines would misplace the rest of the
		// file, so prefer unstyled lines that stay aligned.
		if len(lines) != len(trimTrailingEmpty(raw)) {
			return raw
		}

		return lines
	}
}

func trimTrailingEmpty(lines []string) []string {
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		return lines[:len(lines)-1]
	}
	return lines
}
