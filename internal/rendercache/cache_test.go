package rendercache

import (
	"testing"
	"time"
)

func TestCacheEvictsOldestAndKeepsRecent(t *testing.T) {
	var cache Cache[int, string]
	cache.Put(0, "first", maxBytes/2)
	cache.Put(1, "second", maxBytes/2)
	cache.Get(0)
	cache.Put(2, "third", maxBytes/2)
	if _, ok := cache.Get(1); ok {
		t.Fatal("oldest preview survived byte pressure")
	}
	for _, key := range []int{0, 2} {
		if _, ok := cache.Get(key); !ok {
			t.Fatalf("recent preview %d was discarded", key)
		}
	}
	cache.Put(0, "replacement", 1)
	cache.Put(3, "oversized", maxBytes+1)
	if value, ok := cache.Get(0); !ok || value != "replacement" {
		t.Fatal("replacement was lost")
	}
	if _, ok := cache.Get(3); ok {
		t.Fatal("oversized preview was cached")
	}
}

func TestCacheBoundsSmallResults(t *testing.T) {
	var cache Cache[int, string]
	for i := 0; i <= maxEntries; i++ {
		cache.Put(i, "error", 0)
	}
	if len(cache.items) != maxEntries {
		t.Fatal("small results exceeded entry limit")
	}
	if _, ok := cache.Get(0); ok {
		t.Fatal("oldest small result survived eviction")
	}
	if _, ok := cache.Get(maxEntries); !ok {
		t.Fatal("newest small result was discarded")
	}
}

func TestCacheExpiryAndRenewal(t *testing.T) {
	var cache Cache[int, string]
	cache.put(1, "expired", 10, time.Now().Add(-time.Second))
	if _, ok := cache.Get(1); ok || cache.bytes != 0 {
		t.Fatal("expired result still occupies the cache")
	}
	cache.PutFor(2, "renewed", 10, time.Minute)
	item := cache.items[2]
	before := item.Value.(entry[int, string]).expires
	cache.Renew(2, time.Hour)
	if item.Value.(entry[int, string]).expires.Before(before.Add(58 * time.Minute)) {
		t.Fatal("reevaluation did not extend the lifetime")
	}
	cache.PutFor(2, "disabled", 10, 0)
	if _, ok := cache.Get(2); ok {
		t.Fatal("zero TTL retained a result")
	}
}

func TestImageCacheRefreshesContentDigest(t *testing.T) {
	var cache ImageCache[int]
	data := []byte("first")
	calls := 0
	render := func() ([]byte, error) {
		calls++
		return data, nil
	}
	load := func(refresh bool) Image {
		t.Helper()
		image, err := cache.Load(t.Context(), 1, DefaultTTL, refresh, render)
		if err != nil {
			t.Fatal(err)
		}
		return image
	}
	first := load(false)
	if cached := load(false); calls != 1 || cached.Digest != Sum(data) {
		t.Fatal("cache did not retain the evaluated image and its digest")
	}
	if unchanged := load(true); calls != 2 || unchanged.Digest != first.Digest {
		t.Fatal("a fresh evaluation of the same bytes changed their digest")
	}
	data = []byte("second")
	second := load(true)
	if cached := load(false); calls != 3 || second.Digest == first.Digest || cached.Digest != second.Digest {
		t.Fatal("a different image did not replace the cached result and its digest")
	}
}
