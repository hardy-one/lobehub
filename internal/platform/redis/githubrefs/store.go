package githubrefs

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL matches TTL_MS = 5 * 60 * 1000 in apps/server/src/services/redis/gitHubRefs.ts:5.
const TTL = 5 * time.Minute

// Ref mirrors GitHubRef in apps/server/src/services/redis/gitHubRefs.ts:7-11.
type Ref struct {
	Branch string
	Owner  string
	Repo   string
}

// Key builds `github_ref_commit:v1:{owner}/{repo}:{ref}` under scope integrations,
// lowercasing owner and repo (apps/server/src/services/redis/gitHubRefs.ts:14-15,
// apps/server/src/modules/Redis/keys.ts:407-408).
func Key(ref Ref) string {
	return "github_ref_commit:v1:" + strings.ToLower(ref.Owner) + "/" + strings.ToLower(ref.Repo) + ":" + ref.Branch
}

// Store implements the gitHubRefs Redis domain
// (apps/server/src/services/redis/gitHubRefs.ts:17-49).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a gitHubRefs Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Remember returns the cached commit SHA for ref, or resolves it via resolve(ctx) and stores
// it with SET NX PX 5m. If another writer populated the key concurrently (SET NX did not set),
// re-reads and returns the stored value when available
// (apps/server/src/services/redis/gitHubRefs.ts:24-40).
func (s *Store) Remember(
	ctx context.Context,
	ref Ref,
	resolve func(context.Context) (string, error),
) (string, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations)
	if client == nil {
		return resolve(ctx)
	}

	key := Key(ref)
	if cached, ok, err := platformredis.GetJSON[string](ctx, client, key); err == nil && ok {
		return cached, nil
	}

	commit, err := resolve(ctx)
	if err != nil {
		return "", err
	}

	encoded, err := json.Marshal(commit)
	if err != nil {
		return commit, nil
	}
	stored, err := client.SetNX(ctx, key, string(encoded), TTL)
	if err == nil && !stored {
		if raced, ok, rErr := platformredis.GetJSON[string](ctx, client, key); rErr == nil && ok {
			return raced, nil
		}
	}
	return commit, nil
}

// Record overwrites the cached commit SHA for ref with a 5-minute TTL, swallowing Redis errors
// (apps/server/src/services/redis/gitHubRefs.ts:45-48).
func (s *Store) Record(ctx context.Context, ref Ref, commit string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations)
	if client == nil {
		return
	}
	encoded, err := json.Marshal(commit)
	if err != nil {
		return
	}
	_ = client.Set(ctx, Key(ref), string(encoded), TTL)
}
