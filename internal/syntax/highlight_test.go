package syntax

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/charmbracelet/x/ansi"
)

func TestCodeHighlighterKeepsInputsIndependent(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		path   string
		inputs []string
	}{
		{"test.mm", []string{"@implementation Service\n", "- (void)run { /* https://example.test */ }\n"}},
		{"test.go", []string{"package main\n/* unfinished comment", "var name = `日本語`", "", "// comment\n"}},
		{"test.py", []string{"value = \"\"\"unfinished string", "print('日本語')\n", "\t# comment"}},
		{"Makefile", []string{"all:\n\techo hello\n", "\techo goodbye"}},
		{"test.unknown-extension", []string{"plain text\n", "\t日本語", ""}},
	} {
		t.Run(tt.path, func(t *testing.T) {
			highlight := NewHighlighter(lexers.Match(tt.path), styles.Fallback)
			for _, input := range tt.inputs {
				want := NewHighlighter(lexers.Match(tt.path), styles.Fallback)(input)
				if got := highlight(input); !reflect.DeepEqual(got, want) {
					t.Fatalf("ANSI output for %q depends on previous input:\ngot  %q\nwant %q", input, got, want)
				}
			}
		})
	}
}

func TestHighlighterObserversAndFallback(t *testing.T) {
	lexer := chroma.MustNewLexer(&chroma.Config{Name: "observer-test"}, func() chroma.Rules {
		return chroma.Rules{
			"root": {{Pattern: `[a-z]+`, Type: chroma.Name}, {Pattern: `\n`, Type: chroma.Text}},
		}
	})
	for _, tt := range []struct {
		name      string
		lexer     chroma.Lexer
		source    string
		want      []string
		wantError bool
	}{
		{"errors", lexer, "word!\n", []string{"word!"}, true},
		{"nil lexer", nil, "plain\n", []string{"plain"}, false},
		{"bare CR", lexers.Get("ini"), "[core]\nvalue = a\rb\n", []string{"[core]", "value = a\rb"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var observed strings.Builder
			sawError := false
			got := NewHighlighter(tt.lexer, styles.Fallback, func(token chroma.Token) {
				observed.WriteString(token.Value)
				sawError = sawError || token.Type == chroma.Error
			})(tt.source)
			for i := range got {
				got[i] = ansi.Strip(got[i])
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("lines = %q, want %q", got, tt.want)
			}
			if observed.String() != tt.source || sawError != tt.wantError {
				t.Fatalf("observed %q, error=%v", observed.String(), sawError)
			}
		})
	}
}

func TestYAMLTimestampStyles(t *testing.T) {
	for _, value := range []string{"2026-01-02T03:04:05.123-04:30", "2026-01-02T03:04:05Z", "2026-01-02T03:04:05+00:00"} {
		source := "at: " + value
		var plain strings.Builder
		var kinds []chroma.TokenType
		NewHighlighter(lexers.Get("yaml"), styles.Fallback, func(t chroma.Token) {
			plain.WriteString(t.Value)
			for range t.Value {
				kinds = append(kinds, t.Type)
			}
		})(source)
		offset := len("at: ")
		zone := strings.LastIndexAny(value, "Z+-")
		if plain.String() != source || kinds[offset+10] != chroma.Literal || kinds[offset+zone] != kinds[offset+10] || kinds[offset+11] != chroma.LiteralDate {
			t.Errorf("unexpected timestamp styling for %q: %v", plain.String(), kinds)
		}
	}
}

func TestYAMLFlowHighlighting(t *testing.T) {
	t.Parallel()
	source := "config: {界: 9, text: plain, sequence: [false, 1.5], nested: {name: 'it''s ok', value: 2}}\r\n" +
		"---\r\nconfig: {quoted: \"a\\\"b, c\", missing: null, last: 6}\r\n"
	want := map[string]chroma.TokenType{
		"9": chroma.LiteralNumber, "1.5": chroma.LiteralNumber, "2": chroma.LiteralNumber,
		"6": chroma.LiteralNumber, "plain": chroma.Literal, "false": chroma.KeywordConstant,
		"null": chroma.KeywordConstant, "'it''s ok'": chroma.LiteralString,
		"\"a\\\"b, c\"": chroma.LiteralString,
	}
	var plain strings.Builder
	NewHighlighter(lexers.Get("yaml"), styles.Fallback, func(token chroma.Token) {
		plain.WriteString(token.Value)
		if want[token.Value] == token.Type {
			delete(want, token.Value)
		}
	})(source)
	if plain.String() != source {
		t.Errorf("tokenized text = %q, want %q", plain.String(), source)
	}
	if len(want) != 0 {
		t.Errorf("values missing their YAML styles: %v", want)
	}
}
