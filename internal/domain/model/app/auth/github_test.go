package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestGitHubTokenExchangeAndCacheRefresh(t *testing.T) {
	clock := newTestClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	var (
		mu        sync.Mutex
		requests  []http.Request
		exchanges int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		exchanges++
		copied := req.Clone(req.Context())
		requests = append(requests, *copied)
		current := exchanges
		now := clock.Now()
		mu.Unlock()

		if req.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", req.Method)
		}
		if got := req.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		if got := req.Header.Get("Authorization"); got != "Token oauth-token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := req.Header.Get("User-Agent"); got != UserAgent {
			t.Errorf("User-Agent = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      "copilot-token-" + string(rune('0'+current)),
			"expires_at": now.Add(time.Hour).Unix(),
		})
	}))
	defer server.Close()

	manager := NewManager(Options{
		HTTPClient:     server.Client(),
		GitHubTokenURL: server.URL,
		Now:            clock.Now,
	})
	config, err := manager.GitHub(model.Credential{
		APIKey:           "pat-fallback",
		OAuthAccessToken: "oauth-token",
	})
	if err != nil {
		t.Fatalf("GitHub config: %v", err)
	}
	if config.Applier == nil {
		t.Fatal("expected GitHub applier")
	}

	apply := func() string {
		req, err := http.NewRequest(http.MethodPost, "https://api.githubcopilot.com/chat/completions", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Copilot-Integration-Id", "vscode-chat")
		if err := config.Applier.Apply(context.Background(), req); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if req.Header.Get("Copilot-Integration-Id") != "vscode-chat" {
			t.Fatalf("provider header was lost: %#v", req.Header)
		}
		return req.Header.Get("Authorization")
	}

	if got := apply(); got != "Bearer copilot-token-1" {
		t.Fatalf("first Authorization = %q", got)
	}
	if got := apply(); got != "Bearer copilot-token-1" {
		t.Fatalf("cached Authorization = %q", got)
	}
	clock.Advance(56 * time.Minute)
	if got := apply(); got != "Bearer copilot-token-2" {
		t.Fatalf("refreshed Authorization = %q", got)
	}

	mu.Lock()
	gotExchanges := exchanges
	mu.Unlock()
	if gotExchanges != 2 {
		t.Fatalf("exchanges = %d, want 2", gotExchanges)
	}
}

func TestGitHubCachedBearerPriorityAndExpiry(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	clock := newTestClock(now)
	var calls int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      "exchanged-token",
			"expires_at": clock.Now().Add(time.Hour).Unix(),
		})
	}))
	defer server.Close()

	manager := NewManager(Options{
		HTTPClient:     server.Client(),
		GitHubTokenURL: server.URL,
		Now:            clock.Now,
	})
	cached, err := manager.GitHub(model.Credential{
		BearerToken:          "cached-token",
		BearerTokenExpiresAt: now.Add(10 * time.Minute),
		OAuthAccessToken:     "oauth-token",
	})
	if err != nil {
		t.Fatalf("cached config: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, "https://api.githubcopilot.com/chat/completions", nil)
	if err := cached.Applier.Apply(context.Background(), req); err != nil {
		t.Fatalf("apply cached: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer cached-token" {
		t.Fatalf("cached Authorization = %q", got)
	}
	mu.Lock()
	if calls != 0 {
		t.Fatalf("cached bearer performed %d exchanges", calls)
	}
	mu.Unlock()

	expiring, err := manager.GitHub(model.Credential{
		BearerToken:          "near-expiry-token",
		BearerTokenExpiresAt: now.Add(4 * time.Minute),
		OAuthAccessToken:     "oauth-token",
	})
	if err != nil {
		t.Fatalf("expiring config: %v", err)
	}
	req, _ = http.NewRequest(http.MethodPost, "https://api.githubcopilot.com/chat/completions", nil)
	if err := expiring.Applier.Apply(context.Background(), req); err != nil {
		t.Fatalf("apply expiring: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer exchanged-token" {
		t.Fatalf("exchanged Authorization = %q", got)
	}
	mu.Lock()
	if calls != 1 {
		t.Fatalf("exchanges = %d, want 1", calls)
	}
	mu.Unlock()
}

func TestGitHubErrorsDoNotLeakTokens(t *testing.T) {
	secret := "ghp_secret_that_must_not_leak"
	cases := []struct {
		name      string
		status    int
		body      string
		errorType providers.ErrorType
		errorCode int
	}{
		{
			name:      "unauthorized",
			status:    http.StatusUnauthorized,
			body:      `{"message":"bad token ` + secret + `"}`,
			errorType: providers.ErrorInvalidGitHubCopilotToken,
		},
		{
			name:      "forbidden",
			status:    http.StatusForbidden,
			body:      `{"message":"denied for ` + secret + `"}`,
			errorType: providers.ErrorPermissionDenied,
		},
		{
			name:      "server failure",
			status:    http.StatusInternalServerError,
			body:      `{"message":"exchange failure ` + secret + `"}`,
			errorType: providers.ErrorProviderBiz,
		},
		{
			name:      "malformed success",
			status:    http.StatusOK,
			body:      `{"token":"","expires_at":0,"echo":"` + secret + `"}`,
			errorType: providers.ErrorProviderBiz,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			manager := NewManager(Options{
				HTTPClient:     server.Client(),
				GitHubTokenURL: server.URL,
			})
			config, err := manager.GitHub(model.Credential{APIKey: secret})
			if err != nil {
				t.Fatalf("config: %v", err)
			}
			req, _ := http.NewRequest(http.MethodPost, "https://api.githubcopilot.com/chat/completions", nil)
			err = config.Applier.Apply(context.Background(), req)
			typed, ok := AsError(err)
			if !ok || typed.Kind != ErrorKindInvalid || typed.ErrorType != tc.errorType {
				t.Fatalf("error = %#v, err=%v", typed, err)
			}
			if tc.status != http.StatusOK && typed.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", typed.StatusCode, tc.status)
			}
			if strings.Contains(typed.Error(), secret) {
				t.Fatalf("error leaked GitHub token: %q", typed.Error())
			}
			if typed.Err != nil && strings.Contains(typed.Err.Error(), secret) {
				t.Fatalf("cause leaked GitHub token: %q", typed.Err)
			}
		})
	}

	manager := NewManager(Options{
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("unexpected network")
		})},
	})
	_, err := manager.GitHub(model.Credential{})
	typed, ok := AsError(err)
	if !ok || typed.Kind != ErrorKindMissing ||
		typed.ErrorType != providers.ErrorInvalidGitHubCopilotToken {
		t.Fatalf("missing error = %#v, err=%v", typed, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
