package tui

import (
	"strconv"
	"strings"
)

type markdownFold struct {
	parent               *markdownFold
	first, summary, last int
	label                string
	calloutHeader        *markdownLine
	initiallyOpen        bool
}

func (section *markdownFold) hidesTag(line int) bool {
	return line == section.summary || section.label != "" && line == section.last
}

func (m *markdownSource) assignFolds(sections map[int]*markdownFold, start, end int) {
	if len(sections) == 0 {
		return
	}
	var section *markdownFold
	for row := start + 1; row <= end; row++ {
		if next := sections[row]; next != nil {
			next.parent, section = section, next
		}
		m.lines[row-1].fold = section
		for section != nil && row == section.last {
			section = section.parent
		}
	}
}

const foldPrefix = "critty://fold?"

func foldURI(line int, before bool) string {
	if before {
		line = -line
	}
	return foldPrefix + strconv.Itoa(line)
}

func foldRef(uri string) (lineRef, bool) {
	raw, ok := strings.CutPrefix(uri, foldPrefix)
	if !ok {
		return lineRef{}, false
	}
	line, err := strconv.Atoi(raw)
	if err != nil || line == 0 {
		return lineRef{}, false
	}
	if line < 0 {
		return lineRef{line: -line, side: "old"}, true
	}
	return lineRef{line: line}, true
}

func (t *FileTab) foldOpen(section *markdownFold) bool {
	open, overridden := t.markdown.foldStates[section]
	if overridden {
		return open
	}
	return section.initiallyOpen
}

func (t *FileTab) setFoldOpen(section *markdownFold, open bool) {
	if open == t.foldOpen(section) {
		return
	}
	if line := section.calloutHeader; line != nil {
		for i := range line.tokens {
			token := &line.tokens[i]
			if token.style&markdownFoldToggle != 0 {
				token.text = trailingDisclosureGlyph(t.symbols, !open)
				line.plainRender.set, line.inlineRender.set = false, false
				break
			}
		}
	}
	if t.markdown.foldStates == nil {
		t.markdown.foldStates = make(map[*markdownFold]bool)
	}
	t.markdown.foldStates[section] = open
}

func (t *FileTab) toggleFold(ref lineRef) bool {
	line := t.markdownParsedLine(ref.line, ref.side == "old")
	if line == nil || line.fold == nil || line.fold.first != ref.line {
		return false
	}
	t.setFoldOpen(line.fold, !t.foldOpen(line.fold))
	return true
}

func (t *FileTab) foldLineHidden(ref lineRef, search bool) bool {
	line := t.markdownParsedLine(ref.line, ref.side == "old")
	if line == nil {
		return false
	}
	if line.panelDelimiter && (line.panel == nil || ref.line != t.panelHeaderLine(line.panel)) {
		return true
	}
	if !search {
		for panel := line.panel; panel != nil; panel = panel.parent {
			if index := panel.tabAt(ref.line); index >= 0 && index != t.activePanelTab(panel) {
				return true
			}
		}
	}
	section := line.fold
	if section == nil {
		return false
	}
	if section.hidesTag(ref.line) {
		return true
	}
	if search {
		return false
	}
	if ref.line == section.first {
		section = section.parent
	}
	for ; section != nil; section = section.parent {
		if !t.foldOpen(section) {
			return true
		}
	}
	return false
}

func (t *FileTab) revealCursorFolds() {
	line := t.markdownParsedLine(t.cursorLine, t.cursorSide == "old")
	if line == nil {
		return
	}
	for panel := line.panel; panel != nil; panel = panel.parent {
		if index := panel.tabAt(t.cursorLine); index >= 0 {
			t.setPanelTab(panel, index)
		}
	}
	if line.panelDelimiter && line.panel != nil {
		t.cursorLine = t.panelHeaderLine(line.panel)
		t.cursorOnAnnotation = false
		line = t.markdownParsedLine(t.cursorLine, t.cursorSide == "old")
		if line == nil {
			return
		}
	}
	section := line.fold
	if section == nil {
		return
	}
	if section.hidesTag(t.cursorLine) {
		t.cursorLine = section.first
		t.cursorOnAnnotation = false
	}
	if t.cursorLine == section.first {
		section = section.parent
	}
	for ; section != nil; section = section.parent {
		t.setFoldOpen(section, true)
	}
}

func (m *AppModel) searchingFoldedText() bool {
	return m.isearch.active && m.isearch.target == searchFiles
}

func (m *AppModel) toggleMarkdownFold(ref lineRef) bool {
	if len(m.tabs) == 0 || !m.tab().toggleFold(ref) {
		return false
	}
	t := m.tab()
	if t.foldLineHidden(lineRef{line: t.cursorLine, side: t.cursorSide}, false) {
		t.cursorLine, t.cursorSide = ref.line, ref.side
		t.cursorOnAnnotation, t.cursorOnForm, t.cursorAnnoIdx = false, false, 0
	}
	m.rebuildContent()
	m.scrollToCursor()
	return true
}
