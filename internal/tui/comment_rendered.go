package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v3"
)

type commentBodyKey struct {
	body, language string
}

type commentRenderedBody struct {
	source *markdownSource
	refs   []markdownImage
}

func (m *AppModel) commentSuggestionLexer() chroma.Lexer {
	if len(m.tabs) == 0 {
		return nil
	}
	t := m.tab()
	if t.lexer != nil {
		return t.lexer
	}
	source := ""
	if t.doc != nil {
		source = t.doc.Content
	}
	return t.codeLexer(source)
}

func (m *AppModel) parsedComment(body string, lexer chroma.Lexer) *commentRenderedBody {
	if m.renderedBodies == nil {
		m.renderedBodies = make(map[commentBodyKey]*commentRenderedBody)
	}
	key := commentBodyKey{body: body}
	if lexer != nil {
		key.language = lexer.Config().Name
	}
	cached := m.renderedBodies[key]
	if cached == nil {
		cached = &commentRenderedBody{source: parseMarkdownContent(strings.Split(body, "\n"), nil, m.syntax, m.icons, false, lexer)}
		for i := range cached.source.lines {
			linkCommentURLsAfterPunctuation(&cached.source.lines[i])
		}
		if strings.Contains(body, "$") || strings.Contains(body, "mermaid") {
			cached.refs = m.renderedRefs(body, lexer)
		}
		if len(m.renderedBodies) >= 128 {
			clear(m.renderedBodies)
		}
		m.renderedBodies[key] = cached
	}
	return cached
}

// Goldmark's bare URL extension recognizes ASCII Markdown delimiters. Use
// the same scanner at other punctuation boundaries in rendered comments.
func linkCommentURLsAfterPunctuation(line *markdownLine) {
	if line.codeBlock || !strings.Contains(line.source, "http") {
		return
	}
	var links []linkSpan
	for _, token := range line.tokens {
		if token.uri != "" || token.style&markdownCode != 0 || token.syntax != 0 ||
			token.start >= token.end || token.end > len(line.source) ||
			token.text != line.source[token.start:token.end] {
			continue
		}
		for offset := token.start; offset < token.end; {
			next := strings.Index(line.source[offset:token.end], "http")
			if next < 0 {
				break
			}
			start := offset + next
			offset = start + len("http")
			preceding, _ := utf8.DecodeLastRuneInString(line.source[:start])
			if preceding == '\\' || !(unicode.IsPunct(preceding) || unicode.IsSymbol(preceding) || unicode.IsSpace(preceding)) {
				continue
			}
			tail := line.source[start:token.end]
			if !strings.HasPrefix(tail, "https://") && !strings.HasPrefix(tail, "http://") {
				continue
			}
			refs := markdownLinkRefs(tail)
			if len(refs) == 0 || refs[0].line != 1 || refs[0].start != 0 {
				continue
			}
			ref := refs[0]
			if uri, ok := webImageURL(ref.destination); ok {
				links = append(links, linkSpan{start: start, end: start + ref.end, uri: uri})
				offset = start + ref.end
			}
		}
	}
	line.tokens = linkedMarkdownTokens(line.tokens, links)
}

func (m *AppModel) commentRenderedDisplay(body string, width int, show bool, suggestion ...chroma.Lexer) *markdownSource {
	lexer := m.commentSuggestionLexer()
	if len(suggestion) > 0 {
		lexer = suggestion[0]
	}
	cached := m.parsedComment(body, lexer)
	cached.source.updateImageMarks(func(uri string, local bool) string {
		target, _ := m.commentImageTarget(uri)
		side := m.commentImages[commentImageKey{target: target, width: width}]
		if local {
			return localImageSuffix(m.icons, side)
		}
		return remoteImageMark(m.icons, m.remoteImages.Allows(target.url), side)
	})
	clear(cached.source.previewBlocks)
	for i := range cached.source.lines {
		cached.source.lines[i].previewTokens = nil
		cached.source.lines[i].previewHidden = false
		cached.source.lines[i].previewScroll = nil
		cached.source.lines[i].previewWidth = width
	}
	if !show {
		return cached.source
	}
	refs := make([]markdownImage, 0, len(cached.refs))
	for _, ref := range cached.refs {
		previewWidth := width
		if ref.renderBelow {
			previewWidth = max(1, width-2)
		}
		key := commentImageKey{width: previewWidth, renderKind: ref.renderKind, renderBody: ref.renderBody, inline: ref.renderInline, dark: terminalIsDark}
		if side := m.commentImageSide(key); side != nil {
			if ref.renderBelow {
				if m.images.enabled && !side.failed && side.image != nil && side.image.ready && ref.line <= len(cached.source.lines) {
					if cached.source.previewBlocks == nil {
						cached.source.previewBlocks = make(map[int][]string)
					}
					cached.source.previewBlocks[ref.line] = append(cached.source.previewBlocks[ref.line], side.image.placeholder())
				}
				continue
			}
			ref.previewSide = *side
			refs = append(refs, ref)
		}
	}
	if m.images.enabled {
		projectRenderedDisplay(cached.source, refs, 0)
	}
	return cached.source
}
