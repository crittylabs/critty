package tui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v4/internal/git"

	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/syntax"
)

// fileReview holds the in-memory comments for one tab; they are written
// back to the session's CritJSON whenever the app persists.
type fileReview struct {
	Comments []review.Comment
}

// FileTab holds per-file state for a single tab in the code review TUI.
type FileTab struct {
	commitSHA             string // selected commit, empty in the full review
	commitBase            string // explicit old tree for a range selection
	patchDocument         *patchDocumentCache
	preview               imagePreview
	markdownImages        []markdownImage
	markdownImagesPending bool
	previewBlocked        bool // document boundary denied background preview discovery
	refreshImages         bool
	attachment            *review.AttachedDocument
	path                  string
	languagePath          string // absolute path for inputs relative to the working directory
	pinned                bool
	viewDocument          bool // local document reached by browsing in view mode
	viewPage              *viewFilePage
	markdownFilterState   *markdownFilterState
	refreshFilters        bool
	markdownProjection    *markdownFilterProjection
	markdownBreak         int // Number of lines before an independent Markdown section.
	folderIndex           bool
	markdownSourceView    bool
	markdownLineOverride  lineRef
	oldPath               string
	symlink               bool // new side of a Git change
	oldSymlink            bool // old side of a Git change
	roundOldSymlink       bool // old side of a round comparison
	binaryTransition      bool // type change between a link and binary file
	status                string
	textconv              gitpkg.Textconv
	loadErr               error
	binaryRevision        string
	unread                bool // changed or added since this tab was last displayed
	doc                   *document.Document
	contextPadding        int
	revisionDocument      *document.Document // loaded once for expanding the patch context
	state                 *fileReview
	roundDiff             *gitpkg.DiffInfo
	enteredRound          bool
	diff                  *gitpkg.DiffInfo // original diff, retained when whitespace is ignored
	changedLines          map[int]bool     // line numbers that are added/modified
	commonLines           map[int]int
	pairedLines           map[int]int
	inlineChanges         map[int][]gitpkg.InlineSegment
	deletedAfter          map[int][]gitpkg.DeletedLine // deleted lines keyed by new-file line they appear after
	changeChunks          []changeChunk                // contiguous groups of changed lines
	cursorLine            int                          // 1-based
	cursorSide            string                       // "old" for deleted lines; empty means new side
	contentOffset         int
	commentOffset         int

	// Visual selection mode
	selecting         bool
	selectAnchor      int
	selectSide        string
	blockSelection    blockLineSelection
	panelSelectionEnd struct {
		cursor lineRef
		line   int
	}

	// Sidebar annotation list and cursor
	sidebarItems  []sidebarItem
	sidebarCursor int

	// Annotation focus
	cursorOnAnnotation bool
	cursorOnForm       bool
	cursorAnnoIdx      int
	expandedDrifted    map[string]bool
	foldedComments     map[string]bool

	// Placeholder tabs
	isBinary    bool
	isDeleted   bool
	binarySizes *gitpkg.BinarySizes
	// outsideChanges marks a tab kept only for its comments after the
	// file left the change set in a later round.
	outsideChanges bool
	searchFile     bool
	searchLoading  bool
	searchScope    reviewSearchScope

	// Cached rendering data (computed once per tab switch, not per keystroke)
	highlighted       bool // language detection and highlight caches are current
	lexer             chroma.Lexer
	syntax            *syntax.Rules
	symbols           icons.Set
	outlineMask       *outlineMask // masked source from the highlight pass, nil when unavailable
	chromaLines       []string     // display-ready syntax-highlighted lines (nil for markdown)
	plainLines        []string     // display text without styling, parallel to chromaLines
	displayWidths     []int        // display widths of chromaLines
	wrappedCodeLines  map[int]wrappedCodeLine
	lineNumbers       []string // default gutter rendering of each line number
	lineNumbersDark   bool
	deletedLineCache  map[int][]string // pre-highlighted deleted line content, keyed by afterLine
	originalSources   map[originalSourceKey][]string
	isMarkdown        bool
	isCode            bool
	colorSwatches     map[string]codeColors
	markdown          *markdownCache
	goOutline         *goOutlineCache
	codeOutline       *codeOutlineCache
	outlineTree       *outlineTree
	frontmatterOffset int
	horizontalOffsets map[int]int // horizontal offsets keyed by block start line
	tableColumnWidths map[tableWidthKey][]int
	// tableRowRules lists the tables drawn with a line between their rows.
	tableRowRules map[tableWidthKey]bool
}

// changeChunk represents a contiguous block of changed lines.
type changeChunk struct {
	startLine int
	endLine   int
}

// newFileTab creates a new FileTab from a DiffInfo.
func newFileTab(path string, diff *gitpkg.DiffInfo) FileTab {
	ft := FileTab{
		path:       path,
		cursorLine: 1,
		diff:       diff,
	}
	ft.setDisplayLines(diff)
	return ft
}

func (t *FileTab) displayDiff() *gitpkg.DiffInfo {
	if t.roundDiff != nil {
		return t.roundDiff
	}
	return t.diff
}

func (t *FileTab) setDisplayLines(info *gitpkg.DiffInfo) {
	t.changeChunks = computeChangeChunks(info)
	if info == nil {
		info = &gitpkg.DiffInfo{}
	}
	t.commonLines, t.pairedLines = info.CommonLines, info.PairedLines
	t.changedLines, t.inlineChanges, t.deletedAfter = info.ChangedLines, info.InlineChanges, info.DeletedAfter
	t.deletedLineCache = nil
}

func (m *AppModel) saveTabViewport() {
	if len(m.tabs) == 0 {
		return
	}
	t := m.tab()
	t.contentOffset = m.contentViewport.YOffset()
	t.commentOffset = m.commentViewport.YOffset()
}

func (m *AppModel) activateTab(index int) bool {
	if index < 0 || index >= len(m.tabs) || m.activeTab == index {
		return false
	}
	m.folder.pane = nil
	m.saveTabViewport()
	m.tab().markdown.leaveFootnote(lineRef{})
	m.tab().resetFrontmatterScroll()
	m.activeTab = index
	m.tab().resetFrontmatterScroll()
	m.viewedFocused = false
	m.checkboxFollowup = nil
	if m.readOnly {
		m.browsing.request++
	}
	return true
}

// positionTabViewport restores a tab for step zero, or starts directional
// navigation at its top (positive) or bottom (negative), after rendering.
func (m *AppModel) positionTabViewport(step int) {
	if len(m.tabs) == 0 {
		m.contentViewport.GotoTop()
		m.commentViewport.GotoTop()
		return
	}
	switch {
	case step > 0:
		m.contentViewport.GotoTop()
		m.commentViewport.GotoTop()
	case step < 0:
		m.contentViewport.GotoBottom()
		m.commentViewport.GotoBottom()
	default:
		m.contentViewport.SetYOffset(m.tab().contentOffset)
		m.commentViewport.SetYOffset(m.tab().commentOffset)
	}
}

// ensureHighlightCache populates the language and highlight caches if
// needed.  Call this once after loading a tab's document, not on every
// rebuild.
func (ft *FileTab) ensureHighlightCache() {
	if ft.doc == nil {
		return
	}
	if !ft.highlighted {
		ft.highlighted = true
		ft.detectLanguage()
		if ft.isMarkdown {
			ft.ensureMarkdownCache()
			return
		}
		ft.highlightSource()
	}
	if !ft.isMarkdown && ft.deletedLineCache == nil {
		ft.highlightDeleted()
	}
}

func markdownPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown" || ext == ".rmd"
}

// detectLanguage selects the lexer once per document so repeated highlight
// passes and the outline share it.
func (ft *FileTab) detectLanguage() {
	if ft.hasSymlink() {
		ft.lexer, ft.isMarkdown, ft.isCode = nil, false, false
		return
	}
	ft.lexer = ft.codeLexer(ft.doc.Content)
	ft.isMarkdown = ft.markdownFile()
	ft.isCode = !ft.isMarkdown && isCodeLexer(ft.lexer)
}

func (ft *FileTab) hasSymlink() bool {
	return ft.symlinkSide(true) || ft.symlinkSide(false)
}

func (ft *FileTab) symlinkSide(before bool) bool {
	if before {
		if ft.roundDiff != nil {
			return ft.roundOldSymlink
		}
		return ft.oldSymlink
	}
	return ft.symlink || ft.doc != nil && ft.doc.Symlink
}

func (ft *FileTab) markdownFile() bool {
	if ft.hasSymlink() {
		return false
	}
	if ft.attachment != nil && ft.attachment.Story {
		return true
	}
	path := ft.syntaxPath()
	if lexer, ok := ft.syntax.Match(path); ok {
		return lexer.Config().Name == "markdown"
	}
	if ft.viewDocument {
		base, suffix, _ := strings.Cut(filepath.Base(path), ".")
		if strings.EqualFold(base, "README") && readmeMarkdownSuffix(suffix) {
			return true
		}
	}
	name := ft.syntax.DetectionFilename(path)
	return markdownPath(name) || markdownPath(path) && filenameLexer(name, "") == nil
}

func (ft *FileTab) codeLexer(source string) chroma.Lexer {
	return codeLexer(ft.syntaxPath(), source, ft.syntax)
}

func (ft *FileTab) syntaxPath() string {
	if ft.attachment != nil && ft.attachment.Source != "" {
		return ft.attachment.Source
	}
	if ft.languagePath != "" {
		return ft.languagePath
	}
	return ft.path
}

// highlightSource renders the document once and keeps display-ready lines,
// their plain text and widths, and the masked source the outline reads.
func (ft *FileTab) highlightSource() {
	if ft.symlinkSide(false) {
		ft.chromaLines = make([]string, len(ft.doc.Lines))
		ft.plainLines = make([]string, len(ft.doc.Lines))
		ft.displayWidths = make([]int, len(ft.doc.Lines))
		for i, raw := range ft.doc.Lines {
			line := displaySourceText(strings.ReplaceAll(raw, "\x1b", "^["))
			ft.chromaLines[i], ft.plainLines[i], ft.displayWidths[i] = line, line, ansi.StringWidth(line)
		}
		return
	}
	var mask *outlineMask
	var observers []func(chroma.Token)
	if language := outlineLanguage(ft.lexer); language != "" && language != "ruby" && ft.doc.Known == nil {
		mask = newOutlineMask(language, ft.doc.Content)
		observers = append(observers, mask.observe)
	}
	ft.chromaLines = newCodeHighlighter(ft.lexer, observers...)(strings.ReplaceAll(ft.doc.Content, "\r\n", "\n"))
	ft.highlightPatchDocument()
	ft.plainLines = make([]string, len(ft.chromaLines))
	ft.displayWidths = make([]int, len(ft.chromaLines))
	for i, line := range ft.chromaLines {
		line = displaySourceText(line)
		ft.chromaLines[i], ft.displayWidths[i] = line, ansi.StringWidth(line)
		if i < len(ft.doc.Lines) {
			ft.plainLines[i] = displaySourceText(ft.doc.Lines[i])
		}
	}
	ft.outlineMask = nil
	if mask != nil {
		ft.outlineMask = mask.finish()
	}
}

func (ft *FileTab) highlightDeleted() {
	highlight := newCodeHighlighter(ft.lexer)
	ft.deletedLineCache = make(map[int][]string, len(ft.deletedAfter))
	for afterLine, dels := range ft.deletedAfter {
		if ft.symlinkSide(true) {
			lines := make([]string, len(dels))
			for i, del := range dels {
				lines[i] = strings.ReplaceAll(del.Content, "\x1b", "^[")
			}
			ft.deletedLineCache[afterLine] = lines
		} else {
			ft.deletedLineCache[afterLine] = highlightDeletedLines(highlight, dels)
		}
	}
}

// resetHighlightCache discards the highlight caches so the next
// ensureHighlightCache call recomputes them, such as after a recolor.
func (ft *FileTab) resetHighlightCache() {
	ft.highlighted = false
	ft.chromaLines, ft.plainLines, ft.displayWidths = nil, nil, nil
	ft.wrappedCodeLines = nil
	ft.deletedLineCache, ft.outlineMask, ft.colorSwatches = nil, nil, nil
}

// displayLineInfo returns the plain text and display width of a cached
// source line, or ok false when the line must be measured after rendering.
func (ft *FileTab) displayLineInfo(index int) (plain string, width int, ok bool) {
	if ft.isMarkdown || index >= len(ft.displayWidths) || index >= len(ft.plainLines) {
		return "", 0, false
	}
	return ft.plainLines[index], ft.displayWidths[index], true
}

// renderLineNumber caches the default gutter rendering of a line number
// until the color scheme changes.
func (ft *FileTab) renderLineNumber(n int) string {
	if ft.lineNumbersDark != terminalIsDark {
		ft.lineNumbers, ft.lineNumbersDark = nil, terminalIsDark
	}
	for len(ft.lineNumbers) <= n {
		ft.lineNumbers = append(ft.lineNumbers, lineNumStyle.Render(strconv.Itoa(len(ft.lineNumbers))))
	}
	return ft.lineNumbers[n]
}

// Deleted lines of one hunk are contiguous in the old file, so tokenise them
// together like the surrounding source: multi-line constructs keep their
// styling and each hunk costs one lexer pass.  Fall back to one pass per line
// when the lexer reflows the block.
func highlightDeletedLines(highlight func(string) []string, dels []gitpkg.DeletedLine) []string {
	contents := make([]string, len(dels))
	for i, del := range dels {
		contents[i] = del.Content
	}
	if hl := highlight(strings.Join(contents, "\n") + "\n"); len(hl) == len(dels) {
		return hl
	}
	for i, content := range contents {
		if hl := highlight(content); len(hl) > 0 {
			contents[i] = hl[0]
		}
	}
	return contents
}

func (t *FileTab) unreadMarker() string {
	if t.unread {
		return unreadDotStyle.Render("●") + " "
	}
	return "  "
}

func (t *FileTab) displayPath() string {
	if t.path == overallCommentsPath {
		return "Overall comments"
	}
	if t.attachment != nil {
		return "attachments/" + t.attachment.Name
	}
	return t.path
}

// computeChangeChunks groups contiguous changed/deleted lines into navigable chunks.
// Each chunk represents one visual change region that n/N should jump to.
func computeChangeChunks(diff *gitpkg.DiffInfo) []changeChunk {
	if diff == nil {
		return nil
	}

	// Collect all lines that are visually part of a change.
	// Added/modified lines are directly involved.
	// Deleted lines render before afterLine+1, so mark that line.
	involved := make(map[int]bool)
	for ln := range diff.ChangedLines {
		involved[ln] = true
	}
	for afterLine := range diff.DeletedAfter {
		// Deleted lines render just above afterLine+1, so that's
		// the line the cursor should land on.
		target := afterLine + 1
		if target < 1 {
			target = 1
		}
		involved[target] = true
	}

	if len(involved) == 0 {
		return nil
	}

	// Sort line numbers
	lines := make([]int, 0, len(involved))
	for ln := range involved {
		lines = append(lines, ln)
	}
	sort.Ints(lines)

	// Group strictly contiguous lines into chunks.
	var chunks []changeChunk
	start := lines[0]
	end := lines[0]
	for _, ln := range lines[1:] {
		if ln == end+1 {
			end = ln
		} else {
			chunks = append(chunks, changeChunk{startLine: start, endLine: end})
			start = ln
			end = ln
		}
	}
	chunks = append(chunks, changeChunk{startLine: start, endLine: end})

	return chunks
}

// changeSummary combines file status and line counts, or just colored markers.
func (t *FileTab) changeSummary(compact bool, symbols icons.Set) string {
	counts := t.changeCounts(compact, symbols)
	if compact || counts == "" {
		return counts
	}
	return tabCountDelimiter.Render("(") + counts + tabCountDelimiter.Render(")")
}

func (t *FileTab) changeCounts(compact bool, symbols icons.Set) string {
	if t.attachment != nil || t.isBinary && (t.status == "" || t.outsideChanges) {
		return ""
	}
	deleted := 0
	for _, lines := range t.deletedAfter {
		deleted += len(lines)
	}
	status := t.status
	if t.outsideChanges {
		status = ""
	}
	sizes := t.binarySizes
	if sizes == nil && t.isBinary {
		before, after := t.preview.before.info.Bytes, t.preview.after.info.Bytes
		if (before > 0 || status == "added" || status == "untracked") && (after > 0 || status == "deleted") {
			sizes = &gitpkg.BinarySizes{Before: before, After: after}
		}
	}
	return renderChangeCounts(status, len(t.changedLines), deleted, t.isBinary, sizes, compact, symbols)
}

func renderChangeCounts(status string, added, deleted int, binary bool, binarySizes *gitpkg.BinarySizes, compact bool, symbols icons.Set) string {
	var counts []string
	switch status {
	case "added", "untracked":
		counts = append(counts, tabAddedCount.Render(symbols.Glyph(icons.Added, "A")))
	case "deleted":
		counts = append(counts, tabDeletedCount.Render(symbols.Glyph(icons.Removed, "D")))
	case "renamed":
		counts = append(counts, tabCountDelimiter.Foreground(warning).Render(symbols.Glyph(icons.Renamed, "R")))
	default:
		if status == "modified" || (binary && status != "") {
			counts = append(counts, tabCountDelimiter.Foreground(warning).Render(symbols.Glyph(icons.Modified, "M")))
		}
	}
	hasStatusIcon := symbols && len(counts) > 0
	if binary {
		if binarySizes != nil {
			if status != "deleted" {
				counts = append(counts, renderByteCount("+", binarySizes.After, tabAddedCount))
			}
			if status != "added" && status != "untracked" {
				counts = append(counts, renderByteCount("-", binarySizes.Before, tabDeletedCount))
			}
		}
		return strings.Join(counts, " ")
	}
	if added > 0 {
		text := "+"
		if !compact {
			text = fmt.Sprintf("+%d", added)
		}
		counts = append(counts, tabAddedCount.Render(text))
	}
	if deleted > 0 {
		text := "-"
		if !compact {
			text = fmt.Sprintf("-%d", deleted)
		}
		counts = append(counts, tabDeletedCount.Render(text))
	}
	if len(counts) == 0 {
		return ""
	}
	if compact {
		return strings.Join(counts, "")
	}
	text := strings.Join(counts, " ")
	if hasStatusIcon && len(counts) > 1 {
		text = symbols.Join(counts[0], strings.Join(counts[1:], " "))
	}
	return text
}

func renderByteCount(sign string, count int64, valueStyle lipgloss.Style) string {
	value, unit := byteCount(count)
	return valueStyle.Render(sign+value) + lipgloss.NewStyle().Foreground(unitColors[unit]).Render(unit)
}

var byteUnits = [...]string{"B", "KB", "MB", "GB", "TB", "PB", "EB", "ZB", "YB"}

var byteUnitPowers = func() map[string]int {
	powers := make(map[string]int)
	for i, unit := range byteUnits {
		powers[unit] = i
		if i > 0 {
			powers[unit[:1]+"iB"] = i
		}
	}
	powers["kB"] = powers["KB"]
	return powers
}()

func byteCount(count int64) (string, string) {
	value := float64(count)
	unit := 0
	for unit < len(byteUnits)-1 && value >= 999.5 {
		value /= 1000
		unit++
	}
	precision := 0
	if unit > 0 && value < 9.95 {
		precision = 1
	}
	return fmt.Sprintf("%.*f", precision, value), byteUnits[unit]
}

// beforeSourceLines reconstructs only known original text, independent of
// whitespace filtering and split/unified display order.
func (t *FileTab) beforeSourceLines() map[int]string {
	lines := make(map[int]string)
	if t.doc == nil {
		return lines
	}
	diff := t.displayDiff()
	if diff == nil {
		for _, deleted := range t.deletedAfter {
			for _, line := range deleted {
				lines[line.OldLineNum] = line.Content
			}
		}
		return lines
	}
	old := 1
	for n := 0; n <= t.doc.LineCount(); n++ {
		for _, del := range diff.DeletedAfter[n] {
			lines[del.OldLineNum] = del.Content
			old = del.OldLineNum + 1
		}
		next := n + 1
		if !t.doc.HasLine(next) || diff.ChangedLines[next] {
			continue
		}
		if mapped := diff.CommonLines[next]; mapped > 0 {
			old = mapped
		}
		lines[old] = t.doc.Lines[n]
		old++
	}
	return lines
}

func (t *FileTab) matchesCommit(c review.Comment) bool {
	return c.CommitSHA == t.commitSHA && c.CommitBase == t.commitBase
}
