package ephemeralsandbox_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/ephemeralsandbox"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestEphemeralSandboxRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := ephemeralsandbox.New(env.Manager)

	// Missing record -> (nil, true) matching TS null.
	act, avail := store.Read(ctx, "u1", "tpc-1")
	if !avail || act != nil {
		t.Fatalf("expected (nil, true) on empty record, got (%+v, %v)", act, avail)
	}

	keepUntil := env.Clock.Now().UnixMilli() + 600_000
	if err := store.RecordAgentActivity(ctx, "u1", "tpc-1", &keepUntil); err != nil {
		t.Fatalf("RecordAgentActivity: %v", err)
	}

	act, avail = store.Read(ctx, "u1", "tpc-1")
	if !avail || act == nil || act.ActiveAt == nil || act.AliveAt == nil || act.KeepAliveUntil == nil || *act.KeepAliveUntil != keepUntil || act.RecycledAt != nil {
		t.Fatalf("unexpected activity after RecordAgentActivity: %+v avail=%v", act, avail)
	}

	env.Clock.Advance(5 * time.Second)
	if err := store.RecordAlive(ctx, "u1", "tpc-1"); err != nil {
		t.Fatalf("RecordAlive: %v", err)
	}
	env.Clock.Advance(5 * time.Second)
	if err := store.RecordRecycled(ctx, "u1", "tpc-1"); err != nil {
		t.Fatalf("RecordRecycled: %v", err)
	}

	act2, avail := store.Read(ctx, "u1", "tpc-1")
	if !avail || act2 == nil || act2.RecycledAt == nil || *act2.AliveAt <= *act2.ActiveAt || *act2.RecycledAt <= *act2.AliveAt {
		t.Fatalf("unexpected activity timeline: %+v", act2)
	}

	rawKey := env.FullKey(platformredis.ScopeLobeHub, ephemeralsandbox.Key("u1", "tpc-1"))
	ttl, err := env.Raw.TTL(ctx, rawKey).Result()
	if err != nil || ttl < ephemeralsandbox.TTL-time.Minute {
		t.Fatalf("expected ~30d TTL, got %v (err=%v)", ttl, err)
	}

	// Disabled Redis -> (nil, false) matching TS undefined.
	disabled := ephemeralsandbox.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	actDisabled, availDisabled := disabled.Read(ctx, "u1", "tpc-1")
	if availDisabled || actDisabled != nil {
		t.Fatalf("expected (nil, false) when disabled, got (%+v, %v)", actDisabled, availDisabled)
	}
}
