package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/config"
)

func TestViewMarkdownFilterRendersTablesAndKeepsSource(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	source := "# Note\n\n> ```base\n> query\n> ```\n\nAfter\n\n```dataviewjs\nunfinished()"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	// The filter verifies stdin, the working directory, and the file argument.
	script := filepath.Join(root, "filter")
	code := `#!/bin/sh
IFS= read -r query
test "$query" = query && test "$1" = "$PWD/note.md" || exit 1
cat result.md
`
	if err := os.WriteFile(script, []byte(code), 0700); err != nil {
		t.Fatal(err)
	}
	resultPath := filepath.Join(root, "result.md")
	initial := "| Item | Value |\n| --- | --- |\n| Zulu | 42 |\n| Able | 3 |\n\n[Guide](guide.md)\n\n```dataviewjs\nnested()\n```\n"
	if err := os.WriteFile(filepath.Join(root, "guide.md"), []byte("# Linked note\n"), 0600); err != nil {
		t.Fatal(err)
	}
	writeResult := func(value string) {
		t.Helper()
		if err := os.WriteFile(resultPath, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeResult(initial)
	lineNumbers := true
	app := NewFileBrowser(path, root, false, AppConfig{LineNumbers: &lineNumbers, MarkdownFilters: config.MarkdownFilters{
		root: {{Lang: "base", Filter: []string{script, "{file}"}}, {Lang: "dataviewjs", Filter: []string{"/usr/bin/touch", "nested-ran"}}},
	}})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 24})
	deliver := func(msg tea.Msg) {
		t.Helper()
		model, _ := app.updateMessage(msg)
		app = model.(AppModel)
	}
	deliver(app.loadDocuments()())
	runFilters := func() {
		t.Helper()
		run := app.prepareMarkdownFilters()
		if run == nil {
			t.Fatal("expected a Markdown filter command")
		}
		deliver(run())
	}
	runFilters()
	view := func() string { return ansi.Strip(app.contentViewport.GetContent()) }
	if got := view(); !strings.Contains(got, "Zulu") || !strings.Contains(got, "─") ||
		strings.Contains(got, "query") || !strings.Contains(got, "unfinished()") ||
		!strings.Contains(got, "nested()") || !strings.Contains(got, "     ⎛ ") ||
		!strings.Contains(got, "     ⎜ ") || !strings.Contains(got, "     5 ") ||
		!strings.Contains(got, "     ⎝") {
		t.Fatalf("expected a table in place of the closed fence, got %q", got)
	}
	resultColor := sourceWordStyle(t, app.contentViewport.GetContent(), "Zulu").Bg
	if resultColor == nil {
		t.Fatal("filtered output has no background")
	}
	if _, err := os.Stat(filepath.Join(root, "nested-ran")); !os.IsNotExist(err) {
		t.Fatal("a filter ran on generated Markdown or an unclosed source fence")
	}
	app = pressAltKey(app, 'u')
	if got := view(); !strings.Contains(got, "> query") || strings.Contains(got, "Zulu") {
		t.Fatalf("expected the original Markdown, got %q", got)
	}
	app = pressAltKey(app, 'u')
	if !strings.Contains(view(), "Zulu") || app.tab().originalMarkdownDocument().Content != source || app.prepareMarkdownFilters() != nil {
		t.Fatal("returning to rendered view should reuse the result and retain the document")
	}

	previous := app.tab().markdownFilterState
	projection := previous.projection
	rendered := app.contentViewport.GetContent()
	reload := app.requestReload(true)
	if reload == nil {
		t.Fatal("expected a manual reload")
	}
	deliver(reload())
	runFilters()
	if app.tab().markdownFilterState != previous || previous.projection != projection ||
		app.contentViewport.GetContent() != rendered {
		t.Fatal("identical output rebuilt the filtered document")
	}

	writeResult(strings.ReplaceAll(initial, "Zulu", "Refreshed"))
	app.reload.watch = true
	if app.schedulePreviewRefresh() == nil {
		t.Fatal("watch did not schedule an eligible filter")
	}
	deliver(previewRefreshTick{})
	runFilters()
	if !strings.Contains(view(), "Refreshed") || app.tab().originalMarkdownDocument().Content != source {
		t.Fatal("watch should update the filtered output without a source edit")
	}

	first, last := app.tab().markdownSelectionBounds(3)
	app.tab().cursorLine = first - 1
	app.rebuildContent()
	app = pressKey(app, 'v')
	app = pressKey(app, tea.KeyDown)
	if app.tab().cursorLine != first-1 || !strings.Contains(ansi.Strip(app.renderFooter()), "filter boundary") {
		t.Fatal("line selection moved from source into a filter result")
	}
	if warning := app.tab().lineSelectionBoundary(lineRef{line: first - 1}, lineRef{line: last + 1}); warning == "" {
		t.Fatal("a selection spanning an entire filter result was allowed")
	}
	app = pressKey(app, 'v')

	app.contentViewport.GotoTop()
	left, top, _, _ := app.contentBounds()
	app.lineDrag = mouseLineDrag{ref: lineRef{line: first - 1}}
	boundary := app.contentLayout.lineRanges[first].start
	app.updateMouseSelection(tea.Mouse{X: left + 1, Y: top + boundary}, false)
	if app.lineDrag.started || app.tab().selecting {
		t.Fatal("a mouse line selection crossed into the filter result")
	}
	app.lineDrag = mouseLineDrag{}

	app.tab().cursorLine = last
	app.rebuildContent()
	app = pressKey(app, 'v')
	app = pressKey(app, tea.KeyUp)
	if app.tab().cursorLine != last-1 {
		t.Fatalf("cannot extend a selection within the expansion, cursor at %d", app.tab().cursorLine)
	}
	app = pressKey(app, tea.KeyDown)
	app = pressKey(app, tea.KeyDown)
	if app.tab().cursorLine != last {
		t.Fatal("line selection moved from a filter result into source")
	}
	app.selectAllSource()
	if start, end := app.selectionRange(); start != first || end != last {
		t.Fatalf("select all spanned %d–%d, want %d–%d", start, end, first, last)
	}
	app = pressKey(app, 'v')

	app.tab().cursorLine = 3
	app.rebuildContent()
	app = leaveTable(tableKey(app, 's'))
	if got := view(); strings.Index(got, "Able") >= strings.Index(got, "Refreshed") ||
		!strings.Contains(got, "     ⎛ ") || !strings.Contains(got, "     5 ") || !strings.Contains(got, "     ⎝") {
		t.Fatalf("expected sorted rows with the original source gutter: %s", got)
	}
	app = pressKey(app, tea.KeyDown)
	app = pressKey(app, tea.KeyDown)
	if app.tab().doc.LineAt(app.tab().cursorLine) != "| Able | 3 |" {
		t.Fatalf("cursor did not follow the sorted table: line %d", app.tab().cursorLine)
	}
	app.copyReference()
	if len(app.killRing.entries) == 0 || !strings.HasSuffix(app.killRing.entries[0], "#L3") {
		t.Fatal("the copied reference does not point to the original fence")
	}
	cursorColor := sourceWordStyle(t, app.contentViewport.GetContent(), "Able").Bg
	if !sameColor(cursorColor, buttonBackground) {
		t.Fatalf("focused expansion row background = %v, want %v", cursorColor, buttonBackground)
	}
	for range 3 {
		app = pressKey(app, tea.KeyDown)
	}
	if got := app.tab().doc.LineAt(app.tab().cursorLine); got != "[Guide](guide.md)" {
		t.Fatalf("cursor did not reach the generated link: %q", got)
	}
	model, follow := app.updateMessage(tea.KeyPressMsg{Code: 'o'})
	app = *model.(*AppModel)
	if follow == nil {
		t.Fatal("expected the generated link to open")
	}
	deliver(follow())
	if !strings.Contains(view(), "Linked note") {
		t.Fatal("opening the generated link did not show the target")
	}

}

func TestMarkdownFilterCacheOnFileRevisit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	note, other := filepath.Join(root, "note.md"), filepath.Join(root, "other.md")
	source := "```base\nquery\n```\n\n```live\nquery\n```\n"
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(note, source)
	write(other, "# Other\n")
	write(filepath.Join(root, "result"), "First")
	filter := []string{"/bin/cat", "result"}
	var noCache time.Duration
	app := NewFileBrowser(note, root, false, AppConfig{MarkdownFilters: config.MarkdownFilters{
		root: {{Lang: "base", Filter: filter}, {Lang: "live", Filter: filter, CacheTTL: &noCache}},
	}})
	deliver := func(msg tea.Msg) {
		model, _ := app.updateMessage(msg)
		app = model.(AppModel)
	}
	open := func(path string) {
		t.Helper()
		deliver(app.loadViewLink(viewLinkLoadedMsg{path: path, fromBrowser: true})())
	}
	check := func(cached, live string) {
		t.Helper()
		cmd := app.prepareMarkdownFilters()
		if cmd == nil {
			t.Fatal("expected filtered output")
		}
		result := cmd().(markdownFiltersLoaded)
		if result.output[1] != cached || result.output[5] != live {
			t.Fatalf("outputs = %v, want %q and %q", result.output, cached, live)
		}
		deliver(result)
	}
	deliver(app.loadDocuments()())
	check("First", "First")
	write(filepath.Join(root, "result"), "Second")
	open(other)
	open(note)
	check("First", "Second")
	deliver(app.requestReload(true)())
	check("Second", "Second")
	write(filepath.Join(root, "result"), "Third")
	open(other)
	open(note)
	check("Second", "Third")
	write(note, strings.ReplaceAll(source, "query", "edited query"))
	open(other)
	open(note)
	check("Third", "Third")
}

func TestMarkdownFilterFailureAtCursor(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	source := "```first\ntext\n```\n\n```second\nquery\n```\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewFileBrowser(path, root, false, AppConfig{MarkdownFilters: config.MarkdownFilters{
		root: {
			{Lang: "first", Filter: []string{"cat"}},
			{Lang: "second", Name: "Example", Filter: []string{"sh", "-c", `printf '\033[31mmissing\ninput\033[0m' >&2; exit 7`}},
		},
	}})
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 140, Height: 26})
	loaded, _ := app.updateMessage(app.loadDocuments()())
	app = loaded.(AppModel)
	app.focused = contentPane
	run := app.prepareMarkdownFilters()
	if run == nil {
		t.Fatal("expected a Markdown filter command")
	}
	app, _ = updateApp(app, run())
	tab := app.tab()
	for line := 5; line <= 7; line++ {
		tab.cursorLine = tab.markdownDisplayLineAt(markdownLineOrigin{source: line})
		if echo := footerEchoText(app); !strings.Contains(echo, "Filter Example: exit status 7: missing input") {
			t.Fatalf("line %d: echo = %q", line, echo)
		}
	}
	tab.cursorLine = 1
	if problem := app.currentCommandProblem(); problem != "" {
		t.Fatalf("unrelated line: %q", problem)
	}
}

func TestMarkdownFilterFallsBackAfterCommandFailure(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	failure := config.MarkdownFilter{Filter: []string{"sh", "-c", "printf 'partial output'; exit 7"}}
	empty := config.MarkdownFilter{Filter: []string{"sh", "-c", "exit 0"}}
	unreached := config.MarkdownFilter{Filter: []string{"sh", "-c", "touch unexpected"}}
	filters := map[string][]config.MarkdownFilter{
		"failed": {failure, {Filter: []string{filepath.Join(root, "missing")}}},
		"passed": {failure, {Filter: []string{"cat"}}, unreached},
		"empty":  {failure, empty, unreached},
	}
	fences := []markdownFilterFence{
		{line: 1, language: "failed"},
		{line: 4, language: "passed", body: "complete output"},
		{line: 7, language: "empty"},
	}
	output := (markdownFilterEvaluation{root: root, relative: "note.md"}).run(t.Context(), filters, fences).output
	if _, ok := output[1]; ok {
		t.Fatal("a nonzero exit supplied replacement Markdown")
	}
	if output[4] != "complete output" {
		t.Fatalf("successful filter output = %q", output[4])
	}
	if result, ok := output[7]; !ok || result != "" {
		t.Fatalf("empty successful output = %q, present = %t", result, ok)
	}
	if _, err := os.Stat(filepath.Join(root, "unexpected")); !os.IsNotExist(err) {
		t.Fatalf("filter ran after successful output, stat error = %v", err)
	}
}

func TestMarkdownFilterTemporaryInput(t *testing.T) {
	root := t.TempDir()
	filters := map[string][]config.MarkdownFilter{
		"base": {{Filter: []string{"sh", "-c", `
path=${1#path=}
case "$path" in /*) exit 1 ;; *.base) ;; *) exit 1 ;; esac
[ "$path" = "$2" ] && [ "$3" = "$PWD/note.md" ] || exit 1
cat "$path"
`, "filter", "path={input.base}", "{input.base}", "{file}"}}},
		"failed": {{Filter: []string{"sh", "-c", `test -f "$1" && exit 1`, "filter", "{input}"}}},
	}
	fences := []markdownFilterFence{
		{line: 1, language: "base", body: "views: []\n"},
		{line: 4, language: "failed", body: "output to discard\n"},
	}
	output := (markdownFilterEvaluation{root: root, relative: "note.md"}).run(t.Context(), filters, fences).output
	if len(output) != 1 || output[1] != "views: []" {
		t.Fatalf("filter output = %v", output)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files after filtering = %v, error = %v", entries, err)
	}
}

func TestMarkdownFilterTestsRunOnceWhenNeeded(t *testing.T) {
	t.Parallel()
	passing := config.MarkdownFilter{
		Name:   "passing",
		Filter: []string{"cat"},
		Test: []string{"sh", "-ec", `
printf 'passing\n' >> calls
[ "$#" -eq 2 ] && [ "$1" = '{file}' ] && [ "$2" = '{input.base}' ]
if read -r input; then exit 1; fi
`, "test", "{file}", "{input.base}"},
	}
	failing := config.MarkdownFilter{
		Name:   "failing",
		Filter: []string{"sh", "-c", "printf 'disabled filter ran'"},
		Test:   []string{"sh", "-c", "printf 'failing\\n' >> calls; exit 1"},
	}
	filters := map[string][]config.MarkdownFilter{
		"base":   {failing, passing},
		"other":  {passing, failing},
		"off":    {failing},
		"unused": {{Name: "unused", Test: []string{"sh", "-c", "printf 'unused\\n' >> calls"}}},
	}
	fences := []markdownFilterFence{
		{line: 1, language: "base", body: "first"},
		{line: 4, language: "other", body: "second"},
		{line: 7, language: "off", body: "original"},
	}
	tests := make(markdownFilterTests)
	root := t.TempDir()
	for _, file := range []string{"note.md", "note.md", "other.md"} {
		result := (markdownFilterEvaluation{root: root, relative: file, tests: tests}).run(t.Context(), filters, fences)
		if len(result.problems) != 1 || !strings.Contains(result.problems[7], "test failed") {
			t.Fatalf("filter diagnostics = %v", result.problems)
		}
		output, eligible := result.output, result.eligible
		if !eligible || len(output) != 2 || output[1] != "first" || output[4] != "second" {
			t.Fatalf("output = %v, eligible = %t", output, eligible)
		}
	}
	calls, err := os.ReadFile(filepath.Join(root, "calls"))
	if err != nil || string(calls) != "failing\npassing\n" {
		t.Fatalf("test calls = %q, error = %v", calls, err)
	}
}
