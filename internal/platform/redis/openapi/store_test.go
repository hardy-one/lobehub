package openapi_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/openapi"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestOpenAPIRateLimitAndIdempotency(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := openapi.New(env.Manager)

	// 1. Fixed epoch-aligned rate limit window.
	env.Clock.Set(time.Unix(1700000065, 0).UTC()) // 1700000040 is divisible by 60 -> windowStart=1700000040, resetAt=1700000100
	rlScope := openapi.RateLimitScope{
		Identity:      "key_1",
		Bucket:        "chat",
		Limit:         2,
		WindowSeconds: 60,
	}
	w1, ok, err := store.HitRateLimit(ctx, rlScope)
	if err != nil || !ok || !w1.Allowed || w1.Remaining != 1 || w1.ResetAt != 1700000100 {
		t.Fatalf("hit 1: (%+v, %v, %v)", w1, ok, err)
	}
	w2, ok, err := store.HitRateLimit(ctx, rlScope)
	if err != nil || !ok || !w2.Allowed || w2.Remaining != 0 {
		t.Fatalf("hit 2: (%+v, %v, %v)", w2, ok, err)
	}
	w3, ok, err := store.HitRateLimit(ctx, rlScope)
	if err != nil || !ok || w3.Allowed || w3.Remaining != 0 {
		t.Fatalf("hit 3 should be blocked: (%+v, %v, %v)", w3, ok, err)
	}
	physRL := env.FullKey(platformredis.ScopeOpenAPI, "rate_limit:v1:key_1:chat:1700000040")
	rlTTL, err := env.Raw.TTL(ctx, physRL).Result()
	if err != nil || rlTTL <= 0 || rlTTL > 61*time.Second {
		t.Fatalf("unexpected rate limit TTL %v (err=%v)", rlTTL, err)
	}

	// 2. Idempotency claim -> pending collision -> wrong-token guard -> release -> complete -> replay.
	claimScope := openapi.ClaimIdempotencyScope{
		UserID:      "u1",
		KeyHash:     "sha256_abc",
		Fingerprint: "POST:/v1/runs:hash1",
	}
	c1, ok, err := store.ClaimIdempotency(ctx, claimScope)
	if err != nil || !ok || c1.State != openapi.IdempotencyStateClaimed || c1.Token == "" {
		t.Fatalf("first claim: (%+v, %v, %v)", c1, ok, err)
	}
	physIdem := env.FullKey(platformredis.ScopeOpenAPI, "idempotency:v1:u1:sha256_abc")
	pendingTTL, err := env.Raw.TTL(ctx, physIdem).Result()
	if err != nil || pendingTTL < 4*time.Minute || pendingTTL > openapi.IdempotencyPendingTTL {
		t.Fatalf("unexpected pending TTL %v (err=%v)", pendingTTL, err)
	}

	// Concurrent same-request replay sees pending + sameRequest=true.
	cSame, ok, err := store.ClaimIdempotency(ctx, claimScope)
	if err != nil || !ok || cSame.State != openapi.IdempotencyStatePending || !cSame.SameRequest {
		t.Fatalf("same-request pending check: (%+v, %v, %v)", cSame, ok, err)
	}

	// Concurrent different-request replay sees pending + sameRequest=false.
	cDiff, ok, err := store.ClaimIdempotency(ctx, openapi.ClaimIdempotencyScope{
		UserID:      "u1",
		KeyHash:     "sha256_abc",
		Fingerprint: "POST:/v1/runs:hash2",
	})
	if err != nil || !ok || cDiff.State != openapi.IdempotencyStatePending || cDiff.SameRequest {
		t.Fatalf("diff-request pending check: (%+v, %v, %v)", cDiff, ok, err)
	}

	// Release with wrong token is a no-op.
	if err := store.ReleaseIdempotency(ctx, openapi.ReleaseIdempotencyScope{
		UserID:  "u1",
		KeyHash: "sha256_abc",
		Token:   "wrong-token",
	}); err != nil {
		t.Fatalf("wrong-token release: %v", err)
	}
	if exists, err := env.Raw.Exists(ctx, physIdem).Result(); err != nil || exists != 1 {
		t.Fatalf("wrong token must not delete claim: exists=%d err=%v", exists, err)
	}

	// Release with owner token frees the key.
	if err := store.ReleaseIdempotency(ctx, openapi.ReleaseIdempotencyScope{
		UserID:  "u1",
		KeyHash: "sha256_abc",
		Token:   c1.Token,
	}); err != nil {
		t.Fatalf("owner release: %v", err)
	}

	// Re-claim and complete with owner token.
	c2, ok, err := store.ClaimIdempotency(ctx, claimScope)
	if err != nil || !ok || c2.State != openapi.IdempotencyStateClaimed {
		t.Fatalf("re-claim after release: (%+v, %v, %v)", c2, ok, err)
	}
	ct := "application/json"
	wantResp := openapi.IdempotentResponseRecord{
		Body:        `{"ok":true}`,
		ContentType: &ct,
		Status:      201,
	}
	// Wrong token complete is ignored.
	if err := store.CompleteIdempotency(ctx, openapi.CompleteIdempotencyScope{
		UserID:      "u1",
		KeyHash:     "sha256_abc",
		Fingerprint: claimScope.Fingerprint,
		Token:       "stale-token",
	}, wantResp); err != nil {
		t.Fatalf("wrong-token complete: %v", err)
	}
	stillPending, _, _ := store.ClaimIdempotency(ctx, claimScope)
	if stillPending.State != openapi.IdempotencyStatePending {
		t.Fatalf("wrong token must not complete claim, got %+v", stillPending)
	}

	// Valid token completes claim with 24h TTL.
	if err := store.CompleteIdempotency(ctx, openapi.CompleteIdempotencyScope{
		UserID:      "u1",
		KeyHash:     "sha256_abc",
		Fingerprint: claimScope.Fingerprint,
		Token:       c2.Token,
	}, wantResp); err != nil {
		t.Fatalf("owner complete: %v", err)
	}
	compTTL, err := env.Raw.TTL(ctx, physIdem).Result()
	if err != nil || compTTL < 23*time.Hour || compTTL > openapi.IdempotencyRecordTTL {
		t.Fatalf("unexpected completed TTL %v (err=%v)", compTTL, err)
	}

	// Replay returns completed response with sameRequest=true.
	replay, ok, err := store.ClaimIdempotency(ctx, claimScope)
	if err != nil || !ok || replay.State != openapi.IdempotencyStateCompleted || !replay.SameRequest || replay.Response == nil || replay.Response.Status != 201 || replay.Response.Body != `{"ok":true}` {
		t.Fatalf("completed replay: (%+v, %v, %v)", replay, ok, err)
	}

	// Disabled Redis admits requests with ok=false, err=nil.
	disabled := openapi.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if _, ok, err := disabled.HitRateLimit(ctx, rlScope); err != nil || ok {
		t.Fatalf("expected ok=false err=nil when disabled, got (%v, %v)", ok, err)
	}
}
