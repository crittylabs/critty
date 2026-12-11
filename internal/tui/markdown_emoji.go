package tui

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Generated from https://github.com/github/gemoji/blob/v4.1.0/db/emoji.json
// with jq -S 'map(. as $entry | .aliases[] | {key: ., value: $entry.emoji}) | from_entries'.
// See the gemoji notice in LICENSE.
//
//go:embed gemoji.json
var markdownEmojiData string

var markdownEmojiAliases = sync.OnceValue(func() map[string]string {
	var aliases map[string]string
	if err := json.Unmarshal([]byte(markdownEmojiData), &aliases); err != nil {
		panic(err)
	}
	return aliases
})

// Read a shortcode in a plain-text Markdown span. Check both boundaries
// against the whole projected source, since text nodes can split mid-word.
func markdownEmojiAt(source string, start, limit int) (glyph string, end int) {
	if start > 0 {
		before, _ := utf8.DecodeLastRuneInString(source[:start])
		if !unicode.IsSpace(before) {
			return "", start
		}
	}
	close := strings.IndexByte(source[start+1:limit], ':')
	if close <= 0 {
		return "", start
	}
	end = start + close + 2
	if end < len(source) {
		after, _ := utf8.DecodeRuneInString(source[end:])
		if !unicode.IsSpace(after) {
			return "", start
		}
	}
	return markdownEmojiAliases()[source[start+1:end-1]], end
}
