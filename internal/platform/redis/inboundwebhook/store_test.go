package inboundwebhook_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/inboundwebhook"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestInboundWebhookRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := inboundwebhook.New(env.Manager)

	// CountDelivery sets 120s TTL before INCR and rolls over on next minute bucket.
	minute := env.Clock.Now().UnixMilli() / (inboundwebhook.DeliveryWindowSeconds * 1000)
	c1, ok, err := store.CountDelivery(ctx, "ws-1")
	if err != nil || !ok || c1 != 1 {
		t.Fatalf("count 1: (%d, %v, %v)", c1, ok, err)
	}
	c2, ok, err := store.CountDelivery(ctx, "ws-1")
	if err != nil || !ok || c2 != 2 {
		t.Fatalf("count 2: (%d, %v, %v)", c2, ok, err)
	}
	delivKey := env.FullKey(platformredis.ScopeInboundWebhook, inboundwebhook.DeliveriesKey("ws-1", minute))
	ttl, _ := env.Raw.TTL(ctx, delivKey).Result()
	if ttl <= 100*time.Second || ttl > inboundwebhook.DeliveryKeyTTL {
		t.Fatalf("expected ~120s TTL, got %v", ttl)
	}

	env.Clock.Advance(time.Minute)
	cNext, ok, err := store.CountDelivery(ctx, "ws-1")
	if err != nil || !ok || cNext != 1 {
		t.Fatalf("expected new minute bucket to start at 1, got (%d, %v, %v)", cNext, ok, err)
	}

	// WorkspaceMemberCount read-through caching (5m TTL).
	reads := 0
	readCount := func(context.Context) (int, error) {
		reads++
		return 17, nil
	}
	n1, err := store.WorkspaceMemberCount(ctx, "ws-1", readCount)
	n2, err2 := store.WorkspaceMemberCount(ctx, "ws-1", readCount)
	if err != nil || err2 != nil || n1 != 17 || n2 != 17 || reads != 1 {
		t.Fatalf("WorkspaceMemberCount: n1=%d n2=%d reads=%d err=%v/%v", n1, n2, reads, err, err2)
	}

	// One-shot dedupe claims (wake, check, maintenance, sweep).
	if !store.ClaimWakeWindow(ctx, "wh-1") || store.ClaimWakeWindow(ctx, "wh-1") {
		t.Fatalf("ClaimWakeWindow must succeed once then fail")
	}
	if !store.ClaimCheck(ctx, "wh-1") || store.ClaimCheck(ctx, "wh-1") {
		t.Fatalf("ClaimCheck must succeed once then fail")
	}
	if !store.ClaimMaintenance(ctx, "wh-1") || store.ClaimMaintenance(ctx, "wh-1") {
		t.Fatalf("ClaimMaintenance must succeed once then fail")
	}
	if !store.ClaimSweep(ctx) || store.ClaimSweep(ctx) {
		t.Fatalf("ClaimSweep must succeed once then fail")
	}

	// Disabled Redis: CountDelivery returns (_, false, nil); claims fall back to process-local.
	disabled := inboundwebhook.New(platformredis.NewManager(platformredis.Config{
		Disabled: true,
		Clock:    env.Clock,
	}))
	if _, ok, err := disabled.CountDelivery(ctx, "ws-1"); err != nil || ok {
		t.Fatalf("expected (_, false, nil) when disabled, got (%v, %v)", ok, err)
	}
	if !disabled.ClaimWakeWindow(ctx, "wh-local") || disabled.ClaimWakeWindow(ctx, "wh-local") {
		t.Fatalf("disabled ClaimWakeWindow must coalesce via process-local fallback")
	}
}
