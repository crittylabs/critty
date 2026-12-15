package rendercache

import (
	"context"
	"crypto/sha256"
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

// ImageCache retains the output digest along with the rendered bytes.
// It has the same ownership and concurrency rules as Cache.
type ImageCache[K comparable] struct {
	results Cache[K, cachedImage]
}

// Load returns a cached image, or evaluates it when missing or explicitly
// refreshed. A zero TTL keeps the result until eviction or session end.
func (c *ImageCache[K]) Load(ctx context.Context, key K, ttl time.Duration, refresh bool, render func() ([]byte, error)) (Image, error) {
	previous, ok := c.results.Get(key)
	if ok && !refresh {
		return previous.image, previous.err
	}
	data, err := render()
	image := Image{Data: data, Digest: Sum(data)}
	if ctx.Err() != nil {
		return image, err
	}
	sameError := previous.err == nil && err == nil ||
		previous.err != nil && err != nil && previous.err.Error() == err.Error()
	if ok && previous.image.Digest == image.Digest && sameError {
		if ttl > 0 {
			c.results.Renew(key, ttl)
		}
		return previous.image, previous.err
	}
	result := cachedImage{image, err}
	if ttl > 0 {
		c.results.PutFor(key, result, len(data), ttl)
	} else {
		c.results.Put(key, result, len(data))
	}
	return image, err
}
