package authn

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestParseJWKSAndVerifyRS256(t *testing.T) {
	key := newTestKey(t, "kid-1")
	other := newTestKey(t, "kid-old")
	parsed, err := ParseJWKS(key.jwksJSON(t))
	assertNoError(t, err)

	now := time.Unix(1_800_000_000, 0)
	claims := baseClaims(now)
	claims["scope"] = "openid"
	token := signRS256(t, key, claims)

	verified, err := parsed.VerifyRS256(token, JWTVerifyOptions{Now: now, RequireExp: true})
	assertNoError(t, err)
	if verified.Header.Kid != "kid-1" || verified.Claims["sub"] != "user_1" {
		t.Fatalf("unexpected verified token: %+v", verified)
	}

	// Tokens without kid fall back to trying every retained key.
	noKid := signRS256WithHeader(t, other, map[string]any{"alg": "RS256"}, claims)
	keys := NewJWKS(JWKKey{KID: "kid-1", Public: &key.private.PublicKey}, JWKKey{KID: "kid-old", Public: &other.private.PublicKey})
	verified, err = keys.VerifyRS256(noKid, JWTVerifyOptions{Now: now, RequireExp: true})
	assertNoError(t, err)
	if verified.Claims["sub"] != "user_1" {
		t.Fatalf("unexpected claims: %+v", verified.Claims)
	}

	// Tampered signature is rejected.
	tampered := token[:len(token)-4] + "AAAA"
	_, err = parsed.VerifyRS256(tampered, JWTVerifyOptions{Now: now, RequireExp: true})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Expired token is rejected with ErrExpired.
	expired := signRS256(t, key, baseClaims(now.Add(-2*time.Hour)))
	_, err = parsed.VerifyRS256(expired, JWTVerifyOptions{Now: now, RequireExp: true})
	assertErrorIs(t, err, ErrExpired)

	// alg=none / HS256 confusion is rejected.
	noneToken := signRS256WithHeader(t, key, map[string]any{"alg": "none"}, claims)
	_, err = parsed.VerifyRS256(noneToken, JWTVerifyOptions{Now: now, RequireExp: true})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Wrong kid is rejected.
	wrongKid := signRS256WithHeader(t, key, map[string]any{"alg": "RS256", "kid": "missing"}, claims)
	_, err = parsed.VerifyRS256(wrongKid, JWTVerifyOptions{Now: now, RequireExp: true})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Malformed compact JWT is rejected.
	_, err = parsed.VerifyRS256("not-a-jwt", JWTVerifyOptions{Now: now})
	assertErrorIs(t, err, ErrInvalidCredential)

	// ParseJWKS rejects empty / non-RS256 sets.
	if _, err := ParseJWKS([]byte(`{"keys":[]}`)); err == nil {
		t.Fatal("expected empty JWKS error")
	}
	if _, err := ParseJWKS([]byte(`{"keys":[{"kty":"EC","alg":"ES256"}]}`)); err == nil {
		t.Fatal("expected no-RSA JWKS error")
	}
}

func TestSessionCookieConfig(t *testing.T) {
	cases := []struct {
		name    string
		cfg     SessionCookieConfig
		want    string
		wantErr bool
	}{
		{name: "default", cfg: SessionCookieConfig{}, want: "better-auth.session_token"},
		{name: "custom prefix", cfg: SessionCookieConfig{Prefix: "lobehub-oss"}, want: "lobehub-oss.session_token"},
		{name: "secure default", cfg: SessionCookieConfig{Secure: true}, want: "__Secure-better-auth.session_token"},
		{name: "secure custom", cfg: SessionCookieConfig{Prefix: "lobehub", Secure: true}, want: "__Secure-lobehub.session_token"},
		{name: "override", cfg: SessionCookieConfig{OverrideName: "my_session"}, want: "my_session"},
		{name: "invalid prefix", cfg: SessionCookieConfig{Prefix: "bad prefix"}, wantErr: true},
		{name: "invalid override", cfg: SessionCookieConfig{OverrideName: "bad;cookie"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.cfg.Name()
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			assertNoError(t, err)
			if got != tc.want {
				t.Fatalf("name = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSessionVerifierPositiveAndNegative(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	record := &SessionRecord{
		ID:        "ssn_1",
		UserID:    "user_1",
		ExpiresAt: now.Add(time.Hour),
		User:      UserStatus{Exists: true},
	}
	store := &fakeSessionStore{record: record}
	verifier := &SessionVerifier{
		Store:   store,
		Cookies: SessionCookieConfig{Secure: true},
		Clock:   func() time.Time { return now },
	}
	req := testReqWithCookie("__Secure-better-auth.session_token", "signed-token")
	req.Header.Set(HeaderWorkspaceID, " ws_1 ")
	edge := EdgeInfo{ClientIP: "198.51.100.5", ClientGeo: &kernel.ClientGeo{Country: "JP", City: "Tokyo"}}

	result, err := verifier.Verify(context.Background(), req, edge)
	assertNoError(t, err)
	if store.gotToken != "signed-token" || store.calls != 1 {
		t.Fatalf("store token/calls = %q/%d", store.gotToken, store.calls)
	}
	if result.UserID != "user_1" || result.WorkspaceID != "ws_1" || result.Actor.PrincipalType() != kernel.PrincipalBrowserSession {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Actor.UserID() != "user_1" || result.Actor.WorkspaceID() != "ws_1" {
		t.Fatalf("unexpected actor identity: %q/%q", result.Actor.UserID(), result.Actor.WorkspaceID())
	}
	if result.Actor.ClientIP() != "198.51.100.5" || result.Actor.ClientGeo().Country != "JP" {
		t.Fatalf("unexpected edge info: %q %+v", result.Actor.ClientIP(), result.Actor.ClientGeo())
	}

	// Missing cookie.
	noCookie := testReq("GET", "/trpc/topic.list", nil)
	_, err = verifier.Verify(context.Background(), noCookie, EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)

	// Expired session.
	store.record = &SessionRecord{ID: "ssn_1", UserID: "user_1", ExpiresAt: now.Add(-time.Second), User: UserStatus{Exists: true}}
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrExpired)

	// Banned active user.
	banFuture := now.Add(time.Hour)
	store.record = &SessionRecord{
		ID: "ssn_1", UserID: "user_1", ExpiresAt: now.Add(time.Hour),
		User: UserStatus{Exists: true, Banned: true, BanExpiresAt: &banFuture},
	}
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrUserInactive)

	// Expired ban is allowed again.
	banPast := now.Add(-time.Hour)
	store.record = &SessionRecord{
		ID: "ssn_1", UserID: "user_1", ExpiresAt: now.Add(time.Hour),
		User: UserStatus{Exists: true, Banned: true, BanExpiresAt: &banPast},
	}
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertNoError(t, err)

	// Non-existent user.
	store.record = &SessionRecord{ID: "ssn_1", UserID: "user_1", ExpiresAt: now.Add(time.Hour), User: UserStatus{Exists: false}}
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrUserInactive)

	// Session missing.
	store.record = nil
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)

	// Store error normalized to unauthenticated.
	store.record = record
	store.err = errors.New("db down")
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)

	// Missing port is misconfiguration.
	_, err = (&SessionVerifier{}).Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrMisconfigured)

	// Wrong cookie name (non-secure deployment) does not authenticate.
	nonSecure := &SessionVerifier{Store: &fakeSessionStore{record: record}, Clock: func() time.Time { return now }}
	_, err = nonSecure.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)
	if strings.Contains(store.gotToken, "signed-token") && store.calls > 0 && false {
		t.Fatal("unreachable")
	}
}
