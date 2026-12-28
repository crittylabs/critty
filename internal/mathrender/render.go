// Package mathrender turns TeX expressions into bounded PNG previews using optional CLIs.
package mathrender

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/crittylabs/critty/v4/internal/rendercache"
	"github.com/crittylabs/critty/v4/internal/renderexec"
	"github.com/crittylabs/critty/v4/internal/toolexec"

	"golang.org/x/image/draw"
)

type command func(context.Context, string, string, string, ...string) error

// Renderer caches a bounded set of results for one viewer session.
type Renderer struct {
	ratex, latex, dvipng string
	restricted           bool
	run                  command
	cache                rendercache.ImageCache[renderKey]
}

type renderKey struct {
	formula      rendercache.Digest
	inline, dark bool
}

// New detects optional renderers on PATH unless RaTeX is disabled or overridden.
func New(ratex string) *Renderer {
	return newRenderer(context.Background(), ratex, false)
}

// NewRestricted probes RaTeX outside the project and disables the TeX toolchain.
func NewRestricted(ratex, root string) *Renderer {
	return newRenderer(toolexec.Restrict(context.Background(), root), ratex, true)
}

func newRenderer(ctx context.Context, ratex string, restricted bool) *Renderer {
	switch ratex {
	case "", "auto":
		ratex, _ = findRaTeX(ctx, "")
	case "off":
		ratex = ""
	}
	latex, _ := exec.LookPath("latex")
	dvipng, _ := exec.LookPath("dvipng")
	return &Renderer{ratex: ratex, latex: latex, dvipng: dvipng, restricted: restricted, run: runCommand}
}

// FindRaTeX resolves an override or verifies the PNG CLI advertised by render.
// The help check distinguishes its generic command name from unrelated tools.
func FindRaTeX(setting string) (string, error) {
	return findRaTeX(context.Background(), setting)
}

func findRaTeX(ctx context.Context, setting string) (string, error) {
	if setting == "off" {
		return "", nil
	}
	if setting != "" && setting != "auto" {
		return exec.LookPath(setting)
	}
	path, err := exec.LookPath("render")
	if err != nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	data, err := toolexec.Command{}.Output(ctx, path, "--help")
	if err != nil {
		return "", fmt.Errorf("render help: %w", err)
	}
	for _, feature := range []string{"Read formulas from", "Write PNGs", "--dpr", "--inline"} {
		if !strings.Contains(string(data), feature) {
			return "", fmt.Errorf("render on PATH does not advertise the RaTeX PNG CLI")
		}
	}
	return path, nil
}

func (r *Renderer) Available() bool {
	return r != nil && (r.ratex != "" || r.latex != "" && r.dvipng != "")
}

var ErrLaTeXRestricted = errors.New("LaTeX requires project trust")

func (r *Renderer) canUseRaTeX(formula string) bool {
	return r.ratex != "" && !strings.ContainsAny(formula, "\r\n")
}

// SkipsLaTeX reports a known restriction even before the terminal requests pixels.
func (r *Renderer) SkipsLaTeX(formula string) bool {
	return r != nil && r.restricted && r.latex != "" && r.dvipng != "" && !r.canUseRaTeX(formula)
}

// Render preserves physical newlines and uses LaTeX when RaTeX is inapplicable
// or fails, including when its output is not a valid bounded PNG.
func (r *Renderer) Render(ctx context.Context, formula string, inline, dark, refresh bool) (rendercache.Image, error) {
	key := renderKey{rendercache.Sum([]byte(formula)), inline, dark}
	return r.cache.Load(ctx, key, rendercache.DefaultTTL, refresh, func() ([]byte, error) {
		return r.render(ctx, formula, inline, dark)
	})
}

func (r *Renderer) render(ctx context.Context, formula string, inline, dark bool) ([]byte, error) {
	if len(formula) == 0 || len(formula) > 16<<10 {
		return nil, fmt.Errorf("invalid math size")
	}
	dir, err := os.MkdirTemp("", "critty-math-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	color, rgb := "#000000", "0 0 0"
	if dark {
		color, rgb = "#ffffff", "1 1 1"
	}
	var ratexErr error
	if r.canUseRaTeX(formula) {
		out := filepath.Join(dir, "ratex")
		args := []string{"--output-dir", out, "--font-size", "32", "--dpr", "4", "--padding", "6", "--color", color, "--background-color", "transparent"}
		if inline {
			args = append(args, "--inline")
		}
		if ratexErr = r.run(ctx, r.ratex, dir, formula+"\n", args...); ratexErr == nil {
			entries, err := os.ReadDir(out)
			if err == nil && len(entries) == 1 && !entries[0].IsDir() {
				if normalized, err := readMathPNG(filepath.Join(out, entries[0].Name()), inline); err == nil {
					return normalized, nil
				}
			}
		}
	}
	if r.latex == "" || r.dvipng == "" {
		if ratexErr != nil {
			return nil, ratexErr
		}
		return nil, fmt.Errorf("math renderer unavailable")
	}
	if r.restricted {
		return nil, ErrLaTeXRestricted
	}
	style := "\\displaystyle "
	if inline {
		style = "\\textstyle "
	}
	body := "$" + style + formula + "\n$"
	if !inline && displayEnvironment(formula) {
		body = formula
	}
	source := "\\documentclass{article}\n\\usepackage{amsmath,amssymb}\n\\pagestyle{empty}\n\\begin{document}\n" + body + "\n\\end{document}\n"
	if err := os.WriteFile(filepath.Join(dir, "formula.tex"), []byte(source), 0o600); err != nil {
		return nil, err
	}
	if err := r.run(ctx, r.latex, dir, "", "-no-shell-escape", "-halt-on-error", "-interaction=nonstopmode", "formula.tex"); err != nil {
		return nil, err
	}
	if err := r.run(ctx, r.dvipng, dir, "", "--nogs", "-D", "920", "--gamma", "1", "-T", "tight", "-bg", "Transparent", "-fg", "rgb "+rgb, "-o", "formula.png", "formula.dvi"); err != nil {
		return nil, err
	}
	return readMathPNG(filepath.Join(dir, "formula.png"), inline)
}

// These environments enter display math themselves.  Inner environments such
// as aligned, gathered, and matrices still need the surrounding math mode.
func displayEnvironment(formula string) bool {
	body := strings.TrimSpace(formula)
	for _, name := range []string{"equation", "eqnarray", "align", "alignat", "flalign", "gather", "multline"} {
		if strings.HasPrefix(body, "\\begin{"+name+"}") || strings.HasPrefix(body, "\\begin{"+name+"*}") {
			return true
		}
	}
	return false
}

// Both engines rasterize at four times the target size.  Use one resampler
// and padding instead of mixing their native antialiasing/padding.
func normalizePNG(source image.Image, inline bool) ([]byte, error) {
	ink := inkBounds(source)
	if ink.Empty() {
		return nil, fmt.Errorf("empty math image")
	}
	size := image.Pt((ink.Dx()+3)/4, (ink.Dy()+3)/4)
	padding := image.Pt(3, 3)
	if inline {
		padding.X = 0
	}
	out := image.NewNRGBA(image.Rectangle{Max: size.Add(padding.Mul(2))})
	draw.CatmullRom.Scale(out, image.Rectangle{Min: padding, Max: padding.Add(size)}, source, ink, draw.Src, nil)
	// Thin rules can cover less than one pixel after resampling.  Raise their
	// coverage without changing glyph bounds or the light/dark foreground.
	for i := 3; i < len(out.Pix); i += 4 {
		out.Pix[i] = uint8(math.Round(255 * math.Sqrt(float64(out.Pix[i])/255)))
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, out); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

// Only the outermost nontransparent pixels of each row affect the crop.
func inkBounds(source image.Image) image.Rectangle {
	bounds := source.Bounds()
	var ink image.Rectangle
	visible := func(x, y int) bool {
		_, _, _, a := source.At(x, y).RGBA()
		return a != 0
	}
	if img, ok := source.(image.RGBA64Image); ok {
		visible = func(x, y int) bool { return img.RGBA64At(x, y).A != 0 }
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		left, right := bounds.Min.X, bounds.Max.X
		for left < right && !visible(left, y) {
			left++
		}
		if left == right {
			continue
		}
		for right > left+1 && !visible(right-1, y) {
			right--
		}
		ink = ink.Union(image.Rect(left, y, right, y+1))
	}
	return ink
}

func readMathPNG(path string, inline bool) ([]byte, error) {
	source, err := renderexec.DecodePNG(path, "math image", func(width, height int) error {
		if width <= 0 || height <= 0 || width > (16<<20)/height {
			return fmt.Errorf("math image exceeds 16 megapixels")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return normalizePNG(source, inline)
}

func runCommand(ctx context.Context, executable, dir, input string, args ...string) error {
	env := []string{"openin_any=p", "openout_any=p", "TEXMFOUTPUT=" + dir, "TEXMFVAR=" + dir, "MKTEXPK=0", "MKTEXTFM=0"}
	return toolexec.Command{Dir: dir, Stdin: strings.NewReader(input), Env: env}.Run(ctx, executable, args...)
}
