package review

import (
	"strings"
	"unicode"
	"unicode/utf16"
)

// QuoteOffset counts UTF-16 units before a quote, collapsing each run of
// whitespace to one space as Crit does.
func QuoteOffset(prefix string) int {
	count, inSpace := 0, false
	for _, r := range prefix {
		if unicode.IsSpace(r) {
			if !inSpace {
				count++
			}
			inSpace = true
		} else {
			count += utf16.RuneLen(r)
			inSpace = false
		}
	}
	return count
}

// QuoteRange returns the exact byte range of a quote in the comment's current
// line range. An offset can disambiguate repeats in unchanged source. After
// edits, an exact occurrence must be unique.
func QuoteRange(text string, c Comment) (start, end int, ok bool) {
	if c.Quote == "" {
		return 0, 0, false
	}
	if c.QuoteOffset != nil && (c.Anchor == "" || c.Anchor == text) {
		offset, inSpace := 0, false
		for i, r := range text {
			space := unicode.IsSpace(r)
			if space && inSpace {
				continue
			}
			if offset == *c.QuoteOffset && strings.HasPrefix(text[i:], c.Quote) {
				return i, i + len(c.Quote), true
			}
			if offset >= *c.QuoteOffset {
				break
			}
			inSpace = space
			if space {
				offset++
			} else {
				offset += utf16.RuneLen(r)
			}
		}
	}
	start = strings.Index(text, c.Quote)
	if start < 0 || strings.Contains(text[start+1:], c.Quote) {
		return 0, 0, false
	}
	return start, start + len(c.Quote), true
}
