package botreply_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/botreply"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestBotReplyDingTalkSessionWebhook(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := botreply.New(env.Manager)

	now := env.Clock.Now()
	// Expires in 20s (< 30s margin) -> must not be stored.
	store.RememberDingTalkSessionWebhook(ctx, "app-1", "thd-short", botreply.DingTalkSessionWebhook{
		ExpiresAt: now.Add(20 * time.Second).UnixMilli(),
		URL:       "https://oapi.dingtalk.com/robot/sendBySession?session=short",
	})
	if got, ok := store.GetDingTalkSessionWebhook(ctx, "app-1", "thd-short"); ok || got != nil {
		t.Fatalf("expected webhook inside 30s margin not to be stored, got (%+v, %v)", got, ok)
	}

	// Expires in 120s -> stored with TTL = 90s (expiresAt - now - 30s).
	exp := now.Add(120 * time.Second).UnixMilli()
	wantURL := "https://oapi.dingtalk.com/robot/sendBySession?session=abc"
	store.RememberDingTalkSessionWebhook(ctx, "app-1", "thd-1", botreply.DingTalkSessionWebhook{
		ExpiresAt: exp,
		URL:       wantURL,
	})

	got, ok := store.GetDingTalkSessionWebhook(ctx, "app-1", "thd-1")
	if !ok || got == nil || got.URL != wantURL || got.ExpiresAt != exp {
		t.Fatalf("unexpected webhook: (%+v, %v)", got, ok)
	}

	physKey := env.FullKey(platformredis.ScopeBotReply, "dingtalk_session_webhook:v1:app-1:thd-1")
	ttl, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || ttl < 80*time.Second || ttl > 90*time.Second {
		t.Fatalf("expected ~90s TTL, got %v (err=%v)", ttl, err)
	}

	// Advancing clock into the 30s margin makes Get return (nil, false) even before Redis expires the key.
	env.Clock.Advance(90 * time.Second)
	if got, ok := store.GetDingTalkSessionWebhook(ctx, "app-1", "thd-1"); ok || got != nil {
		t.Fatalf("expected webhook within 30s margin to be rejected on read, got (%+v, %v)", got, ok)
	}

	// Rewind clock and test Forget.
	env.Clock.Set(now)
	store.ForgetDingTalkSessionWebhook(ctx, "app-1", "thd-1")
	if got, ok := store.GetDingTalkSessionWebhook(ctx, "app-1", "thd-1"); ok || got != nil {
		t.Fatalf("expected miss after Forget, got (%+v, %v)", got, ok)
	}

	// Missing required JSON field is rejected.
	if err := env.Raw.Set(ctx, physKey, `{"url":"https://example.com"}`, time.Minute).Err(); err != nil {
		t.Fatalf("seed partial: %v", err)
	}
	if got, ok := store.GetDingTalkSessionWebhook(ctx, "app-1", "thd-1"); ok || got != nil {
		t.Fatalf("expected partial JSON to be rejected, got (%+v, %v)", got, ok)
	}
}
