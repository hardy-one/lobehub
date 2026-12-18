package openapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL constants aligned with apps/server/src/services/redis/openapi.ts:10-17.
const (
	// IdempotencyRecordTTL matches IDEMPOTENCY_RECORD_TTL_SECONDS = 24 * 60 * 60 (openapi.ts:10).
	IdempotencyRecordTTL        = 24 * time.Hour
	idempotencyRecordTTLSeconds = 24 * 60 * 60
	// IdempotencyPendingTTL matches IDEMPOTENCY_PENDING_TTL_SECONDS = 5 * 60 (openapi.ts:17).
	IdempotencyPendingTTL = 5 * time.Minute
)

// Lua scripts mirrored verbatim from apps/server/src/services/redis/openapi.ts:25-49.
var (
	// KEYS[1] = window key; ARGV[1] = ttl seconds.
	hitRateLimitScript = platformredis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then redis.call('EXPIRE', KEYS[1], ARGV[1]) end
return count
`)

	// KEYS[1] = idempotency key; ARGV[1] = claim token; ARGV[2] = 'del' | value; ARGV[3] = ttl seconds.
	ownedClaimWriteScript = platformredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local ok, entry = pcall(cjson.decode, raw)
if not ok or entry.state ~= 'pending' or entry.token ~= ARGV[1] then return 0 end
if ARGV[2] == 'del' then
  redis.call('DEL', KEYS[1])
else
  redis.call('SET', KEYS[1], ARGV[2], 'EX', ARGV[3])
end
return 1
`)
)

// RateLimitScope configures one HitRateLimit call
// (apps/server/src/services/redis/openapi.ts:99-104).
type RateLimitScope struct {
	Bucket        string
	Identity      string
	Limit         int64
	WindowSeconds int64
}

// RateLimitWindow mirrors RateLimitWindow in
// apps/server/src/services/redis/openapi.ts:51-60.
type RateLimitWindow struct {
	Allowed   bool
	Limit     int64
	Remaining int64
	ResetAt   int64
}

// IdempotentResponseRecord mirrors IdempotentResponseRecord in
// apps/server/src/services/redis/openapi.ts:63-72.
type IdempotentResponseRecord struct {
	Body        string  `json:"body"`
	ContentType *string `json:"contentType"`
	Encoding    string  `json:"encoding,omitempty"`
	Status      int     `json:"status"`
}

// IdempotencyClaimState enumerates the states of IdempotencyClaim
// (apps/server/src/services/redis/openapi.ts:78-81).
type IdempotencyClaimState string

const (
	IdempotencyStateClaimed   IdempotencyClaimState = "claimed"
	IdempotencyStatePending   IdempotencyClaimState = "pending"
	IdempotencyStateCompleted IdempotencyClaimState = "completed"
)

// IdempotencyClaim mirrors IdempotencyClaim in
// apps/server/src/services/redis/openapi.ts:78-81.
type IdempotencyClaim struct {
	State       IdempotencyClaimState
	Token       string
	SameRequest bool
	Response    *IdempotentResponseRecord
}

// ClaimIdempotencyScope identifies an Idempotency-Key claim
// (apps/server/src/services/redis/openapi.ts:133-137).
type ClaimIdempotencyScope struct {
	Fingerprint string
	KeyHash     string
	UserID      string
}

// CompleteIdempotencyScope identifies an owned claim completion
// (apps/server/src/services/redis/openapi.ts:166).
type CompleteIdempotencyScope struct {
	Fingerprint string
	KeyHash     string
	Token       string
	UserID      string
}

// ReleaseIdempotencyScope identifies an owned claim release
// (apps/server/src/services/redis/openapi.ts:188).
type ReleaseIdempotencyScope struct {
	KeyHash string
	Token   string
	UserID  string
}

type idempotencyEntry struct {
	Fingerprint string                    `json:"fingerprint"`
	Response    *IdempotentResponseRecord `json:"response,omitempty"`
	State       IdempotencyClaimState     `json:"state"`
	Token       string                    `json:"token,omitempty"`
}

// RateLimitKey builds `rate_limit:v1:{identity}:{bucket}:{windowStart}` under scope openapi
// (apps/server/src/modules/Redis/keys.ts:508-509).
func RateLimitKey(identity, bucket string, windowStart int64) string {
	return "rate_limit:v1:" + identity + ":" + bucket + ":" + strconv.FormatInt(windowStart, 10)
}

// IdempotencyKey builds `idempotency:v1:{userId}:{keyHash}` under scope openapi
// (apps/server/src/modules/Redis/keys.ts:515).
func IdempotencyKey(userID, keyHash string) string {
	return "idempotency:v1:" + userID + ":" + keyHash
}

// Store implements the openapi Redis domain
// (apps/server/src/services/redis/openapi.ts:92-200).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an openapi Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// HitRateLimit atomically counts one request in an epoch-aligned fixed window.
// Returns (nil, false, nil) when Redis is unavailable so the REST layer admits the request
// (apps/server/src/services/redis/openapi.ts:99-123).
func (s *Store) HitRateLimit(ctx context.Context, scope RateLimitScope) (*RateLimitWindow, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOpenAPI)
	if client == nil {
		return nil, false, nil
	}

	nowSeconds := s.mgr.Clock().Now().Unix()
	windowStart := nowSeconds - (nowSeconds % scope.WindowSeconds)
	resetAt := windowStart + scope.WindowSeconds
	key := RateLimitKey(scope.Identity, scope.Bucket, windowStart)

	raw, err := client.EvalScript(ctx, hitRateLimitScript, []string{key}, scope.WindowSeconds+1)
	if err != nil {
		return nil, false, err
	}
	count, ok := toInt64(raw)
	if !ok {
		return nil, false, fmt.Errorf("openapi: unexpected rate limit reply %T", raw)
	}

	remaining := scope.Limit - count
	if remaining < 0 {
		remaining = 0
	}
	return &RateLimitWindow{
		Allowed:   count <= scope.Limit,
		Limit:     scope.Limit,
		Remaining: remaining,
		ResetAt:   resetAt,
	}, true, nil
}

// ClaimIdempotency claims a user's Idempotency-Key for 5 minutes (pending).
// Returns (nil, false, nil) when Redis is unavailable
// (apps/server/src/services/redis/openapi.ts:133-159).
func (s *Store) ClaimIdempotency(ctx context.Context, scope ClaimIdempotencyScope) (*IdempotencyClaim, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOpenAPI)
	if client == nil {
		return nil, false, nil
	}

	key := IdempotencyKey(scope.UserID, scope.KeyHash)
	token := uuid.NewString()
	pending := idempotencyEntry{
		Fingerprint: scope.Fingerprint,
		State:       IdempotencyStatePending,
		Token:       token,
	}
	encoded, err := json.Marshal(pending)
	if err != nil {
		return nil, false, err
	}

	claimed, err := client.SetNX(ctx, key, string(encoded), IdempotencyPendingTTL)
	if err != nil {
		return nil, false, err
	}
	if claimed {
		return &IdempotencyClaim{
			State: IdempotencyStateClaimed,
			Token: token,
		}, true, nil
	}

	raw, ok, err := client.Get(ctx, key)
	if err != nil {
		return nil, false, err
	}
	if !ok || raw == "" {
		// Expired between SET NX and GET: treat as still in flight (openapi.ts:151-153).
		return &IdempotencyClaim{
			State:       IdempotencyStatePending,
			SameRequest: true,
		}, true, nil
	}

	var entry idempotencyEntry
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		return &IdempotencyClaim{
			State:       IdempotencyStatePending,
			SameRequest: true,
		}, true, nil
	}

	sameRequest := entry.Fingerprint == scope.Fingerprint
	if entry.State == IdempotencyStateCompleted {
		return &IdempotencyClaim{
			State:       IdempotencyStateCompleted,
			SameRequest: sameRequest,
			Response:    entry.Response,
		}, true, nil
	}
	return &IdempotencyClaim{
		State:       IdempotencyStatePending,
		SameRequest: sameRequest,
	}, true, nil
}

// CompleteIdempotency stores the first response for 24h only while scope.Token still holds
// the pending claim (apps/server/src/services/redis/openapi.ts:165-185).
func (s *Store) CompleteIdempotency(
	ctx context.Context,
	scope CompleteIdempotencyScope,
	response IdempotentResponseRecord,
) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOpenAPI)
	if client == nil {
		return nil
	}

	entry := idempotencyEntry{
		Fingerprint: scope.Fingerprint,
		Response:    &response,
		State:       IdempotencyStateCompleted,
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = client.EvalScript(
		ctx,
		ownedClaimWriteScript,
		[]string{IdempotencyKey(scope.UserID, scope.KeyHash)},
		scope.Token,
		string(encoded),
		idempotencyRecordTTLSeconds,
	)
	return err
}

// ReleaseIdempotency deletes the key only while scope.Token still holds the pending claim
// (apps/server/src/services/redis/openapi.ts:188-199).
func (s *Store) ReleaseIdempotency(ctx context.Context, scope ReleaseIdempotencyScope) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeOpenAPI)
	if client == nil {
		return nil
	}
	_, err := client.EvalScript(
		ctx,
		ownedClaimWriteScript,
		[]string{IdempotencyKey(scope.UserID, scope.KeyHash)},
		scope.Token,
		"del",
	)
	return err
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
