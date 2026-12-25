package tui

import (
	"context"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/mathrender"
	"github.com/crittylabs/critty/v4/internal/remoteimage"
	"github.com/crittylabs/critty/v4/internal/toolexec"
)

const restrictedMessage = "Restricted project.  Press M-T to change project trust."
const previewBoundaryMessage = "Image or document is outside the current project."

type projectAccess struct {
	root    string
	trusted bool
	git     bool
	markers []string
	remote  *remoteimage.Client
	ctx     context.Context
	cancel  context.CancelFunc
}

func WithProjectTrust(app AppModel, dir string, filters config.MarkdownFilters) tea.Model {
	return withProjectTrust(app, dir, filters, false, false)
}

// WithReviewProjectTrust lets an agent-launched review start restricted while
// its trust is undecided. The reviewer can change it from the review header.
func WithReviewProjectTrust(app AppModel, dir string, filters config.MarkdownFilters) tea.Model {
	return withProjectTrust(app, dir, filters, false, config.InvokedByAgent())
}

// WithRequiredProjectTrust opens the viewer only after its project is trusted.
func WithRequiredProjectTrust(app AppModel, dir string, filters config.MarkdownFilters) tea.Model {
	return withProjectTrust(app, dir, filters, true, false)
}

func withProjectTrust(app AppModel, dir string, filters config.MarkdownFilters, requireTrust, deferUnknown bool) tea.Model {
	app.trustFilters = filters
	root, err := config.TrustRoot(dir, app.rootMarkers)
	var decision config.TrustDecision
	if err == nil && deferUnknown {
		decision, err = config.LookupProjectTrust(root)
	} else if err == nil {
		decision, err = config.InteractiveProjectTrust(root)
	}
	if err != nil || decision.Status == config.Unknown && !deferUnknown || requireTrust && decision.Status != config.Trusted {
		p := newTrustPrompt(root, app.rootMarkers, filters)
		p.app, p.err = &app, err
		p.offerAgent = decision.OfferAgent
		p.requireTrust = requireTrust
		return p
	}
	app.setProjectAccess(root, decision.Status)
	return app
}

func (m *AppModel) setProjectAccess(root string, status config.TrustStatus) {
	if m.access != nil {
		m.access.cancel()
		m.remoteImages = m.access.remote
	}
	ctx, cancel := context.WithCancel(m.backgroundContext())
	project, _ := config.LocateProject(root, m.rootMarkers)
	m.access = &projectAccess{root: root, trusted: status == config.Trusted, markers: m.rootMarkers, git: project.Git,
		remote: m.remoteImages, ctx: ctx, cancel: cancel}
	if m.access.trusted {
		m.math = mathrender.New(m.mathRaTeX)
	} else {
		m.math = mathrender.NewRestricted(m.mathRaTeX, root)
		m.remoteImages = remoteimage.New(nil, 0)
	}
}

func (m *AppModel) previewContext() context.Context {
	if m.access == nil {
		return m.backgroundContext()
	}
	if !m.access.trusted {
		return toolexec.Restrict(m.access.ctx, m.access.root)
	}
	return m.access.ctx
}

// Keep the review and its annotations in place.  Only derived content and
// jobs that depended on the previous decision need to be replaced.
func (m *AppModel) changeProjectTrust(status config.TrustStatus) tea.Cmd {
	review := m.reviewModel()
	review.setProjectAccess(review.access.root, status)
	var cmds []tea.Cmd
	for _, view := range []*AppModel{m, m.comparison.review, m.folder.pane} {
		if view == nil {
			continue
		}
		view.access, view.remoteImages, view.math = review.access, review.remoteImages, review.math
		cmds = append(cmds, view.resetProjectPreviews())
	}
	m.locationError = ""
	m.recalculateLayout()
	if len(m.tabs) > 0 && m.tab().state != nil {
		m.rebuildContent()
		m.updateCommentSidebar()
		m.scrollToCursor()
	}
	return tea.Batch(cmds...)
}

func (m *AppModel) resetProjectPreviews() tea.Cmd {
	m.linkRequest++
	m.pendingImageLink = nil
	m.markdownFilterPending = false
	m.markdownFilterCache, m.markdownFilterTests = nil, nil
	m.applicationTests = nil
	if !m.access.trusted && m.source != nil {
		source := *m.source
		source.TextconvDrivers = nil
		m.source = &source
		m.commitRequest = nil
		if m.reload.busy {
			m.reload.request++
			m.reload.busy, m.reload.pending = false, true
		}
	}
	var deleted imageDeletions
	reset := func(t *FileTab) {
		if t.markdownProjection != nil {
			t.cursorLine = t.markdownOrigin(t.cursorLine).source
			t.doc = t.originalMarkdownDocument()
			t.markdown, t.markdownProjection = nil, nil
			t.markdownLineOverride = lineRef{}
		}
		t.markdownFilterState = nil
		for i := range t.markdownImages {
			deleted.drop(&t.markdownImages[i].previewSide)
		}
		t.markdownImages, t.markdownImagesPending, t.previewBlocked = nil, false, false
	}
	for i := range m.tabs {
		reset(&m.tabs[i])
	}
	reset(&m.story.tab)
	for _, history := range [][]viewVisit{m.browsing.back, m.browsing.forward} {
		for i := range history {
			reset(&history[i].tab)
		}
	}
	return tea.Batch(m.images.delete(&deleted), m.releaseCommentImages())
}

// Check physical destinations as well as the opening project.  Browsers
// can cross a project boundary without changing the process directory.
func (m *AppModel) allowsProjectPath(path string) bool {
	if path != "" {
		path = m.sourcePath(path)
	}
	return m.access.allows(path)
}

func (a *projectAccess) allows(path string) bool {
	return a == nil || a.trusted && a.contains(path)
}

func (a *projectAccess) contains(path string) bool {
	return a.containsPath(path, true)
}

func (a *projectAccess) containsPath(path string, checkTrackedDirectory bool) bool {
	if a == nil {
		return true
	}
	if a.root == "" || path == "" {
		return a.root != ""
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		path = filepath.Dir(path)
	}
	return a.containsDirectory(path, checkTrackedDirectory)
}

func (a *projectAccess) containsDirectory(path string, checkTrackedDirectory bool) bool {
	if !within(a.root, path) {
		return false
	}
	if checkTrackedDirectory && a.git && path != a.root {
		project, err := config.LocateProject(path, a.markers)
		if err != nil || project.Independent {
			return false
		}
	}
	for path != a.root {
		if _, project := browserProject(path, a.markers); project {
			return false
		}
		path = filepath.Dir(path)
	}
	return true
}

func (m *AppModel) allowsCurrentDocument() bool {
	return m.access.allows("") && m.allowsPreviewDocument()
}

func (m *AppModel) allowsPreviewDocument() bool {
	return m.access.containsPath(m.previewDocumentPath(), len(m.tabs) == 0 || m.tab().attachment == nil)
}

func (m *AppModel) previewDocumentPath() string {
	if len(m.tabs) == 0 {
		return ""
	}
	tab := m.tab()
	path := tab.path
	if tab.attachment != nil {
		if tab.attachment.Source == "" || tab.attachment.Image != "" {
			return ""
		}
		return filepath.Dir(m.sourcePath(tab.attachment.Source))
	}
	if tab.isDeleted || path == overallCommentsPath {
		return ""
	}
	if path != "" {
		path = m.sourcePath(path)
	}
	return path
}

// An explicitly attached document can refer to images in its own project.
// Keep the review's scope for sources in its scratch directories.
func (m AppModel) attachmentImageProject(dir string) *projectAccess {
	if dir == "" || m.access.containsPath(dir, false) {
		return nil
	}
	project := &projectAccess{ctx: m.access.ctx, markers: m.rootMarkers}
	root, err := config.TrustRoot(dir, m.rootMarkers)
	if err != nil {
		return project
	}
	project.root = root
	if status, err := config.ProjectTrust(root); err == nil && status == config.Trusted {
		project.trusted = true
		project.remote = m.access.remote
	}
	return project
}

func (m AppModel) imageProjectView(project *projectAccess) AppModel {
	if project != nil {
		m.access, m.remoteImages = project, project.remote
	}
	return m
}

// Git blobs and supplied images do not follow working tree links.
func (m *AppModel) allowsPreviewFile(path string, before bool) bool {
	if m.access == nil {
		return true
	}
	if _, attached := m.attachments[path]; attached {
		return m.access.contains("")
	}
	source := m.imageFileSource(path)
	if filepath.IsLocal(path) && (before || source.Scope == "staged" || source.Scope == "range") {
		return m.access.contains("")
	}
	return m.allowsLocalImage(path)
}

func (m *AppModel) allowsLocalImage(path string) bool {
	if m.access == nil {
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	return m.access.containsPath(abs, false) || m.isSessionAttachment(abs)
}

// Session attachments belong to the review even when its current document
// is outside the project boundary. Resolve both paths to reject escaping links.
func (m *AppModel) isSessionAttachment(path string) bool {
	if path == "" || m.session == nil || m.session.Dir == "" {
		return false
	}
	dir, err := filepath.EvalSymlinks(m.session.Dir)
	if err != nil {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(abs)
	return err == nil && within(filepath.Join(dir, "attachments"), real)
}

func (m *AppModel) allowsImageDocument(path string) bool {
	_, attached := m.attachments[path]
	return attached || m.isSessionAttachment(path) || m.allowsPreviewDocument()
}

func (m *AppModel) imageTargetProblem(target imageTarget) string {
	if target.project != nil {
		view := m.imageProjectView(target.project)
		m = &view
	}
	path := target.path
	if target.url != "" {
		path = ""
	}
	if !target.story && !m.allowsImageDocument(path) {
		return previewBoundaryMessage
	}
	if target.url != "" {
		if !m.access.allows("") {
			return restrictedMessage
		}
	} else if !m.allowsPreviewFile(target.path, target.before) {
		return previewBoundaryMessage
	}
	return ""
}
