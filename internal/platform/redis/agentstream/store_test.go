package agentstream_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstream"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestStreamEnvelopeAppendMonotonicSeqAndReplay(t *testing.T) {
	env := redistest.NewEnv(t)
	store := agentstream.New(env.Manager, agentstream.WithClock(env.Clock.Now))
	ctx := context.Background()
	streamID := "op_stream_1"
	base := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

	first, err := store.Append(ctx, agentstream.Event{
		StreamID: streamID, OperationID: streamID, StepIndex: 1,
		Type: "step_started", Data: map[string]any{"kind": "init"}, EmittedAt: base,
	})
	if err != nil {
		t.Fatalf("Append first: %v", err)
	}
	second, err := store.Append(ctx, agentstream.Event{
		StreamID: streamID, OperationID: streamID, StepIndex: 1,
		Type: "text_delta", Data: map[string]any{"text": "hello"}, EmittedAt: base.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("Append second: %v", err)
	}
	third, err := store.Append(ctx, agentstream.Event{
		StreamID: streamID, OperationID: streamID, StepIndex: 2,
		Type: "error", Data: map[string]any{"code": "invalid_state"},
		Error:     &agentstream.ErrorDetail{Code: "invalid_state", Message: "bad transition", TraceID: "tr_1"},
		EmittedAt: base.Add(2 * time.Second),
	})
	if err != nil {
		t.Fatalf("Append third: %v", err)
	}
	if first.SeqID != 1 || second.SeqID != 2 || third.SeqID != 3 {
		t.Fatalf("seq ids = %d,%d,%d want 1,2,3", first.SeqID, second.SeqID, third.SeqID)
	}
	if first.Envelope == nil || first.Envelope.GetStreamId() != streamID ||
		first.Envelope.GetSeqId() != 1 || !first.Envelope.GetEmittedAt().AsTime().Equal(base) {
		t.Fatalf("first envelope = %+v", first.Envelope)
	}
	if first.RedisID == "" || second.RedisID == "" || third.RedisID == "" {
		t.Fatal("redis ids must be populated")
	}

	lastSeq, err := store.LastSeq(ctx, streamID)
	if err != nil || lastSeq != 3 {
		t.Fatalf("LastSeq = %d err=%v, want 3", lastSeq, err)
	}

	all, err := store.Replay(ctx, streamID, 0, 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("Replay all = %d err=%v", len(all), err)
	}
	for index, event := range all {
		if event.SeqID != uint64(index+1) {
			t.Fatalf("replay[%d].SeqID = %d", index, event.SeqID)
		}
		if event.Envelope == nil || event.Envelope.GetStreamId() != streamID {
			t.Fatalf("replay[%d].Envelope = %+v", index, event.Envelope)
		}
		if string(event.Data) == "" || string(event.Data) == "null" {
			t.Fatalf("replay[%d].Data = %s", index, event.Data)
		}
	}
	if all[1].Type != "text_delta" || string(all[1].Data) != `{"text":"hello"}` {
		t.Fatalf("second event = %+v data=%s", all[1], all[1].Data)
	}
	if all[2].Envelope.GetError() == nil || all[2].Envelope.GetError().GetCode() != "invalid_state" {
		t.Fatalf("third envelope error = %+v", all[2].Envelope.GetError())
	}

	after, err := store.Replay(ctx, streamID, 1, 0)
	if err != nil || len(after) != 2 || after[0].SeqID != 2 || after[1].SeqID != 3 {
		t.Fatalf("Replay after=1 = %+v err=%v", after, err)
	}
	limited, err := store.Replay(ctx, streamID, 0, 1)
	if err != nil || len(limited) != 1 || limited[0].SeqID != 1 {
		t.Fatalf("Replay limit=1 = %+v err=%v", limited, err)
	}
	none, err := store.Replay(ctx, streamID, 3, 0)
	if err != nil || len(none) != 0 {
		t.Fatalf("Replay after last = %d err=%v", len(none), err)
	}
	keys, err := env.Raw.Keys(ctx, env.Prefix+":agent_runtime_stream*").Result()
	if err != nil || len(keys) < 2 {
		t.Fatalf("stream keys = %v err=%v", keys, err)
	}
	if err := store.Delete(ctx, streamID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if lastSeq, err := store.LastSeq(ctx, streamID); err != nil || lastSeq != 0 {
		t.Fatalf("LastSeq after delete = %d err=%v", lastSeq, err)
	}
}
