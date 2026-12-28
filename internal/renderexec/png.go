// Package renderexec validates PNG output from preview converters.
package renderexec

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
)

const maxPNGBytes = 5 << 20

// ReadPNG returns a generated file only if it is at most 5 MiB, its dimensions
// pass check before any pixels are allocated, and it decodes completely. The
// label names the preview in size errors.
func ReadPNG(path, label string, check func(width, height int) error) ([]byte, error) {
	data, err := readPNG(path, label, check)
	if err != nil {
		return nil, err
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	return data, nil
}

// DecodePNG applies the same limits as ReadPNG and returns the decoded pixels.
func DecodePNG(path, label string, check func(width, height int) error) (image.Image, error) {
	data, err := readPNG(path, label, check)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}

func readPNG(path, label string, check func(width, height int) error) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPNGBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPNGBytes {
		return nil, fmt.Errorf("%s exceeds 5 MiB", label)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if err := check(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	return data, nil
}
