package tui

import (
	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
)

type markdownCache struct {
	doc           *document.Document
	diff          *gitpkg.DiffInfo
	content       string
	partial       bool
	after         *markdownSource
	before        *markdownSource
	wiki          *wikiEmbedCache
	foldStates    map[*markdownFold]bool
	panelStates   map[*markdownPanel]int
	tableSorts    map[int]tableSort
	footnoteVisit footnoteVisit
}

func (t *FileTab) ensureMarkdownCache() {
	info := t.displayDiff()
	if t.doc == nil || !t.isMarkdown || t.markdown != nil && t.markdown.doc == t.doc && t.markdown.diff == info && t.markdown.content == t.doc.Content && t.markdown.partial == (t.doc.Known != nil) {
		return
	}
	frontmatter := true
	var splits []int
	if t.markdownProjection != nil {
		frontmatter, splits = t.markdownFilterState.frontmatter, t.markdownProjection.splits
	} else if t.markdownBreak > 0 {
		splits = []int{t.markdownBreak}
	}
	cache := &markdownCache{doc: t.doc, diff: info, content: t.doc.Content, partial: t.doc.Known != nil,
		after: parseMarkdownSections(t.doc.Lines, t.doc.Known, t.syntax, t.symbols, true, frontmatter, splits)}
	if info != nil {
		oldLines := t.beforeSourceLines()
		last := 0
		for n := range oldLines {
			last = max(last, n)
		}
		lines := make([]string, last)
		var known map[int]bool
		if t.doc.Known != nil {
			known = make(map[int]bool)
		}
		for n, line := range oldLines {
			lines[n-1] = line
			if known != nil {
				known[n] = true
			}
		}
		cache.before = parseMarkdownWithSyntax(lines, known, t.syntax, t.symbols)
		for after, before := range info.CommonLines {
			if len(cache.before.footnoteRefs[before]) > 0 && len(cache.after.footnoteRefs[after]) == 0 {
				cache.after.addFootnoteReturn(after)
			}
		}
		cache.markLinkChanges(info)
	}
	cache.after.addCalloutControls(false)
	if cache.before != nil {
		cache.before.addCalloutControls(true)
	}
	t.markdown = cache
}

func (t *FileTab) markdownDisplayLine(line int, before bool, fallback string, inline []gitpkg.InlineSegment, images []linkSpan) string {
	t.ensureMarkdownCache()
	var source *markdownSource
	if t.markdown != nil {
		source = t.markdown.after
		if before {
			source = t.markdown.before
		}
	}
	base, changed := diffCommonTextBg, diffAddedTextBg
	if before {
		changed = diffDeletedTextBg
	}
	raw := t.markdownSourceAt(line, before)
	if source == nil || line <= 0 || line > len(source.lines) || source.lines[line-1].source != fallback {
		// Standalone deleted lines and test fixtures may have no document cache.
		source = parseMarkdownWithSyntax([]string{fallback}, nil, t.syntax, t.symbols)
		line = 1
	}
	parsed := &source.lines[line-1]
	if raw {
		return parsed.renderTokens(inline, base, changed, images, true)
	}
	if parsed.panel != nil && line == t.panelHeaderLine(parsed.panel) {
		return t.renderPanelTabs(parsed.panel, before)
	}
	if section := parsed.fold; section != nil && section.first == line && section.label != "" {
		uri := foldURI(line, before)
		header := markdownLine{source: fallback, tokens: []markdownToken{
			{end: len(fallback), text: section.label, uri: uri, style: markdownBold | markdownAtomic},
			{start: len(fallback), end: len(fallback), text: trailingDisclosureGlyph(t.symbols, !t.foldOpen(section)), uri: uri,
				style: markdownFoldToggle, decoration: closingDecoration},
		}}
		return header.renderTokens(inline, base, changed, nil, false)
	}
	if parsed.hasOwnBackground() {
		base = lipgloss.Style{}
	}
	return parsed.render(inline, base, changed, images)
}

func (line *markdownLine) hasOwnBackground() bool {
	return line != nil && (line.headingLevel != 0 || line.headingEdge != nil ||
		line.fenceEdge.width > 0 && line.previewTokens == nil)
}

// markdownDisplayLineInfo renders a document line and also returns its plain
// text and display width when the cached rendering was reused.
func (t *FileTab) markdownDisplayLineInfo(line int, before bool, fallback string, inline []gitpkg.InlineSegment, images []linkSpan) (display, plain string, width int, measured bool) {
	display = t.markdownDisplayLine(line, before, fallback, inline, images)
	if t.markdown != nil {
		source := t.markdown.after
		if before {
			source = t.markdown.before
		}
		if source != nil && line > 0 && line <= len(source.lines) {
			if cached := source.lines[line-1].cacheSlot(inlineKey(inline)); cached.set && cached.text == display {
				return display, cached.plain, cached.width, true
			}
		}
	}
	return display, "", 0, false
}

func (t *FileTab) markdownTableCells(line int, links []linkSpan, inline []gitpkg.InlineSegment) []string {
	t.ensureMarkdownCache()
	return t.markdown.after.lines[line-1].renderTableCells(inline, diffCommonTextBg, diffAddedTextBg, links)
}
