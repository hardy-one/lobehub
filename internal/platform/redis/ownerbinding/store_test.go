package ownerbinding_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/ownerbinding"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestOwnerBindingLifecycleAndThrottling(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := ownerbinding.New(env.Manager)

	expiresAt, ok := store.Issue(ctx, "qq", "app-1", "123456")
	if !ok || expiresAt != env.Clock.Now().Add(ownerbinding.TTL).UnixMilli() {
		t.Fatalf("Issue failed: expiresAt=%d ok=%v", expiresAt, ok)
	}

	// Verify key lives under namespace `bot` (`owner-binding:qq:app-1`) with 15m TTL.
	physKey := env.FullKey(platformredis.ScopeOwnerBinding, "owner-binding:qq:app-1")
	ttl, err := env.Raw.TTL(ctx, physKey).Result()
	if err != nil || ttl < 14*time.Minute || ttl > ownerbinding.TTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// 1. Per-sender throttling: 5 wrong guesses return invalid, 6th returns throttled even with right code.
	for i := 0; i < ownerbinding.SenderMaxAttempts; i++ {
		if got := store.Claim(ctx, "qq", "app-1", "000000", "bad-sender"); got != ownerbinding.ClaimInvalid {
			t.Fatalf("wrong attempt %d: got %q, want invalid", i+1, got)
		}
	}
	if got := store.Claim(ctx, "qq", "app-1", "123456", "bad-sender"); got != ownerbinding.ClaimThrottled {
		t.Fatalf("expected bad-sender to be throttled after 5 wrong guesses, got %q", got)
	}

	// 2. Global throttling across distinct senders: 15 more wrong guesses hit ceiling of 20.
	for s := 0; s < 5; s++ {
		sender := fmt.Sprintf("flood-%d", s)
		for j := 0; j < 3; j++ {
			if got := store.Claim(ctx, "qq", "app-1", "999999", sender); got != ownerbinding.ClaimInvalid {
				t.Fatalf("global attempt (%s,%d): got %q, want invalid", sender, j, got)
			}
		}
	}
	// Fresh sender is now globally throttled.
	if got := store.Claim(ctx, "qq", "app-1", "123456", "fresh-owner"); got != ownerbinding.ClaimThrottled {
		t.Fatalf("expected global throttle after 20 total wrong guesses, got %q", got)
	}

	// Advancing clock past GlobalWindow (60s) resets global counter -> fresh-owner can claim!
	env.Clock.Advance(ownerbinding.GlobalWindow + time.Second)
	if got := store.Claim(ctx, "qq", "app-1", "123456", "fresh-owner"); got != ownerbinding.ClaimClaimed {
		t.Fatalf("expected claim after global window reset, got %q", got)
	}

	// Already-claimed code rejects concurrent claim with invalid.
	if got := store.Claim(ctx, "qq", "app-1", "123456", "another-owner"); got != ownerbinding.ClaimInvalid {
		t.Fatalf("expected invalid on already-claimed code, got %q", got)
	}

	// Release unlocks claimed code so it can be claimed again.
	store.Release(ctx, "qq", "app-1", "123456")
	if got := store.Claim(ctx, "qq", "app-1", "123456", "fresh-owner"); got != ownerbinding.ClaimClaimed {
		t.Fatalf("expected claim after Release, got %q", got)
	}

	// Complete consumes and deletes the code.
	if got := store.Complete(ctx, "qq", "app-1", "wrong"); got != ownerbinding.CompleteInvalid {
		t.Fatalf("expected invalid Complete for wrong code, got %q", got)
	}
	if got := store.Complete(ctx, "qq", "app-1", "123456"); got != ownerbinding.CompleteConsumed {
		t.Fatalf("expected consumed Complete, got %q", got)
	}
	if exists, err := env.Raw.Exists(ctx, physKey).Result(); err != nil || exists != 0 {
		t.Fatalf("expected code key deleted after Complete, exists=%d err=%v", exists, err)
	}

	// Disabled Redis returns unavailable / false.
	disabled := ownerbinding.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if _, ok := disabled.Issue(ctx, "qq", "app-1", "123456"); ok {
		t.Fatalf("expected Issue=false when disabled")
	}
	if got := disabled.Claim(ctx, "qq", "app-1", "123456", "u"); got != ownerbinding.ClaimUnavailable {
		t.Fatalf("expected ClaimUnavailable when disabled, got %q", got)
	}
	if got := disabled.Complete(ctx, "qq", "app-1", "123456"); got != ownerbinding.CompleteUnavailable {
		t.Fatalf("expected CompleteUnavailable when disabled, got %q", got)
	}
}
