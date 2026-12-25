package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// lightboxZoomLevels are the zoom steps in percent of the image's pixel
// size; the screen caps the largest and the first is the floor.
var lightboxZoomLevels = []int{25, 50, 75, 100, 150, 200, 300, 400, 600, 800, 1200, 1600}

// nominalCell stands in for the cell size when the terminal does not report
// it, so zoom percentages remain meaningful.
var nominalCell = cellSize{width: 8, height: 16}

// The lightbox sends its own copy of each image it shows and keeps it while
// open, so zooming and browsing back are immediate.  Closing deletes every
// copy; inline previews keep theirs.
type lightboxState struct {
	target      imageTarget
	image       inlineImage
	owned       map[imageTarget]inlineImage
	zoom        int           // requested percent of the pixel size
	siblings    []imageTarget // file revisions or images referenced on one line
	index       int           // position of target in siblings
	returnTo    modalType
	returnFocus int
	// reloaded records that the image was sent again after the terminal
	// reported it missing.
	reloaded bool
}

type lightboxReadyMsg struct{ id, columns, rows int }

type lightboxLoadedMsg struct {
	target imageTarget
	imageLoadedMsg
}

func (m AppModel) loadLightboxImage(target imageTarget) tea.Cmd {
	dark := terminalIsDark
	m = m.imageProjectView(target.project)
	if target.story {
		m.tabs, m.activeTab = []FileTab{m.story.tab}, 0
	}
	return func() tea.Msg {
		if target.url != "" {
			return lightboxLoadedMsg{target, m.loadRemotePreview(target.url, imageLoadedMsg{})}
		}
		return lightboxLoadedMsg{target, m.loadFilePreview(target.path, dark, imageLoadedMsg{before: target.before})}
	}
}

func (m *AppModel) finishLightboxLoad(msg lightboxLoadedMsg) tea.Cmd {
	s := &m.lightbox
	if _, sent := s.owned[msg.target]; m.modal != lightboxModal || sent || !s.shows(msg.target) {
		return nil
	}
	current := s.target == msg.target
	if msg.err != nil {
		if current {
			m.locationError = "Cannot preview image: " + msg.err.Error()
		}
		return nil
	}
	img := inlineImage{id: msg.id, width: msg.width, height: msg.height}
	if s.owned == nil {
		s.owned = make(map[imageTarget]inlineImage)
	}
	s.owned[msg.target] = img
	m.images.sent.add(msg.id)
	if !current {
		// The user browsed on while this one loaded; keep it for the way back.
		return tea.Raw(msg.sequence)
	}
	return tea.Sequence(tea.Raw(msg.sequence), m.showLightboxImage(msg.target, img))
}

// shows reports whether target is the displayed image or one to browse to.
func (s *lightboxState) shows(target imageTarget) bool {
	return s.target == target || slices.Contains(s.siblings, target)
}

// openLightbox shows an image in a dialog at its pixel size, or shrunk to
// fit the screen, returning to the current dialog when it closes.  siblings
// lists file revisions or images referenced on the same line.
func (m *AppModel) openLightbox(target imageTarget, siblings []imageTarget) tea.Cmd {
	if problem := m.imageTargetProblem(target); problem != "" {
		return m.reportLocationError(problem)
	}
	m.lightbox = lightboxState{returnTo: m.modal, returnFocus: m.modalFocus, siblings: siblings}
	for i, sibling := range siblings {
		if sibling == target {
			m.lightbox.index = i
		}
	}
	m.modal = lightboxModal
	m.modalFocus = 0
	m.modalTextarea.Blur()
	m.showLightboxImage(target, inlineImage{})
	return m.loadLightboxImage(target)
}

// showLightboxImage replaces the displayed image.
func (m *AppModel) showLightboxImage(target imageTarget, img inlineImage) tea.Cmd {
	s := &m.lightbox
	img.columns, img.rows, img.ready = 0, 0, false
	s.target, s.image, s.zoom = target, img, 100
	m.locationError = ""
	return m.prepareLightbox()
}

// cycleLightbox moves to the next or previous image in the group.
func (m *AppModel) cycleLightbox(step int) tea.Cmd {
	s := &m.lightbox
	index := s.index
	for range max(0, len(s.siblings)-1) {
		index = (index + step + len(s.siblings)) % len(s.siblings)
		target := s.siblings[index]
		if !m.canPreviewImage(target) || m.imageTargetProblem(target) != "" {
			continue
		}
		s.index, s.reloaded = index, false
		if img, sent := s.owned[target]; sent {
			return m.showLightboxImage(target, img)
		}
		m.showLightboxImage(target, inlineImage{})
		return m.loadLightboxImage(target)
	}
	return nil
}

// closeLightbox returns to the view beneath and deletes the images the
// lightbox sent.
func (m *AppModel) closeLightbox() tea.Cmd {
	if m.modal != lightboxModal {
		return nil
	}
	var deleted imageDeletions
	for _, img := range m.lightbox.owned {
		deleted.add(img.id)
	}
	m.modal = m.lightbox.returnTo
	m.modalFocus = m.lightbox.returnFocus
	m.lightbox = lightboxState{}
	m.locationError = ""
	if m.isTextModal() && m.modalFocus == 0 {
		m.modalTextarea.Focus()
	}
	return m.images.delete(&deleted)
}

func (m AppModel) lightboxCell() cellSize {
	if m.images.cell.known() {
		return m.images.cell
	}
	return nominalCell
}

// lightboxCells returns the cell size showing the image at percent of its
// pixel size, shrunk to fit the dialog's room on screen when necessary.
func (m AppModel) lightboxCells(percent int) (int, int) {
	img := m.lightbox.image
	cell := m.lightboxCell()
	width := m.width - modalStyle.GetHorizontalFrameSize() - 2
	height := m.height - modalStyle.GetVerticalFrameSize() - 6
	width = min(width, max(1, (img.width*percent+100*cell.width-1)/(100*cell.width)))
	height = min(height, max(1, (img.height*percent+100*cell.height-1)/(100*cell.height)))
	return img.fitAspect(width, height, cell)
}

// lightboxPercent returns the displayed size as a percentage of the image's
// pixel size.
func (m AppModel) lightboxPercent() int {
	img := m.lightbox.image
	if img.columns == 0 || img.width == 0 {
		return 0
	}
	return max(1, img.columns*m.lightboxCell().width*100/img.width)
}

// zoomLightbox steps to the nearest zoom level that changes the displayed
// size, so the screen limit ends zooming in.
func (m *AppModel) zoomLightbox(in bool) {
	current := m.lightboxPercent()
	cols, rows := m.lightboxCells(m.lightbox.zoom)
	levels := lightboxZoomLevels
	for i := range levels {
		level := levels[i]
		if !in {
			level = levels[len(levels)-1-i]
		}
		if in && level <= current || !in && level >= current {
			continue
		}
		if c, r := m.lightboxCells(level); c == cols && r == rows {
			continue
		}
		m.lightbox.zoom = level
		return
	}
}

// prepareLightbox places the image at the current size, again after a
// resize or zoom.
func (m *AppModel) prepareLightbox() tea.Cmd {
	if m.modal != lightboxModal || m.width == 0 || m.height == 0 {
		return nil
	}
	img := &m.lightbox.image
	cols, rows := m.lightboxCells(m.lightbox.zoom)
	if !img.resize(cols, rows) {
		return nil
	}
	msg := lightboxReadyMsg{id: img.id, columns: cols, rows: rows}
	return m.images.place(*img, msg)
}

func (m *AppModel) finishLightboxPlacement(msg lightboxReadyMsg) {
	img := &m.lightbox.image
	if m.modal == lightboxModal && img.id == msg.id && img.columns == msg.columns && img.rows == msg.rows {
		img.ready = true
	}
}

func (m *AppModel) handleLightboxKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return m, m.closeLightbox()
	case "enter":
		return m, m.openImageExternally(m.lightbox.target)
	case "space", " ", "+", "=":
		m.zoomLightbox(true)
	case "backspace", "-":
		m.zoomLightbox(false)
	case "alt+o", "right", "tab":
		return m, m.cycleLightbox(1)
	case "left", "shift+tab":
		return m, m.cycleLightbox(-1)
	}
	return m, nil
}

func (m *AppModel) handleLightboxMouse(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	for _, region := range m.modalMouseRegions() {
		if region.action.close && region.rect.contains(mouse) {
			return m, m.closeLightbox()
		}
		if region.action.openImage && region.rect.contains(mouse) {
			return m, m.openImageExternally(m.lightbox.target)
		}
	}
	return m, nil
}

func (m *AppModel) handleLightboxWheel(mouse tea.Mouse) {
	switch mouse.Button {
	case tea.MouseWheelUp:
		m.zoomLightbox(true)
	case tea.MouseWheelDown:
		m.zoomLightbox(false)
	}
}

// lightboxContent renders the dialog body and returns its width with the
// regions inside it.
func (m AppModel) lightboxContent() (string, int, []modalMouseRegion) {
	img := m.lightbox.image
	frame := modalStyle.GetHorizontalFrameSize()
	innerWidth := max(20, min(m.width-frame, max(40, img.columns+2)))
	size := ""
	if img.width > 0 && img.height > 0 {
		size = fmt.Sprintf(" (%d×%d)", img.width, img.height)
	}
	label := m.lightbox.target.label()
	if room := innerWidth - lipgloss.Width(size) - lipgloss.Width(m.modalCloseButton()) - 4; lipgloss.Width(label) > room && room > 1 {
		label = ansi.TruncateLeft(label, lipgloss.Width(label)-room+1, "…")
	}
	title, closeRegion := m.modalTitle(label+size, innerWidth)
	body := "  Loading image…"
	var regions []modalMouseRegion
	if img.ready {
		body = img.placeholder()
		top := strings.Count(title, "\n") + 1
		regions = append(regions, modalMouseRegion{
			rect:   mouseRect{left: 2, top: top, right: 2 + img.columns, bottom: top + img.rows},
			action: modalMouseAction{openImage: true},
		})
	}
	var hints []string
	if n := len(m.lightbox.siblings); n > 1 {
		group := fmt.Sprintf("image %d of %d", m.lightbox.index+1, n)
		if !m.lightbox.target.compare {
			group += " on the line"
		}
		hints = append(hints, group+" · M-o/←/→: browse")
	}
	if size != "" {
		hints = append(hints, fmt.Sprintf("%d%% · SPC/+: zoom in · BS/-: zoom out", m.lightboxPercent()))
	}
	if m.locationError != "" {
		body = lipgloss.Wrap(m.locationError, innerWidth, "")
	}
	prefix := title + "\n" + body + "\n\n"
	buttons, buttonRegions := layoutModalButtonRow([]modalButtonSpec{
		{rendered: m.renderModalButton("Open in viewer", "RET", true), action: modalMouseAction{openImage: true}},
	}, innerWidth, strings.Count(prefix, "\n"))
	guide := lipgloss.Wrap(footerStyle.Render(strings.Join(append(hints, "ESC: close"), " · ")), innerWidth, "")
	content := prefix + buttons + "\n" + guide
	regions = append(regions, buttonRegions...)
	regions = append(regions, closeRegion)
	return lipgloss.NewStyle().Width(innerWidth).Render(content), innerWidth + frame, regions
}
