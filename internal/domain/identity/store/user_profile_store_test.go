package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestUserProfileStoreLifecycleAndIsolation(t *testing.T) {
	resetAuthTables(t)
	ctx := authTestContext(t)
	current := time.Date(2026, 12, 20, 1, 2, 3, 0, time.UTC)
	clock := func() time.Time { return current }

	profiles := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "user_1", Clock: clock})
	if rec, err := profiles.Get(ctx); err != nil || rec != nil {
		t.Fatalf("Get missing = %+v, %v", rec, err)
	}

	ensured, err := profiles.Ensure(ctx)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if ensured.ID != "user_1" || !ensured.CreatedAt.Equal(current) || !ensured.UpdatedAt.Equal(current) ||
		!ensured.AccessedAt.Equal(current) || !ensured.LastActiveAt.Equal(current) {
		t.Fatalf("Ensure timestamps = %+v", ensured)
	}
	if ensured.EmailVerified || ensured.IsOnboarded == nil || *ensured.IsOnboarded ||
		ensured.TwoFactorEnabled == nil || *ensured.TwoFactorEnabled ||
		ensured.Banned == nil || *ensured.Banned {
		t.Fatalf("Ensure defaults = %+v", ensured)
	}

	current = current.Add(time.Minute)
	ensuredAgain, err := profiles.Ensure(ctx)
	if err != nil {
		t.Fatalf("Ensure again: %v", err)
	}
	if !ensuredAgain.CreatedAt.Equal(current.Add(-time.Minute)) {
		t.Fatalf("Ensure bumped created_at: %v", ensuredAgain.CreatedAt)
	}
	if count := countRows(t, `SELECT count(*) FROM users WHERE id = 'user_1'`); count != 1 {
		t.Fatalf("users count = %d", count)
	}

	banExpires := current.Add(2 * time.Hour)
	clerkCreatedAt := current.Add(-24 * time.Hour)
	emailVerifiedAt := current.Add(-2 * time.Hour)
	lastActiveAt := current.Add(10 * time.Minute)
	updated, err := profiles.Update(ctx, store.UserProfileUpdateParams{
		Username:            store.SetOptional(stringPtr("alice")),
		Email:               store.SetOptional(stringPtr("alice@example.com")),
		Phone:               store.SetOptional(stringPtr("+10000000001")),
		Avatar:              store.SetOptional(stringPtr("https://example.com/a.png")),
		FirstName:           store.SetOptional(stringPtr("Alice")),
		LastName:            store.SetOptional(stringPtr("Liddell")),
		FullName:            store.SetOptional(stringPtr("Alice Liddell")),
		IsOnboarded:         store.SetOptional(flagPtr(true)),
		ClerkCreatedAt:      store.SetOptional(timePtr(clerkCreatedAt)),
		Preference:          store.SetOptional(&map[string]any{"theme": "dark", "language": "en"}),
		EmailVerifiedAt:     store.SetOptional(timePtr(emailVerifiedAt)),
		EmailVerified:       flagPtr(true),
		Role:                store.SetOptional(stringPtr("user")),
		Banned:              store.SetOptional(flagPtr(true)),
		BanReason:           store.SetOptional(stringPtr("spam")),
		BanExpires:          store.SetOptional(timePtr(banExpires)),
		TwoFactorEnabled:    store.SetOptional(flagPtr(true)),
		PhoneNumberVerified: store.SetOptional(flagPtr(true)),
		NormalizedEmail:     store.SetOptional(stringPtr("alice@example.com")),
		LastActiveAt:        timePtr(lastActiveAt),
		Interests:           store.SetOptional(&[]string{"reading", "music"}),
		Onboarding:          store.SetOptional(&map[string]any{"step": float64(2)}),
		AgentOnboarding:     store.SetOptional(&map[string]any{"agent": "done"}),
	})
	if err != nil {
		t.Fatalf("Update full patch: %v", err)
	}
	if updated.Username == nil || *updated.Username != "alice" ||
		updated.Email == nil || *updated.Email != "alice@example.com" ||
		updated.Phone == nil || *updated.Phone != "+10000000001" ||
		updated.Avatar == nil || *updated.Avatar != "https://example.com/a.png" ||
		updated.FirstName == nil || *updated.FirstName != "Alice" ||
		updated.LastName == nil || *updated.LastName != "Liddell" ||
		updated.FullName == nil || *updated.FullName != "Alice Liddell" {
		t.Fatalf("updated text fields = %+v", updated)
	}
	if updated.IsOnboarded == nil || !*updated.IsOnboarded ||
		!updated.EmailVerified || updated.EmailVerifiedAt == nil || !updated.EmailVerifiedAt.Equal(emailVerifiedAt) ||
		updated.Role == nil || *updated.Role != "user" ||
		updated.Banned == nil || !*updated.Banned ||
		updated.BanReason == nil || *updated.BanReason != "spam" ||
		updated.BanExpires == nil || !updated.BanExpires.Equal(banExpires) ||
		updated.TwoFactorEnabled == nil || !*updated.TwoFactorEnabled ||
		updated.PhoneNumberVerified == nil || !*updated.PhoneNumberVerified ||
		updated.NormalizedEmail == nil || *updated.NormalizedEmail != "alice@example.com" {
		t.Fatalf("updated auth fields = %+v", updated)
	}
	if updated.ClerkCreatedAt == nil || !updated.ClerkCreatedAt.Equal(clerkCreatedAt) ||
		!updated.LastActiveAt.Equal(lastActiveAt) || !updated.UpdatedAt.Equal(current) {
		t.Fatalf("updated timestamps = %+v", updated)
	}
	if updated.Preference["theme"] != "dark" || updated.Onboarding["step"] != float64(2) ||
		updated.AgentOnboarding["agent"] != "done" {
		t.Fatalf("updated JSON = %+v / %+v / %+v", updated.Preference, updated.Onboarding, updated.AgentOnboarding)
	}
	if len(updated.Interests) != 2 || updated.Interests[0] != "reading" || updated.Interests[1] != "music" {
		t.Fatalf("updated interests = %#v", updated.Interests)
	}

	// Clear nullable fields and distinguish NULL text[] from an empty array.
	current = current.Add(time.Minute)
	cleared, err := profiles.Update(ctx, store.UserProfileUpdateParams{
		Username:   store.SetOptional[*string](nil),
		Email:      store.SetOptional[*string](nil),
		Phone:      store.SetOptional[*string](nil),
		Avatar:     store.SetOptional[*string](nil),
		BanExpires: store.SetOptional[*time.Time](nil),
		Preference: store.SetOptional[*map[string]any](nil),
		Interests:  store.SetOptional(&[]string{}),
	})
	if err != nil {
		t.Fatalf("Update clear: %v", err)
	}
	if cleared.Username != nil || cleared.Email != nil || cleared.Phone != nil ||
		cleared.Avatar != nil || cleared.BanExpires != nil || cleared.Preference != nil {
		t.Fatalf("cleared fields = %+v / %+v / %+v / %+v / %+v / %+v",
			cleared.Username, cleared.Email, cleared.Phone, cleared.Avatar, cleared.BanExpires, cleared.Preference)
	}
	if cleared.Interests == nil || len(cleared.Interests) != 0 {
		t.Fatalf("empty interests = %#v, want non-nil empty", cleared.Interests)
	}

	// NULL interests round-trip.
	nullInterests, err := profiles.Update(ctx, store.UserProfileUpdateParams{
		Interests:  store.SetOptional[*[]string](nil),
		Onboarding: store.SetOptional[*map[string]any](nil),
	})
	if err != nil {
		t.Fatalf("Update clear interests: %v", err)
	}
	if nullInterests.Interests != nil || nullInterests.Onboarding != nil {
		t.Fatalf("NULL interests/onboarding = %#v / %+v", nullInterests.Interests, nullInterests.Onboarding)
	}

	// Duplicate username/email/phone conflicts and lookup helpers.
	profiles2 := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "user_2", Clock: clock})
	if _, err := profiles2.Create(ctx, store.UserProfileCreateParams{
		Username:        stringPtr("alice"),
		Email:           stringPtr("alice2@example.com"),
		Phone:           stringPtr("+10000000002"),
		NormalizedEmail: stringPtr("alice2@example.com"),
	}); err != nil {
		t.Fatalf("Create user_2: %v", err)
	}
	if rec, err := profiles2.FindByEmail(ctx, "alice2@example.com"); err != nil || rec == nil || rec.ID != "user_2" {
		t.Fatalf("FindByEmail = %+v, %v", rec, err)
	}
	if rec, err := profiles.FindByUsername(ctx, " alice "); err != nil || rec == nil || rec.ID != "user_2" {
		t.Fatalf("FindByUsername = %+v, %v", rec, err)
	}
	if rec, err := profiles.FindByPhone(ctx, "+10000000002"); err != nil || rec == nil || rec.ID != "user_2" {
		t.Fatalf("FindByPhone = %+v, %v", rec, err)
	}
	if rec, err := profiles.FindByNormalizedEmail(ctx, "alice2@example.com"); err != nil || rec == nil || rec.ID != "user_2" {
		t.Fatalf("FindByNormalizedEmail = %+v, %v", rec, err)
	}
	if rec, err := profiles.FindByEmail(ctx, "missing@example.com"); err != nil || rec != nil {
		t.Fatalf("FindByEmail missing = %+v, %v", rec, err)
	}
	if rec, err := profiles.FindByEmail(ctx, "  "); err != nil || rec != nil {
		t.Fatalf("FindByEmail blank = %+v, %v", rec, err)
	}

	// Cross-user isolation.
	if rec, err := profiles2.Get(ctx); err != nil || rec == nil || rec.ID != "user_2" {
		t.Fatalf("user_2 Get = %+v, %v", rec, err)
	}
	if rec, err := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "ghost", Clock: clock}).Get(ctx); err != nil || rec != nil {
		t.Fatalf("ghost Get = %+v, %v", rec, err)
	}
	if rec, err := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "ghost", Clock: clock}).
		Update(ctx, store.UserProfileUpdateParams{FullName: store.SetOptional(stringPtr("Ghost"))}); err != nil || rec != nil {
		t.Fatalf("ghost Update = %+v, %v", rec, err)
	}
	if deleted, err := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "ghost", Clock: clock}).Delete(ctx); err != nil || deleted {
		t.Fatalf("ghost Delete = %v, %v", deleted, err)
	}

	// Empty update rejection.
	if _, err := profiles.Update(ctx, store.UserProfileUpdateParams{}); !errors.Is(err, store.ErrAuthEmptyUpdate) {
		t.Fatalf("empty update err = %v", err)
	}

	// Delete preserves the other user.
	if deleted, err := profiles.Delete(ctx); err != nil || !deleted {
		t.Fatalf("Delete user_1 = %v, %v", deleted, err)
	}
	if deleted, err := profiles.Delete(ctx); err != nil || deleted {
		t.Fatalf("Delete user_1 again = %v, %v", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM users WHERE id = 'user_2'`); count != 1 {
		t.Fatalf("user_2 was removed, count=%d", count)
	}
}

func TestUserProfileStoreCreateAndUniqueConflicts(t *testing.T) {
	resetAuthTables(t)
	ctx := authTestContext(t)
	now := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	user1 := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "user_1", Clock: clock})
	created, err := user1.Create(ctx, store.UserProfileCreateParams{
		Username:        stringPtr("bob"),
		Email:           stringPtr("bob@example.com"),
		Phone:           stringPtr("+10000000003"),
		FullName:        stringPtr("Bob"),
		NormalizedEmail: stringPtr("bob@example.com"),
		Interests:       &[]string{"chess"},
		Preference:      map[string]any{"mode": "compact"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != "user_1" || !created.CreatedAt.Equal(now) || !created.UpdatedAt.Equal(now) ||
		created.FullName == nil || *created.FullName != "Bob" ||
		len(created.Interests) != 1 || created.Interests[0] != "chess" ||
		created.Preference["mode"] != "compact" {
		t.Fatalf("created = %+v", created)
	}
	if _, err := user1.Create(ctx, store.UserProfileCreateParams{}); !errors.Is(err, store.ErrAuthUserIDTaken) {
		t.Fatalf("duplicate id err = %v", err)
	}

	dupCases := []struct {
		name   string
		params store.UserProfileCreateParams
		want   error
	}{
		{name: "email", params: store.UserProfileCreateParams{Email: stringPtr("bob@example.com")}, want: store.ErrAuthEmailTaken},
		{name: "username", params: store.UserProfileCreateParams{Username: stringPtr("bob")}, want: store.ErrAuthUsernameTaken},
		{name: "phone", params: store.UserProfileCreateParams{Phone: stringPtr("+10000000003")}, want: store.ErrAuthPhoneTaken},
		{name: "normalized email", params: store.UserProfileCreateParams{NormalizedEmail: stringPtr("bob@example.com")}, want: store.ErrAuthNormalizedEmailTaken},
	}
	for _, tc := range dupCases {
		t.Run(tc.name, func(t *testing.T) {
			other := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "user_dup_" + tc.name, Clock: clock})
			_, err := other.Create(ctx, tc.params)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			text := err.Error()
			for _, leaked := range []string{"bob@example.com", "+10000000003", "INSERT", "duplicate key"} {
				if strings.Contains(strings.ToLower(text), strings.ToLower(leaked)) {
					t.Fatalf("conflict error leaked %q: %s", leaked, text)
				}
			}
			var authErr *store.AuthError
			if !errors.As(err, &authErr) || authErr.SQLState != "23505" {
				t.Fatalf("auth error = %+v", authErr)
			}
		})
	}

	// Update conflict on unique field.
	other := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "user_2", Clock: clock})
	if _, err := other.Create(ctx, store.UserProfileCreateParams{Email: stringPtr("other@example.com"), Username: stringPtr("other")}); err != nil {
		t.Fatalf("Create other: %v", err)
	}
	if _, err := other.Update(ctx, store.UserProfileUpdateParams{
		Email: store.SetOptional(stringPtr("bob@example.com")),
	}); !errors.Is(err, store.ErrAuthEmailTaken) {
		t.Fatalf("Update email conflict = %v", err)
	}
	if _, err := other.Update(ctx, store.UserProfileUpdateParams{
		Username: store.SetOptional(stringPtr("bob")),
	}); !errors.Is(err, store.ErrAuthUsernameTaken) {
		t.Fatalf("Update username conflict = %v", err)
	}
}

func TestUserProfileStoreNilDBAndCanceledContext(t *testing.T) {
	ctx := authTestContext(t)
	nilStore := store.NewUserProfileStore(nil, store.AuthStoreOptions{UserID: "user_1"})
	checks := []struct {
		name string
		call func() error
	}{
		{"Get", func() error { _, err := nilStore.Get(ctx); return err }},
		{"Ensure", func() error { _, err := nilStore.Ensure(ctx); return err }},
		{"Create", func() error { _, err := nilStore.Create(ctx, store.UserProfileCreateParams{}); return err }},
		{"Update", func() error {
			_, err := nilStore.Update(ctx, store.UserProfileUpdateParams{FullName: store.SetOptional(stringPtr("x"))})
			return err
		}},
		{"Delete", func() error { _, err := nilStore.Delete(ctx); return err }},
		{"FindByEmail", func() error { _, err := nilStore.FindByEmail(ctx, "a@b.c"); return err }},
	}
	for _, tc := range checks {
		if err := tc.call(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s nil DB err = %v", tc.name, err)
		}
	}

	resetAuthTables(t)
	if _, err := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "user_1"}).Ensure(ctx); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	live := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "user_1"})
	if _, err := live.Get(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Get canceled err = %v", err)
	}
	if _, err := live.Ensure(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Ensure canceled err = %v", err)
	}
	emptyUser := store.NewUserProfileStore(testDB, store.AuthStoreOptions{UserID: "  "})
	if _, err := emptyUser.Get(ctx); !errors.Is(err, store.ErrAuthInvalidArgument) {
		t.Fatalf("empty user id err = %v", err)
	}
}
