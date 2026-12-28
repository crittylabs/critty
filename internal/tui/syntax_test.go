package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/syntax"
)

func TestSyntaxAssociations(t *testing.T) {
	rules, err := syntax.Compile(syntax.Config{
		Aliases: map[string]string{"custom": "python"},
		Files:   []syntax.FileType{{Pattern: "*.note", Language: "markdown"}, {Pattern: "*.demo", Language: "custom"}, {Pattern: "*.md", Language: "text"}},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	source := "class Service:\n  def run(self):\n    return 1\n"
	tab := FileTab{path: "sample.demo", syntax: rules, doc: document.FromContent("sample.demo", []byte(source))}
	tab.ensureHighlightCache()
	if !tab.isCode || tab.isMarkdown || ansi.Strip(tab.chromaLines[0]) != "class Service:" || tab.chromaLines[0] == "class Service:" {
		t.Fatalf("custom source was not highlighted: %+v", tab.chromaLines)
	}
	if outline := tab.ensureCodeOutline(); outline == nil || len(outline.rows) != 2 || outline.rows[1].outlineHeading != (outlineHeading{2, 2, "def run"}) {
		t.Fatalf("custom source outline = %+v", outline)
	}

	markdown := "# Heading\n\n```{.CUSTOM title=\"Example\"}\n" + source + "```"
	note := FileTab{path: "sample.note", syntax: rules, doc: document.FromContent("sample.note", []byte(markdown))}
	note.ensureHighlightCache()
	if !note.isMarkdown || note.markdown == nil {
		t.Fatal("custom Markdown format was not rendered")
	}
	assertSyntaxFence(t, note.markdown.after, "CUSTOM", 2, 3)
	if note.doc.Content != markdown {
		t.Fatal("association changed source content")
	}

	plain := FileTab{path: "sample.md", syntax: rules, doc: document.FromContent("sample.md", []byte(markdown))}
	plain.ensureHighlightCache()
	if plain.isMarkdown || plain.isCode || plain.markdown != nil {
		t.Fatal("explicit plaintext rule did not override Markdown detection")
	}

	model := AppModel{syntax: rules, tabs: []FileTab{tab}}
	for _, language := range []string{"custom", "suggestion"} {
		body := "```" + language + "\n" + source + "```"
		parsed := model.parsedComment(body, model.commentSuggestionLexer()).source
		assertSyntaxFence(t, parsed, language, 0, 1)
	}
	// An independent viewer retains built-in detection for the same filename.
	other := FileTab{path: "sample.demo", doc: document.FromContent("sample.demo", []byte(source))}
	other.ensureHighlightCache()
	if other.isCode {
		t.Fatal("configuration leaked into another viewer")
	}
}

func TestIgnoreFileHighlighting(t *testing.T) {
	t.Parallel()
	const source = "# Comment\r\n\r\n/build/\n!keep\n\\!literal\nname!suffix\n\\#literal\nname#suffix\n # pattern\n ! pattern\n# Last comment"
	const comments = "# Comment# Last comment"
	for _, path := range []string{
		".gitignore", ".ignore", ".rgignore", ".fdignore", ".dockerignore",
		"vault/.obsidianignore", "project/.custom.ignore", ".git/info/exclude", "share/.sync/IgnoreList",
	} {
		t.Run(path, func(t *testing.T) {
			lexer := codeLexer(path, source, nil)
			if lexer == nil || lexer.Config().Name != "Git Ignore" {
				t.Fatalf("lexer for %s = %v", path, lexer)
			}
			tokens, err := syntax.Tokenise(lexer, source)
			if err != nil {
				t.Fatal(err)
			}
			var text, highlighted, operators strings.Builder
			for token := range tokens {
				text.WriteString(token.Value)
				switch token.Type {
				case chroma.CommentSingle:
					highlighted.WriteString(token.Value)
				case chroma.Operator:
					if text.Len()-len(token.Value) != strings.Index(source, "\n!")+1 {
						t.Fatalf("highlighted a non-leading %q", token.Value)
					}
					operators.WriteString(token.Value)
				case chroma.None:
				default:
					t.Fatalf("unexpected token %v for %q", token.Type, token.Value)
				}
			}
			if text.String() != source || highlighted.String() != comments || operators.String() != "!" {
				t.Fatalf("text = %q, comments = %q, operators = %q", text.String(), highlighted.String(), operators.String())
			}
		})
	}
	for _, path := range []string{"share/IgnoreList", "info/exclude", "project/custom.ignore"} {
		if lexer := codeLexer(path, source, nil); lexer != nil && lexer.Config().Name == "Git Ignore" {
			t.Errorf("unexpected ignore-file lexer for %s", path)
		}
	}
}

func TestGoModHighlighting(t *testing.T) {
	const path = "project/go.mod"
	const source = "module \"example.org/sample\"\r\n\r\n  go 1.27rc1\n" +
		"toolchain go1.27.5-custom // pinned\n" +
		"require (\n\texample.org/dep v1.2.3-0.20261201000000-abcdefabcdef+incompatible// indirect\n)\n" +
		"replace example.org/v1.2.3 v1.2.4 => \"../local//path\"\n" +
		"retract [v1.0.0, v1.1.0-rc.1]\n" +
		"ignore (\n  tool\n)\ntool example.org/cmd/sample\n" +
		"godebug default=go1.27\nexclude example.org/dep v1.0.0"

	lexer := codeLexer(path, source, nil)
	if lexer == nil || lexer.Config().Name != "Go Module" {
		t.Fatalf("lexer for %s = %v", path, lexer)
	}
	if other := codeLexer("project/model.mod", "", nil); other == nil || other.Config().Name != "AMPL" {
		t.Fatalf("lexer for model.mod = %v, want AMPL", other)
	}
	var rules *syntax.Rules
	if rules.Lexer("gomod") != lexer || rules.Lexer("go.mod") != lexer {
		t.Fatal("go.mod fence aliases did not select the Go Module lexer")
	}
	tokens, err := syntax.Tokenise(lexer, source)
	if err != nil {
		t.Fatal(err)
	}
	var plain strings.Builder
	highlighted := make(map[chroma.TokenType][]string)
	for token := range tokens {
		plain.WriteString(token.Value)
		if token.Type != chroma.Text {
			highlighted[token.Type] = append(highlighted[token.Type], token.Value)
		}
	}
	if plain.String() != source {
		t.Fatal("highlighting changed the module source")
	}
	for kind, want := range map[chroma.TokenType][]string{
		chroma.Keyword:             {"module", "go", "toolchain", "require", "replace", "retract", "ignore", "tool", "godebug", "exclude"},
		chroma.LiteralNumber:       {"1.27rc1", "go1.27.5-custom", "v1.2.3-0.20261201000000-abcdefabcdef+incompatible", "v1.2.4", "v1.0.0", "v1.1.0-rc.1", "v1.0.0"},
		chroma.LiteralStringDouble: {`"example.org/sample"`, `"../local//path"`},
		chroma.CommentSingle:       {"// pinned", "// indirect"},
		chroma.Operator:            {"=>"},
		chroma.Punctuation:         {"(", ")", "[", ",", "]", "(", ")"},
		chroma.Error:               nil,
	} {
		if got := highlighted[kind]; !slices.Equal(got, want) {
			t.Errorf("%s tokens = %q, want %q", kind, got, want)
		}
	}
}

func TestSyntaxViewNavigationAndReload(t *testing.T) {
	rules, err := syntax.Compile(syntax.Config{Files: []syntax.FileType{{Pattern: "*.note", Language: "markdown"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	start := filepath.Join(dir, "start.note")
	next := filepath.Join(dir, "next.note")
	for _, file := range []string{start, next} {
		if err := os.WriteFile(file, []byte("# Heading\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewApp(start, AppConfig{ReadOnly: true, Syntax: rules})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 25})
	if !app.tab().isMarkdown || !app.sidebarVisible() {
		t.Fatal("configured Markdown did not expose its outline")
	}
	followViewTestLink(t, &app, "next.note")
	if !app.tab().isMarkdown || app.tab().syntax != rules {
		t.Fatal("navigation lost syntax rules")
	}
	app.stepViewHistory(false)
	if app.tab().path != start || !app.tab().isMarkdown {
		t.Fatal("Back lost associated Markdown format")
	}
	if err := os.WriteFile(start, []byte("# Changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reloadApp(t, &app)
	app.tab().ensureHighlightCache()
	if !app.tab().isMarkdown || app.tab().syntax != rules || !strings.Contains(app.tab().doc.Content, "Changed") {
		t.Fatal("reload lost syntax rules or changed source")
	}
}

func TestTemplateFileLanguage(t *testing.T) {
	rules, err := syntax.Compile(syntax.Config{Files: []syntax.FileType{{Pattern: "literal.md.tmpl", Language: "text"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file, source, language string
		markdown               bool
	}{
		{"src/main.py.tmpl", "def main():\n    pass\n", "Python", false},
		{"config.yaml.tpl", "service: example\n", "YAML", false},
		{"guide.md.template", "# Heading\n", "markdown", true},
		{"literal.md.tmpl", "# No formatting\n", "plaintext", false},
		{".tmpl", "\n", "Cheetah", false},
		{"script.unknown.template", "#!/bin/sh\nexit 0\n", "Bash", false},
	} {
		t.Run(tc.file, func(t *testing.T) {
			tab := FileTab{path: tc.file, syntax: rules, doc: document.FromContent(tc.file, []byte(tc.source))}
			tab.ensureHighlightCache()
			if tab.lexer == nil || tab.lexer.Config().Name != tc.language || tab.isMarkdown != tc.markdown || tab.doc.Content != tc.source {
				t.Fatalf("detection for %q = %v, Markdown=%v", tc.file, tab.lexer, tab.isMarkdown)
			}
		})
	}
}

func TestSyntaxPathFromSubdirectory(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "services", "nested")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(directory)
	if err := os.WriteFile("guide.conf", []byte("# Heading\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rules, err := syntax.Compile(syntax.Config{Files: []syntax.FileType{{Pattern: "services/**/*.conf", Language: "markdown"}}}, root)
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp("guide.conf", AppConfig{ReadOnly: true, Syntax: rules})
	app, _ = updateApp(app, app.loadDocuments()())
	if !app.tab().isMarkdown || app.tab().path != "guide.conf" {
		t.Fatal("project-relative syntax rule did not apply to the standalone document")
	}
}

func assertSyntaxFence(t *testing.T, source *markdownSource, language string, opening, body int) {
	t.Helper()
	found := false
	for _, token := range source.lines[opening].tokens {
		if token.text == language && token.style == markdownFenceLanguage {
			found = true
		}
	}
	if !found {
		t.Fatalf("custom fence language %q was not accented", language)
	}
	for _, token := range source.lines[body].tokens {
		if token.syntax.InCategory(chroma.Keyword) && strings.Contains(token.text, "class") {
			return
		}
	}
	t.Fatal("custom fence body was not highlighted")
}
