package tui

import (
	"context"
	"errors"
	"image/color"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v4/internal/git"

	"github.com/crittylabs/critty/v4/internal/icons"
)

func (m AppModel) canToggleIgnored() bool {
	if !m.sidebarVisible() {
		return false
	}
	if m.browser != nil {
		return m.sidebarView == filesView || m.sidebarView == projectSearchView
	}
	return m.sidebarView == projectSearchView && m.search != nil && m.search.review != nil &&
		!m.search.review.index && m.search.review.revision == ""
}

func (m AppModel) ignoredFilesVisible() bool {
	if m.browser != nil {
		return m.browser.includeIgnored
	}
	return m.search != nil && m.search.includeIgnored
}

func (m AppModel) sidebarIgnoredButton() string {
	if !m.canToggleIgnored() {
		return ""
	}
	base := footerActionStyle.Padding(0)
	ld := lipgloss.LightDark(terminalIsDark)
	mark := m.icons.Glyph(icons.EyeOff, "hidden")
	ink := ld(lipgloss.Color("#646464"), lipgloss.Color("#A5A5A5"))
	if m.ignoredFilesVisible() {
		mark = m.icons.Glyph(icons.Eye, "shown ")
		ink = ld(lipgloss.Color("#246627"), lipgloss.Color("#82C899"))
	}
	label := "Ignored: "
	if ansi.StringWidth(label+mark)+4 > m.commentPanelWidth() {
		label = "Ignored:"
	}
	button := m.pill(base.GetBackground(), base.Render(label)+base.Foreground(ink).Render(mark))
	if ansi.StringWidth(button)+2 > m.commentPanelWidth() {
		return ""
	}
	return button
}

func ignoredFileColor() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#777E87"), lipgloss.Color("#838B95"))
}

func (m AppModel) ignoredFilePath(path string) bool {
	if m.browser != nil {
		return m.browser.ignoredPaths[path]
	}
	return m.search != nil && len(m.search.ignoredPaths) != 0 && m.search.ignoredPaths[m.sourcePath(path)]
}

func (b *fileBrowser) recordIgnoredPaths(dir string, status map[string]bool) {
	if len(status) == 0 {
		return
	}
	if b.ignoredPaths == nil {
		b.ignoredPaths = make(map[string]bool)
	}
	for name, ignored := range status {
		b.ignoredPaths[filepath.Join(dir, name)] = ignored
	}
}

type ignoredTabGroup struct {
	names []string
	files *browserRGFiles
}

type ignoredTabsLoaded struct {
	browser *fileBrowser
	status  map[string]bool
}

// Tabs opened from Search or via links may precede the lazy Files listing.
// Classify their names outside the UI loop, using a single check per directory.
func (m *AppModel) prepareIgnoredTabs() tea.Cmd {
	b := m.browser
	var groups map[string]*ignoredTabGroup
	for _, tab := range m.tabs {
		path := tab.path
		if tab.attachment != nil || !filepath.IsAbs(path) || !within(b.root.path, path) {
			continue
		}
		if _, known := b.ignoredPaths[path]; known || b.ignoredPending[path] {
			continue
		}
		dir := filepath.Dir(path)
		if listing := b.directories[dir]; listing != nil && listing.loading {
			continue
		}
		if groups == nil {
			groups = make(map[string]*ignoredTabGroup)
		}
		if b.ignoredPending == nil {
			b.ignoredPending = make(map[string]bool)
		}
		if groups[dir] == nil {
			groups[dir] = &ignoredTabGroup{files: b.rgFileList(path)}
		}
		groups[dir].names = append(groups[dir].names, filepath.Base(path))
		b.ignoredPending[path] = true
	}
	if len(groups) == 0 {
		return nil
	}
	return func() tea.Msg {
		status := make(map[string]bool)
		for dir, group := range groups {
			ignored := ignoredTabNames(dir, group)
			for _, name := range group.names {
				status[filepath.Join(dir, name)] = ignored[name]
			}
		}
		return ignoredTabsLoaded{browser: b, status: status}
	}
}

func ignoredTabNames(dir string, group *ignoredTabGroup) map[string]bool {
	files := group.files
	if files == nil || !files.independent {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ignored, err := git.IgnoredPathsIn(ctx, dir, group.names)
		if err == nil {
			return ignored
		}
		if !errors.Is(err, git.ErrNotWorktree) && !errors.Is(err, exec.ErrNotFound) {
			return nil
		}
	}
	if files != nil {
		if listed, ok := files.listedNames(dir); ok {
			ignored := make(map[string]bool, len(group.names))
			for _, name := range group.names {
				ignored[name] = !listed[name]
			}
			return ignored
		}
	}
	return nil
}

func (m *AppModel) finishIgnoredTabs(msg ignoredTabsLoaded) {
	if m.browser != msg.browser {
		return
	}
	b := m.browser
	if b.ignoredPaths == nil {
		b.ignoredPaths = make(map[string]bool)
	}
	changed := false
	for path, ignored := range msg.status {
		delete(b.ignoredPending, path)
		if _, known := b.ignoredPaths[path]; !known {
			b.ignoredPaths[path] = ignored
			changed = changed || ignored
		}
	}
	if changed {
		m.renderFileTree()
	}
}

func (m AppModel) sidebarBottom(footer string, border lipgloss.Border, line lipgloss.Style) string {
	button := m.sidebarIgnoredButton()
	if button == "" {
		return ""
	}
	width := m.commentPanelWidth() - 2 - ansi.StringWidth(button)
	if footer != "" && width >= 3 {
		footer = " " + ansi.Truncate(footer, width-2, "…") + " "
	} else {
		footer = ""
	}
	fill := max(0, width-ansi.StringWidth(footer))
	return line.Render(border.BottomLeft+strings.Repeat(border.Bottom, fill/2)+footer+strings.Repeat(border.Bottom, fill-fill/2)) +
		button + line.Render(border.BottomRight)
}

func (m *AppModel) ignoredButtonRect() mouseRect {
	button := m.sidebarIgnoredButton()
	if button == "" {
		return mouseRect{}
	}
	_, _, right, bottom := m.commentBounds()
	return mouseRect{left: right - ansi.StringWidth(button), right: right, top: bottom, bottom: bottom + 1}
}

func (m *AppModel) toggleIgnoredFiles() tea.Cmd {
	if !m.canToggleIgnored() {
		return nil
	}
	if m.browser == nil {
		return m.search.toggleMode("h")
	}
	browser := m.browser
	browser.includeIgnored = !browser.includeIgnored
	m.resetBrowserVisibility()
	if s := m.search; s != nil {
		s.includeIgnored = browser.includeIgnored
		if s.root != "" {
			if m.sidebarView == projectSearchView {
				return s.schedule()
			}
			s.stop()
			s.visibilityDirty = true
		}
	}
	return nil
}

// Rebuild directory listings lazily while retaining fold state and the
// selection whenever the selected path is still visible.
func (m *AppModel) resetBrowserVisibility() {
	browser, tree := m.browser, &m.fileTree
	root := browser.root.path
	selection := root
	if tree.cursor < len(tree.rows) {
		row := tree.rows[tree.cursor]
		if !row.up && !row.more && within(root, row.path) {
			selection = row.path
		}
	}
	for path := range browser.directories {
		tree.collapsed[path] = tree.collapsed[path]
	}
	browser.directories = make(map[string]*browserDirectory)
	if path := browser.explicitFile; path != "" && path != root && within(root, path) {
		child := browserNode(path, false)
		child.symlink = isSymlink(path)
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			child = browser.addDirectory(dir, child)
			if dir == root {
				break
			}
		}
		browser.root = child
	} else {
		browser.root = browser.addDirectory(root, nil)
	}
	browser.reveal, browser.restoringVisibility = selection, true
	browser.rgFiles = nil
	if browser.independent {
		browser.independentFiles = &browserRGFiles{root: browser.searchRoot, independent: true}
	}
	browser.pendingDir, browser.openPath, browser.stepPath, browser.step = "", "", "", 0
	m.folder = folderPreview{}
	m.syncBrowserTree()
}
