package threadstartfence_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/threadstartfence"
)

func TestThreadStartFenceRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := threadstartfence.New(env.Manager)

	if st := store.Acquire(ctx, "thd-1", "owner-a", 0); st != threadstartfence.StatusHeld {
		t.Fatalf("expected held, got %q", st)
	}

	rawKey := env.FullKey(platformredis.ScopeAgentSteer, threadstartfence.Key("thd-1"))
	pttl, err := env.Raw.PTTL(ctx, rawKey).Result()
	if err != nil || pttl <= 25*time.Second || pttl > threadstartfence.FenceTTL {
		t.Fatalf("expected ~30s TTL, got %v (err=%v)", pttl, err)
	}

	// Another owner cannot acquire while held.
	if st := store.Acquire(ctx, "thd-1", "owner-b", 0); st != threadstartfence.StatusBusy {
		t.Fatalf("expected busy, got %q", st)
	}

	// Release with wrong owner must NOT delete the fence (compare-and-delete Lua).
	store.Release(ctx, "thd-1", "owner-b")
	val, err := env.Raw.Get(ctx, rawKey).Result()
	if err != nil || val != "owner-a" {
		t.Fatalf("wrong owner release must keep owner-a, got (%q, %v)", val, err)
	}

	// Release with matching owner deletes the fence so owner-b can acquire.
	store.Release(ctx, "thd-1", "owner-a")
	if st := store.Acquire(ctx, "thd-1", "owner-b", 0); st != threadstartfence.StatusHeld {
		t.Fatalf("expected owner-b held after release, got %q", st)
	}

	// Disabled Redis returns unavailable.
	disabled := threadstartfence.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if st := disabled.Acquire(ctx, "thd-1", "owner-a", 0); st != threadstartfence.StatusUnavailable {
		t.Fatalf("expected unavailable, got %q", st)
	}
}
