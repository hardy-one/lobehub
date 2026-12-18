package agentsignal_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentsignal"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentSignalCountersAndNightlyTopics(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agentsignal.New(env.Manager)

	// 1. Classifier calls counter + 2d TTL.
	c1, ok, err := store.CountClassifierCall(ctx, agentsignal.ClassifierCallScope{UserID: "u1", UTCDay: "2026-12-19"})
	if err != nil || !ok || c1 != 1 {
		t.Fatalf("count 1: (%d, %v, %v)", c1, ok, err)
	}
	c2, ok, err := store.CountClassifierCall(ctx, agentsignal.ClassifierCallScope{UserID: "u1", UTCDay: "2026-12-19"})
	if err != nil || !ok || c2 != 2 {
		t.Fatalf("count 2: (%d, %v, %v)", c2, ok, err)
	}
	ttlClassifier, err := env.Raw.TTL(ctx, env.FullKey(platformredis.ScopeAgentSignal, "classifier_calls:v1:u1:2026-12-19")).Result()
	if err != nil || ttlClassifier < 47*time.Hour || ttlClassifier > agentsignal.ClassifierCallsTTL {
		t.Fatalf("unexpected classifier TTL %v (err=%v)", ttlClassifier, err)
	}

	// 2. Declaration slots take & release + 24h TTL.
	s1, ok, err := store.TakeDeclarationSlot(ctx, "tpc_1:agt_1")
	if err != nil || !ok || s1 != 1 {
		t.Fatalf("take slot 1: (%d, %v, %v)", s1, ok, err)
	}
	s2, ok, err := store.TakeDeclarationSlot(ctx, "tpc_1:agt_1")
	if err != nil || !ok || s2 != 2 {
		t.Fatalf("take slot 2: (%d, %v, %v)", s2, ok, err)
	}
	if err := store.ReleaseDeclarationSlot(ctx, "tpc_1:agt_1"); err != nil {
		t.Fatalf("release slot: %v", err)
	}
	s3, ok, err := store.TakeDeclarationSlot(ctx, "tpc_1:agt_1")
	if err != nil || !ok || s3 != 2 {
		t.Fatalf("expected slot 2 after release, got (%d, %v, %v)", s3, ok, err)
	}
	ttlDecl, err := env.Raw.TTL(ctx, env.FullKey(platformredis.ScopeAgentSignal, "declaration_slots:v1:tpc_1:agt_1")).Result()
	if err != nil || ttlDecl < 23*time.Hour || ttlDecl > agentsignal.DeclarationSlotsTTL {
		t.Fatalf("unexpected declaration TTL %v (err=%v)", ttlDecl, err)
	}

	// 3. Manual triggers fixed hourly window (SET 0 EX 3600 NX + INCR).
	m1, ok, err := store.CountManualTrigger(ctx, "u1")
	if err != nil || !ok || m1 != 1 {
		t.Fatalf("manual trigger 1: (%d, %v, %v)", m1, ok, err)
	}
	m2, ok, err := store.CountManualTrigger(ctx, "u1")
	if err != nil || !ok || m2 != 2 {
		t.Fatalf("manual trigger 2: (%d, %v, %v)", m2, ok, err)
	}
	ttlManual, err := env.Raw.TTL(ctx, env.FullKey(platformredis.ScopeAgentSignal, "manual_triggers:v1:u1")).Result()
	if err != nil || ttlManual < 59*time.Minute || ttlManual > agentsignal.ManualTriggerWindowTTL {
		t.Fatalf("unexpected manual trigger TTL %v (err=%v)", ttlManual, err)
	}

	// 4. ClaimNightlyTopics Lua script: caps distinct topics at limit, preserves input order,
	// and re-admits already-present IDs without double-counting.
	admitted1, ok, err := store.ClaimNightlyTopics(ctx, agentsignal.NightlyTopicsScope{
		UserID:    "u1",
		LocalDate: "2026-12-19",
		Limit:     2,
		TopicIDs:  []string{"tpc_a", "tpc_b", "tpc_c"},
	})
	if err != nil || !ok || !reflect.DeepEqual(admitted1, []string{"tpc_a", "tpc_b"}) {
		t.Fatalf("claim 1: (%v, %v, %v)", admitted1, ok, err)
	}

	// Replay with existing + new: existing tpc_b & tpc_a still admitted in input order, tpc_d rejected.
	admitted2, ok, err := store.ClaimNightlyTopics(ctx, agentsignal.NightlyTopicsScope{
		UserID:    "u1",
		LocalDate: "2026-12-19",
		Limit:     2,
		TopicIDs:  []string{"tpc_d", "tpc_b", "tpc_a"},
	})
	if err != nil || !ok || !reflect.DeepEqual(admitted2, []string{"tpc_b", "tpc_a"}) {
		t.Fatalf("claim 2 replay: (%v, %v, %v)", admitted2, ok, err)
	}

	// Raising limit admits one new topic alongside existing ones.
	admitted3, ok, err := store.ClaimNightlyTopics(ctx, agentsignal.NightlyTopicsScope{
		UserID:    "u1",
		LocalDate: "2026-12-19",
		Limit:     3,
		TopicIDs:  []string{"tpc_c", "tpc_d"},
	})
	if err != nil || !ok || !reflect.DeepEqual(admitted3, []string{"tpc_c"}) {
		t.Fatalf("claim 3 raised limit: (%v, %v, %v)", admitted3, ok, err)
	}

	ttlNightly, err := env.Raw.TTL(ctx, env.FullKey(platformredis.ScopeAgentSignal, "nightly_topics:v1:u1:2026-12-19")).Result()
	if err != nil || ttlNightly < 71*time.Hour || ttlNightly > agentsignal.NightlyTopicsTTL {
		t.Fatalf("unexpected nightly TTL %v (err=%v)", ttlNightly, err)
	}

	// 5. Disabled Redis returns ok=false, err=nil across all methods.
	disabled := agentsignal.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if _, ok, err := disabled.CountClassifierCall(ctx, agentsignal.ClassifierCallScope{UserID: "u1", UTCDay: "2026-12-19"}); err != nil || ok {
		t.Fatalf("expected ok=false err=nil when disabled, got (%v, %v)", ok, err)
	}
	if _, ok, err := disabled.CountManualTrigger(ctx, "u1"); err != nil || ok {
		t.Fatalf("expected ok=false err=nil when disabled, got (%v, %v)", ok, err)
	}
	if _, ok, err := disabled.ClaimNightlyTopics(ctx, agentsignal.NightlyTopicsScope{UserID: "u1", LocalDate: "2026-12-19", Limit: 5, TopicIDs: []string{"t1"}}); err != nil || ok {
		t.Fatalf("expected ok=false err=nil when disabled, got (%v, %v)", ok, err)
	}
}
