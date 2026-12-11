package tui

import (
	"bytes"
	"image"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"

	"github.com/crittylabs/critty/v3/internal/icons"
)

type wikiLink struct {
	path, fragment string
}

var wikiBlockID = regexp.MustCompile(`(?:^|[ \t])\^([A-Za-z0-9-]+)[ \t]*$`)

func (line *markdownLine) styleWikiBlock(symbols icons.Set) {
	if line.frontmatter || line.codeBlock || line.headingLevel != 0 || line.tableRow || !strings.ContainsRune(line.source, '^') {
		return
	}
	match := wikiBlockID.FindStringSubmatchIndex(line.source)
	if match == nil {
		return
	}
	start, end := match[2]-1, match[3]
	for _, token := range line.tokens {
		if token.start > start || token.end < end || token.uri != "" ||
			token.style&(markdownCode|markdownHTML|markdownRendered) != 0 || token.text != line.source[token.start:token.end] {
			continue
		}
		line.markBookmark(start, end, line.source[start:end], symbols)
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
	size  image.Point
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
	if embed && imagePath(link.path) && labelStart > targetEnd {
		node.size = parseWikiImageSize(string(bytes.TrimSpace(line[labelStart:labelEnd])))
	}
	node.Init(node)
	reader.Advance(close + 2)
	return node
}

// The height is optional.  A zero point means the embed uses its natural size.
func parseWikiImageSize(value string) image.Point {
	width, height, both := strings.Cut(value, "x")
	w, err := strconv.ParseUint(width, 10, 31)
	if err != nil || w == 0 {
		return image.Point{}
	}
	if !both {
		return image.Pt(int(w), 0)
	}
	h, err := strconv.ParseUint(height, 10, 31)
	if err != nil || h == 0 {
		return image.Point{}
	}
	return image.Pt(int(w), int(h))
}
