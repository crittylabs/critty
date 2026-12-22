package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMarkdownWikiLinkRendering(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, source, want, display string
		link                        wikiLink
	}{
		{"short link", "See [[A Note]].", "See A Note.", "A Note", wikiLink{path: "A Note"}},
		{"alias", "See [[Notes/A Note#Section|details]].", "See details.", "details", wikiLink{path: "Notes/A Note", fragment: "Section"}},
		{"heading only", "[[#Section|here]]", "here", "here", wikiLink{fragment: "Section"}},
		{"table alias", "| Topic |\n| --- |\n| [[A Note\\|label]] |", "| label |", "label", wikiLink{path: "A Note"}},
		{"literal", "See \\[[Escaped]] and `[[Code]]`.", "See [[Escaped]] and ▍[[Code]]▋.", "", wikiLink{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(tc.source, "\n")
			doc := parseMarkdownSource(lines, nil)
			line := &doc.lines[len(lines)-1]
			view := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
			if got := ansi.Strip(view); got != tc.want {
				t.Fatalf("rendered = %q, want %q", got, tc.want)
			}
			if got := ansi.Strip(line.renderTokens(nil, lipgloss.Style{}, lipgloss.Style{}, nil, true)); got != lines[len(lines)-1] {
				t.Fatalf("source view = %q", got)
			}
			if tc.display == "" {
				if cells, _ := linkCells(view, wikiLinkPrefix); len(cells) != 0 {
					t.Fatal("literal markup became a Wiki link")
				}
				return
			}
			if cells, _ := linkCells(view, tc.link.uri()); len(cells) != len(tc.display) {
				t.Fatalf("link %v covers %d cells, want %d", tc.link, len(cells), len(tc.display))
			}
		})
	}
}

func TestWikiVaultPathResolution(t *testing.T) {
	t.Parallel()
	vault := t.TempDir()
	origin := filepath.Join(vault, "Journal", "Today.md")
	for _, path := range []string{"Journal/Today.md", "Library/Unique.md", "Other/Notes/Duplicate.md",
		"Library/Notes/Duplicate.md", "Library/Note.v2.md", "Journal/Nearby.md", ".hidden/Hidden.md"} {
		writeWikiFixture(t, filepath.Join(vault, filepath.FromSlash(path)), "")
	}
	if err := os.Mkdir(filepath.Join(vault, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "Outside.md")
	writeWikiFixture(t, outside, "")
	if err := os.Symlink(outside, filepath.Join(vault, "Journal", "Outside.md")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target, want, problem string
	}{
		{"Unique", "Library/Unique.md", ""},
		{"Library/Unique", "Library/Unique.md", ""},
		{"../Library/Missing", "", "target not found"},
		{"../Library/Unique", "Library/Unique.md", ""},
		{"./Nearby.md", "Journal/Nearby.md", ""},
		{"Note.v2", "Library/Note.v2.md", ""},
		{"Other/Notes/Duplicate", "Other/Notes/Duplicate.md", ""},
		{"Hidden", "", "target not found"},
		{"Outside", "", "target not found"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			got, err := resolveWikiPath(origin, tc.target)
			if tc.problem != "" {
				if err == nil || !strings.Contains(err.Error(), tc.problem) {
					t.Fatalf("resolved to %q with error %v", got, err)
				}
				return
			}
			if want := filepath.Join(vault, filepath.FromSlash(tc.want)); err != nil || len(got) != 1 || got[0].path != want {
				t.Fatalf("resolved to %q with error %v, want %q", got, err, want)
			}
		})
	}
	if got, err := resolveWikiPath(outside, "Outside"); err != nil || len(got) != 1 || got[0].path != outside {
		t.Fatalf("standalone link = %q, %v", got, err)
	}
}

func TestWikiLinkViewNavigation(t *testing.T) {
	t.Parallel()
	vault := t.TempDir()
	if err := os.Mkdir(filepath.Join(vault, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	origin := filepath.Join(vault, "Journal", "Today.md")
	target := filepath.Join(vault, "Notes", "Topic.md")
	writeWikiFixture(t, origin, "[[Topic#Second group#Details|Go to details]]\n\n[[#Here]]\n\n## Here\n\n[[Duplicate#Section]]\n")
	writeWikiFixture(t, target, "# First group\n## Details\n\n# Second group\n## Details\n\n```\nIgnore ^example\n```\n\nBody ^example\n")
	writeWikiFixture(t, filepath.Join(vault, "Archive", "Duplicate.md"), "# Section\n")
	duplicate := filepath.Join(vault, "Notes", "Duplicate.md")
	writeWikiFixture(t, duplicate, "# Notes\n\n## Section\n")
	link := wikiLink{path: "Topic", fragment: "Second group#Details"}
	for _, mouse := range []bool{false, true} {
		app := NewApp(origin, AppConfig{ReadOnly: true})
		app, _ = updateApp(app, app.loadDocuments()())
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 25})
		var cmd tea.Cmd
		if mouse {
			cells, _ := linkCells(app.contentViewport.GetContent(), link.uri())
			if len(cells) == 0 {
				t.Fatal("the Wiki link has no clickable cells")
			}
			left, top, _, _ := app.contentBounds()
			x, y := left+cells[0].X, top+cells[0].Y
			app = pressMouse(app, x, y)
			app, cmd = updateApp(app, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		} else {
			app, cmd = pressKeyCmd(app, 'o')
		}
		if cmd == nil {
			t.Fatalf("mouse=%t did not start resolving: %s", mouse, app.locationError)
		}
		app, cmd = updateApp(app, cmd())
		if cmd == nil {
			t.Fatalf("Wiki link did not load the note: %s", app.locationError)
		}
		app, _ = updateApp(app, cmd())
		if app.tab().path != target || app.tab().cursorLine != 5 {
			t.Fatalf("mouse=%t opened %s:%d, want %s:5", mouse, app.tab().path, app.tab().cursorLine, target)
		}
		app.followWikiLink(wikiLink{fragment: "^example"}, false)
		if app.tab().cursorLine != 11 {
			t.Fatalf("block link went to line %d", app.tab().cursorLine)
		}
		app.stepViewHistory(false)
		app.stepViewHistory(false)
		if app.tab().path != origin || app.tab().cursorLine != 1 {
			t.Fatalf("Back returned to %s:%d", app.tab().path, app.tab().cursorLine)
		}
		app.tab().cursorLine = 3
		app = pressKey(app, 'o')
		if app.tab().cursorLine != 5 {
			t.Fatalf("same-note heading link went to line %d", app.tab().cursorLine)
		}
		app.tab().cursorLine = 7
		app, cmd = pressKeyCmd(app, 'o')
		if cmd == nil {
			t.Fatal("ambiguous link did not start resolving")
		}
		app, _ = updateApp(app, cmd())
		choices := app.linkChoices.rows
		if app.modal != referenceMenuModal || len(choices) != 2 ||
			choices[0].destination != "Archive/Duplicate.md" || choices[1].destination != "Notes/Duplicate.md" {
			t.Fatalf("ambiguous Wiki link choices = %+v", choices)
		}
		app = pressKey(app, 'j')
		app, cmd = pressKeyCmd(app, tea.KeyEnter)
		if cmd == nil {
			t.Fatal("choosing a Wiki link target did not load it")
		}
		app, _ = updateApp(app, cmd())
		if app.tab().path != duplicate || app.tab().cursorLine != 3 {
			t.Fatalf("choice opened %s:%d, want %s:3", app.tab().path, app.tab().cursorLine, duplicate)
		}
	}
}

func TestMarkdownWikiBlockMarker(t *testing.T) {
	t.Parallel()
	line := parseMarkdownSource([]string{"Body ^example"}, nil).lines[0]
	rendered := line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
	runes, cells := renderedCells(rendered)
	if string(runes) != "Body ▐ ^example ▌" {
		t.Fatalf("block marker rendering = %q", rendered)
	}
	style := markdownBookmarkStyle(noDecoration)
	if !sameColor(cells[7].Fg, style.GetForeground()) || !sameColor(cells[7].Bg, style.GetBackground()) {
		t.Fatalf("block marker palette = %+v", cells[7])
	}
}

func writeWikiFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
