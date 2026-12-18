package authn

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func newAPIKeyVerifier(store *fakeAPIKeyStore, now time.Time) (*APIKeyVerifier, *fakeLastUsed) {
	lastUsed := newFakeLastUsed()
	return &APIKeyVerifier{
		Store:    store,
		LastUsed: lastUsed,
		Clock:    func() time.Time { return now },
	}, lastUsed
}

func TestAPIKeyFormatAndScopes(t *testing.T) {
	prefix := DefaultAPIKeyPrefix
	key := validAPIKeyString(prefix)
	if !ValidateAPIKeyFormat(key, prefix) {
		t.Fatal("expected generated key format to be valid")
	}
	legacy := prefix + strings.Repeat("b", 16)
	if !ValidateAPIKeyFormat(legacy, prefix) {
		t.Fatal("expected legacy 16-char suffix to be valid")
	}
	if ValidateAPIKeyFormat(strings.ToUpper(key), prefix) {
		t.Fatal("uppercase key must be rejected")
	}
	if ValidateAPIKeyFormat("sk-other-"+strings.Repeat("a", 16), prefix) {
		t.Fatal("wrong prefix must be rejected")
	}
	if ValidateAPIKeyFormat(prefix+strings.Repeat("a", 10), prefix) {
		t.Fatal("wrong suffix length must be rejected")
	}

	if !IsFullAccessAPIKey(nil) || !IsFullAccessAPIKey([]string{"*"}) {
		t.Fatal("nil and ['*'] are full access")
	}
	if IsFullAccessAPIKey([]string{}) || IsFullAccessAPIKey([]string{"file:read"}) {
		t.Fatal("empty/restricted scope lists are not full access")
	}
	if !HasAPIKeyScope(nil, "file:write") {
		t.Fatal("full access key should satisfy normal scopes")
	}
	if HasAPIKeyScope(nil, "device:operate") {
		t.Fatal("full access must not imply explicit scope device:operate")
	}
	if !HasAPIKeyScope([]string{"file:write"}, "file:read") {
		t.Fatal("write should imply read")
	}
	if HasAPIKeyScope([]string{"file:read"}, "file:write") {
		t.Fatal("read must not imply write")
	}
	if !HasAPIKeyScope([]string{"device:operate"}, "device:operate") {
		t.Fatal("explicit scope should be satisfied when named")
	}
	if err := RequireAPIKeyScope([]string{"file:read"}, "file:write"); err == nil {
		t.Fatal("expected missing scope error")
	}
	if ResolveAgentInboxAgentID([]string{"agent-inbox:agt_1"}) != "agt_1" {
		t.Fatal("expected inbox agent id")
	}
	if ResolveAgentInboxAgentID([]string{"agent-inbox:"}) != "" {
		t.Fatal("empty inbox agent id should not resolve")
	}
}

func TestAPIKeyVerifierPositiveAndLastUsed(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := validAPIKeyString(DefaultAPIKeyPrefix)
	record := &APIKeyRecord{
		ID: "key_1", Name: "My key", UserID: "user_1", Enabled: true,
	}
	store := &fakeAPIKeyStore{record: record}
	verifier, lastUsed := newAPIKeyVerifier(store, now)
	req := testReq("POST", "/trpc/topic.list", map[string]string{HeaderAPIKey: key})
	result, err := verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{ClientIP: "198.51.100.5"})
	assertNoError(t, err)
	if result.UserID != "user_1" || result.APIKeyID != "key_1" || result.APIKeyName != "My key" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Actor.PrincipalType() != kernel.PrincipalAPIKey || result.Actor.UserID() != "user_1" {
		t.Fatalf("unexpected actor: %+v", result.Actor)
	}
	if result.Actor.APIKeyScopes() != nil {
		t.Fatalf("NULL scopes should mean full access (nil), got %#v", result.Actor.APIKeyScopes())
	}
	select {
	case id := <-lastUsed.ch:
		if id != "key_1" {
			t.Fatalf("last used id = %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("expected asynchronous last_used update")
	}

	// Restricted key: scopes preserved on result and ActorContext.
	restricted := []string{"file:read"}
	store.record = &APIKeyRecord{ID: "key_2", UserID: "user_1", Enabled: true, Scopes: &restricted}
	result, err = verifier.Verify(context.Background(), TransportTRPC, testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key}), EdgeInfo{})
	assertNoError(t, err)
	if len(result.Scopes) != 1 || result.Scopes[0] != "file:read" {
		t.Fatalf("scopes = %v", result.Scopes)
	}
	if got := result.Actor.APIKeyScopes(); len(got) != 1 || got[0] != "file:read" {
		t.Fatalf("actor scopes = %v", got)
	}

	// Restricted empty list is preserved as non-nil empty on the actor.
	empty := []string{}
	store.record = &APIKeyRecord{ID: "key_3", UserID: "user_1", Enabled: true, Scopes: &empty}
	result, err = verifier.Verify(context.Background(), TransportTRPC, testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key}), EdgeInfo{})
	assertNoError(t, err)
	if result.Scopes == nil || len(result.Scopes) != 0 {
		t.Fatalf("expected empty restricted scopes, got %#v", result.Scopes)
	}
	if result.Actor.APIKeyScopes() == nil || len(result.Actor.APIKeyScopes()) != 0 {
		t.Fatalf("actor lost empty restricted scopes: %#v", result.Actor.APIKeyScopes())
	}
	if HasAPIKeyScope(result.Actor.APIKeyScopes(), "file:read") {
		t.Fatal("restricted empty key must not satisfy file:read")
	}
}

func TestAPIKeyVerifierNegativeStates(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := validAPIKeyString(DefaultAPIKeyPrefix)
	record := &APIKeyRecord{ID: "key_1", UserID: "user_1", Enabled: true}
	store := &fakeAPIKeyStore{record: record}
	verifier, _ := newAPIKeyVerifier(store, now)
	req := testReq("POST", "/trpc/topic.list", map[string]string{HeaderAPIKey: key})

	// Missing header.
	_, err := verifier.Verify(context.Background(), TransportTRPC, testReq("POST", "/trpc/x", nil), EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)

	// Malformed format never hits the store.
	store.calls = 0
	_, err = verifier.Verify(context.Background(), TransportTRPC, testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: "bad-key"}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)
	if store.calls != 0 {
		t.Fatalf("store should not be called for malformed key, calls=%d", store.calls)
	}

	// Unknown key.
	store.record = nil
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Disabled key.
	store.record = &APIKeyRecord{ID: "key_1", UserID: "user_1", Enabled: false}
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Expired key.
	past := now.Add(-time.Second)
	store.record = &APIKeyRecord{ID: "key_1", UserID: "user_1", Enabled: true, ExpiresAt: &past}
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrExpired)

	// Future expiry is accepted.
	future := now.Add(time.Hour)
	store.record = &APIKeyRecord{ID: "key_1", UserID: "user_1", Enabled: true, ExpiresAt: &future}
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)

	// Store error is normalized to invalid credential.
	store.err = context.DeadlineExceeded
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Missing store is misconfiguration.
	_, err = (&APIKeyVerifier{}).Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrMisconfigured)

	// API keys are not accepted on route-handler surfaces.
	store.err = nil
	store.record = record
	_, err = verifier.Verify(context.Background(), TransportRouteHandler, req, EdgeInfo{})
	assertErrorIs(t, err, ErrUnsupportedSurface)
}

func TestAPIKeyVerifierWorkspaceBinding(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := validAPIKeyString(DefaultAPIKeyPrefix)
	store := &fakeAPIKeyStore{}
	lastUsed := newFakeLastUsed()
	workspace := &fakeWorkspacePort{active: true, allowed: true}
	verifier := &APIKeyVerifier{
		Store: store, LastUsed: lastUsed, Workspace: workspace, Clock: func() time.Time { return now },
	}

	// Personal key rejects X-Workspace-Id.
	store.record = &APIKeyRecord{ID: "key_personal", UserID: "user_1", Enabled: true}
	req := testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key, HeaderWorkspaceID: "ws_1"})
	_, err := verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrForbidden)

	// Personal key without workspace header works.
	req = testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key})
	result, err := verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if result.WorkspaceID != "" {
		t.Fatalf("personal workspace = %q", result.WorkspaceID)
	}

	// Workspace key rejects mismatched workspace header.
	store.record = &APIKeyRecord{ID: "key_ws", UserID: "user_1", Enabled: true, WorkspaceID: ptr("ws_1")}
	req = testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key, HeaderWorkspaceID: "ws_2"})
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrForbidden)

	// Matching header works.
	req = testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key, HeaderWorkspaceID: "ws_1"})
	result, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if result.WorkspaceID != "ws_1" || result.Actor.WorkspaceID() != "ws_1" {
		t.Fatalf("workspace = %q", result.WorkspaceID)
	}

	// Empty workspace header still binds the key workspace.
	req = testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: key})
	result, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if result.WorkspaceID != "ws_1" {
		t.Fatalf("workspace = %q", result.WorkspaceID)
	}

	// Inactive member rejected.
	workspace.active = false
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrForbidden)
	workspace.active = true

	// Entitlement missing rejected.
	workspace.allowed = false
	_, err = verifier.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrForbidden)
	workspace.allowed = true

	// Workspace port required for workspace keys.
	noPort := &APIKeyVerifier{Store: store, Clock: func() time.Time { return now }}
	_, err = noPort.Verify(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertErrorIs(t, err, ErrMisconfigured)
}

func TestAPIKeyAgentInboxPathRules(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := validAPIKeyString(DefaultAPIKeyPrefix)
	inboxScopes := []string{"agent-inbox:agt_42"}
	store := &fakeAPIKeyStore{record: &APIKeyRecord{
		ID: "key_inbox", UserID: "user_1", Enabled: true, Scopes: &inboxScopes,
	}}
	verifier, _ := newAPIKeyVerifier(store, now)

	// tRPC always rejects agent-inbox keys, even on a matching path.
	trpcReq := testReq("POST", "/api/v1/agent/inbox", map[string]string{HeaderAPIKey: key})
	_, err := verifier.Verify(context.Background(), TransportTRPC, trpcReq, EdgeInfo{})
	assertErrorIs(t, err, ErrForbidden)

	// REST/MCP allowed paths.
	for _, path := range []string{
		"/api/v1/agent/inbox",
		"/api/v1/agent/inbox/threads",
		"/mcp",
		"/mcp/tools",
	} {
		req := testReq("POST", path, map[string]string{HeaderAuthorization: "Bearer " + key})
		result, err := verifier.Verify(context.Background(), TransportOpenAPI, req, EdgeInfo{})
		assertNoError(t, err)
		if result.InboxAgentID != "agt_42" {
			t.Fatalf("path %s: inbox agent = %q", path, result.InboxAgentID)
		}
	}

	// Disallowed paths, including traversal and prefix confusion.
	for _, path := range []string{
		"/api/v1/topics",
		"/api/v1/agent/inboxx",
		"/api/v1/agent/inbox/../../topics",
		"/api/v1/agent/inbox/%2e%2e/%2e%2e/topics",
		"/mcp-other",
		"/api/v2/agent/inbox",
	} {
		req := testReq("POST", path, map[string]string{HeaderAuthorization: "Bearer " + key})
		_, err := verifier.Verify(context.Background(), TransportOpenAPI, req, EdgeInfo{})
		assertErrorIs(t, err, ErrForbidden)
	}
}
