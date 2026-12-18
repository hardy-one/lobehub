package contextreplay

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// Constants aligned with apps/server/src/services/redis/contextReplay.ts:17-34.
const (
	// TTLSeconds matches CONTEXT_REPLAY_TTL_SECONDS = 60 * 60 (contextReplay.ts:17).
	TTLSeconds = 60 * 60
	// TTL is the 1-hour Redis and fallback retention window (contextReplay.ts:18).
	TTL = time.Duration(TTLSeconds) * time.Second
	// MemoryMaxChars matches MEMORY_MAX_CHARS = 32 * 1024 * 1024 UTF-16 code units
	// (contextReplay.ts:20).
	MemoryMaxChars = 32 * 1024 * 1024
	// RevalidateAfter matches revalidateAfterMs: 10 * 60 * 1000 (contextReplay.ts:33).
	RevalidateAfter = 10 * time.Minute
)

// ErrInvocationMismatch mirrors the invocationId guard in
// apps/server/src/services/redis/contextReplay.ts:114-115.
var ErrInvocationMismatch = errors.New("Context snapshot belongs to another invocation")

// Segment mirrors ContextReplaySegment in
// packages/types/src/message/common/contextReplay.ts:6-10.
type Segment struct {
	Key       string            `json:"key"`
	Messages  []json.RawMessage `json:"messages"`
	SourceIDs []string          `json:"sourceIds"`
}

// ExecutionBinding mirrors ContextReplayExecutionBinding in
// packages/types/src/message/common/contextReplay.ts:19-24.
type ExecutionBinding struct {
	AgentDeviceID   *string `json:"agentDeviceId"`
	ExecutionTarget *string `json:"executionTarget,omitempty"`
	TopicDeviceID   *string `json:"topicDeviceId"`
}

// Snapshot mirrors ContextReplaySnapshot in
// packages/types/src/message/common/contextReplay.ts:26-40.
type Snapshot struct {
	Changes          []Segment         `json:"changes"`
	CreatedBy        string            `json:"createdBy,omitempty"`
	ExecutionBinding *ExecutionBinding `json:"executionBinding,omitempty"`
	HistoryStartID   string            `json:"historyStartId,omitempty"`
	Invalidated      bool              `json:"invalidated,omitempty"`
	InvocationID     string            `json:"invocationId"`
	ParentSnapshotID string            `json:"parentSnapshotId,omitempty"`
	SessionKey       string            `json:"sessionKey"`
	SourceIDs        []string          `json:"sourceIds"`
	System           []json.RawMessage `json:"system,omitempty"`
	ToolDefinitions  map[string]string `json:"toolDefinitions,omitempty"`
	Version          int               `json:"version"`
}

// GetManyResult mirrors the return type of contextReplay.getMany in
// apps/server/src/services/redis/contextReplay.ts:144-147.
type GetManyResult struct {
	Snapshots   map[string]Snapshot
	StoreFailed bool
}

// Options overrides Store bounds (primarily for deterministic LRU/revalidation tests).
// Zero values fall back to baseline defaults (32M chars, 10m revalidate, 3600s TTL).
type Options struct {
	MaxChars        int
	RevalidateAfter time.Duration
	TTL             time.Duration
}

type fallbackEntry struct {
	mu        sync.Mutex
	renewedAt time.Time
	value     string
}

// SnapshotKey builds `context_replay:v1:{userId}:{messageId}` under scope contextReplay
// (which maps to namespace agentRun per keys.ts:296-303,545).
func SnapshotKey(userID, messageID string) string {
	return "context_replay:v1:" + userID + ":" + messageID
}

// Store implements the contextReplay Redis domain
// (apps/server/src/services/redis/contextReplay.ts:108-180).
// It combines a content-hash ValidatedCache (with 10m local serve + Redis TTL renewal on
// revalidation) and a process-local StringLRU fallback for Redis outages or Redis-less deployments.
type Store struct {
	mgr       *platformredis.Manager
	ttl       time.Duration
	confirmed *platformredis.ValidatedCache
	fallback  *platformredis.StringLRU[*fallbackEntry]
}

// New creates a contextReplay Store with baseline constants (32M chars, 10m revalidate, 1h TTL).
func New(mgr *platformredis.Manager) *Store {
	return NewWithOptions(mgr, Options{})
}

// NewWithOptions creates a contextReplay Store with custom cache limits (zero values use defaults).
func NewWithOptions(mgr *platformredis.Manager, opts Options) *Store {
	maxChars := opts.MaxChars
	if maxChars <= 0 {
		maxChars = MemoryMaxChars
	}
	reval := opts.RevalidateAfter
	if reval <= 0 {
		reval = RevalidateAfter
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = TTL
	}
	renewSeconds := int(ttl / time.Second)
	if renewSeconds <= 0 {
		renewSeconds = TTLSeconds
	}
	return &Store{
		mgr: mgr,
		ttl: ttl,
		confirmed: platformredis.NewValidatedCache(platformredis.ValidatedCacheOptions{
			MaxChars:        maxChars,
			RenewTTLSeconds: renewSeconds,
			RevalidateAfter: reval,
			Clock:           mgr.Clock(),
		}),
		fallback: platformredis.NewStringLRU[*fallbackEntry](maxChars, func(e *fallbackEntry) string {
			return e.value
		}),
	}
}

// Commit writes a write-once replay snapshot for (userID, messageID) with 1h TTL.
// When messageID is omitted, snapshot.InvocationID is used.
// Mirrors contextReplay.commit in apps/server/src/services/redis/contextReplay.ts:109-142.
func (s *Store) Commit(
	ctx context.Context,
	userID string,
	snapshot Snapshot,
	messageID ...string,
) (Snapshot, error) {
	msgID := snapshot.InvocationID
	if len(messageID) > 0 && messageID[0] != "" {
		msgID = messageID[0]
	}
	if snapshot.InvocationID != msgID {
		return Snapshot{}, ErrInvocationMismatch
	}

	key := SnapshotKey(userID, msgID)
	committed := snapshot
	committed.CreatedBy = userID

	client := s.mgr.ServiceClient(ctx, platformredis.ScopeContextReplay)
	if client == nil {
		return s.commitToFallback(key, committed), nil
	}

	encodedBytes, err := json.Marshal(committed)
	if err != nil {
		return Snapshot{}, err
	}
	encoded := string(encodedBytes)

	result, err := withOneRetry(func() (Snapshot, error) {
		writtenAt := s.mgr.Clock().Now()
		ok, setErr := client.SetNX(ctx, key, encoded, s.ttl)
		if setErr != nil {
			return Snapshot{}, setErr
		}
		if ok {
			s.confirmWrite(key, encoded, writtenAt)
			return committed, nil
		}

		// Another worker wrote it; drop any local copy so reads confirm the stored value
		// (contextReplay.ts:128-136).
		s.confirmed.Forget(key)
		s.fallback.Delete(key)

		raw, found, getErr := client.Get(ctx, key)
		if getErr != nil {
			return Snapshot{}, getErr
		}
		if found {
			existing, pErr := parseSnapshot(raw)
			if pErr == nil {
				return existing, nil
			}
		}

		if err := client.Set(ctx, key, encoded, s.ttl); err != nil {
			return Snapshot{}, err
		}
		s.confirmWrite(key, encoded, writtenAt)
		return committed, nil
	})
	if err != nil {
		return s.commitToFallback(key, committed), nil
	}
	return result, nil
}

// GetMany fetches replay snapshots for messageIDs (deduplicated).
// Confirmed entries within RevalidateAfter (10m) are served from the process-local LRU;
// older/missing entries are validated against Redis in one conditional-get round trip that
// renews their TTL to 3600s without re-downloading unchanged values.
// On Redis failure or unavailable enabled Redis, falls back to local copies and sets StoreFailed=true
// (apps/server/src/services/redis/contextReplay.ts:144-179).
func (s *Store) GetMany(ctx context.Context, userID string, messageIDs []string) GetManyResult {
	ids := dedupe(messageIDs)
	if len(ids) == 0 {
		return GetManyResult{Snapshots: map[string]Snapshot{}, StoreFailed: false}
	}

	client := s.mgr.ServiceClient(ctx, platformredis.ScopeContextReplay)
	if client != nil {
		keys := make([]string, len(ids))
		for i, id := range ids {
			keys[i] = SnapshotKey(userID, id)
		}
		values, err := withOneRetry(func() (map[string]string, error) {
			return s.confirmed.Read(ctx, client, keys)
		})
		if err == nil {
			for k := range values {
				s.fallback.Delete(k)
			}
			snapshots := make(map[string]Snapshot, len(values))
			for _, id := range ids {
				if raw, ok := values[SnapshotKey(userID, id)]; ok {
					if snap, pErr := parseSnapshot(raw); pErr == nil {
						snapshots[id] = snap
					}
				}
			}
			return GetManyResult{Snapshots: snapshots, StoreFailed: false}
		}
		return GetManyResult{Snapshots: s.recallLocal(userID, ids), StoreFailed: true}
	}

	// An enabled Redis that cannot be reached is a store failure; a Redis-less deployment is not
	// (contextReplay.ts:177-178).
	return GetManyResult{
		Snapshots:   s.recallLocal(userID, ids),
		StoreFailed: s.mgr.Config().Enabled(),
	}
}

func (s *Store) confirmWrite(key, value string, writtenAt time.Time) {
	s.confirmed.Remember(key, value, writtenAt)
	s.fallback.Delete(key)
}

func (s *Store) recallFallback(key string) (string, bool) {
	entry, ok := s.fallback.Get(key)
	if !ok {
		return "", false
	}
	now := s.mgr.Clock().Now()
	entry.mu.Lock()
	expired := now.Sub(entry.renewedAt) >= s.ttl
	if !expired {
		entry.renewedAt = now
	}
	val := entry.value
	entry.mu.Unlock()

	if expired {
		s.fallback.Delete(key)
		return "", false
	}
	return val, true
}

func (s *Store) recallLocal(userID string, ids []string) map[string]Snapshot {
	out := make(map[string]Snapshot, len(ids))
	for _, id := range ids {
		key := SnapshotKey(userID, id)
		raw, ok := s.confirmed.Peek(key, s.ttl)
		if !ok {
			raw, ok = s.recallFallback(key)
		}
		if !ok {
			continue
		}
		if snap, err := parseSnapshot(raw); err == nil {
			out[id] = snap
		}
	}
	return out
}

func (s *Store) commitToFallback(key string, committed Snapshot) Snapshot {
	raw, ok := s.confirmed.Peek(key, s.ttl)
	if !ok {
		raw, ok = s.recallFallback(key)
	}
	if ok {
		if existing, err := parseSnapshot(raw); err == nil {
			return existing
		}
	}
	if encoded, err := json.Marshal(committed); err == nil {
		s.fallback.Set(key, &fallbackEntry{
			renewedAt: s.mgr.Clock().Now(),
			value:     string(encoded),
		})
	}
	return committed
}

func parseSnapshot(raw string) (Snapshot, error) {
	var snap Snapshot
	err := json.Unmarshal([]byte(raw), &snap)
	return snap, err
}

func withOneRetry[T any](run func() (T, error)) (T, error) {
	res, err := run()
	if err == nil {
		return res, nil
	}
	return run()
}

func dedupe(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
