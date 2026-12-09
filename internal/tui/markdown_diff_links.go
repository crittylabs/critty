package tui

import (
	"sort"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
)

func (cache *markdownCache) markLinkChanges(info *gitpkg.DiffInfo) {
	oldInline := make(map[int][]gitpkg.InlineSegment)
	for _, deleted := range info.DeletedAfter {
		for _, line := range deleted {
			if len(line.Inline) != 0 {
				oldInline[line.OldLineNum] = line.Inline
			}
		}
	}
	for newLine, oldLine := range info.PairedLines {
		if oldParts, newParts := oldInline[oldLine], info.InlineChanges[newLine]; len(oldParts) != 0 && len(newParts) != 0 {
			cache.compareLinks(oldLine, newLine, oldParts, newParts)
		}
	}
}

func (cache *markdownCache) compareLinks(oldLine, newLine int, oldInline, newInline []gitpkg.InlineSegment) {
	if oldLine <= 0 || oldLine > len(cache.before.lines) || newLine <= 0 || newLine > len(cache.after.lines) {
		return
	}
	before, after := &cache.before.lines[oldLine-1], &cache.after.lines[newLine-1]
	if len(before.diffLinks) == 0 && len(after.diffLinks) == 0 {
		return
	}
	oldLinks := linksInSharedText(before.diffLinks, oldInline)
	newLinks := linksInSharedText(after.diffLinks, newInline)
	for i, j := 0, 0; i < len(oldLinks) || j < len(newLinks); {
		switch {
		case j == len(newLinks) || i < len(oldLinks) && (oldLinks[i].end <= newLinks[j].start || oldLinks[i].start == oldLinks[i].end):
			before.changedLinks = append(before.changedLinks, before.diffLinks[i])
			i++
		case i == len(oldLinks) || newLinks[j].end <= oldLinks[i].start || newLinks[j].start == newLinks[j].end:
			after.changedLinks = append(after.changedLinks, after.diffLinks[j])
			j++
		default:
			if oldLinks[i].uri != newLinks[j].uri {
				before.changedLinks = append(before.changedLinks, before.diffLinks[i])
				after.changedLinks = append(after.changedLinks, after.diffLinks[j])
			}
			i++
			j++
		}
	}
}

// Removing the changed runs gives both lines a shared coordinate system.
// Match links by overlap there so an inserted link does not shift the rest.
func linksInSharedText(links []linkSpan, inline []gitpkg.InlineSegment) []linkSpan {
	if len(links) == 0 || len(inline) == 0 {
		return links
	}
	index, source, shared := 0, 0, 0
	offset := func(at int) int {
		for index < len(inline) {
			segment := inline[index]
			end := source + len(segment.Content)
			if at < end {
				if segment.Changed {
					return shared
				}
				return shared + at - source
			}
			if !segment.Changed {
				shared += len(segment.Content)
			}
			source = end
			index++
		}
		return shared
	}
	mapped := make([]linkSpan, len(links))
	for i, link := range links {
		mapped[i] = linkSpan{start: offset(link.start), end: offset(link.end), uri: link.uri}
	}
	return mapped
}

func (line *markdownLine) linkChanged(token markdownToken) bool {
	i := sort.Search(len(line.changedLinks), func(i int) bool {
		end := line.changedLinks[i].end
		return token.start < end || token.decoration != noDecoration && token.start == end
	})
	if i < len(line.changedLinks) {
		link := line.changedLinks[i]
		return token.uri == link.uri && token.start >= link.start
	}
	return false
}
