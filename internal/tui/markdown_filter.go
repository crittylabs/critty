package tui

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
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
	"github.com/crittylabs/critty/v3/internal/rendercache"
	"github.com/crittylabs/critty/v3/internal/toolexec"
)

const (
	maxFilterFences        = 32
	maxFilterInput         = 64 << 10
	maxFilterOutput        = 256 << 10
	previewRefreshInterval = 5 * time.Second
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
	restricted  map[int]bool
	problems    map[int]string
	projection  *markdownFilterProjection
	raw         map[int]string
	digest      rendercache.Digest
	frontmatter bool
	eligible    bool
	refresh     bool
}

type markdownFiltersLoaded struct {
	access     *projectAccess
	state      *markdownFilterState
	restricted map[int]bool
	changed    bool
	markdownFilterOutputs
}

type markdownFilterOutputs struct {
	problems map[int]string
	output   map[int]string
	eligible bool
	digest   rendercache.Digest
}

type markdownFilterCacheKey struct {
	root, relative, hash string
	line                 int
}

type markdownFilterResult struct {
	output string
	size   int
	digest rendercache.Digest
}

// Filter jobs run one at a time, so the viewer can share results across tabs.
type markdownFilterCache = rendercache.Cache[markdownFilterCacheKey, markdownFilterResult]

type markdownFilterEvaluation struct {
	root, relative, hash string
	cache                *markdownFilterCache
	tests                markdownFilterTests
	useCache             bool
}

type previewRefreshTick struct{}

type markdownFilterTestKey struct {
	root string
	name string
}

// Filter jobs run one at a time, so the viewer can share results across tabs.
type markdownFilterTests map[markdownFilterTestKey]error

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
	if view := m.markdownFilterView(); view != nil {
		tab := view.tab()
		if tab.markdownFilterState != nil {
			tab.markdownFilterState.refresh = true
		} else {
			tab.refreshFilters = true
		}
	}
}

func (m *AppModel) schedulePreviewRefresh() tea.Cmd {
	view := m.markdownFilterView()
	if !m.reload.watch || m.previewRefreshTimer {
		return nil
	}
	filter := false
	if view != nil && !m.markdownFilterPending {
		state := view.tab().markdownFilterState
		filter = state != nil && state.eligible && !state.refresh
	}
	if !filter && !m.watchPreviews() {
		return nil
	}
	m.previewRefreshTimer = true
	return tea.Tick(previewRefreshInterval, func(time.Time) tea.Msg { return previewRefreshTick{} })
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
	first := tab.markdownFilterState == nil
	if first {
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
	useCache := first && !tab.refreshFilters
	tab.refreshFilters = false
	doc, fences := state.source, state.fences
	if view != m {
		// The rendered document also contains the generated directory index.
		doc = m.folder.note
	}
	ctx, rules, path := m.previewContext(), m.markdownFilters, tab.path
	access := m.access
	if m.markdownFilterTests == nil {
		m.markdownFilterTests = make(markdownFilterTests)
	}
	if m.markdownFilterCache == nil {
		m.markdownFilterCache = &markdownFilterCache{}
	}
	evaluation := markdownFilterEvaluation{hash: doc.Hash, cache: m.markdownFilterCache, tests: m.markdownFilterTests, useCache: useCache}
	previous := state.digest
	m.markdownFilterPending = true
	return func() tea.Msg {
		root, relative, filters := rules.ForFile(path)
		result := markdownFiltersLoaded{access: access, state: state}
		if len(filters) > 0 && access.allows(path) {
			if filterDocumentMatches(root, relative, doc.Content) {
				evaluation.root, evaluation.relative = root, relative
				result.markdownFilterOutputs = evaluation.run(ctx, filters, fences)
			}
		} else if len(filters) > 0 {
			// Match assignments and exclusions without running even a filter's test.
			result.restricted = make(map[int]bool)
			for _, fence := range fences {
				if len(filters[fence.language]) == 0 {
					continue
				}
				result.restricted[fence.line] = true
				if len(result.restricted) == maxFilterFences {
					break
				}
			}
		}
		result.changed = result.digest != previous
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

func (e markdownFilterEvaluation) run(ctx context.Context, filters map[string][]config.MarkdownFilter, fences []markdownFilterFence) markdownFilterOutputs {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	results := markdownFilterOutputs{output: make(map[int]string)}
	var digests []byte
	remaining, count := maxFilterOutput, 0
	for _, fence := range fences {
		if count == maxFilterFences || remaining == 0 || ctx.Err() != nil {
			break
		}
		result, ok, attempted, problem := e.evaluate(ctx, filters[fence.language], fence, remaining)
		if problem != "" {
			if results.problems == nil {
				results.problems = make(map[int]string)
			}
			results.problems[fence.line] = problem
		}
		if ok {
			results.output[fence.line] = result.output
			// Include the source position so identical text in a different
			// fence still invalidates the projection.
			digests = binary.BigEndian.AppendUint64(digests, uint64(fence.line))
			digests = append(digests, result.digest[:]...)
			remaining -= result.size
		}
		if attempted {
			count++
		}
	}
	results.eligible = count > 0
	if len(digests) > 0 {
		results.digest = rendercache.Sum(digests)
	}
	return results
}

func (e markdownFilterEvaluation) evaluate(ctx context.Context, filters []config.MarkdownFilter, fence markdownFilterFence, limit int) (result markdownFilterResult, ok, attempted bool, problem string) {
	if len(filters) == 0 {
		return result, false, false, ""
	}
	key := markdownFilterCacheKey{e.root, e.relative, e.hash, fence.line}
	var previous markdownFilterResult
	var cached bool
	if e.cache != nil {
		previous, cached = e.cache.Get(key)
		cached = cached && previous.size <= limit
		if e.useCache && cached {
			return previous, true, true, ""
		}
	}
	for _, filter := range filters {
		if ctx.Err() != nil {
			break
		}
		name := filter.Name
		if name == "" {
			name = fence.language
		}
		if err := e.tests.check(ctx, e.root, filter); err != nil {
			if problem == "" {
				problem = fmt.Sprintf("Filter %s: %v", name, err)
			}
			continue
		}
		attempted = true
		output, size, err := runMarkdownFilter(ctx, e.root, e.relative, filter.Filter, fence.body, limit)
		if err != nil {
			problem = fmt.Sprintf("Filter %s: %v", name, err)
			continue
		}
		output = strings.TrimRight(output, "\r\n")
		result = markdownFilterResult{output, size, rendercache.Sum([]byte(output))}
		if e.cache != nil && ctx.Err() == nil {
			ttl := rendercache.DefaultTTL
			if filter.CacheTTL != nil {
				ttl = *filter.CacheTTL
			}
			cost := len(key.root) + len(key.relative) + len(key.hash) + len(result.output)
			e.cache.Store(key, result, cost, ttl, func(stored markdownFilterResult) bool { return stored == result })
		}
		return result, true, true, ""
	}
	if cached {
		e.cache.Delete(key)
	}
	return result, false, attempted, problem
}

func (tests markdownFilterTests) check(ctx context.Context, root string, filter config.MarkdownFilter) error {
	if len(filter.Test) == 0 {
		return nil
	}
	key := markdownFilterTestKey{root: root, name: filter.Name}
	if err, known := tests[key]; known {
		return err
	}
	err := runCommandTest(ctx, root, filter.Test)
	tests[key] = err
	return err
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

func runMarkdownFilter(ctx context.Context, root, relative string, argv []string, body string, limit int) (string, int, error) {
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
					return "", 0, err
				}
				defer os.Remove(input.Name())
				_, writeErr := io.WriteString(input, body)
				if err := errors.Join(writeErr, input.Close()); err != nil {
					return "", 0, err
				}
				inputPath = filepath.Base(input.Name())
			}
			if match[0] != inputToken {
				return "", 0, errors.New("conflicting input placeholders")
			}
		}
		if inputToken != "" {
			args[i] = strings.ReplaceAll(arg, inputToken, inputPath)
		}
	}
	cmd := exec.CommandContext(ctx, argv[0], args...)
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(body)
	out := &filterOutput{limit: limit}
	cmd.Stdout = out
	if err := toolexec.Run(ctx, cmd); err != nil {
		return "", 0, err
	}
	if !utf8.Valid(out.Bytes()) {
		return "", 0, errors.New("output is not valid UTF-8")
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\r' && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, out.String()), out.Len(), nil
}

func (m *AppModel) finishMarkdownFilters(msg markdownFiltersLoaded) {
	if msg.access != m.access {
		return
	}
	m.markdownFilterPending = false
	state := msg.state
	state.eligible = msg.eligible
	state.restricted = msg.restricted
	state.problems = msg.problems
	if !msg.changed {
		return
	}
	state.raw = msg.output
	state.digest = msg.digest
	state.projection = state.project()
	if view := m.markdownFilterView(); view != nil && view.tab().markdownFilterState == state && !view.tab().markdownSourceView {
		view.rebuildContent()
	}
}
