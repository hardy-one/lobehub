package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
)

func TestOauthServerHandlerPGAuthCodeAndTokens(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE oidc_interactions, oidc_sessions RESTART IDENTITY CASCADE`)
	insertUser(t, "oauth_api_u1")
	insertUser(t, "oauth_api_u2")
	insertOAuthAPIClient(t, "oauth_api_c1", "oauth_api_u1", nil, true, false)
	insertOAuthAPIClient(t, "oauth_api_c2", "oauth_api_u1", nil, true, false)
	insertOAuthAPIClient(t, "oauth_api_c_other", "oauth_api_u2", nil, true, false)

	clock := newMutableClock(time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC))
	svc := newOAuthAPIService(t, clock)
	owner := startOAuthAPIClient(t, svc, testActor(t, "oauth_api_u1", ""))
	other := startOAuthAPIClient(t, svc, testActor(t, "oauth_api_u2", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Missing expires_at is rejected as InvalidArgument.
	if _, err := owner.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
		ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("CreateAuthorizationCode without expires_at succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeInvalidArgument)
	}

	created, err := owner.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
		ClientId:  "oauth_api_c1",
		GrantId:   "oauth_api_grant_1",
		Data:      mustStruct(t, map[string]any{"scope": "openid profile"}),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(5 * time.Minute)),
	}))
	if err != nil {
		t.Fatalf("CreateAuthorizationCode: %v", err)
	}
	codeMsg := created.Msg
	if !strings.HasPrefix(codeMsg.GetCode(), "lob_ac_") || codeMsg.GetRecord() == nil ||
		len(codeMsg.GetRecord().GetId()) != 64 || codeMsg.GetRecord().GetId() == codeMsg.GetCode() ||
		codeMsg.GetRecord().GetUserId() != "oauth_api_u1" || codeMsg.GetRecord().GetClientId() != "oauth_api_c1" ||
		codeMsg.GetRecord().GetGrantId() != "oauth_api_grant_1" ||
		codeMsg.GetRecord().GetData().AsMap()["scope"] != "openid profile" {
		t.Fatalf("created code = %+v", codeMsg)
	}
	if count := countOAuthAPIRows(t, "oidc_authorization_codes", "id", codeMsg.GetCode()); count != 0 {
		t.Fatalf("plaintext code stored as id: %d", count)
	}
	if count := countOAuthAPIRows(t, "oidc_authorization_codes", "id", codeMsg.GetRecord().GetId()); count != 1 {
		t.Fatalf("hashed code id row count = %d", count)
	}

	if _, err := other.ConsumeAuthorizationCode(ctx, connect.NewRequest(&identityv1.ConsumeAuthorizationCodeRequest{
		Code: codeMsg.GetCode(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("cross-user ConsumeAuthorizationCode succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.ConsumeAuthorizationCode(ctx, connect.NewRequest(&identityv1.ConsumeAuthorizationCodeRequest{
		Code: codeMsg.GetCode(), ClientId: "oauth_api_c2",
	})); err == nil {
		t.Fatal("wrong-client ConsumeAuthorizationCode succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	consumed, err := owner.ConsumeAuthorizationCode(ctx, connect.NewRequest(&identityv1.ConsumeAuthorizationCodeRequest{
		Code: codeMsg.GetCode(), ClientId: "oauth_api_c1",
	}))
	if err != nil {
		t.Fatalf("ConsumeAuthorizationCode: %v", err)
	}
	if consumed.Msg.GetRecord().GetConsumedAt() == nil ||
		!consumed.Msg.GetRecord().GetConsumedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("consumed record = %+v", consumed.Msg.GetRecord())
	}
	consumeJSON, _ := protojson.Marshal(consumed.Msg)
	if strings.Contains(string(consumeJSON), codeMsg.GetCode()) {
		t.Fatal("ConsumeAuthorizationCode response leaked the plaintext code")
	}
	_, replayErr := owner.ConsumeAuthorizationCode(ctx, connect.NewRequest(&identityv1.ConsumeAuthorizationCodeRequest{
		Code: codeMsg.GetCode(), ClientId: "oauth_api_c1",
	}))
	if replayErr == nil {
		t.Fatal("replayed ConsumeAuthorizationCode succeeded")
	}
	if got := requireOAuthAPICode(t, replayErr, connect.CodeFailedPrecondition); got.Message() != "authorization code already consumed" {
		t.Fatalf("replay message = %q", got.Message())
	}
	if count := countOAuthAPIRows(t, "oidc_authorization_codes", "id", codeMsg.GetRecord().GetId()); count != 0 {
		t.Fatalf("replayed reused code row should be revoked, count=%d", count)
	}

	// Expired authorization code.
	shortCode, err := owner.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
		ClientId:  "oauth_api_c1",
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(30 * time.Second)),
	}))
	if err != nil {
		t.Fatalf("CreateAuthorizationCode short: %v", err)
	}
	clock.Advance(30 * time.Second)
	if _, err := owner.ConsumeAuthorizationCode(ctx, connect.NewRequest(&identityv1.ConsumeAuthorizationCodeRequest{
		Code: shortCode.Msg.GetCode(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("expired ConsumeAuthorizationCode succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "authorization code expired" {
			t.Fatalf("expired code message = %q", got.Message())
		}
	}

	// Access token issue / validate / revoke / expiry.
	access, err := owner.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
		ClientId:  "oauth_api_c1",
		GrantId:   "oauth_api_grant_2",
		Data:      mustStruct(t, map[string]any{"scope": "openid"}),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(5 * time.Minute)),
	}))
	if err != nil {
		t.Fatalf("IssueAccessToken: %v", err)
	}
	atMsg := access.Msg
	if !strings.HasPrefix(atMsg.GetAccessToken(), "lob_at_") || len(atMsg.GetRecord().GetId()) != 64 ||
		atMsg.GetRecord().GetId() == atMsg.GetAccessToken() {
		t.Fatalf("issued access token = %+v", atMsg)
	}
	if count := countOAuthAPIRows(t, "oidc_access_tokens", "id", atMsg.GetAccessToken()); count != 0 {
		t.Fatal("plaintext access token stored as id")
	}
	validated, err := owner.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: atMsg.GetAccessToken(), ClientId: "oauth_api_c1",
	}))
	if err != nil || !validated.Msg.GetActive() || validated.Msg.GetRecord().GetId() != atMsg.GetRecord().GetId() {
		t.Fatalf("ValidateAccessToken = %+v, %v", validated, err)
	}
	validateJSON, _ := protojson.Marshal(validated.Msg)
	if strings.Contains(string(validateJSON), atMsg.GetAccessToken()) {
		t.Fatal("ValidateAccessToken leaked the plaintext token")
	}
	if _, err := owner.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: atMsg.GetAccessToken(), ClientId: "oauth_api_c2",
	})); err == nil {
		t.Fatal("wrong-client ValidateAccessToken succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := other.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: atMsg.GetAccessToken(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("cross-user ValidateAccessToken succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if revoked, err := owner.RevokeAccessToken(ctx, connect.NewRequest(&identityv1.RevokeAccessTokenRequest{
		Token: atMsg.GetAccessToken(), ClientId: "oauth_api_c2",
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("wrong-client RevokeAccessToken = %+v, %v", revoked, err)
	}
	if revoked, err := other.RevokeAccessToken(ctx, connect.NewRequest(&identityv1.RevokeAccessTokenRequest{
		Token: atMsg.GetAccessToken(), ClientId: "oauth_api_c1",
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("cross-user RevokeAccessToken = %+v, %v", revoked, err)
	}
	if revoked, err := owner.RevokeAccessToken(ctx, connect.NewRequest(&identityv1.RevokeAccessTokenRequest{
		Token: atMsg.GetAccessToken(), ClientId: "oauth_api_c1",
	})); err != nil || !revoked.Msg.GetRevoked() {
		t.Fatalf("RevokeAccessToken = %+v, %v", revoked, err)
	}
	if _, err := owner.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: atMsg.GetAccessToken(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("revoked access token validated")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}

	expiringAccess, err := owner.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
		ClientId:  "oauth_api_c1",
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(time.Minute)),
	}))
	if err != nil {
		t.Fatalf("IssueAccessToken expiring: %v", err)
	}
	clock.Advance(time.Minute)
	inactive, err := owner.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: expiringAccess.Msg.GetAccessToken(), ClientId: "oauth_api_c1",
	}))
	if err != nil || inactive.Msg.GetActive() || inactive.Msg.GetRecord().GetId() != expiringAccess.Msg.GetRecord().GetId() {
		t.Fatalf("expired ValidateAccessToken = %+v, %v", inactive, err)
	}

	// Refresh token issue / validate / rotate / grace / reuse / revoke / expiry.
	refresh, err := owner.IssueRefreshToken(ctx, connect.NewRequest(&identityv1.IssueRefreshTokenRequest{
		ClientId:  "oauth_api_c1",
		GrantId:   "oauth_api_grant_3",
		Data:      mustStruct(t, map[string]any{"scope": "offline_access"}),
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("IssueRefreshToken: %v", err)
	}
	rtMsg := refresh.Msg
	if !strings.HasPrefix(rtMsg.GetRefreshToken(), "lob_rt_") || len(rtMsg.GetRecord().GetId()) != 64 ||
		rtMsg.GetRecord().GetId() == rtMsg.GetRefreshToken() {
		t.Fatalf("issued refresh token = %+v", rtMsg)
	}
	if count := countOAuthAPIRows(t, "oidc_refresh_tokens", "id", rtMsg.GetRefreshToken()); count != 0 {
		t.Fatal("plaintext refresh token stored as id")
	}
	rtValidated, err := owner.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
		Token: rtMsg.GetRefreshToken(), ClientId: "oauth_api_c1",
	}))
	if err != nil || !rtValidated.Msg.GetActive() {
		t.Fatalf("ValidateRefreshToken = %+v, %v", rtValidated, err)
	}
	rtValidateJSON, _ := protojson.Marshal(rtValidated.Msg)
	if strings.Contains(string(rtValidateJSON), rtMsg.GetRefreshToken()) {
		t.Fatal("ValidateRefreshToken leaked the plaintext token")
	}
	if _, err := owner.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
		Token: rtMsg.GetRefreshToken(), ClientId: "oauth_api_c2",
	})); err == nil {
		t.Fatal("wrong-client ValidateRefreshToken succeeded")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	rotated, err := owner.RotateRefreshToken(ctx, connect.NewRequest(&identityv1.RotateRefreshTokenRequest{
		Token: rtMsg.GetRefreshToken(), ClientId: "oauth_api_c1",
	}))
	if err != nil {
		t.Fatalf("RotateRefreshToken: %v", err)
	}
	firstConsumedAt := clock.Now()
	newToken := rotated.Msg.GetRefreshToken()
	if !strings.HasPrefix(newToken, "lob_rt_") || newToken == rtMsg.GetRefreshToken() ||
		rotated.Msg.GetRecord().GetConsumedAt() != nil ||
		rotated.Msg.GetRecord().GetGrantId() != "oauth_api_grant_3" ||
		rotated.Msg.GetRecord().GetData().AsMap()["scope"] != "offline_access" {
		t.Fatalf("rotated refresh token = %+v", rotated.Msg)
	}
	rotateJSON, _ := protojson.Marshal(rotated.Msg)
	if strings.Contains(string(rotateJSON), rtMsg.GetRefreshToken()) {
		t.Fatal("RotateRefreshToken response leaked the previous plaintext token")
	}
	if grace, err := owner.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
		Token: rtMsg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err != nil || !grace.Msg.GetActive() || grace.Msg.GetRecord().GetConsumedAt() == nil {
		t.Fatalf("old refresh token inside grace = %+v, %v", grace, err)
	}
	clock.Set(firstConsumedAt.Add(180*time.Second + time.Nanosecond))
	if past, err := owner.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
		Token: rtMsg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err != nil || past.Msg.GetActive() {
		t.Fatalf("old refresh token past grace = %+v, %v", past, err)
	}
	familyAccess, err := owner.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
		ClientId:  "oauth_api_c1",
		GrantId:   "oauth_api_grant_3",
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("IssueAccessToken for refresh family: %v", err)
	}
	if _, err := owner.RotateRefreshToken(ctx, connect.NewRequest(&identityv1.RotateRefreshTokenRequest{
		Token: rtMsg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("reuse RotateRefreshToken succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "refresh token reuse detected" {
			t.Fatalf("reuse message = %q", got.Message())
		}
	}
	if _, err := owner.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
		Token: newToken, ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("family refresh token survived reuse revocation")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
		Token: familyAccess.Msg.GetAccessToken(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("family access token survived reuse revocation")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}

	// Expired refresh token.
	expiringRefresh, err := owner.IssueRefreshToken(ctx, connect.NewRequest(&identityv1.IssueRefreshTokenRequest{
		ClientId:  "oauth_api_c1",
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(30 * time.Second)),
	}))
	if err != nil {
		t.Fatalf("IssueRefreshToken expiring: %v", err)
	}
	clock.Advance(30 * time.Second)
	if expired, err := owner.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
		Token: expiringRefresh.Msg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err != nil || expired.Msg.GetActive() {
		t.Fatalf("expired refresh token validate = %+v, %v", expired, err)
	}
	if _, err := owner.RotateRefreshToken(ctx, connect.NewRequest(&identityv1.RotateRefreshTokenRequest{
		Token: expiringRefresh.Msg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("expired RotateRefreshToken succeeded")
	} else {
		got := requireOAuthAPICode(t, err, connect.CodeFailedPrecondition)
		if got.Message() != "refresh token expired" {
			t.Fatalf("expired refresh message = %q", got.Message())
		}
	}

	// Refresh token revoke isolation.
	revokableRefresh, err := owner.IssueRefreshToken(ctx, connect.NewRequest(&identityv1.IssueRefreshTokenRequest{
		ClientId:  "oauth_api_c1",
		ExpiresAt: oauthAPITimestamp(clock.Now().Add(time.Hour)),
	}))
	if err != nil {
		t.Fatalf("IssueRefreshToken revokable: %v", err)
	}
	if revoked, err := owner.RevokeRefreshToken(ctx, connect.NewRequest(&identityv1.RevokeRefreshTokenRequest{
		Token: revokableRefresh.Msg.GetRefreshToken(), ClientId: "oauth_api_c2",
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("wrong-client RevokeRefreshToken = %+v, %v", revoked, err)
	}
	if revoked, err := other.RevokeRefreshToken(ctx, connect.NewRequest(&identityv1.RevokeRefreshTokenRequest{
		Token: revokableRefresh.Msg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err != nil || revoked.Msg.GetRevoked() {
		t.Fatalf("cross-user RevokeRefreshToken = %+v, %v", revoked, err)
	}
	if revoked, err := owner.RevokeRefreshToken(ctx, connect.NewRequest(&identityv1.RevokeRefreshTokenRequest{
		Token: revokableRefresh.Msg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err != nil || !revoked.Msg.GetRevoked() {
		t.Fatalf("RevokeRefreshToken = %+v, %v", revoked, err)
	}
	if _, err := owner.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
		Token: revokableRefresh.Msg.GetRefreshToken(), ClientId: "oauth_api_c1",
	})); err == nil {
		t.Fatal("revoked refresh token validated")
	} else {
		requireOAuthAPICode(t, err, connect.CodeNotFound)
	}
}
