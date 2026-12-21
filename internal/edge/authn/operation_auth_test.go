package authn

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestAuthenticatorInternalOperationTokenAssembly(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "operation-auth-kid")
	verifier := &HeteroOperationVerifier{Keys: key.jwks(), Now: func() time.Time { return now }}
	auth := &Authenticator{Internal: verifier}
	token := signRS256(t, key, heteroClaims(now, []string{"hetero:ingest", "acceptance:evidence"}))

	req := testReq("POST", "/lobehub.v1.conversation.TopicService/GetTopicTranscriptOperation", map[string]string{
		HeaderAuthorization: "Bearer " + token,
		HeaderWorkspaceID:   "ws_1",
	})
	result, err := auth.AuthenticateOperationToken(context.Background(), req, EdgeInfo{ClientIP: "198.51.100.7"})
	if err != nil {
		t.Fatalf("AuthenticateOperationToken: %v", err)
	}
	if result == nil || result.Claims.OperationID != "op_1" || result.Claims.Subject != "user_1" ||
		result.Actor.PrincipalType() != kernel.PrincipalInternal ||
		result.Actor.HeteroOperationID() != "op_1" ||
		!result.Actor.HasHeteroCapability(kernel.CapHeteroIngest) ||
		result.Actor.ClientIP() != "198.51.100.7" {
		t.Fatalf("operation token result = %+v", result)
	}

	outcome, err := auth.Authenticate(context.Background(), TransportTRPC, req, EdgeInfo{})
	if err != nil {
		t.Fatalf("Authenticate tRPC: %v", err)
	}
	if !outcome.Authenticated() || outcome.Method != "internal_operation" ||
		outcome.PrincipalType != kernel.PrincipalInternal || outcome.Internal == nil ||
		outcome.Actor.HeteroOperationID() != "op_1" {
		t.Fatalf("internal operation outcome = %+v", outcome)
	}
	routeOutcome, err := auth.Authenticate(context.Background(), TransportRouteHandler, req, EdgeInfo{})
	if err != nil || !routeOutcome.Authenticated() || routeOutcome.Method != "internal_operation" {
		t.Fatalf("route handler outcome = %+v err=%v", routeOutcome, err)
	}

	// Workspace header must match the token workspace binding.
	mismatch := testReq("POST", "/trpc/x", map[string]string{
		HeaderAuthorization: "Bearer " + token,
		HeaderWorkspaceID:   "ws_other",
	})
	if _, err := auth.AuthenticateOperationToken(context.Background(), mismatch, EdgeInfo{}); err == nil {
		t.Fatal("mismatched workspace header was accepted")
	} else if !errorsIs(err, ErrForbidden) {
		t.Fatalf("mismatched workspace error = %v, want ErrForbidden", err)
	}
	failed, err := auth.Authenticate(context.Background(), TransportTRPC, mismatch, EdgeInfo{})
	if err != nil {
		t.Fatalf("Authenticate mismatched: %v", err)
	}
	if failed.Authenticated() {
		t.Fatalf("mismatched workspace authenticated: %+v", failed)
	}

	// Missing Bearer / missing verifier.
	if _, err := auth.AuthenticateOperationToken(
		context.Background(), testReq("POST", "/trpc/x", nil), EdgeInfo{},
	); !errorsIs(err, ErrUnauthenticated) {
		t.Fatalf("missing bearer error = %v, want ErrUnauthenticated", err)
	}
	if _, err := (&Authenticator{}).AuthenticateOperationToken(context.Background(), req, EdgeInfo{}); !errorsIs(err, ErrMisconfigured) {
		t.Fatalf("missing verifier error = %v, want ErrMisconfigured", err)
	}

	// A valid operation token can still authorize a route through a liveness port.
	liveness := &fakeOperationLiveness{principal: &HeteroOperationPrincipal{
		UserID: "user_1", WorkspaceID: "ws_1", OperationID: "op_1",
	}}
	scope, err := result.AuthorizeRoute(context.Background(), "verify.getRun", liveness)
	if err != nil || scope.OperationID != "op_1" || scope.UserID != "user_1" {
		t.Fatalf("AuthorizeRoute scope=%+v err=%v", scope, err)
	}
}

func errorsIs(err, target error) bool {
	type iser interface{ Is(error) bool }
	for current := err; current != nil; {
		if current == target {
			return true
		}
		if is, ok := current.(iser); ok && is.Is(target) {
			return true
		}
		unwrapper, ok := current.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		current = unwrapper.Unwrap()
	}
	return false
}
