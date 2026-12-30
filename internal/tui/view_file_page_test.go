package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestViewTextProbeStopsBeforeReadingTheRest(t *testing.T) {
	t.Parallel()
	for _, sample := range []struct{ name, prefix string }{
		{"NUL", "PK\x03\x04\x00"},
		{"invalid UTF-8", "\xff"},
		{"PDF", "%PDF-1.7"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			prefix := sample.prefix + strings.Repeat("a", viewTextProbeBytes-len(sample.prefix))
			source := io.MultiReader(strings.NewReader(prefix), iotest.ErrReader(errors.New("read past the probe")))
			if _, unsupported, err := readViewPageBytes(source, true); !unsupported || err != nil {
				t.Fatalf("unsupported = %t, error = %v", unsupported, err)
			}
		})
	}
}

func TestViewTextProbeChecksBeyondItsUTF8Boundary(t *testing.T) {
	t.Parallel()
	for _, sample := range []struct {
		name, suffix string
		unsupported  bool
	}{
		{"split rune", "界\n", false},
		{"truncated rune at EOF", "\xe7", true},
		{"NUL beyond the probe", "界\x00", true},
	} {
		t.Run(sample.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sample.txt")
			body := strings.Repeat("x", viewTextProbeBytes-1) + sample.suffix
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			cache := &searchBinaryCache{}
			content, _, unsupported, err := readViewPageWithCache(path, nil, cache)
			if err != nil || unsupported != sample.unsupported || !unsupported && string(content) != body {
				t.Fatalf("unsupported = %t, want %t, error = %v, got %d bytes", unsupported, sample.unsupported, err, len(content))
			}
			if cache.contains(path) {
				t.Fatal("a failure beyond the probe disqualified the file from Project Search")
			}
		})
	}
}

func TestViewFileLoadsMoreFromTheContentPane(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "sample.txt")
	first := strings.Repeat("A line\r\n", viewPageLines)
	if err := os.WriteFile(path, []byte(first+"Last line"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"keyboard", "mouse"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			app := NewFileBrowser(path, root, false, AppConfig{MathRaTeX: "off"})
			app, _ = updateApp(app, app.loadDocuments()())
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 80, Height: 24})
			if app.tab().doc.Content != first || app.tab().viewPage == nil ||
				app.tab().doc.LineEnding != "CRLF" {
				t.Fatal("the first page did not stop at the line budget")
			}
			app = pressKey(app, '>')
			action := lineRef{side: expandDown, line: viewPageLines + 1}
			if app.tab().cursorSide != action.side || app.tab().cursorLine != action.line ||
				app.browsing.pendingPage != nil || app.tab().doc.Content != first ||
				!strings.Contains(ansi.Strip(app.View().Content), "Load more") {
				t.Fatal("> did not move to Load more without reading the next page")
			}
			position, percent := app.headerPosition(lipgloss.NewStyle())
			if !strings.HasSuffix(strings.TrimSpace(ansi.Strip(position)), fmt.Sprintf("…:%d+", viewPageLines)) || percent != "" {
				t.Fatalf("expected a partial line count at Load more, got %q (%q)", ansi.Strip(position), percent)
			}
			var cmd tea.Cmd
			if method == "mouse" {
				button := app.contentLayout.contextButtons[0]
				left, top, _, _ := app.contentBounds()
				app, cmd = clickMouseCmd(app, left+button.left, top+button.top-app.contentViewport.YOffset())
			} else {
				app, cmd = pressKeyCmd(app, tea.KeyEnter)
			}
			msg := browserTestMessage[viewPageLoadedMsg](t, cmd)
			app, _ = updateApp(app, msg)
			if app.tab().viewPage != nil || app.tab().doc.Content != first+"Last line" ||
				app.tab().cursorLine != viewPageLines+1 || len(app.browsing.back) != 0 {
				t.Fatal("the last page did not extend the same document in place")
			}
			if view := ansi.Strip(app.View().Content); !strings.Contains(view, "Last line") || strings.Contains(view, "Load more") {
				t.Fatal("the last page did not reveal its content and remove the load button")
			}
		})
	}
}

func TestViewFilePageSplitsLongUTF8LineAtRuneBoundary(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "long.txt")
	prefix := strings.Repeat("x", viewPageBytes-1)
	body := prefix + "界\r\nlast"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, page, unsupported, err := readViewDocument(path, 0)
	if err != nil || unsupported || page == nil || doc.Content != prefix || page.offset != int64(len(prefix)) {
		t.Fatalf("invalid first page: offset=%v, unsupported=%t, error=%v", page, unsupported, err)
	}
	rest, next, unsupported, err := readViewPage(path, page)
	if err != nil || unsupported || next != nil || doc.Content+string(rest) != body {
		t.Fatalf("invalid continuation: %q, page=%v, unsupported=%t, error=%v", rest, next, unsupported, err)
	}
}

func TestFileBrowserISearchOffersTheNextPage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	first := "needle\n" + strings.Repeat("line\n", viewPageLines-1)
	for name, content := range map[string]string{
		path:                         first + "needle\n" + strings.Repeat("line\n", viewPageLines-1) + "needle on the unread third page\n",
		filepath.Join(root, "b.txt"): "needle\n",
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(path, root, false, AppConfig{MathRaTeX: "off"})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app = ctrlKey(app, 's')
	app = typeSearch(pressAltKey(app, 's'), "m")
	app, _ = updateApp(app, tea.PasteMsg{Content: "needle"})
	app = ctrlKey(app, 's')
	if !app.isearchPagePrompt() || app.tab().doc.Content != first || app.isearch.browser.scan != nil {
		t.Fatal("exhausting the first page should offer a choice without loading or scanning")
	}
	if question, _ := app.isearchPrompt(); ansi.Strip(question) != "Read next page in Contents?" {
		t.Fatalf("expected a standalone question, got %q", ansi.Strip(question))
	}
	app = pressKey(app, 'x')
	if !app.isearchPagePrompt() || app.isearch.query != "needle" {
		t.Fatal("the confirmation should keep the search query intact")
	}
	app, cmd := pressKeyCmd(app, 'y')
	app, _ = updateApp(app, browserTestMessage[viewPageLoadedMsg](t, cmd))
	if !app.isearch.active || !app.isearch.found || app.isearch.match.ref.line != viewPageLines+1 {
		t.Fatal("the search did not continue to the match on the second page")
	}
	app = ctrlKey(app, 's')
	if !app.isearchPagePrompt() {
		t.Fatal("the third page should require a separate choice")
	}
	app, cmd = pressKeyCmd(app, 'n')
	app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	if filepath.Base(app.tab().path) != "b.txt" || !app.isearch.found {
		t.Fatal("skipping the rest of the file should continue in the next file")
	}
	app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	app, _ = updateApp(app, browserTestMessage[browserSearchResult](t, cmd))
	if app.tab().path != path || app.tab().doc.Content != first || app.isearch.match.ref.line != 1 || app.isearchPagePrompt() {
		t.Fatal("backward search should enter the previous file within its first page")
	}
}

func TestFileBrowserISearchDeclinesTheNextPageWithCancelKeys(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "sample.txt")
	first := strings.Repeat("line\n", viewPageLines)
	if err := os.WriteFile(path, []byte(first+"needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []rune{'c', 'g'} {
		t.Run(string(key), func(t *testing.T) {
			t.Parallel()
			app := NewFileBrowser(path, root, false, AppConfig{MathRaTeX: "off"})
			app, _ = updateApp(app, app.loadDocuments()())
			app = ctrlKey(app, 's')
			app, _ = updateApp(app, tea.PasteMsg{Content: "needle"})
			if !app.isearchPagePrompt() {
				t.Fatal("expected a question before the unread match")
			}
			app = ctrlKey(app, key)
			if !app.isearch.active || app.isearchPagePrompt() || app.isearch.query != "needle" || app.tab().doc.Content != first {
				t.Fatal("declining should keep the search and leave the next page unread")
			}
		})
	}
}

func TestViewFilePageKeepsFocusAndRejectsAChangedFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "logs.txt")
	body := strings.Repeat("A line\n", 3*viewPageLines)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, page, unsupported, err := readViewDocument(path, viewPageLines+1)
	if err != nil || unsupported || page == nil || doc.SourceLineCount() != 2*viewPageLines {
		t.Fatalf("focus did not load just enough pages: unsupported=%t, error=%v", unsupported, err)
	}
	if err := os.WriteFile(path, []byte(body+"New line"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := readViewPage(path, page); err == nil {
		t.Fatal("loading another page after replacing the file should require a reload")
	}
}
