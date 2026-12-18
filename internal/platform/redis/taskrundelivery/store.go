package taskrundelivery

import (
	"context"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL and state constants aligned with apps/server/src/services/redis/taskRunDelivery.ts:10-15.
const (
	// LeaseTTL matches LEASE_TTL_MS = 10 * 60 * 1000 (taskRunDelivery.ts:10).
	LeaseTTL = 10 * time.Minute
	// SettledTTL matches SETTLED_TTL_MS = 3 * 24 * 60 * 60 * 1000 (taskRunDelivery.ts:12).
	SettledTTL = 3 * 24 * time.Hour

	ValueSettling = "settling"
	ValueSettled  = "settled"
)

// ClaimResult mirrors TaskRunDeliveryClaim in
// apps/server/src/services/redis/taskRunDelivery.ts:17.
type ClaimResult string

const (
	ClaimClaimed     ClaimResult = "claimed"
	ClaimInProgress  ClaimResult = "in-progress"
	ClaimSettled     ClaimResult = "settled"
	ClaimUnavailable ClaimResult = "unavailable"
)

// Key builds `task_run_delivery:v1:{operationId}` under scope agentRun
// (apps/server/src/modules/Redis/keys.ts:289).
func Key(operationID string) string {
	return "task_run_delivery:v1:" + operationID
}

// Store implements the taskRunDelivery Redis domain
// (apps/server/src/services/redis/taskRunDelivery.ts:25-63).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a taskRunDelivery Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Claim attempts at-most-once ownership of settling operationID's onComplete delivery.
// Uses SET NX PX 10m with "settling"; when already present, reads the key to distinguish
// "settled" vs "in-progress". Returns ClaimUnavailable when Redis is unavailable or fails
// (apps/server/src/services/redis/taskRunDelivery.ts:31-44).
func (s *Store) Claim(ctx context.Context, operationID string) ClaimResult {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return ClaimUnavailable
	}

	key := Key(operationID)
	ok, err := client.SetNX(ctx, key, ValueSettling, LeaseTTL)
	if err != nil {
		return ClaimUnavailable
	}
	if ok {
		return ClaimClaimed
	}

	val, found, err := client.Get(ctx, key)
	if err != nil {
		return ClaimUnavailable
	}
	if found && val == ValueSettled {
		return ClaimSettled
	}
	return ClaimInProgress
}

// MarkSettled records the delivery as settled for 3 days (best effort, swallows errors)
// (apps/server/src/services/redis/taskRunDelivery.ts:47-54).
func (s *Store) MarkSettled(ctx context.Context, operationID string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return
	}
	_ = client.Set(ctx, Key(operationID), ValueSettled, SettledTTL)
}

// Release deletes the settling lease (best effort, swallows errors)
// (apps/server/src/services/redis/taskRunDelivery.ts:57-62).
func (s *Store) Release(ctx context.Context, operationID string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return
	}
	_, _ = client.Del(ctx, Key(operationID))
}
