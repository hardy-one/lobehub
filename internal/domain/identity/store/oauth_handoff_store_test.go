package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestOAuthHandoffStoreCreateConsumeAndCleanup(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	current := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	handoffs := store.NewOAuthHandoffStore(testDB, store.OAuthHandoffStoreOptions{
		Clock: func() time.Time { return current },
	})
	payload := map[string]any{"code": "auth-code", "state": "state-value"}

	created, err := handoffs.Create(ctx, "handoff-1", "desktop", payload)
	if err != nil || created == nil || created.Record == nil {
		t.Fatalf("Create = %+v, %v", created, err)
	}
	if !created.Created || created.Record.ID != "handoff-1" || created.Record.Client != "desktop" ||
		created.Record.Payload["code"] != "auth-code" || !created.Record.CreatedAt.Equal(current) {
		t.Fatalf("created handoff = %+v", created)
	}

	// Re-creating the same pair is idempotent and preserves the first payload.
	again, err := handoffs.Create(ctx, "handoff-1", "desktop", map[string]any{"code": "replacement"})
	if err != nil || again == nil || again.Created {
		t.Fatalf("idempotent Create = %+v, %v", again, err)
	}
	var storedPayload string
	if err := testDB.QueryRowContext(ctx,
		`SELECT payload::text FROM oauth_handoffs WHERE id = 'handoff-1'`).Scan(&storedPayload); err != nil {
		t.Fatalf("query handoff payload: %v", err)
	}
	if storedPayload != `{"code": "auth-code", "state": "state-value"}` {
		t.Fatalf("stored payload changed on idempotent create: %s", storedPayload)
	}

	// Reusing the id for another client is a conflict.
	if _, err := handoffs.Create(ctx, "handoff-1", "browser-extension", payload); !errors.Is(err, store.ErrOAuthHandoffIDTaken) {
		t.Fatalf("different-client Create err = %v", err)
	}
	if exists, err := handoffs.Exists(ctx, "handoff-1", "desktop"); err != nil || !exists {
		t.Fatalf("Exists desktop = %v, %v", exists, err)
	}
	if exists, err := handoffs.Exists(ctx, "handoff-1", "browser-extension"); err != nil || exists {
		t.Fatalf("Exists wrong client = %v, %v", exists, err)
	}

	// Wrong client cannot consume the record.
	if rec, err := handoffs.FetchAndConsume(ctx, "handoff-1", "browser-extension"); err != nil || rec != nil {
		t.Fatalf("wrong-client FetchAndConsume = %+v, %v", rec, err)
	}
	if exists, err := handoffs.Exists(ctx, "handoff-1", "desktop"); err != nil || !exists {
		t.Fatalf("record disappeared after wrong-client fetch: %v, %v", exists, err)
	}

	// First valid fetch consumes the row and returns the payload once.
	consumed, err := handoffs.FetchAndConsume(ctx, "handoff-1", "desktop")
	if err != nil || consumed == nil || consumed.Payload["code"] != "auth-code" ||
		consumed.Payload["state"] != "state-value" {
		t.Fatalf("FetchAndConsume = %+v, %v", consumed, err)
	}
	if rec, err := handoffs.FetchAndConsume(ctx, "handoff-1", "desktop"); err != nil || rec != nil {
		t.Fatalf("second FetchAndConsume = %+v, %v", rec, err)
	}

	// Boundary behavior: fetch requires created_at > now-5m while cleanup
	// deletes rows strictly older than the cutoff.
	base := current
	createAt := func(id string, at time.Time) {
		t.Helper()
		current = at
		if _, err := handoffs.Create(ctx, id, "desktop", map[string]any{"id": id}); err != nil {
			t.Fatalf("Create %s at %v: %v", id, at, err)
		}
	}
	createAt("expired-old", base)
	createAt("exact-cutoff", base.Add(time.Minute))
	createAt("still-valid", base.Add(4*time.Minute))
	current = base.Add(6 * time.Minute)

	if exists, err := handoffs.Exists(ctx, "exact-cutoff", "desktop"); err != nil || exists {
		t.Fatalf("Exists at exact cutoff = %v, %v", exists, err)
	}
	if rec, err := handoffs.FetchAndConsume(ctx, "exact-cutoff", "desktop"); err != nil || rec != nil {
		t.Fatalf("Fetch at exact cutoff = %+v, %v", rec, err)
	}
	valid, err := handoffs.FetchAndConsume(ctx, "still-valid", "desktop")
	if err != nil || valid == nil || valid.ID != "still-valid" {
		t.Fatalf("Fetch still-valid = %+v, %v", valid, err)
	}
	deleted, err := handoffs.CleanupExpired(ctx)
	if err != nil {
		t.Fatalf("CleanupExpired: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("CleanupExpired deleted %d, want 1 (only strictly-old row)", deleted)
	}
	if exists, err := handoffs.Exists(ctx, "expired-old", "desktop"); err != nil || exists {
		t.Fatalf("expired-old Exists after cleanup = %v, %v", exists, err)
	}
	var exactCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM oauth_handoffs WHERE id = 'exact-cutoff'`).Scan(&exactCount); err != nil {
		t.Fatalf("count exact-cutoff: %v", err)
	}
	if exactCount != 1 {
		t.Fatalf("exact-cutoff row count = %d, want 1", exactCount)
	}
}
