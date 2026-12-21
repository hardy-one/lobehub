// Package eventbus provides resumable SSE/WebSocket fan-out over Redis Streams.
package eventbus

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
)

const (
	DefaultSubscriberQueue = 64
	DefaultReplayLimit     = 500
	DefaultReadBlock       = time.Second
)

var (
	// ErrSlowConsumer reports that a subscriber queue overflowed. The
	// subscriber is disconnected and resumes from its last durable seq_id.
	ErrSlowConsumer = errors.New("eventbus: slow consumer")
	// ErrClosed reports that the hub or subscription was closed.
	ErrClosed = errors.New("eventbus: closed")
)

// Store is the durable Redis Streams surface required by the hub.
type Store interface {
	ReadAfter(ctx context.Context, streamID string, lastSeq uint64, limit int) ([]eventstream.Event, error)
	TailID(ctx context.Context, streamID string) (string, error)
	ReadBlock(
		ctx context.Context,
		streamID, afterID string,
		block time.Duration,
		limit int,
	) ([]eventstream.Event, error)
	Ping(ctx context.Context) error
}

type options struct {
	logger     *slog.Logger
	queueSize  int
	replaySize int
	readBlock  time.Duration
}

// Option customizes a Hub.
type Option func(*options)

// WithLogger sets the structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithSubscriberQueue sets the bounded per-subscriber live queue.
func WithSubscriberQueue(size int) Option {
	return func(o *options) {
		if size > 0 {
			o.queueSize = size
		}
	}
}

// WithReplayLimit sets the maximum batch size of one replay read. Clients page
// through larger histories by reconnecting with the last emitted seq_id.
func WithReplayLimit(size int) Option {
	return func(o *options) {
		if size > 0 {
			o.replaySize = size
		}
	}
}

// WithReadBlock sets the Redis XREAD block window.
func WithReadBlock(block time.Duration) Option {
	return func(o *options) {
		if block > 0 {
			o.readBlock = block
		}
	}
}

// Subscription is one resumable stream consumer. Replay contains the durable
// events read at subscribe time; Live carries newer events. The two may
// overlap during the handoff and callers deduplicate by SeqID.
type Subscription struct {
	StreamID string
	Replay   []eventstream.Event
	live     chan eventstream.Event
	done     chan struct{}
	close    sync.Once
	errMu    sync.Mutex
	err      error
}

func newSubscription(streamID string, queueSize int) *Subscription {
	return &Subscription{
		StreamID: streamID,
		live:     make(chan eventstream.Event, queueSize),
		done:     make(chan struct{}),
	}
}

// Events returns the live event stream. A consumer must also select on Done.
func (s *Subscription) Events() <-chan eventstream.Event {
	return s.live
}

// Done closes when the subscription is closed, the hub shuts down, or the
// subscriber is disconnected for falling behind.
func (s *Subscription) Done() <-chan struct{} {
	return s.done
}

// Err returns the terminal subscription error, or nil after a normal close.
func (s *Subscription) Err() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *Subscription) finish(err error) {
	s.close.Do(func() {
		if err != nil {
			s.errMu.Lock()
			s.err = err
			s.errMu.Unlock()
		}
		close(s.done)
	})
}

type streamState struct {
	cancel context.CancelFunc
	lastID string
	subs   map[*Subscription]struct{}
}

// Hub owns one Redis Stream runner per active stream and fans each event out
// without ever blocking the reader on a slow subscriber.
type Hub struct {
	store    Store
	logger   *slog.Logger
	queue    int
	replay   int
	readTime time.Duration

	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	streams map[string]*streamState
	closed  bool
}

// NewHub constructs a resumable fan-out hub over store.
func NewHub(store Store, opts ...Option) (*Hub, error) {
	if store == nil {
		return nil, errors.New("eventbus: store is required")
	}
	resolved := options{
		logger:     slog.Default(),
		queueSize:  DefaultSubscriberQueue,
		replaySize: DefaultReplayLimit,
		readBlock:  DefaultReadBlock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&resolved)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Hub{
		store:    store,
		logger:   resolved.logger,
		queue:    resolved.queueSize,
		replay:   resolved.replaySize,
		readTime: resolved.readBlock,
		ctx:      ctx,
		cancel:   cancel,
		streams:  make(map[string]*streamState),
	}, nil
}

// Subscribe registers a subscriber before reversing the durable gap. The
// stream runner starts at the current tail, so events arriving during replay
// are retained in the bounded queue and may safely overlap Replay.
func (h *Hub) Subscribe(
	ctx context.Context,
	streamID string,
	lastSeq uint64,
) (*Subscription, error) {
	if h == nil {
		return nil, ErrClosed
	}
	sub := newSubscription(streamID, h.queue)

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, ErrClosed
	}
	h.mu.Unlock()

	tailID, err := h.store.TailID(ctx, streamID)
	if err != nil {
		return nil, err
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, ErrClosed
	}
	state := h.streams[streamID]
	if state == nil {
		streamCtx, cancel := context.WithCancel(h.ctx)
		state = &streamState{
			cancel: cancel,
			lastID: tailID,
			subs:   make(map[*Subscription]struct{}),
		}
		h.streams[streamID] = state
		go h.runStream(streamCtx, streamID, state)
	}
	state.subs[sub] = struct{}{}
	h.mu.Unlock()

	var replay []eventstream.Event
	cursor := lastSeq
	for {
		batch, err := h.store.ReadAfter(ctx, streamID, cursor, h.replay)
		if err != nil {
			h.unsubscribe(sub)
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		replay = append(replay, batch...)
		cursor = batch[len(batch)-1].SeqID
		if len(batch) < h.replay {
			break
		}
	}
	sub.Replay = replay
	return sub, nil
}

// Unsubscribe detaches a subscription and stops the runner once its last
// subscriber leaves.
func (h *Hub) Unsubscribe(sub *Subscription) {
	if h == nil || sub == nil {
		return
	}
	sub.finish(nil)
	h.unsubscribe(sub)
}

func (h *Hub) unsubscribe(sub *Subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.streams[sub.StreamID]
	if state == nil {
		return
	}
	delete(state.subs, sub)
	if len(state.subs) == 0 {
		state.cancel()
		delete(h.streams, sub.StreamID)
	}
}

func (h *Hub) runStream(ctx context.Context, streamID string, state *streamState) {
	for {
		entries, err := h.store.ReadBlock(
			ctx,
			streamID,
			state.lastID,
			h.readTime,
			h.replay,
		)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			h.logger.Warn("event stream read failed",
				"stream_id", streamID,
				"error", err,
			)
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
				continue
			}
		}
		for _, event := range entries {
			if event.SeqID == 0 {
				continue
			}
			state.lastID = strconv.FormatUint(event.SeqID, 10) + "-0"
			h.broadcast(ctx, state, event)
		}
	}
}

func (h *Hub) broadcast(ctx context.Context, state *streamState, event eventstream.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	for sub := range state.subs {
		select {
		case sub.live <- event:
		default:
			delete(state.subs, sub)
			sub.finish(ErrSlowConsumer)
			h.logger.Warn("event subscriber disconnected for falling behind",
				"stream_id", event.StreamID,
				"seq_id", event.SeqID,
			)
		}
	}
	if len(state.subs) == 0 {
		state.cancel()
		delete(h.streams, event.StreamID)
	}
}

// Close disconnects every subscriber and stops all stream readers.
func (h *Hub) Close() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	states := make([]*streamState, 0, len(h.streams))
	subs := make([]*Subscription, 0)
	for streamID, state := range h.streams {
		states = append(states, state)
		for sub := range state.subs {
			subs = append(subs, sub)
		}
		delete(h.streams, streamID)
	}
	h.mu.Unlock()

	h.cancel()
	for _, state := range states {
		state.cancel()
	}
	for _, sub := range subs {
		sub.finish(ErrClosed)
	}
	return nil
}
