// Package mermaidrender renders Mermaid through optional native CLIs.
package mermaidrender

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/crittylabs/critty/v4/internal/rendercache"
	"github.com/crittylabs/critty/v4/internal/renderexec"
	"github.com/crittylabs/critty/v4/internal/renderfont"
	"github.com/crittylabs/critty/v4/internal/toolexec"
)

type command func(context.Context, string, string, string, ...string) ([]byte, error)

type renderKey struct {
	source rendercache.Digest
	dark   bool
}

// Renderer keeps subprocesses and a small result cache within one viewer.
type Renderer struct {
	merman, mmdr string
	fontSelector *renderfont.Selector
	fonts        []string
	run          command
	cache        rendercache.ImageCache[renderKey]
}

// Find resolves a global command override, auto discovery, or explicit off.
func Find(setting, name string) (string, error) {
	if setting == "off" {
		return "", nil
	}
	if setting != "" && setting != "auto" {
		return exec.LookPath(setting)
	}
	path, _ := exec.LookPath(name)
	return path, nil
}

func New(merman, mmdr string, fonts []string) *Renderer {
	merman, _ = Find(merman, "merman-cli")
	mmdr, _ = Find(mmdr, "mmdr")
	return &Renderer{merman: merman, mmdr: mmdr, fontSelector: renderfont.New(), fonts: append([]string(nil), fonts...), run: runCommand}
}

func (r *Renderer) Available() bool {
	return r != nil && (r.merman != "" || r.mmdr != "")
}

// Render tries Merman, then mmdr, accepting only a bounded, decodable PNG.
func (r *Renderer) Render(ctx context.Context, source string, dark, refresh bool) (rendercache.Image, error) {
	key := renderKey{rendercache.Sum([]byte(source)), dark}
	return r.cache.Load(ctx, key, rendercache.DefaultTTL, refresh, func() ([]byte, error) {
		return r.render(ctx, source, dark)
	})
}

func (r *Renderer) render(ctx context.Context, source string, dark bool) ([]byte, error) {
	if source == "" || len(source) > 64<<10 {
		return nil, fmt.Errorf("invalid Mermaid size")
	}
	dir, err := os.MkdirTemp("", "critty-mermaid-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	theme := "default"
	if dark {
		theme = "dark"
	}
	fonts := r.selectFonts(ctx, source)
	out := filepath.Join(dir, "diagram.png")
	var mermanErr error
	if r.merman != "" {
		args := []string{"render", "-", "--format", "png", "--output", out, "--theme", theme, "--background", "transparent", "--quiet", "--operation-timeout-ms", "3000", "--raster-max-width", "4096", "--raster-max-height", "4096", "--raster-max-pixels", "16777216"}
		for _, font := range fonts {
			args = append(args, "--font-file", font)
		}
		if _, mermanErr = r.run(ctx, r.merman, dir, source, args...); mermanErr == nil {
			if data, err := readPNG(out); err == nil {
				return data, nil
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err := os.Remove(out); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if r.mmdr == "" {
		if mermanErr != nil {
			return nil, mermanErr
		}
		return nil, fmt.Errorf("Mermaid renderer unavailable or failed")
	}
	// mmdr has no raster budget flags. Check its natural dimensions before
	// allowing the PNG allocation, using the same source, theme, and fonts.
	args := []string{"--input", "-", "--theme", theme}
	if len(fonts) > 0 && r.fontSelector.Available() {
		// Resolve an installed family matching the source character set.
		// mmdr accepts families through configuration, not explicit font files.
		if family := r.fontSelector.Family(ctx, source); family != "" {
			data, err := json.Marshal(map[string]any{"themeVariables": map[string]string{"fontFamily": family}})
			if err != nil {
				return nil, err
			}
			config := filepath.Join(dir, "config.json")
			if err := os.WriteFile(config, data, 0o600); err != nil {
				return nil, err
			}
			args = append(args, "--configFile", config)
		}
	}
	size, err := r.run(ctx, r.mmdr, dir, source, append(append([]string(nil), args...), "--size")...)
	if err != nil {
		return nil, err
	}
	var bounds struct{ Width, Height float64 }
	if err := json.Unmarshal(size, &bounds); err != nil || !validSize(bounds.Width, bounds.Height) {
		return nil, fmt.Errorf("invalid Mermaid dimensions")
	}
	if _, err := r.run(ctx, r.mmdr, dir, source, append(args, "--outputFormat", "png", "--output", out)...); err != nil {
		return nil, err
	}
	return readPNG(out)
}

func validSize(width, height float64) bool {
	return !math.IsNaN(width) && !math.IsNaN(height) && width > 0 && height > 0 && width <= 4096 && height <= 4096 && math.Ceil(width)*math.Ceil(height) <= 16<<20
}

func (r *Renderer) selectFonts(ctx context.Context, source string) []string {
	if len(r.fonts) > 0 {
		return r.fonts
	}
	return r.fontSelector.Files(ctx, source)
}

func readPNG(path string) ([]byte, error) {
	return renderexec.ReadPNG(path, "Mermaid image", func(width, height int) error {
		if !validSize(float64(width), float64(height)) {
			return fmt.Errorf("invalid Mermaid dimensions")
		}
		return nil
	})
}

func runCommand(ctx context.Context, executable, dir, input string, args ...string) ([]byte, error) {
	return toolexec.Command{Dir: dir, Stdin: strings.NewReader(input)}.Output(ctx, executable, args...)
}
