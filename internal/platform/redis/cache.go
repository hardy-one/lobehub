package redis

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// GetJSON reads and unmarshals a JSON string from Redis.
// Returns (zero, false, nil) when client is nil, key is missing, or JSON is malformed,
// matching getJSONFromRedis in apps/server/src/modules/Redis/utils.ts.
func GetJSON[T any](ctx context.Context, client *ScopedClient, key string) (T, bool, error) {
	var zero T
	if client == nil {
		return zero, false, nil
	}
	raw, ok, err := client.Get(ctx, key)
	if err != nil {
		return zero, false, err
	}
	if !ok || raw == "" {
		return zero, false, nil
	}
	var out T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return zero, false, nil
	}
	return out, true, nil
}

// ReadThroughOptions controls ReadThrough caching behavior.
type ReadThroughOptions[T any] struct {
	// ShouldCache decides whether a live value is cached. Nil caches all non-error values.
	ShouldCache func(value T) bool
	// TTL is how long a cached answer remains valid. Clamped to at least 1ms.
	TTL time.Duration
}

// ReadThrough serves read(ctx) from Redis for opts.TTL, falling back to read(ctx) when
// client is nil, key is missing, JSON is malformed, or Redis fails.
// A read error is never cached; a cache write error is ignored.
// Mirrors readThroughRedis in apps/server/src/services/redis/cache.ts.
func ReadThrough[T any](
	ctx context.Context,
	client *ScopedClient,
	key string,
	read func(context.Context) (T, error),
	opts ReadThroughOptions[T],
) (T, error) {
	if client != nil {
		if hit, ok, err := GetJSON[T](ctx, client, key); err == nil && ok {
			return hit, nil
		}
	}

	val, err := read(ctx)
	if err != nil {
		return val, err
	}

	cacheable := opts.ShouldCache == nil || opts.ShouldCache(val)
	if client != nil && cacheable {
		if encoded, mErr := json.Marshal(val); mErr == nil {
			ttl := opts.TTL
			if ttl < time.Millisecond {
				ttl = time.Millisecond
			}
			_ = client.Set(ctx, key, string(encoded), ttl)
		}
	}

	return val, nil
}

// ClaimStore provides atomic one-shot claims via Redis SET NX PX with automatic
// process-local fallback when Redis is unavailable or returns an error.
// Mirrors claimRedisOnce / releaseRedisClaim in apps/server/src/services/redis/cache.ts.
type ClaimStore struct {
	clock  kernel.Clock
	mu     sync.Mutex
	claims map[string]time.Time
}

// NewClaimStore creates a ClaimStore using clock (defaults to kernel.DefaultClock).
func NewClaimStore(clock kernel.Clock) *ClaimStore {
	if clock == nil {
		clock = kernel.DefaultClock
	}
	return &ClaimStore{
		clock:  clock,
		claims: make(map[string]time.Time),
	}
}

func (s *ClaimStore) claimLocally(localKey string, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	if len(s.claims) > 1000 {
		for k, exp := range s.claims {
			if !exp.After(now) {
				delete(s.claims, k)
			}
		}
	}
	if exp, ok := s.claims[localKey]; ok && exp.After(now) {
		return false
	}
	s.claims[localKey] = now.Add(ttl)
	return true
}

func (s *ClaimStore) releaseLocally(localKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.claims, localKey)
}

// ClaimOnce claims key for ttl using SET key "1" NX PX.
// When client is nil or the Redis command fails, it falls back to a process-local claim.
// localKey should identify the key uniquely across scopes (e.g. scope + ":" + key).
func (s *ClaimStore) ClaimOnce(ctx context.Context, client *ScopedClient, localKey, key string, ttl time.Duration) bool {
	if ttl < time.Millisecond {
		ttl = time.Millisecond
	}
	if client == nil {
		return s.claimLocally(localKey, ttl)
	}
	ok, err := client.SetNX(ctx, key, "1", ttl)
	if err != nil {
		return s.claimLocally(localKey, ttl)
	}
	return ok
}

// ReleaseClaim clears both the process-local claim and the Redis key (best effort).
func (s *ClaimStore) ReleaseClaim(ctx context.Context, client *ScopedClient, localKey, key string) {
	s.releaseLocally(localKey)
	if client == nil {
		return
	}
	_, _ = client.Del(ctx, key)
}

// ClaimOnce is a convenience method on Manager for scope-isolated claims.
func (m *Manager) ClaimOnce(ctx context.Context, scope Scope, key string, ttl time.Duration) bool {
	client := m.ServiceClient(ctx, scope)
	localKey := ScopePrefix(m.cfg.Prefix, scope) + ":" + key
	return m.claims.ClaimOnce(ctx, client, localKey, key, ttl)
}

// ReleaseClaim is a convenience method on Manager to release a scope-isolated claim.
func (m *Manager) ReleaseClaim(ctx context.Context, scope Scope, key string) {
	client := m.ServiceClient(ctx, scope)
	localKey := ScopePrefix(m.cfg.Prefix, scope) + ":" + key
	m.claims.ReleaseClaim(ctx, client, localKey, key)
}
