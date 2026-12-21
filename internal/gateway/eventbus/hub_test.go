package eventbus

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
)

type memoryStore struct {
	mu      sync.Mutex
	streams map[string]*memoryStream
}

type memoryStream struct {
	events  []eventstream.Event
	info    eventstream.StreamInfo
	changed chan struct{}
}

func newMemoryStore() *memoryStore {
	return &memoryStore{streams: make(map[string]*memoryStream)}
}

func (s *memoryStore) ensure(streamID string) *memoryStream {
	stream := s.streams[streamID]
	if stream == nil {
		stream = &memoryStream{changed: make(chan struct{})}
		stream.info.StreamID = streamID
		s.streams[streamID] = stream
	}
	return stream
}

func (s *memoryStore) publish(event eventstream.Event) eventstream.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := s.ensure(event.StreamID)
	event.SeqID = uint64(len(stream.events) + 1)
	if event.EmittedAt.IsZero() {
		event.EmittedAt = time.Now().UTC()
	}
	stream.events = append(stream.events, event)
	if event.OwnerUserID != "" {
		stream.info.OwnerUserID = event.OwnerUserID
	}
	close(stream.changed)
	stream.changed = make(chan struct{})
	return event
}

func (s *memoryStore) ReadAfter(
	_ context.Context,
	streamID string,
	lastSeq uint64,
	limit int,
) ([]eventstream.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := s.ensure(streamID)
	var out []eventstream.Event
	for _, event := range stream.events {
		if event.SeqID > lastSeq {
			out = append(out, event)
			if limit > 0 && len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (s *memoryStore) TailID(_ context.Context, streamID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := s.streams[streamID]
	if stream == nil || len(stream.events) == 0 {
		return "0-0", nil
	}
	return strconv.FormatUint(stream.events[len(stream.events)-1].SeqID, 10) + "-0", nil
}

func (s *memoryStore) ReadBlock(
	ctx context.Context,
	streamID, afterID string,
	block time.Duration,
	limit int,
) ([]eventstream.Event, error) {
	var after uint64
	if afterID != "" && afterID != "0-0" {
		parts := []byte(afterID)
		for i, value := range parts {
			if value == '-' {
				after, _ = strconv.ParseUint(string(parts[:i]), 10, 64)
				break
			}
		}
	}
	deadline := time.NewTimer(block)
	defer deadline.Stop()
	for {
		s.mu.Lock()
		stream := s.ensure(streamID)
		var out []eventstream.Event
		for _, event := range stream.events {
			if event.SeqID > after {
				out = append(out, event)
				if limit > 0 && len(out) == limit {
					break
				}
			}
		}
		if len(out) > 0 {
			s.mu.Unlock()
			return out, nil
		}
		changed := stream.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, nil
		case <-changed:
		}
	}
}

func (s *memoryStore) Ping(context.Context) error { return nil }

func (s *memoryStore) StreamInfo(_ context.Context, streamID string) (*eventstream.StreamInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := s.streams[streamID]
	if stream == nil {
		return nil, eventstream.ErrNotFound
	}
	info := stream.info
	return &info, nil
}

func TestHubReplayThenLiveWithoutGaps(t *testing.T) {
	store := newMemoryStore()
	for i := 0; i < 3; i++ {
		store.publish(eventstream.Event{StreamID: "s1", Type: "delta", Payload: []byte(`{}`)})
	}
	hub, err := NewHub(store, WithSubscriberQueue(8), WithReadBlock(20*time.Millisecond))
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	defer hub.Close()
	sub, err := hub.Subscribe(context.Background(), "s1", 1)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer hub.Unsubscribe(sub)
	if len(sub.Replay) != 2 || sub.Replay[0].SeqID != 2 || sub.Replay[1].SeqID != 3 {
		t.Fatalf("replay = %+v", sub.Replay)
	}
	store.publish(eventstream.Event{StreamID: "s1", Type: "done", Payload: []byte(`{}`)})
	select {
	case event := <-sub.Events():
		if event.SeqID != 4 || event.Type != "done" {
			t.Fatalf("live event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("live event did not arrive")
	}
}

func TestHubSlowConsumerIsIsolated(t *testing.T) {
	store := newMemoryStore()
	hub, err := NewHub(
		store,
		WithSubscriberQueue(2),
		WithReadBlock(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	defer hub.Close()
	slow, err := hub.Subscribe(context.Background(), "s1", 0)
	if err != nil {
		t.Fatalf("slow Subscribe: %v", err)
	}
	defer hub.Unsubscribe(slow)
	fast, err := hub.Subscribe(context.Background(), "s1", 0)
	if err != nil {
		t.Fatalf("fast Subscribe: %v", err)
	}
	defer hub.Unsubscribe(fast)
	fastEvents := make(chan eventstream.Event, 20)
	go func() {
		for {
			select {
			case event := <-fast.Events():
				fastEvents <- event
			case <-fast.Done():
				return
			}
		}
	}()
	for i := 0; i < 12; i++ {
		store.publish(eventstream.Event{StreamID: "s1", Type: "delta"})
		time.Sleep(3 * time.Millisecond)
	}
	select {
	case <-slow.Done():
		if !errors.Is(slow.Err(), ErrSlowConsumer) {
			t.Fatalf("slow Err = %v, want ErrSlowConsumer", slow.Err())
		}
	case <-time.After(time.Second):
		t.Fatal("slow consumer was not disconnected")
	}
	for seq := uint64(1); seq <= 12; seq++ {
		select {
		case event := <-fastEvents:
			if event.SeqID != seq {
				t.Fatalf("fast seq = %d, want %d", event.SeqID, seq)
			}
		case <-time.After(time.Second):
			t.Fatalf("fast consumer missed seq %d", seq)
		}
	}
	if !fast.isOpenForTest() {
		t.Fatal("fast consumer was affected by the slow one")
	}
}

func (s *Subscription) isOpenForTest() bool {
	select {
	case <-s.Done():
		return false
	default:
		return true
	}
}
