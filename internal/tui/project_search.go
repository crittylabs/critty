package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bmatcuk/doublestar/v4"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/searchhistory"
)

const (
	queryField = iota
	globField
	typeField
	hitsField
)

type projectTypes []string
type projectSearchDue int
type projectMatch struct{ Start, End int }
type projectHit struct {
	path, text string
	line       int
	matches    []projectMatch
}
type projectResults struct {
	id      int
	hits    []projectHit
	status  string
	ignored map[string]bool
}
type projectPreview struct {
	id   int
	hit  projectHit
	doc  *document.Document
	page *viewFilePage
	err  error
}
type projectSearch struct {
	isearchOptions
	inputs                           [3]lineEditor
	field, selected, layout          int
	prefix                           bool
	git, includeIgnored, independent bool
	types                            projectTypes
	menu                             completionState
	labels                           []string
	labelFocus                       int // One-based index, or zero for the text input.
	hits                             []projectHit
	paths                            []string
	entries                          []resultEntry
	status                           string
	request, preview                 int
	ring                             int
	recorded                         bool
	automatic                        bool
	cancel                           context.CancelFunc
	root                             string
	review                           *reviewSearchScope
	reviewOpen                       bool
	reviewFilesDirty                 bool
	visibilityDirty                  bool
	ignoredPaths                     map[string]bool
	binaryFiles                      *searchBinaryCache
}

func (m AppModel) projectSearchFocused() bool {
	return m.search != nil && m.sidebarView == projectSearchView && m.sidebarVisible() && m.focused == commentPane && m.modal == noModal && !m.isearch.active
}
func (s *projectSearch) editor() *lineEditor {
	switch s.field {
	case queryField:
		return &s.inputs[0]
	case globField:
		return &s.inputs[1]
	case typeField:
		return &s.inputs[2]
	}
	return nil
}
func (s *projectSearch) focus(field int) {
	if s.field == typeField && field != typeField {
		s.discardUnknownType()
	}
	if e := s.editor(); e != nil {
		e.Blur()
	}
	s.field = field
	s.labelFocus = 0
	if e := s.editor(); e != nil {
		e.Focus()
	}
}
func (m *AppModel) focusProjectSearch() tea.Cmd {
	if m.search == nil {
		m.search = &projectSearch{}
	}
	s := m.search
	root := ""
	var scope *reviewSearchScope
	if m.browser != nil {
		root = m.browser.searchRoot
	} else {
		scope = m.reviewSearchScope()
		if scope == nil {
			return nil
		}
		root = scope.root
	}
	if s.root != root || !sameReviewSearchScope(s.review, scope) {
		if s.cancel != nil {
			s.cancel()
		}
		*s = projectSearch{root: root, review: scope, request: s.request + 1, preview: s.preview + 1}
		s.git = hasGitMarker(s.root)
		if m.browser != nil {
			s.git = m.browser.searchGit
			s.independent = m.browser.independent
			s.binaryFiles = &m.browser.binarySearchFiles
		}
		if m.browser != nil {
			s.includeIgnored = m.browser.includeIgnored
		}
		s.inputs[queryField] = newLineEditor("", 0)
		for i := globField; i <= typeField; i++ {
			s.inputs[i] = newLineEditor("", 1024)
		}
	}
	if m.browser != nil {
		m.browser.openPath, m.browser.step = "", 0
		m.browsing.request++
	} else {
		s.reviewOpen = true
		m.folder = folderPreview{}
	}
	m.focused, m.sidebarView, m.viewMode = commentPane, projectSearchView, false
	m.outline.focused = false
	s.prefix = false
	s.ring = 0
	s.focus(queryField)
	m.recalculateLayout()
	m.rebuildContent()
	var searchCmd tea.Cmd
	if s.visibilityDirty {
		s.visibilityDirty = false
		searchCmd = s.schedule()
	}
	if s.types != nil {
		return searchCmd
	}
	return tea.Batch(searchCmd, func() tea.Msg {
		if scope != nil {
			return grepTypes()
		}
		data, err := exec.Command("rg", "--no-config", "--type-list").Output()
		if err != nil {
			return grepTypes()
		}
		var labels projectTypes
		for row := range strings.Lines(string(data)) {
			if name, _, ok := strings.Cut(row, ":"); ok {
				labels = append(labels, name)
			}
		}
		return labels
	})
}

func (m *AppModel) openProjectSearch() tea.Cmd {
	search := m.activePaneSearch()
	if search == nil {
		return m.focusProjectSearch()
	}
	query := search.isearch.query
	if search.isearch.editing {
		query = search.isearchInput.Value()
	}
	entry := search.isearch.historyEntry(query)
	finish := search.exitISearch(false)
	if search == m.story.viewer {
		m.syncStoryViewer()
	}
	return tea.Batch(finish, m.focusProjectSearch(), m.search.applyEntry(entry))
}

func (s *projectSearch) applyEntry(entry searchhistory.Entry) tea.Cmd {
	s.inputs[queryField].replace(entry.Query)
	s.mode, s.caseFold = parseISearchMode(entry.Mode), entry.CaseFold
	if s.inputs[queryField].Value() == "" {
		return s.schedule()
	}
	return s.run(true)
}

func (m *AppModel) recordProjectSearch() tea.Cmd {
	s := m.search
	query := s.inputs[queryField].Value()
	if s.recorded || query == "" {
		return nil
	}
	s.recorded, s.ring = true, 0
	return m.recordSearch(s.historyEntry(query))
}

func (s *projectSearch) refreshTypes() {
	s.menu = completionState{selected: -1}
	prefix := strings.ToLower(s.inputs[2].Value())
	if prefix == "" {
		return
	}
	for _, name := range s.types {
		if strings.HasPrefix(strings.ToLower(name), prefix) && !slices.Contains(s.labels, name) {
			s.menu.items = append(s.menu.items, completionItem{name: name})
		}
	}
}

func (s *projectSearch) discardUnknownType() {
	if s.inputs[2].Value() != "" && !s.menu.active() && !s.menu.dismissed && s.types != nil {
		s.inputs[2].SetValue("")
	}
}

func (s *projectSearch) complete() bool {
	if !s.menu.active() {
		s.refreshTypes()
	}
	if !s.menu.active() {
		s.discardUnknownType()
		return false
	}
	name := s.menu.items[max(0, s.menu.selected)].name
	s.labels = append(s.labels, name)
	s.labelFocus = 0
	s.inputs[2].SetValue("")
	s.refreshTypes()
	return true
}

func (s *projectSearch) acceptType() tea.Cmd {
	if s.complete() {
		return s.schedule()
	}
	return nil
}
func (s *projectSearch) toggleMode(key string) tea.Cmd {
	switch key {
	case "h":
		s.includeIgnored = !s.includeIgnored
	case "i", "c":
		s.caseFold = !s.caseFold
	case "r":
		s.mode = toggledMode(s.mode, isearchRegexp)
	case "w":
		s.mode = toggledMode(s.mode, isearchWord)
	case "cycle":
		s.mode = (s.mode + 1) % 3
	default:
		return nil
	}
	return s.schedule()
}

func (s *projectSearch) typeKey(key string) (bool, tea.Cmd) {
	input := &s.inputs[2]
	if s.labelFocus == 0 {
		if len(s.labels) == 0 || input.Position() != 0 || input.hasSelection() {
			return false, nil
		}
		switch key {
		case "left", "ctrl+b":
			s.labelFocus = len(s.labels)
			return true, nil
		case "backspace", "ctrl+h":
			s.labels = s.labels[:len(s.labels)-1]
			s.refreshTypes()
			return true, s.schedule()
		}
		return false, nil
	}
	switch key {
	case "left", "ctrl+b":
		s.labelFocus = max(1, s.labelFocus-1)
	case "right", "ctrl+f":
		s.labelFocus++
		if s.labelFocus > len(s.labels) {
			s.labelFocus = 0
		}
	case "backspace", "ctrl+h", "delete", "ctrl+d":
		s.labels = slices.Delete(s.labels, s.labelFocus-1, s.labelFocus)
		s.refreshTypes()
		if key == "backspace" || key == "ctrl+h" {
			s.labelFocus = max(1, s.labelFocus-1)
		}
		if s.labelFocus > len(s.labels) {
			s.labelFocus = 0
		}
		return true, s.schedule()
	default:
		s.labelFocus = 0
		return false, nil
	}
	return true, nil
}

func (m *AppModel) projectKey(msg tea.KeyPressMsg) tea.Cmd {
	s := m.search
	if s.field != hitsField {
		switch msg.String() {
		case "ctrl+n":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "ctrl+p":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		}
	}
	key := msg.String()
	if s.field == typeField {
		if s.labelFocus == 0 {
			var cmd tea.Cmd
			if s.menu.handleKey(msg, func() { cmd = s.acceptType() }) {
				return cmd
			}
		}
		if handled, cmd := s.typeKey(key); handled {
			return cmd
		}
		switch key {
		case " ", "space":
			return s.acceptType()
		case "tab", "esc", "ctrl+g", "ctrl+c":
			s.discardUnknownType()
		}
	}
	switch key {
	case "esc", "ctrl+g", "ctrl+c":
		return m.closeProjectSearch()
	case "tab", "shift+tab":
		if key == "tab" && s.field == typeField && s.inputs[2].Value() != "" {
			return s.acceptType()
		}
		n := hitsField
		if len(s.hits) > 0 {
			n++
		}
		step := 1
		if key == "shift+tab" {
			step = -1
		}
		s.focus((s.field + n + step) % n)
		if s.field == hitsField {
			return m.previewProjectHit(s.selected)
		}
		return nil
	case "enter":
		if s.field == hitsField && len(s.hits) > 0 {
			m.focused = contentPane
			m.rebuildContent()
			return m.recordProjectSearch()
		}
		if cmd := s.run(false); cmd != nil {
			return tea.Batch(cmd, m.recordProjectSearch())
		}
		return nil
	case "alt+p", "alt+n":
		if s.field == queryField {
			if entry, ok := m.isearchHistory().step(&s.ring, key == "alt+p"); ok {
				return s.applyEntry(entry)
			}
			return nil
		}
	}
	if s.field == hitsField {
		return m.projectResultKey(msg)
	}
	switch key {
	case "up":
		s.focus(max(queryField, s.field-1))
		return nil
	case "down":
		if s.field < typeField {
			s.focus(s.field + 1)
			return nil
		}
		fallthrough
	case "pgdown", "pgup":
		if len(s.hits) > 0 {
			s.focus(hitsField)
			return m.previewProjectHit(s.selected)
		}
	}
	if e := s.editor(); e != nil {
		before := e.Value()
		cmd := m.editLineEditor(e, msg)
		if before != e.Value() {
			return tea.Batch(cmd, s.edited())
		}
		return cmd
	}
	return nil
}

func (m *AppModel) projectResultKey(msg tea.KeyPressMsg) tea.Cmd {
	s := m.search
	switch msg.String() {
	case "u":
		return m.toggleMarkdownLine()
	case "A", "shift+a", "shift+A":
		return m.toggleProjectPins()
	case "L", "shift+l", "shift+L":
		s.nextLayout()
		return nil
	case "/":
		s.focus(queryField)
		return nil
	}
	if len(s.hits) == 0 {
		return nil
	}
	height := func() int { return m.projectLayout().resultHeight }
	if step, ok := sidebarStep(msg, len(s.hits), height); ok {
		next := s.movedHit(step)
		if next != s.selected {
			return m.previewProjectHit(next)
		}
		if key.Matches(msg, keys.Up) {
			s.focus(queryField)
		}
		return nil
	}
	if s.layout != 0 {
		return nil
	}
	switch {
	case key.Matches(msg, keys.TreeRight, keys.TreeExpandAll):
		for i := range s.entries {
			s.entries[i].collapsed = false
		}
	case key.Matches(msg, keys.TreeLeft):
		for i := len(s.entries) - 1; i >= 0; i-- {
			e := &s.entries[i]
			if e.isDir && !e.collapsed && e.first <= s.selected && s.selected < e.end {
				e.collapsed = true
				break
			}
		}
	}
	return nil
}

func (s *projectSearch) stop() {
	s.prefix = false
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.status = ""
	}
	s.request++
	s.preview++
}

func (s *projectSearch) edited() tea.Cmd {
	if s.field == queryField {
		s.ring = 0
	}
	if s.field == typeField {
		s.labelFocus = 0
		s.refreshTypes()
		return nil // Only completed labels filter results.
	}
	return s.schedule()
}

func (s *projectSearch) schedule() tea.Cmd {
	s.stop()
	s.reviewFilesDirty = s.reviewFilesDirty || s.reviewOpen && len(s.paths) > 0
	s.hits, s.entries, s.paths, s.status, s.selected = nil, nil, nil, "", 0
	if utf8.RuneCountInString(s.inputs[0].Value()) < 3 {
		return nil
	}
	id := projectSearchDue(s.request)
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return id })
}

func (s *projectSearch) run(automatic bool) tea.Cmd {
	if !automatic && s.inputs[2].Value() != "" {
		if s.types == nil {
			s.focus(typeField)
			return nil
		}
		s.complete()
	}
	query, glob := s.inputs[0].Value(), s.inputs[1].Value()
	if query == "" {
		s.status = "Enter a pattern"
		s.focus(queryField)
		return nil
	}
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.request++
	s.preview++
	s.hits, s.paths, s.status, s.selected = nil, nil, "Searching…", 0
	s.entries = nil
	s.automatic = automatic
	s.recorded = false
	if !automatic {
		s.focus(queryField)
	}
	root, id := s.root, s.request
	if glob == "*" {
		glob = ""
	}
	if !doublestar.ValidatePattern(glob) {
		cancel()
		s.cancel = nil
		s.status = "Invalid glob"
		return nil
	}
	scope := projectScope{root: root, glob: glob, git: s.git, labels: slices.Clone(s.labels), independent: s.independent, includeIgnored: s.includeIgnored}
	if s.review != nil {
		return s.gitReviewSearch(ctx, cancel, query, scope)
	}
	if s.binaryFiles == nil {
		s.binaryFiles = &searchBinaryCache{}
	}
	scope.binaryFiles = s.binaryFiles
	if _, err := exec.LookPath("rg"); err != nil {
		return s.grep(ctx, cancel, query, scope)
	}
	args := []string{"--no-config", "--json", "--sort", "path"}
	args = append(args, s.ripgrepCase()...)
	if s.mode == isearchWord {
		args = append(args, "-w")
	}
	if s.mode != isearchRegexp {
		args = append(args, "-F")
	}
	if scope.git {
		args = append(args, "--no-ignore")
	} else {
		for _, name := range s.labels {
			args = append(args, "-t", name)
		}
		// rgBatch checks the query glob. Passing it as a positive -g here
		// would override ripgrep's ignore rules.
		args = append(args, rgVisibilityArgs(scope.includeIgnored)...)
		if scope.independent {
			args = append(args, "--no-ignore-vcs")
		}
	}
	args = append(args, "-e", query, "--")
	return func() tea.Msg {
		defer cancel()
		result := projectResults{id: id}
		search := func(files []string) error {
			return result.rgBatch(ctx, scope, append(args, files...))
		}
		if !scope.git {
			result.setSearchError(search([]string{"."}))
		} else {
			result.setSearchError(scope.batches(ctx, true, search))
		}
		return result
	}
}

func rgVisibilityArgs(includeIgnored bool) []string {
	args := []string{"--hidden", "-g", "!.git"}
	if includeIgnored {
		args = append(args, "--no-ignore")
	}
	return args
}

func (r *projectResults) setSearchError(err error) {
	if err != nil && !errors.Is(err, fs.SkipAll) {
		r.status = err.Error()
	}
}

func (result *projectResults) rgBatch(ctx context.Context, scope projectScope, args []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rg", args...)
	cmd.Dir = scope.root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	decoder := json.NewDecoder(out)
	viewable := make(projectViewableFiles)
	for decoder.More() {
		var event struct {
			Type string
			Data struct {
				Path       struct{ Text string }
				Lines      struct{ Text *string }
				Line       int `json:"line_number"`
				Submatches []projectMatch
			}
		}
		if err := decoder.Decode(&event); err != nil {
			cancel()
			_ = cmd.Wait()
			return err
		}
		d := event.Data
		if event.Type != "match" || d.Path.Text == "" || len(d.Submatches) == 0 {
			continue
		}
		path := filepath.Clean(d.Path.Text)
		if imagePath(path) || !projectGlobMatches(scope.glob, path) || !viewable.allows(scope, path) {
			continue
		}
		if d.Lines.Text == nil || strings.ContainsRune(*d.Lines.Text, '\x00') {
			continue
		}
		result.hits = append(result.hits, projectHit{path, strings.TrimRight(*d.Lines.Text, "\r\n"), d.Line, d.Submatches})
		if len(result.hits) == 1000 {
			result.status = "First 1000 lines"
			cancel()
			_ = cmd.Wait()
			return fs.SkipAll
		}
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil && cmd.ProcessState.ExitCode() != 1 {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}

func projectGlobMatches(glob, path string) bool {
	if glob == "" {
		return true
	}
	if !strings.Contains(glob, "/") {
		path = filepath.Base(path)
	}
	glob = strings.TrimPrefix(strings.TrimPrefix(glob, "./"), "/")
	return doublestar.MatchUnvalidated(glob, filepath.ToSlash(path))
}
func (m *AppModel) receiveProjectResults(result projectResults) tea.Cmd {
	s := m.search
	if s == nil || result.id != s.request {
		return nil
	}
	s.cancel = nil
	s.buildTree(result.hits)
	if len(result.ignored) > 0 {
		if s.ignoredPaths == nil {
			s.ignoredPaths = make(map[string]bool)
		}
		for path, ignored := range result.ignored {
			if ignored {
				s.ignoredPaths[path] = true
			} else {
				delete(s.ignoredPaths, path)
			}
		}
	} else if !s.includeIgnored && len(s.ignoredPaths) != 0 {
		for _, hit := range result.hits {
			delete(s.ignoredPaths, filepath.Join(s.root, hit.path))
		}
	}
	var cleanup tea.Cmd
	if s.reviewOpen {
		s.reviewFilesDirty = m.isearch.active
		if !s.reviewFilesDirty {
			cleanup = m.syncReviewSearchFiles(s.paths)
		}
	}
	s.status = result.status
	if len(s.hits) == 0 {
		if s.status == "" {
			s.status = "No matches"
		}
		return cleanup
	}
	if !s.automatic && m.projectSearchFocused() {
		s.focus(hitsField)
		return tea.Batch(cleanup, m.previewProjectHit(0))
	}
	return cleanup
}
func (m *AppModel) previewProjectHit(index int) tea.Cmd {
	s := m.search
	if len(s.hits) == 0 {
		return nil
	}
	history := m.recordProjectSearch()
	s.selected = max(0, min(index, len(s.hits)-1))
	hit := s.hits[s.selected]
	s.preview++
	p := projectPreview{id: s.preview, hit: hit}
	path := filepath.Join(s.root, hit.path)
	if s.review != nil {
		return tea.Batch(history, m.previewReviewSearchHit(p, path))
	}
	if len(m.tabs) > 0 && m.tab().path == path && m.tab().doc != nil && m.tab().doc.HasLine(hit.line) {
		p.doc, p.page = m.tab().doc, m.tab().viewPage
		m.showProjectPreview(p)
		return history
	}
	return tea.Batch(history, func() tea.Msg {
		var unsupported bool
		p.doc, p.page, unsupported, p.err = readViewDocument(path, hit.line)
		if unsupported {
			p.err = fmt.Errorf("Unsupported file")
		}
		return p
	})
}
func (m *AppModel) showProjectPreview(p projectPreview) {
	s := m.search
	if s == nil || p.id != s.preview || m.sidebarView != projectSearchView || m.modal != noModal || m.isearch.active {
		return
	}
	h := p.hit
	if p.err != nil {
		s.status = p.err.Error()
		return
	}
	if s.review != nil {
		m.showReviewSearchHit(p)
		return
	}
	if !p.doc.HasLine(h.line) {
		s.status = "File changed"
		return
	}
	path := filepath.Join(s.root, h.path)
	focus := m.focused
	tab := m.newViewTab(path, p.doc)
	tab.cursorLine, tab.viewPage = h.line, p.page
	m.sourceJump = sourceJumpHighlight{}
	raw := p.doc.Lines[h.line-1]
	if raw == h.text && len(h.matches) > 0 {
		match := h.matches[0]
		if match.Start < match.End && match.End <= len(raw) {
			m.sourceJump = sourceJumpHighlight{path: path, text: raw, line: h.line, start: match.Start, end: match.End}
		}
	}
	m.replaceBrowserSearchTab(&tab)
	m.focused = focus
	m.positionSourceJump(jumpToLine)
}

type projectControl struct {
	key              string
	row, left, right int
}

type projectPanel struct {
	menu                   string
	menuRect               mouseRect
	menuOffset             int
	labels                 []projectLabel
	thumb                  scrollThumb
	resultHeight           int
	footer                 string
	controls               []projectControl
	switchStart, halfWidth int
	switchKeyWidth         int
	pinStart, pinEnd       int
	body                   string
	cursor                 *tea.Cursor
	left, width            int
	rows                   []int
}

const (
	layoutButton = -1
	modeButton   = -2
	statusRow    = -3
	fileHeading  = -4
)

func (s *projectSearch) nextLayout() {
	s.layout = 1 - s.layout
	if s.layout == 0 {
		for i := range s.entries {
			e := &s.entries[i]
			if e.first <= s.selected && s.selected < e.end {
				e.collapsed = false
			}
		}
	}
}

// idleInputBackground colors the fields that are not being edited.  It sits
// halfway between the edited field and the terminal background, with a cyan
// cast, so it stays quieter than both the edited field and the Mode bar.
func idleInputBackground() color.Color {
	red, green, blue, _ := tintedBackground(buttonBackground, 50).RGBA()
	share := uint32(92)
	if terminalIsDark {
		share = 60
	}
	return color.RGBA{R: uint8(red * share / 100 >> 8), G: uint8(green >> 8), B: uint8(blue >> 8), A: 255}
}

// mixColors blends share percent of b into a.
func mixColors(a, b color.Color, share uint32) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	mix := func(x, y uint32) uint8 { return uint8((x*(100-share) + y*share) / 100 >> 8) }
	return color.RGBA{R: mix(ar, br), G: mix(ag, bg), B: mix(ab, bb), A: 255}
}

func projectSelectionStyle() lipgloss.Style {
	ld := lipgloss.LightDark(terminalIsDark)
	return lipgloss.NewStyle().Bold(true).
		Foreground(ld(lipgloss.Color("#204D74"), lipgloss.Color("#C3E1FF"))).
		Background(ld(lipgloss.Color("#C8DFF6"), lipgloss.Color("#324E69")))
}

func (m AppModel) projectLayoutSwitch(p *projectPanel, width int) string {
	layoutKey, pinKey := "M-L", "M-A"
	if m.projectSearchFocused() && m.search.field == hitsField {
		layoutKey, pinKey = "L", "A"
	}
	p.switchKeyWidth = len(layoutKey)
	// Reserve the two pill edges, the space before the shortcut and the shortcut.
	labelsWidth := width - 3 - p.switchKeyWidth
	var pin string
	if len(m.projectPinnablePaths()) > 0 && labelsWidth >= len("TL")+6 {
		mark := m.pinMark(m.projectResultsPinned(), terminalIsDark)
		style := inactiveTabStyle.Padding(0).Foreground(pinColor(terminalIsDark))
		p.pinEnd = width
		pin = " " + inlineBackground(style, mark+style.Render(" All"))
		if labelsWidth >= len("TreeList")+ansi.StringWidth(pin)+1+len(pinKey) {
			pin += " " + modalBtnNormalKey.Render(pinKey)
		}
		pinWidth := ansi.StringWidth(pin)
		labelsWidth -= pinWidth
		width -= pinWidth
		p.pinStart = width + 1
	}
	tree, list := m.icons.Label(icons.Outline, "Tree"), m.icons.Label(icons.ListFlat, "List")
	if labelsWidth < 2*ansi.StringWidth(tree)+2 {
		tree, list = "Tree", "List"
	}
	if labelsWidth < len("TreeList") {
		tree, list = "T", "L"
	}
	if labelsWidth >= 2*ansi.StringWidth(tree)+2 {
		tree, list = tree+" ", " "+list
	}
	normal := inactiveTabStyle.Padding(0)
	selected := projectSelectionStyle()
	left, right := selected, normal
	if m.search.layout == 1 {
		left, right = right, left
	}
	p.halfWidth = ansi.StringWidth(tree) + 1
	control := m.edge(icons.PillLeft, left.GetBackground(), lipgloss.NewStyle()) +
		left.Render(tree) + right.Render(list) +
		m.edge(icons.PillRight, right.GetBackground(), lipgloss.NewStyle()) +
		" " + modalBtnNormalKey.Render(layoutKey)
	rule := m.paneRail(commentPane)
	space := width - ansi.StringWidth(control)
	if space >= 2 {
		p.switchStart = 2
		control = rule.Render("─ ") + control
		space -= 2
	}
	if space > 0 {
		control += rule.Render(" " + strings.Repeat("─", space-1))
	}
	return control + pin
}

// Only merge a directory and its sole child when the rendered label fits.
// Keep the original rows so resizing or folding can split the path again.
func (m AppModel) compactEntry(entries []resultEntry, i, depth, width int) (resultEntry, int) {
	e := entries[i]
	e.depth = depth
	for e.isDir && !e.collapsed && i+1 < len(entries) {
		child := entries[i+1]
		if !child.isDir || child.end != e.end {
			break
		}
		child.name = e.name + "/" + child.name
		child.depth = depth
		if depth*treeIndent+ansi.StringWidth(m.treeEntryText(child.treeRow)) > width {
			break
		}
		e = child
		i++
	}
	return e, i
}

type resultEntry struct {
	treeRow
	first, end int
}

func (s *projectSearch) buildTree(hits []projectHit) {
	var paths []string
	files := make(map[string][]projectHit)
	for _, hit := range hits {
		if _, ok := files[hit.path]; !ok {
			paths = append(paths, hit.path)
		}
		files[hit.path] = append(files[hit.path], hit)
	}
	s.hits = nil
	s.entries = nil
	s.paths = make([]string, 0, len(paths))
	if len(paths) == 0 {
		return
	}
	root := buildFileTree(paths)
	root.name, root.path = filepath.Base(s.root), "."
	tree := &treeNode{children: []*treeNode{root}}
	var dirs []int
	for _, row := range visibleTreeRows(tree, nil) {
		dirs = dirs[:row.depth]
		first := len(s.hits)
		if row.isDir {
			dirs = append(dirs, len(s.entries))
		} else {
			path := paths[row.tabIndex]
			s.paths = append(s.paths, filepath.Join(s.root, path))
			s.hits = append(s.hits, files[path]...)
			for _, d := range dirs {
				s.entries[d].end = len(s.hits)
			}
		}
		row.name, row.tabIndex = browserLabel(row.name), -1
		s.entries = append(s.entries, resultEntry{row, first, len(s.hits)})
	}
}

func (s *projectSearch) movedHit(step int) int {
	if s.layout != 0 || !slices.ContainsFunc(s.entries, func(e resultEntry) bool { return e.collapsed }) {
		return max(0, min(s.selected+step, len(s.hits)-1))
	}

	// Count only visible matches, even when the current selection was folded.
	var visible []int
	skip := 0
	for _, e := range s.entries {
		if e.first < skip {
			continue
		}
		if e.collapsed {
			skip = e.end
		} else if !e.isDir {
			for i := e.first; i < e.end; i++ {
				visible = append(visible, i)
			}
		}
	}
	pos, found := slices.BinarySearch(visible, s.selected)
	if !found {
		if step < 0 && pos == 0 || step > 0 && pos == len(visible) {
			return s.selected
		}
		if step > 0 {
			pos--
		}
	}
	return visible[max(0, min(pos+step, len(visible)-1))]
}

func (m AppModel) projectPinMarks() map[string]string {
	marks := make(map[string]string)
	pin := m.pinMark(true, terminalIsDark)
	for i := range m.tabs {
		if m.tabs[i].pinned {
			marks[m.tabs[i].path] = pin
		}
	}
	return marks
}

func (m AppModel) treePage(width, height int, add func(int, string)) {
	if height < 1 {
		return
	}
	s := m.search
	pins := m.projectPinMarks()
	type line struct {
		field int
		text  string
	}
	var page, parents []line
	flush := func() {
		for _, l := range page {
			add(l.field, l.text)
		}
	}
	skip := 0
	var depths []int
	for i := 0; i < len(s.entries); i++ {
		if s.entries[i].first < skip {
			continue
		}
		rawDepth := s.entries[i].depth
		depths = depths[:rawDepth]
		depth := 0
		if rawDepth > 0 {
			depth = depths[rawDepth-1] + 1
		}
		e, last := m.compactEntry(s.entries, i, depth, width)
		for range last - i + 1 {
			depths = append(depths, depth)
		}
		i = last
		indent := strings.Repeat(" ", min(e.depth*treeIndent, max(0, width-6)))
		var pin string
		room := width - len(indent)
		if !e.isDir && width >= 4 {
			room-- // Keep the same wrap points with and without a pin.
			pin = pins[filepath.Join(s.root, s.hits[e.first].path)]
		}
		var head []line
		for _, part := range strings.Split(ansi.Hardwrap(m.treeEntryText(e.treeRow), room, true), "\n") {
			head = append(head, line{fileHeading - i, indent + part})
		}
		if pin != "" {
			last := &head[len(head)-1]
			last.text += strings.Repeat(" ", max(1, width+1-ansi.StringWidth(last.text+pin))) + pin
		}
		if e.isDir && !e.collapsed {
			parents = append(parents, head...)
			continue
		}
		for index := e.first; ; {
			header := append(parents, head...)
			parents = nil
			need := len(header)
			if !e.collapsed {
				need++
			}
			if len(page)+need > height {
				if index > s.selected {
					flush()
					return
				}
				page = nil
			}
			page = append(page, header[max(0, need-height):]...)
			if e.collapsed {
				skip = e.end
				break
			}
			for index < e.end && len(page) < height {
				page = append(page, line{hitsField + index, s.hitRow(index, width, indent+" ", " ")})
				index++
			}
			if index >= e.end {
				break
			}
		}
	}
	flush()
}

func (m AppModel) listPage(width, height int, add func(int, string)) {
	s := m.search
	pins := m.projectPinMarks()
	if height < 1 || len(s.hits) == 0 {
		return
	}
	// Reserve a match with each heading and repeat the path on continuation pages.
	var page []int
files:
	for i, entry := range s.entries {
		if entry.isDir {
			continue
		}
		for index := entry.first; index < entry.end; index++ {
			if len(page) == height || index == entry.first && len(page)+2 > height {
				if index > s.selected {
					break files
				}
				page = page[:0]
			}
			if height > 1 && (len(page) == 0 || index == entry.first) {
				page = append(page, fileHeading-i)
			}
			page = append(page, hitsField+index)
		}
	}
	rule := lipgloss.NewStyle().Foreground(textSecondary)
	title := lipgloss.NewStyle().Foreground(warning).Italic(true)
	for _, field := range page {
		if field >= hitsField {
			add(field, s.hitRow(field-hitsField, width, "", ": "))
			continue
		}
		entry := s.entries[fileHeading-field]
		path := s.hits[entry.first].path
		name := browserLabel(path)
		pin := pins[filepath.Join(s.root, path)]
		nameWidth := width
		if width < 4 {
			pin = ""
		} else {
			nameWidth-- // Leave a gap before the pin, including on hover.
		}
		room := width - ansi.StringWidth(pin)
		if pin != "" {
			pin = " " + pin
		}
		if width < 6 {
			name = truncateLeftToWidth(name, nameWidth)
			add(field, title.Render(name)+strings.Repeat(" ", room-ansi.StringWidth(name))+pin)
			continue
		}
		name = truncateLeftToWidth(name, nameWidth-3)
		tail := ""
		if gap := room - 3 - ansi.StringWidth(name); gap > 0 {
			tail = " " + strings.Repeat("─", gap-1)
		}
		add(field, rule.Render("── ")+title.Render(name)+rule.Render(tail)+pin)
	}
}

func (s *projectSearch) hitRow(index, width int, indent, separator string) string {
	hit := s.hits[index]
	selected := index == s.selected
	style := lineNumStyle
	if selected {
		style = cursorLineNumStyle
	}
	prefix := indent + style.Width(0).Render(fmt.Sprintf("L%d", hit.line)) + separator
	text := prefix + hit.excerpt(width-ansi.StringWidth(prefix))
	if selected {
		text = inlineBackground(lipgloss.NewStyle().Background(buttonBackground), text+strings.Repeat(" ", max(0, width-ansi.StringWidth(text))))
	}
	return ansi.Truncate(text, width, "")
}

func (hit projectHit) excerpt(width int) string {
	if width <= 0 {
		return ""
	}
	clean := func(text string) string {
		return browserLabel(strings.ReplaceAll(text, "\t", " "))
	}
	if len(hit.matches) == 0 || hit.matches[0].Start > len(hit.text) {
		return ansi.Truncate(clean(hit.text), width, "…")
	}
	pos := hit.matches[0].Start
	before := clean(strings.TrimLeftFunc(hit.text[:pos], unicode.IsSpace))
	var rest strings.Builder
	style := sourceJumpColumnStyle().Bold(true)
	for _, match := range hit.matches {
		if match.Start < pos || match.End <= match.Start || match.End > len(hit.text) {
			continue
		}
		rest.WriteString(clean(hit.text[pos:match.Start]))
		rest.WriteString(style.Render(clean(hit.text[match.Start:match.End])))
		pos = match.End
	}
	rest.WriteString(clean(hit.text[pos:]))
	if n := ansi.StringWidth(rest.String()); ansi.StringWidth(before)+n > width {
		// Keep a cell for the leading ellipsis even when the match fills the row.
		before = truncateLeftToWidth(before, max(1, min(width/3, width-n)))
	}
	return ansi.Truncate(before+rest.String(), width, "…")
}

type projectLabel struct {
	index, left, right int
}

// Keep whole labels around the selected type, or the most recent ones
// beside the cursor while typing.  Reserve at least one cell for input.
func (m AppModel) projectLabels(p *projectPanel, left, width int, focused bool) string {
	s := m.search
	if len(s.labels) == 0 || width < 5 {
		return ""
	}
	target := len(s.labels) - 1
	if s.labelFocus != 0 {
		target = s.labelFocus - 1
	} else {
		width -= min(ansi.StringWidth(s.inputs[2].Value()), width/2, width-5)
	}
	first, last := target, target+1
	free := width - 1 - 3 - ansi.StringWidth(s.labels[target])
	for first > 0 && free >= 3+ansi.StringWidth(s.labels[first-1]) {
		first--
		free -= 3 + ansi.StringWidth(s.labels[first])
	}
	for last < len(s.labels) && free >= 3+ansi.StringWidth(s.labels[last]) {
		free -= 3 + ansi.StringWidth(s.labels[last])
		last++
	}
	var tags strings.Builder
	if first > 0 && free > 0 {
		tags.WriteString("…")
		left++
		free--
	}
	ld := lipgloss.LightDark(terminalIsDark)
	for i := first; i < last; i++ {
		name := ansi.Truncate(s.labels[i], width-4, "…")
		// Entered types look the same whether or not the field has focus.
		style := lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#4876A8"), lipgloss.Color("#85B2E3")))
		ink := ld(lipgloss.Color("#FFFFFF"), lipgloss.Color("#102945"))
		if focused && s.labelFocus == i+1 {
			style = style.Bold(true).Foreground(projectSelectionStyle().GetForeground())
			ink = projectSelectionStyle().GetBackground()
		}
		tag := m.renderTag(name, style, ink)
		right := left + ansi.StringWidth(tag)
		p.labels = append(p.labels, projectLabel{i, left, right})
		tags.WriteString(tag + " ")
		left = right + 1
	}
	if last < len(s.labels) && free > 0 {
		tags.WriteString("…")
	}
	return tags.String()
}

func (m *AppModel) updateProjectHover(mouse tea.Mouse) {
	m.projectHover = nil
	if m.sidebarView == projectSearchView && m.modal == noModal && !m.isearch.active {
		left, top, right, bottom := m.commentBounds()
		if mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
			m.projectHover = &mouse
		}
	}
}

func (m AppModel) projectHoverLine(entry resultEntry, text string, width int) string {
	if entry.isDir || width < 4 {
		return text
	}
	s := m.search
	if s.review != nil && !m.canPinReviewSearchFile(filepath.Join(s.root, s.hits[entry.first].path)) {
		return text
	}
	i := m.browserTabIndex(filepath.Join(s.root, s.hits[entry.first].path))
	if i >= 0 && m.tabs[i].pinned {
		return text
	}
	text = ansi.Truncate(text, width-1, "")
	return text + strings.Repeat(" ", width-ansi.StringWidth(text)) + m.pinMark(false, terminalIsDark)
}

func (m AppModel) projectLayout() projectPanel {
	s := m.search
	left, top, _, _ := m.commentBounds()
	left += paneHorizontalPadding
	w, h := max(1, m.commentPanelWidth()-4), m.commentViewport.Height()
	p := projectPanel{}
	var lines []string
	focused := m.projectSearchFocused()
	add := func(field int, text string) {
		limit := w
		if field <= fileHeading {
			// Add the hover mark after wrapping so it cannot shift the rows.
			limit++
			if m.projectHover != nil && m.projectHover.Y == top+len(lines) {
				text = m.projectHoverLine(s.entries[fileHeading-field], text, w)
			}
		}
		lines = append(lines, ansi.Truncate(text, limit, ""))
		p.rows = append(p.rows, field)
	}
	input := func(field int, label, placeholder string, editor lineEditor) {
		width := max(1, w-ansi.StringWidth(label))
		start := left + ansi.StringWidth(label)
		current := focused && s.field == field
		// The field being edited takes the plain gray, which reads as focus
		// next to the content cursor; the others recede.
		style := lipgloss.NewStyle().Foreground(textPrimary).Background(buttonBackground)
		if !current {
			style = style.Background(idleInputBackground())
		}
		var tags string
		if field == typeField {
			tags = m.projectLabels(&p, start, width, current)
		}
		offset := ansi.StringWidth(tags)
		width -= offset
		value, x := editor.view(width, placeholder)
		if current {
			p.width, p.left = width, start+offset
			if s.labelFocus == 0 {
				p.cursor = tea.NewCursor(p.left+x, top+len(lines))
			}
		}
		if editor.Value() == "" {
			// A placeholder stays well below the text a user types.
			faint := mixColors(style.GetBackground(), textSecondary, 45)
			value = lipgloss.NewStyle().Foreground(faint).Render(ansi.Strip(value))
		}
		value += strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
		add(field, isearchPromptStyle.Render(label)+inlineColors(style, tags+value, true))
	}
	input(queryField, "Find ", "Pattern", s.inputs[0])
	// The Mode row is a bar in the footer's colors, as wide as the inputs.
	// Each part takes its own click, and a part that does not fit starts the
	// next row.
	bar := footerActionStyle.Padding(0)
	separator, gap := bar.Foreground(footerActionDivider).Render(m.icons.Glyph(icons.DividerSlash, "/")), ""
	if m.icons {
		gap = " "
	}
	line, x := isearchPromptStyle.Render("Mode "), 5
	flush := func() {
		add(modeButton, line+bar.Render(strings.Repeat(" ", max(0, w-x))))
		line, x = "     ", 5
	}
	for i, part := range []struct{ key, text string }{
		{"i", renderCaseMark(m.icons, bar, s.caseMode())},
		// Padding keeps the mode bar stable when modes change.
		{"cycle", bar.Render(fmt.Sprintf("%-6s", [...]string{"Regexp", "Fixed", "Word"}[s.mode]))},
	} {
		lead := bar.Render(gap) + separator + bar.Render(gap)
		if i == 1 {
			// The case mark brings its own trailing space.
			lead = separator + bar.Render(gap)
		}
		if i == 0 || x+ansi.StringWidth(lead+part.text) > w && x > 5 {
			if i > 0 {
				flush()
			}
			lead = bar.Render(" ")
		}
		end := x + ansi.StringWidth(lead+part.text)
		p.controls = append(p.controls, projectControl{part.key, len(lines), x, end})
		line, x = line+lead+part.text, end
	}
	flush()
	input(globField, "Glob ", "*", s.inputs[1])
	input(typeField, "Type ", "", s.inputs[2])
	if len(s.hits) > 0 {
		p.footer = fmt.Sprintf("%d/%d", s.selected+1, len(s.hits))
		if files := len(s.paths); files > 0 {
			label := fmt.Sprintf(" · %d files", files)
			if files == 1 {
				label = " · 1 file"
			}
			if ansi.StringWidth(p.footer+label) <= w {
				p.footer += label
			}
		}
	}
	if s.status != "" {
		parts := strings.Split(strings.TrimSpace(s.status), "\n")
		if p.footer != "" {
			p.footer += " · "
		}
		p.footer += browserLabel(parts[len(parts)-1])
	}
	status := ""
	if button := m.sidebarIgnoredButton(); button != "" && h > 1 &&
		ansi.StringWidth(p.footer)+2 > m.commentPanelWidth()-2-ansi.StringWidth(button) && p.footer != "" {
		// The visibility control stays in the border at narrow widths. Keep
		// the result count and status readable on the last row of the pane.
		status, p.footer = p.footer, ""
		h--
	}
	if h > len(lines)+1 {
		add(layoutButton, m.projectLayoutSwitch(&p, w))
	}
	if len(lines) >= h {
		start := 0
		if s.field == hitsField && len(s.hits) > 0 {
			start = len(lines) - max(0, h-1)
		} else if focused {
			for i, field := range p.rows {
				if field == s.field {
					start = max(0, i-h+1)
					break
				}
			}
		}
		if p.cursor != nil {
			p.cursor.Y -= start
		}
		end := min(len(lines), start+max(0, h))
		for i := range p.controls {
			p.controls[i].row -= start
		}
		lines, p.rows = lines[start:end], p.rows[start:end]
	}
	room := h - len(lines)
	p.resultHeight = room
	resultTop := len(lines)
	if s.layout == 0 {
		m.treePage(w, room, add)
	} else {
		m.listPage(w, room, add)
	}
	first, last := -1, -1
	for _, field := range p.rows[resultTop:] {
		if field >= hitsField {
			if first < 0 {
				first = field - hitsField
			}
			last = field - hitsField
		}
	}
	if first >= 0 && last-first+1 < len(s.hits) {
		// Scale the thumb to the visible matches, excluding form rows and headings.
		visible := last - first + 1
		p.thumb = newScrollThumb(resultTop, (room*len(s.hits)+visible-1)/visible, room, room*first/visible)
	}
	if status != "" {
		for len(lines) < h {
			add(statusRow, "")
		}
		add(statusRow, footerNoticeStyle.Render(ansi.Truncate(status, w, "…")))
	}
	p.body = strings.Join(lines, "\n")
	if p.cursor != nil && s.field == typeField && s.menu.active() {
		c := s.menu
		bottom := top + h
		y := p.cursor.Y
		rows := min(completionMenuRows, max(y-top, bottom-y-1)-2)
		if rows > 0 && w >= 5 {
			p.menuOffset = max(c.offset, c.selected-rows+1)
			menu := renderCompletionMenuRows(c.items, c.selected, p.menuOffset, w, rows)
			p.menu, p.menuRect = placeCompletionMenu(menu, p.left, y, left+w, bottom)
		}
	}
	return p
}
func (m *AppModel) projectMouse(mouse tea.Mouse) (bool, tea.Cmd) {
	if !m.canProjectSearch() || m.modal != noModal || m.isearch.active || !m.sidebarVisible() {
		return false, nil
	}
	left, top, right, bottom := m.commentBounds()
	if mouse.Button == tea.MouseLeft && m.ignoredButtonRect().contains(mouse) {
		m.flashActionRect(m.ignoredButtonRect())
		return true, m.toggleIgnoredFiles()
	}
	s := m.search
	if mouse.Button == tea.MouseLeft && m.projectSearchFocused() && s.field == typeField &&
		(mouse.X < left || mouse.X >= right || mouse.Y < top || mouse.Y >= bottom) {
		s.discardUnknownType()
	}
	if mouse.X < left || mouse.X >= right {
		return false, nil
	}
	if mouse.Y == top-1 && mouse.Button == tea.MouseLeft {
		if view, ok := m.sidebarTabAt(mouse.X); ok {
			if view == projectSearchView {
				return true, m.openProjectSearch()
			}
			if m.browser != nil {
				s.stop()
			}
			m.sidebarView, m.focused = view, commentPane
			m.updateCommentSidebar()
			m.rebuildContent()
			return true, nil
		}
	}
	if s == nil || m.sidebarView != projectSearchView || mouse.Y < top || mouse.Y >= bottom {
		return false, nil
	}
	panel := m.projectLayout()
	if panel.menuRect.contains(mouse) {
		var cmd tea.Cmd
		switch mouse.Button {
		case tea.MouseWheelDown:
			s.menu.move(1)
		case tea.MouseWheelUp:
			s.menu.move(-1)
		case tea.MouseLeft:
			s.menu.click(mouse, panel.menuRect, panel.menuOffset, func() { cmd = s.acceptType() })
		}
		return true, cmd
	}
	if mouse.Button == tea.MouseWheelDown || mouse.Button == tea.MouseWheelUp {
		if len(s.hits) == 0 {
			return true, nil
		}
		delta := 1
		if mouse.Button == tea.MouseWheelUp {
			delta = -1
		}
		m.focused = commentPane
		s.focus(hitsField)
		return true, m.previewProjectHit(s.movedHit(delta))
	}
	y := mouse.Y - top
	if y >= len(panel.rows) {
		return true, nil
	}
	field := panel.rows[y]
	if field <= fileHeading {
		if mouse.Button == tea.MouseLeft {
			entry := &s.entries[fileHeading-field]
			if !entry.isDir && mouse.X == right-1 {
				m.flashActionRect(mouseRect{left: mouse.X, right: right, top: mouse.Y, bottom: mouse.Y + 1})
				return true, m.toggleProjectFilePin(filepath.Join(s.root, s.hits[entry.first].path))
			}
			m.focused = commentPane
			s.focus(hitsField)
			if entry.isDir {
				entry.collapsed = !entry.collapsed
				return true, m.recordProjectSearch()
			} else {
				return true, m.previewProjectHit(entry.first)
			}
		}
		return true, nil
	}
	if mouse.Button != tea.MouseLeft {
		return true, nil
	}
	if field >= hitsField {
		index := field - hitsField
		m.focused = commentPane
		s.focus(hitsField)
		return true, m.previewProjectHit(index)
	}
	m.focused = commentPane
	switch field {
	case statusRow:
		return true, nil
	case modeButton:
		x := mouse.X - left - paneHorizontalPadding
		for _, c := range panel.controls {
			if c.row == y && x >= c.left && x < c.right {
				return true, s.toggleMode(c.key)
			}
		}
	case layoutButton:
		x := mouse.X - left - paneHorizontalPadding
		if panel.pinStart > 0 && x >= panel.pinStart && x < panel.pinEnd {
			start := left + paneHorizontalPadding
			m.flashActionRect(mouseRect{left: start + panel.pinStart, right: start + panel.pinEnd, top: mouse.Y, bottom: mouse.Y + 1})
			return true, m.toggleProjectPins()
		}
		x -= panel.switchStart
		end := 2 * panel.halfWidth
		if x >= 0 && x < end && x/panel.halfWidth != s.layout || x > end && x <= end+panel.switchKeyWidth {
			s.nextLayout()
		}
	default:
		s.focus(field)
		if field == typeField {
			for _, label := range panel.labels {
				if mouse.X >= label.left && mouse.X < label.right {
					s.inputs[2].SetCursor(0)
					s.labelFocus = label.index + 1
					return true, nil
				}
			}
		}
		panel = m.projectLayout()
		s.editor().click(mouse.X-panel.left, panel.width)
	}
	return true, nil
}
