package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestCommentCodeHighlighting(t *testing.T) {
	app := NewApp("main.go", AppConfig{})
	app.images.hidden = true
	for _, language := range []string{"go", "suggestion", "console", "shell-session", "md", "markdown"} {
		t.Run(language, func(t *testing.T) {
			code := "var count = 42"
			if language == "console" || language == "shell-session" {
				code = "$ echo \"hello\"\nhello"
			} else if language == "md" || language == "markdown" {
				code = "# Heading\n**bold** and `code`"
			}
			body := "```" + language + "\n" + code + "\n```"
			parsed := app.commentRenderedDisplay(body, 80, false)
			if !slices.ContainsFunc(parsed.lines[1].tokens, func(token markdownToken) bool { return token.syntax != 0 }) {
				t.Fatal("code in comments has no syntax tokens with images hidden")
			}
			view := app.renderCommentContent("Reviewer", body, "", 80)
			plainRows := strings.Split(ansi.Strip(view), "\n")
			for i := range plainRows {
				plainRows[i] = strings.TrimRight(plainRows[i], " ")
			}
			if !strings.Contains(strings.Join(plainRows, "\n"), code) {
				t.Fatalf("code changed during comment rendering: %q", view)
			}
			want := parsed.lines[1].render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
			_, colors := renderedCells(want)
			_, rendered := renderedCells(view)
			start := strings.Index(ansi.Strip(view), strings.Split(code, "\n")[0])
			start = len([]rune(strings.ReplaceAll(ansi.Strip(view)[:start], "\n", "")))
			for i, color := range colors {
				if !reflect.DeepEqual(color.Fg, rendered[start+i].Fg) {
					t.Fatalf("code foreground lost at character %d: %v -> %v (%q)", i, color.Fg, rendered[start+i].Fg, view)
				}
			}
		})
	}
}

func TestCommentBareWebLinks(t *testing.T) {
	app := NewApp("notes.md", AppConfig{})
	const uri = "http://example.com/"
	for _, body := range []string{uri, "See " + uri, "参照。" + uri, "参照。 " + uri, "→" + uri} {
		view := app.renderCommentContent("Reviewer", body, "", 80)
		if !strings.Contains(view, ansi.SetHyperlink(uri)) {
			t.Errorf("%q has no web link: %q", body, view)
		}
	}
	for _, body := range []string{"`参照。" + uri + "`", "```text\n→" + uri + "\n```", "prefix" + uri} {
		view := app.renderCommentContent("Reviewer", body, "", 80)
		if strings.Contains(view, ansi.SetHyperlink(uri)) {
			t.Errorf("%q contains an unexpected web link", body)
		}
	}
}

func TestCommentMarkdownPreservesAuthorColors(t *testing.T) {
	previousDark := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previousDark) })
	const body = "plain **bold** *italic* after\n`code` [link](https://example.org) <kbd>Enter</kbd>"
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		app := NewApp("notes.md", AppConfig{Author: "Self"})
		app.images.hidden = true
		for _, author := range []string{"Alice", "Bob", "Alice", "Self"} {
			view := app.renderCommentContent(author, body, "", 80)
			runes, styles := renderedCells(view)
			plain := string(runes)
			for _, label := range []string{"plain", "bold", "italic", "after", "code", "link", "Enter"} {
				start := strings.Index(plain, label)
				if start < 0 {
					t.Fatalf("label missing: %s", label)
				}
				start = len([]rune(plain[:start]))
				want := app.commentAuthorStyle(author).GetForeground()
				switch label {
				case "code":
					want = mdCodeStyle.GetForeground()
				case "Enter":
					want = keyboardStyle().GetForeground()
				case "link":
					want = mdLinkStyle.GetForeground()
				}
				for i := start; i < start+len(label); i++ {
					if !sameColor(styles[i].Fg, want) {
						t.Fatalf("dark=%t author=%s label=%s: foreground=%v, want=%v", dark, author, label, styles[i].Fg, want)
					}
				}
			}
		}
	}
}

func TestCommentMarkdownUsesDocumentBlockStyles(t *testing.T) {
	previousDark := terminalIsDark
	t.Cleanup(func() { initAdaptiveStyles(previousDark) })
	for _, dark := range []bool{false, true} {
		initAdaptiveStyles(dark)
		for _, sample := range []struct{ source, label string }{
			{"# Main heading", "Main"},
			{"###### Small heading", "Small"},
			{"Subheading\n----------", "Subheading"},
			{"> Quoted text", "▎"},
			{"12. List item", "12."},
			{"- [x] Completed task", "Completed"},
		} {
			app := setupAppWithDoc(t, sample.source)
			app.images.hidden = true
			document := app.tab().markdownDisplayLine(1, false, app.tab().doc.LineAt(1), nil, nil)
			comment := app.renderCommentContent("Reviewer", sample.source, "", 80)
			want, got := sourceWordStyle(t, document, sample.label), sourceWordStyle(t, comment, sample.label)
			if !sameColor(got.Fg, want.Fg) || got.Attrs != want.Attrs {
				t.Errorf("dark=%t %q: comment style %+v, document style %+v", dark, sample.source, got, want)
			}
		}
	}
}

func TestSuggestionLanguageCache(t *testing.T) {
	app := NewApp("main.go", AppConfig{})
	const body = "```suggestion\ndef total(values):\n    return sum(values)\n```"
	goSource := app.commentRenderedDisplay(body, 80, false)
	app.tabs[0] = NewApp("main.py", AppConfig{}).tabs[0]
	pythonSource := app.commentRenderedDisplay(body, 80, false)
	if goSource == pythonSource {
		t.Fatal("suggestion syntax cache reused another target language")
	}
	found := false
	for _, token := range pythonSource.lines[1].tokens {
		if token.text == "def" && token.syntax.InCategory(chroma.Keyword) {
			found = true
		}
	}
	if !found {
		t.Fatal("suggestion did not inherit Python syntax from its target")
	}
}

func TestMarkdownCommentSourceAndSuggestionHighlighting(t *testing.T) {
	const source = "# Heading\n\n[Link](https://example.org)\n\n```go\nvar count = 42\n```\n\n![Preview](sample.png)"
	app := setupPrivateAppWithDoc(t, source)
	app.images.enabled = true
	tab := app.tab()
	tab.markdownImages = app.findMarkdownImages()().(markdownImagesMsg).images
	if len(tab.markdownImages) != 1 {
		t.Fatalf("got %d document images, want one", len(tab.markdownImages))
	}
	tab.markdownImages[0].image = &inlineImage{id: 0x123456, columns: 1, rows: 1, ready: true}
	tab.selecting, tab.selectAnchor, tab.cursorLine = true, 1, 9
	app.openLineComment()
	context := app.renderContextPreview("", 1, 9, 90, 0)
	if strings.ContainsRune(context, kitty.Placeholder) || tab.markdownSourceView {
		t.Fatal("the source reference should show raw markup without switching the document view")
	}
	app.insertSuggestion()
	want := "````suggestion\n" + source + "\n````"
	if got := app.modalTextarea.Value(); got != want {
		t.Fatalf("suggestion changed source or used a conflicting fence: %q", got)
	}
	app.modalTextarea.ClearSelection()
	app.modalTextarea.SetWidth(90)
	app.modalTextarea.SetHeight(12)
	app.modalTextarea.MoveToBegin()
	editor, _ := app.editorView()
	saved := app.renderCommentContent("Reviewer", want, "", 90)
	for _, surface := range []struct{ name, text string }{{"context", context}, {"editor", editor}, {"saved", saved}} {
		t.Run(surface.name, func(t *testing.T) {
			for _, sample := range []struct {
				line int
				word string
			}{{1, "Heading"}, {3, "Link"}, {6, "var"}, {9, "Preview"}} {
				tab := *app.tab()
				tab.markdownSourceView = true
				raw := tab.doc.LineAt(sample.line)
				display := tab.markdownDisplayLine(sample.line, false, raw, nil, nil)
				if !strings.Contains(ansi.Strip(surface.text), raw) {
					t.Errorf("source %q missing from %q", raw, surface.text)
				}
				got, want := sourceWordStyle(t, surface.text, sample.word), sourceWordStyle(t, display, sample.word)
				if !sameColor(got.Fg, want.Fg) || got.Underline != want.Underline {
					t.Errorf("%q style = %+v, want %+v", sample.word, got, want)
				}
			}
		})
	}
}

func TestEditorCodeHighlightingPreservesLayout(t *testing.T) {
	previous := terminalIsDark
	t.Cleanup(func() { terminalIsDark = previous })
	// Every pair of background, width and selection states is represented.
	for _, tc := range []struct {
		dark     bool
		width    int
		selected bool
	}{
		{false, 12, false},
		{false, 60, true},
		{true, 12, true},
		{true, 60, false},
	} {
		t.Run(fmt.Sprintf("dark=%t/width=%d/selected=%t", tc.dark, tc.width, tc.selected), func(t *testing.T) {
			terminalIsDark = tc.dark
			app := NewApp("main.go", AppConfig{})
			app.modal = commentModal
			app.modalTextarea.SetWidth(tc.width)
			app.modalTextarea.SetHeight(6)
			app.modalTextarea.Focus()
			app.modalTextarea.SetValue("```suggestion\nvar count = 42\nvar name = \"界 é value with spaces\"\n```")
			app.modalTextarea.MoveToBegin()
			if tc.selected {
				app.modalTextarea.SelectAll()
			}
			before := app.modalTextarea.View()
			cursor := app.modalTextarea.Cursor()
			value := app.modalTextarea.Value()
			after, _ := app.editorView()
			if ansi.Strip(before) != ansi.Strip(after) || !reflect.DeepEqual(cursor, app.modalTextarea.Cursor()) || value != app.modalTextarea.Value() {
				t.Fatalf("highlighting changed editor layout, cursor or source:\n%q\n%q", before, after)
			}
			_, oldStyles := renderedCells(before)
			_, newStyles := renderedCells(after)
			colored := false
			for i := range oldStyles {
				if !reflect.DeepEqual(oldStyles[i].Fg, newStyles[i].Fg) {
					colored = true
					if tc.selected {
						t.Fatalf("selection foreground changed at %d", i)
					}
				}
				if !reflect.DeepEqual(oldStyles[i].Bg, newStyles[i].Bg) {
					t.Fatalf("editor background changed at %d", i)
				}
			}
			if !tc.selected && !colored {
				t.Fatal("code was not highlighted while editing")
			}
		})
	}
}

func TestEditorCodeHighlightingAfterScrollAndEdit(t *testing.T) {
	app := NewApp("main.py", AppConfig{})
	app.modal = replyModal
	app.modalTextarea.SetWidth(20)
	app.modalTextarea.SetHeight(3)
	app.modalTextarea.Focus()
	app.modalTextarea.SetValue("Intro\n\n```suggestion\ndef total(values):\n    return sum(values) + 42\n```")
	app.modalTextarea.MoveToEnd()
	for _, suffix := range []string{"", "\n# End"} {
		if suffix != "" {
			app.modalTextarea.InsertString(suffix)
		}
		app.modalTextarea, _ = app.modalTextarea.Update(tea.KeyPressMsg{Code: tea.KeyEnd, Mod: tea.ModCtrl})
		before := app.modalTextarea.View()
		cursor := app.modalTextarea.Cursor()
		after, _ := app.editorView()
		if ansi.Strip(after) != ansi.Strip(before) || !reflect.DeepEqual(cursor, app.modalTextarea.Cursor()) {
			t.Fatal("scrolled editor lost text or moved its cursor")
		}
		if app.modalTextarea.ScrollYOffset() == 0 {
			t.Fatal("test did not scroll the textarea")
		}
	}
}
