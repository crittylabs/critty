package tui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func symlinkTargetStyle() lipgloss.Style {
	background := lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#F7DFAC"), lipgloss.Color("#61491E"))
	return lipgloss.NewStyle().Background(background)
}

func (t *FileTab) inlineDiffCommonStyle(before bool) lipgloss.Style {
	if t.symlinkSide(before) {
		return symlinkTargetStyle()
	}
	return diffCommonTextBg
}

func (m *AppModel) symlinkDestination(t *FileTab, ref lineRef) string {
	before := ref.side == "old"
	if !t.symlinkSide(before) || t.doc == nil {
		return ""
	}
	path, target := t.path, t.doc.Content
	if !before && t.doc.Known != nil {
		return ""
	}
	if before {
		diff := t.displayDiff()
		if diff == nil {
			return ""
		}
		target = diff.OldLinkTarget
		if t.oldPath != "" {
			path = t.oldPath
		}
	}
	if target == "" || strings.ContainsRune(target, 0) {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Dir(m.sourcePath(path)) + string(filepath.Separator) + target
	}
	u := url.URL{Scheme: "critty", Host: "symlink", RawQuery: url.Values{"path": {target}}.Encode()}
	return u.String()
}

func symlinkDestinationPath(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "critty" || u.Host != "symlink" {
		return "", false
	}
	path := u.Query().Get("path")
	return path, filepath.IsAbs(path) && !strings.ContainsRune(path, 0)
}

// Following a link is an explicit navigation action. An external project
// gets its own viewer and trust prompt, as with ordinary document links.
func (m *AppModel) followSymlinkDestination(path string) tea.Cmd {
	info, err := os.Stat(path)
	if err != nil && !isSymlink(path) {
		return m.reportLocationError("Symbolic link target does not exist or cannot be opened.")
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else {
		path = filepath.Clean(path)
	}
	accessPath := path
	if info == nil {
		// A dangling target may itself be an inspectable symbolic link.
		accessPath = filepath.Dir(path)
	}
	if m.outsideProject(accessPath) || !m.access.contains(accessPath) {
		return m.askChildViewer(filepath.Base(path), path, 0, false)
	}
	if info != nil && info.IsDir() {
		if cmd, ok := m.followDirectory(path, path); ok {
			return cmd
		}
	}
	if m.readOnly || m.treeReview() && m.treeReviewContains(path) {
		return m.followViewTarget(path, "", false)
	}
	if m.focusSource(sourceLocation{path: path}) {
		return nil
	}
	return m.askChildViewer(filepath.Base(path), path, 0, true)
}
