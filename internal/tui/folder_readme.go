package tui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
)

// Use the markup suffixes recognized by GitHub and GitLab, including
// compound reStructuredText suffixes.  Localized names are separate files.
func readmeName(name string) bool {
	base, suffix, dotted := strings.Cut(name, ".")
	if !strings.EqualFold(base, "README") {
		return false
	}
	if !dotted {
		return true
	}
	switch strings.ToLower(suffix) {
	case "txt", "litcoffee", "ad", "adoc", "asc", "asciidoc", "rst", "rest", "rst.txt", "rest.txt",
		"org", "textile", "rdoc", "creole", "wiki", "mediawiki", "pod", "pod6":
		return true
	}
	return readmeMarkdownSuffix(suffix)
}

func readmeMarkdownSuffix(suffix string) bool {
	switch strings.ToLower(suffix) {
	case "md", "markdown", "mdown", "mkd", "mkdn", "mdwn", "mdx", "rmd":
		return true
	}
	return false
}

func folderDocumentName(dir string, entries []os.DirEntry) string {
	note := filepath.Base(dir) + ".md"
	var fallback string
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if readmeName(entry.Name()) {
			return entry.Name()
		}
		if fallback == "" && strings.EqualFold(entry.Name(), note) {
			fallback = entry.Name()
		}
	}
	return fallback
}

// Parse the generated index separately so an unfinished Markdown block
// in the note cannot swallow the separator or the table.
func appendFolderIndex(tab *FileTab, index string) {
	body := strings.TrimRight(tab.doc.Content, "\r\n")
	if !tab.isMarkdown {
		body = "    " + strings.ReplaceAll(body, "\n", "\n    ")
	}
	tab.markdownBreak = strings.Count(body, "\n") + 2
	tab.doc = document.FromContent(tab.path, []byte(body+"\n\n---\n\n"+index))
	tab.resetHighlightCache()
	tab.markdown = nil
	tab.highlighted, tab.isMarkdown = true, true
}

func (t *FileTab) folderLineNumber(source int) int {
	if t.markdownBreak == 0 {
		if t.viewPage != nil {
			return source
		}
		return source - firstDirectoryEntryLine + 1
	}
	if source <= t.markdownBreak-1 {
		return source
	}
	// A blank line and the separator precede the generated index.
	return source - (t.markdownBreak + 2 + firstDirectoryEntryLine) + 1
}

func (m *AppModel) folderNoteSeparator(path string, width int) string {
	line := m.paneRail(contentPane)
	rule := func(n int) string { return line.Render(strings.Repeat("─", n)) }
	if width < 5 {
		return rule(width)
	}
	text := m.icons.Join(m.icons.EOF(), "End of "+browserLabel(filepath.Base(path)))
	text = ansi.Truncate(text, width-4, "…")
	background := inactiveTabStyle.GetBackground()
	if m.focused == contentPane {
		background = lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#F9E5F9"), lipgloss.Color("#3D1C3D"))
	}
	style := line.Background(background)
	label := m.renderTabLabel(style, " "+text+" ")
	gap := width - ansi.StringWidth(label)
	return rule(gap/2) + label + rule(gap-gap/2)
}

func (m *AppModel) finishFolderPage(msg viewPageLoadedMsg) tea.Cmd {
	p := m.folder.pane
	tab := p.tab()
	cmd := p.finishViewPage(msg)
	if tab.viewPage == nil && m.folder.pendingIndex != "" {
		if tab.isMarkdown {
			m.folder.note = tab.doc
		}
		appendFolderIndex(tab, m.folder.pendingIndex)
		m.folder.pendingIndex = ""
		p.rebuildContent()
	}
	return cmd
}

func (f *folderPreview) onNote(line int) bool {
	tab := f.pane.tab()
	return f.pendingIndex != "" || tab.markdownOrigin(line).source <= tab.markdownBreak
}

func (m *AppModel) openFolderNoteLinks() tea.Cmd {
	p := m.folder.pane
	cmd, _ := m.openLineDestinations(p.markdownDestinations(p.tab().cursorLine, false), false)
	return cmd
}

func (m *AppModel) followFolderNoteLink(uri string) tea.Cmd {
	p := m.folder.pane
	if link, ok := wikiLinkFromURI(uri); ok {
		if link.path == "" {
			return m.followFolderFragment(link.fragment, true)
		}
		return m.followWikiLinkFrom(link, false, p)
	}
	if line := markdownFootnoteLine(uri); line > 0 {
		origin := m.currentViewVisit()
		cmd := p.followMarkdownFootnote(uri, line)
		if p.tab().cursorLine != origin.tab.cursorLine {
			m.browsing.back = appendViewVisit(m.browsing.back, origin)
			m.browsing.forward = nil
		}
		return cmd
	}
	if u, err := url.Parse(uri); err == nil {
		if path, ok := p.localLinkPath(uri, false); ok {
			u.Path, u.RawPath = path, ""
			uri = u.String()
		} else if u.Scheme == "" && u.Path == "" && u.Fragment != "" {
			return m.followFolderFragment(u.Fragment, false)
		}
	}
	if cmd, ok := m.followLink(uri); ok {
		return cmd
	}
	return m.reportLocationError("Cannot open link: unsupported or invalid destination.")
}

func (m *AppModel) followFolderFragment(fragment string, wiki bool) tea.Cmd {
	if fragment == "" {
		return nil
	}
	p := m.folder.pane
	line, ok := viewFragmentLine(p.tab(), fragment, wiki)
	if !ok {
		return m.reportLocationError("Anchor not found: " + fragment)
	}
	m.rememberViewVisit()
	p.tab().cursorLine, p.tab().cursorSide = line, ""
	p.revealCursorJump(jumpToSection)
	return nil
}
