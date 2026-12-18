package skilltools

import (
	"context"
	"encoding/json"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL matches `ttlMs: 10 * 60 * 1000` in apps/server/src/services/redis/skillTools.ts:29.
const TTL = 10 * time.Minute

// ConnectionIdentity identifies one connected LobeHub skill instance
// (apps/server/src/services/redis/skillTools.ts:9).
type ConnectionIdentity struct {
	CreatedAt      string
	ProviderUserID string
}

// Scope identifies one skill's cached tool list
// (apps/server/src/services/redis/skillTools.ts:8-12).
type Scope struct {
	Connection ConnectionIdentity
	ProviderID string
	UserID     string
}

// Result is the default strongly-typed shape cached by Remember, matching
// `{ source?: string; tools?: unknown[] }` in apps/server/src/services/redis/skillTools.ts:7.
type Result struct {
	Source string            `json:"source,omitempty"`
	Tools  []json.RawMessage `json:"tools,omitempty"`
}

// Identity composes `{createdAt}|{providerUserId}` identically to
// apps/server/src/services/redis/skillTools.ts:15-17.
func Identity(conn ConnectionIdentity) string {
	return conn.CreatedAt + "|" + conn.ProviderUserID
}

// Key builds `lobehub_skill_tools:v1:{userId}:{providerId}:{identity}` under scope sendPathCache
// (apps/server/src/modules/Redis/keys.ts:491-492, skillTools.ts:20).
func Key(scope Scope) string {
	return "lobehub_skill_tools:v1:" + scope.UserID + ":" + scope.ProviderID + ":" + Identity(scope.Connection)
}

// Store implements the skillTools Redis domain
// (apps/server/src/services/redis/skillTools.ts:6-33).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a skillTools Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Remember serves a connected skill's live tool list from Redis for 10 minutes.
// Only caches when result != nil && result.Source == "live" && len(result.Tools) > 0;
// static fallbacks or empty lists are never cached
// (apps/server/src/services/redis/skillTools.ts:7-32).
func (s *Store) Remember(
	ctx context.Context,
	scope Scope,
	fetch func(context.Context) (*Result, error),
) (*Result, error) {
	return platformredis.ReadThrough(
		ctx,
		s.mgr.ServiceClient(ctx, platformredis.ScopeSendPathCache),
		Key(scope),
		fetch,
		platformredis.ReadThroughOptions[*Result]{
			ShouldCache: func(v *Result) bool {
				return v != nil && v.Source == "live" && len(v.Tools) > 0
			},
			TTL: TTL,
		},
	)
}

// CacheableValue is implemented by custom typed skill tool responses passed to RememberTyped.
type CacheableValue interface {
	SkillToolsSource() string
	SkillToolsCount() int
}

// RememberTyped serves a strongly-typed skill tool payload using the exact same
// `source === 'live' && tools.length > 0` cacheability rule and 10m TTL
// (apps/server/src/services/redis/skillTools.ts:27-29).
func RememberTyped[T CacheableValue](
	ctx context.Context,
	store *Store,
	scope Scope,
	fetch func(context.Context) (T, error),
) (T, error) {
	return platformredis.ReadThrough(
		ctx,
		store.mgr.ServiceClient(ctx, platformredis.ScopeSendPathCache),
		Key(scope),
		fetch,
		platformredis.ReadThroughOptions[T]{
			ShouldCache: func(v T) bool {
				return v.SkillToolsSource() == "live" && v.SkillToolsCount() > 0
			},
			TTL: TTL,
		},
	)
}
