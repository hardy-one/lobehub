package server_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type fakeAPIKeyStore struct {
	records map[string]*authn.APIKeyRecord
}

func (s *fakeAPIKeyStore) FindByKey(_ context.Context, key string) (*authn.APIKeyRecord, error) {
	record, ok := s.records[key]
	if !ok {
		return nil, nil
	}
	copied := *record
	return &copied, nil
}

type allowWorkspace struct{}

func (allowWorkspace) HasActiveWorkspaceMembership(context.Context, string, string) (bool, error) {
	return true, nil
}

func (allowWorkspace) CanUseWorkspaceAPIKeys(context.Context, string) (bool, error) {
	return true, nil
}

type stubOIDCValidator struct {
	mu     sync.Mutex
	claims *authn.OIDCTokenClaims
	err    error
	tokens []string
}

func (v *stubOIDCValidator) ValidateOIDC(_ context.Context, token string) (*authn.OIDCTokenClaims, error) {
	v.mu.Lock()
	v.tokens = append(v.tokens, token)
	claims := v.claims
	err := v.err
	v.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return claims, nil
}

func (v *stubOIDCValidator) tokenSnapshot() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.tokens...)
}

type fakeActiveUsers struct {
	active bool
	err    error
}

func (f *fakeActiveUsers) IsUserActive(context.Context, string) (bool, error) {
	return f.active, f.err
}

type fakeSessionStore struct {
	mu     sync.Mutex
	record *authn.SessionRecord
	err    error
	tokens []string
}

func (s *fakeSessionStore) GetSession(_ context.Context, cookieValue string) (*authn.SessionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = append(s.tokens, cookieValue)
	if s.err != nil {
		return nil, s.err
	}
	return s.record, nil
}

func (s *fakeSessionStore) tokenSnapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.tokens...)
}

type fakeGeoResolver struct {
	mu  sync.Mutex
	geo *kernel.ClientGeo
	err error
	ips []string
}

func (g *fakeGeoResolver) ResolveClientGeo(
	_ context.Context,
	_ authn.Request,
	clientIP string,
) (*kernel.ClientGeo, error) {
	g.mu.Lock()
	g.ips = append(g.ips, clientIP)
	geo := g.geo
	err := g.err
	g.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return geo, nil
}

func (g *fakeGeoResolver) ipSnapshot() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.ips...)
}

func validAPIKey(ch string) string {
	prefix := authn.DefaultAPIKeyPrefix
	return prefix + strings.Repeat(ch, authn.APIKeySuffixLength(prefix))
}

func TestRealAuthenticatorAPIKeyOIDCSession(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)

	t.Run("api key injects actor and invalid key stays unauthenticated", func(t *testing.T) {
		key := validAPIKey("a")
		store := &fakeAPIKeyStore{records: map[string]*authn.APIKeyRecord{
			key: {ID: "key_1", UserID: "user_api", Enabled: true},
		}}
		auth := &authn.Authenticator{
			APIKeys: &authn.APIKeyVerifier{
				Store: store,
				Clock: func() time.Time { return now },
			},
		}
		modelSvc := &fakeModelService{}
		opts := baseOptions(auth)
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		client := newModelClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: key}))
		if _, err := client.RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		); err != nil {
			t.Fatalf("RecordFeedback with API key: %v", err)
		}
		calls := modelSvc.snapshot()
		if len(calls) != 1 || calls[0].userID != "user_api" || calls[0].workspaceID != "" {
			t.Fatalf("api key model calls = %+v", calls)
		}

		invalidClient := newModelClient(ts, withHeaders(map[string]string{
			authn.HeaderAPIKey: "not-a-valid-key",
		}))
		_, err := invalidClient.RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		connectErr := requireCode(t, err, connect.CodeUnauthenticated)
		if connectErr.Message() != "authentication required" {
			t.Fatalf("message = %q, want authentication required", connectErr.Message())
		}
		if len(modelSvc.snapshot()) != 1 {
			t.Fatalf("invalid API key reached model service: %+v", modelSvc.snapshot())
		}
	})

	t.Run("oidc header injects actor and inactive user stays unauthenticated", func(t *testing.T) {
		validator := &stubOIDCValidator{
			claims: &authn.OIDCTokenClaims{
				Subject:  "user_oidc",
				ClientID: "desktop-client",
				Claims:   map[string]any{},
			},
		}
		users := &fakeActiveUsers{active: true}
		auth := &authn.Authenticator{
			OIDC: &authn.OIDCVerifier{
				Validator: validator,
				Users:     users,
			},
		}
		modelSvc := &fakeModelService{}
		opts := baseOptions(auth)
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		client := newModelClient(ts, withHeaders(map[string]string{
			authn.HeaderOIDCAuth: "oidc-credential",
		}))
		if _, err := client.RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		); err != nil {
			t.Fatalf("RecordFeedback with OIDC: %v", err)
		}
		calls := modelSvc.snapshot()
		if len(calls) != 1 || calls[0].userID != "user_oidc" || calls[0].workspaceID != "" {
			t.Fatalf("oidc model calls = %+v", calls)
		}
		if tokens := validator.tokenSnapshot(); len(tokens) != 1 || tokens[0] != "oidc-credential" {
			t.Fatalf("validator received tokens = %v", tokens)
		}

		users.active = false
		_, err := client.RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		requireCode(t, err, connect.CodeUnauthenticated)
		if len(modelSvc.snapshot()) != 1 {
			t.Fatalf("inactive OIDC user reached model service: %+v", modelSvc.snapshot())
		}
	})

	t.Run("session cookie injects actor and expired session stays unauthenticated", func(t *testing.T) {
		store := &fakeSessionStore{
			record: &authn.SessionRecord{
				ID:        "ssn_1",
				UserID:    "user_session",
				ExpiresAt: now.Add(time.Hour),
				User:      authn.UserStatus{Exists: true},
			},
		}
		auth := &authn.Authenticator{
			Sessions: &authn.SessionVerifier{
				Store: store,
				Clock: func() time.Time { return now },
			},
		}
		modelSvc := &fakeModelService{}
		opts := baseOptions(auth)
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		client := newModelClient(ts, withHeaders(map[string]string{
			"Cookie":                "better-auth.session_token=session-value",
			authn.HeaderWorkspaceID: "ws_session",
		}))
		if _, err := client.RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		); err != nil {
			t.Fatalf("RecordFeedback with session: %v", err)
		}
		calls := modelSvc.snapshot()
		if len(calls) != 1 || calls[0].userID != "user_session" || calls[0].workspaceID != "ws_session" {
			t.Fatalf("session model calls = %+v", calls)
		}
		if tokens := store.tokenSnapshot(); len(tokens) != 1 || tokens[0] != "session-value" {
			t.Fatalf("session store received tokens = %v", tokens)
		}

		store.mu.Lock()
		store.record.ExpiresAt = now.Add(-time.Minute)
		store.mu.Unlock()
		_, err := client.RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		requireCode(t, err, connect.CodeUnauthenticated)
		if len(modelSvc.snapshot()) != 1 {
			t.Fatalf("expired session reached model service: %+v", modelSvc.snapshot())
		}
	})

	t.Run("no credentials stays unauthenticated", func(t *testing.T) {
		auth := &authn.Authenticator{
			APIKeys: &authn.APIKeyVerifier{
				Store: &fakeAPIKeyStore{records: map[string]*authn.APIKeyRecord{}},
				Clock: func() time.Time { return now },
			},
			OIDC: &authn.OIDCVerifier{
				Validator: &stubOIDCValidator{},
				Users:     &fakeActiveUsers{active: true},
			},
			Sessions: &authn.SessionVerifier{
				Store: &fakeSessionStore{},
				Clock: func() time.Time { return now },
			},
		}
		modelSvc := &fakeModelService{}
		opts := baseOptions(auth)
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		_, err := newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		requireCode(t, err, connect.CodeUnauthenticated)
		if len(modelSvc.snapshot()) != 0 {
			t.Fatalf("unauthenticated request reached model service: %+v", modelSvc.snapshot())
		}
	})
}

func TestRealAuthenticatorMisconfiguredMapsToUnavailable(t *testing.T) {
	key := validAPIKey("b")
	cases := []struct {
		name    string
		auth    edgeserver.Authenticator
		headers map[string]string
	}{
		{
			name:    "api key store missing",
			auth:    &authn.Authenticator{APIKeys: &authn.APIKeyVerifier{}},
			headers: map[string]string{authn.HeaderAPIKey: key},
		},
		{
			name:    "oidc validator missing",
			auth:    &authn.Authenticator{OIDC: &authn.OIDCVerifier{}},
			headers: map[string]string{authn.HeaderOIDCAuth: "oidc-credential"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			modelSvc := &fakeModelService{}
			opts := baseOptions(tc.auth)
			opts.ModelService = modelSvc
			_, ts := newTestServer(t, opts)

			_, err := newModelClient(ts, withHeaders(tc.headers)).RecordFeedback(
				testContext(t),
				connect.NewRequest(validFeedbackRequest()),
			)
			connectErr := requireCode(t, err, connect.CodeUnavailable)
			if connectErr.Message() != "authentication unavailable" {
				t.Fatalf("message = %q, want authentication unavailable", connectErr.Message())
			}
			for _, leaked := range []string{"misconfigured", "store", "validator", "OIDC", "API key"} {
				if strings.Contains(connectErr.Error(), leaked) {
					t.Fatalf("error leaked detail %q: %q", leaked, connectErr.Error())
				}
			}
			if len(modelSvc.snapshot()) != 0 {
				t.Fatal("misconfigured authenticator reached model service")
			}
		})
	}
}

func TestTrustedProxyAndEdgeResolverPropagateActorClientInfo(t *testing.T) {
	const actorPath = "/lobehub.v1.test.ActorInfoService/"
	key := validAPIKey("c")
	store := &fakeAPIKeyStore{records: map[string]*authn.APIKeyRecord{
		key: {ID: "key_proxy", UserID: "user_proxy", Enabled: true},
	}}
	auth := &authn.Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store: store,
			Clock: func() time.Time { return time.Unix(1_800_000_000, 0) },
		},
	}
	actorInfoFactory := func(...connect.HandlerOption) (string, http.Handler) {
		return actorPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor, ok := kernel.ActorContextFrom(r.Context())
			if !ok || actor == nil {
				http.Error(w, "missing actor", http.StatusInternalServerError)
				return
			}
			country, region, city := "", "", ""
			if geo := actor.ClientGeo(); geo != nil {
				country, region, city = geo.Country, geo.Region, geo.City
			}
			_, _ = fmt.Fprintf(
				w,
				"%s|%s|%s|%s|%s|%s|%s",
				actor.UserID(),
				actor.WorkspaceID(),
				actor.PrincipalType(),
				actor.ClientIP(),
				country,
				region,
				city,
			)
		})
	}

	run := func(t *testing.T, trustedCIDR string) (string, *fakeGeoResolver) {
		t.Helper()
		proxies, err := authn.NewTrustedProxyConfig(trustedCIDR)
		if err != nil {
			t.Fatalf("NewTrustedProxyConfig: %v", err)
		}
		geo := &fakeGeoResolver{
			geo: &kernel.ClientGeo{Country: "us", Region: "CA", City: "SF"},
		}
		opts := edgeserver.Options{
			IdentityService: &fakeIdentityService{},
			ModelService:    &fakeModelService{},
			Authenticator:   auth,
			EdgeResolver:    &authn.EdgeResolver{Proxies: proxies, Geo: geo},
			Services:        []edgeserver.ServiceFactory{actorInfoFactory},
		}
		_, ts := newTestServer(t, opts)
		req, err := http.NewRequestWithContext(
			testContext(t),
			http.MethodPost,
			ts.URL+actorPath,
			nil,
		)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set(authn.HeaderAPIKey, key)
		req.Header.Set("X-Forwarded-For", "198.51.100.7, 10.0.0.1")
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, body = %q", resp.StatusCode, string(body))
		}
		return string(body), geo
	}

	t.Run("trusted proxy forwards client ip and geo", func(t *testing.T) {
		body, geo := run(t, "127.0.0.1/32")
		want := "user_proxy||api_key|198.51.100.7|US|CA|SF"
		if body != want {
			t.Fatalf("actor info = %q, want %q", body, want)
		}
		if ips := geo.ipSnapshot(); len(ips) != 1 || ips[0] != "198.51.100.7" {
			t.Fatalf("geo resolver IPs = %v", ips)
		}
	})

	t.Run("untrusted peer ignores forwarded header", func(t *testing.T) {
		body, geo := run(t, "10.0.0.0/8")
		want := "user_proxy||api_key|127.0.0.1|US|CA|SF"
		if body != want {
			t.Fatalf("actor info = %q, want %q", body, want)
		}
		if ips := geo.ipSnapshot(); len(ips) != 1 || ips[0] != "127.0.0.1" {
			t.Fatalf("geo resolver IPs = %v", ips)
		}
	})
}

func TestEdgeResolverGeoFailureMapsToSafeInternal(t *testing.T) {
	key := validAPIKey("d")
	store := &fakeAPIKeyStore{records: map[string]*authn.APIKeyRecord{
		key: {ID: "key_geo_fail", UserID: "user_geo", Enabled: true},
	}}
	auth := &authn.Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store: store,
			Clock: func() time.Time { return time.Unix(1_800_000_000, 0) },
		},
	}
	proxies, err := authn.NewTrustedProxyConfig("127.0.0.1/32")
	if err != nil {
		t.Fatalf("NewTrustedProxyConfig: %v", err)
	}
	geo := &fakeGeoResolver{err: fmt.Errorf("geo lookup secret=do-not-leak")}
	modelSvc := &fakeModelService{}
	opts := edgeserver.Options{
		IdentityService: &fakeIdentityService{},
		ModelService:    modelSvc,
		Authenticator:   auth,
		EdgeResolver:    &authn.EdgeResolver{Proxies: proxies, Geo: geo},
	}
	_, ts := newTestServer(t, opts)
	_, err = newModelClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: key})).RecordFeedback(
		testContext(t),
		connect.NewRequest(validFeedbackRequest()),
	)
	connectErr := requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "authentication failed" {
		t.Fatalf("message = %q, want authentication failed", connectErr.Message())
	}
	if strings.Contains(connectErr.Error(), "do-not-leak") ||
		strings.Contains(connectErr.Error(), "geo lookup") {
		t.Fatalf("geo failure leaked detail: %q", connectErr.Error())
	}
	if len(modelSvc.snapshot()) != 0 {
		t.Fatal("model service must not run when edge resolution fails")
	}
}

func TestConcurrentRequestsKeepActorsIsolated(t *testing.T) {
	const count = 24
	now := time.Unix(1_800_000_000, 0)

	type requestCase struct {
		key       string
		userID    string
		wsID      string
		tracingID string
		source    string
	}
	records := make(map[string]*authn.APIKeyRecord, count)
	cases := make([]requestCase, 0, count)
	for i := 0; i < count; i++ {
		key := fmt.Sprintf("%s%058d", authn.DefaultAPIKeyPrefix, i)
		userID := fmt.Sprintf("user_%d", i)
		wsID := fmt.Sprintf("ws_%d", i)
		wsValue := wsID
		records[key] = &authn.APIKeyRecord{
			ID:          fmt.Sprintf("key_%d", i),
			UserID:      userID,
			WorkspaceID: &wsValue,
			Enabled:     true,
		}
		cases = append(cases, requestCase{
			key:       key,
			userID:    userID,
			wsID:      wsID,
			tracingID: fmt.Sprintf("00000000-0000-4000-8000-%012x", i),
			source:    fmt.Sprintf("source_%d", i),
		})
	}

	auth := &authn.Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store:     &fakeAPIKeyStore{records: records},
			Workspace: allowWorkspace{},
			Clock:     func() time.Time { return now },
		},
	}
	modelSvc := &fakeModelService{}
	opts := baseOptions(auth)
	opts.ModelService = modelSvc
	_, ts := newTestServer(t, opts)
	client := newModelClient(ts)

	ctx := testContext(t)
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for _, tc := range cases {
		wg.Add(1)
		go func(tc requestCase) {
			defer wg.Done()
			req := connect.NewRequest(&modelv1.RecordFeedbackRequest{
				TracingId: tc.tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source:    tc.source,
			})
			req.Header().Set(authn.HeaderAPIKey, tc.key)
			if _, err := client.RecordFeedback(ctx, req); err != nil {
				errs <- fmt.Errorf("%s: %w", tc.tracingID, err)
			}
		}(tc)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent RecordFeedback failed: %v", err)
	}

	expectedByTracing := make(map[string]requestCase, count)
	for _, tc := range cases {
		expectedByTracing[tc.tracingID] = tc
	}
	calls := modelSvc.snapshot()
	if len(calls) != count {
		t.Fatalf("model calls = %d, want %d", len(calls), count)
	}
	for _, call := range calls {
		expected, ok := expectedByTracing[call.tracingID]
		if !ok {
			t.Fatalf("unexpected tracing id %q", call.tracingID)
		}
		if call.userID != expected.userID || call.workspaceID != expected.wsID {
			t.Fatalf(
				"tracing %s actor = (%q, %q), want (%q, %q)",
				call.tracingID,
				call.userID,
				call.workspaceID,
				expected.userID,
				expected.wsID,
			)
		}
		if call.params.Source != expected.source {
			t.Fatalf("tracing %s source = %q, want %q", call.tracingID, call.params.Source, expected.source)
		}
	}
}
