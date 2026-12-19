package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func clearVertexADCEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"VERTEXAI_CREDENTIALS",
		"GOOGLE_APPLICATION_CREDENTIALS",
		"VERTEXAI_PROJECT",
		"VERTEXAI_LOCATION",
	} {
		t.Setenv(key, "")
	}
}

func TestVertexServiceAccountExchangeAndCacheRefresh(t *testing.T) {
	clearVertexADCEnv(t)
	key := loadTestRSAKey(t)
	clock := newTestClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

	var (
		mu        sync.Mutex
		exchanges int
	)
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", req.Method)
		}
		if got := req.Header.Get("Content-Type"); !strings.HasPrefix(
			got,
			"application/x-www-form-urlencoded",
		) {
			t.Errorf("Content-Type = %q", got)
		}
		if got := req.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		if got := req.Header.Get("User-Agent"); got != UserAgent {
			t.Errorf("User-Agent = %q", got)
		}
		if err := req.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if got := req.Form.Get("grant_type"); got != googleJWTGrantType {
			t.Errorf("grant_type = %q", got)
		}
		assertion := req.Form.Get("assertion")
		verifyServiceAccountAssertion(t, key, assertion, tokenServerURL(req), clock.Now())

		mu.Lock()
		exchanges++
		current := exchanges
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "vertex-token-" + string(rune('0'+current)),
			"expires_in":   3600,
			"token_type":   "Bearer",
		})
	}))
	defer tokenServer.Close()

	manager := NewManager(Options{
		HTTPClient:     tokenServer.Client(),
		VertexTokenURL: tokenServer.URL + "/token",
		Now:            clock.Now,
	})
	config, err := manager.Vertex(model.Credential{
		APIKey: testServiceAccountJSON(t, "service-project"),
	})
	if err != nil {
		t.Fatalf("Vertex config: %v", err)
	}
	if config.Project != "service-project" ||
		config.Location != "global" ||
		config.DefaultBaseURL != "https://aiplatform.googleapis.com" ||
		config.ModelPathPrefix != "projects/service-project/locations/global/publishers/google" ||
		config.APIVersion != "v1beta1" {
		t.Fatalf("Vertex config = %#v", config)
	}
	if config.Applier == nil {
		t.Fatal("expected Vertex applier")
	}

	apply := func() string {
		req, err := http.NewRequest(
			http.MethodPost,
			"https://aiplatform.googleapis.com/v1beta1/models/test:streamGenerateContent",
			nil,
		)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("X-Goog-Trace", "keep")
		if err := config.Applier.Apply(context.Background(), req); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if req.Header.Get("X-Goog-Trace") != "keep" {
			t.Fatalf("non-auth header was lost: %#v", req.Header)
		}
		return req.Header.Get("Authorization")
	}

	if got := apply(); got != "Bearer vertex-token-1" {
		t.Fatalf("first Authorization = %q", got)
	}
	if got := apply(); got != "Bearer vertex-token-1" {
		t.Fatalf("cached Authorization = %q", got)
	}
	clock.Advance(56 * time.Minute)
	if got := apply(); got != "Bearer vertex-token-2" {
		t.Fatalf("refreshed Authorization = %q", got)
	}
	mu.Lock()
	gotExchanges := exchanges
	mu.Unlock()
	if gotExchanges != 2 {
		t.Fatalf("exchanges = %d, want 2", gotExchanges)
	}
}

func tokenServerURL(req *http.Request) string {
	return "http://" + req.Host + "/token"
}

func verifyServiceAccountAssertion(
	t *testing.T,
	key *rsa.PrivateKey,
	assertion string,
	tokenURL string,
	now time.Time,
) {
	t.Helper()
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 {
		t.Fatalf("assertion is not a three-part JWT: %q", assertion)
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode JWT header: %v", err)
	}
	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		t.Fatalf("unmarshal JWT header: %v", err)
	}
	if header.Alg != "RS256" || header.Typ != "JWT" {
		t.Fatalf("JWT header = %#v", header)
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode JWT claims: %v", err)
	}
	var claims struct {
		Iss   string `json:"iss"`
		Scope string `json:"scope"`
		Aud   string `json:"aud"`
		Iat   int64  `json:"iat"`
		Exp   int64  `json:"exp"`
	}
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		t.Fatalf("unmarshal JWT claims: %v", err)
	}
	if claims.Iss != "vertex-test@example.test" ||
		claims.Scope != vertexScope ||
		claims.Aud != tokenURL ||
		claims.Iat != now.Unix() ||
		claims.Exp != now.Add(time.Hour).Unix() {
		t.Fatalf("JWT claims = %#v", claims)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode JWT signature: %v", err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		t.Fatalf("verify JWT signature: %v", err)
	}
}

func TestVertexDirectAccessTokenAndEndpointDefaults(t *testing.T) {
	clearVertexADCEnv(t)
	clock := newTestClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	networkCalls := 0
	manager := NewManager(Options{
		Now: clock.Now,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			networkCalls++
			return nil, errors.New("unexpected network")
		})},
	})
	config, err := manager.Vertex(model.Credential{
		AccessToken: "direct-access-token",
		Project:     "explicit-project",
		Region:      "us",
	})
	if err != nil {
		t.Fatalf("Vertex config: %v", err)
	}
	if config.DefaultBaseURL != "https://aiplatform.us.rep.googleapis.com" ||
		config.ModelPathPrefix != "projects/explicit-project/locations/us/publishers/google" {
		t.Fatalf("Vertex config = %#v", config)
	}
	req, _ := http.NewRequest(http.MethodPost, "https://example.test", nil)
	if err := config.Applier.Apply(context.Background(), req); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer direct-access-token" {
		t.Fatalf("Authorization = %q", got)
	}
	if networkCalls != 0 {
		t.Fatalf("direct access token performed %d network calls", networkCalls)
	}

	for location, want := range map[string]string{
		"global":          "https://aiplatform.googleapis.com",
		"us":              "https://aiplatform.us.rep.googleapis.com",
		"eu":              "https://aiplatform.eu.rep.googleapis.com",
		"asia-southeast1": "https://asia-southeast1-aiplatform.googleapis.com",
	} {
		if got := VertexDefaultBaseURL(location); got != want {
			t.Errorf("VertexDefaultBaseURL(%q) = %q, want %q", location, got, want)
		}
	}
}

func TestVertexCredentialsValidationAndExchangeFailure(t *testing.T) {
	clearVertexADCEnv(t)
	manager := NewManager(Options{})
	_, err := manager.Vertex(model.Credential{})
	typed, ok := AsError(err)
	if !ok || typed.Kind != ErrorKindMissing ||
		typed.ErrorType != providers.ErrorInvalidVertexCredentials {
		t.Fatalf("missing error = %#v, err=%v", typed, err)
	}

	secret := "private-key-that-must-not-leak"
	cases := []struct {
		name string
		cred model.Credential
	}{
		{
			name: "malformed JSON",
			cred: model.Credential{APIKey: `{"type":"service_account","private_key":"` + secret + `"`},
		},
		{
			name: "plain API key",
			cred: model.Credential{APIKey: secret},
		},
		{
			name: "missing service-account fields",
			cred: model.Credential{APIKey: `{"type":"service_account","private_key":"` + secret + `"}`},
		},
		{
			name: "invalid project",
			cred: model.Credential{
				AccessToken: "token",
				Project:     "../bad",
			},
		},
		{
			name: "invalid region",
			cred: model.Credential{
				AccessToken: "token",
				Project:     "project",
				Region:      "bad/region",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := manager.Vertex(tc.cred)
			typed, ok := AsError(err)
			if !ok || typed.Kind != ErrorKindInvalid ||
				typed.ErrorType != providers.ErrorInvalidVertexCredentials {
				t.Fatalf("error = %#v, err=%v", typed, err)
			}
			if strings.Contains(typed.Error(), secret) {
				t.Fatalf("error leaked credential: %q", typed.Error())
			}
		})
	}

	tokenBodySecret := "token-endpoint-secret-that-must-not-leak"
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"` + tokenBodySecret + `"}`))
	}))
	defer tokenServer.Close()
	failingManager := NewManager(Options{
		HTTPClient:     tokenServer.Client(),
		VertexTokenURL: tokenServer.URL + "/token",
	})
	config, err := failingManager.Vertex(model.Credential{
		APIKey: testServiceAccountJSON(t, "project-1"),
	})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, "https://example.test", nil)
	err = config.Applier.Apply(context.Background(), req)
	typed, ok = AsError(err)
	if !ok || typed.Kind != ErrorKindInvalid ||
		typed.ErrorType != providers.ErrorInvalidVertexCredentials ||
		typed.StatusCode != http.StatusInternalServerError {
		t.Fatalf("exchange error = %#v, err=%v", typed, err)
	}
	if strings.Contains(typed.Error(), tokenBodySecret) ||
		(typed.Err != nil && strings.Contains(typed.Err.Error(), tokenBodySecret)) {
		t.Fatalf("exchange error leaked response body: %q / %v", typed.Error(), typed.Err)
	}
}

func TestVertexADCFileAuthorizedUser(t *testing.T) {
	clearVertexADCEnv(t)
	clock := newTestClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	var gotForm map[string]string
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := req.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotForm = map[string]string{
			"grant_type":    req.Form.Get("grant_type"),
			"client_id":     req.Form.Get("client_id"),
			"client_secret": req.Form.Get("client_secret"),
			"refresh_token": req.Form.Get("refresh_token"),
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "authorized-user-token",
			"expires_in":   3600,
		})
	}))
	defer tokenServer.Close()

	adc := map[string]string{
		"type":          "authorized_user",
		"client_id":     "client-id",
		"client_secret": "client-secret",
		"refresh_token": "refresh-token",
	}
	data, err := json.Marshal(adc)
	if err != nil {
		t.Fatalf("marshal ADC: %v", err)
	}
	adcPath := filepath.Join(t.TempDir(), "application_default_credentials.json")
	if err := os.WriteFile(adcPath, data, 0o600); err != nil {
		t.Fatalf("write ADC: %v", err)
	}

	manager := NewManager(Options{
		HTTPClient:     tokenServer.Client(),
		VertexADCFile:  adcPath,
		VertexProject:  "adc-project",
		VertexLocation: "us",
		VertexTokenURL: tokenServer.URL + "/token",
		Now:            clock.Now,
	})
	config, err := manager.Vertex(model.Credential{})
	if err != nil {
		t.Fatalf("Vertex config: %v", err)
	}
	if config.Project != "adc-project" ||
		config.Location != "us" ||
		config.DefaultBaseURL != "https://aiplatform.us.rep.googleapis.com" {
		t.Fatalf("Vertex config = %#v", config)
	}
	req, _ := http.NewRequest(http.MethodPost, "https://example.test", nil)
	if err := config.Applier.Apply(context.Background(), req); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer authorized-user-token" {
		t.Fatalf("Authorization = %q", got)
	}
	if gotForm["grant_type"] != "refresh_token" ||
		gotForm["client_id"] != "client-id" ||
		gotForm["client_secret"] != "client-secret" ||
		gotForm["refresh_token"] != "refresh-token" {
		t.Fatalf("authorized-user form = %#v", gotForm)
	}
}

func TestVertexADCExternalAccountFileSourceAndImpersonation(t *testing.T) {
	clearVertexADCEnv(t)
	clock := newTestClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

	var (
		mu               sync.Mutex
		stsCalls         int
		impersonateCalls int
	)
	subjectPath := filepath.Join(t.TempDir(), "subject-token.txt")
	if err := os.WriteFile(subjectPath, []byte("external-subject-token"), 0o600); err != nil {
		t.Fatalf("write subject token: %v", err)
	}

	var impersonateURL string
	stsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		stsCalls++
		mu.Unlock()
		if req.Method != http.MethodPost {
			t.Errorf("method = %s", req.Method)
		}
		if got := req.Header.Get("Content-Type"); !strings.HasPrefix(
			got,
			"application/x-www-form-urlencoded",
		) {
			t.Errorf("Content-Type = %q", got)
		}
		if err := req.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if req.Form.Get("grant_type") != googleTokenExchangeGrant ||
			req.Form.Get("audience") != "//iam.googleapis.com/projects/123/locations/global/workloadIdentityPools/pool/providers/provider" ||
			req.Form.Get("subject_token") != "external-subject-token" ||
			req.Form.Get("subject_token_type") != "urn:ietf:params:oauth:token-type:jwt" ||
			req.Form.Get("requested_token_type") != googleAccessTokenType {
			t.Errorf("STS form = %#v", req.Form)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "sts-token",
			"expires_in":   3600,
		})
	}))
	defer stsServer.Close()

	impersonateServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		impersonateCalls++
		mu.Unlock()
		if got := req.Header.Get("Authorization"); got != "Bearer sts-token" {
			t.Errorf("Authorization = %q", got)
		}
		var payload struct {
			Scope    []string `json:"scope"`
			Lifetime string   `json:"lifetime"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Errorf("decode impersonation body: %v", err)
		}
		if len(payload.Scope) != 1 || payload.Scope[0] != vertexScope ||
			payload.Lifetime != "1800s" {
			t.Errorf("impersonation payload = %#v", payload)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"accessToken": "impersonated-token",
			"expireTime":  clock.Now().Add(30 * time.Minute).Format(time.RFC3339Nano),
		})
	}))
	defer impersonateServer.Close()
	impersonateURL = impersonateServer.URL

	adc := map[string]any{
		"type":                              "external_account",
		"audience":                          "//iam.googleapis.com/projects/123/locations/global/workloadIdentityPools/pool/providers/provider",
		"subject_token_type":                "urn:ietf:params:oauth:token-type:jwt",
		"token_url":                         stsServer.URL + "/v1/token",
		"service_account_impersonation_url": impersonateURL,
		"service_account_impersonation": map[string]any{
			"token_lifetime_seconds": 1800,
		},
		"credential_source": map[string]any{
			"file": subjectPath,
			"format": map[string]any{
				"type": "text",
			},
		},
	}
	adcJSON, err := json.Marshal(adc)
	if err != nil {
		t.Fatalf("marshal external account: %v", err)
	}
	manager := NewManager(Options{
		VertexADCJSON: string(adcJSON),
		VertexProject: "adc-project",
		Now:           clock.Now,
	})
	config, err := manager.Vertex(model.Credential{})
	if err != nil {
		t.Fatalf("Vertex config: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, "https://example.test", nil)
	if err := config.Applier.Apply(context.Background(), req); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer impersonated-token" {
		t.Fatalf("Authorization = %q", got)
	}
	mu.Lock()
	gotSTS := stsCalls
	gotImpersonate := impersonateCalls
	mu.Unlock()
	if gotSTS != 1 || gotImpersonate != 1 {
		t.Fatalf("calls sts=%d impersonate=%d", gotSTS, gotImpersonate)
	}
}
