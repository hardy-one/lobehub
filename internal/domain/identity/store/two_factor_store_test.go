package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestTwoFactorStoreLifecycleFlagSyncAndIsolation(t *testing.T) {
	resetAuthTables(t)
	ctx := authTestContext(t)
	execSQL(t, `INSERT INTO users (id) VALUES ('user_1'), ('user_2')`)

	current := time.Date(2026, 12, 20, 7, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	twoFactor := store.NewTwoFactorStore(testDB, store.AuthStoreOptions{UserID: "user_1", Clock: clock})

	initial, err := twoFactor.Get(ctx)
	if err != nil || initial == nil || initial.Configured || initial.Enabled ||
		initial.ID != "" || initial.UserID != "user_1" || initial.HasSecret || initial.HasBackupCodes {
		t.Fatalf("initial Get = %+v, %v", initial, err)
	}
	if missing, err := store.NewTwoFactorStore(testDB, store.AuthStoreOptions{UserID: "ghost", Clock: clock}).Get(ctx); err != nil || missing != nil {
		t.Fatalf("ghost Get = %+v, %v", missing, err)
	}
	if _, err := twoFactor.Set(ctx, store.SetTwoFactorParams{Secret: "  ", BackupCodes: "codes"}); !errors.Is(err, store.ErrAuthInvalidArgument) {
		t.Fatalf("blank secret err = %v", err)
	}
	if _, err := twoFactor.Set(ctx, store.SetTwoFactorParams{Secret: "secret-1", BackupCodes: "  "}); !errors.Is(err, store.ErrAuthInvalidArgument) {
		t.Fatalf("blank backup codes err = %v", err)
	}
	if missing, err := store.NewTwoFactorStore(testDB, store.AuthStoreOptions{UserID: "ghost", Clock: clock}).
		Set(ctx, store.SetTwoFactorParams{Secret: "s", BackupCodes: "c"}); err != nil || missing != nil {
		t.Fatalf("ghost Set = %+v, %v", missing, err)
	}

	current = current.Add(time.Minute)
	set1, err := twoFactor.Set(ctx, store.SetTwoFactorParams{Secret: "secret-1", BackupCodes: "backup-codes-1"})
	if err != nil {
		t.Fatalf("Set 1: %v", err)
	}
	if !set1.Configured || !set1.Enabled || len(set1.ID) != 12 || set1.UserID != "user_1" ||
		!set1.HasSecret || !set1.HasBackupCodes {
		t.Fatalf("set1 = %+v", set1)
	}
	var storedSecret, storedBackupCodes string
	var flagEnabled bool
	var userUpdatedAt time.Time
	if err := testDB.QueryRowContext(ctx, `SELECT secret, backup_codes FROM two_factor WHERE id = $1`, set1.ID).
		Scan(&storedSecret, &storedBackupCodes); err != nil {
		t.Fatalf("query raw two_factor: %v", err)
	}
	if storedSecret != "secret-1" || storedBackupCodes != "backup-codes-1" {
		t.Fatal("raw two_factor values mismatch")
	}
	if err := testDB.QueryRowContext(ctx, `SELECT two_factor_enabled, updated_at FROM users WHERE id = 'user_1'`).
		Scan(&flagEnabled, &userUpdatedAt); err != nil {
		t.Fatalf("query user flag: %v", err)
	}
	if !flagEnabled || !userUpdatedAt.Equal(current) {
		t.Fatalf("user flag = %v updated_at=%v", flagEnabled, userUpdatedAt)
	}

	got, err := twoFactor.Get(ctx)
	if err != nil || got == nil || !got.Configured || !got.Enabled || got.ID != set1.ID ||
		!got.HasSecret || !got.HasBackupCodes {
		t.Fatalf("Get configured = %+v, %v", got, err)
	}

	// Set replaces existing rows (one row per user, new id).
	current = current.Add(time.Minute)
	set2, err := twoFactor.Set(ctx, store.SetTwoFactorParams{Secret: "secret-2", BackupCodes: "backup-codes-2"})
	if err != nil {
		t.Fatalf("Set 2: %v", err)
	}
	if set2.ID == set1.ID || !set2.Configured || !set2.Enabled {
		t.Fatalf("set2 = %+v", set2)
	}
	if count := countRows(t, `SELECT count(*) FROM two_factor WHERE user_id = 'user_1'`); count != 1 {
		t.Fatalf("two_factor rows = %d, want 1", count)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT secret, backup_codes FROM two_factor WHERE user_id = 'user_1'`).
		Scan(&storedSecret, &storedBackupCodes); err != nil {
		t.Fatalf("query replaced two_factor: %v", err)
	}
	if storedSecret != "secret-2" || storedBackupCodes != "backup-codes-2" {
		t.Fatal("replaced two_factor values mismatch")
	}

	// Cross-user isolation.
	other := store.NewTwoFactorStore(testDB, store.AuthStoreOptions{UserID: "user_2", Clock: clock})
	otherState, err := other.Get(ctx)
	if err != nil || otherState == nil || otherState.Configured || otherState.Enabled {
		t.Fatalf("other Get = %+v, %v", otherState, err)
	}
	if deleted, err := other.Delete(ctx); err != nil || deleted != 0 {
		t.Fatalf("other Delete = %d, %v", deleted, err)
	}
	if still, err := twoFactor.Get(ctx); err != nil || still == nil || !still.Configured || !still.Enabled {
		t.Fatalf("user_1 state changed by other Delete: %+v, %v", still, err)
	}

	// Delete clears rows and disables the users flag.
	current = current.Add(time.Minute)
	deleted, err := twoFactor.Delete(ctx)
	if err != nil || deleted != 1 {
		t.Fatalf("Delete = %d, %v; want 1", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM two_factor WHERE user_id = 'user_1'`); count != 0 {
		t.Fatalf("rows after Delete = %d", count)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT two_factor_enabled FROM users WHERE id = 'user_1'`).
		Scan(&flagEnabled); err != nil {
		t.Fatalf("query flag after delete: %v", err)
	}
	if flagEnabled {
		t.Fatal("two_factor_enabled still true after Delete")
	}
	afterDelete, err := twoFactor.Get(ctx)
	if err != nil || afterDelete == nil || afterDelete.Configured || afterDelete.Enabled {
		t.Fatalf("Get after Delete = %+v, %v", afterDelete, err)
	}
	if deletedAgain, err := twoFactor.Delete(ctx); err != nil || deletedAgain != 0 {
		t.Fatalf("Delete again = %d, %v", deletedAgain, err)
	}

	nilStore := store.NewTwoFactorStore(nil, store.AuthStoreOptions{UserID: "user_1"})
	for name, call := range map[string]func() error{
		"Get": func() error { _, err := nilStore.Get(ctx); return err },
		"Set": func() error {
			_, err := nilStore.Set(ctx, store.SetTwoFactorParams{Secret: "s", BackupCodes: "c"})
			return err
		},
		"Delete": func() error { _, err := nilStore.Delete(ctx); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s nil DB err = %v", name, err)
		}
	}
}
