package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
)

func TestOauthServerHandlerPGCleanupExpiredArtifacts(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE oidc_interactions, oidc_sessions RESTART IDENTITY CASCADE`)
	insertUser(t, "oauth_clean_owner")
	insertUser(t, "oauth_clean_other")
	insertOAuthAPIClient(t, "oauth_clean_c1", "oauth_clean_owner", nil, true, false)
	insertOAuthAPIClient(t, "oauth_clean_c_other", "oauth_clean_other", nil, true, false)

	clock := newMutableClock(time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC))
	svc := newOAuthAPIService(t, clock)
	owner := startOAuthAPIClient(t, svc, testActor(t, "oauth_clean_owner", ""))
	other := startOAuthAPIClient(t, svc, testActor(t, "oauth_clean_other", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	short := oauthAPITimestamp(clock.Now().Add(30 * time.Second))
	long := oauthAPITimestamp(clock.Now().Add(time.Hour))

	// Expired artifacts for the owner.
	if _, err := owner.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: short,
	})); err != nil {
		t.Fatalf("CreateAuthorizationCode short: %v", err)
	}
	if _, err := owner.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: short,
	})); err != nil {
		t.Fatalf("IssueAccessToken short: %v", err)
	}
	if _, err := owner.IssueRefreshToken(ctx, connect.NewRequest(&identityv1.IssueRefreshTokenRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: short,
	})); err != nil {
		t.Fatalf("IssueRefreshToken short: %v", err)
	}
	if _, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: short,
	})); err != nil {
		t.Fatalf("UpsertGrant short: %v", err)
	}
	if _, err := owner.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
		ClientId: "oauth_clean_c1", Scopes: []string{"openid"}, ExpiresAt: short,
	})); err != nil {
		t.Fatalf("GrantConsent short: %v", err)
	}
	if _, err := owner.CreateInteraction(ctx, connect.NewRequest(&identityv1.CreateInteractionRequest{
		ExpiresAt: short,
	})); err != nil {
		t.Fatalf("CreateInteraction short: %v", err)
	}
	if _, err := owner.CreateOauthSession(ctx, connect.NewRequest(&identityv1.CreateOauthSessionRequest{
		ExpiresAt: short,
	})); err != nil {
		t.Fatalf("CreateOauthSession short: %v", err)
	}
	if _, err := owner.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: short,
	})); err != nil {
		t.Fatalf("CreateDeviceCode short: %v", err)
	}

	// Unexpired artifacts for the owner must survive.
	if _, err := owner.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: long,
	})); err != nil {
		t.Fatalf("CreateAuthorizationCode long: %v", err)
	}
	if _, err := owner.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: long,
	})); err != nil {
		t.Fatalf("IssueAccessToken long: %v", err)
	}
	if _, err := owner.IssueRefreshToken(ctx, connect.NewRequest(&identityv1.IssueRefreshTokenRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: long,
	})); err != nil {
		t.Fatalf("IssueRefreshToken long: %v", err)
	}
	if _, err := owner.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: long,
	})); err != nil {
		t.Fatalf("UpsertGrant long: %v", err)
	}
	if _, err := owner.CreateInteraction(ctx, connect.NewRequest(&identityv1.CreateInteractionRequest{
		ExpiresAt: long,
	})); err != nil {
		t.Fatalf("CreateInteraction long: %v", err)
	}
	if _, err := owner.CreateOauthSession(ctx, connect.NewRequest(&identityv1.CreateOauthSessionRequest{
		ExpiresAt: long,
	})); err != nil {
		t.Fatalf("CreateOauthSession long: %v", err)
	}
	if _, err := owner.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
		ClientId: "oauth_clean_c1", ExpiresAt: long,
	})); err != nil {
		t.Fatalf("CreateDeviceCode long: %v", err)
	}

	// Another user's expired code must not be cleaned by the owner's actor.
	if _, err := other.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
		ClientId: "oauth_clean_c_other", ExpiresAt: short,
	})); err != nil {
		t.Fatalf("CreateAuthorizationCode other short: %v", err)
	}

	clock.Advance(30 * time.Second)
	cleaned, err := owner.CleanupExpiredOAuthArtifacts(ctx, connect.NewRequest(
		&identityv1.CleanupExpiredOAuthArtifactsRequest{}))
	if err != nil {
		t.Fatalf("CleanupExpiredOAuthArtifacts: %v", err)
	}
	msg := cleaned.Msg
	if msg.GetAuthorizationCodesDeleted() != 1 || msg.GetAccessTokensDeleted() != 1 ||
		msg.GetRefreshTokensDeleted() != 1 || msg.GetGrantsDeleted() != 1 ||
		msg.GetConsentsDeleted() != 1 || msg.GetInteractionsDeleted() != 1 ||
		msg.GetSessionsDeleted() != 1 || msg.GetDeviceCodesDeleted() != 1 ||
		msg.GetTotalDeleted() != 8 {
		t.Fatalf("cleanup counts = %+v", msg)
	}
	// Unexpired owner rows survived.
	for table, want := range map[string]int{
		"oidc_authorization_codes": 1,
		"oidc_access_tokens":       1,
		"oidc_refresh_tokens":      1,
		"oidc_grants":              1,
		"oidc_consents":            0,
		"oidc_interactions":        1,
		"oidc_sessions":            1,
		"oidc_device_codes":        1,
	} {
		column := "user_id"
		value := "oauth_clean_owner"
		if table == "oidc_interactions" {
			column = "id"
			value = ""
		}
		if table == "oidc_consents" {
			// The short consent was deleted and only the long one (which had
			// no explicit expiry) was never created because GrantConsent was
			// only called with short expiry; verify no other client row exists.
			var count int
			if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM oidc_consents WHERE client_id = 'oauth_clean_c1'`).Scan(&count); err != nil || count != want {
				t.Fatalf("%s count = %d, %v; want %d", table, count, err, want)
			}
			continue
		}
		var count int
		switch table {
		case "oidc_interactions":
			if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM oidc_interactions`).Scan(&count); err != nil {
				t.Fatalf("count interactions: %v", err)
			}
		case "oidc_device_codes":
			if err := testDB.QueryRowContext(ctx,
				`SELECT count(*) FROM oidc_device_codes WHERE client_id = 'oauth_clean_c1'`).Scan(&count); err != nil {
				t.Fatalf("count device codes: %v", err)
			}
		default:
			if err := testDB.QueryRowContext(ctx,
				"SELECT count(*) FROM "+table+" WHERE "+column+" = $1", value).Scan(&count); err != nil {
				t.Fatalf("count %s: %v", table, err)
			}
		}
		if count != want {
			t.Fatalf("%s remaining = %d, want %d", table, count, want)
		}
	}
	// Another user's expired code is untouched by owner's cleanup.
	var otherCodes int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM oidc_authorization_codes WHERE user_id = 'oauth_clean_other'`).Scan(&otherCodes); err != nil {
		t.Fatalf("count other codes: %v", err)
	}
	if otherCodes != 1 {
		t.Fatalf("other user's expired code count = %d, want 1", otherCodes)
	}
	// The other user can clean their own expired code.
	if _, err := other.CleanupExpiredOAuthArtifacts(ctx, connect.NewRequest(
		&identityv1.CleanupExpiredOAuthArtifactsRequest{})); err != nil {
		t.Fatalf("other cleanup: %v", err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM oidc_authorization_codes WHERE user_id = 'oauth_clean_other'`).Scan(&otherCodes); err != nil || otherCodes != 0 {
		t.Fatalf("other user's expired code after cleanup = %d, %v", otherCodes, err)
	}
}
