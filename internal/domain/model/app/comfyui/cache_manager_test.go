package comfyui

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheManagerTTLGetAndExpiry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cache := NewTTLCacheManager(60*time.Second, WithCacheClock(func() time.Time { return now }))
	if cache.TTL() != 60*time.Second {
		t.Fatalf("TTL = %v", cache.TTL())
	}

	calls := 0
	fetcher := func() (any, error) {
		calls++
		return "value", nil
	}
	value, err := cache.Get("key", fetcher)
	if err != nil || value != "value" {
		t.Fatalf("Get = %#v, %v", value, err)
	}
	if calls != 1 || cache.Size() != 1 || !cache.Has("key") || !cache.IsValid("key") {
		t.Fatalf("cache state calls=%d size=%d has=%v valid=%v", calls, cache.Size(), cache.Has("key"), cache.IsValid("key"))
	}

	now = now.Add(59 * time.Second)
	if value, err := cache.Get("key", fetcher); err != nil || value != "value" {
		t.Fatalf("cached Get = %#v, %v", value, err)
	}
	if calls != 1 {
		t.Fatalf("fetcher called %d times within TTL", calls)
	}

	now = now.Add(time.Second) // exact TTL: no longer fresh (strict <)
	if cache.IsValid("key") {
		t.Fatal("entry should be invalid at exact TTL")
	}
	if !cache.Has("key") {
		t.Fatal("Has should report presence regardless of TTL")
	}
	if _, err := cache.Get("key", fetcher); err != nil {
		t.Fatalf("Get after expiry error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("fetcher calls = %d, want 2", calls)
	}
}

func TestCacheManagerFetcherErrorIsNotCached(t *testing.T) {
	cache := NewTTLCacheManager(time.Minute)
	sentinel := errors.New("boom")
	if _, err := cache.Get("key", func() (any, error) { return nil, sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want sentinel", err)
	}
	if cache.Size() != 0 || cache.Has("key") {
		t.Fatalf("failed fetch was cached: size=%d has=%v", cache.Size(), cache.Has("key"))
	}
}

func TestCacheManagerInvalidateAndClear(t *testing.T) {
	cache := NewTTLCacheManager(time.Minute)
	for _, key := range []string{"a", "b", "c"} {
		_, _ = cache.Get(key, func() (any, error) { return key, nil })
	}
	cache.Invalidate("b")
	if cache.Has("b") || cache.Size() != 2 {
		t.Fatalf("after Invalidate: size=%d hasB=%v", cache.Size(), cache.Has("b"))
	}
	cache.Invalidate("missing") // no-op
	cache.InvalidateAll()
	if cache.Size() != 0 {
		t.Fatalf("after InvalidateAll: size=%d", cache.Size())
	}
}

func TestCacheManagerZeroAndNegativeTTL(t *testing.T) {
	for _, ttl := range []time.Duration{0, -time.Second} {
		cache := NewTTLCacheManager(ttl)
		_, _ = cache.Get("key", func() (any, error) { return "value", nil })
		if cache.IsValid("key") {
			t.Errorf("ttl %v: IsValid = true, want false", ttl)
		}
		if !cache.Has("key") {
			t.Errorf("ttl %v: Has = false, want true", ttl)
		}
	}
}

func TestCacheManagerLRUEviction(t *testing.T) {
	cache := NewTTLCacheManager(time.Minute, WithCacheMaxEntries(2))
	fetch := func(value string) func() (any, error) {
		return func() (any, error) { return value, nil }
	}
	_, _ = cache.Get("a", fetch("a"))
	_, _ = cache.Get("b", fetch("b"))
	// Touch "a" so "b" becomes the least-recently used entry.
	_, _ = cache.Get("a", fetch("should-not-run"))
	_, _ = cache.Get("c", fetch("c"))

	if cache.Has("b") {
		t.Fatal("least-recently-used entry b was not evicted")
	}
	if !cache.Has("a") || !cache.Has("c") {
		t.Fatalf("expected a and c present, size=%d", cache.Size())
	}
	// Updating an existing key must not evict another entry.
	_, _ = cache.Get("a", fetch("fresh"))
	if !cache.Has("c") || cache.Size() != 2 {
		t.Fatalf("update evicted entry, size=%d", cache.Size())
	}
}

func TestCacheManagerConcurrentAccess(t *testing.T) {
	cache := NewTTLCacheManager(time.Minute)
	var calls atomic.Int64
	fetcher := func() (any, error) {
		calls.Add(1)
		time.Sleep(time.Millisecond)
		return "value", nil
	}

	var wg sync.WaitGroup
	results := make(chan any, 64)
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, err := cache.Get("shared", fetcher)
			if err != nil {
				t.Errorf("Get error = %v", err)
				return
			}
			results <- value
		}()
	}
	wg.Wait()
	close(results)
	for value := range results {
		if value != "value" {
			t.Errorf("value = %#v", value)
		}
	}
	if cache.Size() != 1 {
		t.Fatalf("size = %d, want 1", cache.Size())
	}
	if calls.Load() < 1 {
		t.Fatal("fetcher was never called")
	}

	// Concurrent invalidation and reads must remain race-free.
	var parallel sync.WaitGroup
	for i := 0; i < 16; i++ {
		parallel.Add(2)
		go func() {
			defer parallel.Done()
			_, _ = cache.Get("shared", fetcher)
		}()
		go func() {
			defer parallel.Done()
			cache.Invalidate("shared")
			cache.Size()
			cache.Has("shared")
			cache.IsValid("shared")
		}()
	}
	parallel.Wait()
}

func TestCacheManagerTypedHelpers(t *testing.T) {
	cache := NewTTLCacheManager(time.Minute)
	value, err := CacheGet(cache, "typed", func() ([]string, error) {
		return []string{"a", "b"}, nil
	})
	if err != nil || len(value) != 2 || value[1] != "b" {
		t.Fatalf("CacheGet = %#v, %v", value, err)
	}
	if _, err := CacheGet(cache, "typed", func() ([]string, error) {
		return nil, errors.New("should not run")
	}); err != nil {
		t.Fatalf("typed cache hit error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	_, err = CacheGetContext(cache, ctx, "canceled", func(context.Context) (string, error) {
		called = true
		return "x", nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("CacheGetContext error = %v, want context.Canceled", err)
	}
	if called {
		t.Fatal("fetcher ran with canceled context")
	}
}

func TestCacheManagerKeysAndNilValues(t *testing.T) {
	cache := NewTTLCacheManager(time.Minute)
	unicodeKey := "测试-键-🔑"
	if _, err := cache.Get(unicodeKey, func() (any, error) { return nil, nil }); err != nil {
		t.Fatalf("nil value Get error = %v", err)
	}
	if !cache.Has(unicodeKey) || cache.Size() != 1 {
		t.Fatalf("unicode/nil key not cached: has=%v size=%d", cache.Has(unicodeKey), cache.Size())
	}
	typed, err := CacheGet(cache, unicodeKey, func() (*ModelConfig, error) {
		return nil, errors.New("should not run")
	})
	if err != nil || typed != nil {
		t.Fatalf("CacheGet nil = %#v, %v", typed, err)
	}
}
