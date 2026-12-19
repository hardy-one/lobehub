package authn

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAPIKeyScopeGuards(t *testing.T) {
	if err := RequireAPIKeyScopes([]string{"file:write"}, "file:read", "file:write"); err != nil {
		t.Fatalf("write implication should satisfy read+write: %v", err)
	}
	if err := RequireAPIKeyScopes([]string{"file:read"}, "file:read", "chat:read"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("missing second scope error = %v", err)
	}
	if err := RequireAPIKeyScopes(nil, "device:operate"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("explicit scope must not be implied by full access: %v", err)
	}

	now := time.Unix(1_800_000_000, 0)
	key := validAPIKeyString(DefaultAPIKeyPrefix)
	scopes := []string{"file:read"}
	store := &fakeAPIKeyStore{record: &APIKeyRecord{
		ID: "key_1", Name: "restricted", UserID: "user_1", Enabled: true, Scopes: &scopes,
	}}
	verifier, _ := newAPIKeyVerifier(store, now)
	result, err := verifier.Verify(context.Background(), TransportTRPC,
		testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key}), EdgeInfo{})
	assertNoError(t, err)
	if err := result.RequireScopes("file:read"); err != nil {
		t.Fatalf("result allowed scope rejected: %v", err)
	}
	if err := result.RequireScopes("file:write"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("result missing scope error = %v", err)
	}
	var nilResult *APIKeyResult
	if err := nilResult.RequireScopes("file:read"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("nil result error = %v", err)
	}

	outcome := &AuthOutcome{Actor: result.Actor, APIKey: result}
	if err := outcome.RequireAPIKeyScopes("file:read"); err != nil {
		t.Fatalf("outcome allowed scope rejected: %v", err)
	}
	if err := outcome.RequireAPIKeyScopes("chat:read"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("outcome missing scope error = %v", err)
	}
	var nonAPIKey AuthOutcome
	if err := nonAPIKey.RequireAPIKeyScopes("file:read"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-api-key outcome error = %v", err)
	}
	var nilOutcome *AuthOutcome
	if err := nilOutcome.RequireAPIKeyScopes("file:read"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("nil outcome error = %v", err)
	}
}
