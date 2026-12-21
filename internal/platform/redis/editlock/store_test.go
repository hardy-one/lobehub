package editlock_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/editlock"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestEditLockStoreRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	store := editlock.New(env.Manager, editlock.WithClock(func() time.Time { return now }))

	acquired, err := store.Acquire(ctx, "alice", "document", "doc_1", "tab-a")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if acquired.LockedByOther || acquired.HolderID != "alice" || acquired.OwnerID != "tab-a" ||
		acquired.ExpiresAt == nil || !acquired.ExpiresAt.Equal(now.Add(30*time.Second)) {
		t.Fatalf("acquired = %+v", acquired)
	}
	raw, err := env.Raw.Get(ctx, env.RuntimeFullKey(editlock.Key("document", "doc_1"))).Result()
	if err != nil {
		t.Fatalf("raw lease: %v", err)
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		t.Fatalf("lease json: %v", err)
	}
	if stored["userId"] != "alice" || stored["ownerId"] != "tab-a" {
		t.Fatalf("lease payload = %v", stored)
	}
	ttl, err := env.Raw.TTL(ctx, env.RuntimeFullKey(editlock.Key("document", "doc_1"))).Result()
	if err != nil || ttl <= 25*time.Second || ttl > 30*time.Second {
		t.Fatalf("lease ttl = %v (%v)", ttl, err)
	}

	// Another user sees the active holder without stealing the lease.
	other, err := store.Acquire(ctx, "bob", "document", "doc_1", "bob-tab")
	if err != nil {
		t.Fatalf("Acquire bob: %v", err)
	}
	if !other.LockedByOther || other.HolderID != "alice" || other.OwnerID != "tab-a" {
		t.Fatalf("bob result = %+v", other)
	}

	// Same user refreshes and takes over with the new owner id.
	now = now.Add(5 * time.Second)
	refreshed, err := store.Acquire(ctx, "alice", "document", "doc_1", "tab-b")
	if err != nil || refreshed.LockedByOther || refreshed.OwnerID != "tab-b" ||
		!refreshed.ExpiresAt.Equal(now.Add(30*time.Second)) {
		t.Fatalf("alice refresh = (%+v, %v)", refreshed, err)
	}
	active, err := store.GetActive(ctx, "document", "doc_1")
	if err != nil || active == nil || active.UserID != "alice" || active.OwnerID != "tab-b" ||
		active.ExpiresAt == nil || !active.ExpiresAt.Equal(now.Add(30*time.Second)) {
		t.Fatalf("active = (%+v, %v)", active, err)
	}

	// Foreign or stale owner cannot release; the holder can.
	released, err := store.Release(ctx, "bob", "document", "doc_1", "tab-b")
	if err != nil || released {
		t.Fatalf("bob release = (%v, %v), want false", released, err)
	}
	released, err = store.Release(ctx, "alice", "document", "doc_1", "wrong-owner")
	if err != nil || released {
		t.Fatalf("wrong-owner release = (%v, %v), want false", released, err)
	}
	released, err = store.Release(ctx, "alice", "document", "doc_1", "tab-b")
	if err != nil || !released {
		t.Fatalf("alice release = (%v, %v), want true", released, err)
	}
	if active, err := store.GetActive(ctx, "document", "doc_1"); err != nil || active != nil {
		t.Fatalf("active after release = (%+v, %v)", active, err)
	}
	released, err = store.Release(ctx, "alice", "document", "doc_1", "tab-b")
	if err != nil || released {
		t.Fatalf("idempotent release = (%v, %v)", released, err)
	}

	// Legacy raw user-id payload remains readable and releasable by that user.
	legacyKey := env.RuntimeFullKey(editlock.Key("document", "doc_legacy"))
	if err := env.Raw.Set(ctx, legacyKey, "legacy-user", 30*time.Second).Err(); err != nil {
		t.Fatalf("set legacy lease: %v", err)
	}
	legacy, err := store.GetActive(ctx, "document", "doc_legacy")
	if err != nil || legacy == nil || legacy.UserID != "legacy-user" || legacy.OwnerID != "" || legacy.ExpiresAt != nil {
		t.Fatalf("legacy active = (%+v, %v)", legacy, err)
	}
	if released, err := store.Release(ctx, "legacy-user", "document", "doc_legacy", "ignored"); err != nil || !released {
		t.Fatalf("legacy release = (%v, %v)", released, err)
	}

	// Missing/expired keys read as unlocked.
	if active, err := store.GetActive(ctx, "document", "missing"); err != nil || active != nil {
		t.Fatalf("missing active = (%+v, %v)", active, err)
	}

	// Disabled Redis reports unlocked without error.
	disabled := editlock.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if res, err := disabled.Acquire(ctx, "alice", "document", "doc_x", "tab"); err != nil ||
		res.HolderID != "" || res.LockedByOther {
		t.Fatalf("disabled acquire = (%+v, %v)", res, err)
	}
	if active, err := disabled.GetActive(ctx, "document", "doc_x"); err != nil || active != nil {
		t.Fatalf("disabled get = (%+v, %v)", active, err)
	}
	if released, err := disabled.Release(ctx, "alice", "document", "doc_x", "tab"); err != nil || released {
		t.Fatalf("disabled release = (%v, %v)", released, err)
	}
}
