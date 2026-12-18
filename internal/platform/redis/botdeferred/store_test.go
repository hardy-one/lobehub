package botdeferred_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/botdeferred"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestBotDeferredRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := botdeferred.New(env.Manager)

	// Empty list returns empty slice, ok=true.
	empty, ok := store.ReplayCounts(ctx, "app-1", "thd-1", nil)
	if !ok || len(empty) != 0 {
		t.Fatalf("expected ([], true) on empty messageIDs, got (%v, %v)", empty, ok)
	}

	// Missing keys read as 0.
	counts, ok := store.ReplayCounts(ctx, "app-1", "thd-1", []string{"m1", "m2"})
	if !ok || len(counts) != 2 || counts[0] != 0 || counts[1] != 0 {
		t.Fatalf("expected [0 0], got (%v, %v)", counts, ok)
	}

	store.CountReplays(ctx, "app-1", "thd-1", []string{"m1", "m2"})
	store.CountReplays(ctx, "app-1", "thd-1", []string{"m1"})
	store.RefundReplays(ctx, "app-1", "thd-1", []string{"m2"})

	counts2, ok := store.ReplayCounts(ctx, "app-1", "thd-1", []string{"m1", "m2"})
	if !ok || counts2[0] != 2 || counts2[1] != 0 {
		t.Fatalf("expected [2 0], got (%v, %v)", counts2, ok)
	}

	rawKey := env.FullKey(platformredis.ScopeBotDeferred, botdeferred.Key("app-1", "thd-1", "m1"))
	ttl, err := env.Raw.TTL(ctx, rawKey).Result()
	if err != nil || ttl <= 25*time.Minute || ttl > botdeferred.ReplayCountTTL {
		t.Fatalf("expected ~30m TTL, got %v (err=%v)", ttl, err)
	}

	disabled := botdeferred.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if c, ok := disabled.ReplayCounts(ctx, "app-1", "thd-1", []string{"m1"}); ok || c != nil {
		t.Fatalf("expected (nil, false) when disabled, got (%v, %v)", c, ok)
	}
}
