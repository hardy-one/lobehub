package edgeconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// Constants aligned with apps/server/src/services/redis/edgeConfig.ts:16-21.
const (
	// GetConcurrency matches GET_CONCURRENCY = 10 for CROSSSLOT fallback (edgeConfig.ts:18).
	GetConcurrency = 10
	// FailureCooldown matches FAILURE_COOLDOWN_MS = 5000 (edgeConfig.ts:21).
	FailureCooldown = 5 * time.Second
)

var (
	// ErrInternalURLNotSet is returned when INTERNAL_REDIS_URL is not configured (edgeConfig.ts:73).
	ErrInternalURLNotSet = errors.New("INTERNAL_REDIS_URL is not set")
	// ErrSkipped is returned while a recent read failure's 5s cooldown is active (edgeConfig.ts:65-68).
	ErrSkipped = errors.New("edge config redis is skipped after a failed read")
)

// Key builds the unprefixed Redis key `edge-config:{key}`, matching toEdgeConfigRedisKey in
// apps/server/src/services/redis/edgeConfig.ts:14.
// Unlike service-scoped domains, edgeConfig NEVER applies REDIS_PREFIX or a scope namespace.
func Key(item string) string {
	return "edge-config:" + item
}

type rawReader interface {
	MGet(ctx context.Context, keys ...string) ([]*string, error)
	Get(ctx context.Context, key string) (string, bool, error)
}

// Store implements the edgeConfig Redis domain
// (apps/server/src/services/redis/edgeConfig.ts:62-103).
// It uses Manager.InternalClient (INTERNAL_REDIS_URL, unprefixed) rather than ServiceClient.
type Store struct {
	mgr *platformredis.Manager

	mu          sync.Mutex
	skipUntil   time.Time
	lastFailure string
}

// New creates an edgeConfig Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// ResetState clears the failure cooldown, matching resetEdgeConfigRedisState in
// apps/server/src/services/redis/edgeConfig.ts:96-100.
func (s *Store) ResetState() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.skipUntil = time.Time{}
	s.lastFailure = ""
}

// Read fetches Edge Config items from the unprefixed internal Redis (`INTERNAL_REDIS_URL`)
// using one MGET (with bounded-concurrency per-key GET fallback on CROSSSLOT).
// Returns only items that are present and valid JSON; malformed JSON entries are ignored
// individually. Throws on missing INTERNAL_REDIS_URL or Redis failure and enters a 5s
// cooldown during which subsequent reads fail immediately without contacting Redis
// (apps/server/src/services/redis/edgeConfig.ts:38-93).
func (s *Store) Read(ctx context.Context, keys []string) (map[string]json.RawMessage, error) {
	values := make(map[string]json.RawMessage)
	if len(keys) == 0 {
		return values, nil
	}

	now := s.mgr.Clock().Now()
	s.mu.Lock()
	if now.Before(s.skipUntil) {
		reason := s.lastFailure
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrSkipped, reason)
	}
	s.mu.Unlock()

	client, err := s.mgr.InternalClient(ctx)
	if err != nil {
		return nil, s.recordFailure(err)
	}
	if client == nil {
		return nil, s.recordFailure(ErrInternalURLNotSet)
	}

	redisKeys := make([]string, len(keys))
	for i, k := range keys {
		redisKeys[i] = Key(k)
	}

	raw, err := fetchRaw(ctx, client, redisKeys)
	if err != nil {
		return nil, s.recordFailure(err)
	}

	for i, k := range keys {
		if i >= len(raw) || raw[i] == nil {
			continue
		}
		trimmed := bytes.TrimSpace([]byte(*raw[i]))
		if len(trimmed) == 0 || !json.Valid(trimmed) {
			continue
		}
		cp := make(json.RawMessage, len(trimmed))
		copy(cp, trimmed)
		values[k] = cp
	}
	return values, nil
}

// ReadAny decodes each returned Edge Config JSON item into a Go value (matching JS Record<string, unknown>).
func (s *Store) ReadAny(ctx context.Context, keys []string) (map[string]any, error) {
	rawMap, err := s.Read(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(rawMap))
	for k, raw := range rawMap {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			continue
		}
		out[k] = decoded
	}
	return out, nil
}

func (s *Store) recordFailure(err error) error {
	s.mu.Lock()
	s.lastFailure = err.Error()
	s.skipUntil = s.mgr.Clock().Now().Add(FailureCooldown)
	s.mu.Unlock()
	return fmt.Errorf("Edge Config Redis read failed: %w", err)
}

// fetchRaw tries MGET first, falling back to concurrent single-key GET (concurrency 10)
// when a cluster returns CROSSSLOT (apps/server/src/services/redis/edgeConfig.ts:38-51).
func fetchRaw(ctx context.Context, client rawReader, redisKeys []string) ([]*string, error) {
	vals, err := client.MGet(ctx, redisKeys...)
	if err == nil {
		return vals, nil
	}
	if len(redisKeys) <= 1 || !strings.HasPrefix(err.Error(), "CROSSSLOT") {
		return nil, err
	}

	out := make([]*string, len(redisKeys))
	sem := make(chan struct{}, GetConcurrency)
	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for i, key := range redisKeys {
		wg.Add(1)
		go func(idx int, k string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			errMu.Lock()
			failed := firstErr != nil
			errMu.Unlock()
			if failed {
				return
			}

			val, ok, gErr := client.Get(ctx, k)
			if gErr != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = gErr
				}
				errMu.Unlock()
				return
			}
			if ok {
				v := val
				out[idx] = &v
			}
		}(i, key)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}
