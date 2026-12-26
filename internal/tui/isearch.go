package tui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/dlclark/regexp2/v2"

	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/searchhistory"
)

// isearchMatchTimeout bounds one match attempt.  Backtracking lets queries
// use backreferences and lookaround, but a catastrophic pattern must not
// freeze the TUI.
var isearchMatchTimeout = 100 * time.Millisecond

// searchRegexp is a compiled query.  Once an attempt times out, matching
// stops for the rest of that query, so the delay is paid once per edit
// rather than on every line.
type searchRegexp struct {
	re       *regexp2.Regexp
	timedOut atomic.Bool
}

// compileSearch compiles a pattern in RE2-compatible syntax extended with
// backreferences and lookaround.
func compileSearch(pattern string) (*searchRegexp, error) {
	re, err := regexp2.Compile(pattern, regexp2.RE2)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = isearchMatchTimeout
	return &searchRegexp{re: re}, nil
}

// find returns the first match in s as byte offsets.
func (r *searchRegexp) find(s string) []int {
	if r.timedOut.Load() {
		return nil
	}
	m, err := r.re.FindStringMatch(s)
	if err != nil {
		r.timedOut.Store(true)
		return nil
	}
	if m == nil {
		return nil
	}
	start, length := m.ByteRange()
	return []int{start, start + length}
}

// findAll returns the nonempty matches in s as byte offsets; empty matches
// cannot be shown or stepped over.
func (r *searchRegexp) findAll(s string) [][]int {
	if r.timedOut.Load() {
		return nil
	}
	var locs [][]int
	m, err := r.re.FindStringMatch(s)
	for m != nil && err == nil {
		if start, length := m.ByteRange(); length > 0 {
			locs = append(locs, []int{start, start + length})
		}
		m, err = r.re.FindNextMatch(m)
	}
	if err != nil {
		r.timedOut.Store(true)
		return nil
	}
	return locs
}

// isearchMatch locates a match among a tab's visual lines.  Matches stay
// within one line.
type isearchMatch struct {
	tab     int
	ref     lineRef
	index   int // position in visualLines
	start   int // byte offset in the line text with tabs expanded
	end     int
	ordinal int // position among the matches on the same line
}

// isearchMode selects how a query is matched.  The zero value is regexp.
type isearchMode int

const (
	isearchRegexp isearchMode = iota
	isearchLiteral
	isearchWord
)

type isearchMouseAction int

const (
	isearchStart isearchMouseAction = iota + 1
	isearchPrevious
	isearchNext
	isearchKeep
	isearchCancel
	isearchInput
	isearchCaseFold
	isearchFiles
	isearchEdit
	isearchCopy
	isearchLoadPage
	isearchSkipPage
)

type isearchMouseRegion struct {
	rect   mouseRect
	action isearchMouseAction
}

func (action isearchMouseAction) isButton() bool {
	return action != 0 && action != isearchInput
}

func (m AppModel) isearchWidth() int {
	if m.isearch.target.modalSearch() {
		return m.modalInnerWidth()
	}
	return m.width
}

func (m AppModel) isearchBorder(width, top int, fill string, rail lipgloss.Style) (string, []isearchMouseRegion) {
	type button struct {
		label, compact string
		action         isearchMouseAction
	}
	caseIcon := m.icons.Glyph(icons.SearchCase, "Aa")
	scopeIcon := m.icons.Glyph(icons.SearchScope, "🔭")
	scope := "file"
	if m.isearchAllFiles() {
		scope = "multi"
	}
	cancel := m.icons.Glyph(icons.SearchCancel, "⟲")
	edit := m.icons.Glyph(icons.Edit, "✎")
	close := m.icons.Glyph(icons.Close, "×")
	buttons := []button{
		{cancel, cancel, isearchCancel},
		{caseIcon, caseIcon, isearchCaseFold},
		{edit, edit, isearchEdit},
		{"↑", "↑", isearchPrevious},
		{"↓", "↓", isearchNext},
	}
	if m.isearch.target == searchFiles && !m.isStoryViewer() {
		buttons = append(buttons, button{scopeIcon + scope, scopeIcon, isearchFiles})
	}
	buttons = append(buttons, button{close, close, isearchKeep})
	if m.isearchPagePrompt() && !m.isearch.editing {
		buttons = []button{{"Yes", "y", isearchLoadPage}, {"No", "n", isearchSkipPage}}
	} else if m.isearch.editing && m.isearchInput.hasSelection() {
		buttons = append(buttons, button{"Copy", "Y", isearchCopy})
	}

	background := inlineCommentHeaderBackground()
	style := commentNavButtonStyle.Background(background)
	var labels []string
	total := 0
	render := func(b button, text string) string {
		if b.action == isearchCaseFold {
			return renderCaseMark(m.icons, style, m.isearch.caseMode())
		}
		return style.Render(text)
	}
	for _, b := range buttons {
		label := renderPill(m.icons, background, rail, render(b, b.label))
		labels = append(labels, label)
		total += ansi.StringWidth(label)
	}
	if total+len(labels)-1 > width {
		total = 0
		for i, b := range buttons {
			labels[i] = render(b, b.label)
			total += ansi.StringWidth(b.label)
		}
	}
	if total+len(labels)-1 > width {
		total = 0
		for i, b := range buttons {
			labels[i] = render(b, b.compact)
			total += ansi.StringWidth(b.compact)
		}
	}
	line, rects := placeBorderButtons(labels, total, width, top, fill, rail)
	regions := make([]isearchMouseRegion, len(rects))
	for i, rect := range rects {
		regions[i] = isearchMouseRegion{rect: rect, action: buttons[i].action}
	}
	return line, regions
}

// placeBorderButtons centers rendered buttons on a border row of the given
// width, dropping those at the end that do not fit.  total is the buttons'
// combined width.
func placeBorderButtons(labels []string, total, width, top int, fill string, rail lipgloss.Style) (string, []mouseRect) {
	gap := 1
	if total+len(labels)-1 > width {
		gap = 0
	}
	for total > width && len(labels) > 0 {
		total -= ansi.StringWidth(labels[len(labels)-1])
		labels = labels[:len(labels)-1]
	}
	total += gap * max(0, len(labels)-1)
	x := (width - total) / 2
	var out strings.Builder
	var rects []mouseRect
	out.WriteString(rail.Render(strings.Repeat(fill, x)))
	for i, label := range labels {
		if i > 0 && gap > 0 {
			out.WriteString(rail.Render(fill))
			x++
		}
		end := x + ansi.StringWidth(label)
		out.WriteString(label)
		rects = append(rects, mouseRect{left: x, right: end, top: top, bottom: top + 1})
		x = end
	}
	out.WriteString(rail.Render(strings.Repeat(fill, width-x)))
	return out.String(), rects
}

// Put the controls inside the existing frame, keeping the query in the echo area.
func (m AppModel) renderISearchFrame(screen string, footerTop int, layout *renderedScreenLayout) string {
	viewer := m.activePaneSearch()
	if viewer == nil || m.modal != noModal {
		return screen
	}
	left, width, row, pane := 1, m.contentPaneWidth()-2, footerTop-1, contentPane
	switch {
	case (viewer.isearch.target.sidebar() || viewer.isStoryViewer()) && m.sidebarVisible():
		left, width, pane = m.contentPaneWidth()+1, m.commentPanelWidth()-2, commentPane
	case viewer.isearch.target == searchCommitLog:
		left, width, row, pane = 1, m.width-2, m.headerHeight()-1, commitPane
	}
	if width > 0 && row >= 0 && row < m.height {
		rail := m.paneRail(contentPane)
		if pane != contentPane {
			rail = lipgloss.NewStyle().Foreground(commentFocusedBorderColor)
		}
		border := m.paneBorder(pane)
		line, regions := viewer.isearchBorder(width, row, border.Bottom, rail)
		rows := strings.Split(screen, "\n")
		if row < len(rows) {
			rows[row] = ansi.Cut(rows[row], 0, left) + line + ansi.Cut(rows[row], left+width, m.width)
			screen = strings.Join(rows, "\n")
			for _, region := range regions {
				region.rect.translate(left, 0)
				layout.isearchRegions = append(layout.isearchRegions, region)
			}
		}
	}
	if !viewer.isearchPagePrompt() {
		_, x := viewer.isearchPrompt()
		layout.isearchCursor = tea.NewCursor(x, footerTop)
		layout.isearchRegions = append(layout.isearchRegions, isearchMouseRegion{
			rect: mouseRect{left: 0, right: m.width, top: footerTop, bottom: footerTop + 1}, action: isearchInput,
		})
	}
	return screen
}

func (m *AppModel) handleISearchMouse(mouse tea.Mouse) (bool, tea.Cmd) {
	if m.modal != noModal || mouse.Button != tea.MouseLeft {
		return false, nil
	}
	viewer := m.activePaneSearch()
	if viewer == nil {
		return false, nil
	}
	screen, layout := m.renderReviewScreen()
	for _, region := range layout.isearchRegions {
		if !region.rect.contains(mouse) {
			continue
		}
		if region.action.isButton() {
			m.flashActionRegions(screen, []mouseRect{region.rect})
		}
		viewer.killRing = m.killRing
		cmd := viewer.applyISearchMouse(region.action, mouse.X)
		m.killRing = viewer.killRing
		return true, cmd
	}
	if target, ok := m.paneFocusAt(mouse); ok && target != m.currentPaneFocus() && m.canFocusPane(target, true) {
		return true, m.focusPane(target)
	}
	if viewer != m {
		return false, viewer.exitISearch(false)
	}
	return m.isearchPagePrompt(), nil
}

func (m *AppModel) applyISearchMouse(action isearchMouseAction, x int) tea.Cmd {
	var cmd tea.Cmd
	if m.isearch.editing && action != isearchInput && action != isearchCopy {
		m.finishISearchEdit(false)
		if action == isearchEdit {
			return nil
		}
	}
	switch action {
	case isearchStart:
		if !m.isearch.active {
			m.startISearch(true)
		}
	case isearchInput:
		if m.isearch.editing {
			left, width := m.isearchEditColumns()
			m.isearchInput.click(x-left, width)
		}
	case isearchCopy:
		cmd = m.copyLineEditorSelection(&m.isearchInput)
	case isearchEdit:
		cmd = m.startISearchEdit()
	case isearchPrevious:
		m.isearchRepeat(false)
	case isearchNext:
		m.isearchRepeat(true)
	case isearchLoadPage:
		cmd = m.loadISearchPage()
	case isearchSkipPage:
		m.skipISearchPage()
	case isearchKeep:
		cmd = m.exitISearch(false)
	case isearchCancel:
		cmd = m.exitISearch(true)
	case isearchCaseFold:
		m.isearch.prefix = false
		m.toggleISearch("i")
	case isearchFiles:
		m.isearch.prefix = false
		m.toggleISearch("m")
	}
	return cmd
}

// Only the file scope persists between searches.  History entries restore
// the matching mode and case setting for their own query.
type isearchOptions struct {
	mode     isearchMode
	caseFold bool // ignore case always, whatever the SmartCase switch says
	allFiles bool // search every tab, as Emacs multi-file isearch does
}

var isearchModeNames = map[isearchMode]string{isearchRegexp: "regexp", isearchLiteral: "literal", isearchWord: "word"}

func (mode isearchMode) String() string { return isearchModeNames[mode] }

// parseISearchMode reads a saved mode name; unknown names mean regexp.
func parseISearchMode(name string) isearchMode {
	for mode, known := range isearchModeNames {
		if known == name {
			return mode
		}
	}
	return isearchRegexp
}

type isearchTarget int

const (
	searchFiles isearchTarget = iota
	searchCommitLog
	searchFileTree
	searchOutline
	searchComments
	searchHelp
	searchEditor
)

func (t isearchTarget) modalSearch() bool { return t == searchHelp || t == searchEditor }

// isearchState holds an incremental search modeled on Emacs isearch: each
// edit searches again from the origin, and ctrl+s/ctrl+r step from the
// current match.
type isearchState struct {
	isearchOptions
	active       bool
	echoRows     int
	target       isearchTarget
	layout       *searchLayout
	editor       editorSearchIndex
	browser      *browserISearch
	folderStart  *folderISearch
	folderOrigin *folderSearchOrigin
	forward      bool
	prefix       bool // M-s was pressed and awaits a toggle key
	query        string
	history      []string      // queries before each typed or captured unit
	ring         int           // 1-based position from the newest recalled history entry, or 0
	editing      bool          // the query is being edited in a line editor
	re           *searchRegexp // nil while the query is empty or invalid
	invalid      bool
	failing      bool
	wrapped      bool
	found        bool
	match        isearchMatch
	count        int // matches in the searched tabs
	position     int // 1-based position of the current match, or 0
	files        int // tabs with matches
	file         int // 1-based position of the current match's tab among them

	originTab          int
	origin             lineRef
	originOnAnnotation bool
	originOnForm       bool
	originAnnoIdx      int
	originOffset       int
	// originColumn is where the search starts in the origin line, in the
	// searched text, and originPosition the position to restore on cancel.
	originColumn       int
	originPosition     lineColumn
	markdownRE         *searchRegexp
	markdownHighlights map[*markdownSource]map[int][]markdownSearchHighlight
}

// caseSensitive reports whether a query matches case sensitively: with smart
// case, only when it contains an uppercase letter outside a regexp escape,
// and always without it.
func (o isearchOptions) caseSensitive(query string) bool {
	if o.caseFold {
		return false
	}
	if !smartCase {
		return true
	}
	escaped := false
	for _, r := range query {
		switch {
		case escaped:
			escaped = false
		case r == '\\' && o.mode == isearchRegexp:
			escaped = true
		case unicode.IsUpper(r):
			return true
		}
	}
	return false
}

// compile builds the pattern for a query in the current mode.
func (o isearchOptions) compile(query string) (*searchRegexp, error) {
	pattern := query
	switch o.mode {
	case isearchLiteral:
		pattern = regexp.QuoteMeta(query)
	case isearchWord:
		pattern = wordPattern(query)
	}
	if !o.caseSensitive(query) {
		pattern = "(?i)" + pattern
	}
	return compileSearch(pattern)
}

// wordPattern matches the words of a query separated by any nonword
// characters, as Emacs word search does.  The last word may be incomplete
// until the query ends with a nonword character.
func wordPattern(query string) string {
	words := strings.FieldsFunc(query, func(r rune) bool { return !isSearchWordRune(r) })
	if len(words) == 0 {
		return `[^\x00-\x{10FFFF}]` // matches nothing
	}
	for i, word := range words {
		words[i] = regexp.QuoteMeta(word)
	}
	return strings.Join(words, `[^\pL\pN\pM_]+`)
}

func isSearchWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

// findMatches applies Unicode word boundaries outside the regexp engine,
// whose word boundaries only recognize ASCII characters.
func (s isearchState) findMatches(text string) [][]int {
	if s.re == nil {
		return nil
	}
	if s.mode != isearchWord {
		return s.re.findAll(text)
	}
	first, _ := utf8.DecodeRuneInString(s.query)
	last, _ := utf8.DecodeLastRuneInString(s.query)
	var locs [][]int
	for offset := 0; offset < len(text); {
		loc := s.re.find(text[offset:])
		if loc == nil {
			break
		}
		start, end := offset+loc[0], offset+loc[1]
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if end > start && (!isSearchWordRune(first) || !isSearchWordRune(before)) &&
			(isSearchWordRune(last) || !isSearchWordRune(after)) {
			locs = append(locs, []int{start, end})
			offset = end
		} else {
			// A rejected match may overlap a later valid one.
			_, size := utf8.DecodeRuneInString(text[start:])
			offset = start + size
		}
	}
	return locs
}

// isearchAllFiles reports whether the search covers every tab.  A selection
// cannot leave its file, so selecting confines the search to the origin.
func (m *AppModel) isearchAllFiles() bool {
	if m.isStoryViewer() {
		return false
	}
	s := &m.isearch
	if s.folderStart != nil {
		return s.allFiles && !m.tab().selecting
	}
	if s.browser != nil {
		return s.allFiles && !s.browser.hasSelection()
	}
	return s.target == searchFiles && s.allFiles && len(m.tabs) > 1 &&
		s.originTab >= 0 && s.originTab < len(m.tabs) && !m.tabs[s.originTab].selecting
}

// isearchMatches lists every match in display order: in the origin tab, or
// in every tab in tab order when searching all files.  While lines are
// selected, only lines on the selected side are searched.
func (m *AppModel) isearchMatches() []isearchMatch {
	if m.isearch.re == nil {
		return nil
	}
	if m.isearch.target.modalSearch() {
		return m.isearch.layoutMatches()
	}
	if m.isearch.target.sidebar() || m.isearch.target == searchCommitLog {
		var matches []isearchMatch
		add := func(i int, text string) {
			for ordinal, loc := range m.isearch.findMatches(text) {
				matches = append(matches, isearchMatch{tab: -1, index: i, ref: lineRef{line: i + 1}, start: loc[0], end: loc[1], ordinal: ordinal})
			}
		}
		if m.isearch.target == searchCommitLog {
			for i, span := range m.comparison.log.layout.textSpans {
				add(i, span.text)
			}
		} else {
			for i, text := range m.sidebarSearchLines() {
				add(i, text)
			}
		}
		if m.isearch.re.timedOut.Load() {
			return nil
		}
		return matches
	}
	if len(m.tabs) == 0 {
		return nil
	}
	tabs := []int{m.isearch.originTab}
	if m.isearch.browser == nil && m.isearchAllFiles() {
		tabs = make([]int, len(m.tabs))
		for i := range tabs {
			tabs[i] = i
		}
	}
	var matches []isearchMatch
	for _, tab := range tabs {
		t := &m.tabs[tab]
		if !t.searchFile || t.pinned || tab == m.isearch.originTab {
			matches = append(matches, m.isearchTabMatches(t, tab)...)
		}
	}
	if m.isearch.re.timedOut.Load() {
		return nil
	}
	return matches
}

func (m *AppModel) isearchTabMatches(t *FileTab, tab int) []isearchMatch {
	if t.doc == nil || t.isBinary {
		return nil
	}
	var matches []isearchMatch
	text := isearchLineText(t)
	for i, ref := range m.visualLines(t) {
		if t.selecting && t.extendingLineSelection(ref) != "" {
			continue
		}
		for ordinal, loc := range m.isearch.findMatches(text(ref)) {
			matches = append(matches, isearchMatch{tab: tab, ref: ref, index: i, start: loc[0], end: loc[1], ordinal: ordinal})
		}
	}
	return matches
}

// isearchLineText returns a lookup for the searched text of a tab's lines,
// with tabs expanded as displayed.
func isearchLineText(t *FileTab) func(lineRef) string {
	deleted := make(map[int]string)
	for _, dels := range t.deletedAfter {
		for _, del := range dels {
			deleted[del.OldLineNum] = del.Content
		}
	}
	return func(ref lineRef) string {
		if ref.side == "" {
			return displaySourceText(t.doc.LineAt(ref.line))
		}
		return displaySourceText(deleted[ref.line])
	}
}

func (a isearchMatch) before(b isearchMatch) bool {
	return a.compare(b) < 0
}

func (a isearchMatch) compare(b isearchMatch) int {
	return cmp.Or(cmp.Compare(a.tab, b.tab), cmp.Compare(a.index, b.index),
		cmp.Compare(a.ref.line, b.ref.line), cmp.Compare(a.start, b.start))
}

// originIndex returns the visual position of the search origin in its tab,
// or -1 before the first line.
func (m *AppModel) originIndex() int {
	if m.isearch.target != searchFiles {
		return m.isearch.origin.line - 1
	}
	if len(m.tabs) == 0 {
		return -1
	}
	for i, ref := range m.visualLines(&m.tabs[m.isearch.originTab]) {
		if ref == m.isearch.origin {
			return i
		}
	}
	return -1
}

// startISearch enters search mode at the content cursor.
func (m *AppModel) startISearch(forward bool) {
	if m.modal == helpModal {
		help := m.layoutHelp(m.modalInnerWidth(), true)
		lines := help.rows
		page := m.helpPageSize(m.modalInnerWidth(), m.height, len(lines))
		offset := max(0, min(m.helpOffset, len(lines)-page))
		row := offset + 1
		if !forward {
			row = min(len(lines), offset+page)
		}
		m.helpOffset = offset
		m.isearch = isearchState{isearchOptions: m.isearch.isearchOptions, active: true, target: searchHelp, forward: forward,
			originTab: -1, origin: lineRef{line: row}, originOffset: offset, layout: help}
		return
	}
	echoRows := m.footerHeight()
	if target := m.sidebarSearchTarget(); target.sidebar() {
		m.isearch = isearchState{isearchOptions: m.isearch.isearchOptions, active: true, echoRows: echoRows, target: target, forward: forward,
			originTab: -1, originOffset: m.searchViewport(target).YOffset()}
		m.recalculateLayout()
		if target == searchComments {
			m.updateCommentSidebar()
		}
		m.isearch.origin = lineRef{line: m.sidebarSearchOrigin(target) + 1}
		return
	}
	if m.focused == commitPane && m.comparison.active() {
		m.isearch = isearchState{isearchOptions: m.isearch.isearchOptions, active: true, echoRows: echoRows, target: searchCommitLog, forward: forward, originTab: -1, origin: lineRef{line: m.comparison.cursor + 1}, originOffset: m.comparison.offset}
		m.recalculateLayout()
		return
	}
	if m.browser != nil {
		m.startBrowserISearch(forward)
		return
	}
	t := m.tab()
	m.isearch = isearchState{
		isearchOptions:     m.isearch.isearchOptions,
		active:             true,
		echoRows:           echoRows,
		forward:            forward,
		originTab:          m.activeTab,
		origin:             lineRef{side: t.cursorSide, line: t.cursorLine},
		originOnAnnotation: t.cursorOnAnnotation,
		originOnForm:       t.cursorOnForm,
		originAnnoIdx:      t.cursorAnnoIdx,
		originOffset:       m.contentViewport.YOffset(),
	}
	m.setISearchOriginColumn()
	m.focused = contentPane
	m.recalculateLayout()
	m.rebuildContent()
}

// setISearchOriginColumn records where in the origin line the search starts.
func (m *AppModel) setISearchOriginColumn() {
	if len(m.tabs) == 0 {
		return
	}
	t := m.tab()
	ref := lineRef{line: t.cursorLine, side: t.cursorSide}
	column := m.cursorColumn()
	m.isearch.originPosition = lineColumn{path: t.path, ref: ref, column: column}
	m.isearch.originColumn = searchTextOffset(t.lineSourceText(ref), column)
}

// handleISearchKey handles a key in search mode.  It reports false after
// leaving the mode for a key that the review should handle instead.
func (m *AppModel) handleISearchKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.isearch.editing {
		return m.handleISearchEditKey(msg)
	}
	if m.isearch.prefix {
		m.isearch.prefix = false
		if msg.String() == "s" {
			return true, m.toggleSmartCase()
		}
		m.toggleISearch(msg.String())
		return true, nil
	}
	switch msg.String() {
	case "ctrl+s", "ctrl+r":
		m.isearchRepeat(msg.String() == "ctrl+s")
	case "alt+s":
		m.isearch.prefix = true
	case "alt+e":
		return true, m.startISearchEdit()
	case "alt+p", "alt+n":
		m.isearchRecall(msg.String() == "alt+p")
	case "enter":
		return true, m.exitISearch(false)
	case "ctrl+g", "ctrl+c", "esc":
		return true, m.exitISearch(true)
	case "backspace", "ctrl+h":
		m.isearchDeleteUnit()
	case "ctrl+d":
		m.isearchCapture(false)
	case "ctrl+w":
		m.isearchCapture(true)
	case "ctrl+y":
		m.isearchPaste(m.killRing.current())
	default:
		if msg.Text == "" || msg.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper) != 0 {
			return false, m.exitISearch(false)
		}
		m.isearchAppend(msg.Text)
	}
	return true, nil
}

// isearchRecall replaces the query with an older or newer entry from the
// project's search history, restoring its mode and case folding, as Emacs
// does for `M-p` and `M-n`.  Both directions wrap around the ring.
func (m *AppModel) isearchRecall(older bool) {
	entry, ok := m.isearchRingStep(older)
	if !ok {
		return
	}
	m.isearch.history = append(m.isearch.history, m.isearch.query)
	m.applyISearchEntry(entry)
}

// isearchRingStep moves the ring position one entry older or newer and
// returns the entry there.
func (m *AppModel) isearchRingStep(older bool) (searchhistory.Entry, bool) {
	return m.isearchHistory().step(&m.isearch.ring, older)
}

func (h *isearchHistory) step(position *int, older bool) (searchhistory.Entry, bool) {
	entries := h.entries
	n := len(entries)
	if n == 0 {
		return searchhistory.Entry{}, false
	}
	switch {
	case older:
		*position = *position%n + 1
	case *position <= 1 || *position > n:
		*position = n
	default:
		*position--
	}
	return entries[n-*position], true
}

func (m *AppModel) refreshISearchLayout() {
	if !m.isearch.target.modalSearch() {
		m.recalculateLayout()
	}
}

func (m *AppModel) refreshISearchContent() {
	switch m.isearch.target {
	case searchFileTree:
		m.renderFileTree()
	case searchOutline:
		m.renderOutline()
	case searchComments, searchHelp, searchEditor:
	default:
		m.rebuildContent()
	}
}

// startISearchEdit opens the query in a line editor, as Emacs does for
// `M-e`, so the user can move within it instead of deleting back to a point.
func (m *AppModel) startISearchEdit() tea.Cmd {
	if folder := m.isearch.folderStart; folder != nil && folder.scan != nil {
		m.isearch.cancelFolderScan()
		folder.requested = true
	}
	m.isearchInput = newLineEditor(m.isearch.query, 0)
	m.isearch.editing, m.isearch.prefix = true, false
	m.refreshISearchLayout()
	return m.isearchInput.Focus()
}

// handleISearchEditKey handles a key while the query is being edited.
func (m *AppModel) handleISearchEditKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	s := &m.isearch
	switch msg.String() {
	case "enter", "alt+e":
		m.finishISearchEdit(false)
	case "ctrl+s", "ctrl+r":
		s.forward = msg.String() == "ctrl+s"
		m.finishISearchEdit(true)
	case "alt+w":
		return true, m.copyLineEditorSelection(&m.isearchInput)
	case "esc", "ctrl+g", "ctrl+c":
		if m.isearchInput.hasSelection() {
			m.isearchInput.clearSelection()
		} else {
			s.editing = false
			m.isearchInput.Blur()
		}
		m.refreshISearchLayout()
		m.refreshISearchContent()
	case "alt+p", "alt+n":
		if entry, ok := m.isearchRingStep(msg.String() == "alt+p"); ok {
			s.mode, s.caseFold = parseISearchMode(entry.Mode), entry.CaseFold
			m.isearchInput.replace(entry.Query)
			m.refreshISearchLayout()
		}
	default:
		return true, m.editLineEditor(&m.isearchInput, msg)
	}
	return true, nil
}

// finishISearchEdit resumes the search with the edited query.  A changed
// query searches again from the origin; an unchanged one steps to the next
// match when repeat is set, as `C-s` and `C-r` do in the editor.
func (m *AppModel) finishISearchEdit(repeat bool) {
	s := &m.isearch
	s.editing = false
	m.isearchInput.Blur()
	text := m.isearchInput.Value()
	m.refreshISearchLayout()
	switch {
	case text != s.query:
		s.history = append(s.history, s.query)
		s.query = text
		m.isearchFromOrigin()
	case repeat:
		m.isearchRepeat(s.forward)
	default:
		m.refreshISearchContent()
	}
}

// isearchPromptLayout leaves room for the end of the query and the cursor.
func (m AppModel) isearchPromptLayout(query string) (prefix string, available int) {
	widthLimit := m.isearchWidth()
	inputWidth := min(ansi.StringWidth(query), max(2, widthLimit/2))
	prefix = m.isearchPromptLabel(max(0, widthLimit-inputWidth-1))
	return prefix, max(0, widthLimit-ansi.StringWidth(prefix)-1)
}

// isearchEditColumns returns the footer column where the edited query
// starts and its width, for mouse selection.
func (m AppModel) isearchEditColumns() (left, width int) {
	prefix, available := m.isearchPromptLayout(m.isearchInput.Value())
	return ansi.StringWidth(prefix), available
}

func (m *AppModel) applyISearchEntry(entry searchhistory.Entry) {
	s := &m.isearch
	s.query, s.mode, s.caseFold = entry.Query, parseISearchMode(entry.Mode), entry.CaseFold
	m.refreshISearchLayout()
	m.isearchFromOrigin()
}

// The main view, commit comparisons, and folder previews share one history.
type isearchHistory struct {
	store   *searchhistory.Store
	entries []searchhistory.Entry // oldest first
}

type isearchHistorySaveFailedMsg struct{ err error }

func newISearchHistory(cfg AppConfig) *isearchHistory {
	history := &isearchHistory{}
	if cfg.Session != nil && cfg.Session.InMemory() {
		return history
	}
	history.store = cfg.SearchHistory
	if history.store != nil {
		entries, err := history.store.Load()
		if err == nil {
			history.entries = entries
		}
	}
	return history
}

func (m *AppModel) isearchHistory() *isearchHistory {
	if m.searchHistory == nil {
		m.searchHistory = &isearchHistory{}
	}
	return m.searchHistory
}

func (o isearchOptions) historyEntry(query string) searchhistory.Entry {
	return searchhistory.Entry{Query: query, Mode: o.mode.String(), CaseFold: o.caseFold}
}

func (m *AppModel) recordSearch(entry searchhistory.Entry) tea.Cmd {
	history := m.isearchHistory()
	history.entries = searchhistory.Push(history.entries, entry)
	if history.store == nil {
		return nil
	}
	entries, err := history.store.Add(entry)
	if err != nil {
		return func() tea.Msg { return isearchHistorySaveFailedMsg{err: err} }
	}
	history.entries = entries
	return nil
}

// toggleISearch applies a toggle key typed after M-s and searches again.
// Word and regexp modes exclude each other, as in Emacs.
func (m *AppModel) toggleISearch(key string) {
	s := &m.isearch
	switch key {
	case "c", "i":
		s.caseFold = !s.caseFold
	case "w":
		s.mode = toggledMode(s.mode, isearchWord)
	case "r":
		s.mode = toggledMode(s.mode, isearchRegexp)
	case "m":
		if s.target != searchFiles || m.isStoryViewer() {
			return
		}
		if s.browser == nil || !s.browser.hasSelection() {
			s.allFiles = !s.allFiles
		}
	default:
		return
	}
	m.refreshISearchLayout()
	m.isearchFromOrigin()
}

// toggledMode turns mode on, or back to literal search when it is already on.
func toggledMode(current, mode isearchMode) isearchMode {
	if current == mode {
		return isearchLiteral
	}
	return mode
}

func (m *AppModel) isearchAppend(text string) {
	m.isearch.history = append(m.isearch.history, m.isearch.query)
	m.isearch.query += text
	m.isearchFromOrigin()
}

// isearchPaste keeps terminal pastes and kill-ring entries on one prompt row.
func (m *AppModel) isearchPaste(text string) {
	if text = sanitizeLineText(text); text != "" {
		m.isearchAppend(text)
	}
}

// isearchDeleteUnit removes the last typed or captured unit, as Emacs does
// on DEL, and searches again from the origin.
func (m *AppModel) isearchDeleteUnit() {
	s := &m.isearch
	switch {
	case len(s.history) > 0:
		s.query = s.history[len(s.history)-1]
		s.history = s.history[:len(s.history)-1]
	case s.query != "":
		_, size := utf8.DecodeLastRuneInString(s.query)
		s.query = s.query[:len(s.query)-size]
	default:
		return
	}
	m.isearchFromOrigin()
}

// isearchCapture appends the character or word following the current match
// to the query and keeps the cursor on that match.  Without a current match
// it does nothing.
func (m *AppModel) isearchCapture(word bool) {
	s := &m.isearch
	if !s.found || s.re == nil {
		return
	}
	var line string
	switch s.target {
	case searchFileTree, searchOutline, searchComments:
		rows := m.sidebarSearchLines()
		if s.match.index >= len(rows) {
			return
		}
		line = rows[s.match.index]
		if s.match.end > len(line) {
			return
		}
	case searchHelp, searchEditor:
		line = s.layout.entries[s.match.ref.line-1].text
	case searchCommitLog:
		line = m.comparison.log.layout.textSpans[s.match.index].text
	default:
		line = isearchLineText(&m.tabs[s.match.tab])(s.match.ref)
	}
	rest := line[s.match.end:]
	if rest == "" {
		return
	}
	_, size := utf8.DecodeRuneInString(rest)
	if word {
		size = len(nextWord(rest))
	}
	piece := rest[:size]
	if !s.caseSensitive(s.query) {
		// Captured text keeps a case-insensitive search insensitive.
		piece = strings.ToLower(piece)
	}
	if s.mode == isearchRegexp {
		piece = regexp.QuoteMeta(piece)
	}
	if s.browser != nil {
		s.browser.cancelScan()
	}
	s.cancelFolderScan()
	s.history = append(s.history, s.query)
	s.query += piece
	re, err := s.compile(s.query)
	if err != nil {
		m.isearchFromOrigin()
		return
	}
	s.re, s.invalid, s.failing = re, false, false
	for _, match := range m.isearchMatches() {
		if match.tab == s.match.tab && match.ref == s.match.ref && match.start == s.match.start {
			m.isearchLand(match, true)
			return
		}
	}
	m.isearchFromOrigin()
}

// isWordRune reports whether r forms words in a script that separates words
// with spaces.  CJKV ideographs and kana have no word separators, so they
// are taken one character at a time.
func isWordRune(r rune) bool {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
		return false
	}
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// nextWord returns the word at the start of s, or its first character when
// that does not start a word.
func nextWord(s string) string {
	end := 0
	for end < len(s) {
		r, n := utf8.DecodeRuneInString(s[end:])
		if !isWordRune(r) {
			break
		}
		end += n
	}
	if end == 0 {
		_, end = utf8.DecodeRuneInString(s)
	}
	return s[:end]
}

// isearchFromOrigin searches for the edited query from the origin.
func (m *AppModel) isearchFromOrigin() {
	s := &m.isearch
	s.re, s.invalid, s.failing, s.wrapped, s.found = nil, false, false, false, false
	s.cancelFolderScan()
	fromFolder := s.folderOrigin != nil && m.isearchAllFiles()
	if s.browser != nil {
		s.browser.cancelScan()
		s.browser.more = false
		if !fromFolder {
			m.restoreBrowserSearchOrigin()
		}
	}
	if s.query == "" {
		m.restoreISearchOrigin()
		return
	}
	re, err := s.compile(s.query)
	if err != nil {
		s.invalid = true
		m.refreshISearchContent()
		return
	}
	s.re = re
	if fromFolder && s.browser != nil {
		m.scanBrowserSearchFrom(s.folderOrigin.visit.folder.target.dir, true)
		return
	}
	if m.pendingReviewISearchFile() >= 0 {
		s.count, s.position, s.files, s.file = 0, 0, 0, 0
		m.refreshISearchContent()
		return
	}
	match, ok := m.firstFromOrigin(m.isearchMatches(), s.forward)
	if !ok && m.offerISearchPage() {
		return
	}
	if !ok && s.folderStart != nil && m.isearchAllFiles() {
		m.requestFolderSearch(false)
		return
	}
	if !ok && s.browser != nil && m.isearchAllFiles() {
		m.scanAfterSearchFile()
		return
	}
	m.isearchLand(match, ok)
}

// firstFromOrigin finds the first match from the origin line in the search
// direction, including matches on that line.
func (m *AppModel) firstFromOrigin(matches []isearchMatch, forward bool) (isearchMatch, bool) {
	if folder := m.isearch.folderOrigin; folder != nil && m.isearchAllFiles() {
		return firstFromFolder(matches, folder.visit.folder.target.index, forward)
	}
	origin := isearchMatch{tab: m.isearch.originTab, index: m.originIndex()}
	var match isearchMatch
	ok := false
	for _, candidate := range matches {
		atOrAfter := candidate.tab > origin.tab || candidate.tab == origin.tab && candidate.index >= origin.index
		atOrBefore := candidate.tab < origin.tab || candidate.tab == origin.tab && candidate.index <= origin.index
		if m.isearch.target == searchEditor {
			line, col := m.isearch.origin.line, m.isearch.editor.column
			atOrAfter = candidate.ref.line > line || candidate.ref.line == line && candidate.start >= col
			atOrBefore = candidate.ref.line < line || candidate.ref.line == line && candidate.end <= col
		}
		if m.isearch.target == searchFiles && candidate.tab == origin.tab && candidate.index == origin.index {
			// On the origin line the search starts at the position in it.
			atOrAfter = candidate.start >= m.isearch.originColumn
			atOrBefore = candidate.end <= m.isearch.originColumn
		}
		if forward && atOrAfter {
			return candidate, true
		}
		if !forward && atOrBefore {
			match, ok = candidate, true
		}
	}
	return match, ok
}

// isearchRepeat steps to the next or previous match, or resumes the last
// query when the current one is empty.  Stepping past the last match fails
// once, then wraps around.
func (m *AppModel) isearchRepeat(forward bool) {
	s := &m.isearch
	if s.query == "" {
		s.forward = forward
		entries := m.isearchHistory().entries
		if len(entries) == 0 {
			return
		}
		s.history = append(s.history, s.query)
		s.ring = 1
		m.applyISearchEntry(entries[len(entries)-1])
		return
	}
	if s.re == nil || m.pendingReviewISearchFile() >= 0 {
		s.forward = forward
		return
	}
	if s.browser != nil {
		s.browser.more = false
		if m.isearchAllFiles() {
			m.repeatBrowserISearch(forward)
			return
		}
	}
	if s.folderStart != nil && m.isearchAllFiles() {
		if s.folderStart.scan != nil && forward == s.forward {
			return
		}
		s.cancelFolderScan()
		if s.failing && forward == s.forward {
			m.requestFolderSearch(true)
			return
		}
	}
	matches := m.isearchMatches()
	if len(matches) == 0 {
		s.forward = forward
		if !m.offerISearchPage() && s.folderStart != nil && m.isearchAllFiles() {
			m.requestFolderSearch(false)
		}
		return
	}
	wrap := s.failing && s.forward == forward
	s.forward = forward
	var match isearchMatch
	ok := false
	switch {
	case wrap && forward:
		match, ok = matches[0], true
	case wrap:
		match, ok = matches[len(matches)-1], true
	case !s.found:
		// Turning around after a failure searches from the origin again.
		match, ok = m.firstFromOrigin(matches, forward)
	case forward:
		for _, candidate := range matches {
			if s.match.before(candidate) {
				match, ok = candidate, true
				break
			}
		}
	default:
		for _, candidate := range matches {
			if !candidate.before(s.match) {
				break
			}
			match, ok = candidate, true
		}
	}
	if !ok {
		if m.offerISearchPage() {
			return
		}
		if s.folderStart != nil && m.isearchAllFiles() {
			m.requestFolderSearch(false)
			return
		}
		s.failing = true
		m.countISearch()
		m.refreshISearchContent()
		return
	}
	s.wrapped = s.wrapped || wrap
	m.isearchLand(match, true)
}

// isearchLand moves the cursor to a match, or marks the search as failing
// and leaves the cursor where it is.
func (m *AppModel) isearchLand(match isearchMatch, ok bool) {
	s := &m.isearch
	s.found, s.failing = ok, !ok
	if ok {
		s.match = match
	}
	m.countISearch()
	if s.target.sidebar() {
		m.refreshISearchContent()
		if ok {
			m.revealSidebarSearch()
		}
		return
	}
	if s.target == searchEditor {
		if ok && s.match.ref.line > s.editor.draftStart {
			m.positionEditorPreview()
		}
		return
	}
	if s.target == searchHelp {
		if ok {
			m.revealHelpMatch()
		}
		return
	}
	if s.target == searchCommitLog {
		if ok {
			m.moveCommitCursor(match.index - m.comparison.cursor)
		}
		return
	}
	if !ok {
		if m.activeTab != s.originTab && !m.isearchAllFiles() {
			// The search no longer covers this file; fail at the origin.
			m.restoreISearchOrigin()
			return
		}
		m.refreshISearchContent()
		return
	}
	changed := m.activateTab(match.tab)
	t := m.tab()
	t.cursorLine, t.cursorSide = match.ref.line, match.ref.side
	t.cursorOnAnnotation, t.cursorAnnoIdx = false, 0
	t.cursorOnForm = false
	m.rebuildContent()
	if changed {
		m.updateCommentSidebar()
		step := -1
		if s.forward {
			step = 1
		}
		m.positionTabViewport(step)
	}
	// Leave the position past the match in the direction of travel, as
	// Emacs leaves point.
	offset := match.start
	if s.forward {
		offset = match.end
	}
	m.setCursorColumn(sourceTextOffset(t.lineSourceText(match.ref), offset))
	m.scrollToCursor()
	m.revealTableMatch()
}

// countISearch records the number of matches and the current match's
// position for the prompt.
func (m *AppModel) countISearch() {
	s := &m.isearch
	matches := m.isearchMatches()
	s.count, s.position, s.files, s.file = len(matches), 0, 0, 0
	for i, match := range matches {
		if i == 0 || match.tab != matches[i-1].tab {
			s.files++
		}
		if s.found && match == s.match {
			s.position, s.file = i+1, s.files
		}
	}
}

func (m *AppModel) restoreISearchOrigin() {
	s := &m.isearch
	if s.browser != nil {
		m.restoreBrowserSearchOrigin()
		return
	}
	if s.target.sidebar() {
		m.refreshISearchContent()
		m.searchViewport(s.target).SetYOffset(s.originOffset)
		return
	}
	if s.target == searchEditor {
		return
	}
	if s.target == searchHelp {
		m.helpOffset = s.originOffset
		return
	}
	if s.target == searchCommitLog {
		m.comparison.offset = s.originOffset
		m.comparison.cursor = s.origin.line - 1
		m.moveCommitCursor(0)
		return
	}
	m.selectTab(s.originTab)
	t := m.tab()
	t.cursorLine, t.cursorSide = s.origin.line, s.origin.side
	t.cursorOnAnnotation, t.cursorAnnoIdx = s.originOnAnnotation, s.originAnnoIdx
	t.cursorOnForm = s.originOnForm
	m.rebuildContent()
	if s.originPosition.path == t.path {
		m.setCursorColumn(s.originPosition.column)
	}
	m.contentViewport.SetYOffset(s.originOffset)
}

// exitISearch leaves search mode, keeping the cursor at the match or, when
// cancelled, restoring it to the origin.
func (m *AppModel) exitISearch(cancel bool) tea.Cmd {
	return m.endISearch(cancel, true)
}

func (m *AppModel) endISearch(cancel, record bool) tea.Cmd {
	s := &m.isearch
	if s.editing {
		m.finishISearchEdit(false)
	}
	var cmd tea.Cmd
	if record && s.query != "" {
		cmd = m.recordSearch(s.historyEntry(s.query))
	}
	s.cancelFolderScan()
	s.folderStart = nil
	folder := s.folderOrigin
	s.folderOrigin = nil
	s.active, s.re = false, nil
	s.mode, s.caseFold = isearchRegexp, false
	if search := s.browser; search != nil {
		search.cancelScan()
		if cancel {
			if folder != nil {
				search.origin = folder.previous
			}
			m.restoreBrowserSearchOrigin()
		} else if folder != nil {
			m.browsing.back = appendViewVisit(m.browsing.back, folder.visit)
			m.browsing.forward = nil
			cmd = tea.Batch(cmd, m.restartViewWatch())
		} else if len(m.tabs) > 0 && (search.origin == nil || m.tab().path != search.origin.tab.path) {
			if search.origin != nil {
				m.browsing.back = appendViewVisit(m.browsing.back, *search.origin)
			}
			m.browsing.forward = nil
			cmd = tea.Batch(cmd, m.restartViewWatch())
		}
		s.browser = nil
		m.recalculateLayout()
		m.rebuildContent()
		if cancel && folder != nil {
			m.restoreFolderSearchOrigin(folder)
		} else if !cancel && len(m.tabs) > 0 {
			m.scrollToCursor()
		}
		return cmd
	}
	if s.target == searchEditor {
		if !cancel && s.found {
			m.keepEditorMatch()
		}
		*s = isearchState{isearchOptions: s.isearchOptions}
		return cmd
	}
	if s.target == searchHelp {
		row, n := s.match.index, len(s.layout.rows)
		keep := s.found && !cancel
		if cancel {
			m.helpOffset = s.originOffset
		}
		*s = isearchState{isearchOptions: s.isearchOptions}
		page := m.helpPageSize(m.modalInnerWidth(), m.height, n)
		if keep {
			m.helpOffset = max(row-page+1, min(row, m.helpOffset))
		}
		m.helpOffset = max(0, min(m.helpOffset, n-page))
		return cmd
	}
	m.recalculateLayout()
	if s.target.sidebar() {
		m.refreshISearchContent()
		if !cancel && s.found {
			m.acceptSidebarSearch()
		} else {
			if s.target == searchComments {
				m.updateCommentSidebar()
			}
			m.searchViewport(s.target).SetYOffset(s.originOffset)
		}
		return cmd
	}
	if cancel {
		if folder != nil {
			m.restoreFolderSearchOrigin(folder)
		} else {
			m.restoreISearchOrigin()
		}
		return cmd
	}
	m.rebuildContent()
	m.restoreCaretColumn()
	if s.target == searchFiles {
		m.scrollToCursor()
	}
	return cmd
}

// isearchDecorator returns a function that highlights search matches in a
// rendered line, or nil when no search is highlighting.
func (m *AppModel) isearchDecorator(ref lineRef) func(string) (string, bool) {
	s := &m.isearch
	if !s.active || s.re == nil || s.target != searchFiles {
		return nil
	}
	if decorate := m.markdownISearchDecorator(ref); decorate != nil {
		return decorate
	}
	current := -1
	if s.found && s.match.tab == m.activeTab && s.match.ref == ref {
		current = s.match.ordinal
	}
	return func(styled string) (string, bool) {
		return highlightISearch(styled, s.findMatches(ansi.Strip(styled)), current)
	}
}

// highlightISearch highlights matches in the visible text of a
// styled line, keeping the surrounding styles.  The match with the given
// ordinal is the current one.
func highlightISearch(styled string, locs [][]int, current int) (string, bool) {
	spans := make([]isearchHighlight, 0, len(locs))
	for i, loc := range locs {
		spans = append(spans, isearchHighlight{loc[0], loc[1], i == current})
	}
	return highlightISearchSpans(styled, spans)
}

type isearchHighlight struct {
	start, end int
	current    bool
}

func highlightISearchSpans(styled string, spans []isearchHighlight) (string, bool) {
	if len(spans) == 0 {
		return styled, false
	}
	type event struct{ offset, count, current int }
	events := make([]event, 0, 2*len(spans))
	for _, span := range spans {
		current := 0
		if span.current {
			current = 1
		}
		events = append(events, event{span.start, 1, current}, event{span.end, -1, -current})
	}
	slices.SortFunc(events, func(a, b event) int { return a.offset - b.offset })
	var b, run strings.Builder
	var pen uv.Style
	var link uv.Link
	flush := func() {
		value := pen.Styled(run.String())
		if link.URL != "" {
			value = ansi.SetHyperlink(link.URL, link.Params) + value + ansi.ResetHyperlink()
		}
		b.WriteString(value)
		run.Reset()
	}
	offset, next, active, selected := 0, 0, 0, 0
	advance := func(end int) {
		for next < len(events) && events[next].offset <= end {
			active += events[next].count
			selected += events[next].current
			next++
		}
	}
	for rowIndex, row := range uv.NewStyledString(styled).Lines(ansi.GraphemeWidth) {
		if rowIndex > 0 {
			flush()
			b.WriteByte('\n')
			offset++
		}
		for _, cell := range row {
			if cell.Content == "" {
				continue
			}
			advance(offset)
			matched, current := active > 0, selected > 0
			end := offset + len(cell.Content)
			// A match inside a combining sequence highlights its whole grapheme.
			for next < len(events) && events[next].offset < end {
				advance(events[next].offset)
				matched, current = matched || active > 0, current || selected > 0
			}
			if matched {
				style := isearchMatchStyle
				if current {
					style = isearchCurrentStyle
				}
				if isInlineCodeEdge(cell.Content, cell.Style) {
					cell.Style.Fg, cell.Style.Bg = style.GetBackground(), nil
				} else {
					cell.Style.Bg = style.GetBackground()
					cell.Style.Attrs |= uv.AttrBold
				}
			}
			offset = end
			if run.Len() > 0 && (!pen.Equal(&cell.Style) || link != cell.Link) {
				flush()
			}
			pen, link = cell.Style, cell.Link
			run.WriteString(cell.Content)
		}
	}
	if run.Len() > 0 {
		flush()
	}
	return b.String(), true
}

// renderISearchPrompt renders the search prompt shown in place of the footer.
func (m AppModel) renderISearchPrompt() string {
	prompt, _ := m.isearchPrompt()
	return prompt
}

// isearchPrompt returns the prompt and the terminal cursor's display column.
// isearchLabel describes the search as Emacs isearch-message-prefix does
// and reports whether the search is failing.
func (m AppModel) isearchLabel() (string, bool) {
	s := m.isearch
	failing := s.failing && s.re != nil && !s.editing
	query := s.query
	if s.editing {
		query = m.isearchInput.Value()
	}
	var words []string
	if s.editing {
		words = append(words, "edit")
	}
	if failing {
		words = append(words, "failing")
	}
	if s.wrapped && !s.editing {
		words = append(words, "wrapped")
	}
	switch {
	case s.caseSensitive(query):
		words = append(words, "case-sensitive")
	case s.caseFold:
		words = append(words, "case-insensitive")
	}
	switch s.mode {
	case isearchRegexp:
		words = append(words, "regexp")
	case isearchWord:
		words = append(words, "word")
	}
	if m.isearchAllFiles() {
		words = append(words, "multi-file")
	}
	words = append(words, "I-search")
	if !s.forward {
		words = append(words, "backward")
	}
	label := strings.Join(words, " ")
	return strings.ToUpper(label[:1]) + label[1:], failing
}

func (t isearchTarget) paneLabel() string {
	switch t {
	case searchFiles:
		return "Contents"
	case searchFileTree:
		return "Files"
	case searchOutline:
		return "Outline"
	case searchComments:
		return "Comments"
	case searchCommitLog:
		return "Commit"
	default:
		return ""
	}
}

// isearchPromptLabel renders the styled label that precedes the query.
func (m AppModel) isearchPromptLabel(width int) string {
	label, failing := m.isearchLabel()
	style := isearchPromptStyle
	if failing {
		style = isearchFailingStyle
	}
	target := m.isearch.target.paneLabel()
	if m.isStoryViewer() {
		target = "Story"
	}
	if target == "" {
		return ansi.Truncate(style.Render(label+": "), width, "…")
	}
	accent := style.Foreground(keyLabelStyle().GetForeground())
	suffix := accent.Render(target) + style.Render(":") + " "
	if len(label)+len(" in ")+ansi.StringWidth(suffix) > width {
		label = "I-search"
	}
	if len(label)+len(" in ")+ansi.StringWidth(suffix) > width {
		return ansi.Truncate(suffix, width, "…")
	}
	return style.Render(label+" in ") + suffix
}

func (m AppModel) isearchPrompt() (string, int) {
	widthLimit := m.isearchWidth()
	if widthLimit <= 0 {
		return "", 0
	}
	s := m.isearch
	if m.isearchPagePrompt() {
		if m.locationError != "" {
			return ansi.Truncate(footerErrorStyle.Render(m.locationError), widthLimit, "…"), 0
		}
		return ansi.Truncate(isearchPromptStyle.Render("Read next page in ")+
			isearchPromptStyle.Foreground(keyLabelStyle().GetForeground()).Render("Contents")+
			isearchPromptStyle.Render("?"), widthLimit, "…"), 0
	}
	if s.editing {
		prefix, available := m.isearchPromptLayout(m.isearchInput.Value())
		text, cursorX := m.isearchInput.view(available, "")
		return prefix + text, ansi.StringWidth(prefix) + cursorX
	}
	allFiles := m.isearchAllFiles()
	var status string
	switch {
	case s.invalid:
		status = " [incomplete input]"
	case s.re != nil && s.re.timedOut.Load():
		status = " [match timed out]"
	case m.pendingReviewISearchFile() >= 0 || s.folderStart != nil && s.folderStart.requested:
		status = " [loading reference files]"
	case s.browser != nil && m.browsing.pendingPage != nil && len(m.tabs) > 0 && m.browsing.pendingPage == m.tab().viewPage:
		status = " [loading next page]"
	case s.browser != nil && s.browser.scan != nil || s.folderStart != nil && s.folderStart.scan != nil:
		status = " [searching files]"
	case s.re != nil && allFiles && s.browser == nil && s.folderStart == nil:
		status = fmt.Sprintf(" (%d/%d, file %d/%d)", s.position, s.count, s.file, s.files)
	case s.re != nil:
		status = fmt.Sprintf(" (%d/%d)", s.position, s.count)
	}
	if s.prefix {
		status += " [M-s: i/c ignore case, s SmartCase, w word, r regexp"
		if s.target == searchFiles {
			status += ", m multi-file"
		}
		status += "]"
	}
	// Keep the input end visible and reserve a cell for the real terminal cursor.
	queryWidth := ansi.StringWidth(s.query)
	prefix, available := m.isearchPromptLayout(s.query)
	query := s.query
	for queryWidth > available && query != "" {
		cluster, width := ansi.FirstGraphemeCluster(query, ansi.GraphemeWidth)
		query = query[len(cluster):]
		queryWidth -= width
	}
	x := ansi.StringWidth(prefix + query)
	status = ansi.Truncate(footerStyle.Render(status), max(0, widthLimit-x-1), "…")
	return prefix + query + " " + status, x
}
