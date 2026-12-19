package comfyui

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"
)

// DefaultCacheTTL mirrors the 60_000 ms TTL used by
// ComfyUIClientService and ModelResolverService
// (apps/server/src/services/comfyui/core/comfyUIClientService.ts:104,
// core/modelResolverService.ts:70).
const DefaultCacheTTL = 60 * time.Second

type cacheEntry struct {
	key       string
	value     any
	timestamp time.Time
	element   *list.Element
}

// CacheOption configures a TTLCacheManager.
type CacheOption func(*TTLCacheManager)

// WithCacheClock overrides time.Now (used by deterministic tests).
func WithCacheClock(now func() time.Time) CacheOption {
	return func(cache *TTLCacheManager) {
		if now != nil {
			cache.now = now
		}
	}
}

// WithCacheMaxEntries enables LRU eviction once the cache holds more than max
// entries. A max <= 0 disables the bound (the baseline cache is unbounded).
func WithCacheMaxEntries(max int) CacheOption {
	return func(cache *TTLCacheManager) {
		cache.maxEntries = max
	}
}

// TTLCacheManager mirrors TTLCacheManager
// (apps/server/src/services/comfyui/utils/cacheManager.ts:1-92) and adds
// optional LRU capacity plus mutex protection for concurrent use.
//
// Baseline semantics preserved:
//   - an entry is fresh while now - timestamp < ttl (strictly less-than);
//   - the timestamp is captured before the fetcher runs;
//   - failed fetches are never cached;
//   - Has reports key presence regardless of expiry;
//   - IsValid reports presence and freshness;
//   - zero/negative TTLs make entries immediately invalid.
type TTLCacheManager struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	entries    map[string]*cacheEntry
	order      *list.List
	now        func() time.Time
}

// NewTTLCacheManager creates a cache with the given TTL.
func NewTTLCacheManager(ttl time.Duration, options ...CacheOption) *TTLCacheManager {
	cache := &TTLCacheManager{
		ttl:     ttl,
		entries: make(map[string]*cacheEntry),
		order:   list.New(),
		now:     time.Now,
	}
	for _, option := range options {
		if option != nil {
			option(cache)
		}
	}
	return cache
}

// TTL returns the configured time-to-live.
func (c *TTLCacheManager) TTL() time.Duration {
	if c == nil {
		return 0
	}
	return c.ttl
}

// Get returns a cached value or invokes fetcher and caches the result.
func (c *TTLCacheManager) Get(key string, fetcher func() (any, error)) (any, error) {
	if c == nil {
		if fetcher == nil {
			return nil, nil
		}
		return fetcher()
	}

	start := c.now()
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok && start.Sub(entry.timestamp) < c.ttl {
		c.touchLocked(entry)
		value := entry.value
		c.mu.Unlock()
		return value, nil
	}
	c.mu.Unlock()

	if fetcher == nil {
		return nil, fmt.Errorf("comfyui cache: nil fetcher for key %q", key)
	}
	value, err := fetcher()
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.setLocked(key, value, start)
	c.mu.Unlock()
	return value, nil
}

// GetContext is Get with a context-awareness check before calling the fetcher.
func (c *TTLCacheManager) GetContext(
	ctx context.Context,
	key string,
	fetcher func(context.Context) (any, error),
) (any, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return c.Get(key, func() (any, error) {
		if fetcher == nil {
			return nil, fmt.Errorf("comfyui cache: nil fetcher for key %q", key)
		}
		return fetcher(ctx)
	})
}

// CacheGet is a typed wrapper around Get.
func CacheGet[T any](cache *TTLCacheManager, key string, fetcher func() (T, error)) (T, error) {
	var zero T
	if cache == nil {
		if fetcher == nil {
			return zero, nil
		}
		return fetcher()
	}
	value, err := cache.Get(key, func() (any, error) {
		if fetcher == nil {
			return nil, fmt.Errorf("comfyui cache: nil fetcher for key %q", key)
		}
		return fetcher()
	})
	if err != nil {
		return zero, err
	}
	return castCachedValue[T](value, key)
}

// CacheGetContext is a typed wrapper around GetContext.
func CacheGetContext[T any](
	cache *TTLCacheManager,
	ctx context.Context,
	key string,
	fetcher func(context.Context) (T, error),
) (T, error) {
	var zero T
	if cache == nil {
		if fetcher == nil {
			return zero, nil
		}
		return fetcher(ctx)
	}
	value, err := cache.GetContext(ctx, key, func(inner context.Context) (any, error) {
		if fetcher == nil {
			return nil, fmt.Errorf("comfyui cache: nil fetcher for key %q", key)
		}
		return fetcher(inner)
	})
	if err != nil {
		return zero, err
	}
	return castCachedValue[T](value, key)
}

func castCachedValue[T any](value any, key string) (T, error) {
	var zero T
	if value == nil {
		return zero, nil
	}
	typed, ok := value.(T)
	if !ok {
		return zero, fmt.Errorf(
			"comfyui cache: value for key %q has type %T, want %T",
			key,
			value,
			zero,
		)
	}
	return typed, nil
}

// Invalidate removes one key.
func (c *TTLCacheManager) Invalidate(key string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.entries[key]; ok {
		c.removeLocked(entry)
	}
}

// InvalidateAll removes every entry.
func (c *TTLCacheManager) InvalidateAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*cacheEntry)
	c.order.Init()
}

// Size returns the number of stored entries, including expired ones.
func (c *TTLCacheManager) Size() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Has reports whether key exists, regardless of expiry.
func (c *TTLCacheManager) Has(key string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.entries[key]
	return ok
}

// IsValid reports whether key exists and has not expired.
func (c *TTLCacheManager) IsValid(key string) bool {
	if c == nil {
		return false
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return false
	}
	return now.Sub(entry.timestamp) < c.ttl
}

func (c *TTLCacheManager) setLocked(key string, value any, timestamp time.Time) {
	if entry, ok := c.entries[key]; ok {
		entry.value = value
		entry.timestamp = timestamp
		c.touchLocked(entry)
		return
	}
	entry := &cacheEntry{key: key, value: value, timestamp: timestamp}
	entry.element = c.order.PushFront(entry)
	c.entries[key] = entry
	if c.maxEntries > 0 && len(c.entries) > c.maxEntries {
		oldest, _ := c.order.Back().Value.(*cacheEntry)
		if oldest != nil {
			c.removeLocked(oldest)
		}
	}
}

func (c *TTLCacheManager) touchLocked(entry *cacheEntry) {
	if entry == nil || entry.element == nil {
		return
	}
	c.order.MoveToFront(entry.element)
}

func (c *TTLCacheManager) removeLocked(entry *cacheEntry) {
	if entry == nil {
		return
	}
	if entry.element != nil {
		c.order.Remove(entry.element)
		entry.element = nil
	}
	delete(c.entries, entry.key)
}
