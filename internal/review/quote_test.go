package review

import (
	"strings"
	"testing"
)

func TestQuoteRangeUsesOffsetOnlyForUnchangedAnchor(t *testing.T) {
	original := "😀  word, word!"
	prefix := "😀  word, "
	offset := QuoteOffset(prefix)
	if offset != 9 {
		t.Fatalf("UTF-16 offset = %d", offset)
	}
	comment := Comment{Quote: "word", QuoteOffset: &offset, Anchor: original}
	for _, tc := range []struct {
		name, text, before string
		ok                 bool
	}{
		{name: "same anchor", text: original, before: prefix, ok: true},
		{name: "unique in edited anchor", text: "New word!", before: "New ", ok: true},
		{name: "ambiguous after edit", text: "word to word"},
		{name: "removed", text: "No longer here"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, end, ok := QuoteRange(tc.text, comment)
			if ok != tc.ok || ok && (start != len(tc.before) || tc.text[start:end] != comment.Quote) {
				t.Fatalf("range = (%d,%d,%t)", start, end, ok)
			}
		})
	}
}

func TestCarryForwardPreservesMovedQuoteAndFlagsRemoval(t *testing.T) {
	anchor := "Run the preferred command."
	comment := Comment{ID: "c_abcdef", StartLine: 1, EndLine: 1, Anchor: anchor, Quote: "preferred"}
	moved := CarryForwardFile([]Comment{comment}, anchor+"\n", "Intro.\n"+anchor+"\n", Now())[0]
	if moved.Drifted || moved.StartLine != 2 || moved.Quote != comment.Quote || moved.ID != comment.ID {
		t.Fatalf("moved quote = %+v", moved)
	}
	changed := strings.ReplaceAll(anchor, "preferred", "updated")
	drifted := CarryForwardFile([]Comment{comment}, anchor+"\n", changed+"\n", Now())[0]
	if !drifted.Drifted || drifted.Quote != comment.Quote || drifted.Anchor != anchor {
		t.Fatalf("removed quote = %+v", drifted)
	}
}
