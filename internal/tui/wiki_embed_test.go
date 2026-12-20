package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestWikiNoteEmbedRows(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(root, "Journal", "Host.md")
	const content = "![[Note#Section]]\n\n![[Note#^block]]\n\nBefore ![[Note#^single]] after.\n\n![[Missing]]\n"
	writeWikiFixture(t, host, content)
	writeWikiFixture(t, filepath.Join(root, "Notes", "Note.md"),
		"# Note\n\n## Section\nFirst line uses the available pane width.\nSecond line ^block\n\n## Excluded\nOne line ^single\n")
	app := NewApp(host, AppConfig{ReadOnly: true})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 23})
	app.hideLineNumbers = false
	app.maxWrapWidth = 22
	app = loadWikiEmbedsForTest(t, app)
	view := app.contentViewport.GetContent()
	rows := strings.Split(ansi.Strip(view), "\n")
	line := app.contentLayout.lineRanges[1]
	first := rows[line.start]
	if strings.TrimSpace(first[:app.contentLayout.gutter]) != "1" || !strings.Contains(first, "▎   ") ||
		!strings.HasSuffix(strings.TrimSpace(first), "Section") {
		t.Fatalf("first embed row = %q", first)
	}
	for i, want := range []string{"▎   First line uses the available pane width.", "▎   Second line ▐ ^block ▌"} {
		row := rows[line.start+i+1]
		if !strings.HasPrefix(strings.TrimSpace(row), want) || strings.TrimSpace(row[:app.contentLayout.gutter]) != "" {
			t.Fatalf("embedded continuation %d = %q", i+1, row)
		}
	}
	for _, cell := range uv.NewStyledString(view).Lines(ansi.GraphemeWidth)[line.start+1] {
		if cell.Style.Attrs&uv.AttrItalic != 0 {
			t.Fatal("embed text is italic")
		}
		if cell.Content == "▎" && cell.Style.Fg == nil {
			t.Fatal("embed bar has no color")
		}
	}
	if line.end-line.start != 3 || strings.Contains(strings.Join(rows[line.start:line.end], "\n"), "Excluded") {
		t.Fatalf("section covered rows %d–%d: %v", line.start, line.end, rows)
	}
	block := app.contentLayout.lineRanges[3]
	if block.end-block.start != 2 || !strings.Contains(rows[block.start+1], "▎   Second line ▐ ^block ▌") {
		t.Fatalf("block display = %v", rows[block.start:block.end])
	}
	if !strings.Contains(rows[app.contentLayout.lineRanges[5].start], "Before One line ▐ ^single ▌ after.") ||
		!strings.Contains(rows[app.contentLayout.lineRanges[7].start], "![[Missing]]") {
		t.Fatalf("inline or missing embed display = %v", rows)
	}
	app.toggleMarkdownSource()
	if raw := ansi.Strip(app.contentViewport.GetContent()); !strings.Contains(raw, "![[Note#Section]]") || strings.Contains(raw, "Second line") {
		t.Fatalf("Source view = %q", raw)
	}
}

func TestWikiNoteEmbedWholeNoteAndCycle(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	host := filepath.Join(root, "Host.md")
	writeWikiFixture(t, host, "![[Note]]\n")
	writeWikiFixture(t, filepath.Join(root, "Note.md"), "---\ntags: hidden\n---\n\n# Note\n\n![[Host]]\n")
	app := NewApp(host, AppConfig{ReadOnly: true})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 23})
	app = loadWikiEmbedsForTest(t, app)
	view := ansi.Strip(app.contentViewport.GetContent())
	if !strings.Contains(view, "Note") || strings.Contains(view, "tags: hidden") ||
		strings.Count(view, "![[Host]]") != 1 {
		t.Fatalf("embedded note = %q", view)
	}
}

func TestWikiNoteEmbedSplitDiff(t *testing.T) {
	t.Parallel()
	app := patchApp(t, "diff --git a/note.md b/note.md\n--- a/note.md\n+++ b/note.md\n"+
		"@@ -1,4 +1,5 @@\n ![[#Part]]\n \n # Part\n-old\n+new\n+next\n")
	app.split = true
	app.rebuildContent()
	app = loadWikiEmbedsForTest(t, app)
	rows := strings.Split(ansi.Strip(app.contentViewport.GetContent()), "\n")
	rng := app.contentLayout.lineRanges[1]
	if rng.end-rng.start != 3 {
		t.Fatalf("embed occupies %d split rows, want 3: %v", rng.end-rng.start, rows)
	}
	columns := app.contentLayout.columns[rng.start]
	first := rows[rng.start]
	second := rows[rng.start+1]
	if !strings.Contains(ansi.Cut(first, 0, columns.split), "Part") || !strings.Contains(second, "▎   old") ||
		!strings.Contains(second, "▎   new") || !strings.Contains(rows[rng.start+2], "▎   next") {
		t.Fatalf("old and new embed contents = %v", rows[rng.start:rng.end])
	}
}

func loadWikiEmbedsForTest(t *testing.T, app AppModel) AppModel {
	t.Helper()
	// Loading is scheduled by Update. Reissue it here to deliver the result
	// directly, without running the terminal or other queued commands.
	app.tab().markdown.wiki = nil
	cmd := app.prepareWikiEmbeds()
	if cmd == nil {
		t.Fatal("no Wiki embed load was scheduled")
	}
	app, _ = updateApp(app, cmd())
	return app
}
