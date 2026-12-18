package tweets

import (
	"context"
	"encoding/json"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL matches TTL_MS = 30 * 60 * 1000 in apps/server/src/services/redis/tweets.ts:6.
const TTL = 30 * time.Minute

// Key builds `tweet:v1:{tweetId}` under scope integrations
// (apps/server/src/modules/Redis/keys.ts:418).
func Key(tweetID string) string {
	return "tweet:v1:" + tweetID
}

// envelope matches `{ tweet: T | null }` serialized by
// apps/server/src/services/redis/tweets.ts:15-21 so null answers are cached too.
type envelope[T any] struct {
	Tweet *T `json:"tweet"`
}

// Store implements the tweets Redis domain
// (apps/server/src/services/redis/tweets.ts:8-23).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a tweets Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Remember caches a public post (or nil when deleted/protected) for 30 minutes under
// `integrations:tweet:v1:{tweetId}` wrapped as `{"tweet": <value|null>}`.
// Errors returned by read are never cached
// (apps/server/src/services/redis/tweets.ts:14-22).
func Remember[T any](
	ctx context.Context,
	store *Store,
	tweetID string,
	read func(context.Context) (*T, error),
) (*T, error) {
	wrapped, err := platformredis.ReadThrough(
		ctx,
		store.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations),
		Key(tweetID),
		func(ctx context.Context) (envelope[T], error) {
			val, err := read(ctx)
			if err != nil {
				return envelope[T]{}, err
			}
			return envelope[T]{Tweet: val}, nil
		},
		platformredis.ReadThroughOptions[envelope[T]]{
			TTL: TTL,
		},
	)
	if err != nil {
		return nil, err
	}
	return wrapped.Tweet, nil
}

// RememberRaw is a non-generic variant returning raw JSON bytes and whether the tweet was non-null.
// Null tweets are still cached as `{"tweet":null}` for 30 minutes
// (apps/server/src/services/redis/tweets.ts:14-22).
func (s *Store) RememberRaw(
	ctx context.Context,
	tweetID string,
	read func(context.Context) (json.RawMessage, bool, error),
) (json.RawMessage, bool, error) {
	val, err := Remember[json.RawMessage](ctx, s, tweetID, func(ctx context.Context) (*json.RawMessage, error) {
		raw, ok, err := read(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		cp := make(json.RawMessage, len(raw))
		copy(cp, raw)
		return &cp, nil
	})
	if err != nil {
		return nil, false, err
	}
	if val == nil {
		return nil, false, nil
	}
	return *val, true, nil
}
