package tui

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

type sourceBacklinkOrigin struct {
	path, commentID, text string
	markdown              bool
}

type sourceBacklinks struct {
	origins []sourceBacklinkOrigin
	targets map[string]map[lineRef][]sourceBacklink
}

type sourceBacklink struct {
	origin            string
	column, endColumn int
}

func (m *AppModel) explicitBacklinks(tab *FileTab) map[lineRef][]sourceBacklink {
	var origins []sourceBacklinkOrigin
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.attachment != nil && !t.attachment.Removed && t.doc != nil && strings.Contains(t.doc.Content, "@") {
			t.ensureHighlightCache()
			if !t.isCode {
				origins = append(origins, sourceBacklinkOrigin{path: t.path, text: t.doc.Content, markdown: t.isMarkdown})
			}
		}
		if t.state == nil {
			continue
		}
		for _, comment := range t.state.Comments {
			if strings.Contains(comment.Body, "@") {
				origins = append(origins, sourceBacklinkOrigin{commentID: comment.ID, text: comment.Body, markdown: true})
			}
			for _, reply := range comment.Replies {
				if strings.Contains(reply.Body, "@") {
					origins = append(origins, sourceBacklinkOrigin{commentID: comment.ID, text: reply.Body, markdown: true})
				}
			}
		}
	}
	if !slices.Equal(m.sourceBacklinks.origins, origins) {
		m.sourceBacklinks = sourceBacklinks{origins: origins, targets: m.indexSourceBacklinks(origins)}
	}
	targets := m.sourceBacklinks.targets
	if len(targets) == 0 {
		return nil
	}
	links := targets[m.sourcePath(tab.path)]
	if tab.attachment != nil && tab.attachment.Source != "" {
		alias := targets[m.sourcePath(tab.attachment.Source)]
		if len(alias) != 0 {
			merged := make(map[lineRef][]sourceBacklink, len(links)+len(alias))
			for ref, uris := range links {
				merged[ref] = uris
			}
			for ref, uris := range alias {
				merged[ref] = append(slices.Clone(merged[ref]), uris...)
			}
			links = merged
		}
	}
	if origins := links[lineRef{}]; len(origins) != 0 {
		ref := lineRef{line: 1}
		if lines := m.visualLines(tab); len(lines) > 0 {
			ref = lines[0]
		}
		links = maps.Clone(links)
		delete(links, lineRef{})
		links[ref] = append(slices.Clone(links[ref]), origins...)
	}
	return links
}

func (m *AppModel) indexSourceBacklinks(origins []sourceBacklinkOrigin) map[string]map[lineRef][]sourceBacklink {
	targets := make(map[string]map[lineRef][]sourceBacklink)
	for _, origin := range origins {
		lines := strings.Split(origin.text, "\n")
		var markdown *markdownSource
		if origin.markdown {
			markdown = parseMarkdownSource(lines, nil)
		}
		for i, line := range lines {
			var refs []linkSpan
			if markdown != nil {
				refs = m.markdownReferenceSpans(&markdown.lines[i])
			} else {
				refs = m.referenceSpans(line)
			}
			for _, span := range refs {
				target, ok := m.linkedSource(span.uri)
				if !ok {
					continue
				}
				from := commentNavigationURI("comment", origin.commentID)
				if origin.path != "" {
					from = sourceLocation{
						path: origin.path, line: i + 1,
						column:    uniseg.GraphemeClusterCount(line[:span.start]) + 1,
						endColumn: uniseg.GraphemeClusterCount(line[:span.end]),
					}.uri()
				}
				path, ref := m.sourcePath(target.path), lineRef{line: target.line}
				if targets[path] == nil {
					targets[path] = make(map[lineRef][]sourceBacklink)
				}
				link := sourceBacklink{origin: from, column: target.column, endColumn: target.endColumn}
				if !slices.Contains(targets[path][ref], link) {
					targets[path][ref] = append(targets[path][ref], link)
				}
			}
		}
	}
	return targets
}

func sourceBacklinksURI(path string, ref lineRef) string {
	query := url.Values{"path": {path}, "line": {strconv.Itoa(ref.line)}, "side": {ref.side}}
	u := url.URL{Scheme: "critty", Host: "backlinks", RawQuery: query.Encode()}
	return u.String()
}

func backlinkSource(uri string) (string, lineRef, bool) {
	if !strings.HasPrefix(uri, "critty://backlinks?") {
		return "", lineRef{}, false
	}
	u, err := url.Parse(uri)
	if err != nil {
		return "", lineRef{}, false
	}
	query := u.Query()
	path, side := query.Get("path"), query.Get("side")
	line, err := strconv.Atoi(query.Get("line"))
	return path, lineRef{line: line, side: side}, err == nil && line > 0 && path != ""
}

func (m *AppModel) backlinkChoices(path string, ref lineRef) []referenceChoice {
	i := slices.IndexFunc(m.tabs, func(tab FileTab) bool { return tab.path == path })
	if i < 0 {
		return nil
	}
	tab := &m.tabs[i]
	var choices []referenceChoice
	for _, link := range m.explicitBacklinks(tab)[ref] {
		var choice referenceChoice
		if id := commentNavigationID(link.origin, "comment"); id != "" {
			choice, _ = m.commentDestination(id, false)
		} else if origin, ok := sourceLink(link.origin); ok {
			choice = referenceChoice{uri: link.origin, destination: fmt.Sprintf("%s L%d", m.referencePathLabel(origin.path), origin.line)}
		}
		if choice.uri == "" {
			continue
		}
		if link.column > 0 {
			text, styled := "", ""
			if tab.doc != nil && tab.doc.HasLine(ref.line) && ref.side == "" {
				line := tab.doc.LineAt(ref.line)
				start, end := sourceColumnRange(line, link.column, link.endColumn)
				if start < end {
					text = ansi.Truncate(headerLabel(line[start:end]), 24, "…")
					styled = ansi.Truncate(referenceExcerpt(tab, sourceTextRange{ref: ref, text: line, start: start, end: end}), 24, "…")
				}
			}
			choice.label = referenceColumnRangeLabel(text, link.column, link.endColumn)
			choice.heading = highlightedReferenceHeading(choice.label, styled)
		} else {
			choice.label = referenceLineRangeLabel(ref.line, ref.line)
		}
		choices = append(choices, choice)
	}
	for _, id := range quoteIDsOnLine(tab, ref) {
		if choice, ok := m.commentDestination(id, true); ok {
			choices = append(choices, choice)
		}
	}
	return choices
}

func (location sourceLocation) uri() string {
	query := url.Values{"path": {location.path}, "line": {strconv.Itoa(location.line)}}
	if location.endLine > 0 {
		query.Set("endLine", strconv.Itoa(location.endLine))
	}
	if location.column > 0 {
		query.Set("column", strconv.Itoa(location.column))
		if location.endColumn > location.column {
			query.Set("end", strconv.Itoa(location.endColumn))
		}
	}
	u := url.URL{Scheme: "critty", Host: "source", RawQuery: query.Encode()}
	return u.String()
}
