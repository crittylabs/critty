package tui

import (
	"bytes"
	"fmt"
	"image"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/crittylabs/critty/v4/internal/imageinfo"
	"github.com/crittylabs/critty/v4/internal/rendercache"
)

// The UI remembers dimensions by source, even after the pixels change.
// Background loaders share transmissions only for identical content.
type previewCache struct {
	info          rendercache.Cache[previewInfoKey, imageinfo.Info]
	mu            sync.Mutex
	transmissions rendercache.Cache[transmissionKey, cachedTransmission]
}

type previewInfoKey struct {
	path, url                string
	before                   bool
	svg                      rendercache.Digest
	renderLine, renderColumn int
	renderKind               renderedKind
	renderInline             bool
}

func (d imageDisplay) cachedPreviewInfo(key previewInfoKey) imageinfo.Info {
	if d.cache == nil {
		return imageinfo.Info{}
	}
	info, _ := d.cache.info.Get(key)
	return info
}

func (d *imageDisplay) rememberPreviewInfo(key previewInfoKey, info imageinfo.Info) {
	if d.cache == nil {
		d.cache = &previewCache{}
	}
	d.cache.info.Store(key, info, 0, rendercache.Forever, nil)
}

type transmissionKey struct {
	digest rendercache.Digest
	tmux   bool
	// Only math is padded to the terminal grid before transmission.
	mathCell cellSize
	inline   bool
}

type cachedTransmission struct {
	info           imageinfo.Info
	width, height  int
	prefix, suffix string
}

func (c *previewCache) reuse(key transmissionKey, msg *imageLoadedMsg) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	cached, ok := c.transmissions.Get(key)
	c.mu.Unlock()
	if !ok {
		return false
	}
	msg.info, msg.width, msg.height = cached.info, cached.width, cached.height
	msg.id = newImageID()
	msg.sequence = cached.prefix + strconv.Itoa(msg.id) + cached.suffix
	return true
}

func (c *previewCache) remember(key transmissionKey, msg imageLoadedMsg, bytes int) {
	if c == nil {
		return
	}
	// Kitty puts the image ID in the first chunk's control data.  Keep
	// the encoder's chunking and tmux wrapping, but never reuse an ID.
	prefix, suffix, ok := strings.Cut(msg.sequence, "i="+strconv.Itoa(msg.id))
	if !ok {
		return
	}
	cached := cachedTransmission{
		info: msg.info, width: msg.width, height: msg.height,
		prefix: prefix + "i=", suffix: suffix,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.transmissions.Store(key, cached, bytes, rendercache.DefaultTTL, nil)
}

func decodePreview(data []byte) (image.Image, imageinfo.Info, error) {
	if len(data) > maxPreviewBytes {
		return nil, imageinfo.Info{}, fmt.Errorf("image exceeds 5 MiB")
	}
	info, err := imageinfo.Read(data)
	if err != nil {
		return nil, info, err
	}
	if info.Width <= 0 || info.Height <= 0 || info.Width > maxPreviewPixels/info.Height {
		return nil, info, fmt.Errorf("image exceeds 16 megapixels")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, info, err
}

func (d imageDisplay) encode(data []byte, msg imageLoadedMsg) imageLoadedMsg {
	if msg.err != nil {
		return msg
	}
	if msg.digest == (rendercache.Digest{}) {
		msg.digest = rendercache.Sum(data)
	}
	if msg.managesPreview() && msg.refresh && msg.digest == msg.previousDigest {
		msg.unchanged = true
		return msg
	}
	key := transmissionKey{digest: msg.digest, tmux: d.tmux}
	if msg.rendered && msg.renderKind == renderedMath {
		key.mathCell, key.inline = mathCell(d.cell), msg.renderInline
	}
	if d.cache.reuse(key, &msg) {
		return msg
	}
	img, info, err := decodePreview(data)
	msg.info, msg.err = info, err
	if err != nil {
		return msg
	}
	if key.mathCell.known() {
		img = centerMath(img, key.mathCell, key.inline)
	}
	msg.id = newImageID()
	msg.width, msg.height = img.Bounds().Dx(), img.Bounds().Dy()
	var out strings.Builder
	msg.err = kitty.EncodeGraphics(&out, img, &kitty.Options{ID: msg.id, Action: kitty.Transmit, Format: kitty.PNG, Transmission: kitty.Direct, Quiet: 2, Chunk: true, ChunkFormatter: d.wrap})
	if msg.err == nil {
		msg.sequence = out.String()
		d.cache.remember(key, msg, out.Cap())
	}
	return msg
}

func (d imageDisplay) encodeGenerated(image rendercache.Image, msg imageLoadedMsg) imageLoadedMsg {
	msg.digest = image.Digest
	return d.encode(image.Data, msg)
}
