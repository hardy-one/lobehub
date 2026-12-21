package mcpelicitation_test

import (
	"context"
	"errors"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/mcpelicitation"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestStoreRealRedisCreateGetUpdateCASDelete(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := mcpelicitation.New(env.Manager, mcpelicitation.WithTTL(2*time.Minute))

	payload := []byte(`{"pending":{"status":"pending"},"state":"opaque"}`)
	if err := store.Create(ctx, "elc_1", payload); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.Create(ctx, "elc_1", []byte(`{}`)); !errors.Is(err, mcpelicitation.ErrConflict) {
		t.Fatalf("duplicate Create err = %v, want ErrConflict", err)
	}

	got, version, err := store.Get(ctx, "elc_1")
	if err != nil || string(got) != string(payload) || version != 1 {
		t.Fatalf("Get = (%q, %d, %v)", got, version, err)
	}

	rawKey := env.FullKey(platformredis.ScopeIntegrations, mcpelicitation.Key("elc_1"))
	ttl, err := env.Raw.TTL(ctx, rawKey).Result()
	if err != nil || ttl <= 0 || ttl > 2*time.Minute {
		t.Fatalf("stored key TTL = %v, err = %v", ttl, err)
	}

	updated := []byte(`{"pending":{"status":"resolving"}}`)
	nextVersion, err := store.Update(ctx, "elc_1", 1, updated)
	if err != nil || nextVersion != 2 {
		t.Fatalf("Update = (%d, %v)", nextVersion, err)
	}
	if _, err := store.Update(ctx, "elc_1", 1, []byte(`{}`)); !errors.Is(err, mcpelicitation.ErrConflict) {
		t.Fatalf("stale Update err = %v, want ErrConflict", err)
	}
	got, version, err = store.Get(ctx, "elc_1")
	if err != nil || string(got) != string(updated) || version != 2 {
		t.Fatalf("Get after update = (%q, %d, %v)", got, version, err)
	}

	if _, _, err := store.Get(ctx, "missing"); !errors.Is(err, mcpelicitation.ErrNotFound) {
		t.Fatalf("Get missing err = %v", err)
	}
	if _, err := store.Update(ctx, "missing", 1, []byte(`{}`)); !errors.Is(err, mcpelicitation.ErrNotFound) {
		t.Fatalf("Update missing err = %v", err)
	}
	if err := store.Delete(ctx, "elc_1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := store.Delete(ctx, "elc_1"); !errors.Is(err, mcpelicitation.ErrNotFound) {
		t.Fatalf("repeat Delete err = %v", err)
	}
}

func TestStoreUnavailableAndCorruptEnvelope(t *testing.T) {
	ctx := context.Background()
	disabled := mcpelicitation.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if err := disabled.Create(ctx, "id", []byte(`{}`)); !errors.Is(err, mcpelicitation.ErrUnavailable) {
		t.Fatalf("disabled Create err = %v", err)
	}
	if _, _, err := disabled.Get(ctx, "id"); !errors.Is(err, mcpelicitation.ErrUnavailable) {
		t.Fatalf("disabled Get err = %v", err)
	}

	env := redistest.NewEnv(t)
	store := mcpelicitation.New(env.Manager)
	rawKey := env.FullKey(platformredis.ScopeIntegrations, mcpelicitation.Key("corrupt"))
	if err := env.Raw.Set(ctx, rawKey, "not-json", time.Minute).Err(); err != nil {
		t.Fatalf("seed corrupt key: %v", err)
	}
	if _, _, err := store.Get(ctx, "corrupt"); !errors.Is(err, mcpelicitation.ErrInvalid) {
		t.Fatalf("corrupt Get err = %v", err)
	}
	if _, err := store.Update(ctx, "corrupt", 1, []byte(`{}`)); !errors.Is(err, mcpelicitation.ErrInvalid) {
		t.Fatalf("corrupt Update err = %v", err)
	}
}
