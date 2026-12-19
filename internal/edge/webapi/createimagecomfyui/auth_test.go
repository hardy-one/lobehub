package createimagecomfyui

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func TestInternalBearerBypassesRouteAuth(t *testing.T) {
	const active = "active-keyvault-secret-value-123"
	const fallback = "fallback-keyvault-secret-value-456"

	cases := []struct {
		name   string
		secret string
	}{
		{name: "active", secret: active},
		{name: "fallback", secret: fallback},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auth := &stubAuthenticator{}
			factory := &captureFactory{}
			handler, err := New(Options{
				Authenticator:    auth,
				KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: active, Fallback: fallback},
				Timeout:          5 * time.Second,
				ServiceFactory:   factory.factory,
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			headers := jsonHeaders()
			headers["Authorization"] = "Bearer " + tc.secret
			rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, headers)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if calls := auth.callCount(); calls != 0 {
				t.Fatalf("authenticator calls = %d, want 0", calls)
			}
			requests, actors := factory.snapshot()
			if len(requests) != 1 {
				t.Fatalf("factory requests = %d, want 1", len(requests))
			}
			if len(actors) != 1 || actors[0] == nil {
				t.Fatalf("factory actor = %v, want internal actor", actors)
			}
			if actors[0].UserID() != InternalServiceUserID {
				t.Fatalf("actor userID = %q, want %q", actors[0].UserID(), InternalServiceUserID)
			}
			if actors[0].PrincipalType() != kernel.PrincipalInternal {
				t.Fatalf("actor principal = %q, want internal", actors[0].PrincipalType())
			}
		})
	}
}

func TestNonInternalAuthorizationFallsBackToRouteAuth(t *testing.T) {
	const active = "active-keyvault-secret-value-123"
	const fallback = "fallback-keyvault-secret-value-456"

	cases := []struct {
		name   string
		header string
	}{
		{name: "missing"},
		{name: "wrong secret", header: "Bearer wrong-secret-value"},
		{name: "raw secret without bearer", header: active},
		{name: "non bearer scheme", header: "Basic " + active},
		{name: "fallback without bearer", header: fallback},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auth := &stubAuthenticator{}
			factory := &captureFactory{}
			handler, err := New(Options{
				Authenticator:    auth,
				KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: active, Fallback: fallback},
				Timeout:          5 * time.Second,
				ServiceFactory:   factory.factory,
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			headers := jsonHeaders()
			if tc.header != "" {
				headers["Authorization"] = tc.header
			}
			rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, headers)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401, body = %s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("X-Auth-Required"); got != "true" {
				t.Fatalf("X-Auth-Required = %q, want true", got)
			}
			if strings.Contains(rec.Body.String(), active) || strings.Contains(rec.Body.String(), fallback) {
				t.Fatalf("response leaked key vaults secret: %s", rec.Body.String())
			}

			var payload struct {
				Body struct {
					Error struct {
						ErrorType float64 `json:"errorType"`
					} `json:"error"`
					Provider string `json:"provider"`
				} `json:"body"`
				ErrorType float64 `json:"errorType"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if payload.ErrorType != float64(http.StatusUnauthorized) {
				t.Fatalf("errorType = %v, want 401", payload.ErrorType)
			}
			if payload.Body.Provider != "comfyui" {
				t.Fatalf("body.provider = %q, want comfyui", payload.Body.Provider)
			}
			if payload.Body.Error.ErrorType != float64(http.StatusUnauthorized) {
				t.Fatalf("body.error.errorType = %v, want 401", payload.Body.Error.ErrorType)
			}

			calls, transport, _, _ := auth.snapshot()
			if calls != 1 {
				t.Fatalf("authenticator calls = %d, want 1", calls)
			}
			if transport != authn.TransportRouteHandler {
				t.Fatalf("transport = %q, want route_handler", transport)
			}
			if requests, _ := factory.snapshot(); len(requests) != 0 {
				t.Fatalf("service factory called %d times, want 0", len(requests))
			}
		})
	}
}

type stubSessionStore struct {
	records map[string]*authn.SessionRecord
}

func (s *stubSessionStore) GetSession(_ context.Context, token string) (*authn.SessionRecord, error) {
	return s.records[token], nil
}

func TestRealAuthenticatorSessionSuccess(t *testing.T) {
	store := &stubSessionStore{
		records: map[string]*authn.SessionRecord{
			"good-session": {
				ID:        "session-1",
				UserID:    "user-session-1",
				ExpiresAt: time.Now().Add(time.Hour),
				User:      authn.UserStatus{Exists: true},
			},
		},
	}
	authenticator := &authn.Authenticator{
		Sessions: &authn.SessionVerifier{
			Store:   store,
			Cookies: authn.SessionCookieConfig{OverrideName: "better-auth.session_token"},
		},
	}
	factory := &captureFactory{}
	handler, err := New(Options{
		Authenticator:    authenticator,
		KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: "keyvault-active-secret"},
		Timeout:          5 * time.Second,
		ServiceFactory:   factory.factory,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, RoutePath, strings.NewReader(testValidRequestBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", "sk-should-be-ignored-on-route-handler")
	req.AddCookie(&http.Cookie{Name: "better-auth.session_token", Value: "good-session"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	_, actors := factory.snapshot()
	if len(actors) != 1 || actors[0] == nil {
		t.Fatalf("actors = %v, want one actor", actors)
	}
	if actors[0].UserID() != "user-session-1" {
		t.Fatalf("actor userID = %q, want user-session-1", actors[0].UserID())
	}
	if actors[0].PrincipalType() != kernel.PrincipalBrowserSession {
		t.Fatalf("actor principal = %q, want browser_session", actors[0].PrincipalType())
	}
}

func TestRouteHandlerAuthRejectsAPIKeyHeader(t *testing.T) {
	authenticator := &authn.Authenticator{
		Sessions: &authn.SessionVerifier{
			Store:   &stubSessionStore{records: map[string]*authn.SessionRecord{}},
			Cookies: authn.SessionCookieConfig{OverrideName: "better-auth.session_token"},
		},
	}
	factory := &captureFactory{}
	handler, err := New(Options{
		Authenticator:    authenticator,
		KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: "keyvault-active-secret"},
		Timeout:          5 * time.Second,
		ServiceFactory:   factory.factory,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	headers := jsonHeaders()
	headers["X-API-Key"] = "sk-only-api-key"
	headers["Authorization"] = "Bearer some-other-token"
	rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, headers)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401, body = %s", rec.Code, rec.Body.String())
	}
	if requests, _ := factory.snapshot(); len(requests) != 0 {
		t.Fatalf("service factory called %d times, want 0", len(requests))
	}
}

type stubOIDCValidator struct {
	claims *authn.OIDCTokenClaims
}

func (s *stubOIDCValidator) ValidateOIDC(context.Context, string) (*authn.OIDCTokenClaims, error) {
	return s.claims, nil
}

type stubActiveUserChecker struct {
	active bool
}

func (s *stubActiveUserChecker) IsUserActive(context.Context, string) (bool, error) {
	return s.active, nil
}

func TestRealAuthenticatorOIDCSuccess(t *testing.T) {
	authenticator := &authn.Authenticator{
		OIDC: &authn.OIDCVerifier{
			Validator: &stubOIDCValidator{
				claims: &authn.OIDCTokenClaims{
					Subject:  "user-oidc-1",
					ClientID: "cli",
					Purpose:  "cli",
				},
			},
			Users: &stubActiveUserChecker{active: true},
		},
	}
	factory := &captureFactory{}
	handler, err := New(Options{
		Authenticator:    authenticator,
		KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: "keyvault-active-secret"},
		Timeout:          5 * time.Second,
		ServiceFactory:   factory.factory,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	headers := jsonHeaders()
	headers["Oidc-Auth"] = "oidc-token-value"
	rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	_, actors := factory.snapshot()
	if len(actors) != 1 || actors[0] == nil || actors[0].UserID() != "user-oidc-1" {
		t.Fatalf("actors = %v, want user-oidc-1", actors)
	}
	if actors[0].PrincipalType() != kernel.PrincipalOIDC {
		t.Fatalf("actor principal = %q, want oidc", actors[0].PrincipalType())
	}
}

func TestAuthMisconfiguredAndInternalErrorsAreSafe(t *testing.T) {
	const secret = "super-secret-keyvault-value-do-not-leak"

	t.Run("misconfigured", func(t *testing.T) {
		logs := &captureLogHandler{}
		authenticator := &authn.Authenticator{
			Sessions: &authn.SessionVerifier{},
		}
		handler, err := New(Options{
			Authenticator:    authenticator,
			KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: secret},
			Timeout:          5 * time.Second,
			Logger:           slog.New(logs),
			ServiceFactory:   (&captureFactory{}).factory,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, jsonHeaders())
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503, body = %s", rec.Code, rec.Body.String())
		}
		errorType, provider, errorInfo := agentErrorFields(t, decodeMap(t, rec))
		if errorType != "ServiceUnavailable" || provider != "comfyui" {
			t.Fatalf("errorType=%q provider=%q, body=%s", errorType, provider, rec.Body.String())
		}
		if message, _ := errorInfo["message"].(string); message != "authentication unavailable" {
			t.Fatalf("message = %q, want authentication unavailable", message)
		}
		if strings.Contains(rec.Body.String(), secret) || strings.Contains(logs.String(), secret) {
			t.Fatalf("secret leaked: body=%s logs=%s", rec.Body.String(), logs.String())
		}
	})

	t.Run("internal error does not leak cause", func(t *testing.T) {
		logs := &captureLogHandler{}
		auth := &stubAuthenticator{
			fn: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
				return nil, errors.New("database exploded with " + secret)
			},
		}
		handler, err := New(Options{
			Authenticator:    auth,
			KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: secret},
			Timeout:          5 * time.Second,
			Logger:           slog.New(logs),
			ServiceFactory:   (&captureFactory{}).factory,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, jsonHeaders())
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500, body = %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), secret) || strings.Contains(rec.Body.String(), "database exploded") {
			t.Fatalf("response leaked error cause: %s", rec.Body.String())
		}
		if strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), "database exploded") {
			t.Fatalf("logs leaked error cause: %s", logs.String())
		}
		errorType, provider, errorInfo := agentErrorFields(t, decodeMap(t, rec))
		if errorType != "InternalServerError" || provider != "comfyui" {
			t.Fatalf("errorType=%q provider=%q", errorType, provider)
		}
		if message, _ := errorInfo["message"].(string); message != "authentication failed" {
			t.Fatalf("message = %q, want authentication failed", message)
		}
	})
}

type stubEdgeResolver struct {
	calls    int
	peerAddr string
	info     authn.EdgeInfo
	err      error
}

func (r *stubEdgeResolver) Resolve(_ context.Context, _ authn.Request, peerAddr string) (authn.EdgeInfo, error) {
	r.calls++
	r.peerAddr = peerAddr
	return r.info, r.err
}

func TestEdgeResolverPassedToAuthenticator(t *testing.T) {
	auth := &stubAuthenticator{
		fn: func(_ context.Context, _ authn.Transport, _ authn.Request, edge authn.EdgeInfo) (*authn.AuthOutcome, error) {
			if edge.ClientIP != "203.0.113.9" {
				return nil, errors.New("unexpected edge info")
			}
			return okAuthOutcome(t, "user-edge"), nil
		},
	}
	resolver := &stubEdgeResolver{info: authn.EdgeInfo{ClientIP: "203.0.113.9"}}
	handler, err := New(Options{
		Authenticator:  auth,
		EdgeResolver:   resolver,
		Timeout:        5 * time.Second,
		ServiceFactory: (&captureFactory{}).factory,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, jsonHeaders())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}
	calls, transport, _, edge := auth.snapshot()
	if calls != 1 || transport != authn.TransportRouteHandler || edge.ClientIP != "203.0.113.9" {
		t.Fatalf("calls=%d transport=%q edge=%+v", calls, transport, edge)
	}
}

func TestNewRequiresAuthenticator(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("New with nil authenticator succeeded, want error")
	}
	var typedNil *authn.Authenticator
	if _, err := New(Options{Authenticator: typedNil}); err == nil {
		t.Fatal("New with typed nil authenticator succeeded, want error")
	}
}
