package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestViewedKeepsFinalSourceRowReadable(t *testing.T) {
	t.Parallel()
	const last = "Final source fragment."
	app := setupPrivateAppWithDoc(t, strings.Repeat("Previous line\n", 40)+last)
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 54, Height: 24})
	app = pressKey(app, 'G')
	button, label := app.viewedButton()
	if label == "" {
		t.Fatal("Viewed button is missing")
	}
	rows := strings.Split(ansi.Strip(app.View().Content), "\n")
	if !strings.Contains(strings.Join(rows[:button.top], "\n"), "fragment.") {
		t.Fatalf("final fragment is not visible above Viewed: %q", rows[button.top-2:button.bottom])
	}
}

func TestViewedSurvivesResumeAndClearsOnReload(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "# Source\n")
	attachment := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(attachment, []byte("# Notes\n"), 0600); err != nil {
		t.Fatal(err)
	}
	docs, err := review.ReadAttachedDocuments([]string{attachment})
	if err != nil {
		t.Fatal(err)
	}
	app.addDocuments(docs)
	app.orderTabsByTree()
	app.fileTree.syncedTab = -1
	app.sidebarView, app.focused = filesView, commentPane
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 40})
	app, _ = updateApp(app, app.loadDocuments()())
	notePath, sourcePath := docs[0].Path(), app.filePath
	i := slices.IndexFunc(app.fileTree.rows, func(row treeRow) bool { return row.path == sourcePath })
	if i < 0 {
		t.Fatal("missing source file in Files")
	}
	left, top, _, _ := app.commentBounds()
	y := top + i - app.fileTree.viewport.YOffset()
	if strings.Count(ansi.Strip(app.fileTree.viewport.View()), "☐") != 1 {
		t.Fatal("Files should show the empty checkbox for the current row before hover")
	}
	app = hoverMouse(app, left+paneHorizontalPadding+3, y)
	if strings.Count(ansi.Strip(app.fileTree.viewport.View()), "☐") != 2 {
		t.Fatal("Files should also show the empty checkbox for the hovered row")
	}
	app = hoverMouse(app, left-1, y)
	if strings.Count(ansi.Strip(app.fileTree.viewport.View()), "☐") != 1 {
		t.Fatal("Files should hide the empty checkbox for the row the pointer left")
	}
	cursor := app.fileTree.cursor
	for _, want := range []bool{true, false} {
		app = clickMouse(app, left+paneHorizontalPadding, top+i-app.fileTree.viewport.YOffset())
		if app.isViewed(sourcePath) != want || app.tab().path != notePath || app.fileTree.cursor != cursor {
			t.Fatal("clicking the checkbox did not toggle the mark in place")
		}
		if want {
			app = hoverMouse(app, left-1, y)
			if !strings.Contains(ansi.Strip(app.fileTree.viewport.View()), "☑") {
				t.Fatal("Files hid a checked mark after the pointer left")
			}
		}
	}
	app = pressKey(app, tea.KeySpace)
	if !app.isViewed(notePath) || app.isViewed(sourcePath) {
		t.Fatalf("keyboard mark = %v, row = %+v, notice = %q", app.session.CJ.RoundState.Viewed, app.fileTree.rows[app.fileTree.cursor], app.notice.text)
	}
	app = pressKey(app, 'n')
	if app.tab().path != sourcePath {
		t.Fatalf("next unviewed selected %q", app.tab().path)
	}
	app = clickMouse(app, left+paneHorizontalPadding, top+i-app.fileTree.viewport.YOffset())
	if !app.isViewed(sourcePath) || strings.Count(ansi.Strip(app.fileTree.viewport.View()), "☑") != 2 {
		t.Fatalf("marker click did not mark the source: %v", app.session.CJ.RoundState.Viewed)
	}

	root := filepath.Dir(filepath.Dir(app.session.Dir))
	sess, err := review.OpenSession(root, app.session.Key)
	if err != nil {
		t.Fatal(err)
	}
	app.session = sess
	app, _ = updateApp(app, app.loadDocuments()())
	if !app.isViewed(notePath) || !app.isViewed(sourcePath) {
		t.Fatal("resume lost existing marks")
	}
	if err := os.WriteFile(sourcePath, []byte("# Changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reloadApp(t, &app)
	if app.isViewed(sourcePath) || !app.isViewed(notePath) {
		t.Fatalf("reload did not clear only the changed file: %v", app.session.CJ.RoundState.Viewed)
	}
	sess, err = review.OpenSession(root, app.session.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.CJ.RoundState.Viewed; len(got) != 1 || got[notePath] == "" {
		t.Fatalf("persisted marks after reload = %v", got)
	}
}

func TestViewedAlignsFormAndDocumentAttachments(t *testing.T) {
	t.Parallel()
	app, _ := formTestApp(t)
	app.addDocuments([]review.AttachedDocument{{ID: "notes", Name: "notes.md", Content: "Notes\n"}})
	app.fileTree.viewport.SetWidth(40)
	app.syncFileTree()
	tree := ansi.Strip(app.fileTree.viewport.GetContent())
	column := func(name string) int {
		t.Helper()
		for line := range strings.SplitSeq(tree, "\n") {
			if prefix, _, ok := strings.Cut(line, name); ok {
				return ansi.StringWidth(prefix)
			}
		}
		t.Fatalf("%s missing from Files: %q", name, tree)
		return -1
	}
	if form, notes := column("form.md"), column("notes.md"); form != notes {
		t.Fatalf("form starts at column %d, notes at %d: %q", form, notes, tree)
	}
}

func TestViewedUsesBothSidesOfPatch(t *testing.T) {
	t.Parallel()
	const path = "internal/pkg/test.go"
	const original = "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-old\n+new\n"
	app := patchApp(t, original)
	app.icons = icons.Nerd
	index := app.fileTree.cursor
	unchecked := app.treeRowPrefix(index)
	if !strings.HasPrefix(ansi.Strip(unchecked), icons.Nerd.Glyph(icons.Unchecked, "")) {
		t.Fatalf("current file does not use the Nerd Font checkbox: %q", unchecked)
	}
	app.toggleViewed(app.tab())
	if !app.isViewed(path) {
		t.Fatalf("mark not saved: %q", app.notice.text)
	}
	folder := icons.Nerd.Glyph(icons.FolderOpen, "")
	file := icons.Nerd.Glyph(icons.Go, "")
	checked := icons.Nerd.Glyph(icons.Checked, "")
	if ansi.StringWidth(app.treeRowPrefix(index)) != ansi.StringWidth(unchecked) {
		t.Fatal("checking the row moved the filename")
	}
	treeContent := app.fileTree.viewport.GetContent()
	tree := ansi.Strip(treeContent)
	for _, prefix := range []string{folder, " " + folder + "internal/", "  " + folder + "pkg/", checked + " " + file + "test.go"} {
		if !strings.Contains("\n"+tree, "\n"+prefix) {
			t.Fatalf("tree lacks row with prefix %q: %q", prefix, tree)
		}
	}
	for _, rendered := range []string{treeContent, app.renderTabWidth(app.tabLabels(), app.activeTab, 0)} {
		style := sourceWordStyle(t, rendered, "test.go")
		if !sameColor(style.Bg, viewedBackground(true)) || !sameColor(style.Fg, viewedForeground()) {
			t.Fatalf("viewed file colors = %v on %v, want %v on %v", style.Fg, style.Bg, viewedForeground(), viewedBackground(true))
		}
	}
	app.toggleWhitespace()
	if err := app.pruneViewed(); err != nil || !app.isViewed(path) {
		t.Fatalf("whitespace view invalidated the mark: %v", err)
	}
	changedPatch, err := gitpkg.ParsePatch(strings.NewReader(strings.Replace(original, "-old", "-different", 1)))
	if err != nil {
		t.Fatal(err)
	}
	next := NewCodeReviewApp(changedPatch.Changes(), "", AppConfig{Session: app.session, Patch: changedPatch})
	next, _ = updateApp(next, next.loadDocuments()())
	if next.err != nil || next.isViewed(path) {
		t.Fatalf("changing the old side did not clear the mark: %v", next.err)
	}
}

func TestViewedButtonFocusAndOpenThreads(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "Last line")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app = pressKey(app, tea.KeyEnd)
	app = pressKey(app, tea.KeyDown)
	if !app.viewedFocused {
		t.Fatal("down from the last line did not focus Viewed")
	}
	if got := ansi.Strip(app.renderFooter()); !strings.Contains(got, "SPC mark as viewed") {
		t.Fatalf("missing Viewed shortcut: %q", got)
	}
	_, layout := app.renderReviewScreen()
	for _, region := range layout.footerKeys {
		if region.key.Code == tea.KeySpace {
			x, y := region.rect.left, region.rect.top
			app = applyActionFlashInput(app, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			assertActionFlashCell(t, app, x, y)
			break
		}
	}
	path := app.tab().path
	if !app.isViewed(path) {
		t.Fatal("clicking the Space guide did not mark the file Viewed")
	}
	if got := ansi.Strip(app.renderFooter()); !strings.Contains(got, "SPC mark as unviewed") {
		t.Fatalf("missing Unviewed shortcut: %q", got)
	}
	app = pressKey(app, tea.KeyUp)
	if app.viewedFocused || app.tab().cursorLine != 1 {
		t.Fatal("Up did not return focus to the last source line")
	}
	app.tab().state.Comments = []review.Comment{{ID: "new-thread", Body: "Question", StartLine: 1}}
	app.persist()
	if app.err != nil || app.isViewed(path) {
		t.Fatalf("new thread kept mark: %v", app.err)
	}
	button, label := app.viewedButton()
	if !strings.Contains(ansi.Strip(label), "☐ Viewed") {
		t.Fatalf("missing fixed Viewed button: %q", label)
	}
	app = clickMouse(app, button.left, button.top)
	if app.isViewed(path) || !strings.Contains(app.notice.text, "open threads") {
		t.Fatal("Viewed did not block an unresolved thread")
	}
	app.toggleResolve("new-thread")
	button, _ = app.viewedButton()
	app = clickMouse(app, button.left, button.top)
	if !app.isViewed(path) {
		t.Fatal("resolved thread prevented marking Viewed")
	}
	app.toggleResolve("new-thread")
	if app.isViewed(path) {
		t.Fatal("reopening a thread kept the mark")
	}
}

func TestViewedFilesAreSkippedByReviewNavigation(t *testing.T) {
	t.Parallel()
	var diff strings.Builder
	for _, name := range []string{"first.txt", "middle.txt", "last.txt"} {
		diff.WriteString("diff --git a/" + name + " b/" + name + "\n--- a/" + name + "\n+++ b/" + name + "\n@@ -1 +1 @@\n-old\n+new\n")
	}
	app := patchApp(t, diff.String())
	for i := range app.tabs {
		app.tabs[i].state.Comments = []review.Comment{{ID: app.tabs[i].path, StartLine: 1, Body: "Done", Resolved: true}}
	}
	app.persist()
	index := slices.IndexFunc(app.tabs, func(tab FileTab) bool { return tab.path == "last.txt" })
	app.toggleViewed(&app.tabs[index])
	app.selectTab(0)
	if !app.jumpToComment(1, true) || app.tab().path == "last.txt" {
		t.Fatal("comment navigation entered a viewed file")
	}
	app.selectTab(0)
	for range 4 {
		if app.jumpToChange(1) && app.tab().path == "last.txt" {
			t.Fatal("change navigation entered a viewed file")
		}
	}
	app.selectTab(index)
	if app.tab().path != "last.txt" {
		t.Fatal("explicit tab navigation could not open a viewed file")
	}
	app.selectTab(0)
	app.icons = icons.Nerd
	button, _ := app.viewedButton()
	app = clickMouse(app, button.left, button.top)
	if !app.isViewed("first.txt") || app.tab().path != "first.txt" || app.checkboxFollowup == nil {
		t.Fatal("marking from content did not wait on the checked file")
	}
	_, label := app.viewedButton()
	if !strings.Contains(ansi.Strip(label), icons.Nerd.Glyph(icons.Checked, "")+"Viewed") ||
		!sameColor(sourceWordStyle(t, label, "Viewed").Fg, viewedColor()) {
		t.Fatalf("marked button is not blue with the Nerd Font checkbox: %q", label)
	}
	advance := app.checkboxFollowup
	app = clickMouse(app, button.left, button.top)
	app, _ = updateApp(app, advance)
	if app.isViewed("first.txt") || app.tab().path != "first.txt" {
		t.Fatal("unchecking before the advance should cancel it")
	}
	app = clickMouse(app, button.left, button.top)
	app, _ = updateApp(app, app.checkboxFollowup)
	if !app.isViewed("first.txt") || app.tab().path != "middle.txt" {
		t.Fatalf("marking from content did not advance to the next unviewed file: %q", app.tab().path)
	}
	app.selectTab(0)
	button, _ = app.viewedButton()
	app = clickMouse(app, button.left, button.top)
	if app.isViewed("first.txt") || app.tab().path != "first.txt" {
		t.Fatal("unchecking from content should stay on that file")
	}
	if !app.focusViewedButton() {
		t.Fatal("could not focus Viewed")
	}
	app = pressKey(app, tea.KeyEnter)
	if app.checkboxFollowup == nil || app.tab().path != "first.txt" {
		t.Fatal("keyboard activation skipped the checked button")
	}
	app, _ = updateApp(app, app.checkboxFollowup)
	if !app.isViewed("first.txt") || app.tab().path != "middle.txt" {
		t.Fatal("keyboard activation did not advance to the next unviewed file")
	}
}

func TestFileTreeReviewKeysMatchContentNavigation(t *testing.T) {
	t.Parallel()
	var diff strings.Builder
	for _, path := range []string{"first.txt", "middle.txt", "last.txt"} {
		diff.WriteString("diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-old\n+new\n")
	}
	setup := func(t *testing.T) AppModel {
		t.Helper()
		app := patchApp(t, diff.String())
		for i := range app.tabs {
			path := app.tabs[i].path
			app.tabs[i].state.Comments = []review.Comment{
				{ID: path + "-first", StartLine: 1, Body: "First", Resolved: true},
				{ID: path + "-next", StartLine: 1, Body: "Next"},
			}
		}
		app.persist()
		app.selectComment(1, app.reviewTargets(1)[0])
		return app
	}
	for _, key := range "nN" {
		t.Run(string(key), func(t *testing.T) {
			content := pressKey(setup(t), key)
			files := setup(t)
			files.focused, files.sidebarView = commentPane, filesView
			files = pressKey(files, key)
			got, want := files.tab(), content.tab()
			if got.path != want.path || got.cursorLine != want.cursorLine || got.cursorSide != want.cursorSide ||
				got.cursorOnAnnotation != want.cursorOnAnnotation || got.cursorAnnoIdx != want.cursorAnnoIdx || files.modal != content.modal {
				t.Fatalf("Files and content navigated to different positions")
			}
			if !files.fileTreeFocused() {
				t.Fatal("navigation moved focus out of Files")
			}
		})
	}
	t.Run("submit", func(t *testing.T) {
		app := setup(t)
		last := len(app.tabs) - 1
		app.selectComment(last, app.reviewTargets(last)[1])
		app.focused, app.sidebarView = commentPane, filesView
		app = pressKey(app, 'q')
		if app.modal != finishModal {
			t.Fatal("q did not open Submit from the file tree")
		}
		app = pressKey(app, '[')
		if app.modal != noModal || !app.fileTreeFocused() || app.activeTab != last || app.tab().cursorAnnoIdx != 1 {
			t.Fatal("returning from Submit did not restore the last item and Files focus")
		}
	})
}

func TestGitHubViewedKeepsOpenThreads(t *testing.T) {
	t.Parallel()
	const path = "note.txt"
	app := patchApp(t, "diff --git a/note.txt b/note.txt\n--- a/note.txt\n+++ b/note.txt\n@@ -1 +1 @@\n-old\n+new\n")
	snapshot := github.Snapshot{
		Version: github.Version{BaseRefOID: "base", HeadRefOID: "head"},
		Viewed:  map[string]bool{path: true},
	}
	if err := app.session.Update(func(s *review.Session) error {
		s.CJ.GitHub = &snapshot
		s.CJ.RoundState.Viewed = map[string]string{path: snapshot.ViewedRevision()}
		s.SetFileComments(path, "", []review.Comment{{ID: "github-1", GitHubID: 1, StartLine: 1, Body: "Open thread"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.restoreRound(); err != nil {
		t.Fatal(err)
	}
	tab := app.tab()
	if tab.path != path || !app.isViewed(path) {
		t.Fatalf("imported Viewed mark was lost: %v", app.session.CJ.RoundState.Viewed)
	}
	for _, want := range []bool{false, true} {
		app.toggleViewed(tab)
		if app.isViewed(path) != want {
			t.Fatalf("Viewed after toggle = %t, want %t", app.isViewed(path), want)
		}
	}
}
