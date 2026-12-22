package tui

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/crittylabs/critty/v4/internal/review"
)

// A bare @path can start after whitespace, punctuation, or a symbol.
// Paths accept extensionless names and letters, marks, and digits from any
// script. Prose can follow the optional line and column suffix directly.
var fileReferencePattern = regexp.MustCompile(`(^|[\s\p{Z}\p{P}\p{S}])@((?:[\p{L}\p{M}\p{N}._/-]|\\[^\r\n])+)(?:(?: +|#)L([0-9]+)(?::([0-9]+)(?:-([0-9]+))?|-L([0-9]+))?)?`)

var commentReferencePattern = regexp.MustCompile(`\bc_[a-f0-9]{6,}\b`)

func (m *AppModel) copyReference() tea.Cmd {
	text := m.selectedCommentID()
	if text == "" {
		if len(m.tabs) == 0 {
			return nil
		}
		t := m.tab()
		if m.focused != contentPane || t.path == "" || strings.ContainsAny(t.path, "\r\n") {
			return nil
		}
		text = "@" + escapeReferencePath(t.path)
		if t.attachment != nil {
			text = "@@" + escapeReferencePath(m.attachmentReferenceName(t.path))
		}
		first, last := m.selectionRange()
		if m.selectionSide() != "" || t.doc == nil || !t.doc.HasLine(first) || !t.doc.HasLine(last) {
			first, last = 0, 0
		} else {
			text += "#" + referenceRangeLabel(t.markdownOrigin(first).source, 0, t.markdownOrigin(last).source, 0)
		}
		m.flashFileReference(first, last)
	}
	return tea.Batch(m.copyText(text), m.flashNotice("Copied reference to kill ring and system clipboard: "+text))
}

func (m *AppModel) commentReferenceTab(id string) (int, bool) {
	index := -1
	for i, t := range m.tabs {
		if t.state == nil {
			continue
		}
		for _, c := range t.state.Comments {
			if c.ID == id {
				if index >= 0 {
					return 0, false
				}
				index = i
			}
		}
	}
	return index, index >= 0
}

func (m *AppModel) navigateCommentReference(uri string) bool {
	id := commentNavigationID(uri, "comment")
	if id == "" {
		return false
	}
	i, ok := m.commentReferenceTab(id)
	if !ok {
		return false
	}
	origin := m.currentViewVisit()
	if m.viewMode {
		m.viewMode = false
		m.recalculateLayout()
	}
	m.tab().selecting = false
	m.tabs[i].selecting = false
	for _, target := range m.commentTargets(i) {
		if target.id == id {
			m.selectComment(i, target)
			m.browsing.back = appendViewVisit(m.browsing.back, origin)
			m.browsing.forward = nil
			return true
		}
	}
	return false
}

func referenceWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r)
}

// escapeReferencePath writes path in the @path notation. Letters, marks and
// digits of any script pass through, as does an underscore between two of
// them; everything else is escaped so it neither ends the reference nor acts
// as Markdown punctuation in other renderers.
func escapeReferencePath(path string) string {
	runes := []rune(path)
	var out strings.Builder
	for i, r := range runes {
		plain := referenceWordRune(r) || strings.ContainsRune("./-", r)
		if r == '_' {
			plain = i > 0 && i+1 < len(runes) && referenceWordRune(runes[i-1]) && referenceWordRune(runes[i+1])
		}
		if !plain {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String()
}

// resolveReferencePath returns the longest prefix of the escaped reference
// text naming a regular file, so prose in scripts without word spacing can
// follow a path directly (@main.goを参照). Only unescaped non-ASCII runes are
// dropped; ASCII terminators are explicit in the notation.
func resolveReferencePath(raw string, target func(string) (string, bool)) (string, int) {
	if path, ok := target(unescapeReferencePath(raw)); ok {
		return path, len(raw)
	}
	var cuts []int
	for i := 0; i < len(raw); {
		r, size := utf8.DecodeRuneInString(raw[i:])
		if r == '\\' {
			_, next := utf8.DecodeRuneInString(raw[i+size:])
			i += size + next
			continue
		}
		if r >= utf8.RuneSelf {
			cuts = append(cuts, i)
		}
		i += size
	}
	for j := len(cuts) - 1; j >= 0; j-- {
		if cuts[j] == 0 {
			break
		}
		if path, ok := target(unescapeReferencePath(raw[:cuts[j]])); ok {
			return path, cuts[j]
		}
	}
	return "", 0
}

func (m *AppModel) referenceTarget(path string) (string, bool) {
	_, attached := m.attachments[path]
	resolved := m.sourcePath(path)
	if attached || regularFile(resolved) {
		return path, true
	}
	for _, tab := range m.tabs {
		if m.sourcePath(tab.path) == resolved {
			return path, true
		}
	}
	return "", false
}

// attachmentTarget returns the tab path of the one attachment whose source
// path ends with name, as written after @@.
func (m *AppModel) attachmentTarget(name string) (string, bool) {
	if name == "" || filepath.IsAbs(name) {
		return "", false
	}
	suffix := "/" + filepath.ToSlash(filepath.Clean(name))
	target := ""
	for path, doc := range m.attachments {
		if doc.Removed || !strings.HasSuffix("/"+attachmentSourceName(doc), suffix) {
			continue
		}
		if target != "" {
			return "", false
		}
		target = path
	}
	return target, target != ""
}

func attachmentSourceName(doc review.AttachedDocument) string {
	if doc.Source == "" {
		return filepath.ToSlash(doc.Name)
	}
	return filepath.ToSlash(doc.Source)
}

// attachmentReferenceName returns the shortest end of an attachment's source
// path that names it alone, falling back to its tab path.
func (m *AppModel) attachmentReferenceName(path string) string {
	parts := strings.Split(attachmentSourceName(m.attachments[path]), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		name := strings.Join(parts[i:], "/")
		if target, ok := m.attachmentTarget(name); ok && target == path {
			return name
		}
	}
	return path
}

func unescapeReferencePath(path string) string {
	var out strings.Builder
	escaped := false
	for _, r := range path {
		if r == '\\' && !escaped {
			escaped = true
			continue
		}
		out.WriteRune(r)
		escaped = false
	}
	return out.String()
}

func (m *AppModel) linkReferences(body string, omitFile func(start, end int) bool) string {
	var out strings.Builder
	end := 0
	for _, span := range m.referenceSpans(body) {
		if omitFile != nil && strings.HasPrefix(span.uri, "critty://source?") && omitFile(span.start, span.end) {
			continue
		}
		out.WriteString(body[end:span.start])
		out.WriteString(linkedText(span.uri, "\x1b[4m"+body[span.start:span.end]+"\x1b[24m"))
		end = span.end
	}
	out.WriteString(body[end:])
	return out.String()
}

func (m *AppModel) referenceSpans(body string) []linkSpan {
	if !strings.Contains(body, "@") && !strings.Contains(body, "c_") {
		return nil
	}
	var spans []linkSpan
	for _, match := range fileReferencePattern.FindAllStringSubmatchIndex(body, -1) {
		if body[match[2]:match[3]] == "\\" {
			continue // escaped @
		}
		if match[1] < len(body) && body[match[1]] == '\\' {
			continue // incomplete escape, not a reference to the shorter prefix
		}
		target, start := m.referenceTarget, match[4]-1 // include @, preserve the preceding character
		if match[3] > match[2] && attachmentReferenceMarker(body, match[2]) {
			target, start = m.attachmentTarget, match[2]
		}
		path, used := resolveReferencePath(body[match[4]:match[5]], target)
		if used == 0 {
			continue
		}
		if used < match[5]-match[4] {
			match[1], match[5], match[6] = match[4]+used, match[4]+used, -1
		}
		location, ok := fileReferenceLocation(body, path, match)
		if !ok {
			continue
		}
		spans = append(spans, linkSpan{start: start, end: match[1], uri: location.uri()})
	}
	for _, match := range commentReferencePattern.FindAllStringIndex(body, -1) {
		id := body[match[0]:match[1]]
		if _, ok := m.commentReferenceTab(id); !ok {
			continue
		}
		spans = append(spans, linkSpan{start: match[0], end: match[1], uri: commentNavigationURI("comment", id)})
	}
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].start == spans[j].start {
			return spans[i].end > spans[j].end
		}
		return spans[i].start < spans[j].start
	})
	end := 0
	result := spans[:0]
	for _, span := range spans {
		if span.start >= end {
			result = append(result, span)
			end = span.end
		}
	}
	return result
}

func (m *AppModel) markdownReferenceSpans(line *markdownLine) []linkSpan {
	return slices.DeleteFunc(m.referenceSpans(line.source), func(ref linkSpan) bool {
		if strings.HasPrefix(ref.uri, "critty://source?") && line.intersectsCode(ref.start, ref.end) {
			return true
		}
		return slices.ContainsFunc(line.tokens, func(token markdownToken) bool {
			return token.uri != "" && ref.start < token.end && ref.end > token.start
		})
	})
}

func (line *markdownLine) intersectsCode(start, end int) bool {
	return line.codeBlock || slices.ContainsFunc(line.tokens, func(token markdownToken) bool {
		return token.style&markdownCode != 0 && start < token.end && end > token.start
	})
}

func (m *AppModel) documentLinkSpans(line int, before bool) []linkSpan {
	t := m.tab()
	if t.symlinkSide(before) {
		ref := lineRef{line: line}
		text := t.doc.LineAt(line)
		if before {
			ref.side = "old"
			text = t.beforeSourceLines()[line]
		}
		if uri := m.symlinkDestination(t, ref); uri != "" && text != "" {
			return []linkSpan{{start: 0, end: len(text), uri: uri}}
		}
		return nil
	}
	if t.isCode {
		return nil
	}
	spans := m.imageSpans(line, before)
	if t.attachment == nil || before || t.doc == nil || !t.doc.HasLine(line) {
		return spans
	}
	var refs []linkSpan
	if t.isMarkdown {
		t.ensureMarkdownCache()
		refs = m.markdownReferenceSpans(&t.markdown.after.lines[line-1])
	} else {
		refs = m.referenceSpans(t.doc.Lines[line-1])
	}
	for _, ref := range refs {
		if !slices.ContainsFunc(spans, func(span linkSpan) bool {
			return ref.start < span.end && ref.end > span.start
		}) {
			spans = append(spans, ref)
		}
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	return spans
}

// attachmentReferenceMarker reports whether the character before a
// reference's @ is the first @ of the @@name notation for attachments.
func attachmentReferenceMarker(body string, at int) bool {
	if body[at] != '@' {
		return false
	}
	if at == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(body[:at])
	return r != '\\' && r != '@' && (unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r))
}

func fileReferenceLocation(text, path string, match []int) (sourceLocation, bool) {
	query := url.Values{"path": {path}, "line": {"0"}}
	if match[6] >= 0 {
		query.Set("line", text[match[6]:match[7]])
		if match[8] >= 0 {
			query.Set("column", text[match[8]:match[9]])
		}
		if match[10] >= 0 {
			query.Set("end", text[match[10]:match[11]])
		}
		if match[12] >= 0 {
			query.Set("endLine", text[match[12]:match[13]])
		}
	}
	location, ok := sourceLinkLocation(query)
	return location, ok && (match[6] < 0 || location.line > 0)
}

func sourceLink(uri string) (sourceLocation, bool) {
	if strings.HasPrefix(uri, "@") && strings.Contains(uri, "#L") {
		match := fileReferencePattern.FindStringSubmatchIndex(uri)
		if match != nil && match[1] == len(uri) && match[4] == 1 && match[6] == match[5]+2 && uri[match[5]] == '#' {
			return fileReferenceLocation(uri, unescapeReferencePath(uri[match[4]:match[5]]), match)
		}
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "critty" || u.Host != "source" {
		return sourceLocation{}, false
	}
	return sourceLinkLocation(u.Query())
}

// linkedSource is sourceLink for link destinations, which can also name an
// attachment as @@name#L64.
func (m *AppModel) linkedSource(uri string) (sourceLocation, bool) {
	name, attached := strings.CutPrefix(uri, "@@")
	if !attached {
		return sourceLink(uri)
	}
	location, ok := sourceLink("@" + name)
	if !ok {
		return sourceLocation{}, false
	}
	location.path, ok = m.attachmentTarget(location.path)
	return location, ok
}

func sourceLinkLocation(query url.Values) (sourceLocation, bool) {
	path := query.Get("path")
	line, err := strconv.Atoi(query.Get("line"))
	if err != nil || line < 0 || path == "" {
		return sourceLocation{}, false
	}
	location := sourceLocation{path: path, line: line}
	if column := query.Get("column"); column != "" {
		location.column, err = strconv.Atoi(column)
		if err != nil || location.column < 1 || line == 0 {
			return sourceLocation{}, false
		}
		location.endColumn = location.column
	}
	if end := query.Get("end"); end != "" {
		location.endColumn, err = strconv.Atoi(end)
		if err != nil || location.endColumn < location.column || location.column == 0 {
			return sourceLocation{}, false
		}
	}
	if end := query.Get("endLine"); end != "" {
		location.endLine, err = strconv.Atoi(end)
		if err != nil || line == 0 || location.endLine < line || location.column != 0 {
			return sourceLocation{}, false
		}
	}
	return location, true
}

// Read the composed terminal cell rather than estimating offsets in the raw
// comment. Canvas preserves links through wrapping, clipping and wide glyphs.
func (m *AppModel) referenceAt(x, y int) string {
	if m.width <= 0 || m.height <= 0 || m.folder.pane == nil && (len(m.tabs) == 0 || m.tab().state == nil) {
		return ""
	}
	screen, _ := m.renderReviewScreen()
	canvas := lipgloss.NewCanvas(m.width, m.height)
	canvas.Compose(lipgloss.NewLayer(screen))
	cell := canvas.CellAt(x, y)
	// Continuation cells of a wide glyph have no link of their own.
	if cell != nil && cell.Width == 0 {
		for col := x - 1; col >= 0; col-- {
			lead := canvas.CellAt(col, y)
			if lead == nil {
				break
			}
			if lead.Width > 0 {
				if col+lead.Width > x {
					cell = lead
				}
				break
			}
		}
	}
	if cell == nil {
		return ""
	}
	return cell.Link.URL
}

// Content links activate on release so dragging their labels can select text.
func (m *AppModel) activateReference(uri string) (tea.Cmd, bool) {
	if path, ok := symlinkDestinationPath(uri); ok {
		return m.followSymlinkDestination(path), true
	}
	if p := m.folder.pane; p != nil && m.folder.onNote(p.tab().cursorLine) {
		return m.followFolderNoteLink(uri), true
	}
	if strings.HasPrefix(uri, panelTabPrefix) {
		if len(m.tabs) == 0 || !m.tab().activatePanelTab(uri) {
			return nil, false
		}
		m.focused = contentPane
		if m.hasTextSelection() {
			m.textSelection.retainForPanelSwitch(m.tab().doc)
		}
		m.rebuildContent()
		m.scrollToCursor()
		return nil, true
	}
	if ref, ok := foldRef(uri); ok {
		return nil, m.toggleMarkdownFold(ref)
	}
	if m.navigateCommentReference(uri) {
		return nil, true
	}
	if ids := quotedThreadIDs(uri); len(ids) > 0 {
		return nil, m.followQuotedThreads(ids)
	}
	if _, _, ok := backlinkSource(uri); ok {
		return m.openLineDestinations([]referenceChoice{{uri: uri}}, false)
	}
	if id := commentNavigationID(uri, "quote"); id != "" {
		return nil, m.navigateQuotedSource(id)
	}
	if location, ok := m.linkedSource(uri); ok {
		return m.navigateSource(location), true
	}
	if cmd, ok := m.openImageLink(uri); ok {
		return cmd, true
	}
	if cmd, ok := m.followLink(uri); ok || uri == "" {
		return cmd, ok
	}
	return m.reportLocationError("Cannot open link: unsupported or invalid destination."), true
}
