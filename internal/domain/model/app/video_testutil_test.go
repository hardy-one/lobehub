package app_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func newVideoRegistry(t *testing.T) *providers.Registry {
	t.Helper()
	return newVideoRegistryAt(t, "https://video-default.example.test")
}

func newVideoRegistryAt(t *testing.T, baseURL string) *providers.Registry {
	t.Helper()
	return newRegistry(t, map[string]string{
		"openai": fmt.Sprintf(`id = "openai"
name = "OpenAI"
protocol = "openai_chat"
default_base_url = %q
auth_scheme = "bearer"
extra_headers = { "X-Provider" = "provider-header" }

[capabilities]
chat = true
video_generation = true
`, baseURL+"/v1"),
		"custom": fmt.Sprintf(`id = "custom"
name = "Custom Video"
protocol = "openai_chat"
default_base_url = %q
auth_scheme = "bearer"
extra_headers = { "X-Provider" = "provider-header" }

[[error_mapping]]
http_status = 418
error_type = "provider_biz_error"

[capabilities]
chat = true
video_generation = true
`, baseURL+"/v1"),
		"header": fmt.Sprintf(`id = "header"
name = "Header Video"
protocol = "openai_chat"
default_base_url = %q
auth_scheme = "header"
auth_header = "x-api-key"
auth_prefix = "Key "
extra_headers = { "X-Provider" = "header-provider" }

[capabilities]
chat = true
video_generation = true
`, baseURL+"/v1"),
		"responses": fmt.Sprintf(`id = "responses"
name = "Responses Video"
protocol = "openai_responses"
default_base_url = %q
auth_scheme = "bearer"

[capabilities]
chat = true
video_generation = true
`, baseURL+"/v1"),
		"novideo": fmt.Sprintf(`id = "novideo"
name = "No Video"
protocol = "openai_chat"
default_base_url = %q
auth_scheme = "bearer"

[capabilities]
chat = true
video_generation = false
`, baseURL+"/v1"),
		"adapter": `id = "adapter"
name = "Dedicated Adapter"
protocol = "adapter"
adapter = "special"
default_base_url = "https://adapter.example.test"
auth_scheme = "none"

[capabilities]
video_generation = true
`,
		"gem": `id = "gem"
name = "Gemini"
protocol = "gemini"
default_base_url = "https://gem.example.test"
auth_scheme = "bearer"

[capabilities]
video_generation = true
`,
	})
}

func newCustomVideoRegistry(t *testing.T, overrideBaseURL string) *providers.Registry {
	t.Helper()
	return newRegistry(t, map[string]string{
		"custom": fmt.Sprintf(`id = "custom"
name = "Custom Video"
protocol = "openai_chat"
default_base_url = "https://default.example.test/v1"
auth_scheme = "bearer"
extra_headers = { "X-Provider" = "provider-header" }

[[error_mapping]]
http_status = 418
error_type = "provider_biz_error"

[model_overrides]
"logical-video" = { base_url = %q, extra_headers = { "X-Model" = "model-header" } }
"video-logical" = { base_url = %q, extra_headers = { "X-Model" = "model-header" } }

[capabilities]
chat = true
video_generation = true
`, overrideBaseURL, overrideBaseURL),
	})
}

func newVideoRuntime(t *testing.T, options app.VideoOptions) *app.VideoRuntime {
	t.Helper()
	if options.Registry == nil {
		options.Registry = newVideoRegistry(t)
	}
	if options.SSRFClient == nil {
		options.SSRFClient = allowLoopbackSSRF(t)
	}
	if options.Logger == nil {
		options.Logger = discardLogger()
	}
	runtime, err := app.NewVideoRuntime(options)
	if err != nil {
		t.Fatalf("new video runtime: %v", err)
	}
	return runtime
}

func baseVideoCreateRequest(provider, modelID, baseURL string) app.CreateVideoRequest {
	return app.CreateVideoRequest{
		Provider:    provider,
		Model:       modelID,
		Params:      app.RuntimeVideoGenParams{Prompt: "a cat surfing"},
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func baseVideoStatusRequest(
	provider string,
	modelID string,
	baseURL string,
	inferenceID string,
) app.QueryVideoStatusRequest {
	return app.QueryVideoStatusRequest{
		Provider:    provider,
		Model:       modelID,
		InferenceID: inferenceID,
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

type capturedVideoRequest struct {
	Method  string
	Path    string
	Headers http.Header
	Body    []byte
}

func newVideoCaptureServer(
	t *testing.T,
	responseBody string,
) (*httptest.Server, <-chan capturedVideoRequest) {
	t.Helper()
	requests := make(chan capturedVideoRequest, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- capturedVideoRequest{
			Method:  r.Method,
			Path:    r.URL.Path,
			Headers: r.Header.Clone(),
			Body:    body,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(server.Close)
	return server, requests
}

func nextVideoRequest(t *testing.T, requests <-chan capturedVideoRequest) capturedVideoRequest {
	t.Helper()
	select {
	case request := <-requests:
		return request
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for captured video request")
		return capturedVideoRequest{}
	}
}

func decodeVideoJSONMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode video request JSON: %v (%s)", err, string(body))
	}
	return decoded
}
