package qqpassive_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/qqpassive"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestQQPassiveWindowAndPendingFallbackMerge(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := qqpassive.New(env.Manager)

	key := "app-qq:thread-1"
	t0 := env.Clock.Now()
	limits := qqpassive.Limits{MaxReplies: 2, WindowMs: 5 * 60 * 1000}

	// 1. Open window & reserve slots up to MaxReplies.
	store.Open(ctx, key, qqpassive.Token{At: t0.UnixMilli(), EventID: "ev-1", MsgID: "msg-1"})

	physWin := env.FullKey(platformredis.ScopeQQPassive, "window:v1:"+key)
	winTTL, err := env.Raw.TTL(ctx, physWin).Result()
	if err != nil || winTTL < 60*time.Minute || winTTL > qqpassive.WindowTTL {
		t.Fatalf("unexpected window TTL %v (err=%v)", winTTL, err)
	}

	s1 := store.Reserve(ctx, key, limits, t0)
	if s1 == nil || s1.Seq != 1 || s1.MsgID != "msg-1" || s1.EventID != "ev-1" {
		t.Fatalf("unexpected slot 1: %+v", s1)
	}

	// Redelivered Open with same msgId MUST keep existing seq (must not reset budget).
	store.Open(ctx, key, qqpassive.Token{At: t0.Add(time.Second).UnixMilli(), EventID: "ev-1", MsgID: "msg-1"})
	s2 := store.Reserve(ctx, key, limits, t0.Add(2*time.Second))
	if s2 == nil || s2.Seq != 2 {
		t.Fatalf("expected slot 2 preserved after redelivered Open, got %+v", s2)
	}
	// 3rd reserve exceeds MaxReplies=2 -> nil.
	if s3 := store.Reserve(ctx, key, limits, t0.Add(3*time.Second)); s3 != nil {
		t.Fatalf("expected nil after exhausting maxReplies, got %+v", s3)
	}

	// New inbound message restarts the window and seq.
	t1 := t0.Add(10 * time.Second)
	store.Open(ctx, key, qqpassive.Token{At: t1.UnixMilli(), EventID: "ev-2", MsgID: "msg-2"})
	sNew := store.Reserve(ctx, key, limits, t1)
	if sNew == nil || sNew.Seq != 1 || sNew.MsgID != "msg-2" {
		t.Fatalf("expected reset window slot 1, got %+v", sNew)
	}

	// Reserve past windowMs closes and deletes the window.
	if sExp := store.Reserve(ctx, key, limits, t1.Add(6*time.Minute)); sExp != nil {
		t.Fatalf("expected nil past windowMs, got %+v", sExp)
	}
	if exists, err := env.Raw.Exists(ctx, physWin).Result(); err != nil || exists != 0 {
		t.Fatalf("expected expired window hash deleted, exists=%d err=%v", exists, err)
	}

	// 2. Pending reply save / take / restore + outage merge preservation.
	store.SavePending(ctx, key, "older-redis-reply")
	physPending := env.FullKey(platformredis.ScopeQQPassive, "pending:v1:"+key)
	pTTL, err := env.Raw.TTL(ctx, physPending).Result()
	if err != nil || pTTL < 23*time.Hour || pTTL > qqpassive.PendingTTL {
		t.Fatalf("unexpected pending TTL %v (err=%v)", pTTL, err)
	}

	// Simulate outage: circuit opens, SavePending parks newer reply locally.
	env.Manager.OpenCircuit(platformredis.ScopeQQPassive)
	store.SavePending(ctx, key, "newer-local-reply")

	// Redis recovers: TakePending returns newer local reply and restores older Redis reply for next flush!
	env.Manager.ResetCircuit(platformredis.ScopeQQPassive)
	first, ok1 := store.TakePending(ctx, key)
	if !ok1 || first != "newer-local-reply" {
		t.Fatalf("expected newer local reply first, got (%q, %v)", first, ok1)
	}
	second, ok2 := store.TakePending(ctx, key)
	if !ok2 || second != "older-redis-reply" {
		t.Fatalf("expected older Redis reply preserved for next flush, got (%q, %v)", second, ok2)
	}
	if third, ok3 := store.TakePending(ctx, key); ok3 || third != "" {
		t.Fatalf("expected empty pending after draining both, got (%q, %v)", third, ok3)
	}

	// RestorePending uses SET NX so a newer SavePending wins.
	store.SavePending(ctx, key, "fresh-answer")
	store.RestorePending(ctx, key, "stale-retry")
	gotPending, ok := store.TakePending(ctx, key)
	if !ok || gotPending != "fresh-answer" {
		t.Fatalf("expected SET NX RestorePending not to overwrite newer answer, got (%q, %v)", gotPending, ok)
	}
	// When key is empty, RestorePending puts it back.
	store.RestorePending(ctx, key, "retried-answer")
	gotRetry, ok := store.TakePending(ctx, key)
	if !ok || gotRetry != "retried-answer" {
		t.Fatalf("expected RestorePending to write when empty, got (%q, %v)", gotRetry, ok)
	}
}
