package agentrunslots

import (
	"context"
	"fmt"
	"strconv"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// Status is the outcome of Acquire.
type Status string

const (
	StatusAcquired    Status = "acquired"
	StatusFull        Status = "full"
	StatusUnavailable Status = "unavailable"
)

// AcquireOptions configures an Acquire attempt.
type AcquireOptions struct {
	// Limit is the maximum live leases counting this one. Nil means no limit (-1 in Lua).
	Limit *int
	// TTL is the lease duration.
	TTL time.Duration
}

// AcquireResult is returned by Acquire.
type AcquireResult struct {
	Status   Status
	InFlight int
}

var acquireScript = platformredis.NewScript(`
local now = tonumber(ARGV[2])
local entries = redis.call('HGETALL', KEYS[1])
local others = 0
for i = 1, #entries, 2 do
  if tonumber(entries[i + 1]) <= now then
    redis.call('HDEL', KEYS[1], entries[i])
  elseif entries[i] ~= ARGV[1] then
    others = others + 1
  end
end
local limit = tonumber(ARGV[4])
if limit >= 0 and others >= limit and redis.call('HEXISTS', KEYS[1], ARGV[1]) == 0 then
  return { 0, others }
end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[3])
redis.call('PEXPIREAT', KEYS[1], ARGV[3])
return { 1, others + 1 }
`)

var renewScript = platformredis.NewScript(`
if redis.call('HEXISTS', KEYS[1], ARGV[1]) == 0 then return 0 end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
redis.call('PEXPIREAT', KEYS[1], ARGV[2])
return 1
`)

var rebindScript = platformredis.NewScript(`
if redis.call('HDEL', KEYS[1], ARGV[1]) == 0 then return 0 end
redis.call('HSET', KEYS[1], ARGV[2], ARGV[3])
redis.call('PEXPIREAT', KEYS[1], ARGV[3])
return 1
`)

// Key builds the relative Redis key `run_slots:v1:{userId}` under scope agentRun.
func Key(userID string) string {
	return "run_slots:v1:" + userID
}

// Store implements the agentRunSlots Redis domain (apps/server/src/services/redis/agentRunSlots.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentRunSlots Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Acquire takes a lease for holderID or refreshes one it already holds.
// Returns StatusUnavailable when Redis is unavailable or returns an error (fail-open).
func (s *Store) Acquire(ctx context.Context, userID, holderID string, opts AcquireOptions) AcquireResult {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return AcquireResult{Status: StatusUnavailable}
	}

	nowMs := s.mgr.Clock().Now().UnixMilli()
	expiresAtMs := nowMs + opts.TTL.Milliseconds()
	limit := -1
	if opts.Limit != nil {
		limit = *opts.Limit
	}

	raw, err := client.EvalScript(
		ctx,
		acquireScript,
		[]string{Key(userID)},
		holderID,
		strconv.FormatInt(nowMs, 10),
		strconv.FormatInt(expiresAtMs, 10),
		strconv.Itoa(limit),
	)
	if err != nil {
		return AcquireResult{Status: StatusUnavailable}
	}

	vals, ok := raw.([]any)
	if !ok || len(vals) < 2 {
		return AcquireResult{Status: StatusUnavailable}
	}
	taken, err1 := toInt64(vals[0])
	inFlight, err2 := toInt64(vals[1])
	if err1 != nil || err2 != nil {
		return AcquireResult{Status: StatusUnavailable}
	}

	status := StatusFull
	if taken == 1 {
		status = StatusAcquired
	}
	return AcquireResult{
		Status:   status,
		InFlight: int(inFlight),
	}
}

// Rebind moves a lease from fromHolderID to toHolderID and refreshes expiry (best effort).
func (s *Store) Rebind(ctx context.Context, userID, fromHolderID, toHolderID string, ttl time.Duration) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return
	}
	expiresAtMs := s.mgr.Clock().Now().UnixMilli() + ttl.Milliseconds()
	_, _ = client.EvalScript(
		ctx,
		rebindScript,
		[]string{Key(userID)},
		fromHolderID,
		toHolderID,
		strconv.FormatInt(expiresAtMs, 10),
	)
}

// Release frees holderID's slot (best effort).
func (s *Store) Release(ctx context.Context, userID, holderID string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return
	}
	_, _ = client.HDel(ctx, Key(userID), holderID)
}

// Renew extends an existing lease; never recreates one that lapsed (best effort).
func (s *Store) Renew(ctx context.Context, userID, holderID string, ttl time.Duration) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return
	}
	expiresAtMs := s.mgr.Clock().Now().UnixMilli() + ttl.Milliseconds()
	_, _ = client.EvalScript(
		ctx,
		renewScript,
		[]string{Key(userID)},
		holderID,
		strconv.FormatInt(expiresAtMs, 10),
	)
}

func toInt64(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case string:
		return strconv.ParseInt(n, 10, 64)
	default:
		return 0, fmt.Errorf("unexpected integer type %T", v)
	}
}
