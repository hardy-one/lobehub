package channelwatch

import (
	"context"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// StoppedTTL matches STOPPED_TTL_MS = 5 * 24 * 60 * 60 * 1000 in
// apps/server/src/services/redis/channelWatch.ts:8.
const StoppedTTL = 5 * 24 * time.Hour

// StoppedKey builds `channel_watch_stopped:v1:{watchId}` under scope agentSteer
// (apps/server/src/modules/Redis/keys.ts:319).
func StoppedKey(watchID string) string {
	return "channel_watch_stopped:v1:" + watchID
}

// Store implements the channelWatch Redis domain
// (apps/server/src/services/redis/channelWatch.ts:11-28).
// Although baseline 5270b46b30a has no production callers yet, the contract is
// implemented in full.
type Store struct {
	mgr *platformredis.Manager
}

// New creates a channelWatch Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Stop records a 5-day stop mark for watchID.
// Returns (false, nil) when Redis is unavailable, (true, nil) on success, or (false, err)
// if the SET command fails (apps/server/src/services/redis/channelWatch.ts:13-20).
func (s *Store) Stop(ctx context.Context, watchID string) (bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return false, nil
	}
	if err := client.Set(ctx, StoppedKey(watchID), "1", StoppedTTL); err != nil {
		return false, err
	}
	return true, nil
}

// IsStopped reports whether watchID has a stop mark.
// Returns false when Redis is unavailable, the key is missing/empty, or a read fails
// (apps/server/src/services/redis/channelWatch.ts:23-27).
func (s *Store) IsStopped(ctx context.Context, watchID string) bool {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return false
	}
	raw, ok, err := client.Get(ctx, StoppedKey(watchID))
	if err != nil || !ok {
		return false
	}
	return raw != ""
}
