package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestMarkMarkdownUnit(t *testing.T) {
	t.Parallel()
	const source = "---\nname: Example\nactive: true\n...\n\n" +
		"# Heading\n\nFirst **paragraph**\ncontinues here.\n\n" +
		"- Parent\n  continuation\n\n  - Child\n    child continuation\n  - Sibling\n\n  Parent again.\n- Next parent\n\n" +
		"> [!NOTE] Example\n> First quoted line.\n> Second quoted line.\n>\n> Another paragraph.\n\n" +
		"Thematic break follows.\n\n***\n\nSetext heading\n==============\n\n" +
		"    printf x\n    printf y\n\n> ~~~~text\n> cell\n>~~~~"
	app := setupPrivateAppWithDoc(t, source)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	tests := []struct {
		name, line, want string
	}{
		{"frontmatter opening", "---", "---\nname: Example\nactive: true\n..."},
		{"frontmatter body", "active: true", "name: Example\nactive: true\n"},
		{"frontmatter closing", "...", "---\nname: Example\nactive: true\n..."},
		{"heading", "# Heading", "# Heading"},
		{"paragraph", "continues here.", "First **paragraph**\ncontinues here."},
		{"parent", "  continuation", "- Parent\n  continuation\n  Parent again."},
		{"parent after nested list", "  Parent again.", "- Parent\n  continuation\n  Parent again."},
		{"child", "    child continuation", "  - Child\n    child continuation"},
		{"sibling", "  - Sibling", "  - Sibling"},
		{"next parent", "- Next parent", "- Next parent"},
		{"callout paragraph", "> Second quoted line.", "> [!NOTE] Example\n> First quoted line.\n> Second quoted line."},
		{"second callout paragraph", "> Another paragraph.", "> Another paragraph."},
		{"thematic break", "***", "***"},
		{"setext underline", "==============", "Setext heading\n=============="},
		{"indented code", "    printf y", "printf x\nprintf y\n"},
		{"fence opening", "> ~~~~text", "> ~~~~text\n> cell\n>~~~~"},
		{"fence body", "> cell", "cell\n"},
		{"fence closing", ">~~~~", "> ~~~~text\n> cell\n>~~~~"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i, line := range strings.Split(source, "\n") {
				if line == tt.line {
					app.tab().cursorLine = i + 1
					break
				}
			}
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
			if !app.tab().selecting || app.hasTextSelection() {
				t.Fatalf("M-h did not start line selection at %q", tt.line)
			}
			var cmd tea.Cmd
			app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
			assertCopiedText(t, app, cmd, tt.want)
		})
	}
}

func TestMarkdownLineSelectionComments(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		click      bool
		start, end int
	}{
		{"keyboard comments on the parent before its child", false, 1, 2},
		{"gutter comments on the clicked parent continuation", true, 5, 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "- Parent\n  continuation\n  - Child\n\n  Parent again.\n- Sibling")
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
			app.tab().cursorLine = 1
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
			if selected := app.selectedLineAt(); !selected(1, "") || selected(3, "") || !selected(5, "") || selected(6, "") {
				t.Fatal("line selection did not skip the nested item and sibling")
			}
			if tt.click {
				x, y := contentScreenPoint(app, gutterWidth-2, app.contentLayout.lineRanges[5].start)
				app = clickMouse(app, x, y)
			} else {
				app = pressKey(app, tea.KeyEnter)
			}
			if app.modal != commentModal {
				t.Fatal("the line selection did not open a comment")
			}
			app.modalTextarea.SetValue("Check this item.")
			app, _ = updateApp(app, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			comments := app.tab().state.Comments
			if len(comments) != 1 || comments[0].StartLine != tt.start || comments[0].EndLine != tt.end {
				t.Fatalf("comments = %+v, want lines %d-%d", comments, tt.start, tt.end)
			}
		})
	}
}

func TestMarkUnclosedAndEmptyMarkdownFences(t *testing.T) {
	for _, tt := range []struct {
		name, source, want string
	}{
		{"empty", "```text\n```", "```text\n```"},
		{"unclosed in quote", "> ```text\n> content\n\nUnrelated", "> ```text\n> content"},
		{"unclosed at EOF", "```text\ncontent", "```text\ncontent"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := parseMarkdownSource(strings.Split(tt.source, "\n"), nil)
			if mark := source.markAt(0); mark == nil || mark.text(source) != tt.want {
				t.Fatalf("opening mark = %v, want %q", mark, tt.want)
			}
		})
	}
}
