package tui

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
)

type commentImageKey struct {
	target               imageTarget
	width                int
	renderKind           renderedKind
	renderBody           string
	inline, dark, editor bool
}

// pixels identifies the image data a key displays.  It does not depend on
// the display width, so every width shares one copy in the terminal.
func (key commentImageKey) pixels() commentImageKey {
	key.width = 0
	return key
}

// sharedCommentImage finds the image another width already sent for key.
// loading reports that one is on its way.
func (m *AppModel) sharedCommentImage(key commentImageKey) (shared *inlineImage, loading bool) {
	pixels := key.pixels()
	for other, side := range m.commentImages {
		if other == key || other.pixels() != pixels {
			continue
		}
		if side.transmitted() {
			return side.image, false
		}
		loading = loading || side.image == nil && side.attempted && !side.failed
	}
	return nil, loading
}

// releaseCommentImages deletes the comment images from the terminal and
// forgets them.
func (m *AppModel) releaseCommentImages() tea.Cmd {
	var deleted imageDeletions
	for _, side := range m.commentImages {
		deleted.drop(side)
	}
	m.commentImages, m.imageBodies = nil, nil
	return m.images.delete(&deleted)
}

func (m AppModel) commentImagePath(destination string) (string, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	if m.session != nil {
		if m.session.Meta.WorkingDirectory() != "" {
			cwd = m.session.Meta.WorkingDirectory()
		}
		u, err := url.Parse(destination)
		if err == nil && strings.HasPrefix(u.Path, "attachments/") {
			cwd = m.session.Dir
		}
	}
	return localImagePath(filepath.Join(cwd, "comment.md"), destination)
}

// commentImageTarget resolves an image destination in a comment body to a
// local image file or a web URL.
func (m AppModel) commentImageTarget(destination string) (imageTarget, bool) {
	if u, ok := webImageURL(destination); ok {
		return imageTarget{url: u}, true
	}
	path, ok := m.commentImagePath(destination)
	return imageTarget{path: path}, ok
}

// commentImageSide returns the preview state for a comment image at
// a width, registering it for loading when first seen.
func (m *AppModel) commentImageSide(key commentImageKey) *previewSide {
	if m.commentImages == nil {
		m.commentImages = make(map[commentImageKey]*previewSide)
	}
	side := m.commentImages[key]
	if side == nil && len(m.commentImages) < 128 {
		side = &previewSide{}
		m.commentImages[key] = side
	}
	if side != nil {
		side.used = m.images.commentEpoch
	}
	return side
}

// Comment images stay in the terminal so that threads redraw at once, up to
// this many bytes of pixels.  Images in view are kept even beyond it.
const maxCommentImageBytes = 128 << 20

const commentImageBudgetDelay = 250 * time.Millisecond

type commentImageBudgetMsg struct{ epoch uint64 }

func (m *AppModel) commentImageBytes() int {
	seen := make(map[int]bool)
	total := 0
	for _, side := range m.commentImages {
		if img := side.image; side.transmitted() && !seen[img.id] {
			seen[img.id] = true
			total += img.width * img.height * 4
		}
	}
	return total
}

// checkCommentImageBudget starts a new epoch when the images outgrow the
// budget.  Rendering again marks the ones in view; the rest are released
// once dialogs have drawn a frame too.
func (m *AppModel) checkCommentImageBudget() tea.Cmd {
	total := m.commentImageBytes()
	if total <= maxCommentImageBytes {
		m.images.commentBytes = 0
		return nil
	}
	if total == m.images.commentBytes {
		return nil
	}
	m.images.commentBytes = total
	m.images.commentEpoch++
	epoch := m.images.commentEpoch
	if len(m.tabs) > 0 && m.tab().state != nil {
		m.rebuildContent()
		m.updateCommentSidebar()
	}
	return tea.Tick(commentImageBudgetDelay, func(time.Time) tea.Msg { return commentImageBudgetMsg{epoch} })
}

// releaseUnusedCommentImages deletes images no view has asked for in this
// epoch, least recently used first, until the rest fit the budget.
func (m *AppModel) releaseUnusedCommentImages(msg commentImageBudgetMsg) tea.Cmd {
	if msg.epoch != m.images.commentEpoch {
		return nil
	}
	used := make(map[int]uint64)
	bytes := make(map[int]int)
	total := 0
	for _, side := range m.commentImages {
		if !side.transmitted() {
			continue
		}
		img := side.image
		if _, seen := bytes[img.id]; !seen {
			bytes[img.id] = img.width * img.height * 4
			total += bytes[img.id]
		}
		used[img.id] = max(used[img.id], side.used)
	}
	ids := slices.Collect(maps.Keys(used))
	slices.SortFunc(ids, func(a, b int) int { return cmp.Or(cmp.Compare(used[a], used[b]), cmp.Compare(a, b)) })
	var deleted imageDeletions
	for _, id := range ids {
		if total <= maxCommentImageBytes || used[id] >= msg.epoch {
			break
		}
		deleted.add(id)
		total -= bytes[id]
	}
	// Forget the released sides; a view that shows one again registers it anew.
	maps.DeleteFunc(m.commentImages, func(_ commentImageKey, side *previewSide) bool {
		return side.transmitted() && slices.Contains(deleted.ids, side.image.id)
	})
	return m.images.delete(&deleted)
}

func (m *AppModel) commentImageRefs(body string) []markdownImageRef {
	if m.imageBodies == nil {
		m.imageBodies = make(map[string][]markdownImageRef)
	}
	refs, ok := m.imageBodies[body]
	if !ok {
		refs = markdownImageRefs(body)
		if len(m.imageBodies) < 128 {
			m.imageBodies[body] = refs
		}
	}
	return refs
}

func (m *AppModel) renderCommentContent(author, body, prefix string, width int, suggestion ...chroma.Lexer) string {
	return m.renderMarkdownWithReferences(author, body, prefix, width, !m.images.hidden && m.modal == noModal, suggestion...)
}

func (m *AppModel) renderMarkdownWithReferences(author, body, prefix string, width int, showImages bool, suggestion ...chroma.Lexer) string {
	style := m.commentAuthorStyle(author)
	width = max(1, width)
	refs := m.commentImageRefs(body)
	renderSource := m.commentRenderedDisplay(body, width, showImages, suggestion...)
	tables := wrappedMarkdownTables(renderSource, width, nil)
	var lines []string
	prefixed := false
	for i := range renderSource.lines {
		parsed := &renderSource.lines[i]
		if parsed.previewHidden {
			continue
		}
		links := m.markdownReferenceSpans(parsed)
		var blocks []imagePreviewBlock
		// Image references are sorted by source line. Skip any hidden rows.
		for len(refs) > 0 && refs[0].line <= i+1 {
			ref := refs[0]
			refs = refs[1:]
			if ref.line != i+1 {
				continue
			}
			target, ok := m.commentImageTarget(ref.destination)
			if !ok {
				continue
			}
			uri := target.uri()
			links = append(links, linkSpan{start: ref.start, end: ref.end, uri: uri})
			if showImages {
				blocks = append(blocks, m.commentImageBlock(target, uri, width))
			}
		}
		var rows []string
		table, inTable := tables[i+1]
		heading := parsed.headingLevel > 0 || parsed.headingEdge != nil
		if !prefixed && prefix != "" && (inTable || heading) {
			header := style.Bold(true).Render(strings.TrimRight(prefix, " "))
			lines = append(lines, strings.Split(lipgloss.Wrap(header, width, ""), "\n")...)
			prefixed = true
		}
		if inTable {
			rows = commentTableRows(parsed, table.colWidths, i+1 == table.startLine, style, links)
		} else {
			prefixWidth := 0
			if !prefixed && prefix != "" {
				prefixWidth = ansi.StringWidth(prefix)
				if parsed.thematicBreak {
					parsed.previewWidth = max(1, width-prefixWidth)
				}
			}
			base := style
			if parsed.listItem != nil {
				// The document renderer recognizes the unstyled list marker
				// before the author color is added to the remaining text.
				base = lipgloss.NewStyle()
			}
			content := parsed.render(nil, base, base, links)
			if parsed.listItem != nil {
				content = inlineColors(style, content, true)
			} else {
				content = style.Render(content)
			}
			if prefixWidth > 0 {
				content = style.Bold(true).Render(prefix) + content
			}
			rows = parsed.wrapRows(expandDisplayTabs(content), width, prefixWidth)
			if parsed.codeBlock && parsed.previewTokens == nil {
				rows[0] = shadeCodeRow(rows[0], prefixWidth, width)
				for row := 1; row < len(rows); row++ {
					rows[row] = shadeCodeRow(rows[row], 0, width)
				}
			}
			if heading {
				for row := range rows {
					rows[row] = parsed.headingRow(rows[row], width, 0, headingCursorNone)
				}
			}
			if tail := parsed.headingTailRow(width, false); tail != "" {
				rows = append(rows, tail)
			}
		}
		prefixed = true
		lines = append(lines, rows...)
		for _, block := range packImageBlocks(renderSource.previewBlocks[i+1], width) {
			for _, row := range strings.Split(block, "\n") {
				lines = append(lines, shadeCodeRow(row, 0, width))
			}
		}
		for _, row := range m.packImagePreviewBlocks(blocks, width) {
			lines = append(lines, strings.Split(row, "\n")...)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *AppModel) commentImageBlock(target imageTarget, uri string, width int) imagePreviewBlock {
	block := imagePreviewBlock{remote: target.url != "", allowed: m.canPreviewImage(target)}
	if !block.allowed {
		return block
	}
	if side := m.commentImageSide(commentImageKey{target: target, width: width}); side != nil {
		block.failed = side.failed
		if !side.failed && side.image != nil && side.image.ready {
			block.content = side.image.linkedPlaceholder(uri)
		}
	}
	return block
}

type commentImageBoundaryMsg struct {
	access *projectAccess
	key    commentImageKey
	path   string
	doc    *document.Document
}

func (m AppModel) loadCommentImage(key commentImageKey) tea.Cmd {
	documentPath := m.previewDocumentPath()
	blocked := commentImageBoundaryMsg{access: m.access, key: key}
	if len(m.tabs) > 0 {
		blocked.path, blocked.doc = m.tab().path, m.tab().doc
	}
	return func() tea.Msg {
		if !m.isSessionAttachment(key.target.path) && !m.access.contains(documentPath) {
			return blocked
		}
		if key.renderBody != "" {
			image, err := m.renderSource(key.renderKind, key.renderBody, key.inline, key.dark, false)
			return m.images.encodeGenerated(image, imageLoadedMsg{access: m.access, comment: &key, rendered: true, renderDark: key.dark, renderKind: key.renderKind, renderInline: key.inline && !key.editor, err: err})
		}
		msg := imageLoadedMsg{access: m.access, comment: &key}
		if key.target.url != "" {
			return m.loadRemotePreview(key.target.url, msg)
		}
		if !m.allowsLocalImage(key.target.path) {
			msg.err = fmt.Errorf("%s", previewBoundaryMessage)
			return msg
		}
		data, err := (gitpkg.ReviewSource{}).PreviewContent(key.target.path, false, maxPreviewBytes)
		msg.err = err
		return m.encodeImage(data, key.target.path, msg)
	}
}

func (m *AppModel) finishCommentImageBoundary(msg commentImageBoundaryMsg) {
	if msg.access != m.access {
		return
	}
	if side := m.commentImages[msg.key]; side != nil {
		side.attempted = false
	}
	for i := range m.tabs {
		if m.tabs[i].path == msg.path && m.tabs[i].doc == msg.doc {
			m.tabs[i].previewBlocked = true
		}
	}
}

func (m *AppModel) prepareCommentImages() tea.Cmd {
	if m.session != nil && m.session.CJ.RoundState.Finished {
		return nil
	}
	threadInDialog := m.hasModalResolution()
	if m.images.hidden || m.modal != noModal && !m.editorImagesActive() && !threadInDialog {
		return nil
	}
	if threadInDialog && len(m.tabs) > 0 && m.tab().state != nil {
		m.registerDialogThreadImages()
	}
	if !m.images.enabled {
		if len(m.commentImages) > 0 {
			return m.requestImageProbe()
		}
		return nil
	}
	blocked := len(m.tabs) > 0 && m.tab().previewBlocked
	loading := 0
	for key, side := range m.commentImages {
		if key.renderBody != "" && key.dark != terminalIsDark {
			continue
		}
		if side.image == nil && side.attempted && !side.failed {
			loading++
		}
	}
	var cmds []tea.Cmd
	for key, side := range m.commentImages {
		if key.renderBody != "" && key.dark != terminalIsDark {
			continue
		}
		if side.image == nil && !side.failed {
			shared, waiting := m.sharedCommentImage(key)
			if shared != nil {
				// Another width holds the pixels; add a placement of its own.
				alias := newImageID()
				for alias == shared.id {
					alias = newImageID()
				}
				side.image = &inlineImage{id: shared.id, width: shared.width, height: shared.height, placementAlias: alias}
				side.attempted = true
			} else if waiting {
				continue
			}
		}
		if img := side.image; img != nil {
			var cols, rows int
			switch {
			case key.renderBody == "":
				// Image placeholders include a two-column indent.
				cols, rows = img.size(max(1, min(44, key.width-2)), 11, m.images.cell)
			case key.renderKind == renderedMermaid:
				maxRows := 19
				if key.editor {
					maxRows = min(11, max(1, m.height-20))
				}
				cols, rows = img.fit(key.width, maxRows, m.images.cell)
			default:
				maxRows := 8
				if key.inline && !key.editor {
					maxRows = 5
				}
				cols, rows = img.mathFit(min(44, key.width), maxRows, m.images.cell)
			}
			if !img.resize(cols, rows) {
				continue
			}
			msg := imageReadyMsg{comment: &key, columns: cols, rows: rows}
			cmds = append(cmds, m.images.place(*img, msg))
		} else if !side.attempted && loading < 2 && (!blocked || m.isSessionAttachment(key.target.path)) {
			side.attempted = true
			loading++
			cmds = append(cmds, m.loadCommentImage(key))
		}
	}
	return tea.Batch(cmds...)
}

func (m *AppModel) registerDialogThreadImages() {
	width := threadBodyWidth(m.modalInnerWidth() - 4)
	register := func(body string) {
		for _, ref := range m.commentImageRefs(body) {
			if target, ok := m.commentImageTarget(ref.destination); ok && m.canPreviewImage(target) {
				m.commentImageSide(commentImageKey{target: target, width: width})
			}
		}
	}
	for _, comment := range m.tab().state.Comments {
		if comment.ID != m.editingID {
			continue
		}
		register(comment.Body)
		for _, reply := range comment.Replies {
			if reply.ID != m.editingReplyID || m.editingReplyID == "" {
				register(reply.Body)
			}
		}
		break
	}
}
