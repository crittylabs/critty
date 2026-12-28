package tui

import (
	"encoding/xml"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"golang.org/x/net/html"

	"github.com/crittylabs/critty/v4/internal/imageinfo"
	"github.com/crittylabs/critty/v4/internal/svgrender"
)

// Only start and end SVGs in Markdown HTML nodes, so literal examples and
// text in HTML comments or raw-text elements cannot become previews.
func markdownSVGRefs(source string) []markdownImage {
	if !containsHTMLTagPrefix(source, "svg") {
		return nil
	}
	root := markdownReferenceParser.Parse([]byte(source))
	type span struct{ start, end int }
	var ranges []span
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if start, end := markdownHTMLRange(node); end > start && end <= len(source) {
				ranges = append(ranges, span{start, end})
			}
		}
		return ast.WalkContinue, nil
	})
	var refs []markdownImage
	lines := sourceLineCursor{text: source}
	previousEnd, attempts := 0, 0
	for i, part := range ranges {
		start := max(part.start, previousEnd)
		if part.end <= start {
			continue
		}
		tokens := html.NewTokenizer(strings.NewReader(source[start:part.end]))
		for offset := start; ; {
			kind := tokens.Next()
			if kind == html.ErrorToken {
				break
			}
			at := offset
			offset += len(tokens.Raw())
			if at < previousEnd || kind != html.StartTagToken && kind != html.SelfClosingTagToken {
				continue
			}
			name, _ := tokens.TagName()
			if string(name) != "svg" {
				continue
			}
			if attempts == 64 {
				return refs
			}
			attempts++
			end := at + svgRootLength(source[at:min(len(source), at+maxPreviewBytes)])
			if end == at {
				continue
			}
			for _, boundary := range ranges[i:] {
				if end <= boundary.start {
					break
				}
				if end > boundary.end {
					continue
				}
				body := source[at:end]
				if w, h, err := svgrender.PreviewSize([]byte(body)); err == nil {
					line, _ := lines.position(end - 1)
					refs = append(refs, markdownImage{line: line, svgSource: body, previewSide: previewSide{
						info: imageinfo.Info{Width: w, Height: h, Format: "SVG"},
					}})
				}
				previousEnd = end
				break
			}
		}
	}
	return refs
}

// XML token offsets delimit the root without matching tag-like text in an
// attribute, comment, or CDATA section. PreviewSize validates the fragment.
func svgRootLength(source string) int {
	decoder := xml.NewDecoder(strings.NewReader(source))
	depth := 0
	for {
		token, err := decoder.Token()
		if err != nil {
			return 0
		}
		switch token.(type) {
		case xml.StartElement:
			depth++
			if depth > 128 {
				return 0
			}
		case xml.EndElement:
			depth--
			if depth == 0 {
				return int(decoder.InputOffset())
			}
		}
	}
}
