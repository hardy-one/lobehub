package authn

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type fakeOIDCValidator struct {
	claims *OIDCTokenClaims
	err    error
	calls  int
}

func (f *fakeOIDCValidator) ValidateOIDC(_ context.Context, _ string) (*OIDCTokenClaims, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.claims, nil
}

func newOIDCVerifier(t *testing.T, key *testKey, now time.Time, users *fakeUsers) (*OIDCVerifier, *JWKSOIDCValidator) {
	t.Helper()
	validator := &JWKSOIDCValidator{Keys: key.jwks(), Clock: func() time.Time { return now }}
	return &OIDCVerifier{
		Validator: validator,
		Users:     users,
		Transport: TransportTRPC,
		Clock:     func() time.Time { return now },
	}, validator
}

func TestOIDCVerifierPositiveAndNegative(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "oidc-kid")
	users := &fakeUsers{active: true}
	verifier, _ := newOIDCVerifier(t, key, now, users)

	claims := baseClaims(now)
	claims["client_id"] = "lca_app"
	claims["scope"] = "openid profile"
	token := signRS256(t, key, claims)

	req := testReq("POST", "/trpc/topic.list", map[string]string{
		HeaderOIDCAuth:    token,
		HeaderWorkspaceID: "ws_2",
	})
	result, err := verifier.Verify(context.Background(), req, EdgeInfo{ClientIP: "198.51.100.5"})
	assertNoError(t, err)
	if result.UserID != "user_1" || result.Actor.PrincipalType() != kernel.PrincipalOIDC {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.WorkspaceID != "ws_2" || result.Actor.WorkspaceID() != "ws_2" {
		t.Fatalf("workspace = %q", result.WorkspaceID)
	}
	if result.Actor.ClientIP() != "198.51.100.5" {
		t.Fatalf("client ip = %q", result.Actor.ClientIP())
	}
	if users.gotID != "user_1" || users.calls != 1 {
		t.Fatalf("users lookup = %q/%d", users.gotID, users.calls)
	}

	// Missing header.
	_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/topic.list", nil), EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)

	// Expired JWT.
	expiredToken := signRS256(t, key, baseClaims(now.Add(-2*time.Hour)))
	_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: expiredToken}), EdgeInfo{})
	assertErrorIs(t, err, ErrExpired)

	// Tampered signature.
	tampered := token[:len(token)-6] + "AAAAAA"
	_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: tampered}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Inactive user.
	users.active = false
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrUserInactive)
	users.active = true

	// Device gateway / MCP callback purposes are not user logins.
	for _, purpose := range []string{ManagedDeviceJWTPurpose, DeviceExecJWTPurpose, TunnelAccessJWTPurpose, WorkspaceDeviceConnectPurpose, MCPDeviceCallbackPurpose} {
		claims := baseClaims(now)
		claims["purpose"] = purpose
		token := signRS256(t, key, claims)
		_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: token}), EdgeInfo{})
		assertErrorIs(t, err, ErrInvalidCredential)
	}

	// Missing sub.
	noSub := baseClaims(now)
	delete(noSub, "sub")
	tokenNoSub := signRS256(t, key, noSub)
	_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: tokenNoSub}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Client token without owner (sub == client_id).
	noOwner := baseClaims(now)
	noOwner["sub"] = "client_1"
	noOwner["client_id"] = "client_1"
	tokenNoOwner := signRS256(t, key, noOwner)
	_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: tokenNoOwner}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)
}

func TestOIDCScopedAndClientCredentialsTokens(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "oidc-kid-2")
	users := &fakeUsers{active: true}

	// Scoped OAuth token is rejected on tRPC by default.
	scopedClaims := baseClaims(now)
	scopedClaims["client_id"] = "lca_app"
	scopedClaims["scope"] = "openid file:read"
	scopedToken := signRS256(t, key, scopedClaims)
	trpcVerifier, _ := newOIDCVerifier(t, key, now, users)
	_, err := trpcVerifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: scopedToken}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// OpenAPI allows scoped tokens and narrows them to API scopes.
	openapiVerifier, _ := newOIDCVerifier(t, key, now, users)
	openapiVerifier.Transport = TransportOpenAPI
	openapiVerifier.AllowScopedTokens = true
	openapiReq := testReq("GET", "/api/v1/files", map[string]string{HeaderAuthorization: "Bearer " + scopedToken})
	result, err := openapiVerifier.Verify(context.Background(), openapiReq, EdgeInfo{})
	assertNoError(t, err)
	if len(result.Scopes) != 1 || result.Scopes[0] != "file:read" {
		t.Fatalf("scopes = %v", result.Scopes)
	}
	if result.Actor.UserID() != "user_1" {
		t.Fatalf("user = %q", result.Actor.UserID())
	}

	// Dynamic client token without scope is still narrowed to an empty slice.
	dynamicClaims := baseClaims(now)
	dynamicClaims["client_id"] = "lcd_dynamic"
	dynamicToken := signRS256(t, key, dynamicClaims)
	result, err = openapiVerifier.Verify(context.Background(), testReq("GET", "/api/v1/files", map[string]string{HeaderAuthorization: "Bearer " + dynamicToken}), EdgeInfo{})
	assertNoError(t, err)
	if result.Scopes == nil || len(result.Scopes) != 0 {
		t.Fatalf("expected restricted empty scopes, got %#v", result.Scopes)
	}
	_, err = trpcVerifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: dynamicToken}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// client_credentials token needs allow flag and owner claim.
	ccClaims := baseClaims(now)
	ccClaims["sub"] = "client_cred"
	ccClaims["client_id"] = "lca_machine"
	ccClaims["lobehub_owner"] = "owner_user"
	ccClaims["lobehub_workspace"] = "ws_9"
	ccClaims["scope"] = "openid file:read"
	ccToken := signRS256(t, key, ccClaims)
	_, err = openapiVerifier.Verify(context.Background(), testReq("GET", "/api/v1/files", map[string]string{HeaderAuthorization: "Bearer " + ccToken}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	openapiVerifier.AllowClientCredentials = true
	result, err = openapiVerifier.Verify(context.Background(), testReq("GET", "/api/v1/files", map[string]string{HeaderAuthorization: "Bearer " + ccToken, HeaderWorkspaceID: "ws_header"}), EdgeInfo{})
	assertNoError(t, err)
	if !result.ClientCredentials || result.UserID != "owner_user" || result.WorkspaceID != "ws_9" {
		t.Fatalf("client credentials result = %+v", result)
	}
	if len(result.Scopes) != 1 || result.Scopes[0] != "file:read" {
		t.Fatalf("client credentials scopes = %v", result.Scopes)
	}

	// OpenAPI ignores Oidc-Auth header and requires Authorization Bearer.
	_, err = openapiVerifier.Verify(context.Background(), testReq("GET", "/api/v1/files", map[string]string{HeaderOIDCAuth: scopedToken}), EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)

	// tRPC ignores Authorization Bearer and requires Oidc-Auth.
	_, err = trpcVerifier.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderAuthorization: "Bearer " + scopedToken}), EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)
}

func TestOIDCVerifierInjectedPort(t *testing.T) {
	validator := &fakeOIDCValidator{claims: &OIDCTokenClaims{
		Subject: "user_port",
		Claims:  map[string]any{},
	}}
	users := &fakeUsers{active: true}
	verifier := &OIDCVerifier{Validator: validator, Users: users, Transport: TransportTRPC}
	req := testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: "any-token"})
	result, err := verifier.Verify(context.Background(), req, EdgeInfo{})
	assertNoError(t, err)
	if result.UserID != "user_port" || validator.calls != 1 {
		t.Fatalf("unexpected result: %+v calls=%d", result, validator.calls)
	}
}
