package tui

import (
	"fmt"
	"image"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/v2/ast"

	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/imageinfo"
	"github.com/crittylabs/critty/v4/internal/rendercache"
	"github.com/crittylabs/critty/v4/internal/review"
)

type markdownImage struct {
	line                                  int
	before                                bool
	path                                  string
	url                                   string
	destination                           string // original local Markdown destination
	project                               *projectAccess
	remoteChecked, remoteVideo            bool
	size                                  image.Point
	local                                 bool
	renderKind                            renderedKind
	renderBody                            string
	renderOffset                          int
	renderInline                          bool
	renderBelow                           bool
	latexRestricted                       bool
	renderFirst, renderColumn, renderStop int
	renderSource                          string
	svgSource                             string
	// start and end bound the reference text on its line.
	start, end        int
	columns, rows     int // retain layout while pixels are released or reloading
	placementFailures int
	previewSide
}

// Keep measured rows in place while fresh pixels are loaded.
func markdownImageLayout(images []markdownImage) []markdownImage {
	refs := slices.Clone(images)
	for i := range refs {
		refs[i].resetImage()
	}
	return refs
}

// Retain displayed pixels across a reload of the same source. Pending
// transmissions still belong to the previous document.
func reloadMarkdownImages(images []markdownImage) []markdownImage {
	refs := slices.Clone(images)
	for i := range refs {
		refs[i].previewSide.keepImage()
	}
	return refs
}

func (ref *markdownImage) resetImage() {
	if img := ref.image; img != nil && img.rows > 0 {
		ref.columns, ref.rows = img.columns, img.rows
	}
	ref.previewSide = previewSide{info: ref.info}
	ref.remoteChecked, ref.remoteVideo = false, false
	ref.placementFailures = 0
}

func (ref markdownImage) target() imageTarget {
	return imageTarget{path: ref.path, url: ref.url, before: ref.before, line: ref.line, video: ref.remoteVideo, project: ref.project}
}

func (ref markdownImage) previewInfoKey(documentPath string) previewInfoKey {
	if ref.svgSource != "" {
		return previewInfoKey{svg: rendercache.Sum([]byte(ref.svgSource))}
	}
	if ref.renderBody != "" && ref.renderFirst > 0 {
		return previewInfoKey{
			path: documentPath, before: ref.before,
			renderLine: ref.renderFirst, renderColumn: ref.renderColumn,
			renderKind: ref.renderKind, renderInline: ref.renderInline,
		}
	}
	return previewInfoKey{path: ref.path, url: ref.url, before: ref.before && ref.path != ""}
}

func (m AppModel) restoreMarkdownPreviewInfo(documentPath string, refs []markdownImage) bool {
	reserved := false
	for i := range refs {
		ref := &refs[i]
		if key := ref.previewInfoKey(documentPath); key != (previewInfoKey{}) && m.canPreviewImage(ref.target()) {
			if info := m.images.cachedPreviewInfo(key); info.Width > 0 {
				ref.info = info
			}
			reserved = reserved || ref.info.Width > 0
		}
	}
	return reserved
}

type markdownImagesMsg struct {
	access  *projectAccess
	path    string
	doc     *document.Document
	images  []markdownImage
	blocked bool
}

type markdownImageRef struct {
	line        int
	destination string
	// start and end bound the reference text within its line.
	start, end int
	wiki       bool
	size       image.Point
}

func markdownImageRefs(source string) []markdownImageRef {
	return scanMarkdownImageRefs(source, false)
}

func scanMarkdownImageRefs(source string, wiki bool) []markdownImageRef {
	if !strings.Contains(source, "![") && !containsHTMLTagPrefix(source, "img") {
		return nil
	}
	data := []byte(source)
	root := markdownReferenceParser.Parse(data)
	lines := sourceLineCursor{text: source}
	var refs []markdownImageRef
	addRef := func(offset, end int, ref markdownImageRef) {
		if offset < 0 || offset > len(source) {
			return
		}
		line, column := lines.position(offset)
		lineEnd := len(source)
		if i := strings.IndexByte(source[offset:], '\n'); i >= 0 {
			lineEnd = offset + i
		}
		end = max(offset, min(end, lineEnd))
		ref.line, ref.start, ref.end = line, column, column+end-offset
		refs = append(refs, ref)
	}
	add := func(offset, end int, destination string) {
		addRef(offset, end, markdownImageRef{destination: destination})
	}
	// Inline image syntax carries no end position; the reference closes at
	// the parenthesis after the destination on the same line.
	inlineEnd := func(offset int, destination string) int {
		rest := source[offset:]
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			rest = rest[:i]
		}
		if at := strings.Index(rest, "]("); at >= 0 {
			at += 2
			if i := strings.Index(rest[at:], destination); destination != "" && i >= 0 {
				at += i + len(destination)
			}
			if i := strings.IndexByte(rest[at:], ')'); i >= 0 {
				return offset + at + i + 1
			}
			return offset + len(rest)
		}
		// Reference-style images end at the label's closing bracket.
		at := 0
		if i := strings.Index(rest, "]["); i >= 0 {
			at = i + 2
		}
		if i := strings.IndexByte(rest[at:], ']'); i >= 0 {
			return offset + at + i + 1
		}
		return offset + len(rest)
	}
	err := ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *wikiLinkNode:
			if wiki && n.embed && imagePath(n.link.path) {
				addRef(n.span.start, n.span.end, markdownImageRef{destination: n.link.path, wiki: true, size: n.size})
			}
		case *ast.Image:
			destination := n.Destination.Str(data)
			add(n.Pos(), inlineEnd(n.Pos(), destination), destination)
		case *ast.RawHTML, *ast.HTMLBlock:
			markdownHTMLReferences(n, source, "img", "src", add)
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].line < refs[j].line })
	return refs
}

func localImagePath(documentPath, destination string) (string, bool) {
	u, err := url.Parse(destination)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.Path == "" || strings.HasPrefix(destination, "//") {
		return "", false
	}
	path := filepath.FromSlash(u.Path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(documentPath), path)
	}
	return filepath.Clean(path), imagePath(path)
}

func (m AppModel) hasMarkdownPreviews() bool {
	for _, ref := range m.tab().markdownImages {
		if m.canPreviewImage(ref.target()) {
			return true
		}
	}
	return false
}

func (t *FileTab) imageSide(before bool, markdown int) *previewSide {
	if markdown > 0 && markdown <= len(t.markdownImages) {
		return &t.markdownImages[markdown-1].previewSide
	}
	return t.preview.side(before)
}

func (m AppModel) imageSource() gitpkg.ReviewSource {
	if m.readOnly && len(m.tabs) > 0 && m.tab().viewDocument {
		return gitpkg.ReviewSource{}
	}
	if m.source != nil {
		return *m.source
	}
	s := gitpkg.ReviewSource{Base: m.baseRef}
	if m.staged {
		s.Scope = "staged"
	}
	return s
}

func (m AppModel) findMarkdownImages() tea.Cmd {
	t := *m.tab()
	source := m.imageSource()
	documentPath := m.previewDocumentPath()
	return func() tea.Msg {
		msg := markdownImagesMsg{access: m.access, path: t.path, doc: t.doc, images: []markdownImage{}}
		if t.attachment == nil && !m.access.contains(documentPath) {
			msg.images, msg.blocked = nil, true
			return msg
		}
		local := t.attachment != nil || !m.multiFile || t.viewDocument
		docPath := t.path
		var attachedImages map[string]imageAttachment
		var imageProject *projectAccess
		if t.attachment != nil {
			docPath = t.attachment.Source
			attachedImages = imageAttachments(m.attachments)
			imageProject = m.attachmentImageProject(documentPath)
		}
		appendRefs := func(content, path string, before bool) {
			wikiPaths := make(map[string]string)
			for _, ref := range scanMarkdownImageRefs(content, true) {
				if len(msg.images) >= 64 {
					break
				}
				img := markdownImage{line: ref.line, before: before, local: local, start: ref.start, end: ref.end, size: ref.size, project: imageProject}
				if u, ok := webImageURL(ref.destination); ok && !ref.wiki {
					img.url = u
					msg.images = append(msg.images, img)
					continue
				}
				if path == "" {
					continue
				}
				var imagePath string
				if ref.wiki {
					var cached bool
					imagePath, cached = wikiPaths[ref.destination]
					if !cached {
						imagePath = resolveWikiImagePath(m.sourcePath(path), ref.destination)
						wikiPaths[ref.destination] = imagePath
					}
				} else {
					imagePath, _ = localImagePath(path, ref.destination)
				}
				if imagePath == "" {
					continue
				}
				if key := imageAttachmentKey(attachedImages, imagePath); key != "" {
					imagePath = key
					img.project = nil
				}
				if !local {
					abs, err := filepath.Abs(imagePath)
					cwd, cwdErr := os.Getwd()
					if err != nil || cwdErr != nil {
						continue
					}
					imagePath, err = filepath.Rel(cwd, abs)
					if err != nil || imagePath == ".." || strings.HasPrefix(imagePath, ".."+string(filepath.Separator)) {
						continue
					}
					if !before && source.Scope != "staged" && source.Scope != "range" && !repositoryImagePath(cwd, abs) {
						continue
					}
				}
				img.path = imagePath
				if !ref.wiki {
					img.destination = ref.destination
				}
				msg.images = append(msg.images, img)
			}
			for _, ref := range markdownSVGRefs(content) {
				if len(msg.images) >= 64 {
					break
				}
				ref.before, ref.local = before, true
				ref.project = imageProject
				msg.images = append(msg.images, ref)
			}
			if m.isStoryViewer() || imageProject != nil {
				return
			}
			for _, ref := range m.renderedRefs(content, nil) {
				if len(msg.images) >= 64 {
					break
				}
				ref.before, ref.local = before, true
				if ref.renderKind == renderedMath && m.math.SkipsLaTeX(ref.renderBody) {
					ref.latexRestricted, ref.failed = true, true
				}
				msg.images = append(msg.images, ref)
			}
		}
		if t.doc != nil {
			appendRefs(t.doc.Content, docPath, false)
		}
		if !local && len(t.deletedAfter) > 0 {
			if t.oldPath != "" {
				docPath = t.oldPath
			}
			if data, err := source.PreviewContent(docPath, true, maxPreviewBytes); err == nil {
				appendRefs(string(data), docPath, true)
			}
		}
		sort.SliceStable(msg.images, func(i, j int) bool { return msg.images[i].line < msg.images[j].line })
		return msg
	}
}

type imageAttachment struct{ key, revision string }

func imageAttachments(docs map[string]review.AttachedDocument) map[string]imageAttachment {
	attachments := make(map[string]imageAttachment)
	for key, doc := range docs {
		if !doc.Removed && doc.Source != "" && (doc.Image != "" || imageinfo.SVGPath(doc.Source)) {
			attachments[doc.Source] = imageAttachment{key, doc.Revision}
		}
	}
	return attachments
}

func imageAttachmentKey(attachments map[string]imageAttachment, path string) string {
	if key := attachments[path].key; key != "" || len(attachments) == 0 {
		return key
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return attachments[real].key
	}
	// The original can be missing on resume. Resolve the directory so an
	// attachment still matches a path written through an alias such as /tmp.
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return attachments[filepath.Join(dir, filepath.Base(path))].key
	}
	return ""
}

func resolveWikiImagePath(origin, destination string) string {
	matches, err := resolveWikiPath(origin, destination)
	if err != nil || len(matches) != 1 || !imagePath(matches[0].path) {
		return ""
	}
	scope := wikiVaultRoot(filepath.Dir(origin))
	if scope == "" {
		scope = filepath.Dir(origin)
	}
	if !wikiFileInVault(matches[0].path, scope) {
		return ""
	}
	return matches[0].path
}

func repositoryImagePath(root, path string) bool {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if os.IsNotExist(err) {
		// Missing paths are handled by the bounded image reader.
		return true
	}
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, parent)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (m AppModel) loadMarkdownImage(index int) tea.Cmd {
	tab := m.tab()
	ref := tab.markdownImages[index]
	path := tab.path
	msg := imageLoadForTab(imageLoadedMsg{access: m.access, path: path, markdown: index + 1, before: ref.before, remoteURL: ref.url}, tab, &ref.previewSide)
	if ref.renderBody != "" {
		msg.rendered, msg.renderDark = true, terminalIsDark
		msg.renderKind, msg.renderInline = ref.renderKind, ref.renderInline
	}
	source := m.imageSource()
	documentPath := m.previewDocumentPath()
	view := m.imageProjectView(ref.project)
	return func() tea.Msg {
		if tab.attachment == nil && !m.access.contains(documentPath) {
			msg.err = fmt.Errorf("%s", previewBoundaryMessage)
			return msg
		}
		if ref.svgSource != "" {
			return view.encodePreview([]byte(ref.svgSource), true, msg)
		}
		if msg.rendered {
			image, err := m.renderSource(ref.renderKind, ref.renderBody, ref.renderInline, msg.renderDark, msg.refresh)
			msg.err = err
			return m.images.encodeGenerated(image, msg)
		}
		if ref.url != "" {
			if !ref.remoteChecked {
				ctx := view.previewContext()
				return markdownVideoProbeMsg{msg, view.remoteImages.IsVideo(ctx, ref.url)}
			}
			return view.loadRemotePreview(ref.url, msg)
		}
		if ref.local {
			source = gitpkg.ReviewSource{}
		}
		if !view.allowsPreviewFile(ref.path, ref.before && !ref.local) {
			msg.err = fmt.Errorf("%s", previewBoundaryMessage)
			return msg
		}
		if _, attached := m.attachments[ref.path]; attached {
			data, err := m.imageContent(ref.path, false)
			msg.err = err
			return m.encodeImage(data, ref.path, msg)
		}
		data, err := source.PreviewContent(ref.path, ref.before && !ref.local, maxPreviewBytes)
		msg.err = err
		return view.encodeImage(data, ref.path, msg)
	}
}

type markdownVideoProbeMsg struct {
	imageLoadedMsg
	video bool
}

func (m *AppModel) finishMarkdownVideoProbe(msg markdownVideoProbeMsg) tea.Cmd {
	if msg.access != m.access {
		return nil
	}
	if msg.remoteURL == "" {
		return nil
	}
	var deleted imageDeletions
	for i := range m.tabs {
		tab := &m.tabs[i]
		if !tab.matchesImageLoad(msg.imageLoadedMsg) {
			continue
		}
		ref := &tab.markdownImages[msg.markdown-1]
		if ref.remoteChecked {
			continue
		}
		changed := ref.remoteVideo != msg.video
		ref.loading, ref.remoteChecked, ref.remoteVideo = false, true, msg.video
		ref.refresh = !msg.video && (ref.refresh || msg.refresh)
		ref.attempted = !msg.video && ref.transmitted()
		if msg.video {
			deleted.drop(&ref.previewSide)
		}
		if changed && i == m.activeTab {
			m.rebuildContent()
		}
	}
	return m.images.delete(&deleted)
}

func (m AppModel) markdownImageSize(img *inlineImage) (int, int) {
	return img.size(min(44, m.wrappingViewportWidth()-m.sourceGutterWidth()), min(19, max(5, m.contentViewport.Height())), m.images.cell)
}

func (m AppModel) markdownImageVisible(ref markdownImage) bool {
	if m.tab().markdownSourceAt(ref.line, ref.before) {
		return false
	}
	ranges := m.contentLayout.lineRanges
	if ref.before {
		ranges = m.contentLayout.oldRanges
	}
	r, ok := ranges[ref.line]
	top := m.contentViewport.YOffset()
	return ok && r.start < top+m.contentViewport.Height() && r.end > top
}

const maxRetainedImageBytes = 64 << 20

func (m *AppModel) releaseRetiredMarkdownImages(tabs []FileTab) tea.Cmd {
	live := make(map[int]bool)
	for _, tab := range m.tabs {
		for _, ref := range tab.markdownImages {
			if ref.image != nil {
				live[ref.image.id] = true
			}
		}
	}
	var deleted imageDeletions
	for _, tab := range tabs {
		for _, ref := range tab.markdownImages {
			if ref.transmitted() && !live[ref.image.id] {
				deleted.add(ref.image.id)
			}
		}
	}
	return m.images.delete(&deleted)
}

// Keep recently viewed pixels within a budget.  Visible images stay pinned;
// evicted previews retain their geometry for the lifetime of the document.
func (m *AppModel) releaseHiddenMarkdownImages() tea.Cmd {
	if m.modal != noModal {
		return nil
	}
	m.images.cacheClock++
	bytes := 0
	for i := range m.tabs {
		for j := range m.tabs[i].markdownImages {
			ref := &m.tabs[i].markdownImages[j]
			img := ref.image
			if !ref.transmitted() {
				continue
			}
			bytes += img.width * img.height * 4
			if i == m.activeTab && !m.images.hidden && m.markdownImageVisible(*ref) {
				img.lastUsed = m.images.cacheClock
			}
		}
	}
	if bytes <= maxRetainedImageBytes {
		return nil
	}
	var hidden []*markdownImage
	for i := range m.tabs {
		for j := range m.tabs[i].markdownImages {
			ref := &m.tabs[i].markdownImages[j]
			if ref.transmitted() && !(i == m.activeTab && !m.images.hidden && m.markdownImageVisible(*ref)) {
				hidden = append(hidden, ref)
			}
		}
	}
	sort.SliceStable(hidden, func(i, j int) bool { return hidden[i].image.lastUsed < hidden[j].image.lastUsed })
	var deleted imageDeletions
	for _, ref := range hidden {
		if bytes <= maxRetainedImageBytes {
			break
		}
		img := ref.image
		deleted.add(img.id)
		bytes -= img.width * img.height * 4
		if img.columns > 0 && img.rows > 0 {
			ref.columns, ref.rows = img.columns, img.rows
		}
		img.id, img.ready, ref.attempted = 0, false, false
		ref.placementFailures = 0
	}
	return m.images.delete(&deleted)
}

func (m *AppModel) prepareMarkdownImages() tea.Cmd {
	t := m.tab()
	if t.previewBlocked {
		return nil
	}
	if !t.markdownImagesPending {
		t.markdownImagesPending = true
		return m.findMarkdownImages()
	}
	var cmds []tea.Cmd
	layoutChanged := false
	loading := 0
	for i := range t.markdownImages {
		ref := &t.markdownImages[i]
		if ref.loading || !ref.transmitted() && ref.attempted && !ref.failed {
			loading++
		}
	}
	for i := range t.markdownImages {
		ref := &t.markdownImages[i]
		if ref.latexRestricted && !ref.attempted {
			continue
		}
		if !m.markdownImageVisible(*ref) {
			ref.resetPlacementFailure()
			continue
		}
		if !m.images.enabled && (ref.url == "" || ref.remoteChecked) {
			continue
		}
		if ref.refresh && !ref.loading && loading < 2 && !m.reload.busy {
			cmds = append(cmds, m.loadMarkdownImage(i))
			ref.beginLoad()
			loading++
			continue
		}
		if img := ref.image; ref.transmitted() {
			cols, rows := m.markdownPreviewSize(*ref, img)
			placement := *img
			if img.awaitingPlacement() || !placement.resize(cols, rows) {
				continue
			}
			ref.columns, ref.rows = cols, rows
			ref.image = &placement
			cmds = append(cmds, m.images.placeMarkdownImage(&placement))
			layoutChanged = true
		} else {
			if ref.image != nil {
				ref.columns, ref.rows = m.markdownPreviewSize(*ref, ref.image)
			}
			if !ref.attempted && !ref.refresh && loading < 2 && m.canPreviewImage(ref.target()) {
				ref.beginLoad()
				loading++
				cmds = append(cmds, m.loadMarkdownImage(i))
				layoutChanged = true
			}
		}
	}
	if layoutChanged {
		m.rebuildContent()
	}
	return tea.Batch(cmds...)
}

const maxMarkdownPlacementFailures = 3

// A timeout identifies its exact placement so it cannot expire a later resize.
type markdownPlacementMsg struct {
	id      int
	expired *inlineImage
}

func (d imageDisplay) placeMarkdownImage(img *inlineImage) tea.Cmd {
	ready := markdownPlacementMsg{id: img.id}
	quiet := d.place(*img, ready)
	if !d.tmux {
		return quiet
	}
	sequence := d.wrap(img.placement(0))
	return func() tea.Msg {
		// tmux can lose passthrough data on redraw.  Ask for a reply only
		// when tmux routes terminal input back to this pane.
		if imageProbeStatus() != imageProbeReady {
			return quiet()
		}
		return tea.Sequence(tea.Raw(sequence), tea.Tick(time.Second, func(time.Time) tea.Msg {
			return markdownPlacementMsg{id: ready.id, expired: img}
		}))()
	}
}

func (img *inlineImage) awaitingPlacement() bool {
	return img != nil && img.id != 0 && img.columns > 0 && !img.ready
}

func (ref *markdownImage) resetPlacementFailure() {
	if ref.placementFailures >= maxMarkdownPlacementFailures {
		ref.placementFailures, ref.failed, ref.attempted = 0, false, false
	}
}

func (m *AppModel) finishMarkdownPlacement(msg markdownPlacementMsg) tea.Cmd {
	if handled, cmd := m.finishStoryImagePlacement(msg); handled {
		return cmd
	}
	if p := m.folder.pane; p != nil {
		if cmd := p.finishMarkdownPlacement(msg); cmd != nil {
			return cmd
		}
	}
	for i := range m.tabs {
		for j := range m.tabs[i].markdownImages {
			ref := &m.tabs[i].markdownImages[j]
			if !ref.image.awaitingPlacement() || ref.image.id != msg.id {
				continue
			}
			var cmd tea.Cmd
			if msg.expired == nil {
				ref.image.ready = true
				ref.placementFailures = 0
			} else {
				if msg.expired != ref.image {
					continue
				}
				ref.image = nil
				ref.placementFailures++
				ref.failed = ref.placementFailures >= maxMarkdownPlacementFailures
				ref.attempted = ref.failed
				cmd = tea.Raw(m.images.wrap(deleteImage(msg.id)))
			}
			if i == m.activeTab {
				m.rebuildContent()
			}
			return cmd
		}
	}
	return nil
}

func (m *AppModel) renderMarkdownImages(line int, before bool) string {
	if m.images.hidden || m.tab().markdownSourceAt(line, before) {
		return ""
	}
	// Most lines have no image, so skip their layout arithmetic.
	shown := func(ref markdownImage) bool {
		return ref.line == line && ref.before == before && ref.renderBody == ""
	}
	if !slices.ContainsFunc(m.tab().markdownImages, shown) {
		return ""
	}
	inset := m.tab().panelInset(line, before)
	width := max(1, m.wrappingViewportWidth()-m.sourceGutterWidth()-2*inset)
	var blocks []imagePreviewBlock
	for _, ref := range m.tab().markdownImages {
		if !shown(ref) {
			continue
		}
		target := ref.target()
		if target.isVideo() {
			label := m.icons.Join(m.icons.Glyph(icons.PlayCircle, "▶️"), "Play video")
			fill := lipgloss.NewStyle().Foreground(yamlMentionStyle().GetBackground())
			ink := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#86CCFF"), lipgloss.Color("#184D83"))
			button := m.renderTag(label, fill, ink)
			indent := min(2, max(0, width-lipgloss.Width(button)))
			content := strings.Repeat(" ", indent) + linkedText(target.uri(), ansi.Truncate(button, width-indent, "…"))
			blocks = append(blocks, imagePreviewBlock{content: content})
			continue
		}
		if !m.images.enabled {
			continue
		}
		block := imagePreviewBlock{remote: ref.url != "", allowed: m.canPreviewImage(target), failed: ref.failed}
		switch {
		case ref.failed:
		case ref.image != nil && ref.image.ready:
			if ref.svgSource != "" {
				block.content = ref.image.placeholder()
			} else {
				block.content = ref.image.linkedPlaceholder(target.uri())
			}
		case block.allowed:
			cols, rows := m.pendingMarkdownPreviewSize(ref)
			if cols > 0 && rows > 0 {
				row := strings.Repeat(" ", min(width, cols+2))
				block.content = strings.TrimSuffix(strings.Repeat(row+"\n", rows), "\n")
			}
		}
		blocks = append(blocks, block)
	}
	rows := m.packImagePreviewBlocks(blocks, width)
	if len(rows) == 0 {
		return ""
	}
	return lipgloss.NewStyle().PaddingLeft(m.sourceGutterWidth() + inset).Render(strings.Join(rows, "\n"))
}

func (m *AppModel) markdownFencePreviewRows(ref lineRef, width int) []string {
	tab := m.tab()
	if !m.images.enabled || m.images.hidden || tab.markdownSourceAt(ref.line, ref.side == "old") || len(tab.markdownImages) == 0 {
		return nil
	}
	line, left := m.markdownFencePreviewEdge(ref)
	if line == nil || width-left < 5 {
		return nil
	}
	available := width - left - 2
	var blocks []string
	for _, image := range tab.markdownImages {
		if !image.renderBelow || image.failed || image.line != ref.line || image.before != (ref.side == "old") {
			continue
		}
		if img := image.image; img != nil && img.ready && img.columns+2 <= available {
			blocks = append(blocks, img.placeholder())
		} else if cols, rows := m.pendingMarkdownPreviewSize(image); rows > 0 && cols+2 <= available {
			row := strings.Repeat(" ", cols+2)
			blocks = append(blocks, strings.TrimSuffix(strings.Repeat(row+"\n", rows), "\n"))
		}
	}
	var rows []string
	for _, block := range packImageBlocks(blocks, available) {
		for _, row := range strings.Split(block, "\n") {
			rows = append(rows, m.frameMarkdownPreviewRow(ref, row, width))
		}
	}
	return rows
}

func (m *AppModel) toggleImages() tea.Cmd {
	if !m.images.enabled {
		m.images.hidden = false
		return m.images.restartProbe()
	}
	m.images.hidden = !m.images.hidden
	if !m.images.hidden {
		for i := range m.story.tab.markdownImages {
			m.story.tab.markdownImages[i].resetPlacementFailure()
		}
		view := m
		if m.folder.pane != nil {
			view = m.folder.pane
		}
		if len(view.tabs) > 0 {
			for i := range view.tab().markdownImages {
				view.tab().markdownImages[i].resetPlacementFailure()
			}
		}
	}
	m.recalculateLayout()
	m.rebuildContent()
	m.updateCommentSidebar()
	if p := m.folder.pane; p != nil {
		p.scrollToCursor()
	} else if len(m.tabs) > 0 {
		m.scrollToCursor()
	}
	return nil
}

func (m AppModel) imagesButton() string {
	style := footerActionStyle.Padding(0).Width(2)
	var mark string
	switch {
	case m.images.hidden || m.images.enabled:
		mark = m.footerToggle(!m.images.hidden)
	case m.images.checking:
		mark = style.Render(string(imageProbeFrames[m.images.probeFrame]))
	default:
		mark = style.Render(m.icons.Glyph(icons.Unavailable, "⚠︎"))
	}
	return m.renderFooterStatus(mark, "Images")
}

func (m AppModel) finishMarkdownImages(msg markdownImagesMsg) (tea.Model, tea.Cmd) {
	if msg.access != m.access {
		return m, nil
	}
	var retired []FileTab
	for i := range m.tabs {
		if m.tabs[i].path == msg.path && m.tabs[i].doc == msg.doc {
			retired = append(retired, m.tabs[i])
			refs := slices.Clone(msg.images)
			if m.tabs[i].refreshImages {
				for j := range refs {
					refs[j].refresh = refs[j].renderBody != ""
				}
				m.tabs[i].refreshImages = false
			}
			reserved := m.restoreMarkdownPreviewInfo(msg.path, refs)
			m.tabs[i].markdownImages = refs
			m.tabs[i].previewBlocked = msg.blocked
			if i == m.activeTab && (reserved || slices.ContainsFunc(msg.images, func(ref markdownImage) bool {
				return ref.target().isVideo()
			})) {
				m.rebuildContent()
			}
		}
	}
	return m, m.releaseRetiredMarkdownImages(retired)
}
