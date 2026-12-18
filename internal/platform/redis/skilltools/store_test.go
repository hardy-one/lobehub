package skilltools_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/skilltools"
)

func TestSkillToolsCacheabilityAndIdentity(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := skilltools.New(env.Manager)

	scope := skilltools.Scope{
		UserID:     "u1",
		ProviderID: "github",
		Connection: skilltools.ConnectionIdentity{
			CreatedAt:      "2026-01-01T00:00:00Z",
			ProviderUserID: "gh_42",
		},
	}

	// 1. Static fallback must NOT be cached.
	staticCalls := 0
	resStatic, err := store.Remember(ctx, scope, func(context.Context) (*skilltools.Result, error) {
		staticCalls++
		return &skilltools.Result{
			Source: "static",
			Tools:  []json.RawMessage{json.RawMessage(`{"name":"search"}`)},
		}, nil
	})
	if err != nil || resStatic.Source != "static" || staticCalls != 1 {
		t.Fatalf("static call: res=%+v err=%v calls=%d", resStatic, err, staticCalls)
	}
	physKey := env.FullKey(platformredis.ScopeSendPathCache, "lobehub_skill_tools:v1:u1:github:2026-01-01T00:00:00Z|gh_42")
	if exists, err := env.Raw.Exists(ctx, physKey).Result(); err != nil || exists != 0 {
		t.Fatalf("static result must not be cached: exists=%d err=%v", exists, err)
	}

	// 2. Live result with empty tools must NOT be cached.
	_, err = store.Remember(ctx, scope, func(context.Context) (*skilltools.Result, error) {
		return &skilltools.Result{Source: "live", Tools: nil}, nil
	})
	if err != nil {
		t.Fatalf("empty live call: %v", err)
	}
	if exists, err := env.Raw.Exists(ctx, physKey).Result(); err != nil || exists != 0 {
		t.Fatalf("empty live result must not be cached: exists=%d err=%v", exists, err)
	}

	// 3. Live result with non-empty tools IS cached for 10m.
	liveCalls := 0
	liveFetch := func(context.Context) (*skilltools.Result, error) {
		liveCalls++
		return &skilltools.Result{
			Source: "live",
			Tools:  []json.RawMessage{json.RawMessage(`{"name":"create_issue"}`)},
		}, nil
	}
	r1, err := store.Remember(ctx, scope, liveFetch)
	if err != nil || r1.Source != "live" || len(r1.Tools) != 1 || liveCalls != 1 {
		t.Fatalf("first live call: r=%+v err=%v calls=%d", r1, err, liveCalls)
	}
	r2, err := store.Remember(ctx, scope, liveFetch)
	if err != nil || r2.Source != "live" || len(r2.Tools) != 1 || liveCalls != 1 {
		t.Fatalf("second live call should hit cache: r=%+v err=%v calls=%d", r2, err, liveCalls)
	}

	ttl, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || ttl < 9*time.Minute || ttl > skilltools.TTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}
}
