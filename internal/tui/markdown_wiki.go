package tui

import (
	"bytes"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

type wikiLink struct {
	path, fragment string
}

var wikiBlockID = regexp.MustCompile(`(?:^|[ \t])\^([A-Za-z0-9-]+)[ \t]*$`)

func (line *markdownLine) styleWikiBlock() {
	if line.frontmatter || line.codeBlock || line.headingLevel != 0 || line.tableRow || !strings.ContainsRune(line.source, '^') {
		return
	}
	match := wikiBlockID.FindStringSubmatchIndex(line.source)
	if match == nil {
		return
	}
	start, end := match[2]-1, match[3]
	for i, token := range line.tokens {
		if token.start > start || token.end < end || token.uri != "" ||
			token.style&(markdownCode|markdownHTML|markdownRendered) != 0 || token.text != line.source[token.start:token.end] {
			continue
		}
		parts := make([]markdownToken, 0, 3)
		if token.start < start {
			before := token
			before.end, before.sourceEnd, before.text = start, start, line.source[token.start:start]
			parts = append(parts, before)
		}
		mark := token
		mark.start, mark.end, mark.sourceEnd, mark.text = start, end, end, line.source[start:end]
		mark.style |= markdownDelimiter
		parts = append(parts, mark)
		if end < token.end {
			after := token
			after.start, after.text = end, line.source[end:token.end]
			parts = append(parts, after)
		}
		line.tokens = slices.Replace(line.tokens, i, i+1, parts...)
		line.wikiBlock = line.source[start+1 : end]
		return
	}
}

const wikiLinkPrefix = "critty://wiki?"
const wikiEmbedPrefix = "critty://wiki-embed?"

func isWikiLinkURI(uri string) bool {
	return strings.HasPrefix(uri, wikiLinkPrefix) || strings.HasPrefix(uri, wikiEmbedPrefix)
}

func (link wikiLink) uri() string {
	return wikiLinkPrefix + link.query()
}

func (link wikiLink) query() string {
	return url.Values{"path": {link.path}, "fragment": {link.fragment}}.Encode()
}

func wikiLinkFromURI(uri string) (wikiLink, bool) {
	raw, ok := strings.CutPrefix(uri, wikiLinkPrefix)
	if !ok {
		raw, ok = strings.CutPrefix(uri, wikiEmbedPrefix)
	}
	if !ok {
		return wikiLink{}, false
	}
	values, err := url.ParseQuery(raw)
	link := wikiLink{path: values.Get("path"), fragment: values.Get("fragment")}
	return link, err == nil && (link.path != "" || link.fragment != "")
}

type wikiLinkNode struct {
	ast.BaseInline
	link  wikiLink
	span  markdownMarkup
	embed bool
}

func (n *wikiLinkNode) uri() string {
	if n.embed {
		return wikiEmbedPrefix + n.link.query()
	}
	return n.link.uri()
}

var wikiLinkKind = ast.NewNodeKind("WikiLink")

func (n *wikiLinkNode) Kind() ast.NodeKind        { return wikiLinkKind }
func (n *wikiLinkNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type markdownWikiLinkParser struct{}

func (markdownWikiLinkParser) Trigger() []byte { return []byte{'[', '!'} }

func (markdownWikiLinkParser) Parse(_ ast.Node, reader text.Reader, context parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	embed := bytes.HasPrefix(line, []byte("![["))
	open := 2
	if embed {
		open++
	}
	if !embed && (!bytes.HasPrefix(line, []byte("[[")) || reader.PrecedingCharacter() == '!') || context.IsInLinkLabel() {
		return nil
	}
	labelStart := open
	close := open + bytes.IndexAny(line[open:], "[]\r\n")
	if close < open || close+1 >= len(line) || line[close] != ']' || line[close+1] != ']' {
		return nil
	}
	targetEnd := close
	if pipe := bytes.IndexByte(line[open:close], '|'); pipe >= 0 {
		targetEnd = open + pipe
		labelStart = targetEnd + 1
		// A table cell escapes the separator so the table parser keeps it.
		if targetEnd > open && line[targetEnd-1] == '\\' {
			targetEnd--
		}
	}
	target := strings.TrimSpace(string(line[open:targetEnd]))
	path, fragment, _ := strings.Cut(target, "#")
	link := wikiLink{path: strings.TrimSpace(path), fragment: strings.TrimSpace(fragment)}
	if link.path == "" && link.fragment == "" {
		return nil
	}
	labelEnd := close
	if len(bytes.TrimSpace(line[labelStart:labelEnd])) == 0 {
		labelStart, labelEnd = open, targetEnd
	}
	start := segment.Start
	node := &wikiLinkNode{link: link, embed: embed, span: markdownMarkup{
		start: start, contentStart: start + labelStart, contentEnd: start + labelEnd, end: start + close + 2, link: true,
	}}
	node.Init(node)
	reader.Advance(close + 2)
	return node
}
