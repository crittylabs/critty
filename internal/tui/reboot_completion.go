package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/form"
)

type executableCompletionSource struct {
	location string
	commands bool
}

type rebootCompletionRequest struct {
	source executableCompletionSource
	accept completionKey
}

type rebootCompletionMsg struct {
	dialog  *rebootDialog
	request *rebootCompletionRequest
	entries []completionItem
}

func executableSource(token completionToken) (executableCompletionSource, error) {
	if token.dir == "" {
		return executableCompletionSource{location: os.Getenv("PATH"), commands: true}, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return executableCompletionSource{}, err
	}
	dir, err := workspacePath(cwd, token.dir)
	return executableCompletionSource{location: dir}, err
}

func readExecutableDir(dir string, directories bool) []completionItem {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var items []completionItem
	for _, entry := range entries {
		if strings.ContainsAny(entry.Name(), "\r\n\t") {
			continue
		}
		info, err := entry.Info()
		if entry.Type()&os.ModeSymlink != 0 {
			info, err = os.Stat(filepath.Join(dir, entry.Name()))
		}
		if err != nil {
			continue
		}
		if info.IsDir() && directories || info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			items = append(items, completionItem{name: entry.Name(), dir: info.IsDir()})
		}
	}
	return items
}

func (source executableCompletionSource) read() []completionItem {
	if !source.commands {
		return readExecutableDir(source.location, true)
	}
	var items []completionItem
	seen := make(map[string]bool)
	for _, dir := range filepath.SplitList(source.location) {
		// Go's executable lookup rejects commands found through a relative
		// PATH entry. A relative file can still be entered with ./ explicitly.
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, item := range readExecutableDir(dir, false) {
			if !seen[item.name] {
				seen[item.name] = true
				items = append(items, item)
			}
		}
	}
	slices.SortFunc(items, func(a, b completionItem) int { return strings.Compare(a.name, b.name) })
	return items
}

func (d *rebootDialog) completionKey() completionKey {
	return completionKey{line: d.input.Value(), column: d.input.Position(), kind: form.InputFile}
}

// Listing PATH and filesystem directories can touch slow disks. Do the
// first listing in a command; filter the cached names on the UI loop.
func (d *rebootDialog) refreshCompletion(complete bool) tea.Cmd {
	c := &d.completion
	if d.focus != rebootInputFocus || d.input.hasSelection() || !complete && d.input.Value() == "" {
		c.items, d.completionRequest = nil, nil
		c.key = completionKey{}
		return nil
	}
	key := d.completionKey()
	token := findPathCompletionToken([]rune(key.line), key.column)
	source, err := executableSource(token)
	if err != nil {
		c.items, d.completionRequest = nil, nil
		return nil
	}
	if complete && c.dismissed {
		c.key, c.dismissed = completionKey{}, false
	}
	if d.completionLoaded && d.completionSource == source {
		// A cached listing supersedes any request for another directory.
		d.completionRequest = nil
		c.refresh(key, func(token completionToken) []completionItem {
			return filterCompletionItems(d.completionEntries, token.query)
		})
		if complete && len(c.items) == 1 {
			return d.acceptCompletion()
		}
		return nil
	}
	c.items, c.selected = nil, -1
	if request := d.completionRequest; request != nil && request.source == source {
		if complete {
			request.accept = key
		}
		return nil
	}
	request := &rebootCompletionRequest{source: source}
	if complete {
		request.accept = key
	}
	d.completionRequest = request
	return func() tea.Msg {
		return rebootCompletionMsg{dialog: d, request: request, entries: source.read()}
	}
}

func (menu *exitMenuState) finishRebootCompletion(msg rebootCompletionMsg) tea.Cmd {
	if menu == nil || menu.reboot != msg.dialog || msg.dialog.completionRequest != msg.request {
		return nil
	}
	d := msg.dialog
	d.completionRequest = nil
	d.completionSource, d.completionEntries, d.completionLoaded = msg.request.source, msg.entries, true
	d.completion.key = completionKey{}
	return d.refreshCompletion(msg.request.accept == d.completionKey())
}

func (d *rebootDialog) acceptCompletion() tea.Cmd {
	c := &d.completion
	item := c.items[max(0, c.selected)]
	line := []rune(c.key.line)
	end := pathCompletionEnd(line, c.key.column, item.dir)
	label := item.label()
	d.input.replace(string(line[:c.token.queryStart]) + label + string(line[end:]))
	d.input.SetCursor(c.token.queryStart + len([]rune(label)))
	d.problem = ""
	if item.dir {
		return d.refreshCompletion(false)
	}
	c.dismissedRaw = string([]rune(d.input.Value())[:d.input.Position()])
	c.dismissed, c.items, c.selected = true, nil, -1
	return nil
}

func (d *rebootDialog) completionLayout(regions []modalMouseRegion, width, height int) (string, mouseRect, int) {
	c := &d.completion
	if !c.active() || width < 5 || d.focus != rebootInputFocus {
		return "", mouseRect{}, 0
	}
	for _, region := range regions {
		if !region.action.lineInput {
			continue
		}
		x, _ := lineEditorColumns(rebootInputPrompt, region.rect)
		y := region.rect.top
		bottom, buttonLeft := height, width
		for _, button := range regions {
			if button.button && button.rect.top > y {
				bottom = min(bottom, button.rect.top)
				buttonLeft = min(buttonLeft, button.rect.left)
			}
		}
		rows := min(completionMenuRows, max(y, bottom-y-1)-2)
		menuWidth := width
		if room := buttonLeft - x; room >= 12 && height-y-3 > 0 {
			bottom, menuWidth = height, room
			rows = min(completionMenuRows, height-y-3)
		}
		if rows < 1 {
			break
		}
		offset := max(c.offset, c.selected-rows+1)
		menu := renderCompletionMenuRows(c.items, c.selected, offset, menuWidth, rows)
		menu, rect := placeCompletionMenu(menu, x, y, width, bottom)
		return menu, rect, offset
	}
	return "", mouseRect{}, 0
}
