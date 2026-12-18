package protocol_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

func newErrorResponse(status int, body string, header http.Header) *http.Response {
	if header == nil {
		header = make(http.Header)
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     header,
	}
}

func TestDecodeHTTPErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		category   protocol.ErrorCategory
		code       string
		errType    string
		message    string
		param      string
		requestID  string
		expectBody bool
	}{
		{
			name:       "context length",
			status:     http.StatusBadRequest,
			body:       `{"error":{"message":"maximum context length exceeded","type":"invalid_request_error","param":"messages","code":"context_length_exceeded"}}`,
			category:   protocol.ErrorCategoryContextLength,
			code:       "context_length_exceeded",
			errType:    "invalid_request_error",
			message:    "maximum context length exceeded",
			param:      "messages",
			expectBody: true,
		},
		{
			name:       "authentication",
			status:     http.StatusUnauthorized,
			body:       `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error","code":"invalid_api_key"}}`,
			category:   protocol.ErrorCategoryAuthentication,
			code:       "invalid_api_key",
			errType:    "invalid_request_error",
			message:    "Incorrect API key provided",
			requestID:  "req-auth",
			expectBody: true,
		},
		{
			name:       "request too large",
			status:     http.StatusRequestEntityTooLarge,
			body:       `{"error":{"message":"Payload too large","code":"request_too_large"}}`,
			category:   protocol.ErrorCategoryRequestTooLarge,
			code:       "request_too_large",
			message:    "Payload too large",
			expectBody: true,
		},
		{
			name:       "quota",
			status:     http.StatusTooManyRequests,
			body:       `{"error":{"message":"You exceeded your current quota","code":"insufficient_quota"}}`,
			category:   protocol.ErrorCategoryQuota,
			code:       "insufficient_quota",
			message:    "You exceeded your current quota",
			expectBody: true,
		},
		{
			name:       "rate limit",
			status:     http.StatusTooManyRequests,
			body:       `{"error":{"message":"Rate limit reached","type":"rate_limit_error","code":"rate_limit_exceeded"}}`,
			category:   protocol.ErrorCategoryRateLimit,
			code:       "rate_limit_exceeded",
			errType:    "rate_limit_error",
			message:    "Rate limit reached",
			expectBody: true,
		},
		{
			name:       "model not found",
			status:     http.StatusBadRequest,
			body:       `{"error":{"message":"The model does not exist","code":"model_not_found"}}`,
			category:   protocol.ErrorCategoryNotFound,
			code:       "model_not_found",
			message:    "The model does not exist",
			expectBody: true,
		},
		{
			name:       "server error",
			status:     http.StatusInternalServerError,
			body:       `{"error":{"message":"Provider unavailable","type":"server_error"}}`,
			category:   protocol.ErrorCategoryServer,
			errType:    "server_error",
			message:    "Provider unavailable",
			expectBody: true,
		},
		{
			name:       "flat error body",
			status:     http.StatusBadGateway,
			body:       `{"message":"Bad gateway","reason":"upstream_error"}`,
			category:   protocol.ErrorCategoryServer,
			message:    "Bad gateway",
			expectBody: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := make(http.Header)
			if tt.requestID != "" {
				header.Set("X-Request-ID", tt.requestID)
			}
			resp := newErrorResponse(tt.status, tt.body, header)
			got := protocol.DecodeHTTPError(resp)
			if got.Category != tt.category {
				t.Fatalf("category: got %q, want %q", got.Category, tt.category)
			}
			if got.StatusCode != tt.status {
				t.Fatalf("status: got %d, want %d", got.StatusCode, tt.status)
			}
			if got.Code != tt.code {
				t.Fatalf("code: got %q, want %q", got.Code, tt.code)
			}
			if got.Type != tt.errType {
				t.Fatalf("type: got %q, want %q", got.Type, tt.errType)
			}
			if got.Message != tt.message {
				t.Fatalf("message: got %q, want %q", got.Message, tt.message)
			}
			if got.Param != tt.param {
				t.Fatalf("param: got %q, want %q", got.Param, tt.param)
			}
			if got.RequestID != tt.requestID {
				t.Fatalf("request id: got %q, want %q", got.RequestID, tt.requestID)
			}
			if hasBody := len(got.Body) > 0; hasBody != tt.expectBody {
				t.Fatalf("body presence: got %v, want %v", hasBody, tt.expectBody)
			}
		})
	}
}

type failDecoder struct {
	called bool
}

func (d *failDecoder) Decode(
	context.Context,
	io.Reader,
	protocol.EmitFunc,
) error {
	d.called = true
	return errors.New("must not decode body")
}

func TestDecodeResponseRejectsNon2xxBeforeDecodingBody(t *testing.T) {
	decoder := &failDecoder{}
	resp := newErrorResponse(
		http.StatusTooManyRequests,
		`{"error":{"message":"slow down","code":"rate_limit_exceeded"}}`,
		nil,
	)

	err := protocol.DecodeResponse(context.Background(), resp, decoder, nil)
	if decoder.called {
		t.Fatal("decoder must not be called for a non-2xx response")
	}

	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error, got %T: %v", err, err)
	}
	if normalized.Category != protocol.ErrorCategoryRateLimit {
		t.Fatalf("category: got %q, want %q", normalized.Category, protocol.ErrorCategoryRateLimit)
	}
	if normalized.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status: got %d", normalized.StatusCode)
	}
}

func TestDecodeHTTPErrorMapsAnthropicAndGooglePayloads(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		category protocol.ErrorCategory
		code     string
		errType  string
		message  string
	}{
		{
			name:     "anthropic context window",
			status:   http.StatusBadRequest,
			body:     `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 213456 tokens > 200000 maximum"}}`,
			category: protocol.ErrorCategoryContextLength,
			errType:  "invalid_request_error",
			message:  "prompt is too long: 213456 tokens > 200000 maximum",
		},
		{
			name:     "anthropic overloaded",
			status:   529,
			body:     `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			category: protocol.ErrorCategoryServer,
			errType:  "overloaded_error",
			message:  "Overloaded",
		},
		{
			name:     "anthropic rate limit",
			status:   http.StatusTooManyRequests,
			body:     `{"type":"error","error":{"type":"rate_limit_error","message":"Number of request tokens has exceeded your per-minute rate limit"}}`,
			category: protocol.ErrorCategoryRateLimit,
			errType:  "rate_limit_error",
			message:  "Number of request tokens has exceeded your per-minute rate limit",
		},
		{
			name:     "google rate limit status",
			status:   http.StatusTooManyRequests,
			body:     `{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`,
			category: protocol.ErrorCategoryRateLimit,
			code:     "429",
			errType:  "RESOURCE_EXHAUSTED",
			message:  "Resource has been exhausted (e.g. check quota).",
		},
		{
			name:     "google invalid api key",
			status:   http.StatusBadRequest,
			body:     `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}`,
			category: protocol.ErrorCategoryAuthentication,
			code:     "400",
			errType:  "INVALID_ARGUMENT",
			message:  "API key not valid. Please pass a valid API key.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := protocol.DecodeHTTPError(newErrorResponse(tt.status, tt.body, nil))
			if got.Category != tt.category {
				t.Fatalf("category: got %q, want %q", got.Category, tt.category)
			}
			if got.StatusCode != tt.status {
				t.Fatalf("status: got %d, want %d", got.StatusCode, tt.status)
			}
			if got.Code != tt.code {
				t.Fatalf("code: got %q, want %q", got.Code, tt.code)
			}
			if got.Type != tt.errType {
				t.Fatalf("type: got %q, want %q", got.Type, tt.errType)
			}
			if got.Message != tt.message {
				t.Fatalf("message: got %q, want %q", got.Message, tt.message)
			}
		})
	}
}
