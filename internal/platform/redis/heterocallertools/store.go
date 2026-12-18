package heterocallertools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// KeyTTL matches KEY_TTL_SECONDS = 2 * 60 * 60 in
// apps/server/src/services/redis/heteroCallerTools.ts:11.
const (
	KeyTTL        = 2 * time.Hour
	keyTTLSeconds = 2 * 60 * 60
)

var (
	// ErrNotConfigured matches heteroCallerTools.ts:58-60 when Redis is disabled.
	ErrNotConfigured = errors.New("Caller tool calls need Redis, which is not configured")
	// ErrUnavailable matches heteroCallerTools.ts:62 when PatientClient cannot reach Redis.
	ErrUnavailable = errors.New("Caller tool calls could not reach Redis")
)

// PendingCall mirrors HeteroPendingCallerToolCall in
// apps/server/src/services/redis/heteroCallerTools.ts:13-18.
type PendingCall struct {
	Arguments string `json:"arguments"`
	CreatedAt int64  `json:"createdAt"`
	ID        string `json:"id"`
	Name      string `json:"name"`
}

// Lua scripts mirrored verbatim from apps/server/src/services/redis/heteroCallerTools.ts:23-49.
var (
	addScript = platformredis.NewScript(`
if redis.call('HEXISTS', KEYS[2], ARGV[1]) == 1 then return 0 end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
redis.call('EXPIRE', KEYS[1], ARGV[3])
return 1
`)

	takeScript = platformredis.NewScript(`
local taken = {}
for i = 2, #ARGV do
  if redis.call('HDEL', KEYS[1], ARGV[i]) == 1 then
    redis.call('HSET', KEYS[2], ARGV[i], '1')
    taken[#taken + 1] = ARGV[i]
  end
end
if #taken > 0 then redis.call('EXPIRE', KEYS[2], ARGV[1]) end
return taken
`)

	restoreScript = platformredis.NewScript(`
for i = 2, #ARGV, 2 do
  redis.call('HDEL', KEYS[2], ARGV[i])
  redis.call('HSET', KEYS[1], ARGV[i], ARGV[i + 1])
end
redis.call('EXPIRE', KEYS[1], ARGV[1])
return 1
`)
)

// PendingKey builds `hetero_caller_tools:v1:{operationId}` under scope agentRun
// (apps/server/src/modules/Redis/keys.ts:280).
func PendingKey(operationID string) string {
	return "hetero_caller_tools:v1:" + operationID
}

// SettledKey builds `hetero_caller_tools:v1:{operationId}:settled` under scope agentRun
// (apps/server/src/modules/Redis/keys.ts:281-282).
func SettledKey(operationID string) string {
	return "hetero_caller_tools:v1:" + operationID + ":settled"
}

// Store implements the heteroCallerTools Redis domain
// (apps/server/src/services/redis/heteroCallerTools.ts:66-129).
// Uses Manager.PatientClient(ScopeAgentRun) so send-path circuit cooldowns never block
// pending caller tool calls (heteroCallerTools.ts:6-8).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a heteroCallerTools Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

func (s *Store) requirePatientClient(ctx context.Context) (*platformredis.ScopedClient, error) {
	if !s.mgr.Config().Enabled() {
		return nil, ErrNotConfigured
	}
	client := s.mgr.PatientClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return nil, ErrUnavailable
	}
	return client, nil
}

// Available reports whether Redis is configured for caller tool calls
// (apps/server/src/services/redis/heteroCallerTools.ts:79-81).
func (s *Store) Available() bool {
	return s.mgr.Config().Enabled()
}

// Add atomically registers call as pending unless its ID is already in the settled hash
// (apps/server/src/services/redis/heteroCallerTools.ts:23-28,67-77).
func (s *Store) Add(ctx context.Context, operationID string, call PendingCall) error {
	client, err := s.requirePatientClient(ctx)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(call)
	if err != nil {
		return err
	}
	_, err = client.EvalScript(
		ctx,
		addScript,
		[]string{PendingKey(operationID), SettledKey(operationID)},
		call.ID,
		string(encoded),
		keyTTLSeconds,
	)
	return err
}

// Clear deletes both the pending and settled hashes for operationID, swallowing errors
// (apps/server/src/services/redis/heteroCallerTools.ts:83-87).
func (s *Store) Clear(ctx context.Context, operationID string) {
	client := s.mgr.PatientClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return
	}
	_, _ = client.Del(ctx, PendingKey(operationID), SettledKey(operationID))
}

// List returns all pending calls for operationID sorted ascending by CreatedAt.
// Corrupt entries are skipped (apps/server/src/services/redis/heteroCallerTools.ts:89-101).
func (s *Store) List(ctx context.Context, operationID string) ([]PendingCall, error) {
	client, err := s.requirePatientClient(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := client.HGetAll(ctx, PendingKey(operationID))
	if err != nil {
		return nil, err
	}
	out := make([]PendingCall, 0, len(raw))
	for _, v := range raw {
		var call PendingCall
		if err := json.Unmarshal([]byte(v), &call); err != nil {
			continue
		}
		out = append(out, call)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out, nil
}

// Restore moves calls from settled back to pending atomically
// (apps/server/src/services/redis/heteroCallerTools.ts:42-49,104-114).
func (s *Store) Restore(ctx context.Context, operationID string, calls []PendingCall) error {
	if len(calls) == 0 {
		return nil
	}
	client, err := s.requirePatientClient(ctx)
	if err != nil {
		return err
	}
	args := make([]any, 0, 1+len(calls)*2)
	args = append(args, keyTTLSeconds)
	for _, call := range calls {
		encoded, err := json.Marshal(call)
		if err != nil {
			return err
		}
		args = append(args, call.ID, string(encoded))
	}
	_, err = client.EvalScript(
		ctx,
		restoreScript,
		[]string{PendingKey(operationID), SettledKey(operationID)},
		args...,
	)
	return err
}

// Take atomically settles the given IDs that are currently pending and returns those taken IDs
// (apps/server/src/services/redis/heteroCallerTools.ts:30-40,117-128).
func (s *Store) Take(ctx context.Context, operationID string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return []string{}, nil
	}
	client, err := s.requirePatientClient(ctx)
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, 1+len(ids))
	args = append(args, keyTTLSeconds)
	for _, id := range ids {
		args = append(args, id)
	}
	raw, err := client.EvalScript(
		ctx,
		takeScript,
		[]string{PendingKey(operationID), SettledKey(operationID)},
		args...,
	)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return []string{}, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("heterocallertools: unexpected take reply type %T", raw)
	}
	taken := make([]string, len(items))
	for i, item := range items {
		taken[i] = fmt.Sprint(item)
	}
	return taken, nil
}
