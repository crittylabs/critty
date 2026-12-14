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
		if boundary, ok := caretWordBoundary(m.words, at, step); ok {
			offset := base + boundary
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

func caretWordBoundary(words []caretWord, at, step int) (int, bool) {
	i := sort.Search(len(words), func(i int) bool {
		if step < 0 {
			return words[i].start >= at
		}
		return words[i].end > at
	})
	if step < 0 {
		if i > 0 {
			return words[i-1].start, true
		}
	} else if i < len(words) {
		return words[i].end, true
	}
	return 0, false
}

// Editors count runes. Use the reader's grapheme-safe boundaries only
// for words containing Japanese, leaving other motion to the editor.
func japaneseEditorWordTarget(value []rune, cursor, step int) (int, bool) {
	i := cursor
	if step < 0 {
		i--
	}
	for i >= 0 && i < len(value) && unicode.IsSpace(value[i]) {
		i += step
	}
	if i < 0 || i >= len(value) {
		return 0, false
	}
	first, last := i, i+1
	for first > 0 && !unicode.IsSpace(value[first-1]) {
		first--
	}
	for last < len(value) && !unicode.IsSpace(value[last]) {
		last++
	}
	word := string(value[first:last])
	if strings.IndexFunc(word, isJapaneseWordRune) < 0 {
		return 0, false
	}
	at := len(string(value[first:min(last, max(first, cursor))]))
	offset, ok := caretWordBoundary(caretWordRanges(word), at, step)
	return first + utf8.RuneCountInString(word[:offset]), ok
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
