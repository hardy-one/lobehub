package app

import (
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestAuthActorAuthorization(t *testing.T) {
	if err := authorizeAuthActor(AuthActor{}); err == nil {
		t.Fatal("empty actor must be unauthenticated")
	} else if kind, _ := ErrorKindOf(err); kind != ErrorKindUnauthenticated {
		t.Fatalf("kind = %q", kind)
	}
	if err := authorizeAuthActor(AuthActor{UserID: "user_1", PrincipalType: kernel.PrincipalAnonymous}); err == nil {
		t.Fatal("anonymous actor must be unauthenticated")
	}
	for _, principal := range []kernel.AuthPrincipalType{
		kernel.PrincipalBrowserSession,
		kernel.PrincipalOIDC,
		kernel.PrincipalAPIKey,
		kernel.PrincipalInternal,
	} {
		actor := AuthActor{UserID: "user_1", WorkspaceID: "ws_1", PrincipalType: principal}
		if err := authorizeAuthActor(actor); err != nil {
			t.Fatalf("principal %s rejected: %v", principal, err)
		}
	}
	if err := authorizeAuthActor(AuthActor{UserID: "   ", PrincipalType: kernel.PrincipalBrowserSession}); err == nil {
		t.Fatal("blank user id must be rejected")
	}
}

func TestAuthStoreErrorMapping(t *testing.T) {
	cases := []struct {
		err  error
		kind ErrorKind
	}{
		{store.ErrAuthInvalidArgument, ErrorKindBadRequest},
		{store.ErrAuthEmptyUpdate, ErrorKindBadRequest},
		{store.ErrAuthInvalidInput, ErrorKindBadRequest},
		{store.ErrAuthEmailTaken, ErrorKindAlreadyExists},
		{store.ErrAuthUsernameTaken, ErrorKindAlreadyExists},
		{store.ErrAuthPhoneTaken, ErrorKindAlreadyExists},
		{store.ErrAuthNormalizedEmailTaken, ErrorKindAlreadyExists},
		{store.ErrAuthUserIDTaken, ErrorKindAlreadyExists},
		{store.ErrAuthAccountIDTaken, ErrorKindAlreadyExists},
		{store.ErrAuthAuthSessionIDTaken, ErrorKindAlreadyExists},
		{store.ErrAuthAuthSessionTokenTaken, ErrorKindAlreadyExists},
		{store.ErrAuthVerificationIDTaken, ErrorKindAlreadyExists},
		{store.ErrAuthPasskeyIDTaken, ErrorKindAlreadyExists},
		{store.ErrAuthPasskeyCredentialTaken, ErrorKindAlreadyExists},
		{store.ErrAuthTwoFactorIDTaken, ErrorKindAlreadyExists},
		{store.ErrAuthConflict, ErrorKindAlreadyExists},
		{store.ErrAuthReferenceViolation, ErrorKindFailedPrecondition},
	}
	for _, tc := range cases {
		mapped := mapAuthStoreError("op", tc.err)
		kind, ok := ErrorKindOf(mapped)
		if !ok || kind != tc.kind {
			t.Fatalf("map(%v) = %v (%v), want %s", tc.err, kind, mapped, tc.kind)
		}
		if tc.kind == ErrorKindAlreadyExists && !IsAlreadyExists(mapped) {
			t.Fatalf("IsAlreadyExists(%v) = false", mapped)
		}
	}
	internal := mapAuthStoreError("op", errors.New("boom: SELECT secret"))
	if kind, _ := ErrorKindOf(internal); kind != ErrorKindInternal {
		t.Fatalf("unknown error kind = %q", kind)
	}
	if internal.Error() != "internal error" {
		t.Fatalf("internal message = %q", internal.Error())
	}
}

func TestAuthProfileValidationMessages(t *testing.T) {
	if got := profileValidationError(core.ErrUsernameRequired); got.Error() != "username must not be empty" {
		t.Fatalf("username required message = %q", got.Error())
	}
	if got := profileValidationError(core.ErrUsernameTooLong); got.Error() != "username must be at most 64 characters" {
		t.Fatalf("username long message = %q", got.Error())
	}
	if got := profileValidationError(core.ErrUsernameInvalid); got.Error() != "username may contain only letters, numbers and underscores" {
		t.Fatalf("username invalid message = %q", got.Error())
	}
	if got := profileValidationError(core.ErrFullNameTooLong); got.Error() != "fullName must be at most 64 characters" {
		t.Fatalf("fullName message = %q", got.Error())
	}
	if got := profileValidationError(core.ErrInterestTooLong); got.Error() != "each interest must be at most 64 characters" {
		t.Fatalf("interest message = %q", got.Error())
	}
}
