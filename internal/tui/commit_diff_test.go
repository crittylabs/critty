package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/review"
)

func TestCommitShortcutsWithoutRange(t *testing.T) {
	for _, app := range []AppModel{
		NewCodeReviewApp(nil, "", AppConfig{ReadOnly: true}),
		setupPrivateAppWithDoc(t, "Example\n"),
	} {
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 25})
		for _, shortcut := range []rune{'C', 'c'} {
			next := pressKey(app, shortcut)
			if next.modal != noModal || next.focused != app.focused || !next.notice.warning ||
				!strings.Contains(ansi.Strip(next.View().Content), "Commit selection requires a Git range with commits.") {
				t.Fatalf("%c in view with %d tabs: modal %v, focus %v, notice %+v\n%s",
					shortcut, len(app.tabs), next.modal, next.focused, next.notice, ansi.Strip(next.renderFooter()))
			}
		}
	}
}

func TestMouseResizesCommitPanelWithoutCrowdingFile(t *testing.T) {
	dir := newGitRepo(t)
	runGitIn(t, dir, "commit", "--allow-empty", "-qm", "Base")
	for _, content := range []string{"first\n", "second\n"} {
		if err := os.WriteFile("note.txt", []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		runGitIn(t, dir, "add", "note.txt")
		runGitIn(t, dir, "commit", "-qm", "Update note", "-m", strings.Repeat("Commit detail.\n", 20))
	}
	source, err := gitpkg.ResolveRange("HEAD~2..HEAD")
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(nil, source.Base, AppConfig{Source: &source, ReadOnly: true})
	const rows = 32
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: rows})
	app, _ = updateApp(app, app.selectCommit(0)())
	originalRows, originalFocus := app.visibleCommitRows(), app.focused
	app.focused = commitPane
	width := app.commentPanelWidth()
	app = pressKey(pressKey(ctrlKey(app, 'x'), 'w'), 'h')
	app = ctrlKey(pressKey(app, 'j'), 'n')
	if screen := ansi.Strip(app.View().Content); !strings.Contains(screen, "╰╌╌") || strings.Contains(screen, "┆") {
		t.Fatal("only the Commit bottom border should be dashed")
	}
	if app.visibleCommitRows() != originalRows+2 || app.commentPanelWidth() != width {
		t.Fatal("resizing Commit should only move its bottom border")
	}
	app = ctrlKey(pressKey(app, 'k'), 'p')
	app = pressKey(app, tea.KeyDown)
	if app.visibleCommitRows() != originalRows+1 {
		t.Fatal("unexpected Commit height after k, C-p and Down")
	}
	app = ctrlKey(app, 'g')
	if app.visibleCommitRows() != originalRows || app.paneSizes.commitRows != 0 {
		t.Fatal("cancel did not restore automatic Commit height")
	}
	app.focused = originalFocus
	y := app.headerHeight() - 1
	app = clickMouse(app, app.width-1, y-1)
	if got, want := app.comparison.offset, len(app.messageRows())-originalRows; got != want || want <= 0 {
		t.Fatalf("commit scrollbar offset = %d, want %d", got, want)
	}
	x := app.width / 2
	app = pressMouse(app, x, y)
	app = dragPaneTo(t, app, x, y+4)
	if screen := ansi.Strip(app.View().Content); !strings.Contains(screen, "╰╌╌") || strings.Contains(screen, "┆") {
		t.Fatal("only the dragged Commit border should be dashed")
	}
	if got := app.visibleCommitRows(); got != originalRows+4 {
		t.Fatalf("drag grew Commit to %d rows, want %d", got, originalRows+4)
	}
	app = dragPaneTo(t, app, x, 0)
	if got := app.visibleCommitRows(); got != minCommitRows {
		t.Fatalf("drag shrank Commit to %d rows, want %d", got, minCommitRows)
	}
	app = dragPaneTo(t, app, x, rows-1)
	if got := app.contentViewport.Height(); got != minFilePaneRows || app.commentViewport.Height() != got || lipgloss.Height(app.View().Content) != rows {
		t.Fatalf("maximized Commit left file height %d, sidebar height %d, and screen height %d",
			got, app.commentViewport.Height(), lipgloss.Height(app.View().Content))
	}
	app = releaseMouse(app, x, y+4)
	app, _ = updateApp(app, app.selectCommit(1)())
	if got := app.visibleCommitRows(); got != originalRows+4 || app.focused != originalFocus {
		t.Fatalf("changed commit with %d rows and focus %v, want %d rows and focus %v", got, app.focused, originalRows+4, originalFocus)
	}
}

func TestStepCommitFromRange(t *testing.T) {
	dir := newGitRepo(t)
	for _, subject := range []string{"Base", "Oldest", "Older", "Newer", "Newest"} {
		runGitIn(t, dir, "commit", "--allow-empty", "-qm", subject)
	}
	source, err := gitpkg.ResolveRange("HEAD~4...HEAD")
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(nil, source.Base, AppConfig{Source: &source, ReadOnly: true})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	for _, tc := range []struct {
		key    rune
		want   int
		notice string
	}{
		{'n', 3, "No older commit in this range."},
		{'p', 0, "No newer commit in this range."},
	} {
		app, _ = updateApp(app, app.selectCommitSpan(commitSpan{1, 2})())
		if app.focused != commitPane {
			app = pressKey(app, 'c')
		}
		key := tea.KeyPressMsg{Code: tc.key, Mod: tea.ModAlt}
		var cmd tea.Cmd
		app, cmd = updateApp(app, key)
		if cmd == nil {
			t.Fatalf("Alt+%c did not start a commit load", tc.key)
		}
		app, _ = updateApp(app, cmd())
		if app.comparison.commitSpan != singleCommit(tc.want) || app.focused != commitPane || app.source.Head != app.comparison.commits[tc.want].ID {
			t.Fatalf("Alt+%c: got span %+v, focus %v and head %s", tc.key, app.comparison.commitSpan, app.focused, app.source.Head)
		}
		synctest.Test(t, func(t *testing.T) {
			blocked, cmd := updateApp(app, key)
			if blocked.comparison.commitSpan != app.comparison.commitSpan || blocked.commitRequest != nil ||
				!blocked.notice.warning || blocked.notice.text != tc.notice {
				t.Fatalf("Alt+%c at the end of the list: got span %+v and notice %+v", tc.key, blocked.comparison.commitSpan, blocked.notice)
			}
			if !slices.Contains(rawMessages(cmd), "\a") {
				t.Fatalf("Alt+%c at the end of the list did not ring the bell", tc.key)
			}
		})
	}
}

func TestCommitComparisonWithNoNetChanges(t *testing.T) {
	dir := newGitRepo(t)
	runGitIn(t, dir, "commit", "--allow-empty", "-qm", "Base")
	if err := os.WriteFile("temporary.txt", []byte("intermediate content\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "temporary.txt")
	runGitIn(t, dir, "commit", "-qm", "Introduce file", "-m", strings.Repeat("Details about the change.\n", 14)+"Last detail.")
	runGitIn(t, dir, "rm", "-q", "temporary.txt")
	runGitIn(t, dir, "commit", "-qm", "Remove file")
	runGitIn(t, dir, "commit", "--allow-empty", "-qm", "Record decision")
	source, err := gitpkg.ResolveRange("HEAD~3...HEAD")
	if err != nil {
		t.Fatal(err)
	}
	app := NewCodeReviewApp(nil, source.Base, AppConfig{Source: &source, ReadOnly: true})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app = pressKey(app, 'D')
	if app.modal != diffScopeModal || strings.Join(app.diffScopes(), ",") != "all,commit" {
		t.Fatal("range menu missing on empty diff")
	}
	app = pressKey(app, 'r')
	if app.modal != diffScopeModal {
		t.Fatal("unavailable round shortcut changed the view")
	}
	app = pressKey(app, 'c')
	if app.modal != commitPickerModal || app.pickerCount() != 3 {
		t.Fatal("commit menu did not open")
	}
	app = pressKey(app, tea.KeyEsc)
	if app.scopeName() != "all" || app.commitButton() != "" {
		t.Fatal("cancel changed the comparison")
	}
	hint := pressKey(app, 'c')
	if hint.modal != noModal || !hint.notice.warning || !strings.Contains(ansi.Strip(hint.View().Content), "Press C to choose a commit") {
		t.Fatal("c did not explain how to open the Commit panel")
	}
	app = pressKey(app, 'C')
	choose := func() {
		t.Helper()
		_, cmd := app.handleKeyPress(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd == nil {
			t.Fatal("no commit load")
		}
		app, _ = updateApp(app, cmd())
		if app.err != nil || !app.comparison.active() {
			t.Fatalf("opening commit: %v, %s", app.err, app.notice.text)
		}
		if app.focused != commitPane {
			t.Fatal("confirming the picker did not focus the Commit panel")
		}
	}
	choose()
	screen := func() string { return ansi.Strip(app.View().Content) }
	if !strings.Contains(screen(), "Record decision") || !strings.Contains(screen(), "This commit has no file changes.") {
		t.Fatal(screen())
	}
	for _, field := range []string{"commit " + source.Head, "author: ", "date:   "} {
		if !strings.Contains(screen(), field) {
			t.Fatalf("missing %q in:\n%s", field, screen())
		}
	}
	for _, width := range []int{90, 28} {
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: width, Height: 32})
		panel := app.commitPanel()
		button, ok := buttonRect(panel, strings.Count(app.renderReviewBar(), "\n")+1, codeCopyButtonLabel(app.icons))
		if !ok {
			t.Fatalf("missing copy control at width %d: %s", width, panel)
		}
		app = clickMouse(app, button.left, button.top)
		if app.focused != commitPane || app.killRing.current() != source.Head {
			t.Fatalf("copy button did not copy full SHA at width %d", width)
		}
		app = pressKey(app, tea.KeyEsc)
	}
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 25})
	app = pressKey(app, 'c')
	move := func(code rune, mod tea.KeyMod) tea.Cmd {
		t.Helper()
		_, cmd := app.handleKeyPress(tea.KeyPressMsg{Code: code, Mod: mod})
		return cmd
	}
	move(tea.KeyTab, tea.ModShift)
	if app.commitRequest != nil || app.notice.text != "No newer commit in this range." {
		t.Fatal("stepping before the first commit did not report the boundary")
	}
	first := move('n', tea.ModAlt)
	last := move(tea.KeyRight, tea.ModAlt)
	if first == nil || last == nil {
		t.Fatal("consecutive keys did not start both loads")
	}
	pending := app.commitRequest
	move(tea.KeyTab, 0)
	if app.commitRequest != pending || app.notice.text != "No older commit in this range." {
		t.Fatal("stepping past the list changed the pending load or missed the warning")
	}
	app, _ = updateApp(app, last())
	app, _ = updateApp(app, first())
	if app.comparison.index != 2 || app.focused != commitPane || app.notice.text != "No older commit in this range." {
		t.Fatal("commit load lost the target, focus, or boundary warning")
	}
	back := move('p', tea.ModAlt)
	if back == nil {
		t.Fatal("Alt+p did not select previous commit")
	}
	app, _ = updateApp(app, back())
	back = move(tea.KeyTab, tea.ModShift)
	if back == nil {
		t.Fatal("Shift+Tab did not select previous commit")
	}
	app, _ = updateApp(app, back())
	if app.comparison.index != 0 || app.focused != commitPane {
		t.Fatal("lost focus returning to empty commit")
	}
	app = pressKey(app, tea.KeyEsc)
	var layout renderedScreenLayout
	app.layoutDiffControls(app.renderReviewBar(), &layout)
	if layout.rect(buttonCommit).left != layout.rect(buttonScope).right || layout.rect(buttonCommit).left >= layout.rect(buttonCommit).right {
		t.Fatal("commit selector missing beside scope")
	}
	app = clickMouse(app, layout.rect(buttonCommit).left, layout.rect(buttonCommit).top)
	app = pressKey(pressKey(pressKey(app, tea.KeySpace), tea.KeyEnd), tea.KeySpace)
	choose()
	if len(app.tabs) != 1 || app.tab().path != "temporary.txt" || app.tab().isDeleted || !strings.Contains(screen(), "intermediate content") {
		t.Fatal(screen())
	}
	app = pressKey(app, tea.KeyEnd)
	if app.focused != commitPane || !strings.Contains(screen(), "Last detail.") || app.contentViewport.YOffset() != 0 {
		t.Fatal(screen())
	}
	app = pressKey(app, tea.KeyHome)
	app = pressKey(app, 'c')
	if app.focused != contentPane || app.comparison.offset != 0 {
		t.Fatal("did not restore diff focus and message position")
	}
	app = pressKey(pressKey(app, 'C'), tea.KeyEsc)
	if app.focused != contentPane {
		t.Fatal("canceling the picker changed focus")
	}
	app = pressKey(pressKey(app, 'C'), tea.KeyEnter)
	if app.focused != commitPane || app.commitRequest != nil {
		t.Fatal("confirming the current commit should focus the panel without reloading")
	}
	app = pressKey(app, 'c')
	app = wheelMouse(app, 5, app.headerHeight()-1, tea.MouseWheelDown)
	if app.comparison.offset == 0 || app.contentViewport.YOffset() != 0 {
		t.Fatal("wheel did not scroll just the message")
	}
	for range 20 {
		app = pressAltKey(app, tea.KeyDown)
	}
	if !strings.Contains(screen(), "Last detail.") {
		t.Fatal(screen())
	}
	app = pressKey(app, 'C')
	app = pressKey(pressKey(pressKey(app, tea.KeySpace), tea.KeyUp), tea.KeySpace)
	choose()
	if !app.tab().isDeleted || !strings.Contains(screen(), "Remove file") {
		t.Fatal(screen())
	}
	app = pressKey(pressKey(app, 'D'), 'a')
	if app.comparison.active() || len(app.tabs) != 0 || !strings.Contains(screen(), "No changes remain") {
		t.Fatal(screen())
	}
	app, _ = updateApp(app, app.selectCommitSpan(commitSpan{0, 2})())
	app = pressKey(app, 'c')
	log := app.comparison.log
	if len(log.starts) != 3 || !strings.Contains(screen(), "«Record decision» - «Introduce file»") || len(app.tabs) != 0 {
		t.Fatal(screen())
	}
	app = pressKey(app, 'n')
	if app.comparison.cursor != log.starts[1] {
		t.Fatal("next commit header")
	}
	app = pressKey(app, 'Y')
	if app.killRing.current() != app.comparison.commits[1].ID {
		t.Fatal("copied another commit's SHA")
	}
	app = pressKey(app, 'N')
	if app.comparison.cursor != 0 {
		t.Fatal("previous commit header")
	}
	app = pressKey(app, '/')
	app, _ = updateApp(app, tea.PasteMsg{Content: "Last detail"})
	if !app.isearch.found || app.comparison.cursor < log.starts[2] || !strings.Contains(screen(), "I-search") {
		t.Fatal(screen())
	}
	if !strings.Contains(screen(), "I-search in Commit:") {
		t.Fatal("commit search did not identify its pane")
	}
	app = pressKey(app, tea.KeyEnter)
	app = pressKey(app, 'v')
	app = pressKey(app, 'Y')
	if app.killRing.current() != "Last detail." {
		t.Fatalf("selected text: %q", app.killRing.current())
	}
	app = pressKey(app, tea.KeyHome)
	app = pressKey(app, '/')
	app, _ = updateApp(app, tea.PasteMsg{Content: "Remove file"})
	app = pressKey(app, tea.KeyEsc)
	if app.comparison.cursor != 0 || app.comparison.offset != 0 {
		t.Fatal("search cancel lost origin")
	}
	hdr, _ := app.renderFileHeader()
	y := strings.Count(hdr, "\n") + 1 + 1 + 4
	app = pressMouse(app, 2, y)
	app = moveMouse(app, 8, y)
	app = releaseMouse(app, 8, y)
	app = pressKey(app, 'Y')
	if app.killRing.current() != "Record" {
		t.Fatalf("dragged text: %q", app.killRing.current())
	}
	// The metadata border occupies the gutter. Message text begins after it.
	plainRows := strings.Split(ansi.Strip(app.commitPanel()), "\n")
	if !strings.HasPrefix(plainRows[1], "│╭") || !strings.HasPrefix(plainRows[5], "│ Record decision") {
		t.Fatal(plainRows[:6])
	}
	app = pressMouse(app, 1, y-1)
	app = moveMouse(app, 1, y)
	app = releaseMouse(app, 1, y)
	plainRows = strings.Split(ansi.Strip(app.commitPanel()), "\n")
	if !strings.HasPrefix(plainRows[4], "│┃") || !strings.HasPrefix(plainRows[5], "│┃Record decision") {
		t.Fatal(plainRows[4:6])
	}
	app = pressKey(app, 'Y')
	if app.killRing.current() != "\nRecord decision" {
		t.Fatalf("gutter copied decoration: %q", app.killRing.current())
	}
	for _, tc := range []struct{ height, cap int }{{25, 15}, {80, 20}} {
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: tc.height})
		panel := ansi.Strip(app.commitPanel())
		if got := strings.Count(panel, "\n") + 1; got != tc.cap {
			t.Fatalf("height %d: got %d want %d", tc.height, got, tc.cap)
		}
		hasThumb := false
		for row := range strings.SplitSeq(panel, "\n") {
			hasThumb = hasThumb || strings.HasSuffix(row, scrollThumbGlyph)
		}
		if !hasThumb {
			t.Fatalf("height %d: missing commit scrollbar", tc.height)
		}
	}
	// Even when the entire log fits, jumping pins the SHA row to the top.
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 240})
	for _, jump := range []struct {
		key   rune
		entry int
	}{{'n', 1}, {'n', 2}, {'N', 1}, {'N', 0}} {
		app = pressKey(app, jump.key)
		rows := strings.Split(ansi.Strip(app.commitPanel()), "\n")
		for _, row := range rows {
			if strings.HasSuffix(row, scrollThumbGlyph) {
				t.Fatal("commit scrollbar remains after resizing to fit the log")
			}
		}
		if !strings.Contains(rows[1], "commit "+app.comparison.commits[jump.entry].ID) {
			t.Fatalf("%c did not pin entry %d: %s", jump.key, jump.entry, rows[1])
		}
	}
	// Follow a historical file that cancels out of the combined diff.
	app = pressKey(app, tea.KeyEnd)
	statRow := app.comparison.cursor
	statFrame := strings.Join(log.rows[statRow-1:statRow+2], "\n")
	if got := ansi.Strip(statFrame); !strings.HasPrefix(got, " ╭──‹ stat ›") || !strings.Contains(got, "\n │temporary.txt (A +1)") || !strings.Contains(got, "│\n ╰") {
		t.Fatal(got)
	}
	if got := log.layout.textSpans[statRow].text; got != "temporary.txt (A +1)" {
		t.Fatalf("added file stats: %q", got)
	}
	open := move('o', tea.ModAlt)
	if open == nil {
		t.Fatal("missing individual comparison for historical file")
	}
	app, _ = updateApp(app, open())
	if app.focused != contentPane || app.comparison.commitSpan != singleCommit(2) || app.tab().path != "temporary.txt" {
		t.Fatal(screen())
	}
	app = ctrlKey(ctrlKey(app, 's'), 's')
	if app.isearch.query != "Remove file" {
		t.Fatalf("the new comparison recalled %q, want the previous commit search", app.isearch.query)
	}
	app = ctrlKey(app, 'g')
	app = pressKey(app, 'c')
	app = pressKey(app, tea.KeyEnd)
	row := app.comparison.cursor
	link := app.comparison.log.files[row]
	start, _ := app.commitViewport()
	hdr, _ = app.renderFileHeader()
	y = strings.Count(hdr, "\n") + 2 + row - start
	app = clickMouse(app, link.right+1, y)
	if app.focused != commitPane {
		t.Fatal("statistics followed as a link")
	}
	app = pressMouse(app, link.left+1, y)
	app = moveMouse(app, link.right, y)
	app = releaseMouse(app, link.right, y)
	if app.focused != commitPane || !app.comparison.selection.hasText() {
		t.Fatal("drag opened file")
	}
	app = clickMouse(app, link.left+1, y)
	if app.focused != contentPane {
		t.Fatal("click did not focus file")
	}
	app = pressKey(app, 'c')
	app = pressKey(app, 'o')
	if app.focused != contentPane {
		t.Fatal("o did not focus file")
	}
	app.leaveCommit()
	history := app.searchHistory.entries
	if len(history) != 2 || history[0].Query != "Last detail" || history[1].Query != "Remove file" {
		t.Fatalf("the review did not retain its commit search: %+v", history)
	}
	reverse, err := gitpkg.ResolveRange("HEAD..HEAD~3")
	if err != nil {
		t.Fatal(err)
	}
	for _, single := range []gitpkg.ReviewSource{reverse, {Scope: "range", Range: "HEAD"}, {Scope: "staged"}, {Scope: "unstaged"}, {Scope: "all"}} {
		onlyAll := NewCodeReviewApp(nil, single.Base, AppConfig{Source: &single})
		if onlyAll.scopeButton() != "" || onlyAll.pickerCount() != 1 {
			t.Fatalf("offered scope menu for %+v", single)
		}
	}
}

func TestCommitThreadsRoundTrip(t *testing.T) {
	dir := newGitRepo(t)
	runGitIn(t, dir, "commit", "--allow-empty", "-qm", "Base")
	if err := os.WriteFile("note.txt", []byte("keep\nhistorical line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, dir, "add", "note.txt")
	runGitIn(t, dir, "commit", "-qm", "Add note")
	runGitIn(t, dir, "rm", "-q", "note.txt")
	runGitIn(t, dir, "commit", "-qm", "Remove note")
	source, err := gitpkg.ResolveRange("HEAD~2..HEAD")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := review.OpenSession(t.TempDir(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	makeApp := func() AppModel {
		m := NewCodeReviewApp(nil, source.Base, AppConfig{Source: &source, Session: sess, Author: "Reviewer"})
		m, _ = updateApp(m, m.loadDocuments()())
		m, _ = updateApp(m, tea.WindowSizeMsg{Width: 100, Height: 32})
		return m
	}
	app := makeApp()
	selectCommit := func(i int) {
		t.Helper()
		cmd := app.selectCommit(i)
		app, _ = updateApp(app, cmd())
		if app.err != nil || !app.comparison.active() {
			t.Fatalf("commit view: %v", app.err)
		}
	}
	selectCommit(1)
	sha := app.source.Head
	app.tab().cursorLine = 2
	app.openLineComment()
	editorMessage(&app, tea.PasteMsg{Content: "Explain this line."})
	editorMessage(&app, editorDraftTick(app.draftSaveAt))
	restarted := NewCodeReviewApp(nil, source.Base, AppConfig{Source: &source, Session: sess, Author: "Reviewer"})
	model, loadDraft := restarted.updateMessage(restarted.loadDocuments()())
	if loadDraft == nil {
		t.Fatal("no pending commit draft")
	}
	app, _ = updateApp(model.(AppModel), loadDraft())
	if app.modal != commentModal || app.source.Head != sha || app.modalTextarea.Value() != "Explain this line." {
		t.Fatalf("failed to resume commit draft: %v", app.notice.text)
	}
	app.modalSubmit()
	thread := app.tab().state.Comments[0]
	if thread.CommitSHA != sha || thread.Anchor != "historical line" || thread.StartLine != 2 || thread.Author != "Reviewer" {
		t.Fatalf("pinned thread: %+v", thread)
	}
	selectCommit(0)
	if len(app.tab().state.Comments) != 0 {
		t.Fatal("thread appeared on another commit")
	}
	app.tab().cursorLine, app.tab().cursorSide = 2, "old"
	app.openLineComment()
	app.modalTextarea.SetValue("Why remove this line?")
	app.modalSubmit()
	if got := app.tab().state.Comments[0]; got.CommitSHA != source.Head || got.Side != "old" || got.Anchor != thread.Anchor {
		t.Fatalf("old-side thread: %+v", got)
	}
	app.openFinishModal()
	if app.comparison.active() || app.unresolvedTotal() != 2 || app.finishVerdict != review.VerdictComment {
		t.Fatalf("full review did not include both threads")
	}
	if len(sess.CJ.RoundState.Files) != 0 || !app.tab().outsideChanges || commentLocation(app.tab(), thread).line != 0 {
		t.Fatal("commit coordinates leaked into range")
	}
	app.submitReview(review.VerdictComment)
	if app.err != nil || !sess.CJ.RoundState.Finished {
		t.Fatalf("submit: %v", app.err)
	}
	listed := sess.CJ.ListComments(true)
	data, err := review.EncodeCommentsJSON(listed)
	var result []struct {
		SHA  string `json:"commit_sha"`
		Line int    `json:"start_line"`
	}
	if err != nil || json.Unmarshal(data, &result) != nil || len(result) != 2 || result[0].Line != 2 || result[0].SHA == result[1].SHA {
		t.Fatalf("returned comments: %s, %v", data, err)
	}
	app = makeApp()
	selectCommit(1)
	got := app.tab().state.Comments
	if len(got) != 1 || got[0].ID != thread.ID || commentLocation(app.tab(), got[0]).line != 2 {
		t.Fatalf("resumed thread: %+v", got)
	}
}

func TestCommitSpanToggle(t *testing.T) {
	span := singleCommit(-1)
	for _, step := range []struct {
		row  int
		want commitSpan
	}{
		{3, singleCommit(3)}, {1, commitSpan{1, 3}}, {5, commitSpan{1, 5}},
		{4, commitSpan{1, 3}}, {3, commitSpan{1, 2}}, {1, singleCommit(2)},
		{2, singleCommit(-1)}, {0, singleCommit(0)},
	} {
		got := span.toggle(step.row)
		if got != step.want {
			t.Fatalf("%v toggle %d: got %v, want %v", span, step.row, got, step.want)
		}
		span = got
	}
}

func TestCommitPickerRangeControls(t *testing.T) {
	m := NewCodeReviewApp(nil, "", AppConfig{ReadOnly: true})
	m.width, m.height = 50, 9
	for i := range 20 {
		id := fmt.Sprintf("abc%04d", i)
		m.comparison.commits = append(m.comparison.commits, gitpkg.Commit{ShortID: id})
	}
	m.openCommitPicker()
	screen := func() []string { return strings.Split(ansi.Strip(m.View().Content), "\n") }
	r, _ := m.pickerBounds()
	before := ansi.StringWidth(strings.SplitN(screen()[r.top], "abc0000", 2)[0])
	if !strings.Contains(screen()[r.top-1], "╭"+strings.Repeat("─", r.right-r.left)+"╮") ||
		terminalRowCells(strings.Split(m.View().Content, "\n")[r.top+1], 0)[r.left].Style.Bg != nil {
		t.Fatal("expected a framed commit list with the terminal background")
	}
	m = pressKey(m, tea.KeySpace)
	r, _ = m.pickerBounds()
	if !strings.Contains(screen()[r.top], "abc0000") || ansi.StringWidth(strings.SplitN(screen()[r.top], "abc0000", 2)[0]) != before || !strings.Contains(screen()[r.top], m.icons.Checkbox(true)) {
		t.Fatalf("ID started at %d; after Space bounds=%+v, screen=%q", before, r, screen())
	}
	m = pressKey(m, tea.KeyEnd)
	r, first := m.pickerBounds()
	m = clickMouse(m, r.left+2, r.top+19-first)
	if *m.pickerRange != (commitSpan{0, 19}) || !strings.Contains(screen()[r.bottom-1], "Save C-s") || !strings.Contains(ansi.Strip(m.commitButton()), "abc0000-abc0019") {
		t.Fatal("selecting the last row lost the first row or footer")
	}
	m = clickMouse(m, r.left+1, r.bottom-2)
	m = clickMouse(m, r.right-1, r.bottom-1)
	if m.modal != commitPickerModal || *m.pickerRange != (commitSpan{0, 19}) {
		t.Fatal("separator or padding changed the range")
	}
	m = clickMouse(m, r.left+1, r.bottom-1)
	if m.modal != noModal || m.scopeName() != "all" {
		t.Fatal("clicking Cancel applied the draft")
	}
	m.openCommitPicker()
	m = pressKey(pressKey(m, tea.KeySpace), tea.KeySpace)
	r, _ = m.pickerBounds()
	m = clickMouse(m, r.right-2, r.bottom-1)
	if m.modal != noModal || m.scopeName() != "all" {
		t.Fatal("saving an empty selection did not return to all")
	}
}
