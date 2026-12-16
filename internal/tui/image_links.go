package tui

import (
	"context"
	"image"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/crittylabs/critty/v3/internal/icons"
)

// imageTarget identifies a local file or a web image.  A document reference
// includes its line and diff side so the other images on that line can be found.
type imageTarget struct {
	path    string
	before  bool
	compare bool // a file revision with a Before/After caption
	url     string
	line    int
	video   bool // a remote URL classified by the metadata probe
}

func (t imageTarget) uri() string {
	q := url.Values{}
	if t.compare {
		q.Set("compare", "1")
	}
	if t.url != "" {
		q.Set("url", t.url)
		if t.video {
			q.Set("video", "1")
		}
	} else {
		q.Set("path", t.path)
	}
	if t.before {
		q.Set("side", "old")
	}
	if t.line > 0 {
		q.Set("line", strconv.Itoa(t.line))
	}
	u := url.URL{Scheme: "critty", Host: "image", RawQuery: q.Encode()}
	return u.String()
}

func (t imageTarget) label() string {
	if t.url != "" {
		return t.url
	}
	if t.before {
		if t.compare {
			return t.path + " (Before)"
		}
		return t.path + " (before)"
	}
	if t.compare {
		return t.path + " (After)"
	}
	return t.path
}

func imageLink(uri string) (imageTarget, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "critty" || u.Host != "image" {
		return imageTarget{}, false
	}
	q := u.Query()
	line, _ := strconv.Atoi(q.Get("line"))
	t := imageTarget{path: q.Get("path"), before: q.Get("side") == "old", compare: q.Get("compare") == "1", url: q.Get("url"), line: max(0, line), video: q.Get("video") == "1"}
	return t, t.path != "" || t.url != ""
}

// webImageURL returns destination when it is an http or https URL.
func webImageURL(destination string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(destination))
	if err != nil || u.Host == "" {
		return "", false
	}
	switch u.Scheme {
	case "http", "https":
		return u.String(), true
	}
	return "", false
}

func remoteImageMark(symbols icons.Set, allowed bool, side *previewSide) string {
	switch {
	case !allowed:
		return " " + symbols.Glyph(icons.CloudOffOutline, "☁\uFE0E")
	case side != nil && side.failed:
		return " " + symbols.Glyph(icons.WeatherCloudyAlert, "⛈\uFE0E")
	case side != nil && side.image != nil:
		return " " + symbols.Glyph(icons.WeatherSunny, "☀\uFE0E")
	default:
		return " " + symbols.Glyph(icons.CloudOutline, "☁\uFE0E")
	}
}

func localImageMark(symbols icons.Set, failed bool) string {
	if failed {
		return symbols.Glyph(icons.Warning, "⚠\uFE0E")
	}
	return symbols.Glyph(icons.MarkdownImage, "!")
}

func localImageSuffix(symbols icons.Set, side *previewSide) string {
	if side != nil && side.failed {
		return " " + localImageMark(symbols, true)
	}
	return ""
}

func (m *markdownSource) updateImageMarks(mark func(uri string, local bool) string) {
	for _, index := range m.imageMarkLines {
		line := &m.lines[index]
		for i := range line.tokens {
			token := &line.tokens[i]
			if token.decoration != remoteImageDecoration && token.decoration != localImageDecoration {
				continue
			}
			if label := mark(token.uri, token.decoration == localImageDecoration); token.text != label {
				token.text = label
				line.plainRender.set = false
				line.inlineRender.set = false
			}
		}
	}
}

func linkedText(uri, text string) string {
	if uri == "" {
		return text
	}
	return ansi.SetHyperlink(uri) + text + ansi.ResetHyperlink()
}

// linkedDisplayLine renders line for display with each span wrapped in a
// hyperlink.  Spans are byte ranges of line sorted by start; display converts
// text for the screen and must not be applied across the escape sequences.
func linkedDisplayLine(line string, spans []linkSpan, display func(string) string) string {
	var b strings.Builder
	end := 0
	for _, span := range spans {
		if span.start < end || span.end > len(line) || span.start >= span.end || span.uri == "" {
			continue
		}
		b.WriteString(display(line[end:span.start]))
		b.WriteString(linkedText(span.uri, display(line[span.start:span.end])))
		end = span.end
	}
	b.WriteString(display(line[end:]))
	return b.String()
}

type linkSpan struct {
	start, end int
	uri        string
}

// imageSpans returns the hyperlink spans of the image references on a
// document line of the active tab.
func (m *AppModel) imageSpans(line int, before bool) []linkSpan {
	if m.tab().markdownSourceAt(line, before) {
		return nil
	}
	var spans []linkSpan
	for _, ref := range m.tab().markdownImages {
		if ref.line == line && ref.before == before && ref.end > ref.start {
			spans = append(spans, linkSpan{start: ref.start, end: ref.end, uri: ref.target().uri()})
		}
	}
	return spans
}

// loadedImage returns a transmitted image for target, if any view holds one.
func (m *AppModel) loadedImage(target imageTarget) *inlineImage {
	loaded := func(side *previewSide) *inlineImage {
		if side != nil && side.transmitted() {
			return side.image
		}
		return nil
	}
	if len(m.tabs) > 0 {
		t := m.tab()
		if target.url == "" && (t.path == target.path || target.before && t.oldPath == target.path) {
			if img := loaded(t.preview.side(target.before)); img != nil {
				return img
			}
		}
		// Prefer the reference on the target's own line; the same file on
		// another line shows the same image.
		for _, exact := range []bool{true, false} {
			for i := range t.markdownImages {
				ref := &t.markdownImages[i]
				if ref.renderBody != "" || ref.path != target.path || ref.url != target.url || ref.before != target.before || exact && ref.line != target.line {
					continue
				}
				if img := loaded(&ref.previewSide); img != nil {
					return img
				}
			}
		}
	}
	if target.before {
		return nil
	}
	for key, side := range m.commentImages {
		if key.target.path == target.path && key.target.url == target.url && key.renderBody == "" {
			if img := loaded(side); img != nil {
				return img
			}
		}
	}
	return nil
}

// openImage enlarges a previewable image in the lightbox or uses the system opener.
func (m *AppModel) openImage(target imageTarget) tea.Cmd {
	if target.url != "" && target.line > 0 && len(m.tabs) > 0 && m.images.enabled && m.remoteImages.Allows(target.url) {
		for _, ref := range m.tab().markdownImages {
			if ref.target() == target && !ref.remoteChecked {
				m.linkRequest++
				return m.followLinkedImage(linkedImageRequest{
					imageTarget: target, request: m.linkRequest, tab: m.activeTab, modal: m.modal,
				})
			}
		}
	}
	if len(m.tabs) > 0 && (m.tab().isBinary || m.textFilePreview()) && target.line == 0 {
		for _, candidate := range m.tab().imageTargets() {
			if candidate == target {
				return m.openImageWithSiblings(target, m.tab().imageTargets())
			}
		}
	}
	return m.openImageWithSiblings(target, m.lineImages(target))
}

func (t *FileTab) imageTarget(before bool) imageTarget {
	path := t.path
	if before && t.oldPath != "" {
		path = t.oldPath
	}
	return imageTarget{path: path, before: before, compare: t.status != ""}
}

// imageTargets follows the same Before/After order as the inline preview.
// A standalone image and an added or deleted file have only one target.
func (t *FileTab) imageTargets() []imageTarget {
	if !(imagePath(t.path) || mermaidFilePath(t.path)) || t.outsideChanges {
		return nil
	}
	var targets []imageTarget
	for _, before := range t.previewSides() {
		targets = append(targets, t.imageTarget(before))
	}
	return targets
}

func (m *AppModel) openImageWithSiblings(target imageTarget, siblings []imageTarget) tea.Cmd {
	if m.canPreviewImage(target) && m.images.enabled && !m.images.hidden {
		return m.previewInLightbox(target, siblings)
	}
	return m.openImageExternally(target)
}

func (m *AppModel) previewInLightbox(target imageTarget, siblings []imageTarget) tea.Cmd {
	if img := m.loadedImage(target); img != nil {
		return m.openLightbox(target, *img, siblings)
	}
	m.openLightbox(target, inlineImage{}, siblings)
	return m.loadLightboxImage(target)
}

func (m AppModel) canPreviewImage(target imageTarget) bool {
	return !target.isVideo() && (target.url == "" || m.remoteImages.Allows(target.url))
}

// lineImages returns the images referenced on the same document line as
// target, in order, or nil when target is not a document reference.
func (m *AppModel) lineImages(target imageTarget) []imageTarget {
	if len(m.tabs) == 0 || target.line == 0 {
		return nil
	}
	var targets []imageTarget
	for _, ref := range m.tab().markdownImages {
		if ref.renderBody == "" && ref.line == target.line && ref.before == target.before {
			if candidate := ref.target(); !candidate.isVideo() {
				targets = append(targets, candidate)
			}
		}
	}
	return targets
}

type linkedImageRequest struct {
	imageTarget
	request uint64
	tab     int
	modal   modalType
}

func (r linkedImageRequest) current(m *AppModel) bool {
	return r.request == m.linkRequest && r.tab == m.activeTab && r.modal == m.modal
}

type remoteLinkProbeMsg struct {
	linkedImageRequest
	image bool
}

func (m *AppModel) openLinkedImage(destination string, editor bool) (tea.Cmd, bool) {
	m.linkRequest++
	m.pendingImageLink = nil
	r := linkedImageRequest{request: m.linkRequest, tab: m.activeTab, modal: m.modal}
	if m.remoteImages.Allows(destination) {
		r.url = destination
	} else {
		path, ok := m.localLinkPath(destination, editor)
		if !ok || !imagePath(path) || !regularFile(path) {
			return nil, false
		}
		r.path = path
	}
	if m.images.enabled {
		return m.followLinkedImage(r), true
	}
	m.pendingImageLink = &r
	if m.images.checking {
		return nil, true
	}
	return m.images.restartProbe(), true
}

func (m *AppModel) followLinkedImage(r linkedImageRequest) tea.Cmd {
	if r.url == "" {
		if !m.images.enabled {
			return m.reportLocationError("Image previews are unavailable in this terminal.")
		}
		return m.previewInLightbox(r.imageTarget, nil)
	}
	if !m.images.enabled {
		return openExternalLink(r.url, r.url)
	}
	ctx, client := m.reload.context, m.remoteImages
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		return remoteLinkProbeMsg{r, client.IsPreviewable(ctx, r.url)}
	}
}

func (m *AppModel) openImageLink(uri string) (tea.Cmd, bool) {
	target, ok := imageLink(uri)
	if !ok {
		return nil, false
	}
	return m.openImage(target), true
}

// openImageAtCursor opens the image file of the active tab or the first image
// referenced on the cursor line.
func (m *AppModel) openImageAtCursor() tea.Cmd {
	if m.isTextModal() && m.modalFocus == 0 {
		return m.openCommentReference(false)
	}
	t := m.tab()
	if m.textFilePreview() || t.isBinary && imagePath(t.path) {
		if mermaidFilePath(t.path) && (!m.images.enabled || m.images.hidden) {
			return nil
		}
		targets := t.imageTargets()
		if len(targets) > 0 {
			return m.openImageWithSiblings(targets[0], targets)
		}
		return nil
	}
	if t.cursorOnAnnotation || t.cursorLine == 0 {
		return nil
	}
	before := t.cursorSide == "old"
	for _, ref := range t.markdownImages {
		if ref.renderBody == "" && ref.line == t.cursorLine && ref.before == before {
			return m.openImage(ref.target())
		}
	}
	return nil
}

var kittyCoordinate = func() map[rune]int {
	coords := make(map[rune]int, maxPlaceholderCells)
	for i := range maxPlaceholderCells {
		coords[kitty.Diacritic(i)] = i
	}
	return coords
}()

type imageMaskCell struct {
	at   image.Point
	cell *uv.Cell
}

type imageMask struct {
	bounds  image.Rectangle
	visible []imageMaskCell
}

// Locate the center of the visible footprint. If the overlay covers it,
// use the nearest exposed cell so the image still has a visible label.
func (mask imageMask) label(icon string, style uv.Style) {
	width := ansi.StringWidth(icon)
	center := mask.bounds.Min.Add(mask.bounds.Size().Div(2))
	center.X = mask.bounds.Min.X + (mask.bounds.Dx()-width+1)/2
	closest, best := -1, 0
	for i, candidate := range mask.visible {
		// Visible cells are in row order. A wide icon needs consecutive
		// columns of this placement, clear of the edge and the overlay.
		last := i + width - 1
		if last >= len(mask.visible) || mask.visible[last].at != candidate.at.Add(image.Pt(width-1, 0)) {
			continue
		}
		delta := candidate.at.Sub(center)
		distance := delta.X*delta.X + delta.Y*delta.Y
		if closest < 0 || distance < best {
			closest, best = i, distance
		}
	}
	if closest < 0 {
		return
	}
	*mask.visible[closest].cell = uv.Cell{Content: icon, Width: width, Style: style}
	for _, extra := range mask.visible[closest+1 : closest+width] {
		*extra.cell = uv.Cell{}
	}
}

// Replace Kitty cells, including their encoded coordinates, colors and links,
// before painting the overlay. The row and column marks identify each
// placement's origin even when its first row or column has scrolled away.
func maskBackgroundImages(content string, symbols icons.Set, covers ...image.Rectangle) string {
	if !strings.ContainsRune(content, kitty.Placeholder) {
		return content
	}
	ld := lipgloss.LightDark(terminalIsDark)
	fill := uv.Style{Bg: ld(lipgloss.Color("#C7D1DA"), lipgloss.Color("#394653"))}
	label := fill
	label.Fg = ld(lipgloss.Color("#20374E"), lipgloss.Color("#E4EFFA"))
	label.Attrs = uv.AttrBold
	lines := uv.NewStyledString(content).Lines(ansi.GraphemeWidth)
	masks := make(map[image.Point]*imageMask)
	for y, cells := range lines {
		x := 0
		for i := range cells {
			cell := &cells[i]
			at := image.Pt(x, y)
			x += cell.Width
			marks, ok := strings.CutPrefix(cell.Content, string(kitty.Placeholder))
			if !ok {
				continue
			}
			*cell = uv.Cell{Content: " ", Width: 1, Style: fill}
			if slices.ContainsFunc(covers, at.In) {
				continue
			}
			row, n := utf8.DecodeRuneInString(marks)
			col, _ := utf8.DecodeRuneInString(marks[n:])
			origin := at.Sub(image.Pt(kittyCoordinate[col], kittyCoordinate[row]))
			mask := masks[origin]
			if mask == nil {
				mask = &imageMask{}
				masks[origin] = mask
			}
			mask.visible = append(mask.visible, imageMaskCell{at, cell})
			mask.bounds = mask.bounds.Union(image.Rect(x-1, y, x, y+1))
		}
	}
	for _, mask := range masks {
		mask.label(symbols.Glyph(icons.MarkdownImage, "🖼️"), label)
	}
	var masked strings.Builder
	for i, cells := range lines {
		if i > 0 {
			masked.WriteByte('\n')
		}
		masked.WriteString(cells.Render())
	}
	if strings.HasSuffix(content, "\n") {
		masked.WriteByte('\n')
	}
	return masked.String()
}
