package tui

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ikawaha/tinysegmenter.go"
	"github.com/rivo/uniseg"
)

// Keep the last line's word boundaries across motions and repaints.
type caretWordMotion struct {
	text  string
	words []caretWord
}

type caretWord struct{ start, end int }

func (m *caretWordMotion) move(spans []contentTextSpan, p textPoint, step int) textPoint {
	for {
		first, last, text := caretWordLine(spans, p)
		if m.text != text {
			m.text, m.words = text, caretWordRanges(text)
		}
		base := spans[first].offset
		at := spans[p.span].offset + p.offset - base
		i := sort.Search(len(m.words), func(i int) bool {
			if step < 0 {
				return m.words[i].start >= at
			}
			return m.words[i].end > at
		})
		if step < 0 {
			i--
		}
		if i >= 0 && i < len(m.words) {
			offset := base + m.words[i].end
			if step < 0 {
				offset = base + m.words[i].start
			}
			// At a soft wrap, keep the cursor beside the word just crossed.
			for j := p.span; j >= first && j <= last; j += step {
				s := spans[j]
				pos := offset - s.offset
				if s.column == spans[p.span].column && pos >= 0 && pos <= len(s.text) {
					return textPoint{j, pos}
				}
			}
		}
		p = textPoint{last, len(spans[last].text)}
		if step < 0 {
			p = textPoint{first, 0}
		}
		next, _ := adjacentCaretSpan(spans, p, step)
		if next == p {
			return p
		}
		p = next
	}
}

// Segment a continuous source line with the same context in both directions,
// even when the terminal wraps it across several rows of a split diff.
func caretWordLine(spans []contentTextSpan, p textPoint) (first, last int, text string) {
	first = p.span
	for {
		prev, joined := adjacentCaretSpan(spans, textPoint{first, 0}, -1)
		if !joined {
			break
		}
		first = prev.span
	}
	last = first
	var line strings.Builder
	for {
		s := spans[last]
		next, joined := adjacentCaretSpan(spans, textPoint{last, len(s.text)}, 1)
		if !joined && last == first {
			return first, last, s.text
		}
		line.WriteString(s.text)
		if !joined {
			return first, last, line.String()
		}
		last = next.span
	}
}

func caretWordRanges(text string) []caretWord {
	var words []caretWord
	graphemes := uniseg.NewGraphemes(text)
	start := 0
	for graphemes.Next() {
		a, b := graphemes.Positions()
		r, _ := utf8.DecodeRuneInString(graphemes.Str())
		if unicode.IsSpace(r) {
			words = appendCaretWords(words, text[start:a], start)
			start = b
		}
	}
	return appendCaretWords(words, text[start:], start)
}

func appendCaretWords(words []caretWord, run string, start int) []caretWord {
	if run == "" {
		return words
	}
	if strings.IndexFunc(run, isJapaneseWordRune) < 0 {
		return append(words, caretWord{start, start + len(run)})
	}
	// TinySegmenter works in runes. Only accept token ends that also
	// end a grapheme, so a mark cannot bisect a user-visible character.
	graphemes := uniseg.NewGraphemes(run)
	wordStart, tokenEnd, clusterEnd := start, start, start
	for _, token := range tinysegmenter.Segment(run) {
		tokenEnd += len(token)
		for clusterEnd < tokenEnd && graphemes.Next() {
			_, end := graphemes.Positions()
			clusterEnd = start + end
		}
		if tokenEnd == clusterEnd {
			words = append(words, caretWord{wordStart, tokenEnd})
			wordStart = tokenEnd
		}
	}
	return words
}

func isJapaneseWordRune(r rune) bool {
	return r >= utf8.RuneSelf && unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}
