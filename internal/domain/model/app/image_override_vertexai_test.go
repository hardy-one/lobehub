package app_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

var (
	vertexTestKeyOnce sync.Once
	vertexTestKey     *rsa.PrivateKey
	vertexTestKeyErr  error
)

func loadVertexTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	vertexTestKeyOnce.Do(func() {
		vertexTestKey, vertexTestKeyErr = rsa.GenerateKey(rand.Reader, 2048)
	})
	if vertexTestKeyErr != nil {
		t.Fatalf("generate rsa key: %v", vertexTestKeyErr)
	}
	return vertexTestKey
}

func vertexServiceAccountJSON(t *testing.T, project string) string {
	t.Helper()
	key := loadVertexTestKey(t)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}
	pemText := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	payload, err := json.Marshal(map[string]string{
		"type":         "service_account",
		"client_email": "vertex-test@example.iam.gserviceaccount.com",
		"private_key":  string(pemText),
		"project_id":   project,
	})
	if err != nil {
		t.Fatalf("marshal service account: %v", err)
	}
	return string(payload)
}

type vertexTokenMock struct {
	mu         sync.Mutex
	calls      atomic.Int64
	lastForm   url.Values
	lastHeader http.Header
	status     atomic.Int64
	body       atomic.Value
	expected   struct {
		email string
		scope string
		aud   string
	}
}

func newVertexTokenServer(t *testing.T, key *rsa.PrivateKey, mock *vertexTokenMock) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/token" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		mock.mu.Lock()
		mock.calls.Add(1)
		mock.lastForm = form
		mock.lastHeader = r.Header.Clone()
		expected := mock.expected
		mock.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if status := mock.status.Load(); status != 0 && status != http.StatusOK {
			w.WriteHeader(int(status))
			text := mock.body.Load()
			if text == nil {
				_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
			} else {
				_, _ = io.WriteString(w, text.(string))
			}
			return
		}
		if form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
			t.Errorf("grant_type = %q", form.Get("grant_type"))
		}
		parts := strings.Split(form.Get("assertion"), ".")
		if len(parts) != 3 {
			t.Errorf("assertion parts = %d", len(parts))
			_, _ = io.WriteString(w, `{}`)
			return
		}
		headerJSON, _ := base64.RawURLEncoding.DecodeString(parts[0])
		claimsJSON, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var header map[string]any
		var claims map[string]any
		_ = json.Unmarshal(headerJSON, &header)
		_ = json.Unmarshal(claimsJSON, &claims)
		if header["alg"] != "RS256" || header["typ"] != "JWT" {
			t.Errorf("jwt header = %#v", header)
		}
		if claims["iss"] != expected.email || claims["scope"] != expected.scope ||
			claims["aud"] != expected.aud {
			t.Errorf("jwt claims = %#v", claims)
		}
		signature, _ := base64.RawURLEncoding.DecodeString(parts[2])
		digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
			t.Errorf("jwt signature invalid: %v", err)
		}
		if mock.body.Load() != nil {
			_, _ = io.WriteString(w, mock.body.Load().(string))
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"vertex-access-token","expires_in":3600,"token_type":"Bearer"}`)
	}))
	return server
}

func TestVertexAIServiceAccountTokenExchangeAndChatImage(t *testing.T) {
	key := loadVertexTestKey(t)
	tokenMock := &vertexTokenMock{}
	tokenServer := newVertexTokenServer(t, key, tokenMock)
	defer tokenServer.Close()
	tokenMock.mu.Lock()
	tokenMock.expected.email = "vertex-test@example.iam.gserviceaccount.com"
	tokenMock.expected.scope = "https://www.googleapis.com/auth/cloud-platform"
	tokenMock.expected.aud = tokenServer.URL + "/token"
	tokenMock.mu.Unlock()

	var (
		apiMu       sync.Mutex
		apiRequests []overrideHTTPCapture
		apiBody     atomic.Value
		apiStatus   atomic.Int64
	)
	apiBody.Store(`{"candidates":[{"content":{"parts":[
		{"inlineData":{"data":"ZHJhZnQ=","mimeType":"image/png"},"thought":true},
		{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}
	]},"finishReason":"STOP"}],"usageMetadata":{
		"promptTokenCount":100,
		"candidatesTokenCount":200,
		"candidatesTokensDetails":[{"modality":"TEXT","tokenCount":50},{"modality":"IMAGE","tokenCount":150}],
		"promptTokensDetails":[{"modality":"TEXT","tokenCount":100}],
		"totalTokenCount":300
	}}`)
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiMu.Lock()
		apiRequests = append(apiRequests, captureOverrideHTTP(r))
		body := apiBody.Load().(string)
		status := apiStatus.Load()
		apiMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if status != 0 {
			w.WriteHeader(int(status))
		}
		_, _ = io.WriteString(w, body)
	}))
	defer apiServer.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{VertexTokenURL: tokenServer.URL + "/token"})
	account := vertexServiceAccountJSON(t, "project-1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := app.CreateImageRequest{
		Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
		Credentials: model.Credential{APIKey: account, BaseURL: apiServer.URL + "/vertex"},
		Params: app.ImageParams{
			Prompt: "A cat", AspectRatio: stringPtr("16:9"),
			Resolution: stringPtr("2K"), ThinkingLevel: stringPtr("high"),
		},
	}
	result, err := generator.CreateImage(ctx, req)
	if err != nil {
		t.Fatalf("vertex chat image: %v", err)
	}
	if result.ImageURL != "data:image/png;base64,ZmluYWw=" {
		t.Fatalf("imageUrl = %q", result.ImageURL)
	}
	if result.ModelUsage == nil || *result.ModelUsage.InputTextTokens != 100 ||
		*result.ModelUsage.OutputImageTokens != 150 || *result.ModelUsage.OutputTextTokens != 50 ||
		*result.ModelUsage.TotalTokens != 300 {
		t.Fatalf("usage = %+v", result.ModelUsage)
	}
	if tokenMock.calls.Load() != 1 {
		t.Fatalf("token calls = %d", tokenMock.calls.Load())
	}
	tokenMock.mu.Lock()
	if tokenMock.lastHeader.Get("Content-Type") != "application/x-www-form-urlencoded" ||
		tokenMock.lastHeader.Get("Accept") != "application/json" {
		t.Fatalf("token headers = %#v", tokenMock.lastHeader)
	}
	tokenMock.mu.Unlock()

	apiMu.Lock()
	if len(apiRequests) != 1 {
		t.Fatalf("api requests = %d", len(apiRequests))
	}
	first := apiRequests[0]
	apiMu.Unlock()
	if first.method != http.MethodPost ||
		first.path != "/vertex/v1beta1/projects/project-1/locations/global/publishers/google/models/gemini-2.5-flash-image:generateContent" {
		t.Fatalf("api request = %s %s", first.method, first.path)
	}
	if first.headers.Get("Authorization") != "Bearer vertex-access-token" ||
		first.headers.Get("x-goog-api-key") != "" ||
		first.headers.Get("User-Agent") != "lobehub/2.3.9" ||
		first.headers.Get("Content-Type") != "application/json" {
		t.Fatalf("api headers = %#v", first.headers)
	}
	body := overrideJSONMap(t, first.body)
	message := body["contents"].([]any)[0].(map[string]any)
	if message["role"] != "user" {
		t.Fatalf("message = %#v", message)
	}
	generation := body["generationConfig"].(map[string]any)
	imageConfig := generation["imageConfig"].(map[string]any)
	if imageConfig["aspectRatio"] != "16:9" || imageConfig["imageSize"] != "2K" {
		t.Fatalf("imageConfig = %#v", imageConfig)
	}
	if _, exists := imageConfig["imageOutputOptions"]; exists {
		t.Fatalf("non-layer vertex request must not set imageOutputOptions: %#v", imageConfig)
	}
	if generation["thinkingConfig"].(map[string]any)["thinkingLevel"] != "high" {
		t.Fatalf("thinkingConfig = %#v", generation["thinkingConfig"])
	}

	// Token cache: a second request reuses the access token.
	apiBody.Store(`{"candidates":[{"content":{"parts":[
		{"inlineData":{"data":"ZHJhZnQ=","mimeType":"image/png"},"thought":true}
	]}}]}`)
	fallback, err := generator.CreateImage(ctx, req)
	if err != nil {
		t.Fatalf("vertex thought fallback: %v", err)
	}
	if fallback.ImageURL != "data:image/png;base64,ZHJhZnQ=" {
		t.Fatalf("fallback imageUrl = %q", fallback.ImageURL)
	}
	if tokenMock.calls.Load() != 1 {
		t.Fatalf("token cache missed, calls = %d", tokenMock.calls.Load())
	}

	// Layer decomposition on Vertex asks for a PNG background and skips drafts.
	apiBody.Store(`{"candidates":[{"content":{"parts":[
		{"inlineData":{"data":"ZHJhZnQ=","mimeType":"image/png"},"thought":true},
		{"inlineData":{"data":"YmFja2dyb3VuZA==","mimeType":"image/jpeg"}},
		{"inlineData":{"data":"Zm9yZWdyb3VuZA==","mimeType":"image/png"}}
	]}}]}`)
	layerReq := app.CreateImageRequest{
		Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
		Credentials: model.Credential{APIKey: account, BaseURL: apiServer.URL + "/vertex"},
		Params: app.ImageParams{
			Prompt:    "split",
			ImageURLs: []string{testPNGDataURI()},
			ImageTask: stringPtr("layers"),
		},
	}
	layered, err := generator.CreateImage(ctx, layerReq)
	if err != nil {
		t.Fatalf("vertex layers: %v", err)
	}
	if len(layered.Layers) != 2 ||
		layered.Layers[0].ImageURL != "data:image/jpeg;base64,YmFja2dyb3VuZA==" ||
		layered.Layers[1].ImageURL != "data:image/png;base64,Zm9yZWdyb3VuZA==" ||
		layered.ImageURL != layered.Layers[0].ImageURL {
		t.Fatalf("layers = %+v", layered)
	}
	apiMu.Lock()
	layerCapture := apiRequests[len(apiRequests)-1]
	apiMu.Unlock()
	layerBody := overrideJSONMap(t, layerCapture.body)
	layerConfig := layerBody["generationConfig"].(map[string]any)["imageConfig"].(map[string]any)
	outputOptions := layerConfig["imageOutputOptions"].(map[string]any)
	if outputOptions["mimeType"] != "image/png" {
		t.Fatalf("imageOutputOptions = %#v", outputOptions)
	}
	parts := layerBody["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	if len(parts) != 2 {
		t.Fatalf("parts = %#v", parts)
	}
	inline := parts[1].(map[string]any)["inlineData"].(map[string]any)
	if inline["mimeType"] != "image/png" || inline["data"] != testPNGBase64 {
		t.Fatalf("inline reference = %#v", inline)
	}
}

func TestVertexAIImageEndpointsRegionsProjectsAndAuthModes(t *testing.T) {
	account := vertexServiceAccountJSON(t, "cred-project")

	t.Run("default hosts derive from location and project", func(t *testing.T) {
		cases := []struct {
			name        string
			region      string
			project     string
			wantHost    string
			wantProject string
			wantRegion  string
		}{
			{"global", "", "", "aiplatform.googleapis.com", "cred-project", "global"},
			{"us multi region", "us", "", "aiplatform.us.rep.googleapis.com", "cred-project", "us"},
			{"eu multi region", "eu", "", "aiplatform.eu.rep.googleapis.com", "cred-project", "eu"},
			{"regional", "europe-west4", "", "europe-west4-aiplatform.googleapis.com", "cred-project", "europe-west4"},
			{"project override", "us-central1", "override-project", "us-central1-aiplatform.googleapis.com", "override-project", "us-central1"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var captured *http.Request
				client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
					captured = req.Clone(req.Context())
					return memoryResponse(
						http.StatusOK,
						"application/json",
						`{"candidates":[{"content":{"parts":[{"inlineData":{"data":"eA==","mimeType":"image/png"}}]}}]}`,
					), nil
				})
				generator := newEmbeddedImageGenerator(t, app.ImageOptions{
					SSRFClient: publicHostSSRF(t),
					HTTPClient: client,
				})
				req := app.CreateImageRequest{
					Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
					Credentials: model.Credential{
						APIKey: account, AccessToken: "direct-token",
						Project: tc.project, Region: tc.region,
					},
					Params: app.ImageParams{Prompt: "p"},
				}
				if _, err := generator.CreateImage(context.Background(), req); err != nil {
					t.Fatalf("vertex endpoint: %v", err)
				}
				wantPath := "/v1beta1/projects/" + tc.wantProject + "/locations/" +
					tc.wantRegion + "/publishers/google/models/gemini-2.5-flash-image:generateContent"
				if captured.URL.Host != tc.wantHost || captured.URL.Path != wantPath {
					t.Fatalf("url = %s, want host %s path %s", captured.URL.String(), tc.wantHost, wantPath)
				}
				if captured.Header.Get("Authorization") != "Bearer direct-token" ||
					captured.Header.Get("x-goog-api-key") != "" {
					t.Fatalf("headers = %#v", captured.Header)
				}
			})
		}
	})

	t.Run("plain api key uses express host and x-goog-api-key", func(t *testing.T) {
		var calls atomic.Int64
		var captured *http.Request
		client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			captured = req.Clone(req.Context())
			return memoryResponse(
				http.StatusOK,
				"application/json",
				`{"candidates":[{"content":{"parts":[{"inlineData":{"data":"eA==","mimeType":"image/png"}}]}}]}`,
			), nil
		})
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			SSRFClient:     publicHostSSRF(t),
			HTTPClient:     client,
			VertexTokenURL: "http://127.0.0.1:1/token",
		})
		req := app.CreateImageRequest{
			Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
			Credentials: model.Credential{APIKey: "vertex-express-key"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("vertex express: %v", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("calls = %d (token exchange should not run)", calls.Load())
		}
		if captured.URL.Host != "aiplatform.googleapis.com" ||
			captured.URL.Path != "/v1beta1/publishers/google/models/gemini-2.5-flash-image:generateContent" {
			t.Fatalf("url = %s", captured.URL.String())
		}
		if captured.Header.Get("x-goog-api-key") != "vertex-express-key" ||
			captured.Header.Get("Authorization") != "" {
			t.Fatalf("headers = %#v", captured.Header)
		}

		projectReq := req
		projectReq.Credentials.Project = "explicit-project"
		projectReq.Credentials.Region = "us-central1"
		if _, err := generator.CreateImage(context.Background(), projectReq); err != nil {
			t.Fatalf("vertex express project: %v", err)
		}
		if captured.URL.Host != "us-central1-aiplatform.googleapis.com" ||
			captured.URL.Path != "/v1beta1/projects/explicit-project/locations/us-central1/publishers/google/models/gemini-2.5-flash-image:generateContent" {
			t.Fatalf("project url = %s", captured.URL.String())
		}
	})

	t.Run("imagen predict body response and token bypass", func(t *testing.T) {
		var apiBody atomic.Value
		apiBody.Store(`{"predictions":[{"bytesBase64Encoded":"aW1hZ2U=","mimeType":"image/png"}]}`)
		var captured overrideHTTPCapture
		apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, apiBody.Load().(string))
		}))
		defer apiServer.Close()
		tokenCalls := atomic.Int64{}
		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenCalls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer tokenServer.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{VertexTokenURL: tokenServer.URL})
		req := app.CreateImageRequest{
			Provider: "vertexai", Model: "imagen-4.0-generate-001",
			Credentials: model.Credential{
				APIKey: account, BaseURL: apiServer.URL + "/vertex",
				AccessToken: "explicit-access-token",
			},
			Params: app.ImageParams{Prompt: "A landscape", AspectRatio: stringPtr("16:9")},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("vertex imagen: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,aW1hZ2U=" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if captured.path != "/vertex/v1beta1/projects/cred-project/locations/global/publishers/google/models/imagen-4.0-generate-001:predict" {
			t.Fatalf("path = %q", captured.path)
		}
		if captured.headers.Get("Authorization") != "Bearer explicit-access-token" {
			t.Fatalf("auth = %#v", captured.headers)
		}
		if tokenCalls.Load() != 0 {
			t.Fatalf("explicit access token must bypass token exchange")
		}
		body := overrideJSONMap(t, captured.body)
		instances := body["instances"].([]any)
		if instances[0].(map[string]any)["prompt"] != "A landscape" {
			t.Fatalf("instances = %#v", instances)
		}
		parameters := body["parameters"].(map[string]any)
		if overrideNumber(t, parameters["sampleCount"]) != 1 || parameters["aspectRatio"] != "16:9" {
			t.Fatalf("parameters = %#v", parameters)
		}

		apiBody.Store(`{"predictions":[{"image":{"imageBytes":"ZmFsbGJhY2s="}}]}`)
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("vertex imagen fallback: %v", err)
		}
	})

	t.Run("google same layer request does not set imageOutputOptions", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"eA==","mimeType":"image/png"}}]}}]}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		req.Params = app.ImageParams{
			Prompt: "split", ImageURLs: []string{testPNGDataURI()},
			ImageTask: stringPtr("layers"), AspectRatio: stringPtr("1:1"),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("google layers: %v", err)
		}
		config := overrideJSONMap(t, captured.body)["generationConfig"].(map[string]any)["imageConfig"].(map[string]any)
		if _, exists := config["imageOutputOptions"]; exists {
			t.Fatalf("google must not set imageOutputOptions: %#v", config)
		}
	})
}

func TestVertexAICredentialsAndResponses(t *testing.T) {
	key := loadVertexTestKey(t)
	account := vertexServiceAccountJSON(t, "project-1")

	t.Run("invalid credentials shapes", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cases := []struct {
			name       string
			credential model.Credential
			message    string
		}{
			{
				name: "not a service account",
				credential: model.Credential{
					APIKey:  `{"type":"external_account"}`,
					BaseURL: "http://127.0.0.1:9",
				},
				message: "Expected VertexAI service account credentials",
			},
			{
				name: "invalid region",
				credential: model.Credential{
					APIKey: account, BaseURL: "http://127.0.0.1:9", Region: "bad region!",
				},
				message: "Invalid VertexAI region",
			},
			{
				name: "invalid private key",
				credential: model.Credential{
					APIKey:  strings.Replace(account, "PRIVATE KEY", "BROKEN", 1),
					BaseURL: "http://127.0.0.1:9",
				},
				message: "Invalid VertexAI service account credentials",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := app.CreateImageRequest{
					Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
					Credentials: tc.credential,
					Params:      app.ImageParams{Prompt: "p"},
				}
				_, err := generator.CreateImage(ctx, req)
				typed := requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
				if typed.ErrorType != "invalid_vertex_credentials" ||
					!strings.Contains(typed.Message, tc.message) {
					t.Fatalf("error = %+v", typed)
				}
			})
		}
	})

	t.Run("token endpoint failure maps credentials invalid", func(t *testing.T) {
		tokenMock := &vertexTokenMock{}
		tokenMock.status.Store(http.StatusInternalServerError)
		tokenMock.body.Store(`{"error":"invalid_grant"}`)
		tokenServer := newVertexTokenServer(t, key, tokenMock)
		defer tokenServer.Close()
		apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Fatalf("api should not be called after token failure")
		}))
		defer apiServer.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{VertexTokenURL: tokenServer.URL + "/token"})
		req := app.CreateImageRequest{
			Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
			Credentials: model.Credential{APIKey: account, BaseURL: apiServer.URL},
			Params:      app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
		if typed.ErrorType != "invalid_vertex_credentials" || typed.StatusCode != http.StatusInternalServerError {
			t.Fatalf("error = %+v", typed)
		}
		assertNoSecret(t, "body", string(typed.Body))
	})

	t.Run("missing api key", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
			Credentials: model.Credential{BaseURL: "http://127.0.0.1:9"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
		if typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("vertex HTTP errors and content policy responses", func(t *testing.T) {
		var status atomic.Int64
		var body atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if code := status.Load(); code != 0 && code != http.StatusOK {
				w.WriteHeader(int(code))
			}
			_, _ = io.WriteString(w, body.Load().(string))
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
			Credentials: model.Credential{APIKey: "vertex-key", BaseURL: server.URL},
			Params:      app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		body.Store(`{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`)
		status.Store(http.StatusBadRequest)
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusBadRequest || typed.ErrorType != "invalid_api_key" {
			t.Fatalf("400 error = %+v", typed)
		}

		body.Store(`{"error":{"code":400,"message":"User location is not supported for the API use.","status":"FAILED_PRECONDITION"}}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != "location_not_supported" {
			t.Fatalf("location error = %+v", typed)
		}

		status.Store(http.StatusOK)
		body.Store(`{"candidates":[{"finishReason":"SAFETY"}]}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_content_policy_violation" ||
			typed.ProviderReason != "SAFETY" ||
			typed.ReasonCode != "google_image_content_policy_violation" {
			t.Fatalf("content policy error = %+v", typed)
		}

		body.Store(`{"candidates":[{"content":{"parts":[{"text":"1"}]}}]}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_content_policy_violation" ||
			typed.ProviderReason != "TEXT_POLICY_REFUSAL" {
			t.Fatalf("text policy error = %+v", typed)
		}

		body.Store(`{"candidates":[{"content":{"parts":[{"text":"I cannot help with that"}]}}]}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_no_image_generated" ||
			typed.ReasonCode != "google_image_text_only_response" ||
			typed.Message != "I cannot help with that" {
			t.Fatalf("text only error = %+v", typed)
		}

		body.Store(`{"candidates":[]}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_no_image_generated" || typed.Message != "No image generated" {
			t.Fatalf("no candidate error = %+v", typed)
		}

		body.Store(`not-json`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_biz_error" || typed.Message != "Google returned an invalid image response" {
			t.Fatalf("malformed response error = %+v", typed)
		}

		body.Store(`{"candidates":[]}`)
		badModel := req
		badModel.Model = "gemini-2.5-flash-image/../bad:image"
		_, err = generator.CreateImage(ctx, badModel)
		typed = requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if typed.ErrorType != "provider_biz_error" || !strings.Contains(typed.Message, "invalid model") {
			t.Fatalf("invalid model error = %+v", typed)
		}
	})

	t.Run("cancel, timeout, SSRF and response limit", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
			Credentials: model.Credential{APIKey: "vertex-key", BaseURL: "http://127.0.0.1:9"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", typed)
		}

		blocking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(300 * time.Millisecond):
			}
		}))
		defer blocking.Close()
		timeoutReq := req
		timeoutReq.Credentials.BaseURL = blocking.URL
		timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer timeoutCancel()
		_, err = generator.CreateImage(timeoutCtx, timeoutReq)
		typed = requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.DeadlineExceeded) {
			t.Fatalf("expected deadline: %v", typed)
		}

		ssrfGen := newEmbeddedImageGenerator(t, app.ImageOptions{SSRFClient: mustDefaultSSRFClient(t)})
		ssrfReq := req
		ssrfReq.Credentials.BaseURL = blocking.URL
		_, err = ssrfGen.CreateImage(context.Background(), ssrfReq)
		requireErrorKind(t, err, app.ErrorKindSSRFBlocked)

		large := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, strings.Repeat("x", 128))
		}))
		defer large.Close()
		limitGen := newEmbeddedImageGenerator(t, app.ImageOptions{MaxResponseBytes: 8})
		limitReq := req
		limitReq.Credentials.BaseURL = large.URL
		_, err = limitGen.CreateImage(context.Background(), limitReq)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if !strings.Contains(typed.Message, "exceeds limit") {
			t.Fatalf("limit error = %+v", typed)
		}
	})
}

func TestVertexAIImageModelMapping(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"eA==","mimeType":"image/png"}}]}}]}`)
	}))
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{
		ModelIDMapping: map[string]string{
			"custom-image:image": "gemini-2.5-flash-image:image",
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := app.CreateImageRequest{
		Provider: "vertexai", Model: "custom-image:image",
		Credentials: model.Credential{APIKey: "vertex-express-key", BaseURL: server.URL},
		Params:      app.ImageParams{Prompt: "p"},
	}
	if _, err := generator.CreateImage(ctx, req); err != nil {
		t.Fatalf("vertex mapped: %v", err)
	}
	if captured.path != "/v1beta1/publishers/google/models/gemini-2.5-flash-image:generateContent" {
		t.Fatalf("mapped path = %q", captured.path)
	}
	req.RequestModel = "gemini-3-pro-image-preview:image"
	if _, err := generator.CreateImage(ctx, req); err != nil {
		t.Fatalf("vertex request model: %v", err)
	}
	if captured.path != "/v1beta1/publishers/google/models/gemini-3-pro-image-preview:generateContent" {
		t.Fatalf("request model path = %q", captured.path)
	}
}
