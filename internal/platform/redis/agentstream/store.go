// Package agentstream writes StreamEnvelope frames into Redis Streams and
// replays them by seq_id. The envelope schema reuses
// proto/lobehub/common/v1/common.proto StreamEnvelope (stream_id, seq_id,
// emitted_at, payload) without redefining the contract.
package agentstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/common/v1"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// DefaultTTL mirrors Node StreamEventManager STREAM_RETENTION = 2h.
	DefaultTTL = 2 * time.Hour
	// StreamPrefix mirrors `agent_runtime_stream:<streamId>`.
	StreamPrefix = "agent_runtime_stream:"
	// SeqPrefix mirrors `agent_runtime_stream_seq:<streamId>`.
	SeqPrefix = "agent_runtime_stream_seq:"
)

// ErrUnavailable is returned when Redis is unavailable.
var ErrUnavailable = errors.New("redis unavailable for agent stream")

// ErrorDetail mirrors common.v1.ErrorDetail payload fields.
type ErrorDetail struct {
	Code    string
	Message string
	TraceID string
}

// Event is the input for one StreamEnvelope frame.
type Event struct {
	StreamID    string
	OperationID string
	StepIndex   int
	Type        string
	Data        any
	EmittedAt   time.Time
	Error       *ErrorDetail
}

// StoredEvent is one decoded Redis Stream entry.
type StoredEvent struct {
	RedisID     string
	StreamID    string
	SeqID       uint64
	EmittedAt   time.Time
	OperationID string
	StepIndex   int
	Type        string
	Data        json.RawMessage
	Envelope    *commonv1.StreamEnvelope
}

// Option customizes the Store.
type Option func(*Store)

// WithTTL overrides the stream retention window.
func WithTTL(ttl time.Duration) Option {
	return func(s *Store) {
		if ttl > 0 {
			s.ttl = ttl
		}
	}
}

// WithClock overrides the timestamp source.
func WithClock(clock func() time.Time) Option {
	return func(s *Store) {
		if clock != nil {
			s.clock = clock
		}
	}
}

// Store is the Redis Streams StreamEnvelope store.
type Store struct {
	mgr   *platformredis.Manager
	ttl   time.Duration
	clock func() time.Time
}

// New creates an agentstream Store.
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

// StreamKey returns `agent_runtime_stream:<streamID>`.
func StreamKey(streamID string) string { return StreamPrefix + streamID }

// SeqKey returns `agent_runtime_stream_seq:<streamID>`.
func SeqKey(streamID string) string { return SeqPrefix + streamID }

// appendScript atomically increments the stream sequence, builds the
// StreamEnvelope JSON (matching common.v1.StreamEnvelope) and appends one
// Redis Stream entry while refreshing the stream retention TTL.
//
// KEYS[1] = stream key, KEYS[2] = seq key.
// ARGV[1] = stream_id, ARGV[2] = emitted_at RFC3339Nano, ARGV[3] = type,
// ARGV[4] = operation_id, ARGV[5] = step_index, ARGV[6] = data JSON,
// ARGV[7] = error code (empty when absent), ARGV[8] = error message,
// ARGV[9] = error trace_id, ARGV[10] = ttl seconds, ARGV[11] = event name.
var appendScript = platformredis.NewScript(`
local seq = redis.call('INCR', KEYS[2])
local envelope = { stream_id = ARGV[1], seq_id = seq, emitted_at = ARGV[2] }
if ARGV[7] ~= '' then
  envelope.error = { code = ARGV[7], message = ARGV[8], trace_id = ARGV[9] }
end
local envelope_json = cjson.encode(envelope)
local id = redis.call('XADD', KEYS[1], '*',
  'stream_id', ARGV[1],
  'seq_id', tostring(seq),
  'emitted_at', ARGV[2],
  'type', ARGV[3],
  'event', ARGV[11],
  'operation_id', ARGV[4],
  'step_index', ARGV[5],
  'data', ARGV[6],
  'envelope', envelope_json)
redis.call('EXPIRE', KEYS[1], ARGV[10])
redis.call('EXPIRE', KEYS[2], ARGV[10])
return { tostring(seq), id }
`)

// Append writes one event, atomically assigning the next monotonic seq_id.
func (s *Store) Append(ctx context.Context, event Event) (StoredEvent, error) {
	client := s.client(ctx)
	if client == nil {
		return StoredEvent{}, ErrUnavailable
	}
	if event.StreamID == "" {
		return StoredEvent{}, errors.New("agentstream: streamId is required")
	}
	if event.Type == "" {
		return StoredEvent{}, errors.New("agentstream: event type is required")
	}
	emittedAt := event.EmittedAt.UTC()
	if emittedAt.IsZero() {
		emittedAt = s.clock().UTC()
	}
	dataJSON := "null"
	if event.Data != nil {
		encoded, err := json.Marshal(event.Data)
		if err != nil {
			return StoredEvent{}, fmt.Errorf("agentstream: encode data: %w", err)
		}
		dataJSON = string(encoded)
	}
	errorCode, errorMessage, errorTrace := "", "", ""
	if event.Error != nil {
		errorCode = event.Error.Code
		errorMessage = event.Error.Message
		errorTrace = event.Error.TraceID
	}
	ttlSeconds := int(s.ttl / time.Second)
	if ttlSeconds <= 0 {
		ttlSeconds = int(DefaultTTL / time.Second)
	}
	raw, err := client.EvalScript(
		ctx,
		appendScript,
		[]string{StreamKey(event.StreamID), SeqKey(event.StreamID)},
		event.StreamID,
		emittedAt.Format(time.RFC3339Nano),
		event.Type,
		event.OperationID,
		strconv.Itoa(event.StepIndex),
		dataJSON,
		errorCode,
		errorMessage,
		errorTrace,
		strconv.Itoa(ttlSeconds),
		event.Type,
	)
	if err != nil {
		return StoredEvent{}, err
	}
	values, ok := raw.([]any)
	if !ok || len(values) < 2 {
		return StoredEvent{}, fmt.Errorf("agentstream: unexpected append reply %T", raw)
	}
	seq := parseUint(values[0])
	redisID := fmt.Sprint(values[1])
	return StoredEvent{
		RedisID:     redisID,
		StreamID:    event.StreamID,
		SeqID:       seq,
		EmittedAt:   emittedAt,
		OperationID: event.OperationID,
		StepIndex:   event.StepIndex,
		Type:        event.Type,
		Data:        json.RawMessage(dataJSON),
		Envelope: &commonv1.StreamEnvelope{
			StreamId:  event.StreamID,
			SeqId:     seq,
			EmittedAt: timestamppbFromTime(emittedAt),
		},
	}, nil
}

// Replay reads events with seq_id > afterSeq in seq order, returning up to
// limit entries (limit <= 0 means all).
func (s *Store) Replay(
	ctx context.Context,
	streamID string,
	afterSeq uint64,
	limit int,
) ([]StoredEvent, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, ErrUnavailable
	}
	entries, err := client.XRange(ctx, StreamKey(streamID), "-", "+")
	if err != nil {
		return nil, err
	}
	events := make([]StoredEvent, 0, len(entries))
	for _, entry := range entries {
		event, decodeErr := decodeEntry(streamID, entry.ID, entry.Values)
		if decodeErr != nil {
			return nil, decodeErr
		}
		if event.SeqID <= afterSeq {
			continue
		}
		events = append(events, event)
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].SeqID == events[j].SeqID {
			return events[i].RedisID < events[j].RedisID
		}
		return events[i].SeqID < events[j].SeqID
	})
	if limit > 0 && len(events) > limit {
		events = events[:limit]
	}
	return events, nil
}

// LastSeq returns the highest assigned seq_id for streamID (0 when none).
func (s *Store) LastSeq(ctx context.Context, streamID string) (uint64, error) {
	client := s.client(ctx)
	if client == nil {
		return 0, ErrUnavailable
	}
	raw, ok, err := client.Get(ctx, SeqKey(streamID))
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	value, parseErr := strconv.ParseUint(raw, 10, 64)
	if parseErr != nil {
		return 0, parseErr
	}
	return value, nil
}

// Delete removes the stream and its seq counter (test cleanup / retention).
func (s *Store) Delete(ctx context.Context, streamID string) error {
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	_, err := client.Del(ctx, StreamKey(streamID), SeqKey(streamID))
	return err
}

func decodeEntry(streamID, redisID string, values map[string]any) (StoredEvent, error) {
	get := func(key string) string {
		value, ok := values[key]
		if !ok || value == nil {
			return ""
		}
		switch typed := value.(type) {
		case string:
			return typed
		case []byte:
			return string(typed)
		default:
			return fmt.Sprint(typed)
		}
	}
	event := StoredEvent{
		RedisID:     redisID,
		StreamID:    get("stream_id"),
		SeqID:       parseUint(get("seq_id")),
		OperationID: get("operation_id"),
		Type:        get("type"),
	}
	if event.StreamID == "" {
		event.StreamID = streamID
	}
	if stepIndex, err := strconv.Atoi(get("step_index")); err == nil {
		event.StepIndex = stepIndex
	}
	if emittedRaw := get("emitted_at"); emittedRaw != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, emittedRaw); err == nil {
			event.EmittedAt = parsed.UTC()
		}
	}
	if data := get("data"); data != "" {
		event.Data = json.RawMessage(data)
	}
	if envelopeRaw := get("envelope"); envelopeRaw != "" {
		var envelope commonv1.StreamEnvelope
		if err := protojson.Unmarshal([]byte(envelopeRaw), &envelope); err != nil {
			return StoredEvent{}, fmt.Errorf("agentstream: decode envelope: %w", err)
		}
		event.Envelope = &envelope
	}
	return event, nil
}

func parseUint(value any) uint64 {
	switch typed := value.(type) {
	case int64:
		if typed < 0 {
			return 0
		}
		return uint64(typed)
	case uint64:
		return typed
	case string:
		parsed, _ := strconv.ParseUint(typed, 10, 64)
		return parsed
	case []byte:
		parsed, _ := strconv.ParseUint(string(typed), 10, 64)
		return parsed
	default:
		parsed, _ := strconv.ParseUint(fmt.Sprint(typed), 10, 64)
		return parsed
	}
}

// timestamppbFromTime converts time.Time to timestamppb.Timestamp without a
// direct timestamppb import in callers.
func timestamppbFromTime(t time.Time) *timestamppb.Timestamp {
	return timestamppb.New(t)
}
