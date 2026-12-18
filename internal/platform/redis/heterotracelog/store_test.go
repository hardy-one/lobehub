package heterotracelog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/heterotracelog"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestHeteroTraceLogAppendPagingPatientFinalizeAndCorrupt(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := heterotracelog.New(env.Manager)

	if !store.Configured() {
		t.Fatalf("expected Configured()=true")
	}

	type traceEvent struct {
		Seq  int    `json:"seq"`
		Text string `json:"text"`
	}

	opID := "op_trace_1"
	// Append 70 batches (> ReadPageSize=64) to exercise multi-page LRANGE+LLEN script and concurrent zstd decode.
	for i := 0; i < 70; i++ {
		err := store.AppendAny(ctx, opID, []any{
			traceEvent{Seq: i*2 + 1, Text: "step-a"},
			traceEvent{Seq: i*2 + 2, Text: "step-b"},
		})
		if err != nil {
			t.Fatalf("Append batch %d failed: %v", i, err)
		}
	}

	// Verify exact key under agentTrace namespace and 24h TTL.
	physKey := env.FullKey(platformredis.ScopeAgentTrace, "hetero_log:v1:"+opID)
	ttl, err := env.Raw.TTL(ctx, physKey).Result()
	if err != nil || ttl < 23*time.Hour || ttl > heterotracelog.KeyTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Standard Read returns all 140 events in oldest-first order.
	events, err := heterotracelog.ReadAs[traceEvent](ctx, store, opID)
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(events) != 140 {
		t.Fatalf("expected 140 events, got %d", len(events))
	}
	for i, ev := range events {
		if ev.Seq != i+1 {
			t.Fatalf("event[%d]: got seq=%d, want %d", i, ev.Seq, i+1)
		}
	}

	// Open ScopeAgentTrace circuit breaker:
	// - Append, Remove, and non-patient Read MUST fail with Err*Unavailable.
	// - Patient finalize Read (ReadOptions{Patient: true}) MUST still succeed!
	env.Manager.OpenCircuit(platformredis.ScopeAgentTrace)

	if err := store.AppendAny(ctx, opID, []any{traceEvent{Seq: 999}}); !errors.Is(err, heterotracelog.ErrAppendUnavailable) {
		t.Fatalf("expected ErrAppendUnavailable while circuit open, got %v", err)
	}
	if _, err := store.Read(ctx, opID); !errors.Is(err, heterotracelog.ErrReadUnavailable) {
		t.Fatalf("expected ErrReadUnavailable for non-patient Read while circuit open, got %v", err)
	}
	if err := store.Remove(ctx, opID); !errors.Is(err, heterotracelog.ErrDeleteUnavailable) {
		t.Fatalf("expected ErrDeleteUnavailable while circuit open, got %v", err)
	}

	patientEvents, err := heterotracelog.ReadAs[traceEvent](ctx, store, opID, heterotracelog.ReadOptions{Patient: true})
	if err != nil || len(patientEvents) != 140 {
		t.Fatalf("expected patient finalize read to succeed across open circuit, got len=%d err=%v", len(patientEvents), err)
	}

	// Close circuit and Remove deletes the list cleanly.
	env.Manager.ResetCircuit(platformredis.ScopeAgentTrace)
	if err := store.Remove(ctx, opID); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	empty, err := store.Read(ctx, opID)
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty trace after Remove, got (%d, %v)", len(empty), err)
	}

	// Corrupt entry returns fixed ErrCorruptEntry without leaking content.
	corruptOp := "op_trace_corrupt"
	corruptKey := env.FullKey(platformredis.ScopeAgentTrace, heterotracelog.Key(corruptOp))
	if err := env.Raw.RPush(ctx, corruptKey, "not-valid-base64-or-zstd-secret-conversation").Err(); err != nil {
		t.Fatalf("seed corrupt: %v", err)
	}
	_, err = store.Read(ctx, corruptOp)
	if !errors.Is(err, heterotracelog.ErrCorruptEntry) {
		t.Fatalf("expected ErrCorruptEntry, got %v", err)
	}
	if err.Error() != "trace log entry is corrupt" {
		t.Fatalf("error message must not leak raw entry: %q", err.Error())
	}
}
