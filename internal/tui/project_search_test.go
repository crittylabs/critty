package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/searchhistory"
)

func TestReviewReferenceDiscussion(t *testing.T) {
	root := newGitRepo(t)
	const name = "reference.txt"
	path := filepath.Join(root, name)
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("change.txt", "before\n")
	write(path, "rule applies here\n")
	write("other.txt", "rule applies there\n")
	runGitIn(t, root, "add", ".")
	runGitIn(t, root, "commit", "-qm", "Base")
	write("change.txt", "after\n")
	source := gitpkg.ReviewSource{Scope: "all", Base: "HEAD"}
	files, err := source.Files()
	if err != nil {
		t.Fatal(err)
	}
	dataRoot := t.TempDir()
	session, err := review.NewSession(dataRoot, review.SessionEntry{CWD: root})
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan FinishEvent, 1)
	open := func(session *review.Session) AppModel {
		t.Helper()
		session.Meta.CWD = root
		app := NewCodeReviewApp(files, source.Base, AppConfig{Source: &source, Session: session, FinishCh: finished})
		app, _ = updateApp(app, app.loadDocuments()())
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 112, Height: 28})
		if app.err != nil {
			t.Fatal(app.err)
		}
		return app
	}
	reopen := func() *review.Session {
		t.Helper()
		saved, err := review.OpenSession(dataRoot, session.Key)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	app := open(session)
	app, cmd := pressKeyCmd(ctrlKey(app, 'x'), '/')
	app, _ = updateApp(app, browserTestMessage[projectTypes](t, cmd))
	app, cmd = pressKeyCmd(typeSearch(app, "rule applies"), tea.KeyEnter)
	app, _ = updateApp(app, browserTestMessage[projectResults](t, cmd))
	match := slices.IndexFunc(app.search.hits, func(hit projectHit) bool { return hit.path == name })
	app, _ = updateApp(app, browserTestMessage[projectPreview](t, app.previewProjectHit(match)))
	app = pressKey(app, tea.KeyEnter)
	app = pressKey(app, tea.KeyEnter)
	if app.modal != commentModal || app.tab().pinned || app.tab().path != path {
		t.Fatal("opening a line comment should leave the reference unpinned")
	}
	app.modalTextarea.SetValue("Does this rule apply to the change?")
	id := app.modalSubmit()
	if id == "" || app.err != nil || !app.tab().pinned {
		t.Fatalf("saving did not pin the reference: %q, %v", id, app.err)
	}
	app = pressKey(app, 'f')
	if app.modal != fileCommentModal {
		t.Fatal("cannot open a file comment on the reference")
	}
	app.modalTextarea.SetValue("Can we document the rule here?")
	fileID := app.modalSubmit()
	app.closeProjectSearch()
	if app.reviewSearchTabIndex(path) < 0 || app.reviewSearchTabIndex(filepath.Join(root, "other.txt")) >= 0 {
		t.Fatal("closing Search did not keep the discussed reference and remove the other hit")
	}

	saved := reopen()
	threads := saved.FileComments(name)
	snapshot := saved.CJ.RoundState.Files[name]
	if len(threads) != 2 || threads[0].ID != id || threads[0].Anchor != "rule applies here" ||
		threads[1].ID != fileID || threads[1].Scope != "file" ||
		!snapshot.OutsideScope || snapshot.Reference != "worktree" {
		t.Fatalf("saved reference: threads %+v, snapshot %+v", threads, snapshot)
	}
	threads[0].Replies = []review.Reply{{ID: "reply-1", Author: "AI", Body: "Yes."}}
	saved.SetFileComments(name, "", threads)
	if err := saved.Save(); err != nil {
		t.Fatal(err)
	}
	write(path, "new header\nrule applies here\n")
	app = open(reopen())
	i := app.reviewSearchTabIndex(path)
	if i < 0 || !app.tabs[i].pinned || !app.tabs[i].outsideChanges {
		t.Fatal("reopening did not restore the pinned reference outside the diff")
	}
	tab := &app.tabs[i]
	thread := tab.state.Comments[0]
	if thread.ID != id || thread.StartLine != 2 || thread.Drifted || len(thread.Replies) != 1 {
		t.Fatalf("reopening lost the reply or failed to move the anchor: %+v", thread)
	}
	if !app.focusSource(sourceLocation{path: name, line: 2}) || app.tab().path != path {
		t.Fatal("cannot navigate to the reference line")
	}
	app.submitCheckedReview(review.VerdictComment)
	if app.err != nil {
		t.Fatal(app.err)
	}
	select {
	case event := <-finished:
		if len(event.Files) != 1 || event.Files[0].Path != "change.txt" {
			t.Fatalf("reference was added to the reviewed diff: %+v", event.Files)
		}
	default:
		t.Fatal("review did not submit")
	}
}

func TestReviewProjectSearchUsesTheReviewedGitInput(t *testing.T) {
	root := newGitRepo(t)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(text+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("change.txt", "before")
	write("keep.txt", "needle reference")
	write("discard.txt", "needle other bridge")
	runGitIn(t, root, "add", ".")
	runGitIn(t, root, "commit", "-qm", "Base")
	write("change.txt", "needle committed")
	runGitIn(t, root, "commit", "-qam", "Change a file")
	write("change.txt", "needle indexed")
	runGitIn(t, root, "add", "change.txt")
	write("change.txt", "needle worktree bridge")
	write("untracked.txt", "needle untracked")
	write(".git/info/exclude", "ignored.txt")
	write("ignored.txt", "needle ignored")
	commit, err := gitpkg.ResolveCommit("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, text string
		source     gitpkg.ReviewSource
		hits       int
	}{
		{"worktree", "needle worktree bridge", gitpkg.ReviewSource{Scope: "all", Base: "HEAD"}, 4},
		{"index", "needle indexed", gitpkg.ReviewSource{Scope: "staged", Base: "HEAD"}, 3},
		{"commit", "needle committed", commit, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name != "worktree" {
				write("keep.txt", "needle worktree reference")
			}
			files, err := tc.source.Files()
			if err != nil {
				t.Fatal(err)
			}
			app := NewCodeReviewApp(files, tc.source.Base, AppConfig{Source: &tc.source})
			app, _ = updateApp(app, app.loadDocuments()())
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 112, Height: 28})
			patchOnly := app
			patchOnly.patch = &gitpkg.Patch{}
			if patchOnly.canProjectSearch() || slices.Contains(patchOnly.sidebarViews(), projectSearchView) {
				t.Fatal("a supplied diff should not search the surrounding checkout")
			}
			app = ctrlKey(app, 'x')
			app, cmd := pressKeyCmd(app, '/')
			app, _ = updateApp(app, browserTestMessage[projectTypes](t, cmd))
			if !app.projectSearchFocused() {
				t.Fatal("C-x / did not open review Search")
			}
			app = typeSearch(app, "needle")
			app, cmd = pressKeyCmd(app, tea.KeyEnter)
			result := browserTestMessage[projectResults](t, cmd)
			if result.status != "" || len(result.hits) != tc.hits {
				t.Fatalf("results = %+v, want %d hits", result, tc.hits)
			}
			if tc.name == "worktree" {
				app.search.includeIgnored = true
				withIgnored := browserTestMessage[projectResults](t, app.search.run(false))
				if withIgnored.status != "" || len(withIgnored.hits) != tc.hits+1 || !withIgnored.ignored[filepath.Join(root, "ignored.txt")] {
					t.Fatalf("ignored worktree search = %+v", withIgnored)
				}
				app.search.includeIgnored = false
				result = browserTestMessage[projectResults](t, app.search.run(false))
			} else if app.canToggleIgnored() {
				t.Fatal("a fixed review scope offered ignored file visibility")
			}
			app, _ = updateApp(app, result)
			if !slices.ContainsFunc(app.search.hits, func(h projectHit) bool {
				return h.path == "change.txt" && h.text == tc.text && slices.Equal(h.matches, []projectMatch{{0, 6}})
			}) {
				t.Fatalf("search did not find %q in the review revision: %+v", tc.text, result)
			}
			keep, discard := filepath.Join(root, "keep.txt"), filepath.Join(root, "discard.txt")
			if tc.name == "worktree" {
				find := func(path string) int {
					return slices.IndexFunc(app.search.hits, func(h projectHit) bool { return h.path == path })
				}
				app, _ = updateApp(app, browserTestMessage[projectPreview](t, app.previewProjectHit(find("discard.txt"))))
				app = pressKey(app, tea.KeyEnter)
				app = typeSearch(ctrlKey(app, 's'), "needle other")
				if !app.isearch.found || app.tab().path != discard {
					t.Fatal("isearch missed the displayed unpinned reference")
				}
				app = ctrlKey(app, 'g')
				app = typeSearch(ctrlKey(app, 'r'), "bridge")
				app = ctrlKey(app, 'r')
				if !app.isearch.found || app.tab().path != "change.txt" {
					t.Fatal("backward isearch did not reach the reviewed file")
				}
				app = ctrlKey(app, 's')
				if !app.isearch.found || app.tab().path != discard {
					t.Fatal("forward isearch did not return to the unpinned reference")
				}
				app = ctrlKey(app, 'r')
				app = ctrlKey(app, 'g')
				if app.tab().path != discard {
					t.Fatal("cancelling isearch did not restore the unpinned origin")
				}
				app = typeSearch(ctrlKey(app, 'r'), "bridge")
				app = ctrlKey(app, 'r')
				app = pressKey(app, tea.KeyEnter)
				if app.isearch.active || app.tab().path != "change.txt" || app.reviewSearchTabIndex(discard) < 0 {
					t.Fatal("accepting a match in another file lost the unpinned reference")
				}
				for range len(app.tabs) {
					if app.tab().path == discard {
						break
					}
					app = pressKey(app, tea.KeyTab)
				}
				if app.tab().path != discard || app.tab().pinned {
					t.Fatal("Tab did not return to the unpinned reference")
				}
				app = typeSearch(ctrlKey(app, 'r'), "bridge")
				app = ctrlKey(app, 'r')
				app = pressKey(app, tea.KeyTab)
				if app.isearch.active || app.tab().path == "change.txt" || app.reviewSearchTabIndex(discard) < 0 {
					t.Fatal("Tab from an isearch match lost the unpinned reference or failed to move")
				}
				app = pressKey(ctrlKey(app, 'x'), tea.KeyRight)
				app.previewProjectHit(find("change.txt"))
				app = pressKey(app, tea.KeyEnter)
				app = typeSearch(ctrlKey(app, 's'), "needle other")
				if app.isearch.found {
					t.Fatal("isearch searched an inactive unpinned reference")
				}
				app = ctrlKey(app, 'g')
				app.toggleProjectFilePin(keep)
				if app.tabs[app.reviewSearchTabIndex(keep)].doc != nil {
					t.Fatal("pinning eagerly loaded an unopened reference")
				}
				app = ctrlKey(app, 's')
				app, cmd = updateApp(app, tea.PasteMsg{Content: "needle reference"})
				app, _ = updateApp(app, browserTestMessage[reviewSearchFileLoaded](t, cmd))
				if !app.isearch.found || app.tab().path != keep {
					t.Fatal("isearch missed an unopened pinned reference")
				}
				app = ctrlKey(app, 'g')
				app = pressKey(ctrlKey(app, 'x'), tea.KeyRight)
			}
			index := slices.IndexFunc(app.search.hits, func(h projectHit) bool { return h.path == "keep.txt" })
			if cmd := app.previewProjectHit(index); cmd != nil {
				app, _ = updateApp(app, browserTestMessage[projectPreview](t, cmd))
			}
			if app.tab().path != keep || !app.tab().searchFile || app.tab().cursorLine != 1 {
				t.Fatalf("preview did not open reference file at the match: %q", app.tab().path)
			}
			if tc.name != "worktree" {
				if got := app.tab().doc.LineAt(1); got != "needle reference" {
					t.Fatalf("preview loaded the wrong Git input: %q", got)
				}
				t.Setenv("EDITOR", "true")
				_, cmd := updateApp(app, tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
				ready := browserTestMessage[sourceEditorReadyMsg](t, cmd)
				if ready.err != nil || ready.cleanup == nil {
					t.Fatalf("editor did not prepare a temporary source: %v", ready.err)
				}
				editorPath := ready.cmd.Args[len(ready.cmd.Args)-1]
				content, err := os.ReadFile(editorPath)
				ready.cleanup()
				if err != nil || string(content) != "needle reference\n" || within(root, editorPath) {
					t.Fatalf("editor opened %s with %q, error %v", editorPath, content, err)
				}
				if _, err := os.Stat(editorPath); !os.IsNotExist(err) {
					t.Fatalf("temporary editor file survived cleanup: %v", err)
				}
			}
			if !app.tab().pinned {
				app = pressKey(app, 'P')
			}
			app = clickMouse(app, app.contentPaneWidth()+2, app.headerHeight())
			if app.sidebarView != filesView || app.reviewSearchTabIndex(discard) < 0 {
				t.Fatal("switching to Files lost an unpinned search result")
			}
			app = pressKey(app, tea.KeyEsc)
			if app.reviewSearchTabIndex(discard) >= 0 || app.reviewSearchTabIndex(keep) < 0 ||
				app.reviewSearchTabIndex(filepath.Join(root, "change.txt")) < 0 {
				t.Fatal("closing Search did not retain exactly the pinned reference and reviewed files")
			}
		})
	}
}

func TestProjectSearchPreviewAndNavigation(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("ripgrep unavailable")
	}
	root := t.TempDir()
	for _, name := range []string{"a.go", "b.md", "c.txt", "d.go"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("first\nsecond target\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	send := func(msg tea.Msg) tea.Cmd {
		var cmd tea.Cmd
		app, cmd = updateApp(app, msg)
		return cmd
	}
	key := func(code rune) tea.Cmd { return send(tea.KeyPressMsg{Code: code}) }
	send(browserTestMessage[browserDirectoryLoaded](t, send(tea.WindowSizeMsg{Width: 104, Height: 22})))
	send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	send(browserTestMessage[projectTypes](t, key('/')))
	if app.View().Cursor == nil {
		t.Fatal("no input cursor")
	}
	paste := func(text string) { send(tea.PasteMsg{Content: text}) }
	paste("tar.et")
	key(tea.KeyTab)
	paste("**/{a,b,c}.*")
	key(tea.KeyTab)
	for _, name := range []string{"go", "md"} {
		paste(name)
		key(tea.KeyTab)
	}
	s := app.search
	if strings.Join(s.labels, ",") != "go,md" {
		t.Fatal(s.labels)
	}
	result := browserTestMessage[projectResults](t, key(tea.KeyEnter))
	if len(result.hits) != 2 {
		t.Fatalf("%+v", result)
	}
	send(browserTestMessage[projectPreview](t, send(result)))
	if app.tab().cursorLine != 2 || app.sourceJump.start != 7 || !strings.HasSuffix(app.tab().path, "a.go") {
		t.Fatal(app.sourceJump)
	}
	if body := ansi.Strip(app.projectLayout().body); !strings.Contains(body, "a.go\n  L2 second target") {
		t.Fatal(body)
	}
	send(browserTestMessage[projectPreview](t, key(tea.KeyDown)))
	if !strings.HasSuffix(app.tab().path, "b.md") {
		t.Fatal("down did not skip file heading")
	}
	send(browserTestMessage[projectPreview](t, key(tea.KeyUp)))
	if !strings.HasSuffix(app.tab().path, "a.go") {
		t.Fatal("up did not skip file heading")
	}
	left, top, _, _ := app.commentBounds()
	for row, field := range app.projectLayout().rows {
		if field == hitsField+1 {
			send(tea.MouseMotionMsg{X: left + 2, Y: top + row})
			if s.selected != 0 || !strings.HasSuffix(app.tab().path, "a.go") {
				t.Fatal("hover moved selection")
			}
			send(browserTestMessage[projectPreview](t, send(tea.MouseClickMsg{X: left + 2, Y: top + row, Button: tea.MouseLeft})))
			break
		}
	}
	if !strings.HasSuffix(app.tab().path, "b.md") || app.tab().cursorLine != 2 {
		t.Fatal(app.tab().path)
	}
	key('L')
	for _, size := range [][2]int{{104, 22}, {72, 14}, {140, 30}} {
		send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		body := ansi.Strip(app.projectLayout().body)
		if s.layout != 1 || !strings.Contains(body, "── b.md ─") || !strings.Contains(body, "L2: ") || !strings.Contains(body, "target") || s.selected != 1 {
			t.Fatal(body)
		}
	}
	left, top, _, _ = app.commentBounds()
	row := slices.Index(app.projectLayout().rows, hitsField)
	send(browserTestMessage[projectPreview](t, send(tea.MouseClickMsg{X: left + 2, Y: top + row, Button: tea.MouseLeft})))
	if !strings.HasSuffix(app.tab().path, "a.go") {
		t.Fatal("wrong match after resize")
	}
	send(tea.KeyPressMsg{Code: 'l', Mod: tea.ModShift})
	if s.layout != 0 || s.selected != 0 {
		t.Fatal("lost selection returning to Tree")
	}
	key(tea.KeyEnter)
	key(tea.KeyUp)
	if s.selected != 0 || app.tab().cursorLine != 1 {
		t.Fatal("moving in the document changed the result selection")
	}
	search := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	send(search)
	paste("target")
	send(browserTestMessage[browserSearchResult](t, send(search)))
	key(tea.KeyEnter)
	if !strings.HasSuffix(app.tab().path, "b.md") || s.selected != 0 || app.sidebarView != projectSearchView {
		t.Fatal("cross-file isearch changed the project result cursor")
	}
	send(tea.KeyPressMsg{Code: tea.KeyTab})
	if s.selected != 1 || !strings.HasSuffix(app.tab().path, "b.md") {
		t.Fatal("Tab did not follow the project cursor after isearch")
	}
	send(browserTestMessage[projectPreview](t, send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})))
	for _, msg := range []tea.KeyPressMsg{
		{Code: tea.KeyTab}, {Code: tea.KeyTab, Mod: tea.ModShift}, {Code: '}', Mod: tea.ModAlt}, {Code: '{', Mod: tea.ModAlt},
	} {
		want := 1 - s.selected
		send(browserTestMessage[projectPreview](t, send(msg)))
		if s.selected != want || app.focused != contentPane || !strings.HasSuffix(app.tab().path, s.hits[want].path) {
			t.Fatalf("%s: result %d, file %s", msg.String(), s.selected, app.tab().path)
		}
	}
	send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	key('/')
	if !app.projectSearchFocused() || s.field != queryField || s.inputs[0].Value() != "tar.et" {
		t.Fatal("C-x / did not refocus the pattern")
	}
	for _, k := range "iwrh" {
		send(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
		key(k)
	}
	if !s.includeIgnored || !app.browser.includeIgnored || !s.caseFold || s.mode != isearchRegexp || s.inputs[0].Value() != "tar.et" {
		t.Fatal("mode prefix changed query or failed to switch")
	}
	key(tea.KeyEscape)
	if app.sidebarView != filesView {
		t.Fatal("failed to return to Files")
	}
}

func TestProjectMarkdownPreview(t *testing.T) {
	root := t.TempDir()
	const link = "[Guide](https://example.org)"
	const comment = "<!-- example -->"
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("**Title**\n"+link+"\n"+comment+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 25})
	app.openProjectSearch()
	s := app.search
	start := strings.Index(link, "example")
	s.buildTree([]projectHit{
		{path: "a.md", line: 2, text: link, matches: []projectMatch{{start, start + len("example")}}},
		{path: "a.md", line: 3, text: comment, matches: []projectMatch{{5, 12}}},
	})
	s.focus(hitsField)
	app.showProjectPreview(browserTestMessage[projectPreview](t, app.previewProjectHit(0)))
	view := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	if !strings.Contains(view(), "Guide") || strings.Contains(view(), "https://") || app.tab().cursorLine != 2 {
		t.Fatalf("expected a formatted preview at the match: %s", view())
	}
	app = pressKey(app, 'u')
	if !strings.Contains(view(), link) || strings.Contains(view(), "**Title**") || app.sourceJump.target.bottom == 0 {
		t.Fatalf("expected the URL match in the selected line: %s", view())
	}
	app = pressKey(app, 'u')
	if strings.Contains(view(), "https://") || !app.projectSearchFocused() || s.field != hitsField {
		t.Fatal("toggling back should keep focus in the results")
	}
	app = pressKey(app, 'j')
	app = pressKey(app, 'u')
	if app.tab().cursorLine != 3 || !strings.Contains(view(), comment) || strings.Contains(view(), link) {
		t.Fatalf("could not inspect the match inside a hidden comment: %s", view())
	}
}

func TestProjectSearchShortcuts(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("AL"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(path, root, false, AppConfig{})
	app, _ = updateApp(app, app.loadDocuments()())
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
	send := func(code rune, mod tea.KeyMod) {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: code, Mod: mod})
	}
	s := app.search
	send('3', tea.ModAlt|tea.ModShift)
	if !app.projectSearchFocused() || s.field != queryField {
		t.Fatal("M-S-3 did not open Search")
	}
	for _, ch := range "AL" {
		app, _ = updateApp(app, tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
	if s.inputs[0].Value() != "AL" || s.layout != 0 {
		t.Fatal("plain letters should edit the query")
	}
	s.buildTree([]projectHit{{path: "a.txt"}, {path: "b.txt"}})
	send('L', tea.ModAlt)
	send('a', tea.ModAlt|tea.ModShift)
	if s.layout != 1 || !app.projectResultsPinned() || s.field != queryField || s.inputs[0].Value() != "AL" {
		t.Fatal("form shortcuts should change layout and pins without editing the query")
	}
	s.focus(hitsField)
	send('A', 0)
	send('L', 0)
	if s.layout != 0 || app.projectResultsPinned() || s.field != hitsField {
		t.Fatal("A and L should toggle pins and layout in results")
	}
	send('#', tea.ModAlt)
	if s.field != queryField {
		t.Fatal("M-# did not refocus the query")
	}
}

func TestProjectSearchWhileTyping(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("ripgrep unavailable")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("αβγδ αβγδ\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(root, root, true, AppConfig{NerdFonts: true})
	send := func(msg tea.Msg) tea.Cmd {
		var cmd tea.Cmd
		app, cmd = updateApp(app, msg)
		return cmd
	}
	send(browserTestMessage[browserDirectoryLoaded](t, send(tea.WindowSizeMsg{Width: 120, Height: 24})))
	send(tea.KeyPressMsg{Code: tea.KeyF3})
	s := app.search
	panel := app.projectLayout()
	row := slices.Index(panel.rows, layoutButton)
	line := strings.Split(panel.body, "\n")[row]
	plain := ansi.Strip(line)
	left, top, _, _ := app.commentBounds()
	for _, tc := range []struct {
		label string
		want  int
	}{{"List", 1}, {"List", 1}, {"Tree", 0}, {"M-L", 1}, {"Tree", 0}} {
		at := strings.Index(plain, tc.label)
		if at < 0 {
			t.Fatalf("layout control %q missing: %q", tc.label, plain)
		}
		x := left + paneHorizontalPadding + ansi.StringWidth(plain[:at])
		send(tea.MouseClickMsg{X: x, Y: top + row, Button: tea.MouseLeft})
		if s.layout != tc.want {
			t.Fatalf("click %s: layout %d", tc.label, s.layout)
		}
	}
	send(tea.PasteMsg{Content: "αβ"})
	if s.cancel != nil || len(s.hits) != 0 {
		t.Fatal("short pattern started search")
	}
	old := send(tea.KeyPressMsg{Code: 'γ', Text: "γ"})
	current := send(tea.KeyPressMsg{Code: 'δ', Text: "δ"})
	send(browserTestMessage[projectSearchDue](t, old))
	if s.cancel != nil {
		t.Fatal("obsolete timer started search")
	}
	send(browserTestMessage[projectResults](t, send(browserTestMessage[projectSearchDue](t, current))))
	if len(s.hits) != 1 || s.field != queryField || app.View().Cursor == nil {
		t.Fatalf("hits %v, field %d", s.hits, s.field)
	}
	if len(app.searchHistory.entries) != 0 {
		t.Fatal("live results were recorded before using them")
	}
	if excerpt := s.hits[0].excerpt(15); strings.Count(excerpt, sourceJumpColumnStyle().Bold(true).Render("αβγδ")) != 2 {
		t.Fatalf("expected both matches highlighted in %q", excerpt)
	}
	send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if len(s.hits) != 0 {
		t.Fatal("short pattern retained stale matches")
	}
	if result := browserTestMessage[projectResults](t, send(tea.KeyPressMsg{Code: tea.KeyEnter})); len(result.hits) != 1 {
		t.Fatal("manual search for two characters failed")
	}
	want := []searchhistory.Entry{{Query: "αβ", Mode: "regexp"}}
	if !slices.Equal(app.searchHistory.entries, want) {
		t.Fatalf("history = %+v, want %+v", app.searchHistory.entries, want)
	}
}

func TestProjectSearchSharesISearchHistory(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"keyboard", "mouse"} {
		t.Run(method, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "a.txt")
			if err := os.WriteFile(path, []byte("alpha\nBETA\n"), 0600); err != nil {
				t.Fatal(err)
			}
			store := &searchhistory.Store{Path: filepath.Join(t.TempDir(), "history.json"), Project: "directory:" + root}
			app := NewFileBrowser(path, root, false, AppConfig{SearchHistory: store})
			app, _ = updateApp(app, app.loadDocuments()())
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
			app = altKey(ctrlKey(app, 's'), 's')
			app = typeSearch(app, "w")
			app = typeSearch(altKey(app, 's'), "i")
			app = pressKey(typeSearch(app, "beta"), tea.KeyEnter)
			app = altKey(app, '#')
			app, cmd := pressKeyCmd(typeSearch(app, "alpha"), tea.KeyEnter)
			app, _ = updateApp(app, browserTestMessage[projectResults](t, cmd))
			app = altKey(app, '#')
			app = altKey(app, 'p')
			app = altKey(app, 'p')
			s := app.search
			if s.inputs[queryField].Value() != "beta" || s.mode != isearchWord || !s.caseFold {
				t.Fatalf("M-p did not recall the isearch pattern and options")
			}
			app = altKey(app, 'n')
			if s.inputs[queryField].Value() != "alpha" || s.mode != isearchRegexp || s.caseFold {
				t.Fatalf("M-n did not return to the newer project search")
			}
			app, cmd = updateApp(app, tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt})
			app, _ = updateApp(app, browserTestMessage[projectResults](t, cmd))
			if len(s.hits) != 1 || s.hits[0].line != 2 {
				t.Fatalf("live search for the recalled pattern = %+v", s.hits)
			}
			beta := searchhistory.Entry{Query: "beta", Mode: "word", CaseFold: true}
			alpha := searchhistory.Entry{Query: "alpha", Mode: "regexp"}
			if saved, err := store.Load(); err != nil || !slices.Equal(saved, []searchhistory.Entry{beta, alpha}) {
				t.Fatalf("history before using results = %+v, %v", saved, err)
			}
			if method == "keyboard" {
				app = pressKey(app, tea.KeyPgDown)
			} else {
				left, top, _, _ := app.commentBounds()
				row := slices.Index(app.projectLayout().rows, hitsField)
				if row < 0 {
					t.Fatal("no visible search result")
				}
				app, _ = updateApp(app, tea.MouseClickMsg{X: left + 2, Y: top + row, Button: tea.MouseLeft})
			}
			if saved, err := store.Load(); err != nil || !slices.Equal(saved, []searchhistory.Entry{alpha, beta}) {
				t.Fatalf("history after using results = %+v, %v", saved, err)
			}
			app = pressKey(app, tea.KeyEnter)
			app = altKey(ctrlKey(app, 's'), 'p')
			if s := app.isearch; !s.active || s.historyEntry(s.query) != beta {
				t.Fatalf("isearch did not recall the latest project search")
			}
			app = altKey(app, 'p')
			if s := app.isearch; s.historyEntry(s.query) != alpha {
				t.Fatalf("isearch did not recall the query entered in Project Search")
			}
		})
	}
}

func TestProjectSearchFromISearch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		editing bool
		keys    []tea.KeyPressMsg
	}{
		{"M-#", false, []tea.KeyPressMsg{{Code: '#', Mod: tea.ModAlt}}},
		{"F3", false, []tea.KeyPressMsg{{Code: tea.KeyF3}}},
		{"C-x /", false, []tea.KeyPressMsg{{Code: 'x', Mod: tea.ModCtrl}, {Code: '/', Text: "/"}}},
		{"editing", true, []tea.KeyPressMsg{{Code: '#', Mod: tea.ModAlt}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "a.txt")
			if err := os.WriteFile(path, []byte("1\nAB\nabc\n"), 0600); err != nil {
				t.Fatal(err)
			}
			app := NewFileBrowser(path, root, false, AppConfig{})
			app, _ = updateApp(app, app.loadDocuments()())
			app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
			app = typeSearch(altKey(ctrlKey(app, 's'), 's'), "w")
			app = typeSearch(altKey(app, 's'), "i")
			if tc.editing {
				app = altKey(app, 'e')
			}
			app = typeSearch(app, "ab")
			var cmd tea.Cmd
			for _, key := range tc.keys {
				app, cmd = updateApp(app, key)
			}
			s := app.search
			if app.isearch.active || !app.projectSearchFocused() || s.field != queryField || s.inputs[queryField].Value() != "ab" || s.mode != isearchWord || !s.caseFold {
				t.Fatal("project search did not inherit the active query and matching options")
			}
			result := browserTestMessage[projectResults](t, cmd)
			if len(result.hits) != 1 || result.hits[0].line != 2 {
				t.Fatalf("project search results = %+v", result.hits)
			}
		})
	}
}

func TestProjectTypeLabelsAndMenu(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	app := NewFileBrowser(root, root, true, AppConfig{NerdFonts: true})
	send := func(msg tea.Msg) { app, _ = updateApp(app, msg) }
	key := func(code rune) { send(tea.KeyPressMsg{Code: code}) }
	paste := func(text string) { send(tea.PasteMsg{Content: text}) }
	send(tea.WindowSizeMsg{Width: 120, Height: 25})
	key(tea.KeyF3)
	send(projectTypes{"go", "py", "r", "ruby", "rust"})
	key(tea.KeyTab)
	key(tea.KeyTab)
	s := app.search
	empty := app.projectLayout()
	echo := ansi.Strip(app.renderFooter())
	if !strings.Contains(echo, "Prefix + Tab") || strings.Contains(empty.body, "Prefix") {
		t.Fatal(echo, empty.body)
	}
	paste("py")
	key(tea.KeyTab)
	paste("r")
	panel := app.projectLayout()
	if !slices.Equal(panel.rows, empty.rows) || !strings.Contains(ansi.Strip(app.View().Content), "ruby") || panel.menuRect.top != panel.cursor.Y+1 {
		t.Fatal(panel.menu)
	}
	key(tea.KeyDown)
	key(tea.KeyDown)
	key(tea.KeyTab)
	panel = app.projectLayout()
	const tags = "py ruby "
	if strings.Join(s.labels, ",") != "py,ruby" || panel.menu != "" || panel.cursor.X != empty.cursor.X+ansi.StringWidth(tags) || !strings.Contains(ansi.Strip(panel.body), tags) {
		t.Fatal(s.labels, panel.body)
	}
	paste("r")
	panel = app.projectLayout()
	if strings.Contains(ansi.Strip(panel.menu), "ruby") {
		t.Fatal("selected type offered twice")
	}
	key(tea.KeyEscape)
	if app.projectLayout().menu != "" || s.inputs[2].Value() != "r" {
		t.Fatal("escape discarded input")
	}
	key(tea.KeyLeft)
	if s.labelFocus != 0 {
		t.Fatal("left skipped draft")
	}
	key(tea.KeyLeft)
	key(tea.KeyLeft)
	if s.labelFocus != 1 || app.View().Cursor != nil {
		t.Fatal("first label not focused")
	}
	key(tea.KeyRight)
	key(tea.KeyRight)
	if s.labelFocus != 0 || app.View().Cursor == nil {
		t.Fatal("input cursor not restored")
	}
	key(tea.KeyRight)
	key(tea.KeyBackspace)
	paste("ru")
	panel = app.projectLayout()
	send(tea.MouseClickMsg{X: panel.menuRect.left + 2, Y: panel.menuRect.top + 1, Button: tea.MouseLeft})
	if strings.Join(s.labels, ",") != "py,ruby,rust" {
		t.Fatal(s.labels)
	}
	send(tea.WindowSizeMsg{Width: 72, Height: 14})
	key(tea.KeyLeft)
	key(tea.KeyLeft)
	panel = app.projectLayout()
	if len(panel.labels) == 0 || panel.labels[0].index != 1 || panel.width < 1 {
		t.Fatal(panel.labels)
	}
	key(tea.KeyDelete)
	if strings.Join(s.labels, ",") != "py,rust" || s.labelFocus != 2 {
		t.Fatal(s.labels)
	}
	send(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if s.labelFocus != 0 || len(s.labels) != 1 {
		t.Fatal(s.labels)
	}
	panel = app.projectLayout()
	send(tea.MouseClickMsg{X: panel.labels[0].left, Y: panel.cursor.Y, Button: tea.MouseLeft})
	if s.labelFocus != 1 {
		t.Fatal("label click missed")
	}
	key(tea.KeyBackspace)
	if len(s.labels) != 0 || app.View().Cursor == nil {
		t.Fatal("input did not recover after last deletion")
	}
	paste("go")
	key(tea.KeyTab)
	key(tea.KeyBackspace)
	if len(s.labels) != 0 {
		t.Fatal("backspace did not remove the last type")
	}
}

func TestProjectUnknownType(t *testing.T) {
	root := t.TempDir()
	app := NewFileBrowser(root, root, true, AppConfig{})
	send := func(msg tea.Msg) { app, _ = updateApp(app, msg) }
	send(tea.WindowSizeMsg{Width: 100, Height: 22})
	send(tea.KeyPressMsg{Code: tea.KeyF3})
	send(projectTypes{"go", "py"})
	s := app.search
	s.focus(typeField)
	send(tea.PasteMsg{Content: "go"})
	send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	left, top, _, _ := app.commentBounds()
	for _, tc := range []struct {
		msg   tea.Msg
		field int
	}{
		{tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, typeField},
		{tea.KeyPressMsg{Code: tea.KeyTab}, queryField},
		{tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, globField},
		{tea.MouseClickMsg{Button: tea.MouseLeft, X: left + 6, Y: top}, queryField},
		{tea.KeyPressMsg{Code: tea.KeyEnter}, queryField},
	} {
		s.focus(typeField)
		send(tea.PasteMsg{Content: "unknown"})
		send(tc.msg)
		if s.field != tc.field || s.inputs[2].Value() != "" || !slices.Equal(s.labels, []string{"go"}) {
			t.Fatalf("%v: field %d, draft %q, labels %v", tc.msg, s.field, s.inputs[2].Value(), s.labels)
		}
	}
}

func TestProjectSearchNavigation(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 110, Height: 26})
	app.openProjectSearch()
	s := app.search
	s.inputs[0].SetValue("target")
	var hits []projectHit
	for i := range 60 {
		hits = append(hits, projectHit{path: "a.go", line: i + 1, text: "target"})
	}
	s.buildTree(hits)
	press := func(code rune, mod tea.KeyMod, field, index int) {
		t.Helper()
		msg := tea.KeyPressMsg{Code: code, Mod: mod}
		app, _ = updateApp(app, msg)
		if s.field != field || s.selected != index || s.inputs[0].Value() != "target" {
			t.Fatalf("layout %d, %s: field %d, match %d, want %d and %d", s.layout, msg.String(), s.field, s.selected, field, index)
		}
	}
	for _, layout := range []int{0, 1} {
		s.layout = layout
		press(tea.KeyDown, 0, globField, 0)
		press('n', tea.ModCtrl, typeField, 0)
		press(tea.KeyUp, 0, globField, 0)
		press('p', tea.ModCtrl, queryField, 0)
		press(tea.KeyDown, 0, globField, 0)
		press(tea.KeyDown, 0, typeField, 0)
		press(tea.KeyDown, 0, hitsField, 0)
		page := app.projectLayout().resultHeight / 2
		press('v', tea.ModCtrl, hitsField, page)
		press('u', tea.ModCtrl, hitsField, 0)
		press('d', tea.ModCtrl, hitsField, page)
		press('v', tea.ModAlt, hitsField, 0)
		press('>', 0, hitsField, len(hits)-1)
		press('<', 0, hitsField, 0)
		press('n', tea.ModCtrl, hitsField, 1)
		press('p', tea.ModCtrl, hitsField, 0)
		press('p', tea.ModCtrl, queryField, 0)
		press(tea.KeyTab, tea.ModShift, hitsField, 0)
		press('k', 0, queryField, 0)
		press(tea.KeyTab, tea.ModShift, hitsField, 0)
		press(tea.KeyUp, 0, queryField, 0)
		if app.View().Cursor == nil {
			t.Fatal("missing pattern cursor")
		}
	}
}

func TestProjectSearchRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "src")
	app := NewFileBrowser(filepath.Join(dir, "a.go"), home, false, AppConfig{})
	if app.browser.searchRoot != dir || app.browser.root.path != home {
		t.Fatal("search should stay in the opened directory without limiting Files")
	}
	if err := os.WriteFile(filepath.Join(home, ".project"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	app = NewFileBrowser(filepath.Join(dir, "a.go"), home, false, AppConfig{RootMarkers: []string{".project"}})
	if app.browser.searchRoot != home {
		t.Fatal("expected search to include the marked project at home")
	}
	if err := os.Mkdir(filepath.Join(home, ".obsidian"), 0700); err != nil {
		t.Fatal(err)
	}
	app = NewFileBrowser(filepath.Join(dir, "a.go"), home, false, AppConfig{})
	if app.browser.searchRoot != home {
		t.Fatal("expected vault-wide search")
	}
	root, _ := FindFileBrowserRoot(dir, true, nil)
	app = NewFileBrowser(dir, root, true, AppConfig{})
	if app.browser.searchRoot != dir || app.browser.root.path != dir {
		t.Fatal("opening a directory should root both Files and Search there")
	}
}

func TestProjectPanelControls(t *testing.T) {
	root := t.TempDir()
	app := NewFileBrowser(root, root, true, AppConfig{})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 72, Height: 22})
	app.openProjectSearch()
	s := app.search
	var hits []projectHit
	for i := 1; i <= 50; i++ {
		hits = append(hits, projectHit{path: "a.txt", line: i, text: "match"})
	}
	s.buildTree(hits)
	for _, layout := range []int{0, 1} {
		s.layout = layout
		s.selected = 0
		start := app.projectLayout()
		_, top, right, _ := app.commentBounds()
		app = clickMouse(app, right, top+start.thumb.track+start.resultHeight-1)
		if s.selected != 49 {
			t.Fatalf("clicking the end of the results scrollbar selected hit %d, want 49", s.selected)
		}
		end := app.projectLayout()
		if start.thumb.top <= slices.Index(start.rows, layoutButton) || end.thumb.top <= start.thumb.top {
			t.Fatalf("thumb position: %v -> %v", start.thumb, end.thumb)
		}
		frame := strings.Split(ansi.Strip(app.renderSidebarPane()), "\n")
		if !strings.Contains(strings.Join(frame, ""), "50/50") || !strings.Contains(strings.Join(frame, ""), scrollThumbGlyph) ||
			!strings.Contains(frame[len(frame)-1], "Ignored:") {
			t.Fatal(frame)
		}
	}
	panel := app.projectLayout()
	body := ansi.Strip(panel.body)
	if !strings.Contains(body, "Aa") || !strings.Contains(body, "Regexp") || strings.Contains(body, "Ignored:") || strings.Contains(panel.body, ";9m") {
		t.Fatalf("%q", panel.body)
	}
	if len(panel.controls) != 2 {
		t.Fatalf("unexpected mode controls: %+v", panel.controls)
	}
	ignoredRect := app.ignoredButtonRect()
	ld := lipgloss.LightDark(terminalIsDark)
	if !hasForeground(app.sidebarIgnoredButton(), ld(lipgloss.Color("#646464"), lipgloss.Color("#A5A5A5")), "hidden") {
		t.Fatal("hidden state did not use gray")
	}
	// The case mark, mode name, and bottom visibility control each take their own click.
	left, top, _, _ := app.commentBounds()
	for _, c := range panel.controls {
		app.projectMouse(tea.Mouse{X: left + paneHorizontalPadding + c.left, Y: top + c.row, Button: tea.MouseLeft})
	}
	app.projectMouse(tea.Mouse{X: ignoredRect.left, Y: ignoredRect.top, Button: tea.MouseLeft})
	if !hasForeground(app.sidebarIgnoredButton(), ld(lipgloss.Color("#246627"), lipgloss.Color("#82C899")), "shown") {
		t.Fatal("shown state did not use green")
	}
	if !s.caseFold || !s.includeIgnored || !app.browser.includeIgnored || s.mode != isearchLiteral || s.field != queryField {
		t.Fatalf("case %v, ignored %v, mode %v, field %v", s.caseFold, s.includeIgnored, s.mode, s.field)
	}
	// With room, the parts share one bar that reaches the pane's edge.
	// Ignoring case strikes the mark out, and the toggle keeps its width.
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 200, Height: 22})
	panel = app.projectLayout()
	row := strings.Split(panel.body, "\n")[1]
	width := max(1, app.commentPanelWidth()-4)
	if got := ansi.Strip(row); !strings.HasPrefix(got, "Mode  Aa/Fixed ") || ansi.StringWidth(got) != width {
		t.Fatalf("mode row = %q (%d wide), want the bar to fill %d", got, ansi.StringWidth(got), width)
	}
	if !strings.Contains(row, ";9m") {
		t.Fatalf("case mark not struck out: %q", row)
	}
	if now := app.ignoredButtonRect(); now.right != app.width-1 || now.right-now.left < ignoredRect.right-ignoredRect.left {
		t.Fatalf("Ignored = %+v, was %+v", now, ignoredRect)
	}
}

func TestProjectSearchBackends(t *testing.T) {
	root := t.TempDir()
	for path, text := range map[string]string{
		".config/.git/HEAD":  "visible in Files\n",
		".settings":          "visible in Files\n",
		".config/nested.txt": "visible in Files\n",
		"generated.txt":      "visible in Files\n",
		"archive.jar":        "PK\x03\x04\x00visible in Files\n",
		"invalid.dat":        "\xff\nvisible in Files\n",
		"late.dat":           strings.Repeat("x", viewTextProbeBytes) + "\n\xff\nvisible after probe\n",
		"document.pdf":       "%PDF-1.7\nvisible in Files\n",
		".ignore":            "excluded.txt\n",
		".rgignore":          "also-excluded.txt\n",
		"excluded.txt":       "ignored match\n",
		"also-excluded.txt":  "ignored match\n",
	} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"a.go", "pkg/a.go", "pkg/b.md", "pkg/sub/a.go", "pkg/a:\nfile.go"} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("first\nα A.b a.b\naXb\nxa.bx\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bin := range []string{"rg", "grep"} {
		t.Run(bin, func(t *testing.T) {
			path, err := exec.LookPath(bin)
			if err != nil {
				t.Skip(err)
			}
			dir := t.TempDir()
			if err := os.Symlink(path, filepath.Join(dir, bin)); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			s := projectSearch{root: root, labels: []string{"go"}}
			s.toggleMode("r")
			for i := range s.inputs {
				s.inputs[i] = newLineEditor("", 1024)
			}
			s.inputs[0].SetValue("a.b")
			run := func(glob string, want int) []projectHit {
				t.Helper()
				s.inputs[1].SetValue(glob)
				r := browserTestMessage[projectResults](t, s.run(false))
				if r.status != "" || len(r.hits) != want {
					t.Fatalf("%q: want %d hits, got %+v", glob, want, r)
				}
				return r.hits
			}
			hits := run("pkg/*.{md,go}", 4)
			if hits[0].line != 2 || hits[0].text != "α A.b a.b" || !slices.Equal(hits[0].matches, []projectMatch{{3, 6}, {7, 10}}) {
				t.Fatal(hits)
			}
			run("a.go", 6)
			s.mode = isearchWord
			run("pkg/**/a.go", 2)
			s.mode = isearchRegexp
			s.inputs[0].SetValue("^a.b$")
			run("pkg/a.go", 1)
			s.inputs[0].SetValue("^A")
			run("*", 0)
			s.toggleMode("i")
			run("pkg/a.go", 1)
			s.labels = nil
			s.inputs[0].SetValue("visible in Files")
			run("", 3)
			run("{*,.*}", 3)
			run(".config/*.txt", 1)
			run("", 3)
			run("*.txt", 2)
			run(".config/*.txt", 1)
			s.inputs[0].SetValue("visible after probe")
			hits = run("", 1)
			if hits[0].path != "late.dat" {
				t.Fatalf("expected a match in the file with a valid prefix, got %+v", hits)
			}
			s.inputs[0].SetValue("ignored match")
			want := 0
			if bin == "grep" {
				want = 2
			}
			run("", want)
			run("*excluded.txt", want)
			s.toggleMode("h")
			run("", 2)
			run("*excluded.txt", 2)
		})
	}
}

func TestProjectGitSearch(t *testing.T) {
	root := newGitRepo(t)
	for _, name := range []string{".config/a.go", "ignored.go", "tracked.go", "deleted.go", "new.go", "other.md", "pkg/a.go"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("target\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGitIn(t, root, "add", ".config/a.go", "tracked.go", "deleted.go", "pkg/a.go")
	archive := filepath.Join(root, "archive.jar")
	binary := []byte("target\nPK\x03\x04\x00")
	if err := os.WriteFile(archive, binary, 0600); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, root, "add", "archive.jar")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.Rename(filepath.Join(root, "pkg"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "pkg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "deleted.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored.go\ntracked.go\n.config/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{"rg", "grep"} {
		t.Run(bin, func(t *testing.T) {
			if err := os.WriteFile(archive, binary, 0600); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for _, tool := range []string{bin, "git"} {
				path, err := exec.LookPath(tool)
				if err != nil {
					t.Skip(err)
				}
				if err := os.Symlink(path, filepath.Join(dir, tool)); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", dir)
			app := NewFileBrowser(root, root, true, AppConfig{})
			app.openProjectSearch()
			s := app.search
			s.inputs[0].SetValue("target")
			check := func(want ...string) {
				t.Helper()
				r := browserTestMessage[projectResults](t, s.run(false))
				var got []string
				for _, hit := range r.hits {
					got = append(got, hit.path)
				}
				if r.status != "" || !slices.Equal(got, want) {
					t.Fatalf("want %v, got %+v", want, r)
				}
			}
			check(".config/a.go", "new.go", "other.md", "tracked.go")
			s.labels = []string{"go"}
			s.inputs[1].SetValue("*.{md,go}")
			check(".config/a.go", "new.go", "tracked.go")
			s.toggleMode("h")
			check(".config/a.go", "ignored.go", "new.go", "tracked.go")
			if bin == "rg" && !app.browser.binarySearchFiles.contains(archive) {
				t.Fatal("Project Search did not cache the unsupported file")
			}
			if err := os.WriteFile(archive, []byte("target\n"), 0600); err != nil {
				t.Fatal(err)
			}
			s.labels = nil
			s.inputs[1].SetValue("*.jar")
			check("archive.jar")
		})
	}
}

func TestProjectHitExcerpt(t *testing.T) {
	for _, tc := range []struct {
		prefix string
		width  int
		want   string
	}{
		{"\t \u3000", 6, "match…"},
		{"\t code ", 17, "code match suffix"},
		{"\t code ", 15, "…e match suffix"},
		{"code ", 12, "…match suff…"},
		{"x", 6, "xmatc…"},
		{"code ", 1, "…"},
	} {
		start := len(tc.prefix)
		hit := projectHit{text: tc.prefix + "match suffix", matches: []projectMatch{{start, start + 5}}}
		if got := ansi.Strip(hit.excerpt(tc.width)); got != tc.want {
			t.Errorf("prefix %q, width %d: got %q, want %q", tc.prefix, tc.width, got, tc.want)
		}
	}
}

func TestProjectPinGutter(t *testing.T) {
	app := AppModel{browser: &fileBrowser{}, search: &projectSearch{}}
	s := app.search
	s.root = t.TempDir()
	s.buildTree([]projectHit{{path: "src/long_filename.go", line: 1}, {path: "src/b.go", line: 2}})
	app.tabs = []FileTab{{path: filepath.Join(s.root, "src/long_filename.go"), pinned: true}}
	for _, layout := range []struct {
		name   string
		render func(int, int, func(int, string))
	}{{"Tree", app.treePage}, {"List", app.listPage}} {
		t.Run(layout.name, func(t *testing.T) {
			const width = 14
			pins := 0
			layout.render(width, 20, func(field int, line string) {
				if ansi.StringWidth(line) > width+1 {
					t.Fatalf("overflow: %q", line)
				}
				if !strings.Contains(line, "⚑") {
					return
				}
				pins++
				if field > fileHeading || s.entries[fileHeading-field].isDir || s.entries[fileHeading-field].name != "long_filename.go" ||
					ansi.StringWidth(line) != width+1 || !strings.HasSuffix(ansi.Strip(line), " ⚑") {
					t.Fatalf("misplaced pin: %q", line)
				}
			})
			if pins != 1 {
				t.Fatalf("got %d pinned rows, want 1", pins)
			}
		})
	}
}

func TestProjectListPinSpacing(t *testing.T) {
	app := AppModel{browser: &fileBrowser{}, search: &projectSearch{}}
	s := app.search
	s.root = t.TempDir()
	s.buildTree([]projectHit{{path: "path/to/file.go"}})
	for _, tc := range []struct {
		width int
		want  string
	}{
		{23, "── path/to/file.go ─── ⚐"},
		{19, "── path/to/file.go ⚐"},
		{18, "── …th/to/file.go ⚐"},
	} {
		app.listPage(tc.width, 2, func(field int, line string) {
			if field <= fileHeading {
				got := app.projectHoverLine(s.entries[fileHeading-field], line, tc.width)
				if ansi.Strip(got) != tc.want {
					t.Errorf("width %d: got %q, want %q", tc.width, ansi.Strip(got), tc.want)
				}
			}
		})
	}
}

func TestProjectListPage(t *testing.T) {
	app := AppModel{browser: &fileBrowser{}, search: &projectSearch{}}
	s := app.search
	s.root = "project"
	s.buildTree([]projectHit{
		{path: "src/a.go", line: 2, text: "one"},
		{path: "src/a.go", line: 3, text: "two"},
		{path: "src/a.go", line: 4, text: "three"},
		{path: "src/b.go", line: 7, text: "four"},
	})
	for height := 1; height <= 6; height++ {
		for i := range s.hits {
			s.selected = i
			var rows []int
			var lines []string
			app.listPage(20, height, func(field int, line string) {
				rows = append(rows, field)
				lines = append(lines, ansi.Strip(line))
			})
			if len(rows) > height || !slices.Contains(rows, hitsField+i) || rows[len(rows)-1] < hitsField {
				t.Fatalf("height %d, selection %d: %v", height, i, lines)
			}
			if height > 1 && !strings.Contains(strings.Join(lines, "\n"), s.hits[i].path) {
				t.Fatal(lines)
			}
			if height == 6 && (len(rows) != 6 || strings.Count(strings.Join(lines, "\n"), "src/a.go") != 1) {
				t.Fatal(lines)
			}
		}
	}
}

func TestProjectTreePage(t *testing.T) {
	app := AppModel{browser: &fileBrowser{}, search: &projectSearch{}}
	s := app.search
	s.root = "root"
	for i := range 10 {
		s.hits = append(s.hits, projectHit{path: "dir/long_filename.go", line: i + 1, text: "target"})
	}
	s.hits = append(s.hits, projectHit{path: "dir/b.go", line: 1, text: "other"})
	s.buildTree(s.hits)
	for _, height := range []int{1, 5, 20} {
		for selected := range s.hits {
			s.selected = selected
			var rows []int
			var lines []string
			app.treePage(10, height, func(field int, text string) {
				rows = append(rows, field)
				lines = append(lines, ansi.Strip(text))
			})
			if len(rows) > height || !slices.Contains(rows, hitsField+selected) || rows[len(rows)-1] < hitsField {
				t.Fatalf("height %d, selected %d: %v", height, selected, lines)
			}
			if height == 20 && (strings.Count(strings.ReplaceAll(strings.Join(lines, ""), " ", ""), "long_filename.go") != 1 || !strings.Contains(strings.Join(lines, "\n"), "   L10 ta…")) {
				t.Fatal(lines)
			}
		}
	}
}

func TestProjectDirectoryWidth(t *testing.T) {
	app := AppModel{browser: &fileBrowser{}, search: &projectSearch{}}
	s := app.search
	s.root = "project"
	s.buildTree([]projectHit{{path: "a.go"}, {path: "pkg/sub/deep/b.go"}, {path: "pkg/sub/test/c.go"}})
	if s.hits[0].path != "pkg/sub/deep/b.go" {
		t.Fatal("Files order lost")
	}
	for _, width := range []int{22, 9, 22} {
		var lines []string
		app.treePage(width, 20, func(field int, text string) {
			if ansi.StringWidth(text) > width {
				t.Fatal(text)
			}
			lines = append(lines, ansi.Strip(text))
		})
		body := strings.Join(lines, "\n")
		if strings.Contains(body, "pkg/sub/") != (width == 22) || strings.Contains(body, "sub/deep/") {
			t.Fatal(body)
		}
	}
	s.entries[2].collapsed = true
	s.selected = 2
	if s.movedHit(-1) != 2 {
		t.Fatal("moved into a collapsed directory")
	}
}
