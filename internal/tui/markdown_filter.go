package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v3/internal/config"
	"github.com/crittylabs/critty/v3/internal/document"
)

const (
	maxFilterFences        = 32
	maxFilterInput         = 64 << 10
	maxFilterOutput        = 256 << 10
	markdownFilterInterval = 5 * time.Second
)

var markdownFilterInput = regexp.MustCompile(`\{input(\.[A-Za-z0-9_-]+)?\}`)

type markdownFilterFence struct {
	line     int
	closing  int
	language string
	body     string
}

type markdownFilterState struct {
	source      *document.Document
	split       int
	fences      []markdownFilterFence
	projection  *markdownFilterProjection
	raw         map[int]string
	frontmatter bool
	eligible    bool
	refresh     bool
}

type markdownFiltersLoaded struct {
	state    *markdownFilterState
	output   map[int]string
	eligible bool
}

type markdownFilterTick struct{}

type markdownFilterTestKey struct {
	root string
	name string
}

// Filter jobs run one at a time, so the viewer can share results across tabs.
type markdownFilterTests map[markdownFilterTestKey]bool

func (m *AppModel) markdownFilterView() *AppModel {
	if m.folder.pane != nil {
		if m.folder.note != nil {
			return m.folder.pane
		}
		return nil
	}
	if len(m.tabs) > 0 {
		return m
	}
	return nil
}

func (m *AppModel) refreshMarkdownFilters() {
	if view := m.markdownFilterView(); view != nil && view.tab().markdownFilterState != nil {
		view.tab().markdownFilterState.refresh = true
	}
}

func (m *AppModel) scheduleMarkdownFilterWatch() tea.Cmd {
	view := m.markdownFilterView()
	if !m.reload.watch || m.markdownFilterTimer || m.markdownFilterPending || view == nil {
		return nil
	}
	state := view.tab().markdownFilterState
	if state == nil || !state.eligible || state.refresh {
		return nil
	}
	m.markdownFilterTimer = true
	return tea.Tick(markdownFilterInterval, func(time.Time) tea.Msg { return markdownFilterTick{} })
}

func (m *AppModel) prepareMarkdownFilters() tea.Cmd {
	if !m.readOnly || len(m.markdownFilters) == 0 || m.markdownFilterPending ||
		m.reload.busy || m.reloadBlocked() || m.projectSearchFocused() {
		return nil
	}
	view := m.markdownFilterView()
	if view == nil || view != m && view.reloadBlocked() {
		return nil
	}
	tab := view.tab()
	livePrimary := tab.path == m.filePath && tab.attachment == nil && m.documentSnapshot == nil
	if (!tab.viewDocument && !livePrimary) || !tab.isMarkdown || tab.doc == nil || tab.viewPage != nil {
		return nil
	}
	if tab.markdownFilterState == nil {
		tab.ensureMarkdownCache()
		lines := tab.markdown.after.lines
		if tab.markdownBreak > 0 {
			lines = lines[:tab.markdownBreak]
		}
		state := &markdownFilterState{source: tab.doc, split: tab.markdownBreak, refresh: true,
			frontmatter: len(lines) > 0 && lines[0].frontmatter}
		for i, line := range lines {
			if line.filterLanguage != "" && len(line.copyCode) <= maxFilterInput {
				state.fences = append(state.fences, markdownFilterFence{
					line: i + 1, closing: line.filterClosing, language: line.filterLanguage, body: line.copyCode,
				})
			}
		}
		tab.markdownFilterState = state
	}
	state := tab.markdownFilterState
	if !state.refresh || len(state.fences) == 0 {
		return nil
	}
	state.refresh = false
	doc, fences := state.source, state.fences
	if view != m {
		// The rendered document also contains the generated directory index.
		doc = m.folder.note
	}
	ctx, rules, path := m.revisionContext(), m.markdownFilters, tab.path
	if m.markdownFilterTests == nil {
		m.markdownFilterTests = make(markdownFilterTests)
	}
	tests := m.markdownFilterTests
	m.markdownFilterPending = true
	return func() tea.Msg {
		root, relative, filters := rules.ForFile(path)
		result := markdownFiltersLoaded{state: state}
		if len(filters) > 0 && filterDocumentMatches(root, relative, doc.Content) {
			result.output, result.eligible = runMarkdownFilters(ctx, root, relative, filters, fences, tests)
		}
		return result
	}
}

// Confirm that the loaded bytes also came from a file reachable inside the
// trusted root. A link retargeted during a viewer read must not lend its path
// to content loaded from outside that root.
func filterDocumentMatches(root, relative, content string) bool {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return false
	}
	defer dir.Close()
	info, err := dir.Stat(relative)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(content)) {
		return false
	}
	f, err := dir.Open(relative)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(len(content))+1))
	return err == nil && string(data) == content
}

func runMarkdownFilters(ctx context.Context, root, relative string, filters map[string][]config.MarkdownFilter, fences []markdownFilterFence, tests markdownFilterTests) (map[int]string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output := make(map[int]string)
	remaining, count := maxFilterOutput, 0
	for _, fence := range fences {
		if count == maxFilterFences || remaining == 0 || ctx.Err() != nil {
			break
		}
		attempted := false
		for _, filter := range filters[fence.language] {
			if ctx.Err() != nil {
				break
			}
			if !tests.enabled(ctx, root, filter) {
				continue
			}
			attempted = true
			result, size, ok := runMarkdownFilter(ctx, root, relative, filter.Filter, fence.body, remaining)
			if ok {
				output[fence.line] = strings.TrimRight(result, "\r\n")
				remaining -= size
				break
			}
		}
		if attempted {
			count++
		}
	}
	return output, count > 0
}

func (tests markdownFilterTests) enabled(ctx context.Context, root string, filter config.MarkdownFilter) bool {
	if len(filter.Test) == 0 {
		return true
	}
	key := markdownFilterTestKey{root: root, name: filter.Name}
	if enabled, known := tests[key]; known {
		return enabled
	}
	testCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(testCtx, filter.Test[0], filter.Test[1:]...)
	cmd.Dir = root
	enabled := cmd.Run() == nil
	tests[key] = enabled
	return enabled
}

type filterOutput struct {
	bytes.Buffer
	limit int
}

func (out *filterOutput) Write(data []byte) (int, error) {
	if len(data) > out.limit-out.Len() {
		return 0, errors.New("Markdown filter output exceeds its limit")
	}
	return out.Buffer.Write(data)
}

func runMarkdownFilter(ctx context.Context, root, relative string, argv []string, body string, limit int) (string, int, bool) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	args := append([]string(nil), argv[1:]...)
	var inputPath, inputToken string
	for i, arg := range args {
		if arg == "{file}" {
			args[i] = filepath.Join(root, relative)
			continue
		}
		for _, match := range markdownFilterInput.FindAllStringSubmatch(arg, -1) {
			if inputToken == "" {
				inputToken = match[0]
				input, err := os.CreateTemp(root, "critty-filter-*"+match[1])
				if err != nil {
					return "", 0, false
				}
				defer os.Remove(input.Name())
				_, writeErr := io.WriteString(input, body)
				if closeErr := input.Close(); writeErr != nil || closeErr != nil {
					return "", 0, false
				}
				inputPath = filepath.Base(input.Name())
			}
			if match[0] != inputToken {
				return "", 0, false
			}
		}
		if inputToken != "" {
			args[i] = strings.ReplaceAll(arg, inputToken, inputPath)
		}
	}
	cmd := exec.CommandContext(ctx, argv[0], args...)
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(body)
	cmd.WaitDelay = 100 * time.Millisecond
	out := &filterOutput{limit: limit}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil || !utf8.Valid(out.Bytes()) {
		return "", 0, false
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\r' && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, out.String()), out.Len(), true
}

func (m *AppModel) finishMarkdownFilters(msg markdownFiltersLoaded) {
	m.markdownFilterPending = false
	state := msg.state
	state.eligible = msg.eligible
	if maps.Equal(state.raw, msg.output) {
		return
	}
	state.raw = msg.output
	state.projection = state.project()
	if view := m.markdownFilterView(); view != nil && view.tab().markdownFilterState == state && !view.tab().markdownSourceView {
		view.rebuildContent()
	}
}
