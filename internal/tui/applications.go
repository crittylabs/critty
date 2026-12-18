package tui

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"

	"github.com/crittylabs/critty/v3/internal/config"
	"github.com/crittylabs/critty/v3/internal/toolexec"
)

// A tree row can point to an unopened file or a directory.  Keep the tab
// when available so the editor can recover snapshots and revision files.
type focusedSource struct {
	tab *FileTab
	sourceLocation
}

func (m *AppModel) focusedSource() focusedSource {
	if m.projectSearchFocused() {
		if len(m.search.hits) == 0 {
			return focusedSource{}
		}
		hit := m.search.hits[m.search.selected]
		tab := &FileTab{path: filepath.Join(m.search.root, hit.path), cursorLine: hit.line}
		if scope := m.search.review; scope != nil {
			tab.searchFile, tab.searchScope = true, *scope
		}
		column := 1
		if len(hit.matches) > 0 {
			column = sourceGraphemeColumn(hit.text, hit.matches[0].Start)
		}
		return focusedSource{tab: tab, sourceLocation: sourceLocation{column: column}}
	}
	if m.focused == commentPane && m.sidebarView == filesView {
		if m.outline.focused || m.singleFileView() {
			o := &m.outline
			if len(m.tabs) == 0 || o.active < 0 || o.active >= len(o.rows) {
				return focusedSource{}
			}
			t := *m.tab()
			t.cursorLine, t.cursorSide = o.rows[o.active].line, ""
			return focusedSource{tab: &t}
		}
		return m.focusedTreeSource()
	}
	if m.focused == contentPane && m.folder.pane != nil {
		t := m.folder.pane.tab()
		if m.folder.onNote(t.cursorLine) {
			return focusedSource{sourceLocation: sourceLocation{path: t.path, line: t.markdownOrigin(t.cursorLine).source}}
		}
		return focusedSource{sourceLocation: sourceLocation{path: m.folder.target.dir}}
	}
	if len(m.tabs) == 0 {
		return focusedSource{}
	}
	t := m.tab()
	ref := lineRef{line: t.cursorLine, side: t.cursorSide}
	offset := m.cursorColumn()
	if j := m.sourceJump; offset == 0 && !m.textSelection.active && m.lineColumn.path == "" &&
		j.path == t.path && j.line == ref.line && j.side == ref.side {
		offset = j.start
	}
	return focusedSource{tab: t, sourceLocation: sourceLocation{column: sourceGraphemeColumn(t.lineSourceText(ref), offset)}}
}

func (m *AppModel) focusedTreeSource() focusedSource {
	tree := &m.fileTree
	if tree.cursor < 0 || tree.cursor >= len(tree.rows) {
		return focusedSource{}
	}
	row := tree.rows[tree.cursor]
	if row.more || strings.HasPrefix(row.path, "\x00") {
		return focusedSource{}
	}
	path := row.path
	if row.isDir && m.browser == nil {
		path, _ = m.reviewDirectory(findTreeDir(tree.root, path))
	}
	if row.browserFile() {
		index := row.tabIndex
		if m.browser != nil {
			index = m.browserTabIndex(path)
		}
		if index >= 0 && index < len(m.tabs) {
			return focusedSource{tab: &m.tabs[index]}
		}
	}
	return focusedSource{sourceLocation: sourceLocation{path: path}}
}

func sourceGraphemeColumn(text string, offset int) int {
	return 1 + uniseg.GraphemeClusterCount(text[:min(len(text), max(0, offset))])
}

func (m *AppModel) openFocusedSource(editor bool) tea.Cmd {
	m.locationError = ""
	focus := m.focusedSource()
	if t := focus.tab; t != nil && t.path == overallCommentsPath {
		return nil
	}
	if editor && focus.tab != nil {
		return m.openFocusedSourceEditor(focus.tab)
	}
	location := focus.sourceLocation
	if t := focus.tab; t != nil {
		location.path = t.path
		if t.attachment != nil {
			location.path = t.attachment.Source
		}
		if !t.isBinary && t.textconv.Command == "" {
			origin := t.markdownOrigin(max(1, t.cursorLine))
			location.line = origin.source
			if origin.closing > 0 {
				location.column = 1
			}
		} else {
			location.column = 1
		}
	}
	if location.path == "" {
		return m.reportLocationError("Select a local file or directory.")
	}
	location.path = m.sourcePath(location.path)
	if !editor && !m.allowsProjectPath(location.path) {
		return m.reportLocationError(restrictedMessage)
	}
	info, err := os.Stat(location.path)
	if err != nil || !info.IsDir() && !info.Mode().IsRegular() {
		return m.reportLocationError("No local file or directory is available.")
	}
	if editor {
		return func() tea.Msg {
			return prepareSourceEditor(location.path, location.line, nil)
		}
	}
	return m.openApplications(location, info.IsDir())
}

type applicationTarget struct {
	sourceLocation
	root, relative string
	bindings       config.ApplicationBindings
	pending        int
	shortcut       string
}

type applicationTestKey struct{ root, id string }

type applicationTestResult struct {
	target *applicationTarget
	key    applicationTestKey
	err    error
}

func (appTarget *applicationTarget) check(ctx context.Context, app config.Application) tea.Cmd {
	key := applicationTestKey{appTarget.root, app.ID}
	return func() tea.Msg {
		return applicationTestResult{appTarget, key, CheckApplication(ctx, key.root, app)}
	}
}

// CheckApplication applies the same desktop restrictions in doctor and the menu.
func CheckApplication(ctx context.Context, root string, app config.Application) error {
	exe := app.Command[0]
	if app.Desktop {
		if remoteSession() {
			return fmt.Errorf("desktop opener disabled over SSH")
		}
		exe = externalOpener()
		if exe == "" {
			return fmt.Errorf("no desktop opener for this platform")
		}
	}
	return CheckCommand(ctx, root, exe, app.Test)
}

func (m *AppModel) matchingApplications(path, relative string, directory bool) config.ApplicationBindings {
	// Read at most one prefix, only when a language selector needs it.
	language := sync.OnceValue(func() string {
		tab := FileTab{path: path, syntax: m.syntax, viewDocument: m.readOnly}
		if tab.markdownFile() {
			return "markdown"
		}
		data, _ := readSourcePrefix(path)
		if lexer := tab.codeLexer(string(data)); lexer != nil {
			return lexer.Config().Name
		}
		return ""
	})
	return m.applications.ForTarget(directory, func(target config.ApplicationSelector) bool {
		switch {
		case target.Glob != "":
			return projectGlobMatches(target.Glob, relative)
		case target.Regexp != nil:
			name := filepath.Base(path)
			if strings.Contains(target.Regexp.String(), "/") {
				name = filepath.ToSlash(relative)
			}
			return target.Regexp.MatchString(name)
		default:
			if directory {
				return false
			}
			lexer := m.syntax.Lexer(target.Language)
			return lexer != nil && lexer.Config().Name == language()
		}
	})
}

func (m *AppModel) openApplications(location sourceLocation, directory bool) tea.Cmd {
	root := m.projectDirectory()
	if m.access != nil && !m.allowsProjectPath(root) {
		root = m.access.root
	}
	if root == "" {
		root = m.sourcePath(".")
	}
	relative, err := filepath.Rel(root, location.path)
	if err != nil {
		return m.reportLocationError(err.Error())
	}
	bindings := m.matchingApplications(location.path, relative, directory)
	if len(bindings) == 0 {
		return m.reportLocationError("No matching applications.  Set [keybindings.applications] in config.toml.")
	}
	target := &applicationTarget{sourceLocation: location, root: root, relative: relative, bindings: bindings}
	// Even a single choice needs a second key before running a command.
	m.linkChoices = referenceMenu{title: "Applications", application: target}
	m.modal = referenceMenuModal
	var checks []tea.Cmd
	seen := make(map[string]bool)
	for _, app := range bindings {
		if seen[app.ID] {
			continue
		}
		seen[app.ID] = true
		if _, known := m.applicationTests[applicationTestKey{root, app.ID}]; !known {
			checks = append(checks, target.check(m.previewContext(), app))
		}
	}
	target.pending = len(checks)
	if target.pending > 0 {
		return tea.Batch(checks...)
	}
	return m.showApplications(target)
}

func (m *AppModel) finishApplicationTest(result applicationTestResult) tea.Cmd {
	if m.applicationTests == nil {
		m.applicationTests = make(map[applicationTestKey]error)
	}
	m.applicationTests[result.key] = result.err
	if m.modal != referenceMenuModal || m.linkChoices.application != result.target {
		return nil
	}
	result.target.pending--
	if result.target.pending > 0 {
		return nil
	}
	return m.showApplications(result.target)
}

func (m *AppModel) showApplications(target *applicationTarget) tea.Cmd {
	menu := &m.linkChoices
	var problem string
	for _, key := range slices.Sorted(maps.Keys(target.bindings)) {
		app := target.bindings[key]
		if err := m.applicationTests[applicationTestKey{target.root, app.ID}]; err != nil {
			if problem == "" || key == target.shortcut {
				problem = fmt.Sprintf("%s: %v", app.Name, err)
			}
			continue
		}
		menu.rows = append(menu.rows, referenceChoice{shortcut: key, destination: app.Name})
		if key == target.shortcut {
			return m.chooseReference(len(menu.rows) - 1)
		}
	}
	if len(menu.rows) == 0 {
		m.chooseReference(-1)
		return m.reportLocationError(problem)
	}
	if target.shortcut != "" {
		return m.reportLocationError(problem)
	}
	return nil
}

func (t applicationTarget) expander() *strings.Replacer {
	line, col := max(1, t.line), max(1, t.column)
	return strings.NewReplacer(
		"{file}", t.path, "{root}", t.root, "{file:relative}", t.relative,
		"{file:basename}", filepath.Base(t.path), "{file:dirname}", filepath.Dir(t.path),
		"{file:url}", strings.ReplaceAll(url.QueryEscape(t.path), "+", "%20"),
		"{line}", strconv.Itoa(line), "{line:1}", strconv.Itoa(line), "{line:0}", strconv.Itoa(line-1),
		"{col}", strconv.Itoa(col), "{col:1}", strconv.Itoa(col), "{col:0}", strconv.Itoa(col-1),
	)
}

func (t applicationTarget) launch(key string) tea.Cmd {
	app := t.bindings[key]
	expand := t.expander()
	if app.Desktop {
		return openExternalLink(expand.Replace(app.Command[0]), "with "+app.Name)
	}
	return func() tea.Msg {
		args := slices.Clone(app.Command[1:])
		for i, arg := range args {
			args[i] = expand.Replace(arg)
		}
		cmd := exec.Command(app.Command[0], args...)
		cmd.Dir = expand.Replace(app.Chdir)
		if !filepath.IsAbs(cmd.Dir) {
			cmd.Dir = filepath.Join(t.root, cmd.Dir)
		}
		if app.Terminal {
			return sourceEditorReadyMsg{cmd: cmd}
		}
		if err := toolexec.Run(context.Background(), cmd); err != nil {
			return linkOpenErrorMsg(fmt.Sprintf("%s: %v", app.Name, err))
		}
		return externalOpenMsg{"Opened with " + app.Name}
	}
}
