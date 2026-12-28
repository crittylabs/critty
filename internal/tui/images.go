package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/document"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/imageinfo"
	"github.com/crittylabs/critty/v4/internal/mathrender"
	"github.com/crittylabs/critty/v4/internal/rendercache"
	"github.com/crittylabs/critty/v4/internal/svgrender"
	_ "golang.org/x/image/webp"
)

const maxPreviewBytes = 5 << 20
const maxPreviewPixels = 16 << 20

const imageProbeDelay = 150 * time.Millisecond
const imageProbeTimeout = 500 * time.Millisecond
const maxImageProbeAttempts = 3
const imageProbeRow = 2

type imageProbeMsg struct{ id int }
type imageProbeTimeoutMsg struct{ id int }
type imageProbeFrameMsg struct{ id int }

var imageProbeFrames = [...]rune{'⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'}

// imageProbeSkippedMsg reports a query that could not safely be sent.
type imageProbeSkippedMsg struct {
	id           int
	retryOnFocus bool
}

// sentImages records the images this process has sent, so that they can be
// deleted from the terminal on exit.
type sentImages struct{ ids map[int]struct{} }

func (s *sentImages) add(id int) {
	if s != nil && id != 0 {
		s.ids[id] = struct{}{}
	}
}

func (s *sentImages) remove(ids []int) {
	if s != nil {
		for _, id := range ids {
			delete(s.ids, id)
		}
	}
}

type imageDisplay struct {
	sent *sentImages
	// Preview metadata survives replacing a browser tab or evicting pixels.
	previewInfo *rendercache.Cache[previewInfoKey, imageinfo.Info]
	// commentEpoch advances when comment images exceed their budget, to
	// tell the ones still shown from the rest.  commentBytes is the total
	// at the last advance, so one overflow is examined once.
	commentEpoch uint64
	commentBytes int
	cacheClock   uint64
	cell         cellSize
	probeID      int
	probeReply   string
	probeCursor  *tea.CursorPositionMsg
	// earlyCursor arrived before the placement reply.  The Herdr desktop app
	// answers in that order, but such a report may also be stale, so it
	// counts only when no report follows the reply before the timeout.
	earlyCursor  *tea.CursorPositionMsg
	checking     bool
	probeFrame   int
	attempts     int
	retryOnFocus bool
	input        imageResponseInput
	enabled      bool
	hidden       bool
	tmux         bool
}

type inlineImage struct {
	digest            rendercache.Digest
	lastUsed          uint64
	id, width, height int
	columns, rows     int
	ready             bool
	// placementAlias names a further virtual placement of an image shown at
	// several sizes; zero selects the placement that shares the image ID.
	placementAlias int
}

func (img inlineImage) placementID() int {
	if img.placementAlias != 0 {
		return img.placementAlias
	}
	return img.id
}

type previewSide struct {
	refresh   bool
	loading   bool
	image     *inlineImage
	attempted bool
	failed    bool
	problem   string
	info      imageinfo.Info
	infoRead  bool
	// lost counts the times the terminal reported this side's image missing.
	lost int
	// used is the comment image epoch in which a view last asked for the side.
	used uint64
}

// transmitted reports whether the terminal holds this side's pixels.  An
// evicted image keeps its geometry with a zero ID.
func (p *previewSide) transmitted() bool {
	return p.image != nil && p.image.id != 0
}

func (p *previewSide) keepImage() {
	p.loading = false
	p.attempted = p.transmitted() || p.failed
}

// beginLoad records that a first load or a requested refresh is in flight.
func (p *previewSide) beginLoad() {
	p.refresh, p.loading, p.attempted = false, true, true
}

// imageDeletions collects the terminal images that state changes released.
type imageDeletions struct {
	sequence strings.Builder
	ids      []int
}

func (d *imageDeletions) add(id int) {
	if id != 0 && !slices.Contains(d.ids, id) {
		d.sequence.WriteString(deleteImage(id))
		d.ids = append(d.ids, id)
	}
}

// drop releases the side's pixels and forgets its image.
func (d *imageDeletions) drop(side *previewSide) {
	if side.image != nil {
		d.add(side.image.id)
		side.image = nil
	}
}

func (d imageDisplay) delete(deleted *imageDeletions) tea.Cmd {
	if deleted.sequence.Len() == 0 {
		return nil
	}
	d.sent.remove(deleted.ids)
	return tea.Raw(d.wrap(deleted.sequence.String()))
}

// ReleaseImages returns the sequence that deletes every image the program
// still holds in the terminal, to write after the program ends.  Terminals
// keep images across programs and count them against one storage limit.
func ReleaseImages(model tea.Model) string {
	var d imageDisplay
	switch app := model.(type) {
	case AppModel:
		d = app.images
	case *AppModel:
		d = app.images
	}
	if d.sent == nil || len(d.sent.ids) == 0 {
		return ""
	}
	var deleted imageDeletions
	for _, id := range slices.Sorted(maps.Keys(d.sent.ids)) {
		deleted.add(id)
	}
	return d.wrap(deleted.sequence.String())
}

type imagePreview struct {
	before, after previewSide
}

func (p *imagePreview) side(before bool) *previewSide {
	if before {
		return &p.before
	}
	return &p.after
}

func (t *FileTab) compareImages() bool {
	return t.status == "modified" || t.status == "renamed"
}

func (t *FileTab) previewSides() []bool {
	if t.compareImages() {
		return []bool{true, false}
	}
	return []bool{t.isDeleted}
}

type imageLoadedMsg struct {
	access                             *projectAccess
	previewDoc                         *document.Document
	digest, previousDigest             rendercache.Digest
	refresh, unchanged                 bool
	rendered, renderDark, renderInline bool
	renderKind                         renderedKind
	path                               string
	remoteURL                          string
	comment                            *commentImageKey
	markdown                           int
	before                             bool
	sequence                           string
	id                                 int
	width, height                      int
	info                               imageinfo.Info
	err                                error
}

type imageTransmittedMsg struct{ imageLoadedMsg }

type imageInfoMsg struct {
	path   string
	before bool
	info   imageinfo.Info
}

type imageReadyMsg struct {
	path          string
	comment       *commentImageKey
	before        bool
	id            int
	columns, rows int
}

func newImageDisplay() imageDisplay {
	return imageDisplay{
		probeID: newImageID(), tmux: os.Getenv("TMUX") != "", cell: cellPixelSize(),
		sent:        &sentImages{ids: make(map[int]struct{})},
		previewInfo: &rendercache.Cache[previewInfoKey, imageinfo.Info]{},
	}
}

// cellSize is the terminal's cell size in pixels; zero means unknown.
type cellSize struct{ width, height int }

func (c cellSize) known() bool {
	return c.width > 0 && c.height > 0
}

func (d imageDisplay) scheduleProbe() tea.Cmd {
	return tea.Batch(
		tea.Tick(imageProbeDelay, func(time.Time) tea.Msg { return imageProbeMsg{d.probeID} }),
		d.scheduleProbeFrame(),
	)
}

func (d imageDisplay) scheduleProbeFrame() tea.Cmd {
	return tea.Tick(85*time.Millisecond, func(time.Time) tea.Msg {
		return imageProbeFrameMsg{d.probeID}
	})
}

func (d *imageDisplay) restartProbe() tea.Cmd {
	d.attempts = 0
	return d.nextProbe()
}

func (d *imageDisplay) nextProbe() tea.Cmd {
	previous := d.probeID
	for d.probeID == previous {
		d.probeID = newImageID()
	}
	d.probeReply = ""
	d.probeCursor = nil
	d.earlyCursor = nil
	d.retryOnFocus = false
	d.checking = true
	return d.scheduleProbe()
}

func newImageID() int {
	return rand.IntN(0xffffff) + 1
}

func (d imageDisplay) wrap(sequence string) string {
	if d.tmux {
		return ansi.TmuxPassthrough(sequence)
	}
	return sequence
}

func (d imageDisplay) probe() tea.Cmd {
	sequence := d.probeSequence()
	return func() tea.Msg {
		if sequence == "" {
			return imageProbeSkippedMsg{id: d.probeID}
		}
		status := imageProbeStatus()
		if status != imageProbeReady {
			return imageProbeSkippedMsg{id: d.probeID, retryOnFocus: status == imageProbeDeferred}
		}
		return tea.RawMsg{Msg: sequence}
	}
}

func (d imageDisplay) probeSequence() string {
	// A virtual placement leaves the cursor unchanged.  Terminals that ignore
	// U=1 instead display the image and advance the cursor, even when replying OK.
	// Row two avoids the ambiguous F3 input event produced by row-one reports.
	if d.probeID == 0 || strings.HasPrefix(os.Getenv("TERM"), "screen") && !d.tmux {
		return ""
	}
	sequence := ansi.SaveCursor + ansi.CursorPosition(1, imageProbeRow) + ansi.KittyGraphics([]byte("AAAAAA=="),
		"a=T", "f=32", "s=1", "v=1", "U=1", "c=1", "r=1",
		fmt.Sprintf("i=%d", d.probeID)) + ansi.RequestCursorPositionReport +
		deleteImage(d.probeID) + ansi.RestoreCursor
	return d.wrap(sequence)
}

func (d *imageDisplay) acceptProbeResponse(msg tea.Msg) {
	if d.attempts == 0 {
		return
	}
	switch msg := msg.(type) {
	case uv.KittyGraphicsEvent:
		if msg.Options.ID != d.probeID || d.probeReply != "" {
			return
		}
		d.probeReply = string(msg.Payload)
		if d.probeReply != "OK" {
			d.checking = false
		}
	case tea.CursorPositionMsg:
		if d.probeCursor != nil {
			return
		}
		if d.probeReply == "" {
			d.earlyCursor = &msg
			return
		}
		// A report after the reply belongs to the probe.
		d.probeCursor = &msg
		d.checking = false
	}
	d.enabled = d.probeReply == "OK" && d.probeCursor != nil &&
		d.probeCursor.X == 0 && d.probeCursor.Y == imageProbeRow-1
}

// settleProbe accepts the report that preceded the reply when none followed it.
func (d *imageDisplay) settleProbe() {
	if d.probeReply != "OK" || d.probeCursor != nil || d.earlyCursor == nil {
		return
	}
	d.probeCursor = d.earlyCursor
	d.checking = false
	d.enabled = d.probeCursor.X == 0 && d.probeCursor.Y == imageProbeRow-1
}

func (m AppModel) updateImageCapability(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.images.probeID == 0 || m.images.enabled || !m.images.checking {
		return m, nil
	}
	switch msg := msg.(type) {
	case imageProbeFrameMsg:
		if msg.id != m.images.probeID {
			return m, nil
		}
		m.images.probeFrame = (m.images.probeFrame + 1) % len(imageProbeFrames)
		return m, m.images.scheduleProbeFrame()
	case imageProbeMsg:
		if msg.id != m.images.probeID {
			return m, nil
		}
		m.images.attempts++
		id := m.images.probeID
		return m, tea.Batch(m.images.probe(), tea.Tick(imageProbeTimeout,
			func(time.Time) tea.Msg { return imageProbeTimeoutMsg{id} }))
	case imageProbeTimeoutMsg:
		if msg.id != m.images.probeID {
			return m, nil
		}
		m.images.settleProbe()
		if !m.images.enabled {
			m.images.checking = false
			if m.images.attempts < maxImageProbeAttempts {
				cmd := m.images.nextProbe()
				return m, cmd
			}
			return m.finishImageCapability(nil)
		}
	case uv.KittyGraphicsEvent, tea.CursorPositionMsg:
		m.images.acceptProbeResponse(msg)
	}
	if !m.images.enabled {
		return m.finishImageCapability(nil)
	}
	if len(m.tabs) > 0 && m.tab().state != nil {
		m.rebuildContent()
		m.updateCommentSidebar()
	}
	// Placeholder colors encode image IDs and must not be downsampled.
	return m.finishImageCapability(func() tea.Msg { return tea.ColorProfileMsg{Profile: colorprofile.TrueColor} })
}

// Resume the selected link only after the terminal capability check settles.
func (m AppModel) finishImageCapability(cmd tea.Cmd) (tea.Model, tea.Cmd) {
	r := m.pendingImageLink
	if r == nil || m.images.checking {
		return m, cmd
	}
	m.pendingImageLink = nil
	if r.current(&m) {
		cmd = tea.Batch(cmd, m.followLinkedImage(*r))
	}
	return m, cmd
}

func imagePath(path string) bool {
	return imageinfo.SupportedPath(path) || imageinfo.SVGPath(path)
}

func (m AppModel) fileImagePreview() bool {
	t := m.tab()
	return m.textFilePreview() || t.isBinary && imagePath(t.path) && (m.patch == nil || t.attachment != nil)
}

func decodePreview(data []byte) (image.Image, error) {
	if len(data) > maxPreviewBytes {
		return nil, fmt.Errorf("image exceeds 5 MiB")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPreviewPixels/cfg.Height {
		return nil, fmt.Errorf("image exceeds 16 megapixels")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}

func (m *AppModel) refreshPreviews(manual bool) {
	if p := m.folder.pane; p != nil {
		p.refreshPreviews(manual)
		return
	}
	if len(m.tabs) == 0 || !manual && (!m.images.enabled || m.images.hidden) {
		return
	}
	tab := m.tab()
	if manual && tab.previewBlocked {
		tab.previewBlocked, tab.markdownImagesPending = false, false
	}
	if tab.isMarkdown {
		tab.refreshImages = manual && (!tab.markdownImagesPending || len(tab.markdownImages) == 0)
		for i := range tab.markdownImages {
			ref := &tab.markdownImages[i]
			if ref.url == "" && (manual || m.markdownImageVisible(*ref)) {
				ref.refresh = !ref.target().isVideo()
			} else if manual && m.imagePreviewClient(ref.project).Allows(ref.url) {
				ref.refresh, ref.remoteChecked = true, false
			}
		}
	}
	if mermaidFilePath(tab.path) {
		tab.preview.before.refresh, tab.preview.after.refresh = true, true
	}
}

func (m *AppModel) watchPreviews() bool {
	if p := m.folder.pane; p != nil {
		return p.watchPreviews()
	}
	if len(m.tabs) == 0 || m.images.hidden || !m.images.enabled {
		return false
	}
	tab := m.tab()
	if mermaidFilePath(tab.path) {
		return m.mermaid.Available() && (tab.preview.before.attempted || tab.preview.after.attempted)
	}
	for _, ref := range tab.markdownImages {
		if tab.markdownImagesPending && ref.url == "" && ref.attempted && m.markdownImageVisible(ref) {
			return true
		}
	}
	return false
}

func (t *FileTab) hasLivePreviews() bool {
	return len(t.markdownImages) > 0 || mermaidFilePath(t.path) ||
		t.markdownFilterState != nil && t.markdownFilterState.eligible
}

func (m *AppModel) prepareImage() tea.Cmd {
	var folderCache tea.Cmd
	if p := m.folder.pane; p != nil {
		folderCache = p.releaseHiddenMarkdownImages()
	}
	return tea.Batch(m.releaseHiddenMarkdownImages(), folderCache, m.prepareVisibleImage(), m.prepareStoryImages())
}

func (m *AppModel) prepareVisibleImage() tea.Cmd {
	if m.session != nil && m.session.CJ.RoundState.Finished {
		return nil
	}
	if p := m.folder.pane; p != nil {
		if m.syncFolderImageDisplay() {
			p.rebuildContent()
		}
		if m.folder.note != nil {
			return m.prepareMarkdownImageView(p)
		}
		return nil
	}
	if len(m.tabs) == 0 || m.tab().state == nil {
		return nil
	}
	t := m.tab()
	// Supplied diffs carry no files to resolve against, but attachments
	// keep their original location.
	if t.isMarkdown && !t.isBinary && !t.outsideChanges && (m.patch == nil || t.attachment != nil) {
		return m.prepareMarkdownImageView(m)
	}
	if !m.fileImagePreview() || t.outsideChanges {
		return nil
	}
	if !m.images.enabled || m.images.hidden {
		var cmds []tea.Cmd
		for _, before := range t.previewSides() {
			side := t.preview.side(before)
			if !mermaidFilePath(t.path) && !side.infoRead && side.image == nil {
				side.infoRead = true
				cmds = append(cmds, m.loadImageInfo(before))
			}
		}
		if !m.images.hidden {
			cmds = append(cmds, m.requestImageProbe())
		}
		return tea.Batch(cmds...)
	}
	width, height, _ := m.imagePreviewLayout()
	var cmds []tea.Cmd
	layoutChanged := false
	for _, before := range t.previewSides() {
		side := t.preview.side(before)
		if mermaidFilePath(t.path) && side.refresh && !side.loading && !m.reload.busy {
			cmds = append(cmds, m.loadImage(before))
			side.beginLoad()
			continue
		}
		if img := side.image; img != nil {
			cols, rows := img.size(width, height, m.images.cell)
			if !img.resize(cols, rows) {
				continue
			}
			msg := imageReadyMsg{path: t.path, before: before, id: img.id, columns: cols, rows: rows}
			cmds = append(cmds, m.images.place(*img, msg))
			layoutChanged = true
		} else if !side.attempted && !side.refresh {
			side.attempted = true
			side.loading = mermaidFilePath(t.path)
			cmds = append(cmds, m.loadImage(before))
			layoutChanged = true
		}
	}
	if layoutChanged {
		m.rebuildContent()
	}
	return tea.Batch(cmds...)
}

func (m *AppModel) prepareMarkdownImageView(view *AppModel) tea.Cmd {
	t := view.tab()
	if m.images.hidden || t.markdownSourceView || t.previewBlocked {
		return nil
	}
	if !t.markdownImagesPending {
		t.markdownImagesPending = true
		return view.findMarkdownImages()
	}
	if !m.images.enabled {
		if view.hasMarkdownPreviews() {
			return tea.Batch(m.requestImageProbe(), view.prepareMarkdownImages())
		}
		return nil
	}
	return view.prepareMarkdownImages()
}

func (m AppModel) loadImageInfo(before bool) tea.Cmd {
	t := m.tab()
	path := t.path
	sourcePath := path
	if before && t.oldPath != "" {
		sourcePath = t.oldPath
	}
	return func() tea.Msg {
		return imageInfoMsg{path: path, before: before, info: m.readImageInfo(sourcePath, before)}
	}
}

func (m AppModel) readImageInfo(path string, before bool) imageinfo.Info {
	if !m.allowsPreviewFile(path, before) {
		return imageinfo.Info{}
	}
	if _, attached := m.attachments[path]; attached || imageinfo.SVGPath(path) {
		data, err := m.imageContent(path, before)
		if err != nil {
			return imageinfo.Info{}
		}
		if imageinfo.SVGPath(path) {
			return imageinfo.Info{Format: "SVG", Bytes: int64(len(data))}
		}
		info, _ := imageinfo.Read(data)
		return info
	}
	if m.patch != nil {
		return imageinfo.Info{}
	}
	data, size, err := m.imageFileSource(path).PreviewPrefix(path, before, maxPreviewBytes)
	if err != nil {
		return imageinfo.Info{}
	}
	info, _ := imageinfo.Read(data)
	info.Bytes = size
	return info
}

type previewInfoKey struct {
	path, url                string
	before                   bool
	svg                      rendercache.Digest
	renderLine, renderColumn int
	renderKind               renderedKind
	renderInline             bool
}

func (d imageDisplay) cachedPreviewInfo(key previewInfoKey) imageinfo.Info {
	if d.previewInfo == nil {
		return imageinfo.Info{}
	}
	info, _ := d.previewInfo.Get(key)
	return info
}

func (d *imageDisplay) rememberPreviewInfo(key previewInfoKey, info imageinfo.Info) {
	if d.previewInfo == nil {
		d.previewInfo = &rendercache.Cache[previewInfoKey, imageinfo.Info]{}
	}
	d.previewInfo.Store(key, info, 0, rendercache.Forever, nil)
}

func filePreviewSourceInfo(doc *document.Document) imageinfo.Info {
	if doc == nil || doc.Symlink || len(doc.Content) > maxPreviewBytes {
		return imageinfo.Info{}
	}
	if imageinfo.SVGPath(doc.Path) {
		width, height, err := svgrender.PreviewSize([]byte(doc.Content))
		if err != nil {
			return imageinfo.Info{}
		}
		return imageinfo.Info{Width: width, Height: height, Bytes: int64(len(doc.Content)), Format: "SVG"}
	}
	info, _ := imageinfo.Read([]byte(doc.Content))
	return info
}

func (t *FileTab) imageCaption(label string, before bool) string {
	side := t.preview.side(before)
	info := side.info
	if info.Width == 0 && side.image != nil {
		info.Width, info.Height = side.image.width, side.image.height
	}
	var parts []string
	if info.Format != "" {
		parts = append(parts, info.Format)
	}
	if info.Width > 0 && info.Height > 0 {
		parts = append(parts, strconv.Itoa(info.Width)+measurementAccentStyle.Render("x")+strconv.Itoa(info.Height))
	}
	if t.binarySizes != nil {
		info.Bytes = t.binarySizes.After
		if before {
			info.Bytes = t.binarySizes.Before
		}
	}
	if info.Bytes > 0 {
		parts = append(parts, renderByteCount("", info.Bytes, lipgloss.NewStyle()))
	}
	if info.Animated {
		parts = append(parts, "animated")
	}
	if len(parts) == 0 {
		return label
	}
	return label + " (" + strings.Join(parts, " ") + ")"
}

func (m AppModel) appendBinaryPreview(b *strings.Builder, layout *renderedContentLayout) {
	t := m.tab()
	preview := m.renderImagePreview()
	counts := t.changeSummary(false, m.icons)
	if counts != "" {
		counts = " " + counts
	}
	if preview == "" && t.attachment == nil && !imagePath(t.path) {
		layout.appendBlock(b, "\n  Binary file"+counts+" — cannot display content.", contentMouseTarget{})
		return
	}
	label := "Image"
	if !t.compareImages() {
		label = t.imageCaption(label, t.isDeleted)
	}
	layout.appendBlock(b, "\n  "+label+counts, contentMouseTarget{})
	if preview != "" {
		layout.appendBlock(b, preview, contentMouseTarget{})
		return
	}
	if t.compareImages() {
		for i, label := range []string{"Before", "After"} {
			if caption := t.imageCaption(label, i == 0); caption != label {
				layout.appendBlock(b, "  "+caption, contentMouseTarget{})
			}
		}
	}
	if t.preview.before.failed || t.preview.after.failed || m.patch != nil && t.attachment == nil {
		layout.appendBlock(b, "  Image preview unavailable (unsupported, damaged, or too large).", contentMouseTarget{})
	}
}

func (m *AppModel) requestImageProbe() tea.Cmd {
	if m.images.checking || m.images.attempts != 0 {
		return nil
	}
	m.images.checking = true
	return m.images.scheduleProbe()
}

func (m AppModel) loadImage(before bool) tea.Cmd {
	t := m.tab()
	path := t.path
	sourcePath := path
	if before && t.oldPath != "" {
		sourcePath = t.oldPath
	}
	dark := terminalIsDark
	msg := imageLoadForTab(imageLoadedMsg{path: path, before: before}, t, t.preview.side(before))
	return func() tea.Msg {
		return m.loadFilePreview(sourcePath, dark, msg)
	}
}

func (m AppModel) loadFilePreview(path string, dark bool, msg imageLoadedMsg) imageLoadedMsg {
	if !m.allowsImageDocument(path) || !m.allowsPreviewFile(path, msg.before) {
		msg.err = fmt.Errorf("%s", previewBoundaryMessage)
		return msg
	}
	data, err := m.imageContent(path, msg.before)
	msg.err = err
	if !mermaidFilePath(path) {
		if err != nil && imageinfo.SupportedPath(path) {
			msg.info = m.readImageInfo(path, msg.before)
		}
		return m.encodeImage(data, path, msg)
	}
	msg.rendered, msg.renderDark, msg.renderKind = true, dark, renderedMermaid
	if msg.err == nil && !m.mermaid.Available() {
		msg.err = fmt.Errorf("Mermaid renderer unavailable")
	}
	if msg.err != nil {
		return msg
	}
	raster, err := m.renderSource(renderedMermaid, string(data), false, dark, msg.refresh)
	msg.err = err
	return m.images.encodeGenerated(raster, msg)
}

func (m AppModel) imageContent(path string, before bool) ([]byte, error) {
	limit := int64(maxPreviewBytes)
	if mermaidFilePath(path) {
		limit = 64 << 10
	}
	if doc, ok := m.attachments[path]; ok && (imageinfo.SVGPath(doc.Source) || mermaidFilePath(path)) && doc.Image == "" {
		if int64(len(doc.Content)) > limit {
			return nil, fmt.Errorf("diagram exceeds the size limit")
		}
		return []byte(doc.Content), nil
	}
	if doc, ok := m.attachments[path]; ok && doc.Image != "" {
		base := ""
		if m.session != nil {
			base = m.session.Dir
		}
		return doc.ReadImage(base)
	}
	if m.patch != nil && !filepath.IsAbs(path) && (imageinfo.SVGPath(path) || mermaidFilePath(path)) {
		return m.previewPatchContent(path, before, limit)
	}
	if mermaidFilePath(path) && !before && len(m.tabs) > 0 {
		tab := m.tab()
		if tab.path == path && tab.doc != nil && tab.doc.Known == nil {
			if int64(len(tab.doc.Content)) > limit {
				return nil, fmt.Errorf("diagram exceeds the size limit")
			}
			return []byte(tab.doc.Content), nil
		}
	}
	return m.imageFileSource(path).PreviewContent(path, before, limit)
}

func (m AppModel) imageFileSource(path string) gitpkg.ReviewSource {
	if filepath.IsAbs(path) {
		return gitpkg.ReviewSource{}
	}
	return m.imageSource()
}

func (d imageDisplay) encode(data []byte, msg imageLoadedMsg) imageLoadedMsg {
	if msg.err != nil {
		return msg
	}
	if msg.managesPreview() {
		if msg.digest == (rendercache.Digest{}) {
			msg.digest = rendercache.Sum(data)
		}
		if msg.refresh && msg.digest == msg.previousDigest {
			msg.unchanged = true
			return msg
		}
	}
	msg.info, _ = imageinfo.Read(data)
	img, err := decodePreview(data)
	msg.err = err
	if err != nil {
		return msg
	}
	if msg.rendered && msg.renderKind != renderedMermaid {
		img = centerMath(img, d.cell, msg.renderInline)
	}
	msg.id = newImageID()
	msg.width, msg.height = img.Bounds().Dx(), img.Bounds().Dy()
	var out bytes.Buffer
	msg.err = kitty.EncodeGraphics(&out, img, &kitty.Options{ID: msg.id, Action: kitty.Transmit, Format: kitty.PNG, Transmission: kitty.Direct, Quiet: 2, Chunk: true, ChunkFormatter: d.wrap})
	msg.sequence = out.String()
	return msg
}

func (d imageDisplay) encodeGenerated(image rendercache.Image, msg imageLoadedMsg) imageLoadedMsg {
	msg.digest = image.Digest
	return d.encode(image.Data, msg)
}

func (m AppModel) loadRemotePreview(rawURL string, msg imageLoadedMsg) imageLoadedMsg {
	ctx := m.previewContext()
	remote, err := m.remoteImages.Fetch(ctx, rawURL)
	msg.err = err
	msg = m.encodePreview(remote.Data, remote.SVG, msg)
	if msg.err == nil {
		remote.Cache(ctx)
	}
	return msg
}

func imageLoadForTab(msg imageLoadedMsg, tab *FileTab, side *previewSide) imageLoadedMsg {
	msg.previewDoc, msg.refresh = tab.doc, side.refresh
	if side.transmitted() {
		msg.previousDigest = side.image.digest
	}
	return msg
}

func (msg imageLoadedMsg) managesPreview() bool {
	return msg.comment == nil && (msg.markdown > 0 || msg.rendered)
}

// matchesImageLoad rejects stale references and document revisions.
func (t *FileTab) matchesImageLoad(msg imageLoadedMsg) bool {
	if t.path != msg.path || msg.previewDoc != nil && t.doc != msg.previewDoc {
		return false
	}
	if msg.markdown == 0 {
		return true
	}
	if msg.markdown > len(t.markdownImages) {
		return false
	}
	ref := t.markdownImages[msg.markdown-1]
	return ref.url == msg.remoteURL && ref.before == msg.before && (msg.remoteURL == "" || ref.attempted)
}

func (m *AppModel) storeImageInfo(t *FileTab, before bool, info imageinfo.Info) {
	side := t.preview.side(before)
	sizeChanged := side.info.Bytes != info.Bytes
	side.info, side.infoRead = info, true
	if sizeChanged && t.isBinary && t.status != "" && t.binarySizes == nil {
		m.renderFileTree()
	}
}

func (m AppModel) finishImageLoad(msg imageLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.access != nil && msg.access != m.access {
		return m, nil
	}
	if msg.rendered && msg.renderDark != terminalIsDark {
		return m, nil
	}
	if msg.remoteURL != "" || msg.previewDoc != nil {
		matched := false
		for i := range m.tabs {
			if m.tabs[i].matchesImageLoad(msg) {
				matched = true
				break
			}
		}
		if !matched {
			return m, nil
		}
	}
	if msg.comment == nil {
		var problem string
		if msg.err != nil && !errors.Is(msg.err, context.Canceled) {
			problem = msg.err.Error()
		}
		for i := range m.tabs {
			t := &m.tabs[i]
			if !t.matchesImageLoad(msg) {
				continue
			}
			t.imageSide(msg.before, msg.markdown).problem = problem
			if msg.markdown > 0 && msg.rendered && msg.renderKind == renderedMath {
				t.markdownImages[msg.markdown-1].latexRestricted = errors.Is(msg.err, mathrender.ErrLaTeXRestricted)
			}
		}
	}
	if msg.managesPreview() && (msg.unchanged || msg.err != nil) {
		var changed bool
		var deleted imageDeletions
		for i := range m.tabs {
			if !m.tabs[i].matchesImageLoad(msg) {
				continue
			}
			side := m.tabs[i].imageSide(msg.before, msg.markdown)
			side.loading = false
			if msg.err != nil && !side.failed {
				side.failed, changed = true, true
				deleted.drop(side)
			}
		}
		if changed && len(m.tabs) > 0 && m.tab().state != nil {
			m.rebuildContent()
		}
		return m, m.images.delete(&deleted)
	}
	if msg.comment == nil {
		for i := range m.tabs {
			tab := &m.tabs[i]
			if !tab.matchesImageLoad(msg) {
				continue
			}
			if msg.markdown == 0 {
				m.storeImageInfo(tab, msg.before, msg.info)
			}
			if msg.err != nil || msg.width <= 0 || msg.height <= 0 {
				continue
			}
			// Math's padding depends on cell aspect ratio. Cache the unpadded
			// dimensions so a new terminal size can compute its own padding.
			info := msg.info
			if !msg.rendered || msg.renderKind != renderedMath {
				info.Width, info.Height = msg.width, msg.height
			}
			if msg.markdown > 0 {
				ref := &tab.markdownImages[msg.markdown-1]
				if key := ref.previewInfoKey(tab.path); key != (previewInfoKey{}) {
					ref.info = info
					m.images.rememberPreviewInfo(key, info)
				}
			} else if tab.viewDocument && !msg.before {
				m.images.rememberPreviewInfo(previewInfoKey{path: tab.path}, info)
			}
		}
	}
	if msg.err != nil {
		if msg.comment != nil {
			if side := m.commentImages[*msg.comment]; side != nil {
				side.failed = true
			}
			m.rebuildContent()
			m.updateCommentSidebar()
			return m, nil
		}
		for i := range m.tabs {
			if m.tabs[i].matchesImageLoad(msg) {
				m.tabs[i].imageSide(msg.before, msg.markdown).failed = true
			}
		}
		if len(m.tabs) > 0 && m.tab().state != nil {
			m.rebuildContent()
		}
		return m, nil
	}
	sequence := msg.sequence
	msg.sequence = ""
	m.images.sent.add(msg.id)
	return m, tea.Sequence(tea.Raw(sequence), func() tea.Msg { return imageTransmittedMsg{msg} })
}

func (m AppModel) imagePreviewLayout() (width, height int, horizontal bool) {
	width, height = m.contentViewport.Width(), m.contentViewport.Height()
	if m.textFilePreview() && m.alternateDiff(m.tab()) {
		return (m.diffContentWidth() - 3) / 2, height - 1, true
	}
	if !m.tab().compareImages() {
		return width, height, false
	}
	if width >= 64 {
		return (width - 2) / 2, height - 1, true
	}
	return width, max(5, (height-2)/2), false
}

func (m AppModel) renderImagePreview() string {
	if m.images.hidden {
		return ""
	}
	t := m.tab()
	width, height, horizontal := m.imagePreviewLayout()
	split := m.textFilePreview() && m.alternateDiff(t)
	if !t.compareImages() && !split {
		return m.fileImageBlock(t.isDeleted, width, height)
	}
	leftImage, rightImage := m.fileImageBlock(true, width, height), m.fileImageBlock(false, width, height)
	if leftImage == "" && rightImage == "" {
		return ""
	}
	column := func(label, content string, before bool, width int) string {
		if !t.compareImages() && before != t.isDeleted {
			return strings.Repeat(" ", width)
		}
		side := *t.preview.side(before)
		if side.failed {
			content = "  Preview unavailable"
		} else if content == "" {
			content = "  Loading image…"
		}
		return lipgloss.NewStyle().Width(width).Render("  " + t.imageCaption(label, before) + "\n" + content)
	}
	rightWidth := width
	if split {
		rightWidth = m.diffContentWidth() - 3 - width
	}
	before, after := column("Before", leftImage, true, width), column("After", rightImage, false, rightWidth)
	if split {
		rows := max(lipgloss.Height(before), lipgloss.Height(after))
		separator := strings.TrimSuffix(strings.Repeat(" │ \n", rows), "\n")
		return lipgloss.JoinHorizontal(lipgloss.Top, before, separator, after)
	}
	if horizontal {
		return lipgloss.JoinHorizontal(lipgloss.Top, before, "  ", after)
	}
	return before + "\n\n" + after
}

// Reserve the same cells the placement will use while pixels are pending.
// Store pixel dimensions, so a window resize can re-fit the empty slot.
func (m AppModel) fileImageBlock(before bool, width, height int) string {
	tab := m.tab()
	side := tab.preview.side(before)
	if img := side.image; img != nil && img.ready {
		return img.linkedPlaceholder(tab.imageTarget(before).uri())
	}
	if !m.images.enabled || side.failed {
		return ""
	}
	img := inlineImage{width: side.info.Width, height: side.info.Height}
	if side.image != nil {
		img.width, img.height = side.image.width, side.image.height
	}
	if img.width <= 0 || img.height <= 0 || img.width > maxPreviewPixels/img.height {
		return ""
	}
	cols, rows := img.size(width, height, m.images.cell)
	if rows == 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat(strings.Repeat(" ", cols+2)+"\n", rows), "\n")
}

func (img inlineImage) size(width, height int, cell cellSize) (int, int) {
	if width < 6 || height < 5 {
		return 0, 0
	}
	return img.fit(min(width-4, 128), min(height-3, 64), cell)
}

// nativeCells returns the cells the image covers at its pixel size, or no
// limit when the cell size is unknown.
func (img inlineImage) nativeCells(cell cellSize) (int, int) {
	if !cell.known() {
		return maxPlaceholderCells, maxPlaceholderCells
	}
	return max(1, (img.width+cell.width-1)/cell.width), max(1, (img.height+cell.height-1)/cell.height)
}

// maxPlaceholderCells is the number of rows or columns the Unicode
// placeholder diacritics can address.
const maxPlaceholderCells = 297

// fit returns the largest cell size within width×height that keeps the image
// proportions without enlarging it past its pixel size.  Cells are assumed
// twice as tall as wide when their pixel size is unknown.
func (img inlineImage) fit(width, height int, cell cellSize) (int, int) {
	nativeCols, nativeRows := img.nativeCells(cell)
	return img.fitAspect(min(width, nativeCols), min(height, nativeRows), cell)
}

// fitAspect returns the largest cell size within width×height that keeps the
// image proportions for the given cell proportions.
func (img inlineImage) fitAspect(width, height int, cell cellSize) (int, int) {
	if width < 1 || height < 1 || img.width <= 0 || img.height <= 0 {
		return 0, 0
	}
	cellWidth, cellHeight := 1, 2
	if cell.known() {
		cellWidth, cellHeight = cell.width, cell.height
	}
	cols := min(width, maxPlaceholderCells)
	rows := max(1, min(height, maxPlaceholderCells, (cols*cellWidth*img.height+cellHeight*img.width-1)/(cellHeight*img.width)))
	cols = max(1, min(cols, rows*cellHeight*img.width/(cellWidth*img.height)))
	return cols, rows
}

func (img *inlineImage) resize(cols, rows int) bool {
	if cols == 0 || rows == 0 || cols == img.columns && rows == img.rows {
		return false
	}
	img.columns, img.rows, img.ready = cols, rows, false
	return true
}

func deleteImage(id int) string {
	return ansi.KittyGraphics(nil, "a=d", "d=I", "q=2", fmt.Sprintf("i=%d", id))
}

// place asks for errors only, so a terminal that has dropped the image, for
// example at its storage limit, says so and the image can be sent again.
func (d imageDisplay) place(img inlineImage, ready tea.Msg) tea.Cmd {
	done := func() tea.Msg { return ready }
	reporting := tea.Sequence(tea.Raw(d.wrap(img.placement(1))), done)
	if !d.tmux {
		return reporting
	}
	quiet := tea.Sequence(tea.Raw(d.wrap(img.placement(2))), done)
	return func() tea.Msg {
		// tmux sends a reply to whichever pane is selected.
		if imageProbeStatus() != imageProbeReady {
			return quiet()
		}
		return reporting()
	}
}

const maxLostImageReloads = 2

// forget releases a side whose image the terminal no longer holds.  The side
// loads again unless the terminal keeps losing it.
func (p *previewSide) forget() {
	p.lost++
	p.loading, p.failed = false, p.lost > maxLostImageReloads
	p.attempted = p.failed
}

// forgetImage drops every reference to an image the terminal reported
// missing, so each view that shows it sends it again.
func (m *AppModel) forgetImage(id int) tea.Cmd {
	if id == 0 {
		return nil
	}
	changed := false
	for i := range m.tabs {
		tab := &m.tabs[i]
		for _, side := range []*previewSide{&tab.preview.before, &tab.preview.after} {
			if side.transmitted() && side.image.id == id {
				side.image, changed = nil, true
				side.forget()
			}
		}
		for j := range tab.markdownImages {
			ref := &tab.markdownImages[j]
			if !ref.transmitted() || ref.image.id != id {
				continue
			}
			// Keep the geometry so the layout stays put while reloading.
			if img := ref.image; img.columns > 0 && img.rows > 0 {
				ref.columns, ref.rows = img.columns, img.rows
			}
			ref.image.id, ref.image.ready, changed = 0, false, true
			ref.forget()
		}
	}
	for _, side := range m.commentImages {
		if side.transmitted() && side.image.id == id {
			side.image, changed = nil, true
			side.forget()
		}
	}
	var cmd tea.Cmd
	if s := &m.lightbox; m.modal == lightboxModal && s.image.id == id {
		s.image = inlineImage{}
		delete(s.owned, s.target)
		if s.reloaded {
			m.locationError = "Cannot preview image: the terminal did not keep it"
		} else {
			s.reloaded = true
			cmd = m.loadLightboxImage(s.target)
		}
	}
	if changed && len(m.tabs) > 0 && m.tab().state != nil {
		m.rebuildContent()
		m.updateCommentSidebar()
	}
	if p := m.folder.pane; p != nil {
		cmd = tea.Batch(cmd, p.forgetImage(id))
	}
	return tea.Batch(cmd, m.forgetStoryImage(id))
}

func (img inlineImage) placement(quiet int) string {
	return ansi.KittyGraphics(nil, "a=p", "U=1", fmt.Sprintf("q=%d", quiet), fmt.Sprintf("p=%d", img.placementID()),
		fmt.Sprintf("i=%d", img.id), fmt.Sprintf("c=%d", img.columns), fmt.Sprintf("r=%d", img.rows))
}

func (img inlineImage) placeholder() string {
	return img.linkedPlaceholder("")
}

// linkedPlaceholder renders the placeholder cells, each row wrapped in a
// hyperlink to uri when given so clicks on the image can be located.
func (img inlineImage) linkedPlaceholder(uri string) string {
	placement := img.placementID()
	var b strings.Builder
	for row := range img.rows {
		b.WriteString("  ")
		if uri != "" {
			b.WriteString(ansi.SetHyperlink(uri))
		}
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[58;2;%d;%d;%dm",
			img.id>>16&255, img.id>>8&255, img.id&255,
			placement>>16&255, placement>>8&255, placement&255)
		for col := range img.columns {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(kitty.Diacritic(row))
			b.WriteRune(kitty.Diacritic(col))
			b.WriteRune(kitty.Diacritic(img.id >> 24))
		}
		b.WriteString("\x1b[39;59m")
		if uri != "" {
			b.WriteString(ansi.ResetHyperlink())
		}
		b.WriteString("\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

type imagePreviewBlock struct {
	content string
	remote  bool
	allowed bool
	failed  bool
}

// Empty slots preserve the position of unavailable images when the line also
// has a preview. Retained preview geometry counts while its pixels reload.
func (m *AppModel) packImagePreviewBlocks(blocks []imagePreviewBlock, width int) []string {
	if !slices.ContainsFunc(blocks, func(block imagePreviewBlock) bool { return block.content != "" }) {
		return nil
	}
	rows := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.content == "" {
			mark := localImageMark(m.icons, block.failed)
			if block.remote {
				mark = strings.TrimPrefix(remoteImageMark(m.icons, block.allowed, &previewSide{failed: block.failed}), " ")
			}
			icon := ansi.Truncate(mark, width, "")
			indent := min(2, max(0, width-ansi.StringWidth(icon)))
			style := footerDescStyle
			if block.failed {
				red := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#963c3c"), lipgloss.Color("#b65c5c"))
				style = style.Foreground(readableDiffForeground(red, terminalBackground))
			}
			block.content = strings.Repeat(" ", indent) + style.Render(icon)
		}
		rows = append(rows, block.content)
	}
	return packImageBlocks(rows, width)
}

// packImageBlocks lays blocks out left to right, starting a new row when the
// next block would not fit in width.
func packImageBlocks(blocks []string, width int) []string {
	var rows, row []string
	used := 0
	flush := func() {
		if len(row) > 0 {
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, row...))
			row = nil
			used = 0
		}
	}
	for _, block := range blocks {
		w := lipgloss.Width(block)
		if used > 0 && used+w > width {
			flush()
		}
		row = append(row, block)
		used += w
	}
	flush()
	return rows
}

func (m AppModel) finishImageInfo(msg imageInfoMsg) (tea.Model, tea.Cmd) {
	for i := range m.tabs {
		if m.tabs[i].path == msg.path {
			m.storeImageInfo(&m.tabs[i], msg.before, msg.info)
		}
	}
	if len(m.tabs) > 0 && m.tab().state != nil {
		m.rebuildContent()
	}
	return m, nil
}

func (m AppModel) finishImageTransmission(msg imageTransmittedMsg) (tea.Model, tea.Cmd) {
	if msg.access != nil && msg.access != m.access {
		var deleted imageDeletions
		deleted.add(msg.id)
		return m, m.images.delete(&deleted)
	}
	if msg.rendered && msg.renderDark != terminalIsDark {
		return m, nil
	}
	if msg.comment != nil {
		if side := m.commentImages[*msg.comment]; side != nil {
			side.image = &inlineImage{id: msg.id, width: msg.width, height: msg.height}
		}
		return m, nil
	}
	var deleted imageDeletions
	matched := false
	for i := range m.tabs {
		if m.tabs[i].matchesImageLoad(msg.imageLoadedMsg) {
			matched = true
			side := m.tabs[i].imageSide(msg.before, msg.markdown)
			if msg.managesPreview() {
				deleted.drop(side)
				side.loading, side.failed = false, false
			}
			side.image = &inlineImage{id: msg.id, width: msg.width, height: msg.height, digest: msg.digest}
		}
	}
	if !matched {
		deleted.add(msg.id)
	}
	return m, m.images.delete(&deleted)
}

func (m AppModel) finishImagePlacement(msg imageReadyMsg) (tea.Model, tea.Cmd) {
	if msg.comment != nil {
		if side := m.commentImages[*msg.comment]; side != nil && side.image != nil {
			side.image.ready = side.image.columns == msg.columns && side.image.rows == msg.rows
		}
		m.rebuildContent()
		m.updateCommentSidebar()
		return m, nil
	}
	for i := range m.tabs {
		if m.tabs[i].path != msg.path {
			continue
		}
		img := m.tabs[i].preview.side(msg.before).image
		if img != nil && img.id == msg.id && img.columns == msg.columns && img.rows == msg.rows {
			img.ready = true
		}
	}
	if len(m.tabs) > 0 && m.tab().state != nil {
		m.rebuildContent()
	}
	return m, nil
}
