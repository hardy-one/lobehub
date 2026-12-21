package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func oauthServerTestActor(userID string) OAuthServerActor {
	return OAuthServerActor{
		UserID:        userID,
		PrincipalType: kernel.PrincipalBrowserSession,
	}
}

func requireOAuthServerErrorKind(t *testing.T, err error, want ErrorKind) *Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected app error %s, got nil", want)
	}
	var appErr *Error
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *app.Error, got %T: %v", err, err)
	}
	if appErr.Kind() != want {
		t.Fatalf("kind = %s, want %s (err=%v)", appErr.Kind(), want, err)
	}
	return appErr
}

func TestOAuthServerServiceValidationAndNilDB(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	svc := NewOAuthServerService(nil, WithOAuthServerClock(clock))
	actor := oauthServerTestActor("oauth_actor")
	future := now.Add(time.Minute)

	// Actor authorization happens before any store access.
	if _, err := svc.CreateAuthorizationCode(ctx, OAuthServerActor{UserID: "u", PrincipalType: kernel.PrincipalAnonymous},
		CreateOAuthAuthorizationCodeInput{ClientID: "c", ExpiresAt: future}); err == nil {
		t.Fatal("anonymous actor accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindUnauthenticated)
	}
	if _, err := svc.CreateAuthorizationCode(ctx, OAuthServerActor{UserID: " ", PrincipalType: kernel.PrincipalBrowserSession},
		CreateOAuthAuthorizationCodeInput{ClientID: "c", ExpiresAt: future}); err == nil {
		t.Fatal("blank user accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindUnauthenticated)
	}

	// Input validation rejects malformed requests without touching the store.
	badCodeInputs := []CreateOAuthAuthorizationCodeInput{
		{ClientID: "", ExpiresAt: future},
		{ClientID: "c", ExpiresAt: time.Time{}},
		{ClientID: "c", ExpiresAt: now},
		{ClientID: "c", GrantID: strings.Repeat("g", 256), ExpiresAt: future},
	}
	for _, input := range badCodeInputs {
		if _, err := svc.CreateAuthorizationCode(ctx, actor, input); err == nil {
			t.Fatalf("bad code input accepted: %+v", input)
		} else {
			requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
		}
	}
	if _, err := svc.ConsumeAuthorizationCode(ctx, actor, " ", "c"); err == nil {
		t.Fatal("blank code accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.ConsumeAuthorizationCode(ctx, actor, "code", ""); err == nil {
		t.Fatal("blank code client accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.IssueAccessToken(ctx, actor, IssueOAuthAccessTokenInput{
		ClientID: "", ExpiresAt: future,
	}); err == nil {
		t.Fatal("blank access client accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, _, err := svc.ValidateAccessToken(ctx, actor, "", "c"); err == nil {
		t.Fatal("blank token accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.RotateRefreshToken(ctx, actor, "token", "c", &now); err == nil {
		t.Fatal("past rotate expiry accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.UpsertGrant(ctx, actor, UpsertOAuthGrantInput{
		ID: strings.Repeat("g", 256), ClientID: "c", ExpiresAt: future,
	}); err == nil {
		t.Fatal("too long grant id accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.GrantConsent(ctx, actor, GrantOAuthConsentInput{
		ClientID: "c", Scopes: []string{"openid", " "},
	}); err == nil {
		t.Fatal("blank consent scope accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.GrantConsent(ctx, actor, GrantOAuthConsentInput{
		ClientID: "c", Scopes: nil,
	}); err == nil {
		t.Fatal("nil consent scopes accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.CreateInteraction(ctx, actor, CreateOAuthInteractionInput{
		ExpiresAt: time.Time{},
	}); err == nil {
		t.Fatal("zero interaction expiry accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.GetInteraction(ctx, actor, " "); err == nil {
		t.Fatal("blank interaction id accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.CreateOAuthSession(ctx, actor, CreateOAuthSessionInput{
		ExpiresAt: now,
	}); err == nil {
		t.Fatal("equal session expiry accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.GetOAuthSession(ctx, actor, ""); err == nil {
		t.Fatal("blank session id accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, _, err := svc.PollDeviceCode(ctx, actor, " ", "c"); err == nil {
		t.Fatal("blank device code accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.ApproveDeviceCode(ctx, actor, "  "); err == nil {
		t.Fatal("blank user code accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}
	if _, err := svc.ConsumeDeviceCode(ctx, actor, "dc", " "); err == nil {
		t.Fatal("blank consume client accepted")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindBadRequest)
	}

	// Valid input with a nil database returns fixed internal errors.
	if _, err := svc.CreateAuthorizationCode(ctx, actor, CreateOAuthAuthorizationCodeInput{
		ClientID: "c", ExpiresAt: future,
	}); err == nil {
		t.Fatal("nil db expected error")
	} else {
		appErr := requireOAuthServerErrorKind(t, err, ErrorKindInternal)
		if appErr.Message() != "internal error" {
			t.Fatalf("internal message = %q", appErr.Message())
		}
	}
	if _, err := svc.UpsertGrant(ctx, actor, UpsertOAuthGrantInput{
		ClientID: "c", ExpiresAt: future,
	}); err == nil {
		t.Fatal("nil db grant expected error")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindInternal)
	}
	if _, err := svc.CreateDeviceCode(ctx, actor, CreateOAuthDeviceCodeInput{
		ClientID: "c", ExpiresAt: future,
	}); err == nil {
		t.Fatal("nil db device expected error")
	} else {
		requireOAuthServerErrorKind(t, err, ErrorKindInternal)
	}
}

func TestMapOAuthServerStoreError(t *testing.T) {
	cases := []struct {
		err     error
		kind    ErrorKind
		message string
	}{
		{store.ErrNilDB, ErrorKindInternal, "internal error"},
		{store.ErrOAuthClientUnavailable, ErrorKindNotFound, "oauth client not found"},
		{store.ErrOAuthClientDisabled, ErrorKindFailedPrecondition, "oauth client is disabled"},
		{store.ErrOAuthArtifactNotFound, ErrorKindNotFound, "grant not found"},
		{store.ErrOAuthArtifactExpired, ErrorKindFailedPrecondition, "grant expired"},
		{store.ErrOAuthCodeReused, ErrorKindFailedPrecondition, "authorization code already consumed"},
		{store.ErrOAuthRefreshTokenReused, ErrorKindFailedPrecondition, "refresh token reuse detected"},
		{store.ErrOAuthDeviceCodeNotApproved, ErrorKindFailedPrecondition, "device code has not been approved"},
		{store.ErrOAuthDeviceCodeDenied, ErrorKindFailedPrecondition, "device code was denied"},
		{store.ErrOAuthDeviceCodeAlreadyApproved, ErrorKindFailedPrecondition, "device code already approved"},
		{store.ErrOAuthDeviceCodeReused, ErrorKindFailedPrecondition, "device code already consumed"},
		{store.ErrDataInvalidArgument, ErrorKindBadRequest, "invalid request"},
		{store.ErrDataConflict, ErrorKindAlreadyExists, "resource already exists"},
		{store.ErrDataInvalidInput, ErrorKindBadRequest, "invalid input"},
		{store.ErrDataReferenceViolation, ErrorKindFailedPrecondition, "referenced resource does not exist"},
		{errors.New("unexpected raw sql detail"), ErrorKindInternal, "internal error"},
	}
	for _, tc := range cases {
		mapped := mapOAuthServerStoreError("test op", "grant", tc.err)
		if mapped == nil {
			t.Fatalf("map %v returned nil", tc.err)
		}
		appErr := requireOAuthServerErrorKind(t, mapped, tc.kind)
		if appErr.Message() != tc.message {
			t.Fatalf("map %v message = %q, want %q", tc.err, appErr.Message(), tc.message)
		}
		if strings.Contains(appErr.Message(), "sql") || strings.Contains(appErr.Message(), "unexpected") {
			t.Fatalf("mapped error leaked cause: %q", appErr.Message())
		}
	}
	if mapped := mapOAuthServerStoreError("op", "grant", context.Canceled); !errors.Is(mapped, context.Canceled) {
		t.Fatalf("canceled mapping = %v", mapped)
	}
	if mapped := mapOAuthServerStoreError("op", "grant", context.DeadlineExceeded); !errors.Is(mapped, context.DeadlineExceeded) {
		t.Fatalf("deadline mapping = %v", mapped)
	}
	if mapped := mapOAuthServerStoreError("op", "grant", nil); mapped != nil {
		t.Fatalf("nil mapping = %v", mapped)
	}
}
