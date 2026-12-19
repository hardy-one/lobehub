package comfyui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// DefaultConnectionValidationTTL mirrors validationTTL
// (apps/server/src/services/comfyui/core/comfyUIConnectionService.ts:18).
const DefaultConnectionValidationTTL = 5 * time.Minute

// ConnectionStatus mirrors the baseline getStatus() return shape.
type ConnectionStatus struct {
	IsValidated        bool           `json:"isValidated"`
	LastValidationTime *time.Time     `json:"lastValidationTime"`
	TimeUntilExpiry    *time.Duration `json:"timeUntilExpiry"`
}

// ConnectionServiceOptions configures a ConnectionService.
type ConnectionServiceOptions struct {
	ValidationTTL    time.Duration
	Now              func() time.Time
	SSRFClient       *ssrf.Client
	HTTPClient       *http.Client
	RequestTimeout   time.Duration
	MaxResponseBytes int64
	MaxRedirects     int
}

// ConnectionService mirrors ComfyUIConnectionService
// (apps/server/src/services/comfyui/core/comfyUIConnectionService.ts:1-139).
//
// It health-checks a ComfyUI server with GET /system_stats, caches a successful
// validation for five minutes (concurrent calls each perform their own check,
// matching the baseline), and always invalidates state when verification fails.
type ConnectionService struct {
	mu               sync.Mutex
	validated        bool
	lastValidationAt time.Time
	validationTTL    time.Duration
	now              func() time.Time
	executor         *requestExecutor
	initErr          error
}

// NewConnectionService constructs a ConnectionService.
func NewConnectionService(options ...ConnectionServiceOptions) *ConnectionService {
	service := &ConnectionService{
		validationTTL: DefaultConnectionValidationTTL,
		now:           time.Now,
	}
	var resolved ConnectionServiceOptions
	if len(options) > 0 {
		resolved = options[0]
	}
	if resolved.ValidationTTL > 0 {
		service.validationTTL = resolved.ValidationTTL
	}
	if resolved.Now != nil {
		service.now = resolved.Now
	}
	executor, err := newRequestExecutor(requestExecutorOptions{
		SSRFClient:       resolved.SSRFClient,
		HTTPClient:       resolved.HTTPClient,
		RequestTimeout:   resolved.RequestTimeout,
		MaxResponseBytes: resolved.MaxResponseBytes,
		MaxRedirects:     resolved.MaxRedirects,
	})
	if err != nil {
		service.initErr = err
	} else {
		service.executor = executor
	}
	return service
}

func newConnectionServiceWithExecutor(
	executor *requestExecutor,
	validationTTL time.Duration,
	now func() time.Time,
) *ConnectionService {
	service := &ConnectionService{
		validationTTL: DefaultConnectionValidationTTL,
		now:           time.Now,
		executor:      executor,
	}
	if validationTTL > 0 {
		service.validationTTL = validationTTL
	}
	if now != nil {
		service.now = now
	}
	if executor == nil {
		service.initErr = fmt.Errorf("comfyui transport is not configured")
	}
	return service
}

// IsValidated reports whether a successful validation exists within the TTL.
// Expired state is cleared as soon as it is observed, matching the baseline.
func (s *ConnectionService) IsValidated() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.validated {
		return false
	}
	if s.now().Sub(s.lastValidationAt) > s.validationTTL {
		s.validated = false
		return false
	}
	return true
}

// MarkAsValidated records a successful health check timestamp.
func (s *ConnectionService) MarkAsValidated() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.validated = true
	s.lastValidationAt = s.now()
}

// Invalidate forces the next validation to hit the server.
func (s *ConnectionService) Invalidate() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.validated = false
}

// GetStatus mirrors getStatus(): unvalidated connections return nil timestamps,
// and validated connections report remaining TTL clamped at zero.
func (s *ConnectionService) GetStatus() ConnectionStatus {
	if s == nil {
		return ConnectionStatus{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.validated {
		return ConnectionStatus{IsValidated: false}
	}
	now := s.now()
	last := s.lastValidationAt
	remaining := s.validationTTL - now.Sub(last)
	if remaining < 0 {
		remaining = 0
	}
	return ConnectionStatus{
		IsValidated:        true,
		LastValidationTime: &last,
		TimeUntilExpiry:    &remaining,
	}
}

// ValidateConnection checks GET {baseURL}/system_stats through the SSRF policy.
// A successful JSON object (or array) response marks the connection validated;
// any failure invalidates it and returns an error for the caller to classify.
func (s *ConnectionService) ValidateConnection(
	ctx context.Context,
	baseURL string,
	authHeaders ...map[string]string,
) (bool, error) {
	return s.validateConnection(ctx, baseURL, nil, authHeaders...)
}

// validateConnection is the shared implementation behind ValidateConnection.
// extraHeaders (ClientOptions.ExtraHeaders) are applied after the auth headers,
// matching Client.FetchAPI precedence, so trace/extra headers reach
// /system_stats as well.
func (s *ConnectionService) validateConnection(
	ctx context.Context,
	baseURL string,
	extraHeaders http.Header,
	authHeaders ...map[string]string,
) (bool, error) {
	if s == nil {
		return false, NewServicesError(
			"Connection service is not configured",
			ServicesReasonInvalidConfig,
			nil,
		)
	}
	if s.IsValidated() {
		return true, nil
	}
	if s.initErr != nil {
		return false, s.initErr
	}

	normalized, err := NormalizeBaseURL(baseURL)
	if err != nil {
		s.Invalidate()
		return false, NewServicesError(
			"Invalid ComfyUI base URL: "+err.Error(),
			ServicesReasonInvalidConfig,
			map[string]any{"baseURL": baseURL},
		)
	}

	headers := make(http.Header)
	headers.Set("Content-Type", "application/json")
	if len(authHeaders) > 0 {
		for _, key := range sortedStringKeys(authHeaders[0]) {
			headers.Set(key, authHeaders[0][key])
		}
	}
	for key, values := range extraHeaders {
		headers.Del(key)
		for _, value := range values {
			headers.Add(key, value)
		}
	}

	url := normalized + "/system_stats"
	resp, err := s.executor.do(ctx, http.MethodGet, url, nil, headers)
	if err != nil {
		s.Invalidate()
		return false, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		statusText := strings.TrimPrefix(
			resp.Status,
			fmt.Sprintf("%d ", resp.StatusCode),
		)
		if statusText == "" || statusText == resp.Status {
			statusText = http.StatusText(resp.StatusCode)
		}
		closeResponse(resp)
		s.Invalidate()
		return false, NewServicesError(
			fmt.Sprintf("HTTP %d: %s", resp.StatusCode, statusText),
			ServicesReasonConnectionFailed,
			map[string]any{
				"endpoint":   "/system_stats",
				"status":     resp.StatusCode,
				"statusText": statusText,
			},
		)
	}

	body, readErr := s.executor.readResponseBody(resp)
	if readErr != nil {
		s.Invalidate()
		return false, readErr
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		s.Invalidate()
		return false, NewServicesErrorWithCause(
			"Invalid response from ComfyUI server",
			ServicesReasonInvalidResponse,
			map[string]any{"endpoint": "/system_stats", "reason": "invalid_json"},
			err,
		)
	}
	if payload == nil {
		s.Invalidate()
		return false, NewServicesError(
			"Invalid response from ComfyUI server",
			ServicesReasonConnectionFailed,
			map[string]any{"endpoint": "/system_stats"},
		)
	}
	switch payload.(type) {
	case map[string]any, []any:
		// Valid object/array response.
	default:
		s.Invalidate()
		return false, NewServicesError(
			"Invalid response from ComfyUI server",
			ServicesReasonConnectionFailed,
			map[string]any{"endpoint": "/system_stats"},
		)
	}

	s.MarkAsValidated()
	return true, nil
}
