package rendercache

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"
)

// Digest identifies the content of a preview independently of its source key.
type Digest [sha256.Size]byte

func Sum(data []byte) Digest {
	return sha256.Sum256(data)
}

type Image struct {
	Data   []byte
	Digest Digest
}

type cachedImage struct {
	image Image
	err   error
}

func (c cachedImage) same(other cachedImage) bool {
	sameError := c.err == nil && other.err == nil ||
		c.err != nil && other.err != nil && c.err.Error() == other.err.Error()
	return sameError && c.image.Digest == other.image.Digest
}

// ImageCache retains the output digest along with the rendered bytes. It is
// ready to use at its zero value, runs one evaluation at a time, and must not
// be copied after use.
type ImageCache[K comparable] struct {
	mu      sync.Mutex
	results Cache[K, cachedImage]
}

// Load returns a cached image, or evaluates it when missing or explicitly
// refreshed. A canceled evaluation is returned without being cached.
func (c *ImageCache[K]) Load(ctx context.Context, key K, ttl time.Duration, refresh bool, render func() ([]byte, error)) (Image, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !refresh {
		if cached, ok := c.results.Get(key); ok {
			return cached.image, cached.err
		}
	}
	data, err := render()
	result := cachedImage{Image{Data: data, Digest: Sum(data)}, err}
	if ctx.Err() == nil {
		result = c.results.Store(key, result, len(data), ttl, result.same)
	}
	return result.image, result.err
}
