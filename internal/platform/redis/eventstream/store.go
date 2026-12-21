// Package eventstream implements the Redis Streams storage contract consumed by
// the gateway's resumable event bus.
package eventstream

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	DefaultMaxLen    int64 = 10_000
	DefaultReadLimit int   = 500
	DefaultBlockRead       = time.Second
	DefaultKeyPrefix       = "gateway:event"
)

var (
	ErrInvalidStreamID = errors.New("eventstream: invalid stream id")
	ErrInvalidEvent    = errors.New("eventstream: invalid event")
	ErrNotFound        = errors.New("eventstream: stream not found")
	errNoClient        = errors.New("eventstream: redis is unavailable")
	streamIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
)

// Event is one durable domain event. Payload is the domain's JSON payload and
// is never interpreted by the transport.
type Event struct {
	StreamID    string
	SeqID       uint64
	EmittedAt   time.Time
	Type        string
	Payload     []byte
	OwnerUserID string
	WorkspaceID string
}

// StreamInfo is the immutable authorization metadata for one event stream.
type StreamInfo struct {
	StreamID    string
	OwnerUserID string
	WorkspaceID string
}

type options struct {
	prefix string
	maxLen int64
	clock  func() time.Time
}

// Option customizes a Store.
type Option func(*options)

// WithPrefix sets the relative Redis key prefix. The manager's REDIS_PREFIX
// and LobeHub namespace are still applied by the platform manager.
func WithPrefix(prefix string) Option {
	return func(o *options) {
		if trimmed := strings.Trim(prefix, ":"); trimmed != "" {
			o.prefix = trimmed
		}
	}
}

// WithMaxLen sets the approximate per-stream retention.
func WithMaxLen(maxLen int64) Option {
	return func(o *options) {
		if maxLen > 0 {
			o.maxLen = maxLen
		}
	}
}

// WithClock injects the time source used for events with a zero EmittedAt.
func WithClock(clock func() time.Time) Option {
	return func(o *options) {
		if clock != nil {
			o.clock = clock
		}
	}
}

// Store persists ordered events in Redis Streams. Sequence allocation is
// separate from Stream retention so trimming never reuses a seq_id.
type Store struct {
	mgr    *platformredis.Manager
	prefix string
	maxLen int64
	clock  func() time.Time
}

// NewStore builds a stream store backed by mgr.
func NewStore(mgr *platformredis.Manager, opts ...Option) (*Store, error) {
	if mgr == nil {
		return nil, errors.New("eventstream: redis manager is required")
	}
	resolved := options{
		prefix: DefaultKeyPrefix,
		maxLen: DefaultMaxLen,
		clock:  time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&resolved)
		}
	}
	return &Store{
		mgr:    mgr,
		prefix: resolved.prefix,
		maxLen: resolved.maxLen,
		clock:  resolved.clock,
	}, nil
}

func validateStreamID(streamID string) error {
	if !streamIDPattern.MatchString(streamID) {
		return fmt.Errorf("%w: %q", ErrInvalidStreamID, streamID)
	}
	return nil
}

func (s *Store) client(ctx context.Context) (*platformredis.ScopedClient, error) {
	client := s.mgr.PatientClient(ctx, platformredis.ScopeLobeHub)
	if client == nil {
		return nil, errNoClient
	}
	return client, nil
}

func (s *Store) streamKey(streamID string) string {
	return s.prefix + ":" + streamID
}

func (s *Store) seqKey(streamID string) string {
	return s.streamKey(streamID) + ":seq"
}

func (s *Store) metaKey(streamID string) string {
	return s.streamKey(streamID) + ":meta"
}

// Publish atomically allocates a monotonic seq_id and appends the event under
// the matching "<seq>-0" stream ID. A failure after sequence allocation leaves
// a gap, never a duplicate.
func (s *Store) Publish(ctx context.Context, event Event) (Event, error) {
	if err := validateStreamID(event.StreamID); err != nil {
		return Event{}, err
	}
	if strings.TrimSpace(event.Type) == "" {
		return Event{}, fmt.Errorf("%w: event type is required", ErrInvalidEvent)
	}
	client, err := s.client(ctx)
	if err != nil {
		return Event{}, err
	}
	seq, err := client.Incr(ctx, s.seqKey(event.StreamID))
	if err != nil {
		return Event{}, fmt.Errorf("eventstream: allocate sequence: %w", err)
	}
	event.SeqID = uint64(seq)
	if event.EmittedAt.IsZero() {
		event.EmittedAt = s.clock().UTC()
	}
	event.Payload = append([]byte(nil), event.Payload...)

	meta := map[string]any{"stream_id": event.StreamID}
	if event.OwnerUserID != "" {
		meta["owner_user_id"] = event.OwnerUserID
	}
	if event.WorkspaceID != "" {
		meta["workspace_id"] = event.WorkspaceID
	}
	metaArgs := make([]any, 0, len(meta)*2)
	for key, value := range meta {
		metaArgs = append(metaArgs, key, value)
	}
	if _, err := client.HSet(ctx, s.metaKey(event.StreamID), metaArgs...); err != nil {
		return Event{}, fmt.Errorf("eventstream: persist metadata: %w", err)
	}

	entryID := strconv.FormatUint(event.SeqID, 10) + "-0"
	if _, err := client.XAdd(ctx, s.streamKey(event.StreamID), entryID, map[string]any{
		"stream_id":    event.StreamID,
		"seq_id":       strconv.FormatUint(event.SeqID, 10),
		"emitted_at":   strconv.FormatInt(event.EmittedAt.UTC().UnixMilli(), 10),
		"event_type":   event.Type,
		"payload_json": string(event.Payload),
	}, s.maxLen); err != nil {
		return Event{}, fmt.Errorf("eventstream: append event: %w", err)
	}
	return event, nil
}

// ReadAfter replays events whose seq_id is strictly greater than lastSeq.
func (s *Store) ReadAfter(ctx context.Context, streamID string, lastSeq uint64, limit int) ([]Event, error) {
	if err := validateStreamID(streamID); err != nil {
		return nil, err
	}
	client, err := s.client(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = DefaultReadLimit
	}
	start := "0-0"
	if lastSeq > 0 {
		start = strconv.FormatUint(lastSeq, 10) + "-1"
	}
	entries, err := client.XRange(ctx, s.streamKey(streamID), start, "+", int64(limit))
	if err != nil {
		return nil, fmt.Errorf("eventstream: replay: %w", err)
	}
	return decodeEntries(entries, lastSeq)
}

// TailID returns the concrete Redis Stream ID at the current tail. An absent
// stream starts at "0-0" so a subsequent XREAD sees its first event.
func (s *Store) TailID(ctx context.Context, streamID string) (string, error) {
	if err := validateStreamID(streamID); err != nil {
		return "", err
	}
	client, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	entries, err := client.XRevRange(ctx, s.streamKey(streamID), "+", "-", 1)
	if err != nil {
		return "", fmt.Errorf("eventstream: read tail: %w", err)
	}
	if len(entries) == 0 {
		return "0-0", nil
	}
	return entries[0].ID, nil
}

// ReadBlock waits for events strictly after afterID. A timeout returns an empty
// slice and a nil error.
func (s *Store) ReadBlock(
	ctx context.Context,
	streamID, afterID string,
	block time.Duration,
	limit int,
) ([]Event, error) {
	if err := validateStreamID(streamID); err != nil {
		return nil, err
	}
	if afterID == "" {
		afterID = "0-0"
	}
	if block <= 0 {
		block = DefaultBlockRead
	}
	if limit <= 0 || limit > 1000 {
		limit = DefaultReadLimit
	}
	client, err := s.client(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := client.XReadBlock(ctx, s.streamKey(streamID), afterID, block, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("eventstream: tail read: %w", err)
	}
	return decodeEntries(entries, 0)
}

// StreamInfo loads authorization metadata. Missing metadata returns ErrNotFound.
func (s *Store) StreamInfo(ctx context.Context, streamID string) (*StreamInfo, error) {
	if err := validateStreamID(streamID); err != nil {
		return nil, err
	}
	client, err := s.client(ctx)
	if err != nil {
		return nil, err
	}
	values, err := client.HGetAll(ctx, s.metaKey(streamID))
	if err != nil {
		return nil, fmt.Errorf("eventstream: read metadata: %w", err)
	}
	if len(values) == 0 {
		return nil, ErrNotFound
	}
	return &StreamInfo{
		StreamID:    values["stream_id"],
		OwnerUserID: values["owner_user_id"],
		WorkspaceID: values["workspace_id"],
	}, nil
}

// Ping verifies Redis connectivity for readiness checks.
func (s *Store) Ping(ctx context.Context) error {
	client, err := s.client(ctx)
	if err != nil {
		return err
	}
	return client.Ping(ctx)
}

func decodeEntries(entries []platformredis.StreamEntry, minSeq uint64) ([]Event, error) {
	events := make([]Event, 0, len(entries))
	for _, entry := range entries {
		seq, err := strconv.ParseUint(entry.Values["seq_id"], 10, 64)
		if err != nil || seq == 0 {
			return nil, fmt.Errorf("eventstream: invalid seq_id in entry %q", entry.ID)
		}
		if seq <= minSeq {
			continue
		}
		emittedMillis, err := strconv.ParseInt(entry.Values["emitted_at"], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("eventstream: invalid emitted_at in entry %q", entry.ID)
		}
		events = append(events, Event{
			StreamID:  entry.Values["stream_id"],
			SeqID:     seq,
			EmittedAt: time.UnixMilli(emittedMillis).UTC(),
			Type:      entry.Values["event_type"],
			Payload:   []byte(entry.Values["payload_json"]),
		})
	}
	return events, nil
}
