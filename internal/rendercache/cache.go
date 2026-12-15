// Package rendercache bounds generated previews by bytes and recency.
package rendercache

import (
	"container/list"
	"math"
	"time"
)

const maxBytes = 16 << 20
const maxEntries = 256

// DefaultTTL bounds how long a generated preview can be reused on navigation.
const DefaultTTL = 30 * time.Minute

// Forever keeps a result until eviction or session end. Lifetimes of zero or
// less store nothing.
const Forever time.Duration = math.MaxInt64

// Cache is ready to use at its zero value. Callers serialize access and must
// not copy it after use.
type Cache[K comparable, V any] struct {
	items map[K]*list.Element
	order list.List
	bytes int
}

type entry[K comparable, V any] struct {
	key     K
	value   V
	bytes   int
	expires time.Time
}

func (c *Cache[K, V]) Get(key K) (V, bool) {
	if e, ok := c.items[key]; ok {
		v := e.Value.(entry[K, V])
		if !v.expires.IsZero() && !time.Now().Before(v.expires) {
			c.remove(e)
			var zero V
			return zero, false
		}
		c.order.MoveToFront(e)
		return v.value, true
	}
	var zero V
	return zero, false
}

// Store records a fresh evaluation and returns the value the cache retains for
// it. When same reports that the cached value is equivalent, that value stays
// and only its lifetime is renewed, so callers can tell that nothing changed.
func (c *Cache[K, V]) Store(key K, value V, bytes int, ttl time.Duration, same func(cached V) bool) V {
	if ttl <= 0 {
		c.Delete(key)
		return value
	}
	var expires time.Time
	if ttl != Forever {
		expires = time.Now().Add(ttl)
	}
	if e := c.items[key]; e != nil && same != nil {
		if v := e.Value.(entry[K, V]); same(v.value) {
			v.expires = expires
			e.Value = v
			c.order.MoveToFront(e)
			return v.value
		}
	}
	c.put(key, value, bytes, expires)
	return value
}

func (c *Cache[K, V]) Delete(key K) {
	if e := c.items[key]; e != nil {
		c.remove(e)
	}
}

func (c *Cache[K, V]) put(key K, value V, bytes int, expires time.Time) {
	c.Delete(key)
	if bytes > maxBytes {
		return
	}
	if c.items == nil {
		c.items = make(map[K]*list.Element)
	}
	c.items[key] = c.order.PushFront(entry[K, V]{key, value, bytes, expires})
	c.bytes += bytes
	for c.bytes > maxBytes || len(c.items) > maxEntries {
		c.remove(c.order.Back())
	}
}

func (c *Cache[K, V]) remove(e *list.Element) {
	v := e.Value.(entry[K, V])
	delete(c.items, v.key)
	c.bytes -= v.bytes
	c.order.Remove(e)
}
