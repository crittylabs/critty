package mermaidrender

import (
	"bytes"
	"context"
	"encoding/xml"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// NodeRegion is a source line and a hit area in normalized image coordinates.
type NodeRegion struct {
	Line                     int
	Left, Top, Right, Bottom float64
	ellipse                  bool
	edgeLabel                bool
	polygon                  []point
}

type point struct{ x, y float64 }

// NodeMap holds the clickable regions of one rendered flowchart.
type NodeMap []NodeRegion

func (nodes NodeMap) size() int {
	n := len(nodes) * 80
	for _, region := range nodes {
		n += len(region.polygon) * 16
	}
	return n
}

// LineAt returns a one-based source line, or zero for the background.
func (nodes NodeMap) LineAt(x, y float64) int {
	for _, r := range nodes {
		if x < r.Left || y < r.Top || x > r.Right || y > r.Bottom {
			continue
		}
		if r.ellipse {
			dx := 2*(x-r.Left)/(r.Right-r.Left) - 1
			dy := 2*(y-r.Top)/(r.Bottom-r.Top) - 1
			if dx*dx+dy*dy > 1 {
				continue
			}
		}
		if len(r.polygon) > 0 {
			inside := false
			prev := r.polygon[len(r.polygon)-1]
			for _, p := range r.polygon {
				if (p.y > y) != (prev.y > y) && x < (prev.x-p.x)*(y-p.y)/(prev.y-p.y)+p.x {
					inside = !inside
				}
				prev = p
			}
			if !inside {
				continue
			}
		}
		return r.Line
	}
	return 0
}

// LineAtCell uses the cell center for shapes. A scaled connector label can
// lie entirely between cell centers, so also consider its visible cell area.
func (nodes NodeMap) LineAtCell(col, row, cols, rows int) int {
	if col < 0 || row < 0 || col >= cols || row >= rows {
		return 0
	}
	left, right := float64(col)/float64(cols), float64(col+1)/float64(cols)
	top, bottom := float64(row)/float64(rows), float64(row+1)/float64(rows)
	if line := nodes.LineAt((left+right)/2, (top+bottom)/2); line != 0 {
		return line
	}
	var best float64
	line := 0
	for _, r := range nodes {
		if !r.edgeLabel {
			continue
		}
		area := max(0, min(right, r.Right)-max(left, r.Left)) * max(0, min(bottom, r.Bottom)-max(top, r.Top))
		if area > best {
			best, line = area, r.Line
		}
	}
	return line
}

func (r *Renderer) readNodeMap(ctx context.Context, dir, source, theme string, fonts []string, lines flowSources, data []byte) NodeMap {
	path := filepath.Join(dir, "diagram.svg")
	args := []string{"render", "-", "--format", "svg", "--output", path, "--theme", theme, "--background", "transparent", "--quiet", "--svg-pipeline", "static", "--font-measurement", "native", "--operation-timeout-ms", "3000"}
	for _, font := range fonts {
		args = append(args, "--font-file", font)
	}
	if _, err := r.run(ctx, r.merman, dir, source, args...); err != nil {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return svgNodes(io.LimitReader(f, 4<<20), lines, cfg.Width, cfg.Height)
}

func numbers(s string) []float64 {
	fields := strings.Fields(strings.ReplaceAll(s, ",", " "))
	var nums []float64
	for _, f := range fields {
		n, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil
		}
		nums = append(nums, n)
	}
	return nums
}

// Merman's static flowchart SVG uses translated groups. Skip subtrees with
// other transforms rather than projecting their shapes onto the wrong cells.
func svgNodes(reader io.Reader, lines flowSources, width, height int) NodeMap {
	stack := []nodeFrame{{}}
	dec := xml.NewDecoder(reader)
	var view []float64
	var nodes NodeMap
	for {
		token, err := dec.Token()
		if err == io.EOF && len(stack) == 1 {
			return nodes
		}
		if err != nil {
			return nil
		}
		switch e := token.(type) {
		case xml.StartElement:
			state := stack[len(stack)-1]
			el := svgElement(e)
			if len(stack) == 1 {
				view = numbers(el.attr("viewBox"))
				if e.Name.Local != "svg" || len(view) != 4 || view[2] <= 0 || view[3] <= 0 || math.Abs(view[2]-float64(width)) >= 1 || math.Abs(view[3]-float64(height)) >= 1 {
					return nil
				}
			}
			state = state.child(el, lines)
			if !state.skip && state.edgePair != "" && e.Name.Local == "foreignObject" {
				text, err := elementText(dec)
				if err != nil {
					return nil
				}
				state.line = lines.labels[edgeLabelKey(state.edgePair, text)]
				if region, ok := state.region(el, view); ok && state.line > 0 {
					region.edgeLabel = true
					nodes = append(nodes, region)
				}
				continue
			}
			stack = append(stack, state)
			if state.skip || state.line == 0 {
				continue
			}
			if region, ok := state.region(el, view); ok {
				nodes = append(nodes, region)
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
}

type svgElement xml.StartElement

func (el svgElement) attr(name string) string {
	for _, attr := range el.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

func (el svgElement) number(name string) float64 {
	value := el.attr(name)
	if value == "" {
		return 0
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsInf(n, 0) {
		return math.NaN()
	}
	return n
}

type nodeFrame struct {
	x, y      float64
	line      int
	skip      bool
	edgeGroup bool
	edgePair  string
}

func (state nodeFrame) child(el svgElement, lines flowSources) nodeFrame {
	if tr := el.attr("transform"); tr != "" {
		args, ok := strings.CutPrefix(tr, "translate(")
		args, closed := strings.CutSuffix(args, ")")
		n := numbers(args)
		if !ok || !closed || len(n) < 1 || len(n) > 2 {
			state.skip = true
		} else {
			state.x += n[0]
			if len(n) == 2 {
				state.y += n[1]
			}
		}
	}
	if el.attr("data-et") == "node" {
		state.line = lines.nodes[el.attr("data-id")]
	}
	if el.attr("class") == "edgeLabel" {
		state.edgeGroup = true
	}
	if state.edgeGroup && el.Name.Local == "g" {
		if id := el.attr("data-id"); strings.HasPrefix(id, "L_") {
			if i := strings.LastIndexByte(id, '_'); i > 1 {
				state.edgePair = id[:i]
			}
		}
	}
	return state
}

func (state nodeFrame) region(el svgElement, view []float64) (NodeRegion, bool) {
	if !slices.Contains(strings.Fields(el.attr("class")), "label-container") && el.Name.Local != "foreignObject" {
		return NodeRegion{}, false
	}
	nx := func(x float64) float64 { return (x + state.x - view[0]) / view[2] }
	ny := func(y float64) float64 { return (y + state.y - view[1]) / view[3] }
	r := NodeRegion{Line: state.line}
	switch el.Name.Local {
	case "rect", "foreignObject":
		x, y := el.number("x"), el.number("y")
		r.Left, r.Top, r.Right, r.Bottom = nx(x), ny(y), nx(x+el.number("width")), ny(y+el.number("height"))
	case "circle", "ellipse":
		x, y, rx, ry := el.number("cx"), el.number("cy"), el.number("rx"), el.number("ry")
		if el.Name.Local == "circle" {
			rx, ry = el.number("r"), el.number("r")
		}
		r.Left, r.Top, r.Right, r.Bottom = nx(x-rx), ny(y-ry), nx(x+rx), ny(y+ry)
		r.ellipse = true
	case "polygon":
		coords := numbers(el.attr("points"))
		if len(coords) < 6 || len(coords)%2 != 0 {
			return NodeRegion{}, false
		}
		r.Left, r.Top, r.Right, r.Bottom = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for i := 0; i < len(coords); i += 2 {
			x, y := nx(coords[i]), ny(coords[i+1])
			r.polygon = append(r.polygon, point{x, y})
			r.Left, r.Top, r.Right, r.Bottom = min(r.Left, x), min(r.Top, y), max(r.Right, x), max(r.Bottom, y)
		}
	default:
		return NodeRegion{}, false
	}
	return r, r.Right > r.Left && r.Bottom > r.Top
}

// Collect visible label text through any nested XHTML formatting.
func elementText(dec *xml.Decoder) (string, error) {
	var text strings.Builder
	for depth := 1; depth > 0; {
		token, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "br" {
				text.WriteByte(' ')
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			text.Write(t)
		}
	}
	return text.String(), nil
}
