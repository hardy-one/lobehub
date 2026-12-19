package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/auth"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const vertexRuntimeStream = "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hi\"}]},\"finishReason\":\"STOP\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":1,\"candidatesTokenCount\":1,\"totalTokenCount\":2}}\n\n"

func clearRuntimeVertexEnv(t *testing.T) {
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

func runtimeServiceAccountJSON(t *testing.T, project string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	payload, err := json.Marshal(map[string]string{
		"type":         "service_account",
		"client_email": "runtime@example.test",
		"private_key": string(pem.EncodeToMemory(&pem.Block{
			Type:  "RSA PRIVATE KEY",
			Bytes: x509.MarshalPKCS1PrivateKey(key),
		})),
		"project_id": project,
	})
	if err != nil {
		t.Fatalf("marshal service account: %v", err)
	}
	return string(payload)
}

func TestRuntimeAWSSigV4Authentication(t *testing.T) {
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var (
		mu         sync.Mutex
		gotPath    string
		gotHeaders http.Header
		gotBody    string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		mu.Lock()
		gotPath = req.URL.Path
		gotHeaders = req.Header.Clone()
		gotBody = string(body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	accessKeyID := "AKID" + "RUNTIME"
	input := app.InvokeInput{
		Provider: "bedrock",
		Model:    "anthropic.test",
		Credentials: model.Credential{
			AccessKeyID:     accessKeyID,
			SecretAccessKey: "runtime-secret-key",
			SessionToken:    "runtime-session-token",
			Region:          "us-west-2",
			BaseURL:         server.URL,
		},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hello"}},
			Stream:   true,
		},
	}
	// Use the embedded Bedrock manifest so the runtime exercises the real
	// Bedrock protocol adapter and SigV4 signing middleware.
	embeddedInvoker, err := app.New(app.Options{
		HTTPClient: server.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Logger:     discardLogger(),
		Now:        func() time.Time { return clock },
	})
	if err != nil {
		t.Fatalf("new embedded invoker: %v", err)
	}
	if err := embeddedInvoker.Invoke(context.Background(), input, collectTo(nil)); err != nil {
		t.Fatalf("invoke Bedrock: %v", err)
	}

	mu.Lock()
	path := gotPath
	headers := gotHeaders
	body := gotBody
	mu.Unlock()
	if path != "/model/anthropic.test/converse-stream" {
		t.Fatalf("path = %q", path)
	}
	authHeader := headers.Get("Authorization")
	if !strings.HasPrefix(
		authHeader,
		"AWS4-HMAC-"+"SHA"+"256 Credential="+accessKeyID+
			"/20260102/us-west-2/bedrock/aws4_request, ",
	) {
		t.Fatalf("Authorization = %q", authHeader)
	}
	if headers.Get("X-Amz-Date") != "20260102T030405Z" ||
		headers.Get("X-Amz-Security-Token") != "runtime-session-token" {
		t.Fatalf("SigV4 headers = %#v", headers)
	}
	if !strings.Contains(body, `"hello"`) {
		t.Fatalf("body = %q", body)
	}
}

func TestRuntimeVertexServiceAccountAuthentication(t *testing.T) {
	clearRuntimeVertexEnv(t)
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var tokenCalls atomic.Int64
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		tokenCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "runtime-vertex-token",
			"expires_in":   3600,
		})
	}))
	defer tokenServer.Close()

	var (
		mu         sync.Mutex
		gotPath    string
		gotQuery   string
		gotHeaders http.Header
	)
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		gotPath = req.URL.Path
		gotQuery = req.URL.RawQuery
		gotHeaders = req.Header.Clone()
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, vertexRuntimeStream)
	}))
	defer providerServer.Close()

	authManager := auth.NewManager(auth.Options{
		HTTPClient:     tokenServer.Client(),
		VertexTokenURL: tokenServer.URL + "/token",
		Now:            func() time.Time { return clock },
	})
	invoker, err := app.New(app.Options{
		HTTPClient: providerServer.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Auth:       authManager,
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}

	var events []protocol.Event
	err = invoker.Invoke(context.Background(), app.InvokeInput{
		Provider: "vertexai",
		Model:    "gemini-2.5-flash",
		Credentials: model.Credential{
			APIKey:  runtimeServiceAccountJSON(t, "project-1"),
			Region:  "us",
			BaseURL: providerServer.URL + "/vertex",
		},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hello"}},
			Stream:   true,
		},
	}, collectTo(&events))
	if err != nil {
		t.Fatalf("invoke Vertex: %v", err)
	}
	if tokenCalls.Load() != 1 {
		t.Fatalf("token exchanges = %d, want 1", tokenCalls.Load())
	}
	mu.Lock()
	path := gotPath
	query := gotQuery
	headers := gotHeaders
	mu.Unlock()
	wantPath := "/vertex/v1beta1/projects/project-1/locations/us/publishers/google/models/gemini-2.5-flash:streamGenerateContent"
	if path != wantPath {
		t.Fatalf("path = %q, want %q", path, wantPath)
	}
	if query != "alt=sse" {
		t.Fatalf("query = %q", query)
	}
	if headers.Get("Authorization") != "Bearer runtime-vertex-token" {
		t.Fatalf("Authorization = %q", headers.Get("Authorization"))
	}
	if len(events) == 0 {
		t.Fatal("Vertex invocation emitted no events")
	}
}

func TestRuntimeGitHubTokenExchangeAuthentication(t *testing.T) {
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var tokenCalls atomic.Int64
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		tokenCalls.Add(1)
		if req.Method != http.MethodGet ||
			req.Header.Get("Authorization") != "Token runtime-github-oauth" {
			t.Errorf("token request = %s %#v", req.Method, req.Header)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      "runtime-copilot-token",
			"expires_at": clock.Add(time.Hour).Unix(),
		})
	}))
	defer tokenServer.Close()

	var (
		mu         sync.Mutex
		gotPath    string
		gotHeaders http.Header
	)
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		gotPath = req.URL.Path
		gotHeaders = req.Header.Clone()
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessStream)
	}))
	defer providerServer.Close()

	registry := newRegistry(t, map[string]string{
		"copilot-test": manifestTOML(
			"copilot-test",
			"openai_chat",
			fmt.Sprintf(
				"default_base_url = %q\nauth_scheme = \"github_token\"\n"+
					"[extra_headers]\n\"Copilot-Integration-Id\" = \"vscode-chat\"",
				providerServer.URL,
			),
		),
	})
	authManager := auth.NewManager(auth.Options{
		HTTPClient:     tokenServer.Client(),
		GitHubTokenURL: tokenServer.URL + "/token",
		Now:            func() time.Time { return clock },
	})
	invoker, err := app.New(app.Options{
		Registry:   registry,
		HTTPClient: providerServer.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Auth:       authManager,
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}

	if err := invoker.Invoke(context.Background(), app.InvokeInput{
		Provider: "copilot-test",
		Model:    "gpt-test",
		Credentials: model.Credential{
			OAuthAccessToken: "runtime-github-oauth",
		},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hello"}},
			Stream:   true,
		},
	}, collectTo(nil)); err != nil {
		t.Fatalf("invoke GitHub token provider: %v", err)
	}
	if tokenCalls.Load() != 1 {
		t.Fatalf("token exchanges = %d, want 1", tokenCalls.Load())
	}
	mu.Lock()
	path := gotPath
	headers := gotHeaders
	mu.Unlock()
	if path != "/chat/completions" {
		t.Fatalf("path = %q", path)
	}
	if headers.Get("Authorization") != "Bearer runtime-copilot-token" ||
		headers.Get("Copilot-Integration-Id") != "vscode-chat" {
		t.Fatalf("provider headers = %#v", headers)
	}
}

func TestRuntimeAuthMissingAndExchangeFailures(t *testing.T) {
	clearRuntimeVertexEnv(t)
	registry := newRegistry(t, map[string]string{
		"sigv4":  manifestTOML("sigv4", "bedrock", `auth_scheme = "aws_sigv4"`),
		"vertex": manifestTOML("vertex", "gemini", `auth_scheme = "google_vertex"`),
		"gh":     manifestTOML("gh", "openai_chat", `auth_scheme = "github_token"`),
	})
	invoker, err := app.New(app.Options{
		Registry: registry,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Errorf("missing credentials must not issue HTTP")
			return nil, io.ErrUnexpectedEOF
		})},
		SSRFClient: allowLoopbackSSRF(t),
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}
	for _, tc := range []struct {
		provider  string
		errorType providers.ErrorType
	}{
		{provider: "sigv4", errorType: providers.ErrorInvalidBedrockCredentials},
		{provider: "vertex", errorType: providers.ErrorInvalidVertexCredentials},
		{provider: "gh", errorType: providers.ErrorInvalidGitHubCopilotToken},
	} {
		err := invoker.Invoke(context.Background(), app.InvokeInput{
			Provider: tc.provider,
			Model:    "m",
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}, collectTo(nil))
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
		if typed.ErrorType != tc.errorType {
			t.Fatalf("%s error type = %q, want %q", tc.provider, typed.ErrorType, tc.errorType)
		}
	}

	oauthSecret := "github-oauth-secret-do-not-leak"
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad token `+oauthSecret+`"}`)
	}))
	defer tokenServer.Close()
	providerCalls := atomic.Int64{}
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer providerServer.Close()
	registry = newRegistry(t, map[string]string{
		"copilot-test": manifestTOML(
			"copilot-test",
			"openai_chat",
			fmt.Sprintf(
				"default_base_url = %q\nauth_scheme = \"github_token\"",
				providerServer.URL,
			),
		),
	})
	authManager := auth.NewManager(auth.Options{
		HTTPClient:     tokenServer.Client(),
		GitHubTokenURL: tokenServer.URL + "/token",
	})
	logBuf := &bytes.Buffer{}
	exporter, tracer := newSpanRecorder(t)
	failureInvoker, err := app.New(app.Options{
		Registry:   registry,
		Auth:       authManager,
		HTTPClient: providerServer.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Tracer:     tracer,
		Logger:     slog.New(slog.NewJSONHandler(logBuf, nil)),
	})
	if err != nil {
		t.Fatalf("new failure invoker: %v", err)
	}
	err = failureInvoker.Invoke(context.Background(), app.InvokeInput{
		Provider:    "copilot-test",
		Model:       "m",
		Credentials: model.Credential{OAuthAccessToken: oauthSecret},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}, collectTo(nil))
	typed := requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
	if typed.ErrorType != providers.ErrorInvalidGitHubCopilotToken ||
		typed.StatusCode != http.StatusUnauthorized {
		t.Fatalf("exchange error = %#v", typed)
	}
	assertTextDoesNotContain(t, "exchange error", typed.Error(), oauthSecret)
	if typed.Err != nil {
		assertTextDoesNotContain(t, "exchange cause", typed.Err.Error(), oauthSecret)
	}
	assertTextDoesNotContain(t, "exchange log", logBuf.String(), oauthSecret)
	for _, span := range exporter.snapshot() {
		assertSpanDoesNotContain(t, span, oauthSecret)
	}
	if providerCalls.Load() != 0 {
		t.Fatalf("provider calls = %d, want 0", providerCalls.Load())
	}
}

func TestRuntimeRedactsExchangedTokenOnProviderError(t *testing.T) {
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	const copilotToken = "copilot-token-that-must-not-leak"
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      copilotToken,
			"expires_at": clock.Add(time.Hour).Unix(),
		})
	}))
	defer tokenServer.Close()
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad `+copilotToken+`","type":"auth"}}`)
	}))
	defer providerServer.Close()

	registry := newRegistry(t, map[string]string{
		"copilot-test": manifestTOML(
			"copilot-test",
			"openai_chat",
			fmt.Sprintf(
				"default_base_url = %q\nauth_scheme = \"github_token\"",
				providerServer.URL,
			),
		),
	})
	authManager := auth.NewManager(auth.Options{
		HTTPClient:     tokenServer.Client(),
		GitHubTokenURL: tokenServer.URL + "/token",
		Now:            func() time.Time { return clock },
	})
	exporter, tracer := newSpanRecorder(t)
	invoker, err := app.New(app.Options{
		Registry:   registry,
		Auth:       authManager,
		HTTPClient: providerServer.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Tracer:     tracer,
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}
	err = invoker.Invoke(context.Background(), app.InvokeInput{
		Provider:    "copilot-test",
		Model:       "m",
		Credentials: model.Credential{OAuthAccessToken: "oauth-token"},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}, collectTo(nil))
	typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
	assertTextDoesNotContain(t, "typed error", typed.Error(), copilotToken)
	assertTextDoesNotContain(t, "typed message", typed.Message, copilotToken)
	assertTextDoesNotContain(t, "typed body", string(typed.Body), copilotToken)
	for _, span := range exporter.snapshot() {
		assertSpanDoesNotContain(t, span, copilotToken)
	}
}

func TestRuntimeVertexExchangeFailureIsTypedAndRedacted(t *testing.T) {
	clearRuntimeVertexEnv(t)
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	const tokenBodySecret = "vertex-token-body-secret-do-not-leak"
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":"`+tokenBodySecret+`"}`)
	}))
	defer tokenServer.Close()

	var providerCalls atomic.Int64
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer providerServer.Close()

	authManager := auth.NewManager(auth.Options{
		HTTPClient:     tokenServer.Client(),
		VertexTokenURL: tokenServer.URL + "/token",
		Now:            func() time.Time { return clock },
	})
	exporter, tracer := newSpanRecorder(t)
	invoker, err := app.New(app.Options{
		HTTPClient: providerServer.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Auth:       authManager,
		Tracer:     tracer,
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}
	err = invoker.Invoke(context.Background(), app.InvokeInput{
		Provider: "vertexai",
		Model:    "gemini-test",
		Credentials: model.Credential{
			APIKey:  runtimeServiceAccountJSON(t, "project-1"),
			BaseURL: providerServer.URL,
		},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}, collectTo(nil))
	typed := requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
	if typed.ErrorType != providers.ErrorInvalidVertexCredentials ||
		typed.StatusCode != http.StatusBadGateway {
		t.Fatalf("exchange error = %#v", typed)
	}
	assertTextDoesNotContain(t, "Vertex error", typed.Error(), tokenBodySecret)
	if typed.Err != nil {
		assertTextDoesNotContain(t, "Vertex cause", typed.Err.Error(), tokenBodySecret)
	}
	for _, span := range exporter.snapshot() {
		assertSpanDoesNotContain(t, span, tokenBodySecret)
	}
	if providerCalls.Load() != 0 {
		t.Fatalf("provider calls = %d, want 0", providerCalls.Load())
	}
}

func TestRuntimeBedrockKeyVaultsMapping(t *testing.T) {
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	secretKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	t.Setenv(crypto.EnvKeyVaultsSecret, secretKey)
	t.Setenv(crypto.EnvKeyVaultsFallbackSecret, "")

	var (
		mu         sync.Mutex
		gotAuth    string
		gotSession string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		gotAuth = req.Header.Get("Authorization")
		gotSession = req.Header.Get("X-Amz-Security-Token")
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
	if err != nil {
		t.Fatalf("gate keeper: %v", err)
	}
	accessKeyID := "AKID" + "VAULT"
	vaults, err := json.Marshal(map[string]string{
		"accessKeyId":     accessKeyID,
		"secretAccessKey": "vault-secret-key",
		"sessionToken":    "vault-session-token",
		"region":          "eu-central-1",
		"baseURL":         server.URL,
	})
	if err != nil {
		t.Fatalf("marshal vaults: %v", err)
	}
	blob, err := gateKeeper.Encrypt(string(vaults))
	if err != nil {
		t.Fatalf("encrypt vaults: %v", err)
	}

	invoker, err := app.New(app.Options{
		HTTPClient: server.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Logger:     discardLogger(),
		Now:        func() time.Time { return clock },
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}
	err = invoker.Invoke(context.Background(), app.InvokeInput{
		Provider:           "bedrock",
		Model:              "anthropic.test",
		EncryptedKeyVaults: &blob,
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hello"}},
			Stream:   true,
		},
	}, collectTo(nil))
	if err != nil {
		t.Fatalf("invoke from key vaults: %v", err)
	}
	mu.Lock()
	authHeader := gotAuth
	session := gotSession
	mu.Unlock()
	if !strings.Contains(
		authHeader,
		"AWS4-HMAC-"+"SHA"+"256 Credential="+accessKeyID+
			"/20260102/eu-central-1/bedrock/aws4_request",
	) {
		t.Fatalf("Authorization = %q", authHeader)
	}
	if session != "vault-session-token" {
		t.Fatalf("X-Amz-Security-Token = %q", session)
	}
}

func TestRuntimeGitHubKeyVaultsMappingUsesCachedBearer(t *testing.T) {
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	secretKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
	t.Setenv(crypto.EnvKeyVaultsSecret, secretKey)
	t.Setenv(crypto.EnvKeyVaultsFallbackSecret, "")

	var tokenCalls atomic.Int64
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		tokenCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer tokenServer.Close()

	var (
		mu      sync.Mutex
		gotAuth string
	)
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		gotAuth = req.Header.Get("Authorization")
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessStream)
	}))
	defer providerServer.Close()

	gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
	if err != nil {
		t.Fatalf("gate keeper: %v", err)
	}
	vaultsJSON := fmt.Sprintf(
		`{"oauthAccessToken":"vault-oauth-token","bearerToken":"vault-cached-bearer","bearerTokenExpiresAt":%d}`,
		clock.Add(10*time.Minute).UnixMilli(),
	)
	blob, err := gateKeeper.Encrypt(vaultsJSON)
	if err != nil {
		t.Fatalf("encrypt vaults: %v", err)
	}

	registry := newRegistry(t, map[string]string{
		"copilot-test": manifestTOML(
			"copilot-test",
			"openai_chat",
			fmt.Sprintf(
				"default_base_url = %q\nauth_scheme = \"github_token\"",
				providerServer.URL,
			),
		),
	})
	authManager := auth.NewManager(auth.Options{
		HTTPClient:     tokenServer.Client(),
		GitHubTokenURL: tokenServer.URL + "/token",
		Now:            func() time.Time { return clock },
	})
	invoker, err := app.New(app.Options{
		Registry:   registry,
		Auth:       authManager,
		HTTPClient: providerServer.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}
	err = invoker.Invoke(context.Background(), app.InvokeInput{
		Provider:           "copilot-test",
		Model:              "m",
		EncryptedKeyVaults: &blob,
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}, collectTo(nil))
	if err != nil {
		t.Fatalf("invoke from key vaults: %v", err)
	}
	if tokenCalls.Load() != 0 {
		t.Fatalf("cached bearer still exchanged token %d times", tokenCalls.Load())
	}
	mu.Lock()
	authHeader := gotAuth
	mu.Unlock()
	if authHeader != "Bearer vault-cached-bearer" {
		t.Fatalf("Authorization = %q", authHeader)
	}
}

func assertTextDoesNotContain(t *testing.T, label, text string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Fatalf("%s leaked secret: %q", label, text)
		}
	}
}

func assertSpanDoesNotContain(t *testing.T, span sdktrace.ReadOnlySpan, secrets ...string) {
	t.Helper()
	assertTextDoesNotContain(t, "span name", span.Name(), secrets...)
	assertTextDoesNotContain(t, "span status", span.Status().Description, secrets...)
	for _, attr := range span.Attributes() {
		assertTextDoesNotContain(
			t,
			"span attribute "+string(attr.Key),
			fmt.Sprint(attr.Value.AsInterface()),
			secrets...,
		)
	}
	for _, event := range span.Events() {
		assertTextDoesNotContain(t, "span event", event.Name, secrets...)
		for _, attr := range event.Attributes {
			assertTextDoesNotContain(
				t,
				"span event attribute "+string(attr.Key),
				fmt.Sprint(attr.Value.AsInterface()),
				secrets...,
			)
		}
	}
}
