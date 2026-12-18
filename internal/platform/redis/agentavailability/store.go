package agentavailability

import (
	"context"
	"encoding/json"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL constants aligned with apps/server/src/services/redis/agentAvailability.ts:26-33.
const (
	// DeviceTTL matches DEVICE_TTL_MS = 30 * 1000 (agentAvailability.ts:26).
	DeviceTTL = 30 * time.Second
	// QuotaTTL matches QUOTA_TTL_MS = 60 * 1000 (agentAvailability.ts:28).
	QuotaTTL = 60 * time.Second
	// QuotaExhaustedMaxTTL matches QUOTA_EXHAUSTED_MAX_TTL_MS = 10 * 60 * 1000 (agentAvailability.ts:33).
	QuotaExhaustedMaxTTL = 10 * time.Minute
)

// ManagedDevicePhase mirrors ManagedDevicePhase in packages/types/src/managedDevice.ts:29-39.
type ManagedDevicePhase string

const (
	PhasePending    ManagedDevicePhase = "pending"
	PhaseRunning    ManagedDevicePhase = "running"
	PhaseWaking     ManagedDevicePhase = "waking"
	PhaseSuspending ManagedDevicePhase = "suspending"
	PhaseSuspended  ManagedDevicePhase = "suspended"
	PhaseFailed     ManagedDevicePhase = "failed"
	PhaseDeleting   ManagedDevicePhase = "deleting"
)

// CachedDevicePresence mirrors CachedDevicePresence in
// apps/server/src/services/redis/agentAvailability.ts:8-11.
type CachedDevicePresence struct {
	ManagedPhase ManagedDevicePhase `json:"managedPhase,omitempty"`
	Online       bool               `json:"online"`
}

// CachedAgentQuota mirrors CachedAgentQuota in
// apps/server/src/services/redis/agentAvailability.ts:14-17.
type CachedAgentQuota struct {
	Exhausted bool   `json:"exhausted"`
	ResetsAt  *int64 `json:"resetsAt,omitempty"`
}

// AgentQuotaKey mirrors AgentQuotaKey in
// apps/server/src/services/redis/agentAvailability.ts:20-23.
type AgentQuotaKey struct {
	AgentID  string
	DeviceID string
}

// AgentQuotaEntry pairs an AgentQuotaKey with its verdict for RememberQuotas
// (apps/server/src/services/redis/agentAvailability.ts:101).
type AgentQuotaEntry struct {
	AgentID  string
	DeviceID string
	Quota    CachedAgentQuota
}

// DeviceKey builds `device:v1:{pool}:{deviceId}` under scope agentAvailability
// (apps/server/src/modules/Redis/keys.ts:123).
func DeviceKey(pool, deviceID string) string {
	return "device:v1:" + pool + ":" + deviceID
}

// QuotaKey builds `quota:v1:{userId}:{pool}:{agentId}:{deviceId|none}` under scope agentAvailability
// (apps/server/src/modules/Redis/keys.ts:128-129).
func QuotaKey(userID, pool, agentID, deviceID string) string {
	if deviceID == "" {
		deviceID = "none"
	}
	return "quota:v1:" + userID + ":" + pool + ":" + agentID + ":" + deviceID
}

// QuotaTTLFor computes the cache TTL for a quota reading, matching quotaTtlMs in
// apps/server/src/services/redis/agentAvailability.ts:65-68.
func QuotaTTLFor(quota CachedAgentQuota, now time.Time) time.Duration {
	nowMs := now.UnixMilli()
	if quota.Exhausted && quota.ResetsAt != nil && *quota.ResetsAt > nowMs {
		rem := time.Duration(*quota.ResetsAt-nowMs) * time.Millisecond
		if rem < QuotaExhaustedMaxTTL {
			return clampTTL(rem)
		}
		return QuotaExhaustedMaxTTL
	}
	return QuotaTTL
}

func clampTTL(d time.Duration) time.Duration {
	if d < time.Millisecond {
		return time.Millisecond
	}
	return d
}

// Store implements the agentAvailability Redis domain
// (apps/server/src/services/redis/agentAvailability.ts:70-111).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentAvailability Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// ReadDevices fetches remembered presence for deviceIDs in pool via a single MGET.
// Missing keys, malformed JSON, unavailable Redis, or read errors return nil entries
// (apps/server/src/services/redis/agentAvailability.ts:45-53,72-75).
func (s *Store) ReadDevices(ctx context.Context, pool string, deviceIDs []string) []*CachedDevicePresence {
	keys := make([]string, len(deviceIDs))
	for i, id := range deviceIDs {
		keys[i] = DeviceKey(pool, id)
	}
	return readMany[CachedDevicePresence](ctx, s.mgr, keys)
}

// RememberDevices writes device presence entries in a single pipeline with 30s TTL.
// Fire-and-forget: unavailable Redis or pipeline errors are swallowed
// (apps/server/src/services/redis/agentAvailability.ts:56-63,77-84).
func (s *Store) RememberDevices(ctx context.Context, pool string, devices map[string]CachedDevicePresence) {
	if len(devices) == 0 {
		return
	}
	entries := make([]writeEntry, 0, len(devices))
	for deviceID, val := range devices {
		entries = append(entries, writeEntry{
			key:   DeviceKey(pool, deviceID),
			ttl:   DeviceTTL,
			value: val,
		})
	}
	writeMany(ctx, s.mgr, entries)
}

// ReadQuotas fetches remembered quota verdicts for keys via a single MGET.
// Missing keys, malformed JSON, unavailable Redis, or read errors return nil entries
// (apps/server/src/services/redis/agentAvailability.ts:45-53,87-92).
func (s *Store) ReadQuotas(ctx context.Context, userID, pool string, keys []AgentQuotaKey) []*CachedAgentQuota {
	redisKeys := make([]string, len(keys))
	for i, k := range keys {
		redisKeys[i] = QuotaKey(userID, pool, k.AgentID, k.DeviceID)
	}
	return readMany[CachedAgentQuota](ctx, s.mgr, redisKeys)
}

// RememberQuotas writes quota verdicts in a single pipeline. Spent quotas use
// min(resetsAt - now, 10m); others use 60s. Fire-and-forget: errors are swallowed
// (apps/server/src/services/redis/agentAvailability.ts:56-68,98-110).
func (s *Store) RememberQuotas(
	ctx context.Context,
	userID, pool string,
	entries []AgentQuotaEntry,
	now ...time.Time,
) {
	if len(entries) == 0 {
		return
	}
	ts := s.mgr.Clock().Now()
	if len(now) > 0 && !now[0].IsZero() {
		ts = now[0]
	}
	writes := make([]writeEntry, len(entries))
	for i, e := range entries {
		writes[i] = writeEntry{
			key:   QuotaKey(userID, pool, e.AgentID, e.DeviceID),
			ttl:   QuotaTTLFor(e.Quota, ts),
			value: e.Quota,
		}
	}
	writeMany(ctx, s.mgr, writes)
}

type writeEntry struct {
	key   string
	ttl   time.Duration
	value any
}

func readMany[T any](ctx context.Context, mgr *platformredis.Manager, keys []string) []*T {
	out := make([]*T, len(keys))
	if len(keys) == 0 {
		return out
	}
	client := mgr.ServiceClient(ctx, platformredis.ScopeAgentAvailability)
	if client == nil {
		return out
	}
	raws, err := client.MGet(ctx, keys...)
	if err != nil {
		return out
	}
	for i, raw := range raws {
		if raw == nil || i >= len(out) {
			continue
		}
		var parsed T
		if err := json.Unmarshal([]byte(*raw), &parsed); err != nil {
			continue
		}
		out[i] = &parsed
	}
	return out
}

func writeMany(ctx context.Context, mgr *platformredis.Manager, entries []writeEntry) {
	if len(entries) == 0 {
		return
	}
	client := mgr.ServiceClient(ctx, platformredis.ScopeAgentAvailability)
	if client == nil {
		return
	}
	pipe := client.Pipeline()
	written := false
	for _, e := range entries {
		encoded, err := json.Marshal(e.value)
		if err != nil {
			continue
		}
		pipe.Set(ctx, e.key, string(encoded), clampTTL(e.ttl))
		written = true
	}
	if !written {
		return
	}
	_, _ = pipe.Exec(ctx)
}
