package tui

import (
	"bytes"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/document"
	gitpkg "github.com/crittylabs/critty/v3/internal/git"
)

type wikiEmbedKey struct {
	link   wikiLink
	before bool
}

const wikiEmbedIndent = 4

type wikiEmbedCache struct {
	notes map[wikiEmbedKey][]markdownLine
}

type wikiEmbedNote struct {
	path, text string
}

type wikiEmbedsLoadedMsg struct {
	cache *markdownCache
	notes map[wikiEmbedKey]wikiEmbedNote
}

func (m *AppModel) prepareWikiEmbeds() tea.Cmd {
	if len(m.tabs) == 0 {
		return nil
	}
	main := m.loadWikiEmbeds(m.tab())
	if m.story.document != nil && m.sidebarView == storyView && m.sidebarVisible() {
		return tea.Batch(main, m.loadWikiEmbeds(&m.story.tab))
	}
	return main
}

func (m *AppModel) loadWikiEmbeds(tab *FileTab) tea.Cmd {
	cache := tab.markdown
	if cache == nil || cache.wiki != nil || tab.markdownSourceView {
		return nil
	}
	cache.wiki = &wikiEmbedCache{}
	origin := tab.path
	if tab.attachment != nil {
		origin = tab.attachment.Source
	}
	if origin != "" {
		origin = m.sourcePath(origin)
	}
	oldOrigin := origin
	if tab.attachment == nil && tab.oldPath != "" {
		oldOrigin = m.sourcePath(tab.oldPath)
	}
	keys := make(map[wikiEmbedKey]bool)
	for _, source := range []*markdownSource{cache.after, cache.before} {
		if source == nil {
			continue
		}
		for _, line := range source.lines {
			for _, link := range line.wikiEmbeds {
				keys[wikiEmbedKey{link: link, before: source == cache.before}] = true
			}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	local := tab.attachment != nil || tab.viewDocument || !m.multiFile
	root := m.sourcePath(".")
	reviewSource := m.imageSource()
	canReadFiles := tab.attachment != nil || m.patch == nil && !tab.outsideChanges
	current, previous := cache.after, cache.before
	return func() tea.Msg {
		notes := make(map[wikiEmbedKey]wikiEmbedNote)
		files := make(map[struct {
			path   string
			before bool
		}]wikiEmbedNote)
		for key := range keys {
			path, snapshot := origin, current
			if key.before {
				path, snapshot = oldOrigin, previous
			}
			if key.link.path == "" {
				notes[key] = wikiEmbedNote{path: path, text: snapshot.source}
				continue
			}
			if path == "" || !canReadFiles {
				continue
			}
			matches, err := resolveWikiPath(path, key.link.path)
			if err != nil || len(matches) != 1 || !markdownPath(matches[0].path) {
				continue
			}
			target := matches[0].path
			if target == path {
				if key.link.fragment != "" {
					notes[key] = wikiEmbedNote{path: path, text: snapshot.source}
				}
				continue
			}
			// An automatic embed can read notes in the same vault, or in
			// the source directory when the document has no vault.
			scope := wikiVaultRoot(filepath.Dir(path))
			if scope == "" {
				scope = filepath.Dir(path)
			}
			if !wikiFileInVault(target, scope) {
				continue
			}
			file := struct {
				path   string
				before bool
			}{target, key.before}
			note, cached := files[file]
			if !cached {
				note = readWikiEmbed(target, root, local, key.before, reviewSource)
				files[file] = note
			}
			if note.path != "" {
				notes[key] = note
			}
		}
		return wikiEmbedsLoadedMsg{cache: cache, notes: notes}
	}
}

func readWikiEmbed(path, root string, local, before bool, source gitpkg.ReviewSource) wikiEmbedNote {
	target := path
	if local {
		source = gitpkg.ReviewSource{}
		before = false
	} else if before || source.Scope == "staged" || source.Scope == "range" {
		relative, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(relative) {
			return wikiEmbedNote{}
		}
		target = relative
	}
	data, err := source.PreviewContent(target, before, maxPreviewBytes)
	if err != nil || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return wikiEmbedNote{}
	}
	return wikiEmbedNote{path: path, text: string(data)}
}

func (m *AppModel) finishWikiEmbeds(msg wikiEmbedsLoadedMsg) {
	if len(m.tabs) == 0 {
		return
	}
	tab := m.tab()
	if tab.markdown != msg.cache {
		if m.story.tab.markdown == msg.cache {
			m.setWikiEmbeds(&m.story.tab, msg)
			m.layoutStory()
			return
		}
		for i := range m.tabs {
			if m.tabs[i].markdown == msg.cache {
				m.setWikiEmbeds(&m.tabs[i], msg)
				break
			}
		}
		return
	}
	m.setWikiEmbeds(tab, msg)
	m.rebuildContent()
}

func (m *AppModel) setWikiEmbeds(tab *FileTab, msg wikiEmbedsLoadedMsg) {
	parsed := make(map[wikiEmbedNote]*markdownSource)
	tab.markdown.wiki.notes = make(map[wikiEmbedKey][]markdownLine)
	for key, note := range msg.notes {
		source := parsed[note]
		if source == nil {
			doc := document.FromContent(note.path, []byte(note.text))
			source = parseMarkdownContent(doc.Lines, nil, tab.syntax, tab.symbols, false)
			for i := range source.lines {
				for j := range source.lines[i].tokens {
					token := &source.lines[i].tokens[j]
					token.uri = wikiEmbedDisplayLink(note.path, token.uri)
				}
			}
			parsed[note] = source
		}
		first, end := wikiEmbedRange(source, key.link.fragment)
		tab.markdown.wiki.notes[key] = source.lines[first:end]
	}
}

func wikiEmbedDisplayLink(path, destination string) string {
	u, err := url.Parse(destination)
	if err != nil || destination == "" || strings.HasPrefix(u.Scheme, "critty") {
		return ""
	}
	if u.Scheme == "" && u.Host == "" && path != "" {
		if u.Path == "" {
			u.Path = path
		} else if !filepath.IsAbs(u.Path) {
			u.Path = filepath.Join(filepath.Dir(path), filepath.FromSlash(u.Path))
		}
		u.RawPath = ""
	}
	return u.String()
}

func wikiEmbedRange(source *markdownSource, fragment string) (first, end int) {
	if fragment == "" {
		first, end = 0, len(source.lines)
		for first < end && (source.lines[first].frontmatter || strings.TrimSpace(source.lines[first].source) == "") {
			first++
		}
		for end > first && strings.TrimSpace(source.lines[end-1].source) == "" {
			end--
		}
		return first, end
	}
	line, ok := source.wikiFragmentLine(fragment)
	if !ok {
		return 0, 0
	}
	first = line - 1
	if strings.HasPrefix(fragment, "^") {
		row := first
		if strings.TrimSpace(source.lines[row].source) == "^"+source.lines[row].wikiBlock {
			for row > 0 {
				row--
				if strings.TrimSpace(source.lines[row].source) != "" {
					break
				}
			}
		}
		if mark := source.markAt(row); mark != nil {
			return mark.first, mark.last + 1
		}
		return row, row + 1
	}
	level := 0
	end = len(source.lines)
	for _, heading := range source.headings {
		if heading.line == line {
			level = heading.level
		} else if heading.line > line && heading.level <= level {
			end = heading.line - 1
			break
		}
	}
	for end > first && strings.TrimSpace(source.lines[end-1].source) == "" {
		end--
	}
	return first, end
}

func (m *AppModel) wikiEmbedRows(line int, before bool, width int, inline []gitpkg.InlineSegment) []string {
	t := m.tab()
	parsed := t.markdownParsedLine(line, before)
	if parsed == nil || len(parsed.wikiEmbeds) == 0 || parsed.tableRow || t.markdown.wiki == nil || len(t.markdown.wiki.notes) == 0 {
		return nil
	}
	embeds := make(map[string]string)
	textWidth := max(1, width-wikiEmbedIndent)
	for _, link := range parsed.wikiEmbeds {
		note := t.markdown.wiki.notes[wikiEmbedKey{link: link, before: before}]
		if len(note) == 0 {
			continue
		}
		lines := make([]string, len(note))
		for i := range note {
			line := &note[i]
			line.previewWidth = textWidth
			lines[i] = line.render(nil, lipgloss.Style{}, lipgloss.Style{}, nil)
		}
		embeds[wikiEmbedPrefix+link.query()] = strings.Join(lines, "\n")
	}
	if len(embeds) == 0 {
		return nil
	}
	changed := diffAddedTextBg
	if before {
		changed = diffDeletedTextBg
	}
	content := parsed.renderTokensWithEmbeds(inline, diffCommonTextBg, changed, m.documentLinkSpans(line, before), false, embeds)
	var rows []string
	for _, line := range strings.Split(content, "\n") {
		rows = append(rows, hardwrapStyledRows(line, textWidth)...)
	}
	return rows
}

func wikiEmbedRowText(text, gutter string) string {
	blue := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#2369BF"), lipgloss.Color("#4C8DE6"))
	bar := lipgloss.NewStyle().Foreground(blue).Render("▎")
	return gutter + bar + strings.Repeat(" ", wikiEmbedIndent-1) + text
}

func (l *renderedContentLayout) appendWikiEmbedRows(b *strings.Builder, rows []string, gutter, raw string, target contentMouseTarget) {
	for i, row := range rows {
		prefix := gutter
		if i > 0 {
			prefix = strings.Repeat(" ", l.gutter+target.panelInset)
		}
		l.addWikiEmbedSpan(len(l.rows), l.gutter+target.panelInset+wikiEmbedIndent, 0, row, raw, target)
		l.appendBlock(b, wikiEmbedRowText(row, prefix), target)
	}
}

func (l *renderedContentLayout) addWikiEmbedSpan(row, left, column int, text, raw string, target contentMouseTarget) {
	if target.line <= 0 || target.annotation || text == "" {
		return
	}
	l.textSpans = append(l.textSpans, contentTextSpan{
		row: row, left: left, right: left + ansi.StringWidth(text), column: column,
		panelInset: target.panelInset,
		ref:        lineRef{line: target.line, side: target.side}, text: ansi.Strip(text), source: raw,
		mapped: true, wikiEmbed: true,
	})
}
