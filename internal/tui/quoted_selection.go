package tui

import (
	"strings"

	"github.com/crittylabs/critty/v2/internal/icons"
	"github.com/crittylabs/critty/v2/internal/review"
)

type quotedSelection struct {
	quote, side string
	first, last int
	offset      int
}

func (m *AppModel) quoteSelection() quotedSelection {
	ranges, _ := m.selectedSourceRanges()
	if len(ranges) == 0 {
		return quotedSelection{}
	}
	tab := m.tab()
	if tab.doc == nil {
		return quotedSelection{}
	}
	r := ranges[0]
	for _, next := range ranges[1:] {
		if r.raw || next.raw || r.last.ref.side != "" || next.first.ref.side != "" ||
			next.first.ref.line <= r.last.ref.line {
			return quotedSelection{}
		}
		for line := r.last.ref.line + 1; line < next.first.ref.line; line++ {
			if !tab.doc.HasLine(line) || strings.TrimSpace(tab.doc.LineAt(line)) != "" {
				return quotedSelection{}
			}
		}
		r.last, r.end = next.last, next.end
	}
	first, last, side := r.first.ref.line, r.last.ref.line, r.first.ref.side
	if first < 1 || last < first {
		return quotedSelection{}
	}
	anchor := anchorText(tab, side, first, last)
	if strings.Count(anchor, "\n") != last-first {
		return quotedSelection{}
	}
	var start, end int
	if r.raw {
		md := tab.markdown.after
		if side == "old" {
			md = tab.markdown.before
		}
		start, end = r.start-md.offsets[first-1], r.end-md.offsets[first-1]
	} else {
		start = rawTextOffset(r.first.source, r.first.source, r.start, false)
		end = len(anchor) - len(r.last.source) + rawTextOffset(r.last.source, r.last.source, r.end, true)
	}
	if start < 0 || start >= end || end > len(anchor) {
		return quotedSelection{}
	}
	quote := anchor[start:end]
	trimmed := strings.TrimSpace(quote)
	if trimmed == "" {
		return quotedSelection{}
	}
	// Keep the range from the actual selection so a matching occurrence
	// elsewhere in the line cannot steal the comment.
	leading := strings.Index(quote, trimmed)
	start += leading
	end = start + len(trimmed)
	first += strings.Count(anchor[:start], "\n")
	last = first + strings.Count(anchor[start:end], "\n")
	lineStart := strings.LastIndexByte(anchor[:start], '\n') + 1
	return quotedSelection{quote: trimmed, side: side, first: first, last: last,
		offset: review.QuoteOffset(anchor[lineStart:start])}
}

func (m *AppModel) lineCommentRange() (start, end int, side string) {
	if quote := m.commentQuote; quote.quote != "" {
		return quote.first, quote.last, quote.side
	}
	start, end = m.selectionRange()
	return start, end, m.selectionSide()
}

func (m AppModel) quoteCommentButton() string {
	return m.renderModalButton(m.icons.Label(icons.Comment, "Comment"), "RET", false)
}
