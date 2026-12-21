// Package agentstate implements the Redis-backed AgentStateManager runtime
// state domain (apps/server/src/modules/AgentRuntime/AgentStateManager.ts):
// hot state blobs, operation metadata hashes, interruption markers and queued
// user messages keyed by operation id.
package agentstate

import (
	"context"
	"errors"
	"strconv"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// DefaultTTL mirrors AgentStateManager DEFAULT_TTL = 2h.
	DefaultTTL = 2 * time.Hour
	// StatePrefix mirrors `agent_runtime_state:<operationId>`.
	StatePrefix = "agent_runtime_state:"
	// MetadataPrefix mirrors `agent_runtime_meta:<operationId>`.
	MetadataPrefix = "agent_runtime_meta:"
	// InterruptPrefix mirrors `agent_runtime_interrupt:<operationId>`.
	InterruptPrefix = "agent_runtime_interrupt:"
	// QueuedMessagesPrefix mirrors `agent_runtime_queued_messages:<operationId>`.
	QueuedMessagesPrefix = "agent_runtime_queued_messages:"
)

// ErrUnavailable is returned when the AgentRuntime Redis client is unavailable.
var ErrUnavailable = errors.New("redis unavailable for AgentStateManager")

// Option customizes an agentstate Store.
type Option func(*Store)

// WithTTL overrides the state/metadata retention window.
func WithTTL(ttl time.Duration) Option {
	return func(s *Store) {
		if ttl > 0 {
			s.ttl = ttl
		}
	}
}

// WithClock overrides the clock used for metadata timestamps.
func WithClock(clock func() time.Time) Option {
	return func(s *Store) {
		if clock != nil {
			s.clock = clock
		}
	}
}

// Store is the Redis AgentStateManager runtime state store.
type Store struct {
	mgr   *platformredis.Manager
	ttl   time.Duration
	clock func() time.Time
}

// New creates an agentstate Store.
func New(mgr *platformredis.Manager, opts ...Option) *Store {
	store := &Store{mgr: mgr, ttl: DefaultTTL, clock: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(store)
		}
	}
	return store
}

func (s *Store) client(ctx context.Context) *platformredis.ScopedClient {
	if s == nil || s.mgr == nil {
		return nil
	}
	return s.mgr.AgentRuntimeClient(ctx)
}

// Key builders.
func StateKey(operationID string) string          { return StatePrefix + operationID }
func MetadataKey(operationID string) string       { return MetadataPrefix + operationID }
func InterruptKey(operationID string) string      { return InterruptPrefix + operationID }
func QueuedMessagesKey(operationID string) string { return QueuedMessagesPrefix + operationID }

var appendMessageScript = platformredis.NewScript(`
redis.call('RPUSH', KEYS[1], ARGV[1])
redis.call('EXPIRE', KEYS[1], ARGV[2])
return redis.call('LLEN', KEYS[1])
`)

var drainMessagesScript = platformredis.NewScript(`
local items = redis.call('LRANGE', KEYS[1], 0, -1)
redis.call('DEL', KEYS[1])
return items
`)

// SaveState writes the serialized AgentState blob and metadata hash, applying
// the configured TTL to both keys. Metadata fields are merged into the hash;
// empty values are still written so callers can explicitly clear a field.
func (s *Store) SaveState(
	ctx context.Context,
	operationID string,
	state []byte,
	metadata map[string]string,
) error {
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	pipe := client.Pipeline()
	stateKey := StateKey(operationID)
	metaKey := MetadataKey(operationID)
	pipe.Set(ctx, stateKey, string(state), s.ttl)
	fields := make([]any, 0, len(metadata)*2+4)
	now := s.clock().UTC().Format(time.RFC3339Nano)
	merged := make(map[string]string, len(metadata)+2)
	for key, value := range metadata {
		merged[key] = value
	}
	if _, ok := merged["createdAt"]; !ok {
		merged["createdAt"] = now
	}
	merged["lastActiveAt"] = now
	for key, value := range merged {
		fields = append(fields, key, value)
	}
	if len(fields) > 0 {
		pipe.HSet(ctx, metaKey, fields...)
	}
	pipe.Expire(ctx, metaKey, s.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	return nil
}

// LoadState reads the serialized AgentState blob.
func (s *Store) LoadState(ctx context.Context, operationID string) ([]byte, bool, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, false, ErrUnavailable
	}
	raw, ok, err := client.Get(ctx, StateKey(operationID))
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	return []byte(raw), true, nil
}

// LoadMetadata reads the operation metadata hash.
func (s *Store) LoadMetadata(ctx context.Context, operationID string) (map[string]string, bool, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, false, ErrUnavailable
	}
	values, err := client.HGetAll(ctx, MetadataKey(operationID))
	if err != nil {
		return nil, false, err
	}
	if len(values) == 0 {
		return nil, false, nil
	}
	return values, true, nil
}

// PatchMetadata merges fields into the metadata hash and refreshes its TTL.
func (s *Store) PatchMetadata(ctx context.Context, operationID string, fields map[string]string) error {
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	if len(fields) == 0 {
		return nil
	}
	values := make([]any, 0, len(fields)*2)
	for key, value := range fields {
		values = append(values, key, value)
	}
	pipe := client.Pipeline()
	pipe.HSet(ctx, MetadataKey(operationID), values...)
	pipe.Expire(ctx, MetadataKey(operationID), s.ttl)
	_, err := pipe.Exec(ctx)
	return err
}

// SetInterrupt persists an interruption marker with the default TTL.
func (s *Store) SetInterrupt(ctx context.Context, operationID string, payload []byte) error {
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	return client.Set(ctx, InterruptKey(operationID), string(payload), s.ttl)
}

// GetInterrupt reads an interruption marker.
func (s *Store) GetInterrupt(ctx context.Context, operationID string) ([]byte, bool, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, false, ErrUnavailable
	}
	raw, ok, err := client.Get(ctx, InterruptKey(operationID))
	if err != nil || !ok {
		return nil, false, err
	}
	return []byte(raw), true, nil
}

// ClearInterrupt removes an interruption marker.
func (s *Store) ClearInterrupt(ctx context.Context, operationID string) error {
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	_, err := client.Del(ctx, InterruptKey(operationID))
	return err
}

// AppendQueuedMessage queues one serialized user message for the operation.
func (s *Store) AppendQueuedMessage(ctx context.Context, operationID string, message []byte) (int64, error) {
	client := s.client(ctx)
	if client == nil {
		return 0, ErrUnavailable
	}
	ttlSeconds := int(s.ttl / time.Second)
	if ttlSeconds <= 0 {
		ttlSeconds = int(DefaultTTL / time.Second)
	}
	raw, err := client.EvalScript(
		ctx,
		appendMessageScript,
		[]string{QueuedMessagesKey(operationID)},
		string(message),
		strconv.Itoa(ttlSeconds),
	)
	if err != nil {
		return 0, err
	}
	switch value := raw.(type) {
	case int64:
		return value, nil
	case string:
		parsed, parseErr := strconv.ParseInt(value, 10, 64)
		if parseErr != nil {
			return 0, parseErr
		}
		return parsed, nil
	default:
		return 0, nil
	}
}

// DrainQueuedMessages atomically reads and clears queued messages.
func (s *Store) DrainQueuedMessages(ctx context.Context, operationID string) ([][]byte, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, ErrUnavailable
	}
	raw, err := client.EvalScript(ctx, drainMessagesScript, []string{QueuedMessagesKey(operationID)})
	if err != nil {
		return nil, err
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, nil
	}
	out := make([][]byte, 0, len(items))
	for _, item := range items {
		switch value := item.(type) {
		case string:
			out = append(out, []byte(value))
		case []byte:
			out = append(out, append([]byte(nil), value...))
		}
	}
	return out, nil
}

// Delete removes every hot runtime key for one operation.
func (s *Store) Delete(ctx context.Context, operationID string) error {
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	_, err := client.Del(
		ctx,
		StateKey(operationID),
		MetadataKey(operationID),
		InterruptKey(operationID),
		QueuedMessagesKey(operationID),
	)
	return err
}
