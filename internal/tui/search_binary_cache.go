package tui

import (
	"bufio"
	"os"
	"sync"
	"time"

	"github.com/crittylabs/critty/v4/internal/rendercache"
)

const searchBinaryTTL = 30 * time.Second

// Cache only binary prefixes.  Overlapping search commands can share these
// decisions without retaining file contents.
type searchBinaryCache struct {
	mu    sync.Mutex
	files rendercache.Cache[string, os.FileInfo]
}

func (c *searchBinaryCache) contains(path string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	cached, ok := c.files.Get(path)
	c.mu.Unlock()
	if !ok {
		return false
	}
	current, err := os.Stat(path)
	return err == nil && sameViewFile(current, cached)
}

func (c *searchBinaryCache) allows(path string) bool {
	if c.contains(path) {
		return false
	}
	file, info, err := openViewFile(path)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	unsupported, err := probeViewText(bufio.NewReaderSize(file, viewTextProbeBytes))
	if unsupported {
		c.remember(path, info)
	}
	return err == nil && !unsupported
}

func (c *searchBinaryCache) remember(path string, info os.FileInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files.Store(path, info, len(path), searchBinaryTTL, nil)
}
