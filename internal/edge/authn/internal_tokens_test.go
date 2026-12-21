package authn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func heteroClaims(now time.Time, capabilities []string) map[string]any {
	return map[string]any{
		"iss":          HeteroOperationIssuer,
		"aud":          HeteroOperationAudience,
		"purpose":      HeteroOperationPurpose,
		"sub":          "user_1",
		"operation_id": "op_1",
		"jti":          "jti_1",
		"iat":          now.Unix(),
		"exp":          now.Add(time.Hour).Unix(),
		"capabilities": capabilities,
		"workspace_id": "ws_1",
	}
}

func TestHeteroOperationVerifierPositiveAndNegative(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "hetero-kid")
	verifier := &HeteroOperationVerifier{Keys: key.jwks(), Now: func() time.Time { return now }}

	token := signRS256(t, key, heteroClaims(now, []string{"acceptance:evidence", "hetero:ingest"}))
	result, err := verifier.Verify(context.Background(), token, "", EdgeInfo{ClientIP: "198.51.100.5"})
	assertNoError(t, err)
	if result.Claims.Subject != "user_1" || result.Claims.OperationID != "op_1" || result.Claims.WorkspaceID != "ws_1" {
		t.Fatalf("unexpected claims: %+v", result.Claims)
	}
	if result.Actor.PrincipalType() != kernel.PrincipalInternal || result.Actor.UserID() != "user_1" || result.Actor.WorkspaceID() != "ws_1" {
		t.Fatalf("unexpected actor: %+v", result.Actor)
	}
	caps := result.Actor.HeteroOperationCapabilities()
	if len(caps) != 2 || !result.Actor.HasHeteroCapability(kernel.CapAcceptanceEvidence) || !result.Actor.HasHeteroCapability(kernel.CapHeteroIngest) {
		t.Fatalf("capabilities = %v", caps)
	}
	if result.Actor.HeteroOperationID() != "op_1" {
		t.Fatalf("operation id = %q", result.Actor.HeteroOperationID())
	}
	if result.Actor.ActingAgentID() != "" || result.Actor.SpendOrigin() != nil {
		t.Fatal("operation token must not carry acting agent or spend origin")
	}
	if result.Actor.ClientIP() != "198.51.100.5" {
		t.Fatalf("client ip = %q", result.Actor.ClientIP())
	}

	// Matching workspace header is accepted; mismatching header is rejected.
	_, err = verifier.Verify(context.Background(), token, "ws_1", EdgeInfo{})
	assertNoError(t, err)
	_, err = verifier.Verify(context.Background(), token, "ws_other", EdgeInfo{})
	assertErrorIs(t, err, ErrForbidden)

	// Tampered signature.
	tampered := token[:len(token)-5] + "AAAAA"
	_, err = verifier.Verify(context.Background(), tampered, "", EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Expired token.
	expired := signRS256(t, key, heteroClaims(now.Add(-2*time.Hour), []string{"acceptance:evidence"}))
	_, err = verifier.Verify(context.Background(), expired, "", EdgeInfo{})
	assertErrorIs(t, err, ErrExpired)

	// Wrong audience / issuer / purpose.
	for _, mutate := range []func(map[string]any){
		func(c map[string]any) { c["aud"] = "urn:lobehub:other" },
		func(c map[string]any) { c["iss"] = "urn:other" },
		func(c map[string]any) { c["purpose"] = "lobe-internal-call" },
		func(c map[string]any) { c["capabilities"] = []string{"unknown:cap"} },
		func(c map[string]any) { c["capabilities"] = []string{"channel:owner"} },
		func(c map[string]any) { delete(c, "operation_id") },
		func(c map[string]any) { c["workspace_id"] = 123 },
	} {
		claims := heteroClaims(now, []string{"acceptance:evidence"})
		mutate(claims)
		badToken := signRS256(t, key, claims)
		_, err = verifier.Verify(context.Background(), badToken, "", EdgeInfo{})
		assertErrorIs(t, err, ErrInvalidCredential)
	}
}

func TestHeteroOperationRouteAuthorizationAndCallerScopes(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "hetero-kid-2")
	verifier := &HeteroOperationVerifier{Keys: key.jwks(), Now: func() time.Time { return now }}

	evidenceToken := signRS256(t, key, heteroClaims(now, []string{"acceptance:evidence"}))
	result, err := verifier.Verify(context.Background(), evidenceToken, "", EdgeInfo{})
	assertNoError(t, err)

	liveness := &fakeOperationLiveness{principal: &HeteroOperationPrincipal{
		UserID: "user_1", WorkspaceID: "ws_1", OperationID: "op_1",
	}}
	scope, err := result.AuthorizeRoute(context.Background(), "verify.getRun", liveness)
	assertNoError(t, err)
	if scope.OperationID != "op_1" || scope.UserID != "user_1" || liveness.gotOp != "op_1" || liveness.gotCap != kernel.CapAcceptanceEvidence {
		t.Fatalf("unexpected scope: %+v liveness=%+v", scope, liveness)
	}

	// Route not open to operation tokens.
	_, err = result.AuthorizeRoute(context.Background(), "topic.create", liveness)
	assertErrorIs(t, err, ErrForbidden)

	// Missing capability for route.
	_, err = result.AuthorizeRoute(context.Background(), "agentNotify.notify", liveness)
	assertErrorIs(t, err, ErrForbidden)

	// Liveness failure rejects and nil port is misconfiguration.
	liveness.err = errors.New("run ended")
	_, err = result.AuthorizeRoute(context.Background(), "verify.getRun", liveness)
	assertErrorIs(t, err, ErrForbidden)
	_, err = result.AuthorizeRoute(context.Background(), "verify.getRun", nil)
	assertErrorIs(t, err, ErrMisconfigured)

	// caller:act exposure + restricted HETERO_CALLER_SCOPES.
	callerToken := signRS256(t, key, heteroClaims(now, []string{"caller:act"}))
	callerResult, err := verifier.Verify(context.Background(), callerToken, "", EdgeInfo{})
	assertNoError(t, err)
	if !callerResult.HasCallerAct() {
		t.Fatal("expected caller:act")
	}
	scopes := callerResult.CallerScopes()
	if len(scopes) != len(HeteroCallerScopes) {
		t.Fatalf("caller scopes len = %d", len(scopes))
	}
	if !HasAPIKeyScope(scopes, "acceptance:write") || HasAPIKeyScope(scopes, "api_key:write") {
		t.Fatalf("unexpected caller scopes: %v", scopes)
	}
	// Non-caller token exposes no caller scopes.
	if result.CallerScopes() != nil {
		t.Fatal("non-caller token must not expose caller scopes")
	}
}

func mcpGrantClaims(now time.Time, userID string, deadline int64) map[string]any {
	return map[string]any{
		"iss":     HeteroOperationIssuer,
		"aud":     MCPDeviceCallbackAudience,
		"purpose": MCPDeviceCallbackPurpose,
		"sub":     userID,
		"jti":     "jti_mcp",
		"iat":     now.Unix(),
		"exp":     now.Add(10 * time.Minute).Unix(),
		"grant": map[string]any{
			"apiName":            "lobehub_exec",
			"assistantMessageId": "msg_a",
			"deviceId":           "dev_1",
			"identifier":         "ide_1",
			"operationId":        "op_1",
			"toolCallId":         "call_1",
			"toolMessageId":      "msg_t",
			"userId":             userID,
			"workspaceId":        "ws_1",
			"deadline":           deadline,
		},
	}
}

func TestMCPDeviceGrantVerifier(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "mcp-kid")
	verifier := &MCPDeviceGrantVerifier{Keys: key.jwks(), Now: func() time.Time { return now }}
	deadline := now.Add(10 * time.Minute).UnixMilli()
	token := signRS256(t, key, mcpGrantClaims(now, "user_1", deadline))
	grant, err := verifier.Verify(context.Background(), token)
	assertNoError(t, err)
	if grant.UserID != "user_1" || grant.DeviceID != "dev_1" || grant.ToolMessageID != "msg_t" || grant.Deadline != deadline {
		t.Fatalf("unexpected grant: %+v", grant)
	}

	identity := MCPDeviceGrantIdentity{
		APIName: "lobehub_exec", AssistantMessageID: "msg_a", DeviceID: "dev_1",
		Identifier: "ide_1", OperationID: "op_1", ToolCallID: "call_1",
		ToolMessageID: "msg_t", WorkspaceID: "ws_1", Deadline: deadline,
	}
	assertNoError(t, grant.ValidateIdentity(identity))

	// Identity mismatch / workspace mismatch / deadline too high.
	badIdentity := identity
	badIdentity.DeviceID = "other"
	assertErrorIs(t, grant.ValidateIdentity(badIdentity), ErrForbidden)
	badWorkspace := identity
	badWorkspace.WorkspaceID = ""
	assertErrorIs(t, grant.ValidateIdentity(badWorkspace), ErrForbidden)
	tooLate := identity
	tooLate.Deadline = deadline + 1
	assertErrorIs(t, grant.ValidateIdentity(tooLate), ErrForbidden)

	// Expired deadline.
	expiredToken := signRS256(t, key, mcpGrantClaims(now, "user_1", now.Add(-time.Second).UnixMilli()))
	_, err = verifier.Verify(context.Background(), expiredToken)
	assertErrorIs(t, err, ErrExpired)

	// Subject must equal grant.userId.
	mismatch := mcpGrantClaims(now, "user_1", deadline)
	mismatch["sub"] = "user_2"
	_, err = verifier.Verify(context.Background(), signRS256(t, key, mismatch))
	assertErrorIs(t, err, ErrInvalidCredential)

	// Missing grant field.
	missing := mcpGrantClaims(now, "user_1", deadline)
	missing["grant"].(map[string]any)["apiName"] = ""
	_, err = verifier.Verify(context.Background(), signRS256(t, key, missing))
	assertErrorIs(t, err, ErrInvalidCredential)

	// Wrong purpose / audience.
	wrongPurpose := mcpGrantClaims(now, "user_1", deadline)
	wrongPurpose["purpose"] = "other"
	_, err = verifier.Verify(context.Background(), signRS256(t, key, wrongPurpose))
	assertErrorIs(t, err, ErrInvalidCredential)
	wrongAudience := mcpGrantClaims(now, "user_1", deadline)
	wrongAudience["aud"] = "urn:other"
	_, err = verifier.Verify(context.Background(), signRS256(t, key, wrongAudience))
	assertErrorIs(t, err, ErrInvalidCredential)

	// Tampered signature.
	tampered := token[:len(token)-4] + "BBBB"
	_, err = verifier.Verify(context.Background(), tampered)
	assertErrorIs(t, err, ErrInvalidCredential)

	// MCP callback token is rejected as a user OIDC login.
	oidc := &OIDCVerifier{
		Validator: &JWKSOIDCValidator{Keys: key.jwks(), Clock: func() time.Time { return now }},
		Users:     &fakeUsers{active: true},
		Transport: TransportTRPC,
	}
	_, err = oidc.Verify(context.Background(), testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: token}), EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)
}

func TestManagedDeviceVerifier(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "managed-kid")
	verifier := &ManagedDeviceVerifier{Keys: key.jwks(), Now: func() time.Time { return now }}
	claims := baseClaims(now)
	claims["purpose"] = ManagedDeviceJWTPurpose
	claims["device_id"] = "dev_1"
	claims["sub"] = "user_1"
	token := signRS256(t, key, claims)

	principal, err := verifier.Verify(context.Background(), token)
	assertNoError(t, err)
	if principal.DeviceID != "dev_1" || principal.Sub != "user_1" || principal.WorkspaceID != "" {
		t.Fatalf("unexpected principal: %+v", principal)
	}

	// Workspace-owned device: sub == workspace_id accepted.
	wsClaims := baseClaims(now)
	wsClaims["purpose"] = ManagedDeviceJWTPurpose
	wsClaims["device_id"] = "dev_2"
	wsClaims["sub"] = "ws_1"
	wsClaims["workspace_id"] = "ws_1"
	principal, err = verifier.Verify(context.Background(), signRS256(t, key, wsClaims))
	assertNoError(t, err)
	if principal.WorkspaceID != "ws_1" || principal.Sub != "ws_1" {
		t.Fatalf("unexpected workspace principal: %+v", principal)
	}

	// workspace_id must equal sub.
	badWs := baseClaims(now)
	badWs["purpose"] = ManagedDeviceJWTPurpose
	badWs["device_id"] = "dev_1"
	badWs["sub"] = "user_1"
	badWs["workspace_id"] = "ws_1"
	_, err = verifier.Verify(context.Background(), signRS256(t, key, badWs))
	assertErrorIs(t, err, ErrInvalidCredential)

	// Wrong purpose / missing device / too long device / missing sub.
	cases := []func(map[string]any){
		func(c map[string]any) { c["purpose"] = "workspace-device-connect" },
		func(c map[string]any) { delete(c, "device_id") },
		func(c map[string]any) { c["device_id"] = strings.Repeat("x", 65) },
		func(c map[string]any) { delete(c, "sub") },
		func(c map[string]any) { c["exp"] = now.Add(-time.Hour).Unix() },
	}
	for _, mutate := range cases {
		bad := baseClaims(now)
		bad["purpose"] = ManagedDeviceJWTPurpose
		bad["device_id"] = "dev_1"
		mutate(bad)
		_, err = verifier.Verify(context.Background(), signRS256(t, key, bad))
		if err == nil {
			t.Fatal("expected managed device rejection")
		}
	}

	// Tampered signature.
	_, err = verifier.Verify(context.Background(), token[:len(token)-3]+"AAA")
	assertErrorIs(t, err, ErrInvalidCredential)
}

func TestManagedDeviceTicketVerifier(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ticket := strings.Repeat("a", 43)
	identity := ManagedDeviceTicketIdentity{DeviceID: "dev_1", Sub: "user_1"}
	recordRaw := `{"expiresAt":1800000060000,"grant":{"deviceId":"dev_1","userId":"user_1"}}`
	store := &fakeTicketStore{raw: recordRaw, found: true}
	verifier := &ManagedDeviceTicketVerifier{Store: store, Now: func() time.Time { return now }}

	record, err := verifier.Verify(context.Background(), ticket, identity)
	assertNoError(t, err)
	if record.Grant.DeviceID != "dev_1" || record.Grant.UserID != "user_1" {
		t.Fatalf("unexpected record: %+v", record)
	}
	if store.getCalls != 1 {
		t.Fatalf("expected one atomic GETDEL, got %d", store.getCalls)
	}
	// Key derivation matches sha256(JSON.stringify([ticket, deviceId, sub, null])).
	expectedKey := sha256.Sum256([]byte(`["` + ticket + `","dev_1","user_1",null]`))
	if store.gotKey != hex.EncodeToString(expectedKey[:]) {
		t.Fatalf("ticket key mismatch: %s", store.gotKey)
	}
	wsKey := ManagedDeviceTicketKey(ticket, ManagedDeviceTicketIdentity{DeviceID: "dev_1", Sub: "ws_1", WorkspaceID: ptr("ws_1")})
	expectedWsKey := sha256.Sum256([]byte(`["` + ticket + `","dev_1","ws_1","ws_1"]`))
	if wsKey != hex.EncodeToString(expectedWsKey[:]) {
		t.Fatalf("workspace ticket key mismatch: %s", wsKey)
	}
	if wsKey == ManagedDeviceTicketKey(ticket, identity) {
		t.Fatal("ticket keys must include the pool identity")
	}

	// Workspace ticket positive + strict validation.
	wsIdentity := ManagedDeviceTicketIdentity{DeviceID: "dev_2", Sub: "ws_1", WorkspaceID: ptr("ws_1")}
	store.raw = `{"expiresAt":1800000060000,"grant":{"deviceId":"dev_2","userId":"user_1","workspaceId":"ws_1"}}`
	record, err = verifier.Verify(context.Background(), ticket, wsIdentity)
	assertNoError(t, err)
	if record.Grant.WorkspaceID == nil || *record.Grant.WorkspaceID != "ws_1" {
		t.Fatalf("unexpected workspace record: %+v", record)
	}

	// Invalid ticket format never calls store.
	store.getCalls = 0
	_, err = verifier.Verify(context.Background(), "short", identity)
	assertErrorIs(t, err, ErrInvalidCredential)
	if store.getCalls != 0 {
		t.Fatal("invalid ticket format should not call store")
	}

	// Not found.
	store.raw = ""
	store.found = false
	_, err = verifier.Verify(context.Background(), ticket, identity)
	assertErrorIs(t, err, ErrInvalidCredential)

	// Expired record.
	store.raw = `{"expiresAt":1799999999999,"grant":{"deviceId":"dev_1","userId":"user_1"}}`
	store.found = true
	_, err = verifier.Verify(context.Background(), ticket, identity)
	assertErrorIs(t, err, ErrExpired)

	// Device mismatch / subject mismatch / workspace mismatch.
	store.raw = recordRaw
	_, err = verifier.Verify(context.Background(), ticket, ManagedDeviceTicketIdentity{DeviceID: "other", Sub: "user_1"})
	assertErrorIs(t, err, ErrForbidden)
	_, err = verifier.Verify(context.Background(), ticket, ManagedDeviceTicketIdentity{DeviceID: "dev_1", Sub: "other"})
	assertErrorIs(t, err, ErrForbidden)
	_, err = verifier.Verify(context.Background(), ticket, ManagedDeviceTicketIdentity{DeviceID: "dev_1", Sub: "user_1", WorkspaceID: ptr("ws_x")})
	assertErrorIs(t, err, ErrForbidden)

	// Strict schema rejects unknown fields.
	store.raw = `{"expiresAt":1800000060000,"grant":{"deviceId":"dev_1","userId":"user_1"},"extra":true}`
	_, err = verifier.Verify(context.Background(), ticket, identity)
	assertErrorIs(t, err, ErrInvalidCredential)
	store.raw = `{"expiresAt":1800000060000,"grant":{"deviceId":"dev_1","userId":"user_1","secret":"x"}}`
	_, err = verifier.Verify(context.Background(), ticket, identity)
	assertErrorIs(t, err, ErrInvalidCredential)

	// Store error normalized; missing port misconfigured.
	store.raw = recordRaw
	store.err = errors.New("redis down")
	_, err = verifier.Verify(context.Background(), ticket, identity)
	assertErrorIs(t, err, ErrUnauthenticated)
	_, err = (&ManagedDeviceTicketVerifier{}).Verify(context.Background(), ticket, identity)
	assertErrorIs(t, err, ErrMisconfigured)
}

func TestLLMRelayLeaseVerifier(t *testing.T) {
	nowMs := time.Unix(1_800_000_000, 250*int64(time.Millisecond)).UnixMilli()
	verifier := &LLMRelayLeaseVerifier{
		Secrets: []string{"active-secret", "fallback-secret"},
		Clock:   func() time.Time { return time.UnixMilli(nowMs) },
	}
	claims := map[string]any{"callId": "op_1:0:gen:1", "exp": nowMs + 60_000, "userId": "user_1"}
	token := signLeaseForTest(t, "active-secret", claims)
	result, err := verifier.Verify(token, "op_1:0:gen:1")
	assertNoError(t, err)
	if result.UserID != "user_1" || result.CallID != "op_1:0:gen:1" || result.Exp != nowMs+60_000 {
		t.Fatalf("unexpected lease claims: %+v", result)
	}
	assertNoError(t, result.AuthorizeOwner("user_1"))
	assertErrorIs(t, result.AuthorizeOwner("user_2"), ErrForbidden)

	// Fallback secret is accepted during rotation.
	fallbackToken := signLeaseForTest(t, "fallback-secret", claims)
	_, err = verifier.Verify(fallbackToken, "op_1:0:gen:1")
	assertNoError(t, err)

	// Wrong signature.
	otherSecret := signLeaseForTest(t, "wrong-secret", claims)
	_, err = verifier.Verify(otherSecret, "op_1:0:gen:1")
	assertErrorIs(t, err, ErrInvalidCredential)

	// Tampered signature.
	parts := strings.Split(token, ".")
	_, err = verifier.Verify(parts[0]+".AAAA", "op_1:0:gen:1")
	assertErrorIs(t, err, ErrInvalidCredential)

	// Wrong call id.
	_, err = verifier.Verify(token, "different-call")
	assertErrorIs(t, err, ErrInvalidCredential)

	// Expired lease.
	expiredClaims := map[string]any{"callId": "call", "exp": nowMs - 1, "userId": "user_1"}
	_, err = verifier.Verify(signLeaseForTest(t, "active-secret", expiredClaims), "call")
	assertErrorIs(t, err, ErrExpired)

	// Missing secrets is misconfiguration, empty token unauthenticated.
	_, err = (&LLMRelayLeaseVerifier{}).Verify(token, "call")
	assertErrorIs(t, err, ErrMisconfigured)
	_, err = verifier.Verify("", "call")
	assertErrorIs(t, err, ErrUnauthenticated)
}

func TestInternalCallVerifier(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "internal-kid")
	chatAuth := &fakeChatAuth{userID: "user_1"}
	users := &fakeUsers{active: true}
	verifier := &InternalCallVerifier{
		Keys: key.jwks(), ChatAuth: chatAuth, Users: users, Clock: func() time.Time { return now },
	}
	claims := map[string]any{"purpose": InternalCallJWTPurpose, "iat": now.Unix(), "exp": now.Add(30 * time.Second).Unix()}
	token := signRS256(t, key, claims)
	req := testReq("POST", "/trpc/async/music", map[string]string{
		HeaderAuthorization: token,
		HeaderLobeChatAuth:  "encrypted-user-id",
	})
	result, err := verifier.Verify(context.Background(), req, EdgeInfo{})
	assertNoError(t, err)
	if result.UserID != "user_1" || result.Actor.PrincipalType() != kernel.PrincipalInternal {
		t.Fatalf("unexpected result: %+v", result)
	}

	// User OIDC token purpose is rejected as an internal call.
	userClaims := map[string]any{"purpose": "openid", "sub": "user_1", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	badReq := testReq("POST", "/trpc/async/music", map[string]string{
		HeaderAuthorization: signRS256(t, key, userClaims),
		HeaderLobeChatAuth:  "encrypted-user-id",
	})
	_, err = verifier.Verify(context.Background(), badReq, EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)

	// Missing headers.
	_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/async/x", map[string]string{HeaderLobeChatAuth: "x"}), EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)
	_, err = verifier.Verify(context.Background(), testReq("POST", "/trpc/async/x", map[string]string{HeaderAuthorization: token}), EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)

	// Decrypt failure.
	chatAuth.err = errors.New("bad ciphertext")
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrInvalidCredential)
	chatAuth.err = nil

	// Inactive user.
	users.active = false
	_, err = verifier.Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrUnauthenticated)
	users.active = true

	// Expired internal JWT.
	expiredClaims := map[string]any{"purpose": InternalCallJWTPurpose, "exp": now.Add(-time.Minute).Unix()}
	expiredReq := testReq("POST", "/trpc/async/x", map[string]string{
		HeaderAuthorization: signRS256(t, key, expiredClaims),
		HeaderLobeChatAuth:  "x",
	})
	_, err = verifier.Verify(context.Background(), expiredReq, EdgeInfo{})
	assertErrorIs(t, err, ErrExpired)

	// Ports required.
	_, err = (&InternalCallVerifier{}).Verify(context.Background(), req, EdgeInfo{})
	assertErrorIs(t, err, ErrMisconfigured)
}

func TestManagedDeviceTicketRecordJSONShape(t *testing.T) {
	record := ManagedDeviceTicketRecord{
		ExpiresAt: 1800000060000,
		Grant:     ManagedDeviceTicketGrant{DeviceID: "dev_1", UserID: "user_1", WorkspaceID: ptr("ws_1")},
	}
	raw, err := json.Marshal(record)
	assertNoError(t, err)
	parsed, err := parseManagedDeviceTicketRecord(string(raw))
	assertNoError(t, err)
	if parsed.Grant.DeviceID != "dev_1" || parsed.Grant.WorkspaceID == nil || *parsed.Grant.WorkspaceID != "ws_1" {
		t.Fatalf("unexpected parsed record: %+v", parsed)
	}
}
