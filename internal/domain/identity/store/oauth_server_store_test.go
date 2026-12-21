package store_test

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

const oauthServerTestSecret = "oauth-server-test-hmac-secret"

type oauthServerTestClock struct {
	current time.Time
}

func (c *oauthServerTestClock) Now() time.Time { return c.current }

func (c *oauthServerTestClock) Advance(d time.Duration) { c.current = c.current.Add(d) }

func newOAuthServerTestStore(
	userID string,
	workspaceID *string,
	clock *oauthServerTestClock,
	secrets store.HashSecrets,
) *store.OAuthServerStore {
	return store.NewOAuthServerStore(testDB, store.OAuthServerStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       clock.Now,
		HashSecrets: &secrets,
	})
}

func oauthTestSecrets() store.HashSecrets {
	return store.HashSecrets{Active: oauthServerTestSecret}
}

func insertOAuthTestClient(t *testing.T, id, ownerUserID string, workspaceID any, enabled, firstParty bool) {
	t.Helper()
	execSQL(t, `INSERT INTO oidc_clients
		(id, name, redirect_uris, grants, response_types, scopes, token_endpoint_auth_method,
		 application_type, is_first_party, user_id, workspace_id, enabled, accessed_at, created_at, updated_at)
		VALUES ($1::varchar, $1::text, '{}', '{authorization_code,refresh_token}', '{code}', '{openid,profile,email}',
		 'none', 'native', $2, $3, $4, $5, now(), now(), now())`,
		id, firstParty, ownerUserID, workspaceID, enabled)
}

func countOAuthTestRows(t *testing.T, table, column, value string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		"SELECT count(*) FROM "+table+" WHERE "+column+" = $1", value).Scan(&count); err != nil {
		t.Fatalf("count %s.%s: %v", table, column, err)
	}
	return count
}

func TestOAuthServerStoreAuthorizationCodeAndAccessTokenLifecycle(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "oauth_u1")
	insertUser(t, "oauth_u2")
	insertOAuthTestClient(t, "oauth_c1", "oauth_u1", nil, true, false)
	insertOAuthTestClient(t, "oauth_c2", "oauth_u1", nil, true, false)
	insertOAuthTestClient(t, "oauth_c_other", "oauth_u2", nil, true, false)

	start := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	clock := &oauthServerTestClock{current: start}
	secrets := oauthTestSecrets()
	owner := newOAuthServerTestStore("oauth_u1", nil, clock, secrets)
	other := newOAuthServerTestStore("oauth_u2", nil, clock, secrets)

	// Missing client / disabled client / confidential client without a secret.
	expires := start.Add(5 * time.Minute)
	if _, err := owner.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: "oauth_missing", ExpiresAt: expires,
	}); !errors.Is(err, store.ErrOAuthClientUnavailable) {
		t.Fatalf("missing client err = %v", err)
	}
	insertOAuthTestClient(t, "oauth_c_disabled", "oauth_u1", nil, false, false)
	if _, err := owner.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: "oauth_c_disabled", ExpiresAt: expires,
	}); !errors.Is(err, store.ErrOAuthClientDisabled) {
		t.Fatalf("disabled client err = %v", err)
	}
	execSQL(t, `UPDATE oidc_clients SET token_endpoint_auth_method = 'client_secret_post' WHERE id = 'oauth_c2'`)
	if _, err := owner.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: "oauth_c2", ExpiresAt: expires,
	}); !errors.Is(err, store.ErrOAuthClientUnavailable) {
		t.Fatalf("confidential client without secret err = %v", err)
	}
	execSQL(t, `UPDATE oidc_clients SET client_secret = 'iv:tag:cipher' WHERE id = 'oauth_c2'`)

	// Expired authorization code cannot be consumed and is not marked consumed.
	shortCode, err := owner.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: "oauth_c1", ExpiresAt: start.Add(30 * time.Second),
	})
	if err != nil {
		t.Fatalf("CreateAuthorizationCode short: %v", err)
	}
	clock.Advance(30 * time.Second)
	if _, err := owner.ConsumeAuthorizationCode(ctx, shortCode.Code, "oauth_c1"); !errors.Is(err, store.ErrOAuthArtifactExpired) {
		t.Fatalf("expired code err = %v", err)
	}
	if _, err := owner.ConsumeAuthorizationCode(ctx, shortCode.Code, "oauth_c1"); !errors.Is(err, store.ErrOAuthArtifactExpired) {
		t.Fatalf("expired code second consume err = %v", err)
	}

	// Create and consume a valid code.
	created, err := owner.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID:  "oauth_c1",
		GrantID:   "grant_1",
		Data:      map[string]any{"scope": "openid profile"},
		ExpiresAt: clock.Now().Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateAuthorizationCode: %v", err)
	}
	if created.Record == nil || created.Code == "" {
		t.Fatalf("issue = %+v", created)
	}
	if len(created.Record.ID) != 64 || created.Record.ID == created.Code {
		t.Fatalf("code id is not a hash: id=%q code=%q", created.Record.ID, created.Code)
	}
	if created.Record.UserID != "oauth_u1" || created.Record.ClientID != "oauth_c1" ||
		created.Record.GrantID == nil || *created.Record.GrantID != "grant_1" ||
		created.Record.Data["scope"] != "openid profile" || created.Record.ConsumedAt != nil ||
		!created.Record.CreatedAt.Equal(clock.Now()) {
		t.Fatalf("created code record = %+v", created.Record)
	}
	if count := countOAuthTestRows(t, "oidc_authorization_codes", "id", created.Code); count != 0 {
		t.Fatalf("plaintext code stored as id (%d rows)", count)
	}

	// Wrong client and wrong user do not consume or reveal the code.
	if _, err := owner.ConsumeAuthorizationCode(ctx, created.Code, "oauth_c2"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-client consume err = %v", err)
	}
	if _, err := other.ConsumeAuthorizationCode(ctx, created.Code, "oauth_c1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) && !errors.Is(err, store.ErrOAuthClientUnavailable) {
		t.Fatalf("wrong-user consume err = %v", err)
	}
	consumed, err := owner.ConsumeAuthorizationCode(ctx, created.Code, "oauth_c1")
	if err != nil {
		t.Fatalf("ConsumeAuthorizationCode: %v", err)
	}
	if consumed.ConsumedAt == nil || !consumed.ConsumedAt.Equal(clock.Now()) || consumed.UpdatedAt.IsZero() {
		t.Fatalf("consumed code record = %+v", consumed)
	}

	// Replaying a consumed code revokes artifacts issued under its grant.
	access, err := owner.IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID:  "oauth_c1",
		GrantID:   "grant_1",
		Data:      map[string]any{"scope": "openid"},
		ExpiresAt: clock.Now().Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("IssueAccessToken for reuse: %v", err)
	}
	if _, err := owner.ConsumeAuthorizationCode(ctx, created.Code, "oauth_c1"); !errors.Is(err, store.ErrOAuthCodeReused) {
		t.Fatalf("replayed code err = %v", err)
	}
	if _, _, err := owner.ValidateAccessToken(ctx, access.Token, "oauth_c1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("access token after code reuse revocation err = %v", err)
	}

	// Access token issue / validate / wrong scope / expiry / revoke.
	access, err = owner.IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID:  "oauth_c1",
		GrantID:   "grant_2",
		Data:      map[string]any{"scope": "openid email"},
		ExpiresAt: clock.Now().Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("IssueAccessToken: %v", err)
	}
	if len(access.Record.ID) != 64 || access.Record.ID == access.Token {
		t.Fatalf("access token id is not a hash: id=%q token=%q", access.Record.ID, access.Token)
	}
	if count := countOAuthTestRows(t, "oidc_access_tokens", "id", access.Token); count != 0 {
		t.Fatalf("plaintext access token stored as id")
	}
	rec, active, err := owner.ValidateAccessToken(ctx, access.Token, "oauth_c1")
	if err != nil || !active || rec.ID != access.Record.ID || rec.Data["scope"] != "openid email" {
		t.Fatalf("ValidateAccessToken = %+v, active=%v, err=%v", rec, active, err)
	}
	if _, _, err := owner.ValidateAccessToken(ctx, access.Token, "oauth_c2"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-client validate err = %v", err)
	}
	if _, _, err := other.ValidateAccessToken(ctx, access.Token, "oauth_c1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-user validate err = %v", err)
	}
	if revoked, err := owner.RevokeAccessToken(ctx, access.Token, "oauth_c2"); err != nil || revoked {
		t.Fatalf("wrong-client revoke = %v, %v", revoked, err)
	}
	if revoked, err := other.RevokeAccessToken(ctx, access.Token, "oauth_c1"); err != nil || revoked {
		t.Fatalf("wrong-user revoke = %v, %v", revoked, err)
	}
	if revoked, err := owner.RevokeAccessToken(ctx, access.Token, "oauth_c1"); err != nil || !revoked {
		t.Fatalf("RevokeAccessToken = %v, %v", revoked, err)
	}
	if revoked, err := owner.RevokeAccessToken(ctx, access.Token, "oauth_c1"); err != nil || revoked {
		t.Fatalf("second RevokeAccessToken = %v, %v", revoked, err)
	}
	if _, _, err := owner.ValidateAccessToken(ctx, access.Token, "oauth_c1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("revoked access token validate err = %v", err)
	}

	// Expired access token returns active=false with its metadata record.
	expiring, err := owner.IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID:  "oauth_c1",
		ExpiresAt: clock.Now().Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("IssueAccessToken expiring: %v", err)
	}
	clock.Advance(time.Minute)
	expiredRec, active, err := owner.ValidateAccessToken(ctx, expiring.Token, "oauth_c1")
	if err != nil || active || expiredRec.ID != expiring.Record.ID {
		t.Fatalf("expired ValidateAccessToken = %+v, active=%v, err=%v", expiredRec, active, err)
	}
}

func TestOAuthServerStoreRefreshRotationGraceReuseAndFallbackHash(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "oauth_r1")
	insertUser(t, "oauth_r2")
	insertOAuthTestClient(t, "oauth_rc1", "oauth_r1", nil, true, false)
	insertOAuthTestClient(t, "oauth_rc2", "oauth_r1", nil, true, false)
	insertOAuthTestClient(t, "oauth_rc_other", "oauth_r2", nil, true, false)

	start := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)
	clock := &oauthServerTestClock{current: start}
	secrets := oauthTestSecrets()
	owner := newOAuthServerTestStore("oauth_r1", nil, clock, secrets)
	other := newOAuthServerTestStore("oauth_r2", nil, clock, secrets)

	issued, err := owner.IssueRefreshToken(ctx, store.OAuthRefreshTokenCreateParams{
		ClientID:  "oauth_rc1",
		GrantID:   "rgrant_1",
		Data:      map[string]any{"scope": "offline_access"},
		ExpiresAt: start.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("IssueRefreshToken: %v", err)
	}
	if len(issued.Record.ID) != 64 || issued.Record.ID == issued.Token || issued.Token[:7] != "lob_rt_" {
		t.Fatalf("refresh token issue = %+v", issued)
	}
	if count := countOAuthTestRows(t, "oidc_refresh_tokens", "id", issued.Token); count != 0 {
		t.Fatal("plaintext refresh token stored as id")
	}
	rec, active, err := owner.ValidateRefreshToken(ctx, issued.Token, "oauth_rc1")
	if err != nil || !active || rec.ID != issued.Record.ID {
		t.Fatalf("ValidateRefreshToken = %+v, active=%v, err=%v", rec, active, err)
	}
	if _, _, err := owner.ValidateRefreshToken(ctx, issued.Token, "oauth_rc2"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-client refresh validate err = %v", err)
	}
	if _, _, err := other.ValidateRefreshToken(ctx, issued.Token, "oauth_rc1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-user refresh validate err = %v", err)
	}
	// Wrong client rotation must not consume the token.
	if _, err := owner.RotateRefreshToken(ctx, issued.Token, "oauth_rc2", nil); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-client rotate err = %v", err)
	}
	if _, active, err := owner.ValidateRefreshToken(ctx, issued.Token, "oauth_rc1"); err != nil || !active {
		t.Fatalf("token after wrong-client rotate = active=%v err=%v", active, err)
	}

	// Rotate: consume old and issue a new token in the same grant/data.
	clock.Advance(time.Second)
	rotated, err := owner.RotateRefreshToken(ctx, issued.Token, "oauth_rc1", nil)
	if err != nil {
		t.Fatalf("RotateRefreshToken: %v", err)
	}
	firstConsumedAt := clock.Now()
	if rotated.Token == issued.Token || rotated.Record.ID == issued.Record.ID ||
		rotated.Previous.ConsumedAt == nil || !rotated.Previous.ConsumedAt.Equal(firstConsumedAt) ||
		rotated.Record.ConsumedAt != nil || rotated.Record.GrantID == nil ||
		*rotated.Record.GrantID != "rgrant_1" || rotated.Record.Data["scope"] != "offline_access" ||
		!rotated.Record.ExpiresAt.Equal(issued.Record.ExpiresAt) {
		t.Fatalf("rotation = %+v", rotated)
	}
	if rec, active, err := owner.ValidateRefreshToken(ctx, issued.Token, "oauth_rc1"); err != nil || !active ||
		rec.ConsumedAt == nil || !rec.ConsumedAt.Equal(firstConsumedAt) {
		t.Fatalf("old token in grace = %+v active=%v err=%v", rec, active, err)
	}
	if _, active, err := owner.ValidateRefreshToken(ctx, rotated.Token, "oauth_rc1"); err != nil || !active {
		t.Fatalf("new token validate = active=%v err=%v", active, err)
	}

	// Retry inside grace is allowed and does not move consumed_at.
	clock.Advance(10 * time.Second)
	retry, err := owner.RotateRefreshToken(ctx, issued.Token, "oauth_rc1", nil)
	if err != nil {
		t.Fatalf("RotateRefreshToken in grace: %v", err)
	}
	if retry.Previous.ConsumedAt == nil || !retry.Previous.ConsumedAt.Equal(firstConsumedAt) {
		t.Fatalf("grace retry moved consumed_at: %+v", retry.Previous)
	}
	if retry.Token == rotated.Token {
		t.Fatal("grace retry returned the same plaintext token")
	}

	// Explicit expiry override applies to the successor.
	override := clock.Now().Add(30 * time.Minute)
	overridden, err := owner.RotateRefreshToken(ctx, retry.Token, "oauth_rc1", &override)
	if err != nil || !overridden.Record.ExpiresAt.Equal(override) {
		t.Fatalf("override rotation = %+v, %v", overridden, err)
	}

	// At the exact grace boundary the consumed token is still valid; one
	// nanosecond later validation is inactive and rotation triggers reuse.
	clock.current = firstConsumedAt.Add(core.OAuthRefreshTokenGracePeriod)
	if _, active, err := owner.ValidateRefreshToken(ctx, issued.Token, "oauth_rc1"); err != nil || !active {
		t.Fatalf("grace boundary validate = active=%v err=%v", active, err)
	}
	clock.Advance(time.Nanosecond)
	if rec, active, err := owner.ValidateRefreshToken(ctx, issued.Token, "oauth_rc1"); err != nil || active || rec.ID != issued.Record.ID {
		t.Fatalf("past-grace validate = %+v active=%v err=%v", rec, active, err)
	}

	familyAccess, err := owner.IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID:  "oauth_rc1",
		GrantID:   "rgrant_1",
		ExpiresAt: clock.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("IssueAccessToken for family: %v", err)
	}
	if _, err := owner.RotateRefreshToken(ctx, issued.Token, "oauth_rc1", nil); !errors.Is(err, store.ErrOAuthRefreshTokenReused) {
		t.Fatalf("reuse rotation err = %v", err)
	}
	if _, _, err := owner.ValidateAccessToken(ctx, familyAccess.Token, "oauth_rc1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("family access token after reuse err = %v", err)
	}
	if _, _, err := owner.ValidateRefreshToken(ctx, overridden.Token, "oauth_rc1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("family refresh token after reuse err = %v", err)
	}

	// Expired refresh token: validation reports inactive; rotation reports expired.
	expiring, err := owner.IssueRefreshToken(ctx, store.OAuthRefreshTokenCreateParams{
		ClientID:  "oauth_rc1",
		ExpiresAt: clock.Now().Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("IssueRefreshToken expiring: %v", err)
	}
	clock.Advance(time.Minute)
	if _, active, err := owner.ValidateRefreshToken(ctx, expiring.Token, "oauth_rc1"); err != nil || active {
		t.Fatalf("expired refresh validate = active=%v err=%v", active, err)
	}
	if _, err := owner.RotateRefreshToken(ctx, expiring.Token, "oauth_rc1", nil); !errors.Is(err, store.ErrOAuthArtifactExpired) {
		t.Fatalf("expired rotate err = %v", err)
	}

	// Revoke semantics and cross-scope isolation.
	revokable, err := owner.IssueRefreshToken(ctx, store.OAuthRefreshTokenCreateParams{
		ClientID:  "oauth_rc1",
		ExpiresAt: clock.Now().Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("IssueRefreshToken revokable: %v", err)
	}
	if revoked, err := owner.RevokeRefreshToken(ctx, revokable.Token, "oauth_rc2"); err != nil || revoked {
		t.Fatalf("wrong-client revoke refresh = %v, %v", revoked, err)
	}
	if revoked, err := other.RevokeRefreshToken(ctx, revokable.Token, "oauth_rc1"); err != nil || revoked {
		t.Fatalf("wrong-user revoke refresh = %v, %v", revoked, err)
	}
	if revoked, err := owner.RevokeRefreshToken(ctx, revokable.Token, "oauth_rc1"); err != nil || !revoked {
		t.Fatalf("RevokeRefreshToken = %v, %v", revoked, err)
	}
	if revoked, err := owner.RevokeRefreshToken(ctx, revokable.Token, "oauth_rc1"); err != nil || revoked {
		t.Fatalf("second RevokeRefreshToken = %v, %v", revoked, err)
	}
	if _, _, err := owner.ValidateRefreshToken(ctx, revokable.Token, "oauth_rc1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("revoked refresh validate err = %v", err)
	}

	// Fallback secret hash lookup still resolves tokens hashed with the old active secret.
	rotatedSecrets := store.HashSecrets{Active: "oauth-new-active", Fallback: oauthServerTestSecret}
	rotatedStore := newOAuthServerTestStore("oauth_r1", nil, clock, rotatedSecrets)
	fallbackIssued, err := owner.IssueRefreshToken(ctx, store.OAuthRefreshTokenCreateParams{
		ClientID:  "oauth_rc1",
		ExpiresAt: clock.Now().Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("IssueRefreshToken for fallback: %v", err)
	}
	if _, active, err := rotatedStore.ValidateRefreshToken(ctx, fallbackIssued.Token, "oauth_rc1"); err != nil || !active {
		t.Fatalf("fallback ValidateRefreshToken = active=%v err=%v", active, err)
	}
	if rotated, err := rotatedStore.RotateRefreshToken(ctx, fallbackIssued.Token, "oauth_rc1", nil); err != nil || rotated.Record == nil {
		t.Fatalf("fallback RotateRefreshToken = %+v, %v", rotated, err)
	}
}

func TestOAuthServerStoreGrantsConsentsAndScopeIsolation(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "oauth_g1")
	insertUser(t, "oauth_g2")
	insertWorkspace(t, "oauth_ws1", "oauth_g1")
	insertWorkspace(t, "oauth_ws2", "oauth_g2")
	insertWorkspaceMember(t, "oauth_ws1", "oauth_g1", "owner", false)
	insertWorkspaceMember(t, "oauth_ws2", "oauth_g2", "owner", false)
	ws1 := "oauth_ws1"
	ws2 := "oauth_ws2"
	insertOAuthTestClient(t, "oauth_gc_personal", "oauth_g1", nil, true, false)
	insertOAuthTestClient(t, "oauth_gc_personal_b", "oauth_g1", nil, true, false)
	insertOAuthTestClient(t, "oauth_gc_other", "oauth_g2", nil, true, false)
	insertOAuthTestClient(t, "oauth_gc_first_party", "oauth_g1", nil, true, true)
	insertOAuthTestClient(t, "oauth_gc_ws1", "oauth_g1", ws1, true, false)
	insertOAuthTestClient(t, "oauth_gc_ws2", "oauth_g2", ws2, true, false)
	insertOAuthTestClient(t, "oauth_gc_disabled", "oauth_g1", nil, false, false)

	start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clock := &oauthServerTestClock{current: start}
	secrets := oauthTestSecrets()
	personal := newOAuthServerTestStore("oauth_g1", nil, clock, secrets)
	personalB := newOAuthServerTestStore("oauth_g1", nil, clock, secrets)
	otherPersonal := newOAuthServerTestStore("oauth_g2", nil, clock, secrets)
	ws1Store := newOAuthServerTestStore("oauth_g1", &ws1, clock, secrets)
	ws2Store := newOAuthServerTestStore("oauth_g2", &ws2, clock, secrets)

	expires := start.Add(time.Hour)
	grant, err := personal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ClientID:  "oauth_gc_personal",
		Data:      map[string]any{"scope": "openid"},
		ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("UpsertGrant create: %v", err)
	}
	if grant.ID == "" || grant.ID[:7] != "lob_gr_" || grant.UserID != "oauth_g1" ||
		grant.ClientID != "oauth_gc_personal" || !grant.CreatedAt.Equal(start) {
		t.Fatalf("created grant = %+v", grant)
	}
	createdAt := grant.CreatedAt
	clock.Advance(time.Minute)
	updated, err := personal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ID:        grant.ID,
		ClientID:  "oauth_gc_personal",
		Data:      map[string]any{"scope": "openid profile"},
		ExpiresAt: start.Add(2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("UpsertGrant update: %v", err)
	}
	if updated.ID != grant.ID || !updated.CreatedAt.Equal(createdAt) || updated.Data["scope"] != "openid profile" ||
		!updated.UpdatedAt.Equal(clock.Now()) || updated.AccessedAt.IsZero() {
		t.Fatalf("updated grant = %+v", updated)
	}
	// Reusing the id for another client of the same user conflicts.
	if _, err := personal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ID:        grant.ID,
		ClientID:  "oauth_gc_personal_b",
		ExpiresAt: expires,
	}); !errors.Is(err, store.ErrDataConflict) {
		t.Fatalf("same-user other-client grant conflict err = %v", err)
	}
	// Cross-user id reuse conflicts and leaves the original untouched.
	if _, err := otherPersonal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ID:        grant.ID,
		ClientID:  "oauth_gc_other",
		Data:      map[string]any{"scope": "evil"},
		ExpiresAt: expires,
	}); !errors.Is(err, store.ErrDataConflict) {
		t.Fatalf("cross-user grant conflict err = %v", err)
	}
	got, err := personal.GetGrant(ctx, grant.ID)
	if err != nil || got.Data["scope"] != "openid profile" {
		t.Fatalf("GetGrant after conflict = %+v, %v", got, err)
	}
	if _, err := otherPersonal.GetGrant(ctx, grant.ID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-user GetGrant err = %v", err)
	}
	if _, err := personal.GetGrant(ctx, ""); err == nil {
		t.Fatal("blank grant id should fail")
	}

	// List/revoke are scoped to user/client workspace visibility.
	personalGrantB, err := personal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ClientID:  "oauth_gc_personal_b",
		Data:      map[string]any{"scope": "email"},
		ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("UpsertGrant second client: %v", err)
	}
	firstPartyGrant, err := personal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ClientID:  "oauth_gc_first_party",
		ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("UpsertGrant first party: %v", err)
	}
	wsGrant, err := ws1Store.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ClientID:  "oauth_gc_ws1",
		ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("UpsertGrant workspace: %v", err)
	}
	list, err := personal.ListGrants(ctx, "")
	if err != nil || len(list) != 3 {
		t.Fatalf("personal ListGrants = %d, %v", len(list), err)
	}
	for _, item := range list {
		if item.ID == wsGrant.ID {
			t.Fatal("personal ListGrants leaked a workspace grant")
		}
	}
	if filtered, err := personal.ListGrants(ctx, "oauth_gc_personal_b"); err != nil ||
		len(filtered) != 1 || filtered[0].ID != personalGrantB.ID {
		t.Fatalf("filtered ListGrants = %+v, %v", filtered, err)
	}
	if _, err := personal.ListGrants(ctx, "oauth_gc_other"); !errors.Is(err, store.ErrOAuthClientUnavailable) {
		t.Fatalf("cross-user client ListGrants err = %v", err)
	}
	wsList, err := ws1Store.ListGrants(ctx, "")
	if err != nil || len(wsList) != 1 || wsList[0].ID != wsGrant.ID {
		t.Fatalf("workspace ListGrants = %+v, %v", wsList, err)
	}
	if _, err := ws1Store.GetGrant(ctx, grant.ID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("workspace GetGrant personal err = %v", err)
	}
	if _, err := ws2Store.GetGrant(ctx, wsGrant.ID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-workspace GetGrant err = %v", err)
	}
	if _, err := personal.GetGrant(ctx, wsGrant.ID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("personal GetGrant workspace err = %v", err)
	}
	if _, err := ws1Store.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ClientID: "oauth_gc_ws2", ExpiresAt: expires,
	}); !errors.Is(err, store.ErrOAuthClientUnavailable) {
		t.Fatalf("cross-workspace grant client err = %v", err)
	}
	if _, err := personal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ClientID: "oauth_gc_disabled", ExpiresAt: expires,
	}); !errors.Is(err, store.ErrOAuthClientDisabled) {
		t.Fatalf("disabled client grant err = %v", err)
	}
	if _, err := personal.UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ClientID: "oauth_gc_personal", ExpiresAt: start.Add(-time.Second),
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("past grant expiry err = %v", err)
	}

	// RevokeGrant removes the grant and all dependent artifacts.
	revokeCode, err := personal.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: "oauth_gc_personal", GrantID: grant.ID, ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("CreateAuthorizationCode for revoke: %v", err)
	}
	revokeAccess, err := personal.IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID: "oauth_gc_personal", GrantID: grant.ID, ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("IssueAccessToken for revoke: %v", err)
	}
	revokeRefresh, err := personal.IssueRefreshToken(ctx, store.OAuthRefreshTokenCreateParams{
		ClientID: "oauth_gc_personal", GrantID: grant.ID, ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("IssueRefreshToken for revoke: %v", err)
	}
	revokeDevice, err := personal.CreateDeviceCode(ctx, store.OAuthDeviceCodeCreateParams{
		ClientID: "oauth_gc_personal", GrantID: grant.ID, ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("CreateDeviceCode for revoke: %v", err)
	}
	if revoked, err := otherPersonal.RevokeGrant(ctx, grant.ID); err != nil || revoked {
		t.Fatalf("cross-user RevokeGrant = %v, %v", revoked, err)
	}
	if revoked, err := personal.RevokeGrant(ctx, grant.ID); err != nil || !revoked {
		t.Fatalf("RevokeGrant = %v, %v", revoked, err)
	}
	if revoked, err := personal.RevokeGrant(ctx, grant.ID); err != nil || revoked {
		t.Fatalf("second RevokeGrant = %v, %v", revoked, err)
	}
	if _, _, err := personal.ValidateAccessToken(ctx, revokeAccess.Token, "oauth_gc_personal"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("access after RevokeGrant err = %v", err)
	}
	if _, _, err := personal.ValidateRefreshToken(ctx, revokeRefresh.Token, "oauth_gc_personal"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("refresh after RevokeGrant err = %v", err)
	}
	if _, _, err := personal.PollDeviceCode(ctx, revokeDevice.DeviceCode, "oauth_gc_personal"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("device after RevokeGrant err = %v", err)
	}
	if _, err := personal.ConsumeAuthorizationCode(ctx, revokeCode.Code, "oauth_gc_personal"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("code after RevokeGrant err = %v", err)
	}
	if _, err := personal.GetGrant(ctx, grant.ID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("grant after RevokeGrant err = %v", err)
	}
	if firstParty, err := personal.GetGrant(ctx, firstPartyGrant.ID); err != nil || firstParty.ID != firstPartyGrant.ID {
		t.Fatalf("first-party grant = %+v, %v", firstParty, err)
	}

	// Consent grant/update/get/list/revoke with strict user and workspace scope.
	consentExpiry := start.Add(2 * time.Hour)
	consent, err := personal.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID:  "oauth_gc_personal",
		Scopes:    []string{" openid ", "profile", "openid"},
		ExpiresAt: &consentExpiry,
	})
	if err != nil {
		t.Fatalf("GrantConsent: %v", err)
	}
	if consent.UserID != "oauth_g1" || consent.ClientID != "oauth_gc_personal" ||
		len(consent.Scopes) != 2 || consent.Scopes[0] != "openid" || consent.Scopes[1] != "profile" ||
		consent.ExpiresAt == nil || !consent.ExpiresAt.Equal(consentExpiry) {
		t.Fatalf("granted consent = %+v", consent)
	}
	clock.Advance(time.Minute)
	updatedConsent, err := personal.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID: "oauth_gc_personal",
		Scopes:   []string{"email"},
	})
	if err != nil || len(updatedConsent.Scopes) != 1 || updatedConsent.Scopes[0] != "email" ||
		updatedConsent.ExpiresAt != nil || !updatedConsent.CreatedAt.Equal(consent.CreatedAt) ||
		updatedConsent.UpdatedAt.IsZero() {
		t.Fatalf("updated consent = %+v, %v", updatedConsent, err)
	}
	if gotConsent, err := personal.GetConsent(ctx, "oauth_gc_personal"); err != nil || len(gotConsent.Scopes) != 1 {
		t.Fatalf("GetConsent = %+v, %v", gotConsent, err)
	}
	if _, err := personal.GetConsent(ctx, "oauth_gc_other"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-user client GetConsent err = %v", err)
	}
	if _, err := personal.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID: "oauth_gc_personal", Scopes: []string{"openid", " "},
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("blank consent scope err = %v", err)
	}
	if _, err := personal.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID: "oauth_gc_personal", Scopes: nil,
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("nil consent scopes err = %v", err)
	}
	if _, err := personal.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID: "oauth_gc_other", Scopes: []string{"openid"},
	}); !errors.Is(err, store.ErrOAuthClientUnavailable) {
		t.Fatalf("cross-user client GrantConsent err = %v", err)
	}
	// First-party personal client is usable by another user; rows stay per-user.
	fpOther, err := otherPersonal.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID: "oauth_gc_first_party", Scopes: []string{"profile"},
	})
	if err != nil || fpOther.UserID != "oauth_g2" {
		t.Fatalf("other user first-party consent = %+v, %v", fpOther, err)
	}
	if _, err := personal.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID: "oauth_gc_first_party", Scopes: []string{"openid"},
	}); err != nil {
		t.Fatalf("owner first-party consent: %v", err)
	}
	if personalConsent, err := personal.GetConsent(ctx, "oauth_gc_first_party"); err != nil ||
		len(personalConsent.Scopes) != 1 || personalConsent.Scopes[0] != "openid" {
		t.Fatalf("owner first-party GetConsent = %+v, %v", personalConsent, err)
	}
	if otherConsent, err := otherPersonal.GetConsent(ctx, "oauth_gc_first_party"); err != nil ||
		len(otherConsent.Scopes) != 1 || otherConsent.Scopes[0] != "profile" {
		t.Fatalf("other user first-party GetConsent = %+v, %v", otherConsent, err)
	}
	if revoked, err := otherPersonal.RevokeConsent(ctx, "oauth_gc_first_party"); err != nil || !revoked {
		t.Fatalf("other user RevokeConsent = %v, %v", revoked, err)
	}
	if _, err := otherPersonal.GetConsent(ctx, "oauth_gc_first_party"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("other user revoked consent err = %v", err)
	}
	if _, err := personal.GetConsent(ctx, "oauth_gc_first_party"); err != nil {
		t.Fatalf("owner consent after other revoke: %v", err)
	}
	listConsents, err := personal.ListConsents(ctx)
	if err != nil || len(listConsents) != 2 {
		t.Fatalf("personal ListConsents = %+v, %v", listConsents, err)
	}
	if _, err := ws1Store.GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID: "oauth_gc_ws1", Scopes: []string{"openid"},
	}); err != nil {
		t.Fatalf("workspace GrantConsent: %v", err)
	}
	if wsList, err := ws1Store.ListConsents(ctx); err != nil || len(wsList) != 1 || wsList[0].ClientID != "oauth_gc_ws1" {
		t.Fatalf("workspace ListConsents = %+v, %v", wsList, err)
	}
	if _, err := ws2Store.GetConsent(ctx, "oauth_gc_ws1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-workspace GetConsent err = %v", err)
	}
	if revoked, err := personal.RevokeConsent(ctx, "oauth_gc_personal"); err != nil || !revoked {
		t.Fatalf("RevokeConsent = %v, %v", revoked, err)
	}
	if revoked, err := personal.RevokeConsent(ctx, "oauth_gc_personal"); err != nil || revoked {
		t.Fatalf("second RevokeConsent = %v, %v", revoked, err)
	}
	if err := personal.RequireClientAccess(ctx, "oauth_gc_personal"); err != nil {
		t.Fatalf("RequireClientAccess own: %v", err)
	}
	if err := personal.RequireClientAccess(ctx, "oauth_gc_disabled"); err != nil {
		t.Fatalf("RequireClientAccess disabled own should be visible: %v", err)
	}
	if err := personal.RequireClientAccess(ctx, "oauth_gc_ws1"); !errors.Is(err, store.ErrOAuthClientUnavailable) {
		t.Fatalf("RequireClientAccess workspace client from personal err = %v", err)
	}
	_ = personalB
}

func TestOAuthServerStoreInteractionsSessionsAndDeviceCodes(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "oauth_f1")
	insertUser(t, "oauth_f2")
	insertOAuthTestClient(t, "oauth_fc1", "oauth_f1", nil, true, false)
	insertOAuthTestClient(t, "oauth_fc2", "oauth_f1", nil, true, false)
	insertOAuthTestClient(t, "oauth_fc_other", "oauth_f2", nil, true, false)
	insertOAuthTestClient(t, "oauth_fc_disabled", "oauth_f1", nil, false, false)

	start := time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC)
	clock := &oauthServerTestClock{current: start}
	secrets := oauthTestSecrets()
	owner := newOAuthServerTestStore("oauth_f1", nil, clock, secrets)
	other := newOAuthServerTestStore("oauth_f2", nil, clock, secrets)

	// Interactions: hashed capability, update, expiry and delete.
	interaction, err := owner.CreateInteraction(ctx, store.OAuthInteractionCreateParams{
		Data:      map[string]any{"prompt": "login"},
		ExpiresAt: start.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateInteraction: %v", err)
	}
	if interaction.InteractionID[:8] != "lob_int_" || len(interaction.Record.ID) != 64 ||
		interaction.Record.ID == interaction.InteractionID {
		t.Fatalf("interaction issue = %+v", interaction)
	}
	if got, err := owner.GetInteraction(ctx, interaction.InteractionID); err != nil ||
		got.Data["prompt"] != "login" {
		t.Fatalf("GetInteraction = %+v, %v", got, err)
	}
	if _, err := owner.GetInteraction(ctx, "lob_int_unknown"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("unknown interaction err = %v", err)
	}
	clock.Advance(time.Minute)
	updatedInteraction, err := owner.UpdateInteraction(ctx, interaction.InteractionID, store.OAuthInteractionUpdateParams{
		Data:      map[string]any{"prompt": "consent"},
		ExpiresAt: clock.Now().Add(10 * time.Minute),
	})
	if err != nil || updatedInteraction.Data["prompt"] != "consent" ||
		!updatedInteraction.CreatedAt.Equal(interaction.Record.CreatedAt) ||
		!updatedInteraction.ExpiresAt.Equal(clock.Now().Add(10*time.Minute)) {
		t.Fatalf("UpdateInteraction = %+v, %v", updatedInteraction, err)
	}
	clock.Advance(10 * time.Minute)
	if _, err := owner.GetInteraction(ctx, interaction.InteractionID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("expired interaction err = %v", err)
	}
	if deleted, err := owner.DeleteInteraction(ctx, interaction.InteractionID); err != nil || !deleted {
		t.Fatalf("DeleteInteraction = %v, %v", deleted, err)
	}
	if deleted, err := owner.DeleteInteraction(ctx, interaction.InteractionID); err != nil || deleted {
		t.Fatalf("second DeleteInteraction = %v, %v", deleted, err)
	}

	// Sessions: hashed capability, strict user scope, expiry, list and delete.
	sessionExpiry := clock.Now().Add(5 * time.Minute)
	session, err := owner.CreateOAuthSession(ctx, store.OAuthSessionCreateParams{
		Data:      map[string]any{"uid": "session-uid"},
		ExpiresAt: sessionExpiry,
	})
	if err != nil {
		t.Fatalf("CreateOAuthSession: %v", err)
	}
	if session.SessionID[:8] != "lob_ses_" || len(session.Record.ID) != 64 ||
		session.Record.ID == session.SessionID || session.Record.UserID != "oauth_f1" {
		t.Fatalf("session issue = %+v", session)
	}
	if got, err := owner.GetOAuthSession(ctx, session.SessionID); err != nil ||
		got.Data["uid"] == nil || !got.ExpiresAt.Equal(sessionExpiry) {
		t.Fatalf("GetOAuthSession = %+v, %v", got, err)
	}
	if _, err := other.GetOAuthSession(ctx, session.SessionID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-user GetOAuthSession err = %v", err)
	}
	if otherList, err := other.ListOAuthSessions(ctx); err != nil || len(otherList) != 0 {
		t.Fatalf("other ListOAuthSessions = %+v, %v", otherList, err)
	}
	clock.Advance(time.Minute)
	updatedSession, err := owner.UpdateOAuthSession(ctx, session.SessionID, store.OAuthSessionUpdateParams{
		Data:      map[string]any{"uid": "session-uid-2"},
		ExpiresAt: clock.Now().Add(10 * time.Minute),
	})
	if err != nil || updatedSession.Data["uid"] != "session-uid-2" ||
		!updatedSession.CreatedAt.Equal(session.Record.CreatedAt) {
		t.Fatalf("UpdateOAuthSession = %+v, %v", updatedSession, err)
	}
	if _, err := other.UpdateOAuthSession(ctx, session.SessionID, store.OAuthSessionUpdateParams{
		Data:      map[string]any{"uid": "hijack"},
		ExpiresAt: clock.Now().Add(20 * time.Minute),
	}); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-user UpdateOAuthSession err = %v", err)
	}
	if got, err := owner.GetOAuthSession(ctx, session.SessionID); err != nil || got.Data["uid"] != "session-uid-2" {
		t.Fatalf("session after cross-user update = %+v, %v", got, err)
	}
	list, err := owner.ListOAuthSessions(ctx)
	if err != nil || len(list) != 1 || list[0].ID != session.Record.ID {
		t.Fatalf("ListOAuthSessions = %+v, %v", list, err)
	}
	clock.Advance(10 * time.Minute)
	if _, err := owner.GetOAuthSession(ctx, session.SessionID); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("expired session get err = %v", err)
	}
	if list, err := owner.ListOAuthSessions(ctx); err != nil || len(list) != 1 {
		t.Fatalf("ListOAuthSessions includes expired rows = %d, %v", len(list), err)
	}
	if deleted, err := other.DeleteOAuthSession(ctx, session.SessionID); err != nil || deleted {
		t.Fatalf("cross-user DeleteOAuthSession = %v, %v", deleted, err)
	}
	if deleted, err := owner.DeleteOAuthSession(ctx, session.SessionID); err != nil || !deleted {
		t.Fatalf("DeleteOAuthSession = %v, %v", deleted, err)
	}
	if deleted, err := owner.DeleteOAuthSession(ctx, session.SessionID); err != nil || deleted {
		t.Fatalf("second DeleteOAuthSession = %v, %v", deleted, err)
	}

	// Device code lifecycle: create -> poll pending -> approve -> consume.
	deviceExpiry := clock.Now().Add(10 * time.Minute)
	device, err := owner.CreateDeviceCode(ctx, store.OAuthDeviceCodeCreateParams{
		ClientID:  "oauth_fc1",
		GrantID:   "fgrant_1",
		Data:      map[string]any{"scope": "openid offline_access"},
		ExpiresAt: deviceExpiry,
	})
	if err != nil {
		t.Fatalf("CreateDeviceCode: %v", err)
	}
	userCodePattern := regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`)
	if device.DeviceCode[:7] != "lob_dc_" || !userCodePattern.MatchString(device.UserCode) ||
		len(device.Record.ID) != 64 || device.Record.ID == device.DeviceCode ||
		device.Record.UserID != nil || device.Record.ConsumedAt != nil ||
		device.Record.GrantID == nil || *device.Record.GrantID != "fgrant_1" {
		t.Fatalf("device code issue = %+v", device)
	}
	var storedID, storedUserCode string
	if err := testDB.QueryRowContext(ctx,
		`SELECT id, user_code FROM oidc_device_codes WHERE id = $1`, device.Record.ID).
		Scan(&storedID, &storedUserCode); err != nil {
		t.Fatalf("query device code row: %v", err)
	}
	if storedID != device.Record.ID || storedUserCode == device.UserCode || len(storedUserCode) != 64 {
		t.Fatalf("stored device row id=%q user_code=%q plaintext=%q", storedID, storedUserCode, device.UserCode)
	}
	if _, err := owner.CreateDeviceCode(ctx, store.OAuthDeviceCodeCreateParams{
		ClientID: "oauth_fc_disabled", ExpiresAt: deviceExpiry,
	}); !errors.Is(err, store.ErrOAuthClientDisabled) {
		t.Fatalf("disabled client CreateDeviceCode err = %v", err)
	}

	polled, status, err := owner.PollDeviceCode(ctx, device.DeviceCode, "oauth_fc1")
	if err != nil || status != core.OAuthDeviceCodeStatusPending || polled.UserID != nil {
		t.Fatalf("Poll pending = %+v, %s, %v", polled, status, err)
	}
	if _, _, err := owner.PollDeviceCode(ctx, device.DeviceCode, "oauth_fc2"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-client poll err = %v", err)
	}
	if _, _, err := other.PollDeviceCode(ctx, device.DeviceCode, "oauth_fc1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-user poll err = %v", err)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, device.DeviceCode, "oauth_fc1"); !errors.Is(err, store.ErrOAuthDeviceCodeNotApproved) {
		t.Fatalf("consume pending device err = %v", err)
	}
	if _, err := other.ApproveDeviceCode(ctx, device.UserCode); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("cross-user approve err = %v", err)
	}
	approved, err := owner.ApproveDeviceCode(ctx, device.UserCode)
	if err != nil || approved.UserID == nil || *approved.UserID != "oauth_f1" || approved.ConsumedAt != nil {
		t.Fatalf("ApproveDeviceCode = %+v, %v", approved, err)
	}
	if _, err := owner.ApproveDeviceCode(ctx, device.UserCode); !errors.Is(err, store.ErrOAuthDeviceCodeAlreadyApproved) {
		t.Fatalf("second ApproveDeviceCode err = %v", err)
	}
	if _, err := owner.DenyDeviceCode(ctx, device.UserCode); !errors.Is(err, store.ErrOAuthDeviceCodeAlreadyApproved) {
		t.Fatalf("deny approved device err = %v", err)
	}
	if _, err := other.ApproveDeviceCode(ctx, device.UserCode); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("other approve approved device err = %v", err)
	}
	polled, status, err = owner.PollDeviceCode(ctx, device.DeviceCode, "oauth_fc1")
	if err != nil || status != core.OAuthDeviceCodeStatusApproved || polled.UserID == nil ||
		*polled.UserID != "oauth_f1" {
		t.Fatalf("Poll approved = %+v, %s, %v", polled, status, err)
	}
	if _, _, err := other.PollDeviceCode(ctx, device.DeviceCode, "oauth_fc1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("other poll approved device err = %v", err)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, device.DeviceCode, "oauth_fc2"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("wrong-client consume err = %v", err)
	}
	consumedDevice, err := owner.ConsumeDeviceCode(ctx, device.DeviceCode, "oauth_fc1")
	if err != nil || consumedDevice.ConsumedAt == nil || !consumedDevice.ConsumedAt.Equal(clock.Now()) {
		t.Fatalf("ConsumeDeviceCode = %+v, %v", consumedDevice, err)
	}
	deviceAccess, err := owner.IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID: "oauth_fc1", GrantID: "fgrant_1", ExpiresAt: clock.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("IssueAccessToken for device grant: %v", err)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, device.DeviceCode, "oauth_fc1"); !errors.Is(err, store.ErrOAuthDeviceCodeReused) {
		t.Fatalf("reused ConsumeDeviceCode err = %v", err)
	}
	if _, _, err := owner.ValidateAccessToken(ctx, deviceAccess.Token, "oauth_fc1"); !errors.Is(err, store.ErrOAuthArtifactNotFound) {
		t.Fatalf("device grant access after reuse err = %v", err)
	}

	// Denied and expired device codes.
	deniedIssue, err := owner.CreateDeviceCode(ctx, store.OAuthDeviceCodeCreateParams{
		ClientID: "oauth_fc1", ExpiresAt: clock.Now().Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateDeviceCode deny: %v", err)
	}
	denied, err := owner.DenyDeviceCode(ctx, deniedIssue.UserCode)
	if err != nil || denied.UserID != nil || denied.ConsumedAt == nil {
		t.Fatalf("DenyDeviceCode = %+v, %v", denied, err)
	}
	polled, status, err = owner.PollDeviceCode(ctx, deniedIssue.DeviceCode, "oauth_fc1")
	if err != nil || status != core.OAuthDeviceCodeStatusDenied {
		t.Fatalf("Poll denied = %+v, %s, %v", polled, status, err)
	}
	if _, err := owner.DenyDeviceCode(ctx, deniedIssue.UserCode); !errors.Is(err, store.ErrOAuthDeviceCodeDenied) {
		t.Fatalf("second DenyDeviceCode err = %v", err)
	}
	if _, err := owner.ApproveDeviceCode(ctx, deniedIssue.UserCode); !errors.Is(err, store.ErrOAuthDeviceCodeDenied) {
		t.Fatalf("approve denied device err = %v", err)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, deniedIssue.DeviceCode, "oauth_fc1"); !errors.Is(err, store.ErrOAuthDeviceCodeDenied) {
		t.Fatalf("consume denied device err = %v", err)
	}

	expiredIssue, err := owner.CreateDeviceCode(ctx, store.OAuthDeviceCodeCreateParams{
		ClientID: "oauth_fc1", ExpiresAt: clock.Now().Add(30 * time.Second),
	})
	if err != nil {
		t.Fatalf("CreateDeviceCode expire: %v", err)
	}
	clock.Advance(30 * time.Second)
	if _, status, err := owner.PollDeviceCode(ctx, expiredIssue.DeviceCode, "oauth_fc1"); err != nil ||
		status != core.OAuthDeviceCodeStatusExpired {
		t.Fatalf("Poll expired = %s, %v", status, err)
	}
	if _, err := owner.ApproveDeviceCode(ctx, expiredIssue.UserCode); !errors.Is(err, store.ErrOAuthArtifactExpired) {
		t.Fatalf("approve expired device err = %v", err)
	}
	if _, err := owner.DenyDeviceCode(ctx, expiredIssue.UserCode); !errors.Is(err, store.ErrOAuthArtifactExpired) {
		t.Fatalf("deny expired device err = %v", err)
	}
	if _, err := owner.ConsumeDeviceCode(ctx, expiredIssue.DeviceCode, "oauth_fc1"); !errors.Is(err, store.ErrOAuthArtifactExpired) {
		t.Fatalf("consume expired device err = %v", err)
	}
}

func TestOAuthServerStoreNilDBAndInvalidArguments(t *testing.T) {
	ctx := context.Background()
	clock := &oauthServerTestClock{current: time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)}
	secrets := oauthTestSecrets()
	nilStore := store.NewOAuthServerStore(nil, store.OAuthServerStoreOptions{
		UserID: "oauth_u", Clock: clock.Now, HashSecrets: &secrets,
	})
	if _, err := nilStore.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: "c", ExpiresAt: clock.Now().Add(time.Minute),
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v", err)
	}
	if _, err := nilStore.GetGrant(ctx, "g"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db GetGrant error = %v", err)
	}
	if _, _, err := nilStore.PollDeviceCode(ctx, "d", "c"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db PollDeviceCode error = %v", err)
	}
	missingUser := store.NewOAuthServerStore(testDB, store.OAuthServerStoreOptions{
		Clock: clock.Now, HashSecrets: &secrets,
	})
	if _, err := missingUser.ListConsents(ctx); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("missing user error = %v", err)
	}
	// Secret errors never echo the configured secret.
	noSecretStore := store.NewOAuthServerStore(testDB, store.OAuthServerStoreOptions{
		UserID: "oauth_u", Clock: clock.Now, HashSecrets: &store.HashSecrets{},
	})
	resetDatabase(t)
	insertUser(t, "oauth_u")
	insertOAuthTestClient(t, "c_no_secret", "oauth_u", nil, true, false)
	if _, err := noSecretStore.CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: "c_no_secret", ExpiresAt: clock.Now().Add(time.Minute),
	}); !errors.Is(err, store.ErrMissingKeyVaultsSecret) {
		t.Fatalf("missing hash secret error = %v", err)
	}
	// Store argument validation.
	if _, err := storesWithDB(t).CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID: " ", ExpiresAt: clock.Now().Add(time.Minute),
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("blank client id error = %v", err)
	}
	if _, err := storesWithDB(t).IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID: "c", ExpiresAt: clock.Now(),
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("equal expiry error = %v", err)
	}
}

func storesWithDB(t *testing.T) *store.OAuthServerStore {
	t.Helper()
	secrets := oauthTestSecrets()
	clock := &oauthServerTestClock{current: time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)}
	return store.NewOAuthServerStore(testDB, store.OAuthServerStoreOptions{
		UserID: "oauth_u", Clock: clock.Now, HashSecrets: &secrets,
	})
}
