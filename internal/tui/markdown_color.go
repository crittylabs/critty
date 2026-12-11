package tui

import (
	"image/color"
	"strconv"
	"strings"

	colorful "github.com/lucasb-eyer/go-colorful"
	"github.com/yuin/goldmark/v2/ast"
)

const markdownColorDot = "●"

// Store RGB plus one so that zero means no swatch and black is still valid.
type markdownColorSwatch uint32

func (s markdownColorSwatch) color() color.RGBA {
	rgb := uint32(s - 1)
	return color.RGBA{R: uint8(rgb >> 16), G: uint8(rgb >> 8), B: uint8(rgb), A: 255}
}

func newMarkdownColorSwatch(r, g, b uint8) markdownColorSwatch {
	return markdownColorSwatch(uint32(r)<<16|uint32(g)<<8|uint32(b)) + 1
}

func markdownCodeColor(node *ast.CodeSpan, source []byte) markdownColorSwatch {
	indices := node.Value.Indices()
	if len(indices) != 1 {
		return 0
	}
	pos := indices[0]
	return parseCodeColor(string(source[pos.Start:pos.Stop]))
}

func parseCodeColor(value string) markdownColorSwatch {
	if strings.TrimSpace(value) != value {
		return 0
	}
	if (len(value) == 4 || len(value) == 7) && value[0] == '#' {
		rgb, err := strconv.ParseUint(value[1:], 16, 24)
		if err != nil {
			return 0
		}
		if len(value) == 4 {
			return newMarkdownColorSwatch(uint8(rgb>>8)*17, uint8(rgb>>4&15)*17, uint8(rgb&15)*17)
		}
		return markdownColorSwatch(rgb) + 1
	}
	function, rest, ok := strings.Cut(value, "(")
	if !ok || !strings.HasSuffix(rest, ")") {
		return 0
	}
	channels := strings.Split(rest[:len(rest)-1], ",")
	if len(channels) != 3 {
		return 0
	}
	switch strings.ToLower(function) {
	case "rgb":
		var rgb [3]uint8
		for i, channel := range channels {
			value, err := strconv.ParseUint(strings.TrimSpace(channel), 10, 8)
			if err != nil {
				return 0
			}
			rgb[i] = uint8(value)
		}
		return newMarkdownColorSwatch(rgb[0], rgb[1], rgb[2])
	case "hsl":
		hue, ok := markdownColorNumber(strings.TrimSpace(channels[0]), 360)
		if !ok {
			return 0
		}
		saturation, ok := markdownColorPercent(channels[1])
		if !ok {
			return 0
		}
		lightness, ok := markdownColorPercent(channels[2])
		if !ok {
			return 0
		}
		r, g, b := colorful.Hsl(hue, saturation, lightness).RGB255()
		return newMarkdownColorSwatch(r, g, b)
	}
	return 0
}

func markdownColorPercent(channel string) (float64, bool) {
	number, ok := strings.CutSuffix(strings.TrimSpace(channel), "%")
	if !ok {
		return 0, false
	}
	value, ok := markdownColorNumber(number, 100)
	return value / 100, ok
}

func markdownColorNumber(number string, limit float64) (float64, bool) {
	if strings.Trim(number, "+-.0123456789") != "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(number, 64)
	return value, err == nil && value >= 0 && value <= limit
}
