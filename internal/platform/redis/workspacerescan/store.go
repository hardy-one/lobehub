package workspacerescan

import (
	"context"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// ClaimTTL matches `45 * 1000` in apps/server/src/services/redis/workspaceRescan.ts:17.
// Covers the 30s scan timeout plus writeback; claims expire rather than release early.
const ClaimTTL = 45 * time.Second

// Scope identifies one bound directory rescan target
// (apps/server/src/services/redis/workspaceRescan.ts:8).
type Scope struct {
	CWD         string
	DeviceID    string
	UserID      string
	WorkspaceID string
}

// Key builds `workspace_rescan_claim:v1:{userId}:{pool}:{deviceId}:{cwd}` under scope
// sendPathCache, where pool is workspaceId or "personal" when empty
// (apps/server/src/modules/Redis/keys.ts:497-498, workspaceRescan.ts:11-16).
func Key(scope Scope) string {
	pool := scope.WorkspaceID
	if pool == "" {
		pool = "personal"
	}
	return "workspace_rescan_claim:v1:" + scope.UserID + ":" + pool + ":" + scope.DeviceID + ":" + scope.CWD
}

// Store implements the workspaceRescan Redis domain
// (apps/server/src/services/redis/workspaceRescan.ts:7-20).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a workspaceRescan Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Claim acquires a 45s one-shot claim for rescanning scope via SET NX PX, degrading to
// a process-local claim when Redis is unavailable or fails
// (apps/server/src/services/redis/workspaceRescan.ts:8-19, cache.ts:85-99).
func (s *Store) Claim(ctx context.Context, scope Scope) bool {
	return s.mgr.ClaimOnce(ctx, platformredis.ScopeSendPathCache, Key(scope), ClaimTTL)
}
