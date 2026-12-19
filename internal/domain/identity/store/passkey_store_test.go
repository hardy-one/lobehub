package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestPasskeyStoreLifecyclePaginationAndIsolation(t *testing.T) {
	resetAuthTables(t)
	ctx := authTestContext(t)
	execSQL(t, `INSERT INTO users (id) VALUES ('user_1'), ('user_2')`)

	current := time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	passkeys := store.NewPasskeyStore(testDB, store.AuthStoreOptions{UserID: "user_1", Clock: clock})

	if exists, err := passkeys.CredentialExists(ctx, "cred-primary"); err != nil || exists {
		t.Fatalf("CredentialExists before = %v, %v", exists, err)
	}
	created1, err := passkeys.Create(ctx, store.CreatePasskeyParams{
		ID:           "pk_1",
		CredentialID: "cred-primary",
		PublicKey:    "pk-public-key-1",
		Counter:      int32Ptr(0),
		DeviceType:   stringPtr("singleDevice"),
		BackedUp:     flagPtr(true),
		Transports:   stringPtr("usb,nfc"),
		AAGUID:       stringPtr("00000000-0000-0000-0000-000000000001"),
		Name:         stringPtr("YubiKey"),
	})
	if err != nil {
		t.Fatalf("Create passkey 1: %v", err)
	}
	if created1.ID != "pk_1" || created1.UserID != "user_1" || created1.CredentialID != "cred-primary" ||
		created1.PublicKey != "pk-public-key-1" || created1.Counter == nil || *created1.Counter != 0 ||
		created1.DeviceType == nil || *created1.DeviceType != "singleDevice" ||
		created1.BackedUp == nil || !*created1.BackedUp ||
		created1.Transports == nil || *created1.Transports != "usb,nfc" ||
		created1.AAGUID == nil || *created1.AAGUID != "00000000-0000-0000-0000-000000000001" ||
		created1.Name == nil || *created1.Name != "YubiKey" ||
		created1.CreatedAt == nil || !created1.CreatedAt.Equal(current) {
		t.Fatalf("created1 = %+v", created1)
	}
	if exists, err := passkeys.CredentialExists(ctx, "cred-primary"); err != nil || !exists {
		t.Fatalf("CredentialExists after = %v, %v", exists, err)
	}

	current = current.Add(time.Minute)
	created2, err := passkeys.Create(ctx, store.CreatePasskeyParams{
		CredentialID: "cred-second",
		PublicKey:    "pk-public-key-2",
	})
	if err != nil {
		t.Fatalf("Create passkey 2: %v", err)
	}
	if len(created2.ID) != 12 || created2.Counter != nil || created2.BackedUp != nil || created2.Name != nil ||
		created2.CreatedAt == nil || !created2.CreatedAt.Equal(current) {
		t.Fatalf("created2 = %+v", created2)
	}

	list, err := passkeys.List(ctx, store.AuthPageOptions{})
	if err != nil || len(list) != 2 || list[0].ID != "pk_1" || list[1].ID != created2.ID {
		t.Fatalf("List = %+v, %v", list, err)
	}
	page, err := passkeys.List(ctx, store.AuthPageOptions{Limit: 1, Offset: 1})
	if err != nil || len(page) != 1 || page[0].ID != created2.ID {
		t.Fatalf("List page = %+v, %v", page, err)
	}
	for _, invalid := range []store.AuthPageOptions{{Offset: -1}, {Limit: -1}, {Limit: store.AuthMaxPageSize + 1}} {
		if _, err := passkeys.List(ctx, invalid); !errors.Is(err, store.ErrAuthInvalidArgument) {
			t.Fatalf("List invalid %+v err = %v", invalid, err)
		}
	}

	found, err := passkeys.Get(ctx, "pk_1")
	if err != nil || found == nil || found.Name == nil || *found.Name != "YubiKey" {
		t.Fatalf("Get passkey = %+v, %v", found, err)
	}
	if missing, err := passkeys.Get(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("Get missing = %+v, %v", missing, err)
	}

	updated, err := passkeys.Update(ctx, "pk_1", store.UpdatePasskeyParams{
		Name:       store.SetOptional(stringPtr("Backup Key")),
		Counter:    store.SetOptional(int32Ptr(7)),
		DeviceType: store.SetOptional(stringPtr("multiDevice")),
		BackedUp:   store.SetOptional[*bool](nil),
		Transports: store.SetOptional(stringPtr("internal")),
		AAGUID:     store.SetOptional[*string](nil),
	})
	if err != nil || updated == nil || updated.Name == nil || *updated.Name != "Backup Key" ||
		updated.Counter == nil || *updated.Counter != 7 ||
		updated.DeviceType == nil || *updated.DeviceType != "multiDevice" ||
		updated.BackedUp != nil || updated.Transports == nil || *updated.Transports != "internal" ||
		updated.AAGUID != nil || updated.CreatedAt == nil || !updated.CreatedAt.Equal(current.Add(-time.Minute)) {
		t.Fatalf("Update passkey = %+v, %v", updated, err)
	}
	if _, err := passkeys.Update(ctx, "pk_1", store.UpdatePasskeyParams{}); !errors.Is(err, store.ErrAuthEmptyUpdate) {
		t.Fatalf("empty passkey update err = %v", err)
	}
	if rec, err := passkeys.Update(ctx, "missing", store.UpdatePasskeyParams{Name: store.SetOptional(stringPtr("x"))}); err != nil || rec != nil {
		t.Fatalf("Update missing = %+v, %v", rec, err)
	}

	// Duplicate credential id (unique index) and id conflicts.
	_, err = passkeys.Create(ctx, store.CreatePasskeyParams{CredentialID: "cred-primary", PublicKey: "other"})
	if !errors.Is(err, store.ErrAuthPasskeyCredentialTaken) {
		t.Fatalf("duplicate credential err = %v", err)
	}
	if strings.Contains(err.Error(), "cred-primary") || strings.Contains(err.Error(), "INSERT") {
		t.Fatalf("credential conflict error leaked values/SQL: %v", err)
	}
	if _, err := passkeys.Create(ctx, store.CreatePasskeyParams{
		ID: "pk_1", CredentialID: "cred-new", PublicKey: "pk-new",
	}); !errors.Is(err, store.ErrAuthPasskeyIDTaken) {
		t.Fatalf("duplicate passkey id err = %v", err)
	}

	// Cross-user isolation; credential uniqueness remains global.
	other := store.NewPasskeyStore(testDB, store.AuthStoreOptions{UserID: "user_2", Clock: clock})
	if rows, err := other.List(ctx, store.AuthPageOptions{}); err != nil || len(rows) != 0 {
		t.Fatalf("other List = %+v, %v", rows, err)
	}
	if rec, err := other.Get(ctx, "pk_1"); err != nil || rec != nil {
		t.Fatalf("other Get = %+v, %v", rec, err)
	}
	if rec, err := other.Update(ctx, "pk_1", store.UpdatePasskeyParams{Name: store.SetOptional(stringPtr("hijack"))}); err != nil || rec != nil {
		t.Fatalf("other Update = %+v, %v", rec, err)
	}
	if deleted, err := other.Delete(ctx, "pk_1"); err != nil || deleted {
		t.Fatalf("other Delete = %v, %v", deleted, err)
	}
	if exists, err := other.CredentialExists(ctx, "cred-primary"); err != nil || !exists {
		t.Fatalf("other CredentialExists = %v, %v", exists, err)
	}
	if _, err := other.Create(ctx, store.CreatePasskeyParams{
		CredentialID: "cred-primary", PublicKey: "other",
	}); !errors.Is(err, store.ErrAuthPasskeyCredentialTaken) {
		t.Fatalf("cross-user credential conflict err = %v", err)
	}

	if deleted, err := passkeys.Delete(ctx, "pk_1"); err != nil || !deleted {
		t.Fatalf("Delete pk_1 = %v, %v", deleted, err)
	}
	if deleted, err := passkeys.Delete(ctx, "pk_1"); err != nil || deleted {
		t.Fatalf("Delete pk_1 again = %v, %v", deleted, err)
	}

	ghost := store.NewPasskeyStore(testDB, store.AuthStoreOptions{UserID: "ghost", Clock: clock})
	if _, err := ghost.Create(ctx, store.CreatePasskeyParams{CredentialID: "cred-ghost", PublicKey: "pk"}); !errors.Is(err, store.ErrAuthReferenceViolation) {
		t.Fatalf("ghost create err = %v", err)
	}

	nilStore := store.NewPasskeyStore(nil, store.AuthStoreOptions{UserID: "user_1"})
	for name, call := range map[string]func() error{
		"List":             func() error { _, err := nilStore.List(ctx, store.AuthPageOptions{}); return err },
		"Get":              func() error { _, err := nilStore.Get(ctx, "x"); return err },
		"CredentialExists": func() error { _, err := nilStore.CredentialExists(ctx, "x"); return err },
		"Create": func() error {
			_, err := nilStore.Create(ctx, store.CreatePasskeyParams{CredentialID: "c", PublicKey: "p"})
			return err
		},
		"Update": func() error {
			_, err := nilStore.Update(ctx, "x", store.UpdatePasskeyParams{Name: store.SetOptional(stringPtr("n"))})
			return err
		},
		"Delete": func() error { _, err := nilStore.Delete(ctx, "x"); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s nil DB err = %v", name, err)
		}
	}
}
