package channelwatch_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/channelwatch"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestChannelWatchStopAndIsStopped(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := channelwatch.New(env.Manager)

	if store.IsStopped(ctx, "watch-1") {
		t.Fatalf("expected watch-1 not stopped initially")
	}

	ok, err := store.Stop(ctx, "watch-1")
	if err != nil || !ok {
		t.Fatalf("Stop failed: ok=%v err=%v", ok, err)
	}
	if !store.IsStopped(ctx, "watch-1") {
		t.Fatalf("expected watch-1 to be stopped")
	}
	if store.IsStopped(ctx, "watch-2") {
		t.Fatalf("expected watch-2 not stopped")
	}

	// Verify exact key under agentSteer namespace and 5-day TTL.
	physKey := env.FullKey(platformredis.ScopeAgentSteer, "channel_watch_stopped:v1:watch-1")
	ttl, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || ttl < 4*24*time.Hour || ttl > channelwatch.StoppedTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Disabled Redis returns false cleanly on both Stop and IsStopped.
	disabled := channelwatch.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if ok, err := disabled.Stop(ctx, "watch-1"); err != nil || ok {
		t.Fatalf("expected (false, nil) when disabled, got (%v, %v)", ok, err)
	}
	if disabled.IsStopped(ctx, "watch-1") {
		t.Fatalf("expected IsStopped=false when disabled")
	}
}
