package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func resetAuthDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		two_factor,
		passkey,
		auth_sessions,
		accounts,
		verifications,
		users
		RESTART IDENTITY CASCADE`)
}

func authStringPtr(value string) *string { return &value }
func authBoolPtr(value bool) *bool       { return &value }
func authTimePtr(value time.Time) *time.Time {
	return &value
}

func authActor(userID, workspaceID string) app.AuthActor {
	return app.AuthActor{
		UserID:        userID,
		WorkspaceID:   workspaceID,
		PrincipalType: kernel.PrincipalBrowserSession,
	}
}

func requireAuthErrorKind(t *testing.T, err error, want app.ErrorKind) *app.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", want)
	}
	kind, ok := app.ErrorKindOf(err)
	if !ok || kind != want {
		t.Fatalf("error kind = %q, want %q (err: %v)", kind, want, err)
	}
	var appErr *app.Error
	if !errors.As(err, &appErr) {
		t.Fatalf("not *app.Error: %T", err)
	}
	return appErr
}

func TestAuthServiceProfileAccountLifecycleRulesAndIsolation(t *testing.T) {
	resetAuthDatabase(t)
	ctx := testContext(t)
	current := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	svc := app.NewAuthService(testDB, app.WithAuthClock(clock))
	owner := authActor("user_1", "ws_ignored")
	other := authActor("user_2", "ws_ignored")
	ghost := authActor("ghost", "")

	anonymous, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	_, err = svc.GetUserProfile(ctx, app.AuthActor{UserID: "user_1", PrincipalType: anonymous.Type()})
	requireAuthErrorKind(t, err, app.ErrorKindUnauthenticated)

	_, err = svc.GetUserProfile(ctx, owner)
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)

	ensured, err := svc.EnsureUserProfile(ctx, owner)
	if err != nil || ensured.ID != "user_1" || !ensured.CreatedAt.Equal(current) {
		t.Fatalf("EnsureUserProfile = %+v, %v", ensured, err)
	}

	// Create validation and normalization.
	badName := "bad name"
	_, err = svc.CreateUserProfile(ctx, other, app.CreateUserProfileInput{Username: &badName})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	tooLongFullName := string(make([]byte, 65))
	_, err = svc.CreateUserProfile(ctx, other, app.CreateUserProfileInput{FullName: &tooLongFullName})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	tooLongInterest := "x"
	for len(tooLongInterest) <= 64 {
		tooLongInterest += "x"
	}
	_, err = svc.CreateUserProfile(ctx, other, app.CreateUserProfileInput{Interests: []string{tooLongInterest}})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)

	bobUsername := "  bob_1  "
	bobEmail := "bob@example.com"
	bobPhone := "+15550000002"
	bobFullName := "  Bob Jones  "
	created, err := svc.CreateUserProfile(ctx, other, app.CreateUserProfileInput{
		Username:    &bobUsername,
		Email:       &bobEmail,
		Phone:       &bobPhone,
		FullName:    &bobFullName,
		IsOnboarded: authBoolPtr(true),
		Preference:  map[string]any{"theme": "dark"},
		Interests:   []string{"reading"},
	})
	if err != nil {
		t.Fatalf("CreateUserProfile user_2: %v", err)
	}
	if created.Username == nil || *created.Username != "bob_1" ||
		created.FullName == nil || *created.FullName != "Bob Jones" ||
		created.IsOnboarded == nil || !*created.IsOnboarded ||
		created.Preference["theme"] != "dark" || len(created.Interests) != 1 {
		t.Fatalf("created user_2 = %+v", created)
	}

	// Uniqueness conflicts on create.
	third := authActor("user_3", "")
	for name, input := range map[string]app.CreateUserProfileInput{
		"email":    {Email: authStringPtr("bob@example.com")},
		"username": {Username: authStringPtr("bob_1")},
		"phone":    {Phone: authStringPtr("+15550000002")},
	} {
		_, err := svc.CreateUserProfile(ctx, third, input)
		requireAuthErrorKind(t, err, app.ErrorKindAlreadyExists)
		if !app.IsAlreadyExists(err) {
			t.Fatalf("%s conflict IsAlreadyExists = false", name)
		}
	}
	_, err = svc.CreateUserProfile(ctx, other, app.CreateUserProfileInput{})
	requireAuthErrorKind(t, err, app.ErrorKindAlreadyExists)

	// Update normalization, clearing, validation and conflicts.
	aliceName := "  alice_1 "
	aliceEmail := "alice@example.com"
	aliceFullName := "  Alice  "
	updated, err := svc.UpdateUserProfile(ctx, owner, app.UpdateUserProfileInput{
		Username:    store.SetOptional(&aliceName),
		Email:       store.SetOptional(&aliceEmail),
		FullName:    store.SetOptional(&aliceFullName),
		Preference:  store.SetOptional(&map[string]any{"lang": "en"}),
		Interests:   store.SetOptional(&[]string{"music"}),
		IsOnboarded: store.SetOptional(authBoolPtr(true)),
	})
	if err != nil {
		t.Fatalf("UpdateUserProfile: %v", err)
	}
	if updated.Username == nil || *updated.Username != "alice_1" ||
		updated.FullName == nil || *updated.FullName != "Alice" ||
		updated.Preference["lang"] != "en" || len(updated.Interests) != 1 ||
		updated.IsOnboarded == nil || !*updated.IsOnboarded {
		t.Fatalf("updated user_1 = %+v", updated)
	}

	blank := "   "
	cleared, err := svc.UpdateUserProfile(ctx, owner, app.UpdateUserProfileInput{
		Email:      store.SetOptional(&blank),
		Interests:  store.SetOptional(&[]string{}),
		Preference: store.SetOptional[*map[string]any](nil),
	})
	if err != nil {
		t.Fatalf("UpdateUserProfile clear: %v", err)
	}
	if cleared.Email != nil || cleared.Interests == nil || len(cleared.Interests) != 0 || cleared.Preference != nil {
		t.Fatalf("cleared fields = %+v", cleared)
	}

	_, err = svc.UpdateUserProfile(ctx, owner, app.UpdateUserProfileInput{})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	invalidName := "bad name"
	_, err = svc.UpdateUserProfile(ctx, owner, app.UpdateUserProfileInput{
		Username: store.SetOptional(&invalidName),
	})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	for name, input := range map[string]app.UpdateUserProfileInput{
		"username": {Username: store.SetOptional(authStringPtr("bob_1"))},
		"email":    {Email: store.SetOptional(authStringPtr("bob@example.com"))},
		"phone":    {Phone: store.SetOptional(authStringPtr("+15550000002"))},
	} {
		_, err := svc.UpdateUserProfile(ctx, owner, input)
		requireAuthErrorKind(t, err, app.ErrorKindAlreadyExists)
		_ = name
	}
	_, err = svc.UpdateUserProfile(ctx, ghost, app.UpdateUserProfileInput{
		FullName: store.SetOptional(authStringPtr("Ghost")),
	})
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)

	// Accounts: validation, lifecycle, pagination and isolation.
	_, err = svc.CreateUserAccount(ctx, owner, app.CreateUserAccountInput{ProviderID: "github"})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	_, err = svc.CreateUserAccount(ctx, owner, app.CreateUserAccountInput{AccountID: "acct"})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	expires := current.Add(time.Hour)
	access := "access-secret"
	refresh := "refresh-secret"
	hash := "hash-secret"
	acct1, err := svc.CreateUserAccount(ctx, owner, app.CreateUserAccountInput{
		ID:                    "acct_1",
		AccountID:             "provider-account-1",
		ProviderID:            "github",
		Scope:                 authStringPtr("read:user"),
		AccessToken:           &access,
		RefreshToken:          &refresh,
		PasswordHash:          &hash,
		AccessTokenExpiresAt:  &expires,
		RefreshTokenExpiresAt: &expires,
	})
	if err != nil || acct1.ID != "acct_1" || !acct1.HasAccessToken || !acct1.HasRefreshToken ||
		!acct1.HasPasswordHash || acct1.AccessTokenExpiresAt == nil || !acct1.AccessTokenExpiresAt.Equal(expires) {
		t.Fatalf("CreateUserAccount acct_1 = %+v, %v", acct1, err)
	}
	_, err = svc.CreateUserAccount(ctx, owner, app.CreateUserAccountInput{
		ID: "acct_1", AccountID: "dup", ProviderID: "github",
	})
	requireAuthErrorKind(t, err, app.ErrorKindAlreadyExists)
	_, err = svc.CreateUserAccount(ctx, ghost, app.CreateUserAccountInput{AccountID: "a", ProviderID: "p"})
	requireAuthErrorKind(t, err, app.ErrorKindFailedPrecondition)

	current = current.Add(time.Minute)
	acct2, err := svc.CreateUserAccount(ctx, owner, app.CreateUserAccountInput{
		AccountID: "provider-account-2", ProviderID: "google",
	})
	if err != nil || len(acct2.ID) != 12 {
		t.Fatalf("CreateUserAccount acct_2 = %+v, %v", acct2, err)
	}
	list, err := svc.ListUserAccounts(ctx, owner, store.AuthPageOptions{})
	if err != nil || len(list) != 2 || list[0].ID != "acct_1" || list[1].ID != acct2.ID {
		t.Fatalf("ListUserAccounts = %+v, %v", list, err)
	}
	page, err := svc.ListUserAccounts(ctx, owner, store.AuthPageOptions{Limit: 1, Offset: 1})
	if err != nil || len(page) != 1 || page[0].ID != acct2.ID {
		t.Fatalf("ListUserAccounts page = %+v, %v", page, err)
	}
	_, err = svc.ListUserAccounts(ctx, owner, store.AuthPageOptions{Limit: -1})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)

	_, err = svc.GetUserAccount(ctx, other, "acct_1")
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
	_, err = svc.UpdateUserAccount(ctx, other, "acct_1", app.UpdateUserAccountInput{
		Scope: store.SetOptional(authStringPtr("hijack")),
	})
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
	if deleted, err := svc.DeleteUserAccount(ctx, other, "acct_1"); err != nil || deleted {
		t.Fatalf("cross-user DeleteUserAccount = %v, %v", deleted, err)
	}
	_, err = svc.UpdateUserAccount(ctx, owner, "acct_1", app.UpdateUserAccountInput{})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	updatedAccount, err := svc.UpdateUserAccount(ctx, owner, "acct_1", app.UpdateUserAccountInput{
		AccessToken: store.SetOptional[*string](nil),
		Scope:       store.SetOptional(authStringPtr("write")),
	})
	if err != nil || updatedAccount.HasAccessToken || updatedAccount.Scope == nil || *updatedAccount.Scope != "write" {
		t.Fatalf("UpdateUserAccount = %+v, %v", updatedAccount, err)
	}
	if deleted, err := svc.DeleteUserAccount(ctx, owner, "acct_1"); err != nil || !deleted {
		t.Fatalf("DeleteUserAccount = %v, %v", deleted, err)
	}
	if deleted, err := svc.DeleteUserProfile(ctx, ghost); err != nil || deleted {
		t.Fatalf("DeleteUserProfile ghost = %v, %v", deleted, err)
	}
	if deleted, err := svc.DeleteUserProfile(ctx, owner); err != nil || !deleted {
		t.Fatalf("DeleteUserProfile owner = %v, %v", deleted, err)
	}
	_, err = svc.GetUserProfile(ctx, owner)
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
}

func TestAuthServiceSessionsVerificationsPasskeyTwoFactor(t *testing.T) {
	resetAuthDatabase(t)
	ctx := testContext(t)
	current := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	svc := app.NewAuthService(testDB, app.WithAuthClock(clock))
	owner := authActor("user_1", "")
	other := authActor("user_2", "")
	ghost := authActor("ghost", "")

	if _, err := svc.CreateUserProfile(ctx, owner, app.CreateUserProfileInput{
		Email: authStringPtr("alice@example.com"),
	}); err != nil {
		t.Fatalf("create user_1: %v", err)
	}
	if _, err := svc.CreateUserProfile(ctx, other, app.CreateUserProfileInput{
		Email: authStringPtr("bob@example.com"),
	}); err != nil {
		t.Fatalf("create user_2: %v", err)
	}

	// Auth sessions.
	_, err := svc.CreateAuthSession(ctx, owner, app.CreateAuthSessionInput{ExpiresAt: current.Add(time.Hour)})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	_, err = svc.CreateAuthSession(ctx, owner, app.CreateAuthSessionInput{Token: "token"})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)

	sess1, err := svc.CreateAuthSession(ctx, owner, app.CreateAuthSessionInput{
		ID:        "sess_1",
		Token:     "session-token-1",
		ExpiresAt: current.Add(time.Hour),
		IPAddress: authStringPtr("127.0.0.1"),
		UserAgent: authStringPtr("agent"),
	})
	if err != nil || sess1.Expired || sess1.Record.ID != "sess_1" || sess1.Record.UserID != "user_1" {
		t.Fatalf("CreateAuthSession sess1 = %+v, %v", sess1, err)
	}
	current = current.Add(2 * time.Hour)
	expiredView, err := svc.GetAuthSession(ctx, owner, "sess_1")
	if err != nil || !expiredView.Expired {
		t.Fatalf("GetAuthSession expired = %+v, %v", expiredView, err)
	}
	sess2, err := svc.CreateAuthSession(ctx, owner, app.CreateAuthSessionInput{
		Token: "session-token-2", ExpiresAt: current.Add(time.Hour),
	})
	if err != nil || sess2.Expired {
		t.Fatalf("CreateAuthSession sess2 = %+v, %v", sess2, err)
	}
	sess3, err := svc.CreateAuthSession(ctx, owner, app.CreateAuthSessionInput{
		Token: "session-token-3", ExpiresAt: current.Add(-time.Second),
	})
	if err != nil || !sess3.Expired {
		t.Fatalf("CreateAuthSession sess3 = %+v, %v", sess3, err)
	}
	otherSessActive, err := svc.CreateAuthSession(ctx, other, app.CreateAuthSessionInput{
		ID: "sess_other_active", Token: "session-token-other", ExpiresAt: current.Add(time.Hour),
	})
	if err != nil || otherSessActive.Expired {
		t.Fatalf("CreateAuthSession other = %+v, %v", otherSessActive, err)
	}
	otherSessExpired, err := svc.CreateAuthSession(ctx, other, app.CreateAuthSessionInput{
		ID: "sess_other_expired", Token: "session-token-other-expired", ExpiresAt: current.Add(-time.Second),
	})
	if err != nil || !otherSessExpired.Expired {
		t.Fatalf("CreateAuthSession other expired = %+v, %v", otherSessExpired, err)
	}

	views, err := svc.ListAuthSessions(ctx, owner, store.AuthPageOptions{})
	if err != nil || len(views) != 3 {
		t.Fatalf("ListAuthSessions = %+v, %v", views, err)
	}
	_, err = svc.GetAuthSession(ctx, other, "sess_1")
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
	_, err = svc.UpdateAuthSession(ctx, owner, "sess_1", app.UpdateAuthSessionInput{})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	emptyToken := "   "
	_, err = svc.UpdateAuthSession(ctx, owner, "sess_1", app.UpdateAuthSessionInput{Token: &emptyToken})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	updatedSession, err := svc.UpdateAuthSession(ctx, owner, "sess_1", app.UpdateAuthSessionInput{
		Token:     authStringPtr("session-token-1-rotated"),
		ExpiresAt: authTimePtr(current.Add(3 * time.Hour)),
		IPAddress: store.SetOptional[*string](nil),
	})
	if err != nil || updatedSession.Expired || updatedSession.Record.IPAddress != nil {
		t.Fatalf("UpdateAuthSession = %+v, %v", updatedSession, err)
	}
	_, err = svc.UpdateAuthSession(ctx, other, "sess_1", app.UpdateAuthSessionInput{
		Token: authStringPtr("stolen"),
	})
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)

	purged, err := svc.PurgeExpiredAuthSessions(ctx, owner)
	if err != nil || purged != 1 {
		t.Fatalf("PurgeExpiredAuthSessions = %d, %v; want 1 (sess_3)", purged, err)
	}
	if list, err := svc.ListAuthSessions(ctx, other, store.AuthPageOptions{}); err != nil || len(list) != 2 {
		t.Fatalf("other sessions after owner purge = %+v, %v", list, err)
	}
	if deleted, err := svc.RevokeAuthSession(ctx, owner, "sess_1"); err != nil || !deleted {
		t.Fatalf("RevokeAuthSession = %v, %v", deleted, err)
	}
	if deleted, err := svc.RevokeAuthSession(ctx, owner, "missing"); err != nil || deleted {
		t.Fatalf("RevokeAuthSession missing = %v, %v", deleted, err)
	}
	revoked, err := svc.RevokeAllAuthSessions(ctx, owner)
	if err != nil || revoked != 1 {
		t.Fatalf("RevokeAllAuthSessions = %d, %v; want 1", revoked, err)
	}

	// Verifications ownership.
	_, err = svc.CreateUserVerification(ctx, owner, app.CreateUserVerificationInput{
		Identifier: "reset-password:abc", Value: "user_2", ExpiresAt: current.Add(time.Hour),
	})
	requireAuthErrorKind(t, err, app.ErrorKindForbidden)
	v1, err := svc.CreateUserVerification(ctx, owner, app.CreateUserVerificationInput{
		ID: "ver_1", Identifier: "reset-password:abc", Value: "user_1", ExpiresAt: current.Add(time.Hour),
	})
	if err != nil || v1.ID != "ver_1" {
		t.Fatalf("CreateUserVerification v1 = %+v, %v", v1, err)
	}
	v2, err := svc.CreateUserVerification(ctx, owner, app.CreateUserVerificationInput{
		ID: "ver_2", Identifier: "email-otp-alice@example.com", Value: "hash:0", ExpiresAt: current.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateUserVerification v2: %v", err)
	}
	vOther, err := svc.CreateUserVerification(ctx, other, app.CreateUserVerificationInput{
		ID: "ver_other", Identifier: "magic-link-xyz", Value: `{"email":"bob@example.com"}`, ExpiresAt: current.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateUserVerification other: %v", err)
	}
	_, err = svc.CreateUserVerification(ctx, owner, app.CreateUserVerificationInput{
		ID: "ver_1", Identifier: "email-otp-alice@example.com", Value: "hash:0", ExpiresAt: current.Add(time.Hour),
	})
	requireAuthErrorKind(t, err, app.ErrorKindAlreadyExists)

	owned, err := svc.ListUserVerifications(ctx, owner, store.AuthPageOptions{})
	if err != nil || len(owned) != 2 {
		t.Fatalf("ListUserVerifications owner = %+v, %v", owned, err)
	}
	for _, rec := range owned {
		if rec.ID == vOther.ID {
			t.Fatalf("owner list leaked other user's verification")
		}
	}
	otherOwned, err := svc.ListUserVerifications(ctx, other, store.AuthPageOptions{})
	if err != nil || len(otherOwned) != 1 || otherOwned[0].ID != vOther.ID {
		t.Fatalf("ListUserVerifications other = %+v, %v", otherOwned, err)
	}
	_, err = svc.GetUserVerification(ctx, owner, vOther.ID)
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
	_, err = svc.UpdateUserVerification(ctx, owner, vOther.ID, app.UpdateUserVerificationInput{
		Value: authStringPtr("user_1"),
	})
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
	if deleted, err := svc.DeleteUserVerification(ctx, owner, vOther.ID); err != nil || deleted {
		t.Fatalf("cross-user DeleteUserVerification = %v, %v", deleted, err)
	}
	_, err = svc.UpdateUserVerification(ctx, owner, v2.ID, app.UpdateUserVerificationInput{
		Identifier: authStringPtr("email-otp-bob@example.com"),
		Value:      authStringPtr("user_2"),
	})
	requireAuthErrorKind(t, err, app.ErrorKindForbidden)
	_, err = svc.UpdateUserVerification(ctx, owner, v2.ID, app.UpdateUserVerificationInput{})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	updatedVerification, err := svc.UpdateUserVerification(ctx, owner, v2.ID, app.UpdateUserVerificationInput{
		Identifier: authStringPtr("sign-in-otp-alice@example.com"),
	})
	if err != nil || updatedVerification.Identifier != "sign-in-otp-alice@example.com" {
		t.Fatalf("UpdateUserVerification = %+v, %v", updatedVerification, err)
	}
	consumed, err := svc.ConsumeUserVerification(ctx, owner, "reset-password:abc")
	if err != nil || consumed == nil || consumed.ID != v1.ID {
		t.Fatalf("ConsumeUserVerification = %+v, %v", consumed, err)
	}
	again, err := svc.ConsumeUserVerification(ctx, owner, "reset-password:abc")
	if err != nil || again != nil {
		t.Fatalf("second ConsumeUserVerification = %+v, %v", again, err)
	}
	if notOwned, err := svc.ConsumeUserVerification(ctx, owner, "magic-link-xyz"); err != nil || notOwned != nil {
		t.Fatalf("cross-user ConsumeUserVerification = %+v, %v", notOwned, err)
	}
	if still, err := svc.GetUserVerification(ctx, other, vOther.ID); err != nil || still == nil {
		t.Fatalf("cross-user consume deleted row: %+v, %v", still, err)
	}
	if _, err := svc.CreateUserVerification(ctx, owner, app.CreateUserVerificationInput{
		ID: "ver_expired", Identifier: "expired-alice@example.com", Value: "user_1", ExpiresAt: current.Add(-time.Second),
	}); err != nil {
		t.Fatalf("Create expired verification: %v", err)
	}
	if expiredConsume, err := svc.ConsumeUserVerification(ctx, owner, "expired-alice@example.com"); err != nil || expiredConsume != nil {
		t.Fatalf("consume expired = %+v, %v", expiredConsume, err)
	}

	// Passkeys.
	_, err = svc.CreatePasskey(ctx, owner, app.CreatePasskeyInput{PublicKey: "pk"})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	_, err = svc.CreatePasskey(ctx, owner, app.CreatePasskeyInput{CredentialID: "cred"})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	passkey, err := svc.CreatePasskey(ctx, owner, app.CreatePasskeyInput{
		ID: "pk_1", CredentialID: "cred-1", PublicKey: "public-key-1",
		Counter: authInt32Ptr(0), DeviceType: authStringPtr("singleDevice"),
		BackedUp: authBoolPtr(true), Transports: authStringPtr("usb"), AAGUID: authStringPtr("aaguid-1"),
		Name: authStringPtr("Laptop"),
	})
	if err != nil || passkey.ID != "pk_1" || passkey.Name == nil || *passkey.Name != "Laptop" {
		t.Fatalf("CreatePasskey = %+v, %v", passkey, err)
	}
	_, err = svc.CreatePasskey(ctx, other, app.CreatePasskeyInput{CredentialID: "cred-1", PublicKey: "pk"})
	requireAuthErrorKind(t, err, app.ErrorKindAlreadyExists)
	_, err = svc.CreatePasskey(ctx, ghost, app.CreatePasskeyInput{CredentialID: "cred-ghost", PublicKey: "pk"})
	requireAuthErrorKind(t, err, app.ErrorKindFailedPrecondition)
	_, err = svc.GetPasskey(ctx, other, "pk_1")
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
	_, err = svc.UpdatePasskey(ctx, owner, "pk_1", app.UpdatePasskeyInput{})
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	updatedPasskey, err := svc.UpdatePasskey(ctx, owner, "pk_1", app.UpdatePasskeyInput{
		Name:    store.SetOptional(authStringPtr("Desktop")),
		Counter: store.SetOptional(authInt32Ptr(5)),
	})
	if err != nil || updatedPasskey.Name == nil || *updatedPasskey.Name != "Desktop" ||
		updatedPasskey.Counter == nil || *updatedPasskey.Counter != 5 {
		t.Fatalf("UpdatePasskey = %+v, %v", updatedPasskey, err)
	}
	if deleted, err := svc.DeletePasskey(ctx, other, "pk_1"); err != nil || deleted {
		t.Fatalf("cross-user DeletePasskey = %v, %v", deleted, err)
	}
	if deleted, err := svc.DeletePasskey(ctx, owner, "pk_1"); err != nil || !deleted {
		t.Fatalf("DeletePasskey = %v, %v", deleted, err)
	}

	// Two-factor state.
	initialTwoFactor, err := svc.GetTwoFactor(ctx, owner)
	if err != nil || initialTwoFactor.Configured || initialTwoFactor.Enabled {
		t.Fatalf("GetTwoFactor initial = %+v, %v", initialTwoFactor, err)
	}
	_, err = svc.GetTwoFactor(ctx, ghost)
	requireAuthErrorKind(t, err, app.ErrorKindNotFound)
	_, err = svc.SetTwoFactor(ctx, owner, "  ", "codes")
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	_, err = svc.SetTwoFactor(ctx, owner, "secret", "  ")
	requireAuthErrorKind(t, err, app.ErrorKindBadRequest)
	setTwoFactor, err := svc.SetTwoFactor(ctx, owner, "secret-1", "backup-1")
	if err != nil || !setTwoFactor.Configured || !setTwoFactor.Enabled ||
		!setTwoFactor.HasSecret || !setTwoFactor.HasBackupCodes {
		t.Fatalf("SetTwoFactor = %+v, %v", setTwoFactor, err)
	}
	profile, err := svc.GetUserProfile(ctx, owner)
	if err != nil || profile.TwoFactorEnabled == nil || !*profile.TwoFactorEnabled {
		t.Fatalf("profile two_factor_enabled = %+v, %v", profile, err)
	}
	otherTwoFactor, err := svc.GetTwoFactor(ctx, other)
	if err != nil || otherTwoFactor.Configured || otherTwoFactor.Enabled {
		t.Fatalf("other GetTwoFactor = %+v, %v", otherTwoFactor, err)
	}
	if deleted, err := svc.DeleteTwoFactor(ctx, other); err != nil || deleted != 0 {
		t.Fatalf("other DeleteTwoFactor = %d, %v", deleted, err)
	}
	if deleted, err := svc.DeleteTwoFactor(ctx, owner); err != nil || deleted != 1 {
		t.Fatalf("DeleteTwoFactor = %d, %v", deleted, err)
	}
	afterDelete, err := svc.GetTwoFactor(ctx, owner)
	if err != nil || afterDelete.Configured || afterDelete.Enabled {
		t.Fatalf("GetTwoFactor after delete = %+v, %v", afterDelete, err)
	}
}

func authInt32Ptr(value int32) *int32 { return &value }
