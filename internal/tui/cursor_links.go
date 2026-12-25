package tui

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/v2/ast"
)

type linkOpenErrorMsg string

// markdownLinkRefs uses the Markdown and HTML parsers to exclude code and
// resolve links and plain web URLs.  Images are collected separately.
func markdownLinkRefs(source string) []markdownImageRef {
	data := []byte(source)
	root := markdownLinkParser.Parse(data)
	lines := sourceLineCursor{text: source}
	var refs []markdownImageRef
	add := func(start, end int, destination string) {
		if start < 0 || end < start || end > len(source) {
			return
		}
		line, column := lines.position(start)
		if next := strings.IndexByte(source[start:end], '\n'); next >= 0 {
			end = start + next
		}
		refs = append(refs, markdownImageRef{line: line,
			destination: destination, start: column, end: column + end - start})
	}
	err := ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *wikiLinkNode:
			add(n.span.start, n.span.end, n.uri())
		case *ast.Link:
			start := n.Pos()
			end := start
			if n.Reference != nil {
				end = n.Reference.Value.Index().Stop
			} else {
				end = max(n.Destination.Index().Stop, n.Title.Index().Stop)
			}
			// The parser's source ranges stop before the closing delimiter.
			end = min(max(start+1, end), len(source))
			for end < len(source) && source[end] != '\n' {
				c := source[end]
				end++
				if c == ')' || c == ']' {
					break
				}
			}
			add(start, end, n.Destination.Str(data))
		case *ast.AutoLink:
			i := n.Text.Index()
			add(i.Start, i.Stop, n.Destination.Str(data))
		case *ast.RawHTML, *ast.HTMLBlock:
			markdownHTMLReferences(n, source, "a", "href", add)
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil
	}
	return refs
}

func (m *AppModel) openReferenceAtCursor() tea.Cmd {
	if m.isTextModal() && m.modalFocus == 0 {
		return m.openCommentReference(true)
	}
	if id := m.selectedCommentID(); id != "" && m.navigateQuotedSource(id) {
		return nil
	}
	t := m.tab()
	if t.isBinary || t.cursorOnAnnotation || t.cursorLine == 0 || t.doc == nil {
		return m.openImageAtCursor()
	}
	var choices []referenceChoice
	if m.focused == contentPane {
		ref := lineRef{line: t.cursorLine, side: t.cursorSide}
		if len(m.explicitBacklinks(t)[ref]) > 0 {
			choices = append(choices, referenceChoice{uri: sourceBacklinksURI(t.path, ref)})
		} else {
			for _, id := range quoteIDsOnLine(t, ref) {
				choices = append(choices, referenceChoice{uri: commentNavigationURI("comment", id)})
			}
		}
	}
	if !t.isCode {
		choices = append(choices, m.markdownDestinations(t.cursorLine, t.cursorSide == "old")...)
	}
	if m.focused == contentPane {
		if copy, ok := t.markdownCodeChoice(t.cursorLine, t.cursorSide == "old"); ok {
			choices = append(choices, copy)
		}
	}
	if cmd, ok := m.openLineDestinations(choices, false); ok {
		return cmd
	}
	return m.openImageAtCursor()
}

// documentRefs parses a document's links and images once, so that looking
// for the next link does not parse it again for every line.
func (m *AppModel) documentRefs(source string) (links, images []markdownImageRef) {
	cache := &m.linkRefs
	if !cache.valid || cache.source != source {
		*cache = documentRefCache{source: source, valid: true, links: markdownLinkRefs(source), images: markdownImageRefs(source)}
	}
	return cache.links, cache.images
}

type documentRefCache struct {
	source        string
	valid         bool
	links, images []markdownImageRef
}

func (m *AppModel) markdownDestinations(line int, before bool) []referenceChoice {
	t := m.tab()
	if t.symlinkSide(before) {
		ref := lineRef{line: line}
		text := t.doc.LineAt(line)
		if before {
			ref.side = "old"
			text = t.beforeSourceLines()[line]
		}
		if uri := m.symlinkDestination(t, ref); uri != "" && text != "" {
			return []referenceChoice{{uri: uri, text: text, end: len(text)}}
		}
		return nil
	}
	var choices []referenceChoice
	source := t.doc.Content
	raw := t.doc.LineAt(line)
	var parsed *markdownLine
	t.ensureMarkdownCache()
	if before {
		source, raw = "", ""
	}
	if t.markdown != nil {
		doc := t.markdown.after
		if before {
			doc = t.markdown.before
		}
		if doc != nil && line > 0 && line <= len(doc.lines) {
			parsed = &doc.lines[line-1]
			source, raw = doc.source, parsed.source
		}
	}
	add := func(uri, label string, start, end int) {
		if label == "" && start >= 0 && start < end && end <= len(raw) {
			label = raw[start:end]
		}
		heading := referenceColumnLabel(raw, label, start, end)
		styled := mdLinkStyle.Render(headerLabel(label))
		if heading != "" && parsed != nil {
			side := ""
			if before {
				side = "old"
			}
			excerpt := referenceExcerpt(t, sourceTextRange{ref: lineRef{line: line, side: side}, text: raw, start: start, end: end})
			if ansi.Strip(excerpt) == headerLabel(label) {
				styled = excerpt
			}
		}
		choices = append(choices, referenceChoice{uri: uri, label: heading,
			heading: highlightedReferenceHeading(heading, styled), text: label, start: start, end: end})
	}
	if parsed != nil && parsed.frontmatter {
		for _, span := range parsed.frontmatterLinks {
			add(span.uri, "", span.start, span.end)
		}
		return choices
	}
	if parsed != nil {
		for _, token := range parsed.tokens {
			if markdownFootnoteLine(token.uri) != 0 || token.uri != "" && token.style&markdownDelimiter != 0 {
				add(token.uri, token.text, token.start, token.end)
			}
		}
	}
	links, imageRefs := m.documentRefs(source)
	for _, span := range m.documentLinkSpans(line, before) {
		if _, source := m.linkedSource(span.uri); source && slices.ContainsFunc(links, func(link markdownImageRef) bool {
			return link.line == line && span.start < link.end && span.end > link.start
		}) {
			continue
		}
		add(span.uri, "", span.start, span.end)
	}
	var images []markdownImage
	for _, image := range t.markdownImages {
		if image.line == line && image.before == before && image.renderBody == "" {
			images = append(images, image)
			if !slices.ContainsFunc(choices, func(choice referenceChoice) bool { return choice.uri == image.target().uri() }) {
				add(image.target().uri(), "", image.start, image.end)
			}
		}
	}
	for _, ref := range imageRefs {
		if ref.line == line && !slices.ContainsFunc(images, func(image markdownImage) bool { return image.start == ref.start }) {
			add(ref.destination, "", ref.start, ref.end)
		}
	}
	for _, ref := range links {
		if ref.line == line {
			if strings.HasPrefix(ref.destination, wikiEmbedPrefix) && slices.ContainsFunc(images, func(image markdownImage) bool {
				return image.start == ref.start
			}) {
				continue
			}
			var label strings.Builder
			start, end := len(raw), 0
			if parsed != nil {
				for _, token := range parsed.tokens {
					if token.uri == ref.destination && token.start < token.end && token.start >= ref.start && token.end <= ref.end {
						label.WriteString(token.text)
						start, end = min(start, token.start), max(end, token.end)
					}
				}
			}
			if start >= end && parsed != nil {
				// An HTML anchor's reference is its opening tag, and the
				// text it links follows the tag.
				for _, token := range parsed.tokens {
					linked := token.uri == ref.destination && token.start < token.end && token.start >= ref.end
					if linked && (end == 0 || token.start == end) {
						label.WriteString(token.text)
						start, end = min(start, token.start), token.end
					} else if end > 0 && token.start >= end {
						break
					}
				}
			}
			if start >= end {
				start, end = ref.start, ref.end
				label.WriteString(ref.destination)
			}
			add(ref.destination, label.String(), start, end)
		}
	}
	return choices
}

func (m *AppModel) openCommentReference(includeLinks bool) tea.Cmd {
	value := m.modalTextarea.Value()
	images := markdownImageRefs(value)
	distance := referenceDistance(value, m.modalTextarea.Line()+1, m.modalTextarea.Column())
	best, image := int(^uint(0)>>1), -1
	// Images win ties, including an image wrapped in a Markdown link.
	for i, ref := range images {
		if _, ok := m.commentImageTarget(ref.destination); ok {
			if d := distance(ref); d < best {
				best, image = d, i
			}
		}
	}
	if includeLinks {
		var link *markdownImageRef
		for _, ref := range append(markdownLinkRefs(value), images...) {
			if _, ok := m.linkArgument(ref.destination, true); !ok {
				continue
			}
			if d := distance(ref); d < best {
				best, link = d, &ref
			}
		}
		if link != nil {
			if cmd, ok := m.openLinkedImage(link.destination, true); ok {
				return cmd
			}
			return m.openLink(link.destination, true)
		}
	}
	if image < 0 {
		return nil
	}
	target, _ := m.commentImageTarget(images[image].destination)
	var siblings []imageTarget
	for _, ref := range images {
		if ref.line == images[image].line {
			if sibling, ok := m.commentImageTarget(ref.destination); ok {
				siblings = append(siblings, sibling)
			}
		}
	}
	return m.openImageWithSiblings(target, siblings)
}

// referenceDistance prepares rune distances from one cursor to reference
// spans.  Wide and combining text use rune positions, not screen columns.
func referenceDistance(value string, line, column int) func(markdownImageRef) int {
	lines := strings.Split(value, "\n")
	starts := make([]int, len(lines)+1)
	for i, text := range lines {
		starts[i+1] = starts[i] + utf8.RuneCountInString(text) + 1
	}
	cursor := starts[min(max(0, line-1), len(lines))] + column
	return func(ref markdownImageRef) int {
		if ref.line < 1 || ref.line > len(lines) {
			return int(^uint(0) >> 1)
		}
		text := lines[ref.line-1]
		start := starts[ref.line-1] + utf8.RuneCountInString(text[:min(ref.start, len(text))])
		end := starts[ref.line-1] + utf8.RuneCountInString(text[:min(ref.end, len(text))])
		return max(start-cursor, cursor-end, 0)
	}
}

func (m AppModel) linkArgument(destination string, editor bool) (string, bool) {
	if web, ok := webImageURL(destination); ok {
		return web, true
	}
	path, ok := m.localLinkPath(destination, editor)
	return path, ok && regularFile(path)
}

func (m AppModel) localLinkPath(destination string, editor bool) (string, bool) {
	u, err := url.Parse(destination)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.Path == "" {
		return "", false
	}
	path := filepath.FromSlash(u.Path)
	if !filepath.IsAbs(path) {
		base := physicalFile(m.sourcePath(m.tab().path))
		if editor {
			base = "comment.md"
			if m.session != nil {
				base = filepath.Join(m.session.Meta.WorkingDirectory(), "comment.md")
				if strings.HasPrefix(u.Path, "attachments/") {
					base = filepath.Join(m.session.Dir, "comment.md")
				}
			}
		} else if m.tab().attachment != nil {
			if source := m.tab().attachment.Source; source != "" {
				base = m.sourcePath(source)
			} else {
				return "", false
			}
		}
		path = filepath.Join(filepath.Dir(base), path)
	}
	abs, err := filepath.Abs(path)
	return abs, err == nil
}

func (m *AppModel) followLink(destination string) (tea.Cmd, bool) {
	if link, ok := wikiLinkFromURI(destination); ok {
		return m.followWikiLink(link, false), true
	}
	if line := markdownFootnoteLine(destination); line > 0 {
		return m.followMarkdownFootnote(destination, line), true
	}
	path, local := m.localLinkPath(destination, false)
	// A target in another project is offered in a viewer rooted there, which
	// leaves this project's Files and Search as they are.
	outside := local && m.outsideProject(path)
	if local {
		if info, err := os.Stat(path); outside && err == nil && info.IsDir() {
			return m.askChildViewer(destination, path, 0, false), true
		}
		if cmd, opened := m.followDirectory(destination, path); opened {
			return cmd, true
		}
	}
	if cmd, ok := m.openLinkedImage(destination, false); ok {
		return cmd, true
	}
	if outside && regularFile(path) {
		// Only text has a use for a viewer; an application opens anything
		// else, so the other project stays closed.
		if text, err := (&FileTab{path: path, syntax: m.syntax}).readableOnDisk(); err != nil {
			return m.reportLocationError("Cannot read " + destination + ": " + err.Error()), true
		} else if text {
			return m.askChildViewer(destination, path, 0, false), true
		}
		cmd := m.openLink(destination, false)
		return cmd, cmd != nil
	}
	if m.readOnly {
		return m.followViewLink(destination)
	}
	if cmd, followed := m.followReviewFragment(destination); followed {
		return cmd, true
	}
	if path, ok := m.localLinkPath(destination, false); ok {
		if m.focusSource(sourceLocation{path: path}) {
			return nil, true
		}
		if !regularFile(path) {
			return m.reportLocationError("File does not exist on disk."), true
		}
		m.locationError = ""
		return m.openUnreviewedLink(destination, path), true
	}
	cmd := m.openLink(destination, false)
	return cmd, cmd != nil
}

func (m *AppModel) followReviewFragment(destination string) (tea.Cmd, bool) {
	u, err := url.Parse(destination)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.Fragment == "" || len(m.tabs) == 0 {
		return nil, false
	}
	index := m.activeTab
	if u.Path != "" {
		path, ok := m.localLinkPath(destination, false)
		if !ok {
			return nil, false
		}
		index = slices.IndexFunc(m.tabs, func(tab FileTab) bool {
			return (!tab.outsideChanges || tab.searchFile) && m.tabMatchesSourcePath(&tab, path)
		})
		if index < 0 {
			return nil, false
		}
	}
	tab := &m.tabs[index]
	line, ok := sourceFragmentLine(tab, u.Fragment)
	if !ok {
		return m.reportLocationError("Anchor not found: " + u.Fragment), true
	}
	m.setSourceJump(tab, sourceLocation{line: line})
	m.focusSourceRef(index, lineRef{line: line}, jumpToSection)
	return nil, true
}

func (m *AppModel) openUnreviewedLink(destination, path string) tea.Cmd {
	editor := m.openSourceEditor(sourceLocation{path: path})
	external := m.openLink(destination, false)
	tab := FileTab{path: path, syntax: m.syntax}
	return func() tea.Msg {
		text, err := tab.readableOnDisk()
		if err != nil {
			return linkOpenErrorMsg("Cannot read " + destination + ": " + err.Error())
		}
		cmd := external
		if text {
			cmd = editor
		}
		if cmd == nil {
			return nil
		}
		return cmd()
	}
}

// readableOnDisk reports whether the file at the tab's path is Markdown,
// source code, or other text, judging by its name and first bytes.  Such a
// file is read in Critty or an editor; an application opens anything else.
func (t *FileTab) readableOnDisk() (bool, error) {
	data, err := readSourcePrefix(t.path)
	if err != nil {
		return false, err
	}
	lexer := t.codeLexer(string(data))
	return markdownPath(t.path) ||
		lexer != nil && lexer.Config().Name != "plaintext" ||
		strings.HasPrefix(http.DetectContentType(data), "text/"), nil
}

func readSourcePrefix(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(io.LimitReader(file, maxShebangLineBytes+1))
}

func (m AppModel) openLink(destination string, editor bool) tea.Cmd {
	if web, ok := webImageURL(destination); ok {
		return openExternalLink(web, web)
	}
	arg, ok := m.localLinkPath(destination, editor)
	if !ok || !regularFile(arg) {
		return nil
	}
	if !m.allowsCurrentDocument() || !m.allowsProjectPath(arg) {
		return func() tea.Msg { return linkOpenErrorMsg(restrictedMessage) }
	}
	return openExternalLink(arg, destination)
}

func openExternalLink(arg, label string) tea.Cmd {
	return func() tea.Msg {
		if remoteSession() {
			return linkOpenErrorMsg("Not opened: this session runs over SSH")
		}
		opener := externalOpener()
		if opener == "" {
			return linkOpenErrorMsg("Opening links is not supported on this platform.")
		}
		if err := startOpener(opener, arg); err != nil {
			return linkOpenErrorMsg("Cannot open " + label + ": " + err.Error())
		}
		return externalOpenMsg{"Opened " + label}
	}
}
