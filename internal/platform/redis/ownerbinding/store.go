package ownerbinding

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// Constants aligned with apps/server/src/services/redis/ownerBinding.ts:5-12.
const (
	// TTL matches OWNER_BINDING_TTL_SECONDS = 15 * 60 (ownerBinding.ts:5).
	TTL = 15 * time.Minute
	// SenderMaxAttempts matches OWNER_BINDING_SENDER_MAX_ATTEMPTS = 5 (ownerBinding.ts:8).
	SenderMaxAttempts = 5
	// GlobalMaxAttempts matches OWNER_BINDING_GLOBAL_MAX_ATTEMPTS = 20 (ownerBinding.ts:11).
	GlobalMaxAttempts = 20
	// GlobalWindow matches OWNER_BINDING_GLOBAL_WINDOW_SECONDS = 60 (ownerBinding.ts:12).
	GlobalWindow = 60 * time.Second
)

// Lua scripts mirrored verbatim from apps/server/src/services/redis/ownerBinding.ts:22-70.
var (
	// ARGV: code, sender id, sender ceiling, global ceiling, window millis, now millis.
	// Returns 1 claimed, 0 invalid, -1 already claimed, -2 throttled.
	claimScript = platformredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local state = cjson.decode(raw)
local now = tonumber(ARGV[6])
if not state.globalResetAt or now >= state.globalResetAt then
  state.global = 0
  state.globalResetAt = now + tonumber(ARGV[5])
end
local attempts = state.attempts or {}
local senderAttempts = attempts[ARGV[2]] or 0
if senderAttempts >= tonumber(ARGV[3]) or state.global >= tonumber(ARGV[4]) then return -2 end

local ttl = redis.call('PTTL', KEYS[1])
if ttl <= 0 then return 0 end

if state.code ~= ARGV[1] then
  attempts[ARGV[2]] = senderAttempts + 1
  state.attempts = attempts
  state.global = state.global + 1
  redis.call('SET', KEYS[1], cjson.encode(state), 'PX', ttl)
  return 0
end
if state.claimed then return -1 end
state.claimed = true
state.attempts = {}
redis.call('SET', KEYS[1], cjson.encode(state), 'PX', ttl)
return 1
`)

	completeScript = platformredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local state = cjson.decode(raw)
if state.code ~= ARGV[1] or not state.claimed then return 0 end
return redis.call('DEL', KEYS[1])
`)

	releaseScript = platformredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local state = cjson.decode(raw)
if state.code ~= ARGV[1] or not state.claimed then return 0 end
local ttl = redis.call('PTTL', KEYS[1])
if ttl <= 0 then return 0 end
state.claimed = false
redis.call('SET', KEYS[1], cjson.encode(state), 'PX', ttl)
return 1
`)
)

// ClaimResult mirrors OwnerBindingClaimResult in
// apps/server/src/services/redis/ownerBinding.ts:72.
type ClaimResult string

const (
	ClaimClaimed     ClaimResult = "claimed"
	ClaimInvalid     ClaimResult = "invalid"
	ClaimThrottled   ClaimResult = "throttled"
	ClaimUnavailable ClaimResult = "unavailable"
)

// CompleteResult mirrors OwnerBindingCompleteResult in
// apps/server/src/services/redis/ownerBinding.ts:73.
type CompleteResult string

const (
	CompleteConsumed    CompleteResult = "consumed"
	CompleteInvalid     CompleteResult = "invalid"
	CompleteUnavailable CompleteResult = "unavailable"
)

type bindingState struct {
	Attempts map[string]int `json:"attempts"`
	Claimed  bool           `json:"claimed"`
	Code     string         `json:"code"`
	Global   int            `json:"global"`
}

// CodeKey builds `owner-binding:{platform}:{applicationId}` under scope ownerBinding
// (namespace `bot`; apps/server/src/modules/Redis/keys.ts:59,237-238,555).
func CodeKey(platform, applicationID string) string {
	return "owner-binding:" + platform + ":" + applicationID
}

// Store implements the ownerBinding Redis domain
// (apps/server/src/services/redis/ownerBinding.ts:75-166).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an ownerBinding Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Issue stores the bot's only current owner binding code for 15 minutes, replacing any prior code.
// Returns (expiresAtUnixMs, true) on success, or (0, false) on unavailable Redis or error
// (apps/server/src/services/redis/ownerBinding.ts:77-93).
func (s *Store) Issue(ctx context.Context, platform, applicationID, code string) (int64, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOwnerBinding)
	if client == nil {
		return 0, false
	}
	expiresAt := s.mgr.Clock().Now().Add(TTL).UnixMilli()
	payload, err := json.Marshal(bindingState{
		Attempts: map[string]int{},
		Claimed:  false,
		Code:     code,
		Global:   0,
	})
	if err != nil {
		return 0, false
	}
	if err := client.Set(ctx, CodeKey(platform, applicationID), string(payload), TTL); err != nil {
		return 0, false
	}
	return expiresAt, true
}

// Claim atomically validates and claims the current code, tracking wrong-guess limits per sender
// (max 5) and globally per 60s window (max 20)
// (apps/server/src/services/redis/ownerBinding.ts:96-125).
func (s *Store) Claim(ctx context.Context, platform, applicationID, code, senderID string) ClaimResult {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOwnerBinding)
	if client == nil {
		return ClaimUnavailable
	}
	raw, err := client.EvalScript(
		ctx,
		claimScript,
		[]string{CodeKey(platform, applicationID)},
		code,
		senderID,
		SenderMaxAttempts,
		GlobalMaxAttempts,
		GlobalWindow.Milliseconds(),
		s.mgr.Clock().Now().UnixMilli(),
	)
	if err != nil {
		return ClaimUnavailable
	}
	n, ok := toInt64(raw)
	if !ok {
		return ClaimUnavailable
	}
	switch n {
	case 1:
		return ClaimClaimed
	case -2:
		return ClaimThrottled
	case 0, -1:
		return ClaimInvalid
	default:
		return ClaimUnavailable
	}
}

// Complete consumes (deletes) the claimed code after persistence succeeds
// (apps/server/src/services/redis/ownerBinding.ts:128-148).
func (s *Store) Complete(ctx context.Context, platform, applicationID, code string) CompleteResult {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOwnerBinding)
	if client == nil {
		return CompleteUnavailable
	}
	raw, err := client.EvalScript(ctx, completeScript, []string{CodeKey(platform, applicationID)}, code)
	if err != nil {
		return CompleteUnavailable
	}
	if n, ok := toInt64(raw); ok && n == 1 {
		return CompleteConsumed
	}
	return CompleteInvalid
}

// Release clears the claimed flag if persistence failed, preserving remaining TTL
// (apps/server/src/services/redis/ownerBinding.ts:151-165).
func (s *Store) Release(ctx context.Context, platform, applicationID, code string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOwnerBinding)
	if client == nil {
		return
	}
	_, _ = client.EvalScript(ctx, releaseScript, []string{CodeKey(platform, applicationID)}, code)
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case string:
		p, err := strconv.ParseInt(n, 10, 64)
		return p, err == nil
	default:
		return 0, false
	}
}
