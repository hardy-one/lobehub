package createimagecomfyui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func newValidationHandler(t *testing.T, factory *captureFactory, opts ...func(*Options)) *Handler {
	t.Helper()
	authenticator := &stubAuthenticator{
		fn: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return okAuthOutcome(t, "user-1"), nil
		},
	}
	options := Options{
		Authenticator:    authenticator,
		KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: "keyvault-active-secret"},
		Timeout:          10 * time.Second,
	}
	if factory != nil {
		options.ServiceFactory = factory.factory
	}
	for _, apply := range opts {
		apply(&options)
	}
	handler, err := New(options)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func TestMethodAndPathValidation(t *testing.T) {
	factory := &captureFactory{}
	handler := newValidationHandler(t, factory)

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			rec := doRequest(handler, method, RoutePath, testValidRequestBody, jsonHeaders())
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want 405, body = %s", rec.Code, rec.Body.String())
			}
			if allow := rec.Header().Get("Allow"); allow != http.MethodPost {
				t.Fatalf("Allow = %q, want POST", allow)
			}
		})
	}

	rec := doRequest(handler, http.MethodPost, "/webapi/create-image/other", testValidRequestBody, jsonHeaders())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other path status = %d, want 404", rec.Code)
	}
	if requests, _ := factory.snapshot(); len(requests) != 0 {
		t.Fatalf("service factory called %d times, want 0", len(requests))
	}
}

func TestContentTypeValidation(t *testing.T) {
	handler := newValidationHandler(t, &captureFactory{})

	cases := []struct {
		name        string
		contentType string
		wantStatus  int
	}{
		{name: "missing", contentType: "", wantStatus: http.StatusUnsupportedMediaType},
		{name: "text plain", contentType: "text/plain", wantStatus: http.StatusUnsupportedMediaType},
		{name: "malformed", contentType: "application/json; charset", wantStatus: http.StatusUnsupportedMediaType},
		{name: "json", contentType: "application/json", wantStatus: http.StatusOK},
		{name: "json with charset", contentType: "application/json; charset=utf-8", wantStatus: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, RoutePath, strings.NewReader(testValidRequestBody))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusUnsupportedMediaType {
				payload := decodeMap(t, rec)
				if message, _ := payload["error"].(string); message == "" {
					t.Fatalf("missing error message: %s", rec.Body.String())
				}
			}
		})
	}
}

func TestRequestBodyLimit(t *testing.T) {
	factory := &captureFactory{}
	handler := newValidationHandler(t, factory, func(options *Options) {
		options.MaxRequestBodyBytes = 64
	})

	oversized := `{"model":"flux-dev","params":{"prompt":"` + strings.Repeat("a", 200) + `"}}`
	rec := doRequest(handler, http.MethodPost, RoutePath, oversized, jsonHeaders())
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413, body = %s", rec.Code, rec.Body.String())
	}
	if requests, _ := factory.snapshot(); len(requests) != 0 {
		t.Fatalf("service factory called %d times, want 0", len(requests))
	}
	if strings.Contains(rec.Body.String(), "aaaaaaaa") {
		t.Fatalf("response echoed request body: %s", rec.Body.String())
	}
}

func TestRequestBodyValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "empty", body: ""},
		{name: "malformed", body: `{"model":`},
		{name: "array", body: `[]`},
		{name: "null", body: `null`},
		{name: "string", body: `"x"`},
		{name: "trailing garbage", body: `{"model":"flux-dev","params":{"prompt":"x"}} trailing`},
		{name: "missing model", body: `{"params":{"prompt":"x"}}`},
		{name: "empty model", body: `{"model":"   ","params":{"prompt":"x"}}`},
		{name: "non string model", body: `{"model":42,"params":{"prompt":"x"}}`},
		{name: "missing params", body: `{"model":"flux-dev"}`},
		{name: "null params", body: `{"model":"flux-dev","params":null}`},
		{name: "array params", body: `{"model":"flux-dev","params":[]}`},
		{name: "missing prompt", body: `{"model":"flux-dev","params":{}}`},
		{name: "null prompt", body: `{"model":"flux-dev","params":{"prompt":null}}`},
		{name: "non string prompt", body: `{"model":"flux-dev","params":{"prompt":12}}`},
		{name: "bad width", body: `{"model":"flux-dev","params":{"prompt":"x","width":"512"}}`},
		{name: "fractional steps", body: `{"model":"flux-dev","params":{"prompt":"x","steps":1.5}}`},
		{name: "bad imageUrls", body: `{"model":"flux-dev","params":{"prompt":"x","imageUrls":"http://a"}}`},
		{name: "strings in imageUrls", body: `{"model":"flux-dev","params":{"prompt":"x","imageUrls":[1,2]}}`},
		{name: "options string", body: `{"model":"flux-dev","params":{"prompt":"x"},"options":"bad"}`},
		{name: "options apiKey number", body: `{"model":"flux-dev","params":{"prompt":"x"},"options":{"apiKey":123}}`},
		{name: "options customHeaders array", body: `{"model":"flux-dev","params":{"prompt":"x"},"options":{"customHeaders":[]}}`},
		{name: "options customHeaders value number", body: `{"model":"flux-dev","params":{"prompt":"x"},"options":{"customHeaders":{"X-Test":1}}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			factory := &captureFactory{}
			handler := newValidationHandler(t, factory)
			rec := doRequest(handler, http.MethodPost, RoutePath, tc.body, jsonHeaders())
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body = %s", rec.Code, rec.Body.String())
			}
			errorType, provider, errorInfo := agentErrorFields(t, decodeMap(t, rec))
			if errorType != "InvalidComfyUIArgs" || provider != "comfyui" {
				t.Fatalf("errorType=%q provider=%q, body=%s", errorType, provider, rec.Body.String())
			}
			if message, _ := errorInfo["message"].(string); message == "" {
				t.Fatalf("missing error message: %s", rec.Body.String())
			}
			if requests, _ := factory.snapshot(); len(requests) != 0 {
				t.Fatalf("service factory called %d times, want 0", len(requests))
			}
		})
	}
}

func TestOptionsMapping(t *testing.T) {
	factory := &captureFactory{}
	handler := newValidationHandler(t, factory)
	body := `{
		"model": "flux-dev",
		"params": {"prompt": "a cat"},
		"options": {
			"baseURL": "http://127.0.0.1:8188",
			"authType": "basic",
			"apiKey": "api-key-value",
			"username": "lobe-user",
			"password": "basic-password-value",
			"customHeaders": {"X-Custom": "custom-value"},
			"unknownOption": "ignored"
		},
		"unknownTopLevel": {"ignored": true}
	}`
	rec := doRequest(handler, http.MethodPost, RoutePath, body, jsonHeaders())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	requests, _ := factory.snapshot()
	if len(requests) != 1 {
		t.Fatalf("factory requests = %d, want 1", len(requests))
	}
	auth := requests[0].Auth
	if auth.BaseURL != "http://127.0.0.1:8188" {
		t.Fatalf("baseURL = %q", auth.BaseURL)
	}
	if auth.AuthType != "basic" {
		t.Fatalf("authType = %q", auth.AuthType)
	}
	if auth.APIKey != "api-key-value" {
		t.Fatalf("apiKey = %q", auth.APIKey)
	}
	if auth.Username != "lobe-user" {
		t.Fatalf("username = %q", auth.Username)
	}
	if auth.Password != "basic-password-value" {
		t.Fatalf("password = %q", auth.Password)
	}
	if got := auth.CustomHeaders["X-Custom"]; got != "custom-value" {
		t.Fatalf("customHeaders[X-Custom] = %q", got)
	}
	if len(auth.CustomHeaders) != 1 {
		t.Fatalf("customHeaders = %#v", auth.CustomHeaders)
	}
}

func TestParamsMapping(t *testing.T) {
	factory := &captureFactory{}
	handler := newValidationHandler(t, factory)
	body := `{
		"model": "flux-dev",
		"params": {
			"prompt": "a red fox",
			"negativePrompt": "blurry",
			"model": "flux-dev",
			"cfg": 3.5,
			"cfgScale": 4.5,
			"steps": 12,
			"width": 320,
			"height": 200,
			"seed": 12345,
			"imageUrl": "http://example.test/ref.png",
			"imageUrls": ["http://example.test/ref1.png", "http://example.test/ref2.png"],
			"inputImage": "legacy.png",
			"strength": 0.65,
			"denoise": 0.55,
			"samplerName": "euler",
			"scheduler": "simple",
			"aspectRatio": "16:9",
			"unknownParam": {"ignored": true}
		}
	}`
	rec := doRequest(handler, http.MethodPost, RoutePath, body, jsonHeaders())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	requests, _ := factory.snapshot()
	if len(requests) != 1 {
		t.Fatalf("factory requests = %d, want 1", len(requests))
	}
	params := requests[0].Params
	if params.Prompt != "a red fox" || params.NegativePrompt != "blurry" || params.Model != "flux-dev" {
		t.Fatalf("string params = %+v", params)
	}
	if params.CFG == nil || *params.CFG != 3.5 {
		t.Fatalf("cfg = %v", params.CFG)
	}
	if params.CFGScale == nil || *params.CFGScale != 4.5 {
		t.Fatalf("cfgScale = %v", params.CFGScale)
	}
	if params.Steps == nil || *params.Steps != 12 {
		t.Fatalf("steps = %v", params.Steps)
	}
	if params.Width == nil || *params.Width != 320 {
		t.Fatalf("width = %v", params.Width)
	}
	if params.Height == nil || *params.Height != 200 {
		t.Fatalf("height = %v", params.Height)
	}
	if params.Seed == nil || *params.Seed != 12345 {
		t.Fatalf("seed = %v", params.Seed)
	}
	if params.ImageURL != "http://example.test/ref.png" {
		t.Fatalf("imageUrl = %q", params.ImageURL)
	}
	if len(params.ImageURLs) != 2 || params.ImageURLs[0] != "http://example.test/ref1.png" {
		t.Fatalf("imageUrls = %v", params.ImageURLs)
	}
	if params.InputImage != "legacy.png" {
		t.Fatalf("inputImage = %q", params.InputImage)
	}
	if params.Strength == nil || *params.Strength != 0.65 || params.Denoise == nil || *params.Denoise != 0.55 {
		t.Fatalf("strength/denoise = %v/%v", params.Strength, params.Denoise)
	}
	if params.SamplerName != "euler" || params.Scheduler != "simple" || params.AspectRatio != "16:9" {
		t.Fatalf("sampler/scheduler/aspectRatio = %q/%q/%q", params.SamplerName, params.Scheduler, params.AspectRatio)
	}
}

func TestNullOptionalParamsAreOmitted(t *testing.T) {
	factory := &captureFactory{}
	handler := newValidationHandler(t, factory)
	body := `{
		"model": "flux-dev",
		"params": {"prompt": "x", "seed": null, "width": null, "imageUrl": null, "imageUrls": null},
		"options": null
	}`
	rec := doRequest(handler, http.MethodPost, RoutePath, body, jsonHeaders())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	requests, _ := factory.snapshot()
	params := requests[0].Params
	if params.Seed != nil || params.Width != nil || params.ImageURL != "" || params.ImageURLs != nil {
		t.Fatalf("null optional params were mapped: %+v", params)
	}
	if requests[0].Auth.AuthType != "" || requests[0].Auth.BaseURL != "" {
		t.Fatalf("null options were mapped: %+v", requests[0].Auth)
	}
}

func TestJSONShapeOfSuccessResponse(t *testing.T) {
	factory := &captureFactory{service: &stubImageService{
		fn: func(_ context.Context, _ comfyui.CreateImagePayload) (*comfyui.CreateImageResponse, error) {
			return &comfyui.CreateImageResponse{
				ImageURL: "http://127.0.0.1:8188/view?filename=out.png",
				Width:    320,
				Height:   200,
				PromptID: "prompt-1",
			}, nil
		},
	}}
	handler := newValidationHandler(t, factory)
	rec := doRequest(handler, http.MethodPost, RoutePath, testValidRequestBody, jsonHeaders())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload["imageUrl"] != "http://127.0.0.1:8188/view?filename=out.png" {
		t.Fatalf("imageUrl = %v", payload["imageUrl"])
	}
	if payload["width"] != float64(320) || payload["height"] != float64(200) {
		t.Fatalf("width/height = %v/%v", payload["width"], payload["height"])
	}
}
