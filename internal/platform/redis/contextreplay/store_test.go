package contextreplay_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/contextreplay"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestContextReplayCommitRevalidateRenewalAndLRU(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := contextreplay.New(env.Manager)

	snap := contextreplay.Snapshot{
		Version:      1,
		InvocationID: "msg_1",
		SessionKey:   "sess_1",
		SourceIDs:    []string{"src_a"},
		Changes: []contextreplay.Segment{
			{
				Key:       "seg_1",
				SourceIDs: []string{"src_a"},
				Messages:  []json.RawMessage{json.RawMessage(`{"id":"m1","role":"user","content":"hi"}`)},
			},
		},
	}

	// InvocationId mismatch returns ErrInvocationMismatch.
	if _, err := store.Commit(ctx, "u1", snap, "msg_other"); !errors.Is(err, contextreplay.ErrInvocationMismatch) {
		t.Fatalf("expected ErrInvocationMismatch, got %v", err)
	}

	// Commit writes snapshot with CreatedBy = userId under namespace agentRun (scope contextReplay).
	committed, err := store.Commit(ctx, "u1", snap)
	if err != nil || committed.CreatedBy != "u1" {
		t.Fatalf("Commit failed: (%+v, %v)", committed, err)
	}

	// Verify physical key uses agentRun namespace (`contextReplay` scope shares `agentRun` namespace).
	physKey := env.FullKey(platformredis.ScopeContextReplay, "context_replay:v1:u1:msg_1")
	if gotPrefix := platformredis.ScopePrefix(env.Prefix, platformredis.ScopeContextReplay); gotPrefix != env.Prefix+":agentRun" {
		t.Fatalf("expected contextReplay prefix to map to agentRun, got %q", gotPrefix)
	}
	if exists, err := env.Raw.Exists(ctx, physKey).Result(); err != nil || exists != 1 {
		t.Fatalf("expected key %q to exist in Redis (exists=%d err=%v)", physKey, exists, err)
	}

	// Opening ScopeAgentRun circuit MUST NOT affect ScopeContextReplay.
	env.Manager.OpenCircuit(platformredis.ScopeAgentRun)
	res1 := store.GetMany(ctx, "u1", []string{"msg_1", "msg_1"})
	if res1.StoreFailed || len(res1.Snapshots) != 1 || res1.Snapshots["msg_1"].CreatedBy != "u1" {
		t.Fatalf("expected isolated GetMany hit, got %+v", res1)
	}

	// Write-once semantics: a second worker committing a different snapshot for msg_1 gets the existing one.
	worker2 := contextreplay.New(env.Manager)
	altSnap := snap
	altSnap.SessionKey = "sess_other"
	existing, err := worker2.Commit(ctx, "u1", altSnap)
	if err != nil || existing.SessionKey != "sess_1" {
		t.Fatalf("expected write-once Commit to return existing snapshot, got (%+v, %v)", existing, err)
	}

	// Shrink TTL on Redis to 120s, then advance clock past RevalidateAfter (10m).
	// Next GetMany revalidates via conditional GET Lua script and renews TTL back to 3600s!
	if err := env.Raw.Expire(ctx, physKey, 120*time.Second).Err(); err != nil {
		t.Fatalf("shrink ttl: %v", err)
	}
	env.Clock.Advance(contextreplay.RevalidateAfter + time.Second)
	res2 := store.GetMany(ctx, "u1", []string{"msg_1"})
	if res2.StoreFailed || res2.Snapshots["msg_1"].SessionKey != "sess_1" {
		t.Fatalf("revalidated GetMany failed: %+v", res2)
	}
	renewedTTL, err := env.Raw.TTL(ctx, physKey).Result()
	if err != nil || renewedTTL < 3000*time.Second || renewedTTL > contextreplay.TTL {
		t.Fatalf("expected Redis TTL to be renewed to ~3600s, got %v (err=%v)", renewedTTL, err)
	}

	// Outage fallback: when contextReplay circuit opens (enabled Redis unreachable),
	// GetMany serves local copy and sets StoreFailed=true.
	env.Manager.OpenCircuit(platformredis.ScopeContextReplay)
	outageRes := store.GetMany(ctx, "u1", []string{"msg_1"})
	if !outageRes.StoreFailed || outageRes.Snapshots["msg_1"].InvocationID != "msg_1" {
		t.Fatalf("expected local recall with StoreFailed=true during outage, got %+v", outageRes)
	}

	// Committing during outage lands in fallback LRU and is recalled with TTL renewal.
	snap2 := snap
	snap2.InvocationID = "msg_outage"
	if _, err := store.Commit(ctx, "u1", snap2); err != nil {
		t.Fatalf("outage Commit: %v", err)
	}
	outageRes2 := store.GetMany(ctx, "u1", []string{"msg_outage"})
	if !outageRes2.StoreFailed || outageRes2.Snapshots["msg_outage"].InvocationID != "msg_outage" {
		t.Fatalf("expected fallback recall for msg_outage, got %+v", outageRes2)
	}

	// Redis-less deployment (Disabled: true) uses fallback with StoreFailed=false and enforces LRU eviction.
	disabledMgr := platformredis.NewManager(platformredis.Config{Disabled: true, Clock: env.Clock})
	smallLRU := contextreplay.NewWithOptions(disabledMgr, contextreplay.Options{
		MaxChars: 130, // Holds at most 1 snapshot (~100 chars); adding a 2nd evicts the oldest.
	})
	sA := contextreplay.Snapshot{Version: 1, InvocationID: "a", SessionKey: "k", SourceIDs: []string{}, Changes: []contextreplay.Segment{}}
	sB := contextreplay.Snapshot{Version: 1, InvocationID: "b", SessionKey: "k", SourceIDs: []string{}, Changes: []contextreplay.Segment{}}
	if _, err := smallLRU.Commit(ctx, "u1", sA); err != nil {
		t.Fatalf("commit a: %v", err)
	}
	if _, err := smallLRU.Commit(ctx, "u1", sB); err != nil {
		t.Fatalf("commit b: %v", err)
	}
	lruRes := smallLRU.GetMany(ctx, "u1", []string{"a", "b"})
	if lruRes.StoreFailed {
		t.Fatalf("expected StoreFailed=false when Redis is disabled")
	}
	if _, hasA := lruRes.Snapshots["a"]; hasA {
		t.Fatalf("expected oldest entry 'a' to be evicted by small LRU")
	}
	if _, hasB := lruRes.Snapshots["b"]; !hasB {
		t.Fatalf("expected newest entry 'b' to remain in LRU")
	}

	// Fallback copy expires after TTL without reads.
	env.Clock.Advance(contextreplay.TTL + time.Second)
	expiredRes := smallLRU.GetMany(ctx, "u1", []string{"b"})
	if len(expiredRes.Snapshots) != 0 {
		t.Fatalf("expected fallback entry 'b' to expire after TTL, got %+v", expiredRes.Snapshots)
	}
}
