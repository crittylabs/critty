package rendercache

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestCacheEvictsOldestAndKeepsRecent(t *testing.T) {
	var cache Cache[int, string]
	cache.Store(0, "first", maxBytes/2, Forever, nil)
	cache.Store(1, "second", maxBytes/2, Forever, nil)
	cache.Get(0)
	cache.Store(2, "third", maxBytes/2, Forever, nil)
	if _, ok := cache.Get(1); ok {
		t.Fatal("oldest preview survived byte pressure")
	}
	for _, key := range []int{0, 2} {
		if _, ok := cache.Get(key); !ok {
			t.Fatalf("recent preview %d was discarded", key)
		}
	}
	cache.Store(0, "replacement", 1, Forever, nil)
	cache.Store(3, "oversized", maxBytes+1, Forever, nil)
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
		cache.Store(i, "error", 0, Forever, nil)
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
	cache.Store(2, "renewed", 10, time.Minute, nil)
	before := cache.items[2].Value.(entry[int, string]).expires
	store := func(value string) string {
		return cache.Store(2, value, 10, time.Hour, func(cached string) bool { return strings.EqualFold(cached, value) })
	}
	if kept := store("RENEWED"); kept != "renewed" {
		t.Fatal("an equivalent result replaced the cached one")
	}
	if cache.items[2].Value.(entry[int, string]).expires.Before(before.Add(58 * time.Minute)) {
		t.Fatal("reevaluation did not extend the lifetime")
	}
	if kept := store("changed"); kept != "changed" {
		t.Fatal("a different result did not replace the cached one")
	}
	if got, ok := cache.Get(2); !ok || got != "changed" {
		t.Fatalf("changed result was not cached: %q", got)
	}
	cache.Store(2, "disabled", 10, 0, nil)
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

func TestImageCacheDuringRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var cache ImageCache[int]
		load := func(ctx context.Context, key int) string {
			img, err := cache.Load(ctx, key, DefaultTTL, false, func() ([]byte, error) {
				return []byte("old"), nil
			})
			if err != nil {
				return err.Error()
			}
			return string(img.Data)
		}
		load(t.Context(), 1)
		load(t.Context(), 2)
		release := make(chan struct{})
		go func() {
			_, err := cache.Load(t.Context(), 1, DefaultTTL, true, func() ([]byte, error) {
				<-release
				return []byte("new"), nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
		synctest.Wait()
		var refreshed, other string
		go func() { refreshed = load(t.Context(), 1) }()
		go func() { other = load(t.Context(), 2) }()
		synctest.Wait()
		if refreshed != "" || other != "old" {
			t.Errorf("during refresh: active=%q, other=%q", refreshed, other)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got := load(ctx, 3); got != context.Canceled.Error() {
			t.Errorf("canceled wait returned %q", got)
		}
		close(release)
		synctest.Wait()
		if refreshed != "new" {
			t.Errorf("reader got %q after refresh", refreshed)
		}
	})
}
