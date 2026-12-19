package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func TestAuthPGProfileAndAccounts(t *testing.T) {
	resetAuthDatabase(t)
	ctx := authTestContext(t)
	clock := newAuthMutableClock(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC))
	svc := app.NewAuthService(testDB, app.WithAuthClock(clock.Now))
	owner := startAuthServer(t, svc, testActor(t, "user_1", "ws_any"), clock.Now)
	other := startAuthServer(t, svc, testActor(t, "user_2", ""), clock.Now)
	third := startAuthServer(t, svc, testActor(t, "user_3", ""), clock.Now)
	ghost := startAuthServer(t, svc, testActor(t, "ghost", ""), clock.Now)

	_, err := owner.client.GetUserProfile(ctx, connect.NewRequest(&identityv1.GetUserProfileRequest{}))
	requireCode(t, err, connect.CodeNotFound)

	ensured, err := owner.client.EnsureUserProfile(ctx, connect.NewRequest(&identityv1.EnsureUserProfileRequest{}))
	if err != nil {
		t.Fatalf("EnsureUserProfile: %v", err)
	}
	profile := ensured.Msg.GetProfile()
	if profile.GetId() != "user_1" || profile.GetUsername() != "" || profile.GetEmail() != "" ||
		profile.GetEmailVerified() || profile.GetIsOnboarded() || profile.GetBanned() ||
		!profile.GetCreatedAt().AsTime().Equal(clock.Now()) ||
		!profile.GetUpdatedAt().AsTime().Equal(clock.Now()) ||
		!profile.GetAccessedAt().AsTime().Equal(clock.Now()) ||
		!profile.GetLastActiveAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("ensured profile = %+v", profile)
	}

	username := "  bob_1  "
	email := "bob@example.com"
	phone := "+15550000002"
	fullName := "  Bob Jones  "
	createdOther, err := other.client.CreateUserProfile(ctx, connect.NewRequest(&identityv1.CreateUserProfileRequest{
		Username:    &username,
		Email:       &email,
		Phone:       &phone,
		FullName:    &fullName,
		IsOnboarded: bptr(true),
		Preference:  mustStruct(t, map[string]any{"theme": "dark"}),
		Interests:   []string{"reading"},
	}))
	if err != nil {
		t.Fatalf("CreateUserProfile other: %v", err)
	}
	createdProfile := createdOther.Msg.GetProfile()
	if createdProfile.GetId() != "user_2" || createdProfile.GetUsername() != "bob_1" ||
		createdProfile.GetEmail() != "bob@example.com" || createdProfile.GetPhone() != "+15550000002" ||
		createdProfile.GetFullName() != "Bob Jones" || !createdProfile.GetIsOnboarded() ||
		len(createdProfile.GetInterests()) != 1 || createdProfile.GetInterests()[0] != "reading" ||
		createdProfile.GetPreference().AsMap()["theme"] != "dark" {
		t.Fatalf("created other profile = %+v", createdProfile)
	}
	for name, req := range map[string]*identityv1.CreateUserProfileRequest{
		"username": {Username: sptr("bob_1")},
		"email":    {Email: sptr("bob@example.com")},
		"phone":    {Phone: sptr("+15550000002")},
	} {
		_, err := third.client.CreateUserProfile(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeAlreadyExists)
		_ = name
	}
	_, err = other.client.CreateUserProfile(ctx, connect.NewRequest(&identityv1.CreateUserProfileRequest{}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Update tri-state: set, then clear.
	aliceName := "  alice_1  "
	aliceEmail := "alice@example.com"
	aliceFull := "  Alice  "
	updated, err := owner.client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
		Value: &identityv1.UpdateUserProfileValue{
			Username:    &identityv1.AuthStringPatch{Value: &aliceName},
			Email:       &identityv1.AuthStringPatch{Value: &aliceEmail},
			FullName:    &identityv1.AuthStringPatch{Value: &aliceFull},
			IsOnboarded: &identityv1.AuthBoolPatch{Value: bptr(true)},
			Preference:  &identityv1.AuthJsonPatch{Value: mustStruct(t, map[string]any{"lang": "en"})},
			Interests:   &identityv1.AuthStringListPatch{Values: []string{"music"}},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateUserProfile set: %v", err)
	}
	updatedProfile := updated.Msg.GetProfile()
	if updatedProfile.GetUsername() != "alice_1" || updatedProfile.GetEmail() != "alice@example.com" ||
		updatedProfile.GetFullName() != "Alice" || !updatedProfile.GetIsOnboarded() ||
		updatedProfile.GetPreference().AsMap()["lang"] != "en" ||
		len(updatedProfile.GetInterests()) != 1 || updatedProfile.GetInterests()[0] != "music" {
		t.Fatalf("updated profile = %+v", updatedProfile)
	}
	cleared, err := owner.client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
		Value: &identityv1.UpdateUserProfileValue{
			Email:      &identityv1.AuthStringPatch{},
			Preference: &identityv1.AuthJsonPatch{},
			Interests:  &identityv1.AuthStringListPatch{},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateUserProfile clear: %v", err)
	}
	clearedProfile := cleared.Msg.GetProfile()
	if clearedProfile.Email != nil || clearedProfile.Preference != nil || len(clearedProfile.GetInterests()) != 0 {
		t.Fatalf("cleared profile = %+v", clearedProfile)
	}
	_, err = owner.client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
		Value: &identityv1.UpdateUserProfileValue{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
		Value: &identityv1.UpdateUserProfileValue{
			Username: &identityv1.AuthStringPatch{Value: sptr("bad name")},
		},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
		Value: &identityv1.UpdateUserProfileValue{
			Username: &identityv1.AuthStringPatch{Value: sptr("bob_1")},
		},
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = ghost.client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
		Value: &identityv1.UpdateUserProfileValue{
			FullName: &identityv1.AuthStringPatch{Value: sptr("Ghost")},
		},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Delete profile (cascade-friendly fresh user).
	if _, err := third.client.EnsureUserProfile(ctx, connect.NewRequest(&identityv1.EnsureUserProfileRequest{})); err != nil {
		t.Fatalf("Ensure user_3: %v", err)
	}
	deletedProfile, err := third.client.DeleteUserProfile(ctx, connect.NewRequest(&identityv1.DeleteUserProfileRequest{}))
	if err != nil || !deletedProfile.Msg.GetDeleted() {
		t.Fatalf("DeleteUserProfile = %+v, %v", deletedProfile, err)
	}
	deletedAgain, err := third.client.DeleteUserProfile(ctx, connect.NewRequest(&identityv1.DeleteUserProfileRequest{}))
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("DeleteUserProfile again = %+v, %v", deletedAgain, err)
	}

	// Accounts.
	expiry := clock.Now().Add(time.Hour)
	accessSecret := "access-secret-1"
	refreshSecret := "refresh-secret-1"
	passwordHash := "password-hash-1"
	createdAccount, err := owner.client.CreateUserAccount(ctx, connect.NewRequest(&identityv1.CreateUserAccountRequest{
		Id:                    sptr("acct_1"),
		AccountId:             "provider-account-1",
		ProviderId:            "github",
		Scope:                 sptr("read:user"),
		AccessToken:           &accessSecret,
		RefreshToken:          &refreshSecret,
		PasswordHash:          &passwordHash,
		AccessTokenExpiresAt:  timestamppb.New(expiry),
		RefreshTokenExpiresAt: timestamppb.New(expiry),
	}))
	if err != nil {
		t.Fatalf("CreateUserAccount: %v", err)
	}
	account := createdAccount.Msg.GetAccount()
	if account.GetId() != "acct_1" || account.GetUserId() != "user_1" ||
		account.GetAccountId() != "provider-account-1" || account.GetProviderId() != "github" ||
		account.GetScope() != "read:user" || !account.GetHasAccessToken() ||
		!account.GetHasRefreshToken() || !account.GetHasPasswordHash() ||
		!account.GetAccessTokenExpiresAt().AsTime().Equal(expiry) ||
		!account.GetCreatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("created account = %+v", account)
	}
	accountJSON, err := protojson.Marshal(createdAccount.Msg)
	if err != nil {
		t.Fatalf("marshal account: %v", err)
	}
	for _, secret := range []string{accessSecret, refreshSecret, passwordHash} {
		if strings.Contains(string(accountJSON), secret) {
			t.Fatalf("account response leaked %q", secret)
		}
	}
	_, err = owner.client.CreateUserAccount(ctx, connect.NewRequest(&identityv1.CreateUserAccountRequest{
		Id: sptr("acct_1"), AccountId: "dup", ProviderId: "github",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	clock.Advance(time.Minute)
	secondAccount, err := owner.client.CreateUserAccount(ctx, connect.NewRequest(&identityv1.CreateUserAccountRequest{
		AccountId: "provider-account-2", ProviderId: "google",
	}))
	if err != nil || len(secondAccount.Msg.GetAccount().GetId()) != 12 {
		t.Fatalf("CreateUserAccount second = %+v, %v", secondAccount, err)
	}
	listed, err := owner.client.ListUserAccounts(ctx, connect.NewRequest(&identityv1.ListUserAccountsRequest{}))
	if err != nil || len(listed.Msg.GetItems()) != 2 ||
		listed.Msg.GetItems()[0].GetId() != "acct_1" ||
		listed.Msg.GetItems()[1].GetId() != secondAccount.Msg.GetAccount().GetId() {
		t.Fatalf("ListUserAccounts = %+v, %v", listed, err)
	}
	paged, err := owner.client.ListUserAccounts(ctx, connect.NewRequest(&identityv1.ListUserAccountsRequest{Limit: 1, Offset: 1}))
	if err != nil || len(paged.Msg.GetItems()) != 1 ||
		paged.Msg.GetItems()[0].GetId() != secondAccount.Msg.GetAccount().GetId() {
		t.Fatalf("ListUserAccounts page = %+v, %v", paged, err)
	}
	_, err = owner.client.GetUserAccount(ctx, connect.NewRequest(&identityv1.GetUserAccountRequest{Id: "missing"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = other.client.GetUserAccount(ctx, connect.NewRequest(&identityv1.GetUserAccountRequest{Id: "acct_1"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = other.client.UpdateUserAccount(ctx, connect.NewRequest(&identityv1.UpdateUserAccountRequest{
		Id: "acct_1", Value: &identityv1.UpdateUserAccountValue{
			Scope: &identityv1.AuthStringPatch{Value: sptr("hijack")},
		},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if deleted, err := other.client.DeleteUserAccount(ctx, connect.NewRequest(&identityv1.DeleteUserAccountRequest{Id: "acct_1"})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("cross-user DeleteUserAccount = %+v, %v", deleted, err)
	}
	_, err = owner.client.UpdateUserAccount(ctx, connect.NewRequest(&identityv1.UpdateUserAccountRequest{
		Id: "acct_1", Value: &identityv1.UpdateUserAccountValue{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	updatedAccount, err := owner.client.UpdateUserAccount(ctx, connect.NewRequest(&identityv1.UpdateUserAccountRequest{
		Id: "acct_1",
		Value: &identityv1.UpdateUserAccountValue{
			AccessToken:          &identityv1.AuthStringPatch{},
			PasswordHash:         &identityv1.AuthStringPatch{},
			AccessTokenExpiresAt: &identityv1.AuthTimestampPatch{},
			Scope:                &identityv1.AuthStringPatch{Value: sptr("write")},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateUserAccount: %v", err)
	}
	if updatedAccount.Msg.GetAccount().GetHasAccessToken() || updatedAccount.Msg.GetAccount().GetHasPasswordHash() ||
		updatedAccount.Msg.GetAccount().AccessTokenExpiresAt != nil ||
		updatedAccount.Msg.GetAccount().GetScope() != "write" {
		t.Fatalf("updated account = %+v", updatedAccount.Msg.GetAccount())
	}
	_, err = ghost.client.CreateUserAccount(ctx, connect.NewRequest(&identityv1.CreateUserAccountRequest{
		AccountId: "a", ProviderId: "p",
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if deleted, err := owner.client.DeleteUserAccount(ctx, connect.NewRequest(&identityv1.DeleteUserAccountRequest{Id: "acct_1"})); err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteUserAccount = %+v, %v", deleted, err)
	}
	if deleted, err := owner.client.DeleteUserAccount(ctx, connect.NewRequest(&identityv1.DeleteUserAccountRequest{Id: "acct_1"})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteUserAccount again = %+v, %v", deleted, err)
	}
}

func TestAuthPGSessionsVerificationsPasskeysTwoFactor(t *testing.T) {
	resetAuthDatabase(t)
	ctx := authTestContext(t)
	clock := newAuthMutableClock(time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC))
	svc := app.NewAuthService(testDB, app.WithAuthClock(clock.Now))
	owner := startAuthServer(t, svc, testActor(t, "user_1", "ws_ignored"), clock.Now)
	other := startAuthServer(t, svc, testActor(t, "user_2", ""), clock.Now)
	ghost := startAuthServer(t, svc, testActor(t, "ghost", ""), clock.Now)

	for server, input := range map[authTestServer]*identityv1.CreateUserProfileRequest{
		owner: {Email: sptr("alice@example.com")},
		other: {Email: sptr("bob@example.com")},
	} {
		if _, err := server.client.CreateUserProfile(ctx, connect.NewRequest(input)); err != nil {
			t.Fatalf("seed profile: %v", err)
		}
	}

	// Auth sessions.
	createdSession, err := owner.client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{
		Id:             sptr("sess_1"),
		Token:          "session-token-1",
		ExpiresAt:      timestamppb.New(clock.Now().Add(time.Hour)),
		IpAddress:      sptr("127.0.0.1"),
		UserAgent:      sptr("agent"),
		ImpersonatedBy: sptr("admin_1"),
	}))
	if err != nil {
		t.Fatalf("CreateAuthSession: %v", err)
	}
	session := createdSession.Msg.GetSession()
	if session.GetId() != "sess_1" || session.GetUserId() != "user_1" || session.GetExpired() ||
		session.GetIpAddress() != "127.0.0.1" || session.GetUserAgent() != "agent" ||
		session.GetImpersonatedBy() != "admin_1" {
		t.Fatalf("created session = %+v", session)
	}
	sessionJSON, err := protojson.Marshal(createdSession.Msg)
	if err != nil || strings.Contains(string(sessionJSON), "session-token-1") {
		t.Fatalf("session response leaked token: %s, %v", sessionJSON, err)
	}
	clock.Advance(2 * time.Hour)
	expired, err := owner.client.GetAuthSession(ctx, connect.NewRequest(&identityv1.GetAuthSessionRequest{Id: "sess_1"}))
	if err != nil || !expired.Msg.GetSession().GetExpired() {
		t.Fatalf("expired GetAuthSession = %+v, %v", expired, err)
	}
	activeSession, err := owner.client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{
		Token: "session-token-2", ExpiresAt: timestamppb.New(clock.Now().Add(time.Hour)),
	}))
	if err != nil || activeSession.Msg.GetSession().GetExpired() {
		t.Fatalf("active CreateAuthSession = %+v, %v", activeSession, err)
	}
	expiredSession, err := owner.client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{
		Token: "session-token-3", ExpiresAt: timestamppb.New(clock.Now().Add(-time.Second)),
	}))
	if err != nil || !expiredSession.Msg.GetSession().GetExpired() {
		t.Fatalf("expired CreateAuthSession = %+v, %v", expiredSession, err)
	}
	otherActive, err := other.client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{
		Id: sptr("sess_other_active"), Token: "session-token-other",
		ExpiresAt: timestamppb.New(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("CreateAuthSession other: %v", err)
	}
	if _, err := other.client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{
		Id: sptr("sess_other_expired"), Token: "session-token-other-expired",
		ExpiresAt: timestamppb.New(clock.Now().Add(-time.Second)),
	})); err != nil {
		t.Fatalf("CreateAuthSession other expired: %v", err)
	}
	sessions, err := owner.client.ListAuthSessions(ctx, connect.NewRequest(&identityv1.ListAuthSessionsRequest{}))
	if err != nil || len(sessions.Msg.GetItems()) != 3 {
		t.Fatalf("ListAuthSessions = %+v, %v", sessions, err)
	}
	sessionPage, err := owner.client.ListAuthSessions(ctx, connect.NewRequest(&identityv1.ListAuthSessionsRequest{Limit: 1, Offset: 1}))
	if err != nil || len(sessionPage.Msg.GetItems()) != 1 {
		t.Fatalf("ListAuthSessions page = %+v, %v", sessionPage, err)
	}
	_, err = other.client.GetAuthSession(ctx, connect.NewRequest(&identityv1.GetAuthSessionRequest{Id: "sess_1"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{
		Id: "sess_1", Value: &identityv1.UpdateAuthSessionValue{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	updatedSession, err := owner.client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{
		Id: "sess_1",
		Value: &identityv1.UpdateAuthSessionValue{
			Token:     sptr("session-token-1-rotated"),
			ExpiresAt: timestamppb.New(clock.Now().Add(3 * time.Hour)),
			IpAddress: &identityv1.AuthStringPatch{},
		},
	}))
	if err != nil || updatedSession.Msg.GetSession().GetExpired() || updatedSession.Msg.GetSession().IpAddress != nil {
		t.Fatalf("UpdateAuthSession = %+v, %v", updatedSession, err)
	}
	_, err = other.client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{
		Id: "sess_1", Value: &identityv1.UpdateAuthSessionValue{Token: sptr("stolen")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	purged, err := owner.client.PurgeExpiredAuthSessions(ctx, connect.NewRequest(&identityv1.PurgeExpiredAuthSessionsRequest{}))
	if err != nil || purged.Msg.GetDeleted() != 1 {
		t.Fatalf("PurgeExpiredAuthSessions = %+v, %v", purged, err)
	}
	otherSessions, err := other.client.ListAuthSessions(ctx, connect.NewRequest(&identityv1.ListAuthSessionsRequest{}))
	if err != nil || len(otherSessions.Msg.GetItems()) != 2 {
		t.Fatalf("other sessions after owner purge = %+v, %v", otherSessions, err)
	}
	if revoked, err := owner.client.RevokeAuthSession(ctx, connect.NewRequest(&identityv1.RevokeAuthSessionRequest{Id: "sess_1"})); err != nil || !revoked.Msg.GetDeleted() {
		t.Fatalf("RevokeAuthSession = %+v, %v", revoked, err)
	}
	if revokedAgain, err := owner.client.RevokeAuthSession(ctx, connect.NewRequest(&identityv1.RevokeAuthSessionRequest{Id: "sess_1"})); err != nil || revokedAgain.Msg.GetDeleted() {
		t.Fatalf("RevokeAuthSession again = %+v, %v", revokedAgain, err)
	}
	revokedAll, err := owner.client.RevokeAllAuthSessions(ctx, connect.NewRequest(&identityv1.RevokeAllAuthSessionsRequest{}))
	if err != nil || revokedAll.Msg.GetDeleted() != 1 {
		t.Fatalf("RevokeAllAuthSessions = %+v, %v", revokedAll, err)
	}

	// Verifications.
	_, err = owner.client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
		Identifier: "reset-password:abc", Value: "user_2",
		ExpiresAt: timestamppb.New(clock.Now().Add(time.Hour)),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	v1, err := owner.client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
		Id:         sptr("ver_1"),
		Identifier: "reset-password:abc",
		Value:      "user_1",
		ExpiresAt:  timestamppb.New(clock.Now().Add(time.Hour)),
	}))
	if err != nil || v1.Msg.GetVerification().GetIdentifier() != "reset-password:abc" {
		t.Fatalf("CreateUserVerification = %+v, %v", v1, err)
	}
	v1JSON, _ := protojson.Marshal(v1.Msg)
	if strings.Contains(string(v1JSON), "user_1") {
		t.Fatalf("verification response leaked value: %s", v1JSON)
	}
	v2, err := owner.client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
		Id: sptr("ver_2"), Identifier: "email-otp-alice@example.com", Value: "hash:0",
		ExpiresAt: timestamppb.New(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("CreateUserVerification v2: %v", err)
	}
	vOther, err := other.client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
		Id: sptr("ver_other"), Identifier: "magic-link-xyz", Value: `{"email":"bob@example.com"}`,
		ExpiresAt: timestamppb.New(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("CreateUserVerification other: %v", err)
	}
	ownerVerifications, err := owner.client.ListUserVerifications(ctx, connect.NewRequest(&identityv1.ListUserVerificationsRequest{}))
	if err != nil || len(ownerVerifications.Msg.GetItems()) != 2 {
		t.Fatalf("ListUserVerifications owner = %+v, %v", ownerVerifications, err)
	}
	for _, item := range ownerVerifications.Msg.GetItems() {
		if item.GetId() == "ver_other" {
			t.Fatal("owner verification list leaked other user's row")
		}
	}
	verificationPage, err := owner.client.ListUserVerifications(ctx, connect.NewRequest(&identityv1.ListUserVerificationsRequest{Limit: 1, Offset: 1}))
	if err != nil || len(verificationPage.Msg.GetItems()) != 1 {
		t.Fatalf("ListUserVerifications page = %+v, %v", verificationPage, err)
	}
	_, err = owner.client.GetUserVerification(ctx, connect.NewRequest(&identityv1.GetUserVerificationRequest{Id: "ver_other"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.UpdateUserVerification(ctx, connect.NewRequest(&identityv1.UpdateUserVerificationRequest{
		Id: "ver_other", Value: &identityv1.UpdateUserVerificationValue{Value: sptr("user_1")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if deleted, err := owner.client.DeleteUserVerification(ctx, connect.NewRequest(&identityv1.DeleteUserVerificationRequest{Id: "ver_other"})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("cross-user DeleteUserVerification = %+v, %v", deleted, err)
	}
	_, err = owner.client.UpdateUserVerification(ctx, connect.NewRequest(&identityv1.UpdateUserVerificationRequest{
		Id: "ver_2",
		Value: &identityv1.UpdateUserVerificationValue{
			Identifier: sptr("email-otp-bob@example.com"), Value: sptr("user_2"),
		},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = owner.client.UpdateUserVerification(ctx, connect.NewRequest(&identityv1.UpdateUserVerificationRequest{
		Id: "ver_2", Value: &identityv1.UpdateUserVerificationValue{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	updatedVerification, err := owner.client.UpdateUserVerification(ctx, connect.NewRequest(&identityv1.UpdateUserVerificationRequest{
		Id: "ver_2",
		Value: &identityv1.UpdateUserVerificationValue{
			Identifier: sptr("sign-in-otp-alice@example.com"),
		},
	}))
	if err != nil || updatedVerification.Msg.GetVerification().GetIdentifier() != "sign-in-otp-alice@example.com" {
		t.Fatalf("UpdateUserVerification = %+v, %v", updatedVerification, err)
	}
	consumed, err := owner.client.ConsumeUserVerification(ctx, connect.NewRequest(&identityv1.ConsumeUserVerificationRequest{
		Identifier: "reset-password:abc",
	}))
	if err != nil || !consumed.Msg.GetConsumed() || consumed.Msg.GetVerification().GetId() != v1.Msg.GetVerification().GetId() {
		t.Fatalf("ConsumeUserVerification = %+v, %v", consumed, err)
	}
	consumedAgain, err := owner.client.ConsumeUserVerification(ctx, connect.NewRequest(&identityv1.ConsumeUserVerificationRequest{
		Identifier: "reset-password:abc",
	}))
	if err != nil || consumedAgain.Msg.GetConsumed() {
		t.Fatalf("second ConsumeUserVerification = %+v, %v", consumedAgain, err)
	}
	notOwnedConsume, err := owner.client.ConsumeUserVerification(ctx, connect.NewRequest(&identityv1.ConsumeUserVerificationRequest{
		Identifier: "magic-link-xyz",
	}))
	if err != nil || notOwnedConsume.Msg.GetConsumed() {
		t.Fatalf("cross-user ConsumeUserVerification = %+v, %v", notOwnedConsume, err)
	}
	if still, err := other.client.GetUserVerification(ctx, connect.NewRequest(&identityv1.GetUserVerificationRequest{Id: vOther.Msg.GetVerification().GetId()})); err != nil || still.Msg.GetVerification() == nil {
		t.Fatalf("cross-user consume removed row: %+v, %v", still, err)
	}
	if _, err := owner.client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
		Id: sptr("ver_expired"), Identifier: "expired-alice@example.com", Value: "user_1",
		ExpiresAt: timestamppb.New(clock.Now().Add(-time.Second)),
	})); err != nil {
		t.Fatalf("Create expired verification: %v", err)
	}
	expiredConsume, err := owner.client.ConsumeUserVerification(ctx, connect.NewRequest(&identityv1.ConsumeUserVerificationRequest{
		Identifier: "expired-alice@example.com",
	}))
	if err != nil || expiredConsume.Msg.GetConsumed() {
		t.Fatalf("consume expired verification = %+v, %v", expiredConsume, err)
	}
	_ = v2

	// Passkeys.
	createdPasskey, err := owner.client.CreatePasskey(ctx, connect.NewRequest(&identityv1.CreatePasskeyRequest{
		Id:           sptr("pk_1"),
		CredentialId: "cred-1",
		PublicKey:    "public-key-1",
		Counter:      i32ptr(0),
		DeviceType:   sptr("singleDevice"),
		BackedUp:     bptr(true),
		Transports:   sptr("usb,nfc"),
		Aaguid:       sptr("aaguid-1"),
		Name:         sptr("Laptop"),
	}))
	if err != nil {
		t.Fatalf("CreatePasskey: %v", err)
	}
	passkey := createdPasskey.Msg.GetPasskey()
	if passkey.GetId() != "pk_1" || passkey.GetUserId() != "user_1" || passkey.GetCredentialId() != "cred-1" ||
		passkey.GetPublicKey() != "public-key-1" || passkey.GetCounter() != 0 ||
		passkey.GetDeviceType() != "singleDevice" || !passkey.GetBackedUp() ||
		passkey.GetTransports() != "usb,nfc" || passkey.GetAaguid() != "aaguid-1" ||
		passkey.GetName() != "Laptop" || passkey.GetCreatedAt().AsTime().Before(clock.Now().Add(-10*time.Minute)) {
		t.Fatalf("created passkey = %+v", passkey)
	}
	_, err = other.client.CreatePasskey(ctx, connect.NewRequest(&identityv1.CreatePasskeyRequest{
		CredentialId: "cred-1", PublicKey: "other",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = ghost.client.CreatePasskey(ctx, connect.NewRequest(&identityv1.CreatePasskeyRequest{
		CredentialId: "cred-ghost", PublicKey: "pk",
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = other.client.GetPasskey(ctx, connect.NewRequest(&identityv1.GetPasskeyRequest{Id: "pk_1"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.UpdatePasskey(ctx, connect.NewRequest(&identityv1.UpdatePasskeyRequest{
		Id: "pk_1", Value: &identityv1.UpdatePasskeyValue{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	updatedPasskey, err := owner.client.UpdatePasskey(ctx, connect.NewRequest(&identityv1.UpdatePasskeyRequest{
		Id: "pk_1",
		Value: &identityv1.UpdatePasskeyValue{
			Name:     &identityv1.AuthStringPatch{Value: sptr("Desktop")},
			Counter:  &identityv1.AuthInt32Patch{Value: i32ptr(5)},
			BackedUp: &identityv1.AuthBoolPatch{},
		},
	}))
	if err != nil || updatedPasskey.Msg.GetPasskey().GetName() != "Desktop" ||
		updatedPasskey.Msg.GetPasskey().GetCounter() != 5 || updatedPasskey.Msg.GetPasskey().BackedUp != nil {
		t.Fatalf("UpdatePasskey = %+v, %v", updatedPasskey, err)
	}
	listedPasskeys, err := owner.client.ListPasskeys(ctx, connect.NewRequest(&identityv1.ListPasskeysRequest{}))
	if err != nil || len(listedPasskeys.Msg.GetItems()) != 1 || listedPasskeys.Msg.GetItems()[0].GetId() != "pk_1" {
		t.Fatalf("ListPasskeys = %+v, %v", listedPasskeys, err)
	}
	if deleted, err := other.client.DeletePasskey(ctx, connect.NewRequest(&identityv1.DeletePasskeyRequest{Id: "pk_1"})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("cross-user DeletePasskey = %+v, %v", deleted, err)
	}
	if deleted, err := owner.client.DeletePasskey(ctx, connect.NewRequest(&identityv1.DeletePasskeyRequest{Id: "pk_1"})); err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeletePasskey = %+v, %v", deleted, err)
	}

	// Two-factor.
	initialTwoFactor, err := owner.client.GetTwoFactor(ctx, connect.NewRequest(&identityv1.GetTwoFactorRequest{}))
	if err != nil || initialTwoFactor.Msg.GetTwoFactor().GetConfigured() || initialTwoFactor.Msg.GetTwoFactor().GetEnabled() {
		t.Fatalf("GetTwoFactor initial = %+v, %v", initialTwoFactor, err)
	}
	setTwoFactor, err := owner.client.SetTwoFactor(ctx, connect.NewRequest(&identityv1.SetTwoFactorRequest{
		Secret: "secret-1", BackupCodes: "backup-codes-1",
	}))
	if err != nil {
		t.Fatalf("SetTwoFactor: %v", err)
	}
	twoFactor := setTwoFactor.Msg.GetTwoFactor()
	if !twoFactor.GetConfigured() || !twoFactor.GetEnabled() || !twoFactor.GetHasSecret() || !twoFactor.GetHasBackupCodes() {
		t.Fatalf("SetTwoFactor = %+v", twoFactor)
	}
	twoFactorJSON, _ := protojson.Marshal(setTwoFactor.Msg)
	for _, secret := range []string{"secret-1", "backup-codes-1"} {
		if strings.Contains(string(twoFactorJSON), secret) {
			t.Fatalf("two factor response leaked %q: %s", secret, twoFactorJSON)
		}
	}
	ownerProfile, err := owner.client.GetUserProfile(ctx, connect.NewRequest(&identityv1.GetUserProfileRequest{}))
	if err != nil || !ownerProfile.Msg.GetProfile().GetTwoFactorEnabled() {
		t.Fatalf("profile two_factor_enabled = %+v, %v", ownerProfile, err)
	}
	otherTwoFactor, err := other.client.GetTwoFactor(ctx, connect.NewRequest(&identityv1.GetTwoFactorRequest{}))
	if err != nil || otherTwoFactor.Msg.GetTwoFactor().GetConfigured() || otherTwoFactor.Msg.GetTwoFactor().GetEnabled() {
		t.Fatalf("other GetTwoFactor = %+v, %v", otherTwoFactor, err)
	}
	_, err = ghost.client.GetTwoFactor(ctx, connect.NewRequest(&identityv1.GetTwoFactorRequest{}))
	requireCode(t, err, connect.CodeNotFound)
	otherDelete, err := other.client.DeleteTwoFactor(ctx, connect.NewRequest(&identityv1.DeleteTwoFactorRequest{}))
	if err != nil || otherDelete.Msg.GetDeleted() != 0 || otherDelete.Msg.GetEnabled() {
		t.Fatalf("other DeleteTwoFactor = %+v, %v", otherDelete, err)
	}
	ownerDelete, err := owner.client.DeleteTwoFactor(ctx, connect.NewRequest(&identityv1.DeleteTwoFactorRequest{}))
	if err != nil || ownerDelete.Msg.GetDeleted() != 1 || ownerDelete.Msg.GetEnabled() {
		t.Fatalf("DeleteTwoFactor = %+v, %v", ownerDelete, err)
	}
	afterDelete, err := owner.client.GetTwoFactor(ctx, connect.NewRequest(&identityv1.GetTwoFactorRequest{}))
	if err != nil || afterDelete.Msg.GetTwoFactor().GetConfigured() || afterDelete.Msg.GetTwoFactor().GetEnabled() {
		t.Fatalf("GetTwoFactor after delete = %+v, %v", afterDelete, err)
	}
	_ = otherActive
}
