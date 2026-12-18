package agentsignal

import (
	"context"
	"fmt"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL constants aligned with apps/server/src/services/redis/agentSignal.ts:10-13.
const (
	// ClassifierCallsTTL matches CLASSIFIER_CALLS_TTL_SECONDS = 2 * 24 * 60 * 60 (agentSignal.ts:10).
	ClassifierCallsTTL = 2 * 24 * time.Hour
	// DeclarationSlotsTTL matches DECLARATION_SLOTS_TTL_SECONDS = 24 * 60 * 60 (agentSignal.ts:11).
	DeclarationSlotsTTL = 24 * time.Hour
	// ManualTriggerWindowTTL matches MANUAL_TRIGGER_WINDOW_SECONDS = 60 * 60 (agentSignal.ts:12).
	ManualTriggerWindowTTL = time.Hour
	// NightlyTopicsTTL matches NIGHTLY_TOPICS_TTL_SECONDS = 3 * 24 * 60 * 60 (agentSignal.ts:13).
	NightlyTopicsTTL        = 3 * 24 * time.Hour
	nightlyTopicsTTLSeconds = 3 * 24 * 60 * 60
)

// claimNightlyTopicsScript mirrors CLAIM_NIGHTLY_TOPICS_SCRIPT in
// apps/server/src/services/redis/agentSignal.ts:22-38.
// KEYS[1] = set key; ARGV[1] = limit; ARGV[2] = ttl seconds; ARGV[3..] = topic ids.
var claimNightlyTopicsScript = platformredis.NewScript(`
local admitted = {}
local count = redis.call('SCARD', KEYS[1])
local limit = tonumber(ARGV[1])
for i = 3, #ARGV do
  local id = ARGV[i]
  if redis.call('SISMEMBER', KEYS[1], id) == 1 then
    table.insert(admitted, id)
  elseif count < limit then
    redis.call('SADD', KEYS[1], id)
    count = count + 1
    table.insert(admitted, id)
  end
end
redis.call('EXPIRE', KEYS[1], ARGV[2])
return admitted
`)

// ClassifierCallScope identifies a user's UTC day classifier-call counter
// (apps/server/src/services/redis/agentSignal.ts:51).
type ClassifierCallScope struct {
	UserID string
	UTCDay string
}

// NightlyTopicsScope configures an atomic nightly topic admission claim
// (apps/server/src/services/redis/agentSignal.ts:88-93).
type NightlyTopicsScope struct {
	Limit     int
	LocalDate string
	TopicIDs  []string
	UserID    string
}

// Key builders under scope agentSignal (namespace agent-signal), aligned with
// apps/server/src/modules/Redis/keys.ts:145-168.
func ClassifierCallsKey(userID, utcDay string) string {
	return "classifier_calls:v1:" + userID + ":" + utcDay
}

func DeclarationSlotsKey(scopeKey string) string {
	return "declaration_slots:v1:" + scopeKey
}

func ManualTriggersKey(userID string) string {
	return "manual_triggers:v1:" + userID
}

func NightlyTopicsKey(userID, localDate string) string {
	return "nightly_topics:v1:" + userID + ":" + localDate
}

// Store implements the agentSignal Redis domain
// (apps/server/src/services/redis/agentSignal.ts:49-106).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentSignal Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

func (s *Store) count(ctx context.Context, key string, ttl time.Duration) (int64, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSignal)
	if client == nil {
		return 0, false, nil
	}
	val, err := client.Incr(ctx, key)
	if err != nil {
		return 0, false, err
	}
	if _, err := client.Expire(ctx, key, ttl); err != nil {
		return 0, false, err
	}
	return val, true, nil
}

// CountClassifierCall increments the user's UTC-day feedback-classifier call count
// with 2-day TTL. Returns (0, false, nil) when Redis is unavailable
// (apps/server/src/services/redis/agentSignal.ts:40-47,51-56).
func (s *Store) CountClassifierCall(ctx context.Context, scope ClassifierCallScope) (int64, bool, error) {
	return s.count(ctx, ClassifierCallsKey(scope.UserID, scope.UTCDay), ClassifierCallsTTL)
}

// TakeDeclarationSlot increments the self-feedback declaration slot counter for scopeKey
// with 24h TTL. Returns (0, false, nil) when Redis is unavailable
// (apps/server/src/services/redis/agentSignal.ts:40-47,59-61).
func (s *Store) TakeDeclarationSlot(ctx context.Context, scopeKey string) (int64, bool, error) {
	return s.count(ctx, DeclarationSlotsKey(scopeKey), DeclarationSlotsTTL)
}

// ReleaseDeclarationSlot decrements a slot whose declaration was rejected or failed to enqueue
// (apps/server/src/services/redis/agentSignal.ts:64-69).
func (s *Store) ReleaseDeclarationSlot(ctx context.Context, scopeKey string) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSignal)
	if client == nil {
		return nil
	}
	_, err := client.Decr(ctx, DeclarationSlotsKey(scopeKey))
	return err
}

// CountManualTrigger counts one manual trigger in the user's fixed 1-hour window.
// Initializes with SET 0 EX 3600 NX before INCR so a crash never leaves a TTL-less key
// (apps/server/src/services/redis/agentSignal.ts:75-82).
func (s *Store) CountManualTrigger(ctx context.Context, userID string) (int64, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSignal)
	if client == nil {
		return 0, false, nil
	}
	key := ManualTriggersKey(userID)
	if _, err := client.SetNX(ctx, key, "0", ManualTriggerWindowTTL); err != nil {
		return 0, false, err
	}
	val, err := client.Incr(ctx, key)
	if err != nil {
		return 0, false, err
	}
	return val, true, nil
}

// ClaimNightlyTopics atomically admits candidate topic IDs up to scope.Limit per local night,
// preserving input order and re-admitting already-present IDs without double-counting.
// Returns (nil, false, nil) when Redis is unavailable
// (apps/server/src/services/redis/agentSignal.ts:22-38,88-105).
func (s *Store) ClaimNightlyTopics(ctx context.Context, scope NightlyTopicsScope) ([]string, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSignal)
	if client == nil {
		return nil, false, nil
	}
	args := make([]any, 0, 2+len(scope.TopicIDs))
	args = append(args, scope.Limit, nightlyTopicsTTLSeconds)
	for _, id := range scope.TopicIDs {
		args = append(args, id)
	}
	raw, err := client.EvalScript(
		ctx,
		claimNightlyTopicsScript,
		[]string{NightlyTopicsKey(scope.UserID, scope.LocalDate)},
		args...,
	)
	if err != nil {
		return nil, false, err
	}
	if raw == nil {
		return []string{}, true, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, false, fmt.Errorf("agentsignal: unexpected claimNightlyTopics reply type %T", raw)
	}
	admitted := make([]string, len(items))
	for i, item := range items {
		admitted[i] = fmt.Sprint(item)
	}
	return admitted, true, nil
}
