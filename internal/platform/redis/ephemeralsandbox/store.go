package ephemeralsandbox

import (
	"context"
	"math"
	"strconv"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL matches TTL_SECONDS = 30 days in apps/server/src/services/redis/ephemeralSandbox.ts.
const TTL = 30 * 24 * time.Hour

// Activity mirrors EphemeralSandboxActivity (epoch ms timestamps).
type Activity struct {
	ActiveAt       *int64
	AliveAt        *int64
	KeepAliveUntil *int64
	RecycledAt     *int64
}

// Key builds `ephemeral_sandbox:v1:{userId}:{topicId}` under scope lobechat.
func Key(userID, topicID string) string {
	return "ephemeral_sandbox:v1:" + userID + ":" + topicID
}

// Store implements the ephemeralSandbox Redis domain (apps/server/src/services/redis/ephemeralSandbox.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an ephemeralSandbox Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Read returns the recorded sandbox activity for (userID, topicID).
//
// Return semantics match TS `Promise<EphemeralSandboxActivity | null | undefined>`:
//   - (nil, false): Redis unavailable or HGETALL failed (TS `undefined`)
//   - (nil, true):  Redis available, no valid positive fields recorded (TS `null`)
//   - (&act, true): Redis available, at least one field recorded
func (s *Store) Read(ctx context.Context, userID, topicID string) (activity *Activity, available bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return nil, false
	}

	raw, err := client.HGetAll(ctx, Key(userID, topicID))
	if err != nil {
		return nil, false
	}

	var rec Activity
	hasAny := false
	if v, ok := parsePositiveMs(raw["activeAt"]); ok {
		rec.ActiveAt = &v
		hasAny = true
	}
	if v, ok := parsePositiveMs(raw["aliveAt"]); ok {
		rec.AliveAt = &v
		hasAny = true
	}
	if v, ok := parsePositiveMs(raw["keepAliveUntil"]); ok {
		rec.KeepAliveUntil = &v
		hasAny = true
	}
	if v, ok := parsePositiveMs(raw["recycledAt"]); ok {
		rec.RecycledAt = &v
		hasAny = true
	}

	if !hasAny {
		return nil, true
	}
	return &rec, true
}

// RecordAgentActivity stamps activeAt and aliveAt to now (and optional keepAliveUntil when > 0)
// and refreshes the 30-day TTL in a pipeline. Propagates pipeline errors.
func (s *Store) RecordAgentActivity(ctx context.Context, userID, topicID string, keepAliveUntil *int64) error {
	now := s.mgr.Clock().Now().UnixMilli()
	fields := map[string]int64{
		"activeAt": now,
		"aliveAt":  now,
	}
	if keepAliveUntil != nil && *keepAliveUntil > 0 {
		fields["keepAliveUntil"] = *keepAliveUntil
	}
	return s.stamp(ctx, userID, topicID, fields)
}

// RecordAlive stamps aliveAt to now and refreshes the 30-day TTL.
func (s *Store) RecordAlive(ctx context.Context, userID, topicID string) error {
	return s.stamp(ctx, userID, topicID, map[string]int64{
		"aliveAt": s.mgr.Clock().Now().UnixMilli(),
	})
}

// RecordRecycled stamps recycledAt to now and refreshes the 30-day TTL.
func (s *Store) RecordRecycled(ctx context.Context, userID, topicID string) error {
	return s.stamp(ctx, userID, topicID, map[string]int64{
		"recycledAt": s.mgr.Clock().Now().UnixMilli(),
	})
}

func (s *Store) stamp(ctx context.Context, userID, topicID string, values map[string]int64) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return nil
	}

	key := Key(userID, topicID)
	pipe := client.Pipeline()
	for field, val := range values {
		pipe.HSet(ctx, key, field, strconv.FormatInt(val, 10))
	}
	pipe.Expire(ctx, key, TTL)
	_, err := pipe.Exec(ctx)
	return err
}

func parsePositiveMs(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, n > 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, false
	}
	return int64(f), true
}
