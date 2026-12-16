package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type helpGroup struct {
	title string
	items []helpItem
	width int
}

type searchLayoutEntry struct {
	text string
	runs []searchLayoutRun
}

// A run maps consecutive bytes of an entry to one displayed row.
type searchLayoutRun struct {
	start, end int
	row, byteX int
}

type searchLayoutHit struct {
	start, end     int
	entry, ordinal int
}

type searchLayout struct {
	pattern *searchRegexp
	matches []isearchMatch
	rows    []string
	entries []searchLayoutEntry
	hits    map[int][]searchLayoutHit
}

// Lay out the same groups for display and search. Only an active search
// needs the mapping from an unwrapped shortcut to its screen positions.
func (m AppModel) layoutHelp(width int, index bool) *searchLayout {
	layout := &searchLayout{}
	for _, groups := range m.helpGroups(width) {
		if groups[0].title == "" {
			continue
		}
		if len(layout.rows) != 0 {
			layout.rows = append(layout.rows, "")
		}
		var joined string
		for _, group := range groups {
			column := group.render(layout, joined, index)
			if joined == "" {
				joined = column
			} else {
				joined = lipgloss.JoinHorizontal(lipgloss.Top, joined, "  ", column)
			}
		}
		layout.rows = append(layout.rows, strings.Split(joined, "\n")...)
	}
	return layout
}

func (g helpGroup) render(layout *searchLayout, prior string, index bool) string {
	width := max(6, g.width)
	keyWidth := 0
	for _, item := range g.items {
		keyWidth = max(keyWidth, lipgloss.Width(keyHintNames.Replace(item.keys))+1)
	}
	keyColumn := lipgloss.NewStyle().Width(min(keyWidth, width-5))
	style := lipgloss.NewStyle().Width(width)
	// In the joined row, the preceding columns include their padding. Use
	// byte widths here so wide keys in another column do not shift matches.
	var prefixes []int
	var left int
	if index && prior != "" {
		left = lipgloss.Width(prior) + 2
		for row := range strings.SplitSeq(ansi.Strip(prior), "\n") {
			prefixes = append(prefixes, left+len(row)-ansi.StringWidth(row))
		}
	}
	var rows []string
	add := func(text, styled string) {
		lines := strings.Split(style.Render(styled), "\n")
		if index {
			entry := searchLayoutEntry{text: text}
			pos := 0
			for i, line := range lines {
				y := len(rows) + i
				x := left
				if y < len(prefixes) {
					x = prefixes[y]
				}
				pos = entry.mapRow(ansi.Strip(line), pos, len(layout.rows)+y, x)
			}
			layout.entries = append(layout.entries, entry)
		}
		rows = append(rows, lines...)
	}
	add(g.title, helpHeadingStyle.Render(g.title))
	for _, item := range g.items {
		keys := keyHintNames.Replace(item.keys)
		add(keys+" "+item.desc, keyColumn.Render(renderHelpKeys(keys))+helpDescriptionStyle.Render(item.desc))
	}
	return strings.Join(rows, "\n")
}

func renderHelpKeys(keys string) string {
	hints, context, _ := strings.Cut(keys, " (")
	var styled strings.Builder
	start := 0
	for i, r := range hints {
		switch r {
		case '/':
			// A leading slash and a slash following a modifier belong to the key.
			if i == 0 || hints[i-1] == '-' || hints[i-1] == '+' || i == start && strings.HasPrefix(hints[i:], "//") {
				continue
			}
		case ' ', '·', ',':
		default:
			continue
		}
		styled.WriteString(keyLabelStyle().Render(hints[start:i]))
		styled.WriteRune(r)
		start = i + utf8.RuneLen(r)
	}
	styled.WriteString(keyLabelStyle().Render(hints[start:]))
	if context != "" {
		styled.WriteString(" (" + context)
	}
	return styled.String()
}

// Wrapping can drop a space, and aligning key names can insert padding.
// All other characters retain their source order in the rendered entry.
func (e *searchLayoutEntry) mapRow(line string, pos, row, x int) int {
	for i, r := range line {
		if r != ' ' {
			for pos < len(e.text) && e.text[pos] == ' ' {
				pos++
			}
		}
		want, n := utf8.DecodeRuneInString(e.text[pos:])
		if n == 0 || r != want {
			continue
		}
		if k := len(e.runs) - 1; k >= 0 && e.runs[k].row == row && e.runs[k].end == pos &&
			e.runs[k].byteX+pos-e.runs[k].start == x+i {
			e.runs[k].end += n
		} else {
			e.runs = append(e.runs, searchLayoutRun{pos, pos + n, row, x + i})
		}
		pos += n
	}
	return pos
}

func (s *isearchState) layoutMatches() []isearchMatch {
	h := s.layout
	if h.pattern == s.re {
		return h.matches
	}
	h.pattern = s.re
	h.hits = make(map[int][]searchLayoutHit)
	var matches []isearchMatch
	for i, e := range h.entries {
		for ordinal, loc := range s.findMatches(e.text) {
			first := true
			for _, run := range e.runs {
				a, b := max(loc[0], run.start), min(loc[1], run.end)
				if a >= b {
					continue
				}
				if first {
					matches = append(matches, isearchMatch{tab: -1, ref: lineRef{line: i + 1}, index: run.row, start: loc[0], end: loc[1], ordinal: ordinal})
					first = false
				}
				h.hits[run.row] = append(h.hits[run.row], searchLayoutHit{run.byteX + a - run.start, run.byteX + b - run.start, i + 1, ordinal})
			}
		}
	}
	if s.re.timedOut.Load() {
		h.hits, h.matches = nil, nil
		return nil
	}
	slices.SortFunc(matches, isearchMatch.compare)
	h.matches = matches
	return matches
}

func (s *isearchState) highlightLayoutRows(rows []string, offset int) []string {
	rows = slices.Clone(rows)
	for i, row := range rows {
		var marks []isearchHighlight
		for _, hit := range s.layout.hits[offset+i] {
			current := s.found && hit.entry == s.match.ref.line && hit.ordinal == s.match.ordinal
			marks = append(marks, isearchHighlight{hit.start, hit.end, current})
		}
		rows[i], _ = highlightISearchSpans(row, marks)
	}
	return rows
}
