package tui

import (
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/yuin/goldmark/v2/ast"
	"golang.org/x/net/html"
)

var htmlSpanKind = ast.NewNodeKind("HTMLSpan")

// htmlSpanNode is a matched pair of inline HTML tags that changes how its
// content looks.  The tags themselves are hidden like Markdown markup.
type htmlSpanNode struct {
	ast.BaseInline
	tag                                  string
	start, contentStart, contentEnd, end int
	href, anchor, title                  string
}

func (n *htmlSpanNode) Kind() ast.NodeKind        { return htmlSpanKind }
func (n *htmlSpanNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

const (
	htmlQuoteOpen  = "“"
	htmlQuoteClose = "”"
)

// Each element maps to the terminal attribute closest to its usual browser
// rendering.  Elements with no entry stay visible as tags.
var htmlSpanStyles = map[string]markdownStyle{
	"i": markdownItalic, "em": markdownItalic, "var": markdownItalic, "dfn": markdownItalic,
	"b": markdownBold, "strong": markdownBold,
	"big": markdownBold | markdownShaded,
	"u":   markdownUnderline, "ins": markdownUnderline,
	"s": markdownStrikethrough, "del": markdownStrikethrough, "strike": markdownStrikethrough,
	"mark": markdownMarked,
	"code": markdownCode, "samp": markdownCode, "tt": markdownCode,
	"small": markdownFaint, "rt": markdownFaint,
	"abbr": markdownUnderline,
	"time": markdownTimestamp,
	"q":    0, "a": 0, "ruby": 0, "rp": 0,
}

func (n *htmlSpanNode) style() markdownStyle { return htmlSpanStyles[n.tag] }

type htmlSpanOpening struct {
	node *ast.RawHTML
	tag  string
}

// Pair only HTML tokens already recognized by the Markdown parser, after
// keyboard and script elements have claimed theirs.  Unmatched tags and
// empty anchors, which become bookmarks on their own, stay as raw HTML.
func groupHTMLSpans(parent ast.Node, source []byte) {
	var openings []htmlSpanOpening
	for n := parent.FirstChild(); n != nil; {
		next := n.NextSibling()
		groupHTMLSpans(n, source)
		raw, ok := n.(*ast.RawHTML)
		if !ok {
			n = next
			continue
		}
		tag, kind := markdownInlineHTMLTag(raw.Value.Str(source))
		if _, styled := htmlSpanStyles[tag]; !styled {
			n = next
			continue
		}
		switch kind {
		case html.StartTagToken:
			openings = append(openings, htmlSpanOpening{raw, tag})
		case html.EndTagToken:
			i := len(openings) - 1
			for i >= 0 && openings[i].tag != tag {
				i--
			}
			if i < 0 {
				break
			}
			open := openings[i].node
			openings = openings[:i]
			a, b := open.Value.Indices(), raw.Value.Indices()
			span := &htmlSpanNode{tag: tag, start: a[0].Start, contentStart: a[len(a)-1].Stop, contentEnd: b[0].Start, end: b[len(b)-1].Stop}
			content := string(source[span.contentStart:span.contentEnd])
			attributes := htmlTagAttributes(string(source[span.start:span.contentStart]))
			switch tag {
			case "a":
				span.href, span.anchor = attributes["href"], attributes["id"]
				if span.anchor == "" {
					span.anchor = attributes["name"]
				}
				if span.href == "" && strings.TrimSpace(content) == "" {
					n = next
					continue
				}
			case "abbr":
				span.title = attributes["title"]
			case "time":
				// Only a full timestamp is worth coloring; other
				// contents keep their tags.
				if !isoTimestamp(content) {
					n = next
					continue
				}
			}
			span.Init(span)
			parent.InsertBefore(open, span)
			for child := open.NextSibling(); child != raw; {
				following := child.NextSibling()
				parent.RemoveChild(child)
				span.AppendChild(child)
				child = following
			}
			parent.RemoveChild(open)
			parent.RemoveChild(raw)
		}
		n = next
	}
}

func htmlTagAttributes(tag string) map[string]string {
	z := html.NewTokenizer(strings.NewReader(tag))
	if z.Next() != html.StartTagToken {
		return nil
	}
	attributes := make(map[string]string)
	for _, more := z.TagName(); more; {
		var key, value []byte
		key, value, more = z.TagAttr()
		if _, seen := attributes[string(key)]; !seen {
			attributes[string(key)] = string(value)
		}
	}
	return attributes
}

// isoTimestamp reports whether value is an ISO 8601 date followed by a time,
// as table cells require before coloring one.
func isoTimestamp(value string) bool {
	const dateLen = len(time.DateOnly)
	if len(value) <= dateLen || !tableISOTime.MatchString(value[dateLen:]) {
		return false
	}
	_, err := time.Parse(time.DateOnly, value[:dateLen])
	return err == nil
}

// isoTimeZone returns where the zone designator of a timestamp starts.
func isoTimeZone(value string) int {
	const dateLen = len(time.DateOnly)
	if zone := strings.IndexAny(value[dateLen:], "Z+-"); zone >= 0 {
		return dateLen + zone
	}
	return len(value)
}

func markdownMarkColor() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#A8510A"), lipgloss.Color("#F2A65A"))
}

func markdownShade() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#E3E7EC"), lipgloss.Color("#353C47"))
}

// focusedMarkdownShade keeps shaded text apart from the cursor line.
func focusedMarkdownShade() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#EDF1F6"), lipgloss.Color("#242A35"))
}
