package eventstream_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestStorePublishReplayTailAndBlockRead(t *testing.T) {
	env := redistest.NewEnv(t)
	now := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	store, err := eventstream.NewStore(
		env.Manager,
		eventstream.WithClock(func() time.Time { return now }),
		eventstream.WithMaxLen(100),
	)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ctx := context.Background()
	if err := store.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	streamID := "stream:replay"
	for i := 1; i <= 3; i++ {
		event, err := store.Publish(ctx, eventstream.Event{
			StreamID:    streamID,
			Type:        "delta",
			Payload:     []byte(`{"value":1}`),
			OwnerUserID: "user_1",
		})
		if err != nil {
			t.Fatalf("Publish %d: %v", i, err)
		}
		if event.SeqID != uint64(i) || !event.EmittedAt.Equal(now) {
			t.Fatalf("published event %d = %+v", i, event)
		}
	}

	replay, err := store.ReadAfter(ctx, streamID, 1, 10)
	if err != nil {
		t.Fatalf("ReadAfter: %v", err)
	}
	if len(replay) != 2 || replay[0].SeqID != 2 || replay[1].SeqID != 3 {
		t.Fatalf("replay = %+v", replay)
	}
	tail, err := store.TailID(ctx, streamID)
	if err != nil || tail != "3-0" {
		t.Fatalf("TailID = %q, %v", tail, err)
	}
	info, err := store.StreamInfo(ctx, streamID)
	if err != nil || info.OwnerUserID != "user_1" || info.StreamID != streamID {
		t.Fatalf("StreamInfo = %+v, %v", info, err)
	}

	blocked := make(chan []eventstream.Event, 1)
	errs := make(chan error, 1)
	go func() {
		events, readErr := store.ReadBlock(ctx, streamID, tail, time.Second, 10)
		if readErr != nil {
			errs <- readErr
			return
		}
		blocked <- events
	}()
	time.Sleep(20 * time.Millisecond)
	published, err := store.Publish(ctx, eventstream.Event{
		StreamID: streamID,
		Type:     "done",
		Payload:  []byte(`{}`),
	})
	if err != nil || published.SeqID != 4 {
		t.Fatalf("live Publish = %+v, %v", published, err)
	}
	select {
	case events := <-blocked:
		if len(events) != 1 || events[0].SeqID != 4 || events[0].Type != "done" {
			t.Fatalf("block events = %+v", events)
		}
	case err := <-errs:
		t.Fatalf("ReadBlock: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("ReadBlock did not observe the live event")
	}
}

func TestStoreRejectsInvalidInputsAndMissingMetadata(t *testing.T) {
	env := redistest.NewEnv(t)
	store, err := eventstream.NewStore(env.Manager)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.Publish(context.Background(), eventstream.Event{
		StreamID: "bad stream id",
		Type:     "x",
	}); err == nil {
		t.Fatal("Publish accepted an invalid stream id")
	}
	if _, err := store.StreamInfo(context.Background(), "missing"); err == nil {
		t.Fatal("StreamInfo found missing metadata")
	}
}
