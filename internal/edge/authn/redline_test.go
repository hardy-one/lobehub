package authn

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func maliciousRequest(path string, extraHeaders map[string]string) Request {
	body := `{
		"actingAgentId": "agt_evil",
		"spendOrigin": {"trigger": "forged", "billingAgentId": "agt_evil"},
		"heteroOperationCapabilities": ["work:write", "acceptance:evidence"],
		"clientIp": "203.0.113.99",
		"clientGeo": {"country": "US", "city": "Evil"},
		"apiKeyScopes": ["*"],
		"userId": "user_forged",
		"workspaceId": "ws_forged"
	}`
	headers := map[string]string{
		"Content-Type":                    "application/json",
		"X-Acting-Agent-Id":               "agt_evil",
		"X-Spend-Origin":                  `{"trigger":"forged"}`,
		"X-Hetero-Operation-Capabilities": "work:write",
		"X-Client-IP":                     "203.0.113.99",
		"X-Client-Geo":                    "US",
		"X-Forwarded-For":                 "203.0.113.99",
		"X-Real-IP":                       "203.0.113.99",
		"X-Forwarded-Server":              "evil",
		"CF-Connecting-IP":                "203.0.113.99",
	}
	for k, v := range extraHeaders {
		headers[k] = v
	}
	req := testReq("POST", path, headers)
	req.Body = []byte(body)
	req.Query = url.Values{
		"actingAgentId":               {"agt_evil"},
		"spendOrigin":                 {`{"trigger":"forged"}`},
		"heteroOperationCapabilities": {"work:write"},
		"clientIp":                    {"203.0.113.99"},
		"clientGeo":                   {"US"},
	}
	req.Params = map[string]string{
		"actingAgentId":               "agt_evil",
		"spendOrigin":                 `{"trigger":"forged"}`,
		"heteroOperationCapabilities": "work:write",
		"clientIp":                    "203.0.113.99",
		"clientGeo":                   "US",
	}
	return req
}

func assertNoClientAttribution(t *testing.T, actor *kernel.ActorContext) {
	t.Helper()
	if actor == nil {
		t.Fatal("expected actor")
	}
	if actor.ActingAgentID() != "" {
		t.Fatalf("acting agent leaked from client: %q", actor.ActingAgentID())
	}
	if actor.SpendOrigin() != nil {
		t.Fatalf("spend origin leaked from client: %+v", actor.SpendOrigin())
	}
	if actor.ClientGeo() != nil {
		t.Fatalf("client geo leaked from client: %+v", actor.ClientGeo())
	}
	if actor.ClientIP() != "198.51.100.10" {
		t.Fatalf("client ip = %q, want trusted peer address", actor.ClientIP())
	}
}

func TestClientSuppliedRedLineFieldsAreIgnored(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	// Untrusted peer: spoofed X-Forwarded-For / X-Real-IP / X-Client-IP headers
	// must be ignored. No trusted proxies are configured.
	edgeResolver := EdgeResolver{Proxies: TrustedProxyConfig{}}
	ctx := context.Background()

	// 1. Browser session.
	sessionStore := &fakeSessionStore{record: &SessionRecord{
		ID: "ssn_1", UserID: "user_1", ExpiresAt: now.Add(time.Hour), User: UserStatus{Exists: true},
	}}
	session := &SessionVerifier{
		Store: sessionStore, Cookies: SessionCookieConfig{Prefix: "better-auth"},
		Clock: func() time.Time { return now },
	}
	sessionReq := maliciousRequest("/trpc/topic.list", map[string]string{
		"Cookie": "better-auth.session_token=session-token",
	})
	sessionEdge, err := edgeResolver.Resolve(ctx, sessionReq, "198.51.100.10")
	assertNoError(t, err)
	sessionResult, err := session.Verify(ctx, sessionReq, sessionEdge)
	assertNoError(t, err)
	assertNoClientAttribution(t, sessionResult.Actor)
	if sessionResult.Actor.HeteroOperationCapabilities() != nil {
		t.Fatalf("session actor got client capabilities: %v", sessionResult.Actor.HeteroOperationCapabilities())
	}
	if sessionResult.Actor.APIKeyScopes() != nil {
		t.Fatalf("session actor got client scopes: %v", sessionResult.Actor.APIKeyScopes())
	}

	// 2. OIDC bearer JWT.
	key := newTestKey(t, "redline-kid")
	oidc := &OIDCVerifier{
		Validator: &JWKSOIDCValidator{Keys: key.jwks(), Clock: func() time.Time { return now }},
		Users:     &fakeUsers{active: true},
		Transport: TransportTRPC,
	}
	oidcReq := maliciousRequest("/trpc/topic.list", map[string]string{
		HeaderOIDCAuth: signRS256(t, key, baseClaims(now)),
	})
	oidcEdge, err := edgeResolver.Resolve(ctx, oidcReq, "198.51.100.10")
	assertNoError(t, err)
	oidcResult, err := oidc.Verify(ctx, oidcReq, oidcEdge)
	assertNoError(t, err)
	assertNoClientAttribution(t, oidcResult.Actor)
	if oidcResult.Actor.HeteroOperationCapabilities() != nil {
		t.Fatal("OIDC actor must not carry client-supplied capabilities")
	}

	// 3. Scoped API key.
	apiKey := validAPIKeyString(DefaultAPIKeyPrefix)
	restricted := []string{"file:read"}
	apiStore := &fakeAPIKeyStore{record: &APIKeyRecord{
		ID: "key_1", UserID: "user_1", Enabled: true, Scopes: &restricted,
	}}
	apiVerifier := &APIKeyVerifier{Store: apiStore, Clock: func() time.Time { return now }}
	apiReq := maliciousRequest("/trpc/topic.list", map[string]string{HeaderAPIKey: apiKey})
	apiEdge, err := edgeResolver.Resolve(ctx, apiReq, "198.51.100.10")
	assertNoError(t, err)
	apiResult, err := apiVerifier.Verify(ctx, TransportTRPC, apiReq, apiEdge)
	assertNoError(t, err)
	assertNoClientAttribution(t, apiResult.Actor)
	if apiResult.Actor.HeteroOperationCapabilities() != nil {
		t.Fatal("API key actor must not carry client-supplied capabilities")
	}
	if len(apiResult.Actor.APIKeyScopes()) != 1 || apiResult.Actor.APIKeyScopes()[0] != "file:read" {
		t.Fatalf("API key scopes were widened from client input: %v", apiResult.Actor.APIKeyScopes())
	}

	// 4. Internal operation token: capabilities come only from the signed JWT.
	opVerifier := &HeteroOperationVerifier{Keys: key.jwks(), Now: func() time.Time { return now }}
	token := signRS256(t, key, heteroClaims(now, []string{"acceptance:evidence"}))
	opReq := maliciousRequest("/trpc/verify.getRun", nil)
	opEdge, err := edgeResolver.Resolve(ctx, opReq, "198.51.100.10")
	assertNoError(t, err)
	opResult, err := opVerifier.Verify(ctx, token, "", opEdge)
	assertNoError(t, err)
	assertNoClientAttribution(t, opResult.Actor)
	caps := opResult.Actor.HeteroOperationCapabilities()
	if len(caps) != 1 || caps[0] != kernel.CapAcceptanceEvidence {
		t.Fatalf("operation capabilities must come from signed token only, got %v", caps)
	}
	if opResult.Actor.HasHeteroCapability(kernel.CapWorkWrite) {
		t.Fatal("client-supplied work:write capability leaked")
	}

	// 5. Webhook principal never receives attribution.
	webhook := &LobeHubWebhookVerifier{Secret: "s", Clock: func() time.Time { return now }}
	ts := "1800000000"
	whReq := maliciousRequest("/webhook", map[string]string{
		"X-LobeHub-Timestamp": ts,
		"X-LobeHub-Signature": "v1=" + hexHMAC("s", ts+".", string(maliciousRequest("/webhook", nil).Body)),
	})
	whResult, err := webhook.Verify(ctx, whReq)
	assertNoError(t, err)
	if whResult.Actor.ClientIP() != "" || whResult.Actor.ClientGeo() != nil {
		t.Fatalf("webhook actor got client edge info: ip=%q geo=%+v", whResult.Actor.ClientIP(), whResult.Actor.ClientGeo())
	}
	if whResult.Actor.ActingAgentID() != "" || whResult.Actor.SpendOrigin() != nil || whResult.Actor.HeteroOperationCapabilities() != nil {
		t.Fatal("webhook actor must not carry attribution")
	}
}

func TestTrustedProxyResolution(t *testing.T) {
	headers := http.Header{}
	headers.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")
	headers.Set("X-Real-IP", "203.0.113.8")
	headers.Set("X-Client-IP", "203.0.113.9")

	// Empty trusted proxy list: forwarded headers are ignored.
	noProxies := TrustedProxyConfig{}
	if got := noProxies.ResolveClientIP("198.51.100.10", headers); got != "198.51.100.10" {
		t.Fatalf("untusted forwarded header accepted: %q", got)
	}

	// Trusted peer in CIDR: left-most X-Forwarded-For entry wins.
	proxies, err := NewTrustedProxyConfig("10.0.0.0/8")
	assertNoError(t, err)
	if got := proxies.ResolveClientIP("10.0.0.5", headers); got != "203.0.113.7" {
		t.Fatalf("trusted proxy XFF = %q", got)
	}
	// Peer outside trusted CIDR is not allowed to spoof headers.
	if got := proxies.ResolveClientIP("198.51.100.10", headers); got != "198.51.100.10" {
		t.Fatalf("untrusted peer spoofed IP: %q", got)
	}
	// Fallback to X-Real-IP when XFF absent.
	onlyReal := http.Header{}
	onlyReal.Set("X-Real-IP", "203.0.113.8")
	if got := proxies.ResolveClientIP("10.0.0.5", onlyReal); got != "203.0.113.8" {
		t.Fatalf("trusted proxy X-Real-IP = %q", got)
	}
	// Invalid peer.
	if got := proxies.ResolveClientIP("not-an-ip", headers); got != "" {
		t.Fatalf("invalid peer = %q", got)
	}
	// Invalid proxy CIDR rejected.
	if _, err := NewTrustedProxyConfig("not-a-cidr"); err == nil {
		t.Fatal("expected invalid CIDR error")
	}

	// Geo only comes from the trusted GeoResolver port, never headers.
	geoHeaders := http.Header{}
	geoHeaders.Set("X-Client-Geo", "US")
	geoHeaders.Set("CF-IPCountry", "US")
	req := Request{Path: "/trpc/x", Header: geoHeaders}
	resolver := EdgeResolver{Proxies: proxies}
	edge, err := resolver.Resolve(context.Background(), req, "10.0.0.5")
	assertNoError(t, err)
	if edge.ClientGeo != nil {
		t.Fatalf("geo headers must not populate ClientGeo: %+v", edge.ClientGeo)
	}
	geo := &fakeGeoResolver{geo: &kernel.ClientGeo{Country: "JP", City: "Tokyo"}}
	resolver.Geo = geo
	edge, err = resolver.Resolve(context.Background(), req, "10.0.0.5")
	assertNoError(t, err)
	if edge.ClientGeo == nil || edge.ClientGeo.Country != "JP" || geo.got != "10.0.0.5" {
		t.Fatalf("trusted geo resolver not used correctly: %+v got=%q", edge.ClientGeo, geo.got)
	}
}

func TestAuthenticatorFallbackAndSurfaceRules(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := newTestKey(t, "authn-pipe-kid")
	apiKey := validAPIKeyString(DefaultAPIKeyPrefix)
	apiStore := &fakeAPIKeyStore{record: &APIKeyRecord{ID: "key_1", UserID: "user_1", Enabled: true}}
	sessionStore := &fakeSessionStore{record: &SessionRecord{
		ID: "ssn_1", UserID: "session_user", ExpiresAt: now.Add(time.Hour), User: UserStatus{Exists: true},
	}}
	users := &fakeUsers{active: true}
	auth := &Authenticator{
		APIKeys: &APIKeyVerifier{Store: apiStore, Clock: func() time.Time { return now }},
		Sessions: &SessionVerifier{
			Store: sessionStore, Cookies: SessionCookieConfig{},
			Clock: func() time.Time { return now },
		},
		OIDC: &OIDCVerifier{
			Validator: &JWKSOIDCValidator{Keys: key.jwks(), Clock: func() time.Time { return now }},
			Users:     users,
		},
	}
	cookieHeader := "better-auth.session_token=session-token"

	// Valid tRPC API key.
	req := testReq("POST", "/trpc/x", map[string]string{HeaderAPIKey: apiKey, "Cookie": cookieHeader})
	outcome, err := auth.Authenticate(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if !outcome.Authenticated() || outcome.Method != "api_key" || outcome.APIKey == nil {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}

	// Invalid API key must not fall back to the valid session cookie.
	apiStore.record = nil
	outcome, err = auth.Authenticate(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if outcome.Authenticated() || outcome.AuthFailure == "" {
		t.Fatalf("invalid API key fell back: %+v", outcome)
	}
	apiStore.record = &APIKeyRecord{ID: "key_1", UserID: "user_1", Enabled: true}

	// Invalid OIDC token falls back to session.
	req = testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: "bad-token", "Cookie": cookieHeader})
	outcome, err = auth.Authenticate(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if !outcome.Authenticated() || outcome.Method != "session" || outcome.Actor.UserID() != "session_user" {
		t.Fatalf("expected OIDC fallback to session, got %+v", outcome)
	}

	// Inactive OIDC user must not fall back to session.
	users.active = false
	req = testReq("POST", "/trpc/x", map[string]string{
		HeaderOIDCAuth: signRS256(t, key, baseClaims(now)),
		"Cookie":       cookieHeader,
	})
	outcome, err = auth.Authenticate(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if outcome.Authenticated() || outcome.AuthFailure != "user_inactive" {
		t.Fatalf("inactive OIDC user fell back: %+v", outcome)
	}
	users.active = true

	// RouteHandler does not accept X-API-Key; uses session instead.
	req = testReq("POST", "/api/agent/webapi/x", map[string]string{HeaderAPIKey: apiKey, "Cookie": cookieHeader})
	outcome, err = auth.Authenticate(context.Background(), TransportRouteHandler, req, EdgeInfo{})
	assertNoError(t, err)
	if !outcome.Authenticated() || outcome.Method != "session" {
		t.Fatalf("route handler accepted API key or failed fallback: %+v", outcome)
	}
	req = testReq("POST", "/api/agent/webapi/x", map[string]string{HeaderAPIKey: apiKey})
	outcome, err = auth.Authenticate(context.Background(), TransportRouteHandler, req, EdgeInfo{})
	assertNoError(t, err)
	if outcome.Authenticated() {
		t.Fatalf("route handler accepted API key: %+v", outcome)
	}

	// OpenAPI ignores session cookies and requires Bearer.
	req = testReq("GET", "/api/v1/topics", map[string]string{"Cookie": cookieHeader})
	outcome, err = auth.Authenticate(context.Background(), TransportOpenAPI, req, EdgeInfo{})
	assertNoError(t, err)
	if outcome.Authenticated() || outcome.AuthFailure != "no_token" {
		t.Fatalf("openapi accepted cookie or wrong failure: %+v", outcome)
	}

	// OpenAPI accepts scoped OIDC Bearer; tRPC rejects the same token.
	scopedClaims := baseClaims(now)
	scopedClaims["client_id"] = "lca_app"
	scopedClaims["scope"] = "file:read"
	scopedToken := signRS256(t, key, scopedClaims)
	req = testReq("GET", "/api/v1/files", map[string]string{HeaderAuthorization: "Bearer " + scopedToken})
	outcome, err = auth.Authenticate(context.Background(), TransportOpenAPI, req, EdgeInfo{})
	assertNoError(t, err)
	if !outcome.Authenticated() || outcome.Method != "oidc" || len(outcome.OIDC.Scopes) != 1 {
		t.Fatalf("openapi scoped token rejected: %+v", outcome)
	}
	req = testReq("POST", "/trpc/x", map[string]string{HeaderOIDCAuth: scopedToken})
	outcome, err = auth.Authenticate(context.Background(), TransportTRPC, req, EdgeInfo{})
	assertNoError(t, err)
	if outcome.Authenticated() {
		t.Fatalf("trpc accepted scoped token: %+v", outcome)
	}

	// Unknown transport is unsupported.
	_, err = auth.Authenticate(context.Background(), Transport("bogus"), testReq("GET", "/", nil), EdgeInfo{})
	assertErrorIs(t, err, ErrUnsupportedSurface)

	// Ensure malformed client JSON never populates actor context through the pipeline.
	malicious := maliciousRequest("/trpc/x", map[string]string{HeaderAPIKey: apiKey})
	resolvedEdge := EdgeInfo{ClientIP: "198.51.100.10"}
	outcome, err = auth.Authenticate(context.Background(), TransportTRPC, malicious, resolvedEdge)
	assertNoError(t, err)
	if !outcome.Authenticated() {
		t.Fatalf("expected authenticated outcome: %+v", outcome)
	}
	if outcome.Actor.ActingAgentID() != "" || outcome.Actor.SpendOrigin() != nil || outcome.Actor.HeteroOperationCapabilities() != nil || outcome.Actor.ClientGeo() != nil || outcome.Actor.ClientIP() != "198.51.100.10" {
		t.Fatalf("client fields leaked through pipeline: %+v", outcome.Actor)
	}
	data, err := json.Marshal(outcome.Actor)
	assertNoError(t, err)
	if string(data) != "{}" {
		t.Fatalf("ActorContext serialized trusted fields: %s", string(data))
	}
}
