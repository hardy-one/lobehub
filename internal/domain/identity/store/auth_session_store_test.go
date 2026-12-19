package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestAuthSessionStoreLifecyclePaginationAndIsolation(t *testing.T) {
	resetAuthTables(t)
	ctx := authTestContext(t)
	execSQL(t, `INSERT INTO users (id) VALUES ('user_1'), ('user_2')`)

	current := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	sessions := store.NewAuthSessionStore(testDB, store.AuthStoreOptions{UserID: "user_1", Clock: clock})

	firstExpiry := current.Add(2 * time.Hour)
	created1, err := sessions.Create(ctx, store.CreateAuthSessionParams{
		ID:             "sess_1",
		Token:          "session-token-1",
		ExpiresAt:      firstExpiry,
		IPAddress:      stringPtr("127.0.0.1"),
		UserAgent:      stringPtr("test-agent"),
		ImpersonatedBy: stringPtr("admin_1"),
	})
	if err != nil {
		t.Fatalf("Create session 1: %v", err)
	}
	if created1.ID != "sess_1" || created1.UserID != "user_1" || !created1.ExpiresAt.Equal(firstExpiry) ||
		!created1.CreatedAt.Equal(current) || !created1.UpdatedAt.Equal(current) ||
		created1.IPAddress == nil || *created1.IPAddress != "127.0.0.1" ||
		created1.UserAgent == nil || *created1.UserAgent != "test-agent" ||
		created1.ImpersonatedBy == nil || *created1.ImpersonatedBy != "admin_1" {
		t.Fatalf("created1 = %+v", created1)
	}
	var storedToken string
	if err := testDB.QueryRowContext(ctx, `SELECT token FROM auth_sessions WHERE id = 'sess_1'`).Scan(&storedToken); err != nil {
		t.Fatalf("query raw token: %v", err)
	}
	if storedToken != "session-token-1" {
		t.Fatalf("stored token = %q", storedToken)
	}

	current = current.Add(time.Minute)
	created2, err := sessions.Create(ctx, store.CreateAuthSessionParams{
		Token:     "session-token-2",
		ExpiresAt: current.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("Create session 2: %v", err)
	}
	if len(created2.ID) != 12 || created2.IPAddress != nil {
		t.Fatalf("created2 = %+v", created2)
	}

	current = current.Add(time.Minute)
	created3, err := sessions.Create(ctx, store.CreateAuthSessionParams{
		ID:        "sess_3",
		Token:     "session-token-3",
		ExpiresAt: current.Add(-time.Second),
	})
	if err != nil {
		t.Fatalf("Create session 3: %v", err)
	}
	if created3.ExpiresAt.After(current) {
		t.Fatalf("expired session unexpectedly active: %+v", created3)
	}

	// List order and pagination.
	list, err := sessions.List(ctx, store.AuthPageOptions{})
	if err != nil {
		t.Fatalf("List sessions: %v", err)
	}
	if len(list) != 3 || list[0].ID != "sess_3" || list[1].ID != created2.ID || list[2].ID != "sess_1" {
		t.Fatalf("List order = %+v", list)
	}
	page, err := sessions.List(ctx, store.AuthPageOptions{Limit: 1, Offset: 1})
	if err != nil || len(page) != 1 || page[0].ID != created2.ID {
		t.Fatalf("List page = %+v, %v", page, err)
	}
	for _, invalid := range []store.AuthPageOptions{{Offset: -1}, {Limit: -1}, {Limit: store.AuthMaxPageSize + 1}} {
		if _, err := sessions.List(ctx, invalid); !errors.Is(err, store.ErrAuthInvalidArgument) {
			t.Fatalf("List invalid %+v err = %v", invalid, err)
		}
	}

	// Get and update.
	found, err := sessions.Get(ctx, "sess_1")
	if err != nil || found == nil || found.ID != "sess_1" {
		t.Fatalf("Get sess_1 = %+v, %v", found, err)
	}
	if missing, err := sessions.Get(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("Get missing = %+v, %v", missing, err)
	}
	current = current.Add(time.Minute)
	updated, err := sessions.Update(ctx, "sess_1", store.UpdateAuthSessionParams{
		Token:          stringPtr("session-token-1-rotated"),
		ExpiresAt:      timePtr(current.Add(3 * time.Hour)),
		IPAddress:      store.SetOptional[*string](nil),
		UserAgent:      store.SetOptional(stringPtr("new-agent")),
		ImpersonatedBy: store.SetOptional[*string](nil),
	})
	if err != nil {
		t.Fatalf("Update sess_1: %v", err)
	}
	if updated.IPAddress != nil || updated.ImpersonatedBy != nil ||
		updated.UserAgent == nil || *updated.UserAgent != "new-agent" ||
		updated.ExpiresAt.Before(current) || !updated.UpdatedAt.Equal(current) ||
		!updated.CreatedAt.Equal(current.Add(-3*time.Minute)) {
		t.Fatalf("updated session = %+v", updated)
	}
	if _, err := sessions.Update(ctx, "sess_1", store.UpdateAuthSessionParams{}); !errors.Is(err, store.ErrAuthEmptyUpdate) {
		t.Fatalf("empty session update err = %v", err)
	}
	if _, err := sessions.Update(ctx, "sess_1", store.UpdateAuthSessionParams{Token: stringPtr("  ")}); !errors.Is(err, store.ErrAuthInvalidArgument) {
		t.Fatalf("blank token update err = %v", err)
	}
	if rec, err := sessions.Update(ctx, "missing", store.UpdateAuthSessionParams{Token: stringPtr("tok")}); err != nil || rec != nil {
		t.Fatalf("Update missing = %+v, %v", rec, err)
	}

	// FindByToken joins user ban state and never filters expiry.
	lookup, err := sessions.FindByToken(ctx, "session-token-1-rotated")
	if err != nil || lookup == nil || lookup.Session.ID != "sess_1" || !lookup.UserExists ||
		lookup.UserBanned == nil || *lookup.UserBanned || lookup.UserBanExpiresAt != nil {
		t.Fatalf("FindByToken = %+v, %v", lookup, err)
	}
	if old, err := sessions.FindByToken(ctx, "session-token-1"); err != nil || old != nil {
		t.Fatalf("FindByToken old = %+v, %v", old, err)
	}
	if empty, err := sessions.FindByToken(ctx, ""); err != nil || empty != nil {
		t.Fatalf("FindByToken empty = %+v, %v", empty, err)
	}
	banExpires := current.Add(24 * time.Hour)
	execSQL(t, `UPDATE users SET banned = true, ban_expires = $1 WHERE id = 'user_2'`, banExpires)
	otherSessions := store.NewAuthSessionStore(testDB, store.AuthStoreOptions{UserID: "user_2", Clock: clock})
	if _, err := otherSessions.Create(ctx, store.CreateAuthSessionParams{
		ID: "sess_u2", Token: "session-token-u2", ExpiresAt: current.Add(time.Hour),
	}); err != nil {
		t.Fatalf("Create user_2 session: %v", err)
	}
	bannedLookup, err := sessions.FindByToken(ctx, "session-token-u2")
	if err != nil || bannedLookup == nil || !bannedLookup.UserExists ||
		bannedLookup.UserBanned == nil || !*bannedLookup.UserBanned ||
		bannedLookup.UserBanExpiresAt == nil || !bannedLookup.UserBanExpiresAt.Equal(banExpires) {
		t.Fatalf("banned FindByToken = %+v, %v", bannedLookup, err)
	}

	// Unique token/id conflicts.
	if _, err := otherSessions.Create(ctx, store.CreateAuthSessionParams{
		Token: "session-token-1-rotated", ExpiresAt: current.Add(time.Hour),
	}); !errors.Is(err, store.ErrAuthAuthSessionTokenTaken) {
		t.Fatalf("token conflict err = %v", err)
	} else if strings.Contains(err.Error(), "session-token-1-rotated") || strings.Contains(err.Error(), "INSERT") {
		t.Fatalf("token conflict leaked values/SQL: %v", err)
	}
	if _, err := sessions.Create(ctx, store.CreateAuthSessionParams{
		ID: "sess_1", Token: "fresh-token", ExpiresAt: current.Add(time.Hour),
	}); !errors.Is(err, store.ErrAuthAuthSessionIDTaken) {
		t.Fatalf("session id conflict err = %v", err)
	}

	// Cross-user isolation.
	if rows, err := otherSessions.List(ctx, store.AuthPageOptions{Limit: 10}); err != nil || len(rows) != 1 || rows[0].ID != "sess_u2" {
		t.Fatalf("user_2 List = %+v, %v", rows, err)
	}
	if rec, err := otherSessions.Get(ctx, "sess_1"); err != nil || rec != nil {
		t.Fatalf("cross-user Get = %+v, %v", rec, err)
	}
	if rec, err := otherSessions.Update(ctx, "sess_1", store.UpdateAuthSessionParams{Token: stringPtr("stolen")}); err != nil || rec != nil {
		t.Fatalf("cross-user Update = %+v, %v", rec, err)
	}
	if deleted, err := otherSessions.Delete(ctx, "sess_1"); err != nil || deleted {
		t.Fatalf("cross-user Delete = %v, %v", deleted, err)
	}

	// DeleteExpired is caller-scoped and uses expires_at <= now.
	execSQL(t, `INSERT INTO auth_sessions (id, token, user_id, expires_at, created_at, updated_at)
		VALUES ('exp_u1_now', 'tok-exp-u1-now', 'user_1', $1, $1, $1),
		       ('exp_u2', 'tok-exp-u2', 'user_2', $1, $1, $1)`, current)
	purged, err := sessions.DeleteExpired(ctx)
	if err != nil || purged != 2 {
		t.Fatalf("DeleteExpired = %d, %v; want 2 (expired sess_3 + exp_u1_now)", purged, err)
	}
	if count := countRows(t, `SELECT count(*) FROM auth_sessions WHERE id = 'exp_u2'`); count != 1 {
		t.Fatalf("DeleteExpired removed other user's session")
	}
	if count := countRows(t, `SELECT count(*) FROM auth_sessions WHERE id IN ('sess_3', 'exp_u1_now')`); count != 0 {
		t.Fatalf("expired sessions not removed")
	}

	// Delete and DeleteAll.
	if deleted, err := sessions.Delete(ctx, "sess_1"); err != nil || !deleted {
		t.Fatalf("Delete sess_1 = %v, %v", deleted, err)
	}
	if deleted, err := sessions.Delete(ctx, "sess_1"); err != nil || deleted {
		t.Fatalf("Delete sess_1 again = %v, %v", deleted, err)
	}
	remaining, err := sessions.DeleteAll(ctx)
	if err != nil || remaining != 1 {
		t.Fatalf("DeleteAll = %d, %v; want 1 (sess_2)", remaining, err)
	}
	if count := countRows(t, `SELECT count(*) FROM auth_sessions WHERE user_id = 'user_2'`); count != 2 {
		t.Fatalf("DeleteAll touched other user's sessions, count=%d", count)
	}

	// Nil DB.
	nilStore := store.NewAuthSessionStore(nil, store.AuthStoreOptions{UserID: "user_1"})
	for name, call := range map[string]func() error{
		"List": func() error { _, err := nilStore.List(ctx, store.AuthPageOptions{}); return err },
		"Get":  func() error { _, err := nilStore.Get(ctx, "x"); return err },
		"Create": func() error {
			_, err := nilStore.Create(ctx, store.CreateAuthSessionParams{Token: "t", ExpiresAt: current})
			return err
		},
		"Update": func() error {
			_, err := nilStore.Update(ctx, "x", store.UpdateAuthSessionParams{Token: stringPtr("t")})
			return err
		},
		"Delete":        func() error { _, err := nilStore.Delete(ctx, "x"); return err },
		"DeleteAll":     func() error { _, err := nilStore.DeleteAll(ctx); return err },
		"DeleteExpired": func() error { _, err := nilStore.DeleteExpired(ctx); return err },
		"FindByToken":   func() error { _, err := nilStore.FindByToken(ctx, "t"); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s nil DB err = %v", name, err)
		}
	}
}
