package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	tea "charm.land/bubbletea/v2"
)

// physicalFile returns the file a symbolic link names, so that links written
// in a linked document resolve from where the document really is.
func physicalFile(path string) string {
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if target, err := filepath.EvalSymlinks(path); err == nil {
			return target
		}
	}
	return path
}

// projectDirectory is the root of the files this review or viewer covers.
func (m *AppModel) projectDirectory() string {
	switch {
	case m.treeReview():
		return m.browser.root.path
	case m.browser != nil:
		return m.browser.projectRoot
	case m.access != nil && m.access.root != "":
		return m.access.root
	case m.session != nil:
		return m.session.Meta.WorkingDirectory()
	}
	return ""
}

// outsideProject reports whether an existing path lies outside the project.
// Both sides are compared by their physical locations.
func (m *AppModel) outsideProject(path string) bool {
	root := m.projectDirectory()
	if root == "" {
		return false
	}
	physical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return !within(root, physical)
}

// childViewerRequest is the link the Open in a viewer dialog asks about.
type childViewerRequest struct {
	link        string // as written in the document
	root        string // the directory the viewer will be rooted at
	outsideTree bool
}

// askChildViewer offers to show a target outside the project or review tree
// in a separate viewer.
func (m *AppModel) askChildViewer(link, path string, line int, outsideTree bool) tea.Cmd {
	root := path
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		root, _ = FindFileBrowserRoot(path, false, m.rootMarkers)
	}
	home, _ := os.UserHomeDir()
	root, _ = abbreviateHome(root, home)
	m.locationError = ""
	m.pendingLocation = sourceLocation{path: path, line: line}
	m.childViewer = childViewerRequest{link: link, root: root, outsideTree: outsideTree}
	m.modal, m.modalFocus = openViewerModal, 0
	return nil
}

// An explicit request to open a live image can cross a project boundary in
// its own viewer, where the destination project makes its own trust decision.
func (m *AppModel) openOutsideImage(target imageTarget) (tea.Cmd, bool) {
	view := m.imageProjectView(target.project)
	if target.url != "" || target.before || !imagePath(target.path) || view.allowsPreviewFile(target.path, false) {
		return nil, false
	}
	path, err := filepath.EvalSymlinks(m.sourcePath(target.path))
	if err != nil || !regularFile(path) {
		return nil, false
	}
	return m.openChildViewer(path, 0, true), true
}

// openChildViewer starts the viewer, which takes over the terminal and
// returns here when it closes.
func (m *AppModel) openChildViewer(path string, line int, requireTrust bool) tea.Cmd {
	m.locationError = ""
	return func() tea.Msg {
		exe, err := os.Executable()
		if err != nil {
			return sourceEditorReadyMsg{err: err}
		}
		args := []string{"view"}
		if requireTrust {
			args = append(args, "--require-trust")
		}
		if line > 0 {
			args = append(args, "+"+strconv.Itoa(line))
		}
		cmd := exec.Command(exe, append(args, path)...)
		// The child draws in this terminal instead of asking a launcher for
		// a pane or window.
		cmd.Env = append(os.Environ(), "CRITTY_VIEW_CHILD=1")
		return sourceEditorReadyMsg{cmd: cmd}
	}
}
