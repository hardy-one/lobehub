package agentidentity_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentidentity"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentIdentityWebhookClaimAndFallback(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agentidentity.New(env.Manager)

	scope := agentidentity.WebhookEventScope{Provider: "github", EventID: "evt-123"}

	if !store.ClaimWebhookEvent(ctx, scope, 30*time.Second) {
		t.Fatalf("expected first webhook claim to succeed")
	}
	if store.ClaimWebhookEvent(ctx, scope, 30*time.Second) {
		t.Fatalf("expected duplicate webhook claim to fail")
	}

	physKey := env.FullKey(platformredis.ScopeAgentIdentity, "webhook_event:v1:github:evt-123")
	ttl, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || ttl <= 0 || ttl > 30*time.Second {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	store.ReleaseWebhookEvent(ctx, scope)
	if !store.ClaimWebhookEvent(ctx, scope, 30*time.Second) {
		t.Fatalf("expected claim after release to succeed")
	}

	// Process-local fallback when Redis is disabled.
	disabledMgr := platformredis.NewManager(platformredis.Config{Disabled: true, Clock: env.Clock})
	disabled := agentidentity.New(disabledMgr)
	if !disabled.ClaimWebhookEvent(ctx, scope, 10*time.Second) {
		t.Fatalf("expected first local claim to succeed")
	}
	if disabled.ClaimWebhookEvent(ctx, scope, 10*time.Second) {
		t.Fatalf("expected duplicate local claim to fail")
	}
	disabled.ReleaseWebhookEvent(ctx, scope)
	if !disabled.ClaimWebhookEvent(ctx, scope, 10*time.Second) {
		t.Fatalf("expected local claim after release to succeed")
	}
}
