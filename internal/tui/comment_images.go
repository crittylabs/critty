package tui

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
)

type commentImageKey struct {
	target               imageTarget
	width                int
	renderKind           renderedKind
	renderBody           string
	inline, dark, editor bool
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
	return side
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

func (m AppModel) loadCommentImage(key commentImageKey) tea.Cmd {
	return func() tea.Msg {
		if key.renderBody != "" {
			ctx := m.reload.context
			if ctx == nil {
				ctx = context.Background()
			}
			image, err := m.renderSource(ctx, key.renderKind, key.renderBody, key.inline, key.dark, false)
			return m.images.encodeGenerated(image, imageLoadedMsg{comment: &key, rendered: true, renderDark: key.dark, renderKind: key.renderKind, renderInline: key.inline && !key.editor, err: err})
		}
		msg := imageLoadedMsg{comment: &key}
		if key.target.url != "" {
			return m.loadRemotePreview(key.target.url, msg)
		}
		data, err := (gitpkg.ReviewSource{}).PreviewContent(key.target.path, false, maxPreviewBytes)
		msg.err = err
		return m.encodeImage(data, key.target.path, msg)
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
		} else if !side.attempted && loading < 2 {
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
