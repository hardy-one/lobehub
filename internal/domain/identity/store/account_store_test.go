package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestAccountStoreLifecyclePaginationAndIsolation(t *testing.T) {
	resetAuthTables(t)
	ctx := authTestContext(t)
	execSQL(t, `INSERT INTO users (id) VALUES ('user_1'), ('user_2')`)

	current := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	accounts := store.NewAccountStore(testDB, store.AuthStoreOptions{UserID: "user_1", Clock: clock})

	accessExpires := current.Add(time.Hour)
	refreshExpires := current.Add(24 * time.Hour)
	created1, err := accounts.Create(ctx, store.CreateUserAccountParams{
		ID:                    "acct_1",
		AccountID:             "provider-account-1",
		ProviderID:            "github",
		Scope:                 stringPtr("read:user"),
		AccessToken:           stringPtr("access-secret-1"),
		RefreshToken:          stringPtr("refresh-secret-1"),
		IDToken:               stringPtr("id-token-1"),
		PasswordHash:          stringPtr("hash-1"),
		AccessTokenExpiresAt:  timePtr(accessExpires),
		RefreshTokenExpiresAt: timePtr(refreshExpires),
	})
	if err != nil {
		t.Fatalf("Create account 1: %v", err)
	}
	if created1.ID != "acct_1" || created1.UserID != "user_1" || created1.AccountID != "provider-account-1" ||
		created1.ProviderID != "github" || created1.Scope == nil || *created1.Scope != "read:user" {
		t.Fatalf("created1 metadata = %+v", created1)
	}
	if !created1.HasAccessToken || !created1.HasRefreshToken || !created1.HasIDToken || !created1.HasPasswordHash {
		t.Fatalf("created1 presence flags = %+v", created1)
	}
	if created1.AccessTokenExpiresAt == nil || !created1.AccessTokenExpiresAt.Equal(accessExpires) ||
		created1.RefreshTokenExpiresAt == nil || !created1.RefreshTokenExpiresAt.Equal(refreshExpires) ||
		!created1.CreatedAt.Equal(current) || !created1.UpdatedAt.Equal(current) {
		t.Fatalf("created1 timestamps = %+v", created1)
	}
	var storedAccess, storedRefresh, storedIDToken, storedPasswordHash, storedAccountID, storedProviderID string
	if err := testDB.QueryRowContext(ctx, `SELECT account_id, provider_id, access_token,
		refresh_token, id_token, password FROM accounts WHERE id = 'acct_1'`).
		Scan(&storedAccountID, &storedProviderID, &storedAccess, &storedRefresh, &storedIDToken, &storedPasswordHash); err != nil {
		t.Fatalf("query raw account row: %v", err)
	}
	if storedAccountID != "provider-account-1" || storedProviderID != "github" ||
		storedAccess != "access-secret-1" || storedRefresh != "refresh-secret-1" ||
		storedIDToken != "id-token-1" || storedPasswordHash != "hash-1" {
		t.Fatal("raw account columns mismatch")
	}

	current = current.Add(time.Minute)
	created2, err := accounts.Create(ctx, store.CreateUserAccountParams{
		AccountID:  "provider-account-2",
		ProviderID: "google",
	})
	if err != nil {
		t.Fatalf("Create account 2: %v", err)
	}
	if len(created2.ID) != 12 || created2.Scope != nil ||
		created2.HasAccessToken || created2.HasRefreshToken || created2.HasIDToken || created2.HasPasswordHash {
		t.Fatalf("created2 = %+v", created2)
	}

	current = current.Add(time.Minute)
	created3, err := accounts.Create(ctx, store.CreateUserAccountParams{
		ID:         "acct_3",
		AccountID:  "provider-account-3",
		ProviderID: "apple",
		Scope:      stringPtr(""),
	})
	if err != nil {
		t.Fatalf("Create account 3: %v", err)
	}
	if created3.Scope == nil || *created3.Scope != "" {
		t.Fatalf("empty non-null scope lost: %#v", created3.Scope)
	}

	// List order and pagination.
	list, err := accounts.List(ctx, store.AuthPageOptions{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 || list[0].ID != "acct_1" || list[1].ID != created2.ID || list[2].ID != "acct_3" {
		t.Fatalf("List order = %+v", list)
	}
	page, err := accounts.List(ctx, store.AuthPageOptions{Limit: 1, Offset: 1})
	if err != nil || len(page) != 1 || page[0].ID != created2.ID {
		t.Fatalf("List page = %+v, %v", page, err)
	}
	for _, invalid := range []store.AuthPageOptions{{Offset: -1}, {Limit: -1}, {Limit: store.AuthMaxPageSize + 1}} {
		if _, err := accounts.List(ctx, invalid); !errors.Is(err, store.ErrAuthInvalidArgument) {
			t.Fatalf("List invalid %+v err = %v", invalid, err)
		}
	}

	// Get + update (set/clear tri-state).
	found, err := accounts.Get(ctx, "acct_1")
	if err != nil || found == nil || found.ProviderID != "github" {
		t.Fatalf("Get acct_1 = %+v, %v", found, err)
	}
	if missing, err := accounts.Get(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("Get missing = %+v, %v", missing, err)
	}
	current = current.Add(time.Minute)
	updated, err := accounts.Update(ctx, "acct_1", store.UpdateUserAccountParams{
		Scope:                store.SetOptional(stringPtr("write")),
		AccessToken:          store.SetOptional[*string](nil),
		RefreshToken:         store.SetOptional(stringPtr("refresh-rotated")),
		PasswordHash:         store.SetOptional[*string](nil),
		AccessTokenExpiresAt: store.SetOptional[*time.Time](nil),
	})
	if err != nil {
		t.Fatalf("Update acct_1: %v", err)
	}
	if updated.Scope == nil || *updated.Scope != "write" ||
		updated.HasAccessToken || !updated.HasRefreshToken || updated.HasPasswordHash ||
		updated.AccessTokenExpiresAt != nil ||
		updated.RefreshTokenExpiresAt == nil || !updated.RefreshTokenExpiresAt.Equal(refreshExpires) ||
		!updated.CreatedAt.Equal(current.Add(-3*time.Minute)) || !updated.UpdatedAt.Equal(current) {
		t.Fatalf("updated = %+v", updated)
	}
	var accessNull, passwordNull bool
	var rotatedRefresh string
	if err := testDB.QueryRowContext(ctx, `SELECT access_token IS NULL, password IS NULL, refresh_token
		FROM accounts WHERE id = 'acct_1'`).Scan(&accessNull, &passwordNull, &rotatedRefresh); err != nil {
		t.Fatalf("query updated raw row: %v", err)
	}
	if !accessNull || !passwordNull || rotatedRefresh != "refresh-rotated" {
		t.Fatalf("updated raw columns = null:%v/%v refresh:%q", accessNull, passwordNull, rotatedRefresh)
	}
	if _, err := accounts.Update(ctx, "acct_1", store.UpdateUserAccountParams{}); !errors.Is(err, store.ErrAuthEmptyUpdate) {
		t.Fatalf("empty update err = %v", err)
	}
	if rec, err := accounts.Update(ctx, "missing", store.UpdateUserAccountParams{Scope: store.SetOptional(stringPtr("x"))}); err != nil || rec != nil {
		t.Fatalf("Update missing = %+v, %v", rec, err)
	}

	// Duplicate id conflict.
	_, err = accounts.Create(ctx, store.CreateUserAccountParams{ID: "acct_3", AccountID: "dup", ProviderID: "dup"})
	if !errors.Is(err, store.ErrAuthAccountIDTaken) {
		t.Fatalf("duplicate account id err = %v", err)
	}
	if strings.Contains(err.Error(), "dup") || strings.Contains(err.Error(), "INSERT INTO") {
		t.Fatalf("conflict error leaked SQL or values: %v", err)
	}

	// Cross-user isolation.
	other := store.NewAccountStore(testDB, store.AuthStoreOptions{UserID: "user_2", Clock: clock})
	if rows, err := other.List(ctx, store.AuthPageOptions{}); err != nil || len(rows) != 0 {
		t.Fatalf("other List = %+v, %v", rows, err)
	}
	if rec, err := other.Get(ctx, "acct_1"); err != nil || rec != nil {
		t.Fatalf("other Get = %+v, %v", rec, err)
	}
	if rec, err := other.Update(ctx, "acct_1", store.UpdateUserAccountParams{Scope: store.SetOptional(stringPtr("hijack"))}); err != nil || rec != nil {
		t.Fatalf("other Update = %+v, %v", rec, err)
	}
	if deleted, err := other.Delete(ctx, "acct_1"); err != nil || deleted {
		t.Fatalf("other Delete = %v, %v", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM accounts WHERE id = 'acct_1'`); count != 1 {
		t.Fatalf("cross-user delete removed row, count=%d", count)
	}

	if deleted, err := accounts.Delete(ctx, "acct_1"); err != nil || !deleted {
		t.Fatalf("Delete acct_1 = %v, %v", deleted, err)
	}
	if deleted, err := accounts.Delete(ctx, "acct_1"); err != nil || deleted {
		t.Fatalf("Delete acct_1 again = %v, %v", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM accounts WHERE id = 'acct_1'`); count != 0 {
		t.Fatalf("acct_1 still present")
	}

	// Missing user FK violation maps to reference sentinel.
	ghost := store.NewAccountStore(testDB, store.AuthStoreOptions{UserID: "ghost_user", Clock: clock})
	if _, err := ghost.Create(ctx, store.CreateUserAccountParams{AccountID: "a", ProviderID: "p"}); !errors.Is(err, store.ErrAuthReferenceViolation) {
		t.Fatalf("missing user account create err = %v", err)
	}

	// Nil DB.
	nilStore := store.NewAccountStore(nil, store.AuthStoreOptions{UserID: "user_1"})
	for name, call := range map[string]func() error{
		"List": func() error { _, err := nilStore.List(ctx, store.AuthPageOptions{}); return err },
		"Get":  func() error { _, err := nilStore.Get(ctx, "x"); return err },
		"Create": func() error {
			_, err := nilStore.Create(ctx, store.CreateUserAccountParams{AccountID: "a", ProviderID: "p"})
			return err
		},
		"Update": func() error {
			_, err := nilStore.Update(ctx, "x", store.UpdateUserAccountParams{Scope: store.SetOptional(stringPtr("s"))})
			return err
		},
		"Delete": func() error { _, err := nilStore.Delete(ctx, "x"); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s nil DB err = %v", name, err)
		}
	}
}
