package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestVerificationStoreLifecycleOwnerFilterAndConsume(t *testing.T) {
	resetAuthTables(t)
	ctx := authTestContext(t)
	current := time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	verifications := store.NewVerificationStore(testDB, store.AuthStoreOptions{Clock: clock})

	created1, err := verifications.Create(ctx, store.CreateVerificationParams{
		ID:         "ver_1",
		Identifier: "reset-password:tok1",
		Value:      "user_1",
		ExpiresAt:  current.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("Create verification 1: %v", err)
	}
	if created1.ID != "ver_1" || created1.Value != "user_1" ||
		!created1.CreatedAt.Equal(current) || !created1.UpdatedAt.Equal(current) ||
		!created1.ExpiresAt.Equal(current.Add(5*time.Minute)) {
		t.Fatalf("created1 = %+v", created1)
	}

	current = current.Add(time.Minute)
	created2, err := verifications.Create(ctx, store.CreateVerificationParams{
		Identifier: "reset-password:tok1",
		Value:      "user_1",
		ExpiresAt:  current.Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatalf("Create verification 2: %v", err)
	}
	if len(created2.ID) != 12 {
		t.Fatalf("generated verification id = %q", created2.ID)
	}

	current = current.Add(time.Minute)
	// Other-user rows: email-OTP identifier and magic-link JSON email.
	if _, err := verifications.Create(ctx, store.CreateVerificationParams{
		ID:         "ver_other",
		Identifier: "sign-in-otp-bob@example.com",
		Value:      "hashed-otp:0",
		ExpiresAt:  current.Add(time.Minute),
	}); err != nil {
		t.Fatalf("Create other verification: %v", err)
	}
	current = current.Add(time.Minute)
	if _, err := verifications.Create(ctx, store.CreateVerificationParams{
		ID:         "ver_magic",
		Identifier: "magic-link-token",
		Value:      `{"email":"alice@example.com","name":"Alice"}`,
		ExpiresAt:  current.Add(time.Minute),
	}); err != nil {
		t.Fatalf("Create magic verification: %v", err)
	}

	// Get by id / latest by identifier.
	byID, err := verifications.GetByID(ctx, "ver_1")
	if err != nil || byID == nil || byID.Value != "user_1" {
		t.Fatalf("GetByID = %+v, %v", byID, err)
	}
	if missing, err := verifications.GetByID(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("GetByID missing = %+v, %v", missing, err)
	}
	latest, err := verifications.FindByIdentifier(ctx, "reset-password:tok1")
	if err != nil || latest == nil || latest.ID != created2.ID {
		t.Fatalf("FindByIdentifier = %+v, %v", latest, err)
	}
	if none, err := verifications.FindByIdentifier(ctx, "unknown"); err != nil || none != nil {
		t.Fatalf("FindByIdentifier unknown = %+v, %v", none, err)
	}

	// List order, identifier filter, owner filter and pagination.
	all, err := verifications.List(ctx, store.ListVerificationsOptions{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 4 || all[0].ID != "ver_magic" || all[1].ID != "ver_other" ||
		all[2].ID != created2.ID || all[3].ID != "ver_1" {
		t.Fatalf("List order = %+v", all)
	}
	filtered, err := verifications.List(ctx, store.ListVerificationsOptions{Identifier: "reset-password:tok1"})
	if err != nil || len(filtered) != 2 || filtered[0].ID != created2.ID {
		t.Fatalf("List identifier = %+v, %v", filtered, err)
	}
	owned, err := verifications.List(ctx, store.ListVerificationsOptions{
		OwnerUserID: "user_1", OwnerEmail: "alice@example.com",
	})
	if err != nil || len(owned) != 3 {
		t.Fatalf("List owned = %+v, %v", owned, err)
	}
	for _, row := range owned {
		if row.ID == "ver_other" {
			t.Fatalf("owned list leaked other user's verification: %+v", row)
		}
	}
	paged, err := verifications.List(ctx, store.ListVerificationsOptions{Page: store.AuthPageOptions{Limit: 1, Offset: 1}})
	if err != nil || len(paged) != 1 || paged[0].ID != "ver_other" {
		t.Fatalf("List paged = %+v, %v", paged, err)
	}
	for _, invalid := range []store.AuthPageOptions{{Offset: -1}, {Limit: -1}, {Limit: store.AuthMaxPageSize + 1}} {
		if _, err := verifications.List(ctx, store.ListVerificationsOptions{Page: invalid}); !errors.Is(err, store.ErrAuthInvalidArgument) {
			t.Fatalf("List invalid %+v err = %v", invalid, err)
		}
	}

	// Update.
	current = current.Add(time.Minute)
	updated, err := verifications.Update(ctx, "ver_1", store.UpdateVerificationParams{
		Identifier: stringPtr("reset-password:tok1-updated"),
		Value:      stringPtr("user_1"),
		ExpiresAt:  timePtr(current.Add(30 * time.Minute)),
	})
	if err != nil || updated == nil || updated.Identifier != "reset-password:tok1-updated" ||
		!updated.UpdatedAt.Equal(current) || !updated.CreatedAt.Equal(current.Add(-4*time.Minute)) {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	if _, err := verifications.Update(ctx, "ver_1", store.UpdateVerificationParams{}); !errors.Is(err, store.ErrAuthEmptyUpdate) {
		t.Fatalf("empty update err = %v", err)
	}
	if rec, err := verifications.Update(ctx, "missing", store.UpdateVerificationParams{Value: stringPtr("x")}); err != nil || rec != nil {
		t.Fatalf("Update missing = %+v, %v", rec, err)
	}

	// Consume guard reject leaves rows intact.
	if rec, err := verifications.Consume(ctx, "reset-password:tok1", func(id, value string) bool {
		return value == "someone_else"
	}); err != nil || rec != nil {
		t.Fatalf("Consume guarded = %+v, %v", rec, err)
	}
	if count := countRows(t, `SELECT count(*) FROM verifications WHERE identifier = 'reset-password:tok1'`); count != 1 {
		t.Fatalf("guarded Consume deleted rows, count=%d", count)
	}

	// Consume success deletes all rows for the identifier.
	consumed, err := verifications.Consume(ctx, "reset-password:tok1", func(id, value string) bool {
		return value == "user_1"
	})
	if err != nil || consumed == nil || consumed.ID != created2.ID {
		t.Fatalf("Consume = %+v, %v", consumed, err)
	}
	if count := countRows(t, `SELECT count(*) FROM verifications WHERE identifier = 'reset-password:tok1'`); count != 0 {
		t.Fatalf("Consume left rows behind, count=%d", count)
	}
	if again, err := verifications.Consume(ctx, "reset-password:tok1", nil); err != nil || again != nil {
		t.Fatalf("second Consume = %+v, %v", again, err)
	}

	// Expired consume deletes the row and reports nil.
	if _, err := verifications.Create(ctx, store.CreateVerificationParams{
		ID: "ver_expired", Identifier: "expired-id", Value: "user_1", ExpiresAt: current.Add(-time.Second),
	}); err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	if expired, err := verifications.Consume(ctx, "expired-id", nil); err != nil || expired != nil {
		t.Fatalf("Consume expired = %+v, %v", expired, err)
	}
	if count := countRows(t, `SELECT count(*) FROM verifications WHERE id = 'ver_expired'`); count != 0 {
		t.Fatalf("expired consume did not delete row")
	}

	// Duplicate id conflict and safe error text.
	_, err = verifications.Create(ctx, store.CreateVerificationParams{
		ID: "ver_magic", Identifier: "dup", Value: "dup-secret-value", ExpiresAt: current.Add(time.Minute),
	})
	if !errors.Is(err, store.ErrAuthVerificationIDTaken) {
		t.Fatalf("duplicate verification id err = %v", err)
	}
	if strings.Contains(err.Error(), "dup-secret-value") || strings.Contains(err.Error(), "INSERT") {
		t.Fatalf("conflict error leaked value/SQL: %v", err)
	}

	// Delete by id / identifier / expired.
	if deleted, err := verifications.DeleteByID(ctx, "ver_magic"); err != nil || !deleted {
		t.Fatalf("DeleteByID = %v, %v", deleted, err)
	}
	if deleted, err := verifications.DeleteByID(ctx, "ver_magic"); err != nil || deleted {
		t.Fatalf("DeleteByID again = %v, %v", deleted, err)
	}
	byIdentifier, err := verifications.DeleteByIdentifier(ctx, "sign-in-otp-bob@example.com")
	if err != nil || byIdentifier != 1 {
		t.Fatalf("DeleteByIdentifier = %d, %v", byIdentifier, err)
	}
	if _, err := verifications.Create(ctx, store.CreateVerificationParams{
		ID: "ver_purge_expired", Identifier: "purge-expired", Value: "v", ExpiresAt: current.Add(-time.Second),
	}); err != nil {
		t.Fatalf("Create purge expired: %v", err)
	}
	if _, err := verifications.Create(ctx, store.CreateVerificationParams{
		ID: "ver_purge_active", Identifier: "purge-active", Value: "v", ExpiresAt: current.Add(time.Second),
	}); err != nil {
		t.Fatalf("Create purge active: %v", err)
	}
	purged, err := verifications.DeleteExpired(ctx)
	if err != nil || purged != 1 {
		t.Fatalf("DeleteExpired = %d, %v; want 1", purged, err)
	}
	if count := countRows(t, `SELECT count(*) FROM verifications WHERE id = 'ver_purge_active'`); count != 1 {
		t.Fatalf("DeleteExpired removed active row")
	}

	// Nil DB.
	nilStore := store.NewVerificationStore(nil, store.AuthStoreOptions{})
	for name, call := range map[string]func() error{
		"List":             func() error { _, err := nilStore.List(ctx, store.ListVerificationsOptions{}); return err },
		"GetByID":          func() error { _, err := nilStore.GetByID(ctx, "x"); return err },
		"FindByIdentifier": func() error { _, err := nilStore.FindByIdentifier(ctx, "x"); return err },
		"Create":           func() error { _, err := nilStore.Create(ctx, store.CreateVerificationParams{}); return err },
		"Update": func() error {
			_, err := nilStore.Update(ctx, "x", store.UpdateVerificationParams{Value: stringPtr("v")})
			return err
		},
		"DeleteByID":         func() error { _, err := nilStore.DeleteByID(ctx, "x"); return err },
		"DeleteByIdentifier": func() error { _, err := nilStore.DeleteByIdentifier(ctx, "x"); return err },
		"DeleteExpired":      func() error { _, err := nilStore.DeleteExpired(ctx); return err },
		"Consume":            func() error { _, err := nilStore.Consume(ctx, "x", nil); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s nil DB err = %v", name, err)
		}
	}
}
