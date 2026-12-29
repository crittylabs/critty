package tui

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/crittylabs/critty/v4/internal/document"
)

const (
	viewTextProbeBytes = 4 * 1024
	viewPageBytes      = 1024 * 1024
	viewPageLines      = 10_000
)

type viewFilePage struct {
	file   os.FileInfo
	offset int64
}

type viewPageLoadedMsg struct {
	request  uint64
	previous *document.Document
	source   *viewFilePage
	page     *viewFilePage
	search   *searchRegexp
	content  []byte
	err      error
}

func readViewDocument(path string, focusLine int) (*document.Document, *viewFilePage, bool, error) {
	return readViewDocumentWithCache(path, focusLine, nil)
}

func readViewDocumentWithCache(path string, focusLine int, cache *searchBinaryCache) (*document.Document, *viewFilePage, bool, error) {
	if isSymlink(path) {
		doc, err := document.LoadEntry(path)
		return doc, nil, false, err
	}
	if imagePath(path) {
		doc, err := document.Load(path)
		return doc, nil, false, err
	}
	content, page, unsupported, err := readViewPageWithCache(path, nil, cache)
	if err != nil || unsupported {
		return nil, nil, unsupported, err
	}
	if focusLine > 1 {
		lines := bytes.Count(content, []byte{'\n'})
		for page != nil && focusLine > lines {
			if focusLine == lines+1 && content[len(content)-1] != '\n' {
				break
			}
			var next []byte
			next, page, unsupported, err = readViewPage(path, page)
			if err != nil || unsupported {
				return nil, nil, unsupported, err
			}
			lines += bytes.Count(next, []byte{'\n'})
			content = append(content, next...)
		}
	}
	return document.FromContent(path, content), page, false, nil
}

func readViewPage(path string, previous *viewFilePage) ([]byte, *viewFilePage, bool, error) {
	return readViewPageWithCache(path, previous, nil)
}

func readViewPageWithCache(path string, previous *viewFilePage, cache *searchBinaryCache) ([]byte, *viewFilePage, bool, error) {
	if cache.contains(path) {
		return nil, nil, true, nil
	}
	file, info, err := openViewFile(path)
	if err != nil {
		return nil, nil, false, err
	}
	defer func() { _ = file.Close() }()
	var offset int64
	if previous != nil {
		if !sameViewFile(info, previous.file) {
			return nil, nil, false, errors.New("the file changed; reload it before continuing")
		}
		offset = previous.offset
		if _, err = file.Seek(offset, io.SeekStart); err != nil {
			return nil, nil, false, err
		}
	}
	data, unsupported, err := readViewPageBytes(file, previous == nil)
	if err != nil {
		return nil, nil, false, err
	}
	if unsupported {
		if cache != nil {
			cache.remember(path, info)
		}
		return nil, nil, true, nil
	}
	if previous != nil {
		current, err := file.Stat()
		if err != nil {
			return nil, nil, false, err
		}
		if !sameViewFile(current, info) {
			return nil, nil, false, errors.New("the file changed; reload it before continuing")
		}
	}
	cut := viewPageEnd(data)
	content := data[:cut]
	if !validViewText(content) {
		return nil, nil, true, nil
	}
	var page *viewFilePage
	if cut < len(data) {
		page = &viewFilePage{file: info, offset: offset + int64(cut)}
	}
	return content, page, false, nil
}

func openViewFile(path string) (*os.File, os.FileInfo, error) {
	if !regularFile(path) {
		return nil, nil, fmt.Errorf("not a regular file: %s", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, fmt.Errorf("not a regular file: %s", path)
	}
	return file, info, nil
}

func readViewPageBytes(source io.Reader, first bool) ([]byte, bool, error) {
	if first {
		reader := bufio.NewReaderSize(source, viewTextProbeBytes)
		unsupported, err := probeViewText(reader)
		if err != nil || unsupported {
			return nil, unsupported, err
		}
		source = reader
	}
	// One extra byte tells us whether there is more and lets us detect an
	// incomplete UTF-8 sequence or CRLF at the byte boundary.
	data, err := io.ReadAll(io.LimitReader(source, viewPageBytes+1))
	return data, false, err
}

func probeViewText(reader *bufio.Reader) (bool, error) {
	prefix, err := reader.Peek(viewTextProbeBytes)
	if err != nil && err != io.EOF {
		return false, err
	}
	if err == nil {
		// A valid rune may continue beyond the probe.
		start := len(prefix) - 1
		for start > len(prefix)-utf8.UTFMax && !utf8.RuneStart(prefix[start]) {
			start--
		}
		if !utf8.FullRune(prefix[start:]) {
			prefix = prefix[:start]
		}
	}
	return bytes.HasPrefix(prefix, []byte("%PDF-")) || !validViewText(prefix), nil
}

func validViewText(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
}

func sameViewFile(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func viewPageEnd(data []byte) int {
	limit := min(viewPageBytes, len(data))
	var last, lines int
	for i, char := range data[:limit] {
		if char != '\n' {
			continue
		}
		last = i + 1
		lines++
		if lines == viewPageLines {
			return last
		}
	}
	if limit == len(data) {
		return limit
	}
	if last > 0 {
		return last
	}
	// A single long line has to continue on the next page.
	end := limit
	for end > limit-utf8.UTFMax && !utf8.RuneStart(data[end]) {
		end--
	}
	if data[end] == '\n' && data[end-1] == '\r' {
		end--
	}
	return end
}

func (t *FileTab) viewMoreLine() int {
	return t.doc.SourceLineCount() + 1
}

func (m *AppModel) loadMoreViewFile(search *searchRegexp) tea.Cmd {
	tab := m.tab()
	if tab.viewPage == nil || m.browsing.pendingPage == tab.viewPage || m.reload.busy {
		return nil
	}
	m.browsing.pendingPage = tab.viewPage
	m.locationError = ""
	request, previous, page := m.browsing.request, tab.doc, tab.viewPage
	path := m.sourcePath(tab.path)
	return func() tea.Msg {
		content, next, unsupported, err := readViewPage(path, page)
		if unsupported {
			err = errors.New("the next page is not UTF-8 text")
		}
		return viewPageLoadedMsg{request: request, previous: previous, source: page, page: next, search: search, content: content, err: err}
	}
}

func (m *AppModel) finishViewPage(msg viewPageLoadedMsg) tea.Cmd {
	if m.browsing.pendingPage != msg.source {
		return nil
	}
	m.browsing.pendingPage = nil
	if len(m.tabs) == 0 || m.tab().doc != msg.previous {
		return nil
	}
	if msg.request != m.browsing.request {
		m.rebuildContent()
		return nil
	}
	s := &m.isearch
	resumeSearch := msg.search != nil && s.active && s.forward && s.browser != nil && s.browser.scan == nil &&
		(s.re == msg.search || s.browser.more)
	if msg.err != nil {
		if resumeSearch {
			m.offerISearchPage()
		}
		m.rebuildContent()
		return m.reportLocationError("Cannot read more: " + msg.err.Error())
	}
	t := m.tab()
	line := t.viewMoreLine()
	if !strings.HasSuffix(t.doc.Content, "\n") {
		line--
	}
	offset := m.contentViewport.YOffset()
	t.doc = document.FromContent(t.path, []byte(t.doc.Content+string(msg.content)))
	t.viewPage = msg.page
	t.markdown = nil
	t.resetHighlightCache()
	m.locationError = ""
	if t.cursorSide == expandDown {
		t.cursorLine, t.cursorSide = max(1, line), ""
	}
	m.rebuildContent()
	m.contentViewport.SetYOffset(offset)
	if resumeSearch {
		m.isearchRepeat(true)
	}
	return nil
}
