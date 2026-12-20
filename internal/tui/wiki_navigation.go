package tui

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/document"
)

type wikiLinkResolvedMsg struct {
	request  uint64
	folder   *AppModel
	tab      string
	path     string
	fragment string
	story    bool
	diskLine int
	choices  []wikiFile
	err      error
}

func (m *AppModel) followWikiLink(link wikiLink, story bool) tea.Cmd {
	return m.followWikiLinkFrom(link, story, nil)
}

func (m *AppModel) followWikiLinkFrom(link wikiLink, story bool, folder *AppModel) tea.Cmd {
	var tab *FileTab
	if folder != nil {
		tab = folder.tab()
	} else {
		tab = m.tab()
	}
	origin := tab.path
	if story {
		origin = m.story.document.Source
	} else if tab.attachment != nil {
		origin = tab.attachment.Source
	}
	if link.path == "" {
		if story {
			line, ok := wikiFragmentLine(&m.story.tab, link.fragment)
			if ok && m.focusStoryLine(line) {
				return nil
			}
			return m.reportLocationError("Wiki link target not found: #" + link.fragment)
		}
		path := m.sourcePath(tab.path)
		if m.readOnly {
			return m.followViewTarget(path, link.fragment, true)
		}
		return m.finishWikiLink(wikiLinkResolvedMsg{request: m.browsing.request, tab: tab.path, path: path, fragment: link.fragment})
	}
	if origin == "" {
		return m.reportLocationError("Wiki link has no source file: " + link.path)
	}
	m.browsing.request++
	msg := wikiLinkResolvedMsg{request: m.browsing.request, folder: folder, tab: tab.path, fragment: link.fragment, story: story}
	origin = physicalFile(m.sourcePath(origin))
	readOnly := m.readOnly
	return func() tea.Msg {
		msg.choices, msg.err = resolveWikiPath(origin, link.path)
		if len(msg.choices) == 1 {
			msg.path = msg.choices[0].path
			msg.choices = nil
			if !readOnly {
				msg.findDiskAnchor()
			}
		}
		return msg
	}
}

func (msg *wikiLinkResolvedMsg) findDiskAnchor() {
	if msg.fragment != "" {
		if data, err := os.ReadFile(msg.path); err == nil {
			target := FileTab{path: msg.path, doc: document.FromContent(msg.path, data)}
			msg.diskLine, _ = wikiFragmentLine(&target, msg.fragment)
		}
	}
}

func (m *AppModel) finishWikiLink(msg wikiLinkResolvedMsg) tea.Cmd {
	if msg.request != m.browsing.request || msg.folder != nil && msg.folder != m.folder.pane ||
		msg.folder == nil && (len(m.tabs) == 0 || msg.tab != m.tab().path) {
		return nil
	}
	if msg.err != nil {
		return m.reportLocationError(msg.err.Error())
	}
	if len(msg.choices) > 1 {
		menu := referenceMenu{title: "Choose a note", wiki: &msg}
		for _, file := range msg.choices {
			menu.rows = append(menu.rows, referenceChoice{destination: headerLabel(file.relative)})
		}
		cmd, _ := m.openDestinationList(menu)
		return cmd
	}
	if msg.fragment == "" {
		if cmd, ok := m.openOutsideImage(imageTarget{path: msg.path}); ok {
			return cmd
		}
	}
	if m.outsideProject(msg.path) {
		if text, err := (&FileTab{path: msg.path, syntax: m.syntax}).readableOnDisk(); err != nil || !text {
			cmd, _ := m.followLink((&url.URL{Path: msg.path}).String())
			return cmd
		}
		msg.findDiskAnchor()
		return m.askChildViewer(filepath.Base(msg.path), msg.path, msg.diskLine, false)
	}
	if m.readOnly {
		return m.followViewTarget(msg.path, msg.fragment, true)
	}
	if msg.story && m.sourcePath(m.story.document.Source) == msg.path && msg.fragment != "" {
		return m.followWikiLink(wikiLink{fragment: msg.fragment}, true)
	}
	if msg.fragment == "" {
		cmd, _ := m.followLink((&url.URL{Path: msg.path}).String())
		return cmd
	}
	for i := range m.tabs {
		tab := &m.tabs[i]
		if !tab.outsideChanges && m.tabMatchesSourcePath(tab, msg.path) {
			if line, ok := wikiFragmentLine(tab, msg.fragment); ok {
				m.sourceJump = sourceJumpHighlight{}
				m.focusSourceRef(i, lineRef{line: line}, jumpToSection)
				return nil
			}
			if tab.doc != nil && tab.doc.Known == nil {
				return m.reportLocationError("Wiki link target not found: #" + msg.fragment)
			}
		}
	}
	if msg.diskLine > 0 {
		return m.navigateSource(sourceLocation{path: msg.path, line: msg.diskLine})
	}
	return m.reportLocationError("Wiki link target not found: #" + msg.fragment)
}

func (m *AppModel) chooseWikiFile(msg wikiLinkResolvedMsg, index int) tea.Cmd {
	msg.path = msg.choices[index].path
	msg.choices = nil
	if m.readOnly || msg.fragment == "" {
		return m.finishWikiLink(msg)
	}
	return func() tea.Msg {
		msg.findDiskAnchor()
		return msg
	}
}

func wikiVaultRoot(dir string) string {
	for {
		if info, err := os.Stat(filepath.Join(dir, ".obsidian")); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

type wikiFile struct{ path, relative string }

func resolveWikiPath(origin, target string) ([]wikiFile, error) {
	dir := filepath.Dir(origin)
	vault := wikiVaultRoot(dir)
	local := strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../")
	rooted := strings.HasPrefix(target, "/")
	if strings.Contains(target, "\\") || rooted && vault == "" {
		return nil, fmt.Errorf("Invalid Wiki link path: %s", target)
	}
	path := filepath.FromSlash(strings.TrimPrefix(target, "/"))
	if filepath.VolumeName(path) != "" || !local && !filepath.IsLocal(path) {
		return nil, fmt.Errorf("Invalid Wiki link path: %s", target)
	}
	names := []string{path}
	if !strings.EqualFold(filepath.Ext(path), ".md") {
		if filepath.Ext(path) == "" {
			names = []string{path + ".md", path}
		} else {
			names = append(names, path+".md")
		}
	}
	folders := []string{dir}
	if vault != "" && !local && (rooted || strings.Contains(target, "/")) {
		folders = []string{vault}
		if !rooted && dir != vault {
			folders = append(folders, dir)
		}
	}
	for _, folder := range folders {
		for _, name := range names {
			candidate := filepath.Join(folder, name)
			if wikiFileInVault(candidate, vault) {
				return []wikiFile{{path: candidate}}, nil
			}
		}
	}
	if vault != "" && !local && !rooted {
		matches, err := findWikiSuffix(vault, names)
		if err != nil {
			return nil, fmt.Errorf("Cannot find Wiki link %s: %w", target, err)
		}
		if len(matches) != 0 {
			return matches, nil
		}
	}
	return nil, fmt.Errorf("Wiki link target not found: %s", target)
}

func wikiFileInVault(path, vault string) bool {
	if !regularFile(path) {
		return false
	}
	if vault == "" {
		return true
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	realVault, err := filepath.EvalSymlinks(vault)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(realVault, realPath)
	return err == nil && filepath.IsLocal(relative)
}

func findWikiSuffix(vault string, names []string) ([]wikiFile, error) {
	matches := make([][]wikiFile, len(names))
	err := filepath.WalkDir(vault, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != vault && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		relative, err := filepath.Rel(vault, path)
		if err != nil {
			return err
		}
		for i, name := range names {
			if wikiPathHasSuffix(relative, name) && wikiFileInVault(path, vault) {
				matches[i] = append(matches[i], wikiFile{path: path, relative: filepath.ToSlash(relative)})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, paths := range matches {
		if len(paths) > 0 {
			return paths, nil
		}
	}
	return nil, nil
}

func wikiPathHasSuffix(path, suffix string) bool {
	// Compare components so Short/Note does not match AnotherShort/Note.
	for strings.EqualFold(filepath.Base(path), filepath.Base(suffix)) {
		suffix = filepath.Dir(suffix)
		if suffix == "." {
			return true
		}
		path = filepath.Dir(path)
		if path == "." {
			break
		}
	}
	return false
}

func wikiFragmentLine(tab *FileTab, fragment string) (int, bool) {
	if fragment == "" {
		return 0, true
	}
	tab.ensureHighlightCache()
	tab.ensureMarkdownCache()
	if tab.markdown == nil {
		return 0, false
	}
	return tab.markdown.after.wikiFragmentLine(fragment)
}

func (source *markdownSource) wikiFragmentLine(fragment string) (int, bool) {
	if id, block := strings.CutPrefix(fragment, "^"); block {
		for i, line := range source.lines {
			if line.wikiBlock != "" && line.wikiBlock == id {
				return i + 1, true
			}
		}
		return 0, false
	}
	names := strings.Split(fragment, "#")
	for i, name := range names {
		names[i] = strings.Join(strings.Fields(name), " ")
	}
	var parents []outlineHeading
	for _, symbol := range source.headings {
		heading := symbol.outlineHeading
		for len(parents) > 0 && parents[len(parents)-1].level >= heading.level {
			parents = parents[:len(parents)-1]
		}
		parents = append(parents, heading)
		if len(parents) >= len(names) && slices.EqualFunc(parents[len(parents)-len(names):], names, func(heading outlineHeading, name string) bool {
			return strings.EqualFold(heading.label, name)
		}) {
			return heading.line, true
		}
	}
	return 0, false
}
