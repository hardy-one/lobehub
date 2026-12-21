package messengerlink_test

import (
	"context"
	"errors"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestMessengerLinkTokenRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := messengerlink.New(env.Manager)

	token, payload, err := store.Issue(ctx, messengerlink.IssueInput{
		Platform:         "telegram",
		PlatformUserID:   "tg-user-1",
		PlatformUsername: "alice",
		TenantID:         "tenant-1",
		TenantName:       "Acme",
	})
	if err != nil || len(token) != 32 {
		t.Fatalf("Issue token = %q, payload = %+v, err = %v", token, payload, err)
	}
	if payload == nil || payload.Platform != "telegram" ||
		payload.PlatformUserID != "tg-user-1" || payload.PlatformUsername != "alice" ||
		payload.TenantID != "tenant-1" || payload.TenantName != "Acme" ||
		payload.CreatedAt != env.Clock.Now().UnixMilli() {
		t.Fatalf("payload = %+v", payload)
	}

	// A live token for the same platform identity is reused.
	reused, reusePayload, err := store.Issue(ctx, messengerlink.IssueInput{
		Platform:       "telegram",
		PlatformUserID: "tg-user-1",
		TenantID:       "tenant-other",
	})
	if err != nil || reused != token {
		t.Fatalf("reuse token = %q, want %q, err = %v", reused, token, err)
	}
	if reusePayload == nil || reusePayload.TenantID != "tenant-1" {
		t.Fatalf("reuse payload = %+v", reusePayload)
	}

	peeked, err := store.Peek(ctx, token)
	if err != nil || peeked == nil || peeked.PlatformUserID != "tg-user-1" {
		t.Fatalf("Peek = (%+v, %v)", peeked, err)
	}
	if ttl, err := env.Raw.TTL(ctx, env.RuntimeFullKey(messengerlink.TokenKey(token))).Result(); err != nil ||
		ttl <= 0 || ttl > messengerlink.DefaultTTL {
		t.Fatalf("token TTL = %v, err = %v", ttl, err)
	}

	consumed, err := store.Consume(ctx, token)
	if err != nil || consumed == nil || consumed.PlatformUserID != "tg-user-1" {
		t.Fatalf("Consume = (%+v, %v)", consumed, err)
	}
	if again, err := store.Consume(ctx, token); err != nil || again != nil {
		t.Fatalf("second Consume = (%+v, %v), want (nil, nil)", again, err)
	}
	if peeked, err := store.Peek(ctx, token); err != nil || peeked != nil {
		t.Fatalf("Peek after consume = (%+v, %v)", peeked, err)
	}
	marker, err := store.PeekConsumed(ctx, token)
	if err != nil || marker == nil || marker.Platform != "telegram" ||
		marker.TenantID != "tenant-1" || marker.ConsumedAt != env.Clock.Now().UnixMilli() {
		t.Fatalf("PeekConsumed = (%+v, %v)", marker, err)
	}
	if raw, err := env.Raw.Get(ctx, env.RuntimeFullKey(messengerlink.ReuseKey("telegram", "tg-user-1"))).Result(); err == nil || raw != "" {
		t.Fatalf("reuse key still present: %q (%v)", raw, err)
	}

	// After consumption a new token is minted.
	fresh, _, err := store.Issue(ctx, messengerlink.IssueInput{
		Platform:       "telegram",
		PlatformUserID: "tg-user-1",
	})
	if err != nil || fresh == token {
		t.Fatalf("fresh token = %q, err = %v", fresh, err)
	}
}

func TestMessengerLinkTokenExpiryAndUnavailable(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := messengerlink.New(env.Manager, messengerlink.WithTTL(20*time.Millisecond))
	token, _, err := store.Issue(ctx, messengerlink.IssueInput{
		Platform:       "slack",
		PlatformUserID: "slack-user",
	})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if payload, err := store.Peek(ctx, token); err != nil || payload != nil {
		t.Fatalf("Peek expired = (%+v, %v)", payload, err)
	}
	if payload, err := store.Consume(ctx, token); err != nil || payload != nil {
		t.Fatalf("Consume expired = (%+v, %v)", payload, err)
	}

	rawKey := env.RuntimeFullKey(messengerlink.TokenKey("malformed"))
	if err := env.Raw.Set(ctx, rawKey, "not-json", time.Minute).Err(); err != nil {
		t.Fatalf("seed malformed token: %v", err)
	}
	if payload, err := store.Peek(ctx, "malformed"); err != nil || payload != nil {
		t.Fatalf("Peek malformed = (%+v, %v)", payload, err)
	}

	disabled := messengerlink.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if _, _, err := disabled.Issue(ctx, messengerlink.IssueInput{
		Platform:       "telegram",
		PlatformUserID: "u",
	}); !errors.Is(err, messengerlink.ErrUnavailable) {
		t.Fatalf("disabled Issue err = %v", err)
	}
	if got, err := disabled.Peek(ctx, "token"); err != nil || got != nil {
		t.Fatalf("disabled Peek = (%+v, %v)", got, err)
	}
}
