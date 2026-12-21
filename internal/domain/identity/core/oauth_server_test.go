package core

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestValidateOAuthIdentifiersAndCredentials(t *testing.T) {
	if got, err := ValidateOAuthClientID(" c1 "); err != nil || got != "c1" {
		t.Fatalf("ValidateOAuthClientID = %q, %v", got, err)
	}
	if _, err := ValidateOAuthClientID("   "); !errors.Is(err, ErrOAuthClientIDRequired) {
		t.Fatalf("blank client id err = %v", err)
	}
	if _, err := ValidateOAuthClientID(strings.Repeat("a", OAuthIDMaxLength+1)); !errors.Is(err, ErrOAuthClientIDTooLong) {
		t.Fatalf("too long client id err = %v", err)
	}
	if got, err := ValidateOAuthGrantID(""); err != nil || got != "" {
		t.Fatalf("empty grant id = %q, %v", got, err)
	}
	if got, err := ValidateOAuthGrantID(" g1 "); err != nil || got != "g1" {
		t.Fatalf("grant id = %q, %v", got, err)
	}
	if _, err := ValidateOAuthGrantID(strings.Repeat("g", OAuthIDMaxLength+1)); !errors.Is(err, ErrOAuthGrantIDTooLong) {
		t.Fatalf("too long grant id err = %v", err)
	}
	if _, err := ValidateOAuthGrantLookupID("  "); !errors.Is(err, ErrOAuthGrantIDRequired) {
		t.Fatalf("blank grant lookup err = %v", err)
	}
	if _, err := ValidateOAuthCode(""); !errors.Is(err, ErrOAuthCodeRequired) {
		t.Fatalf("blank code err = %v", err)
	}
	if got, err := ValidateOAuthCode(" code "); err != nil || got != "code" {
		t.Fatalf("code = %q, %v", got, err)
	}
	if _, err := ValidateOAuthToken(""); !errors.Is(err, ErrOAuthTokenRequired) {
		t.Fatalf("blank token err = %v", err)
	}
	if _, err := ValidateOAuthInteractionID(" "); !errors.Is(err, ErrOAuthInteractionIDReq) {
		t.Fatalf("blank interaction id err = %v", err)
	}
	if _, err := ValidateOAuthSessionID(""); !errors.Is(err, ErrOAuthSessionIDRequired) {
		t.Fatalf("blank session id err = %v", err)
	}
	if _, err := ValidateOAuthDeviceCode(""); !errors.Is(err, ErrOAuthDeviceCodeRequired) {
		t.Fatalf("blank device code err = %v", err)
	}
	if _, err := ValidateOAuthUserCode("  "); !errors.Is(err, ErrOAuthUserCodeRequired) {
		t.Fatalf("blank user code err = %v", err)
	}
}

func TestValidateOAuthExpiresAt(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if err := ValidateOAuthExpiresAt(time.Time{}, now); !errors.Is(err, ErrOAuthExpiresAtRequired) {
		t.Fatalf("zero expiry err = %v", err)
	}
	if err := ValidateOAuthExpiresAt(now, now); !errors.Is(err, ErrOAuthExpiresAtNotFuture) {
		t.Fatalf("equal expiry err = %v", err)
	}
	if err := ValidateOAuthExpiresAt(now.Add(-time.Second), now); !errors.Is(err, ErrOAuthExpiresAtNotFuture) {
		t.Fatalf("past expiry err = %v", err)
	}
	if err := ValidateOAuthExpiresAt(now.Add(time.Second), now); err != nil {
		t.Fatalf("future expiry err = %v", err)
	}
	if err := ValidateOAuthOptionalExpiresAt(nil, now); err != nil {
		t.Fatalf("nil optional expiry err = %v", err)
	}
	past := now.Add(-time.Second)
	if err := ValidateOAuthOptionalExpiresAt(&past, now); !errors.Is(err, ErrOAuthExpiresAtNotFuture) {
		t.Fatalf("past optional expiry err = %v", err)
	}
	if IsOAuthExpired(now, now) != true || IsOAuthExpired(now.Add(time.Nanosecond), now) != false {
		t.Fatal("IsOAuthExpired boundary mismatch")
	}
}

func TestNormalizeAndValidateOAuthConsentScopes(t *testing.T) {
	if _, err := NormalizeAndValidateOAuthConsentScopes(nil); !errors.Is(err, ErrOAuthScopesRequired) {
		t.Fatalf("nil scopes err = %v", err)
	}
	if _, err := NormalizeAndValidateOAuthConsentScopes([]string{"openid", "  "}); !errors.Is(err, ErrOAuthScopeBlank) {
		t.Fatalf("blank scope err = %v", err)
	}
	got, err := NormalizeAndValidateOAuthConsentScopes([]string{" openid ", "profile", "openid", "email"})
	if err != nil {
		t.Fatalf("valid scopes err = %v", err)
	}
	want := []string{"openid", "profile", "email"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scopes = %#v, want %#v", got, want)
	}
}

func TestOAuthRefreshTokenGraceAndActive(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	expires := now.Add(time.Hour)
	consumed := now.Add(-OAuthRefreshTokenGracePeriod)
	if !IsOAuthRefreshTokenWithinGrace(&consumed, now) {
		t.Fatal("boundary consumed_at + 180s should still be within grace")
	}
	if IsOAuthRefreshTokenWithinGrace(&consumed, now.Add(time.Nanosecond)) {
		t.Fatal("after grace end must not be within grace")
	}
	if IsOAuthRefreshTokenWithinGrace(nil, now) {
		t.Fatal("nil consumed_at is not within grace")
	}
	if !IsOAuthRefreshTokenActive(expires, nil, now) {
		t.Fatal("unconsumed unexpired token should be active")
	}
	if !IsOAuthRefreshTokenActive(expires, &consumed, now) {
		t.Fatal("consumed token at grace boundary should be active")
	}
	after := now.Add(time.Nanosecond)
	if IsOAuthRefreshTokenActive(expires, &consumed, after) {
		t.Fatal("consumed token past grace should be inactive")
	}
	if IsOAuthRefreshTokenActive(now, nil, now) {
		t.Fatal("expired token should be inactive")
	}
}

func TestDeriveOAuthDeviceCodeStatus(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	future := now.Add(time.Minute)
	past := now
	user := "user_1"
	area := "  "
	consumed := now.Add(-time.Second)

	cases := []struct {
		name       string
		expiresAt  time.Time
		userID     *string
		consumedAt *time.Time
		want       OAuthDeviceCodeStatus
	}{
		{"pending", future, nil, nil, OAuthDeviceCodeStatusPending},
		{"blank user stays pending", future, &area, nil, OAuthDeviceCodeStatusPending},
		{"approved", future, &user, nil, OAuthDeviceCodeStatusApproved},
		{"consumed", future, &user, &consumed, OAuthDeviceCodeStatusConsumed},
		{"denied", future, nil, &consumed, OAuthDeviceCodeStatusDenied},
		{"denied keeps no user", future, &area, &consumed, OAuthDeviceCodeStatusDenied},
		{"expired precedence over approved", past, &user, nil, OAuthDeviceCodeStatusExpired},
		{"expired precedence over pending", past.Add(-time.Second), nil, nil, OAuthDeviceCodeStatusExpired},
		{"expired precedence over consumed", past, &user, &consumed, OAuthDeviceCodeStatusExpired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DeriveOAuthDeviceCodeStatus(tc.expiresAt, tc.userID, tc.consumedAt, now); got != tc.want {
				t.Fatalf("status = %s, want %s", got, tc.want)
			}
		})
	}
}
