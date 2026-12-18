package tui

import (
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v3/internal/config"
	"github.com/crittylabs/critty/v3/internal/remoteimage"
)

const restrictedMessage = "Restricted project.  Use critty trust in the project and reopen it."

type projectAccess struct {
	root    string
	trusted bool
	markers []string
}

// The initial model holds back AppModel.Init and all document processing
// until the reviewer has decided.  The review socket is already available.
func WithProjectTrust(app AppModel, dir string, filters config.MarkdownFilters) tea.Model {
	root, err := config.TrustRoot(dir, app.rootMarkers)
	var status config.TrustStatus
	if err == nil {
		status, err = config.ProjectTrust(root)
	}
	if err != nil || status == config.Unknown {
		p := newTrustPrompt(root, app.rootMarkers, filters)
		p.app, p.err = &app, err
		return p
	}
	app.setProjectAccess(root, status)
	return app
}

func (m *AppModel) setProjectAccess(root string, status config.TrustStatus) {
	m.access = &projectAccess{root: root, trusted: status == config.Trusted, markers: m.rootMarkers}
	if !m.access.trusted {
		m.markdownFilters = nil
		m.remoteImages = remoteimage.New(nil, 0)
	}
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
	if a == nil {
		return true
	}
	if !a.trusted || path == "" {
		return a.trusted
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
	return a.containsDirectory(path)
}

func (a *projectAccess) containsDirectory(path string) bool {
	if !within(a.root, path) {
		return false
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
	if len(m.tabs) == 0 {
		return m.allowsProjectPath("")
	}
	tab := m.tab()
	if tab.attachment != nil {
		if tab.attachment.Image != "" {
			return m.allowsProjectPath("")
		}
		return m.allowsProjectPath(tab.attachment.Source)
	}
	if tab.isDeleted || tab.path == overallCommentsPath {
		return m.allowsProjectPath("")
	}
	return m.allowsProjectPath(tab.path)
}
