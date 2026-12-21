package tools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// Execution statuses used by the Tier 2/3 and network tool contracts. The
// zero value on ToolOutput/Execution keeps the historical Tier 1 success
// semantics; Tier 2/3 tools always report an explicit status.
const (
	RunStatusCompleted = "completed"
	RunStatusParked    = "parked"
	RunStatusWaiting   = "waiting"
	RunStatusTimedOut  = "timed_out"
	RunStatusCanceled  = "canceled"
)

// ParkedState describes work suspended for an external device, callback or
// runner. It is caller-visible metadata only and must never contain secrets or
// raw upstream payloads. Gateways resume or cancel the ticket through the
// injected RunnerPort / DeviceRelayPort.
type ParkedState struct {
	TicketID       string         `json:"ticketId"`
	Status         string         `json:"status"`
	Kind           string         `json:"kind,omitempty"`
	ToolIdentifier string         `json:"toolIdentifier,omitempty"`
	Action         string         `json:"action,omitempty"`
	Reason         string         `json:"reason,omitempty"`
	ResumeAction   string         `json:"resumeAction,omitempty"`
	PollAction     string         `json:"pollAction,omitempty"`
	ExpiresAt      string         `json:"expiresAt,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
}

// RunnerRequest is the uniform external-execution request routed through
// RunnerPort. Executors only validate arguments, fill routing metadata and map
// the result; they never block on a real device or upstream service.
type RunnerRequest struct {
	ToolIdentifier string         `json:"toolIdentifier"`
	Action         string         `json:"action"`
	Arguments      map[string]any `json:"arguments"`
	TimeoutMs      int            `json:"timeoutMs,omitempty"`
}

// RunnerResult is returned by RunnerPort implementations. Status defaults to
// completed when empty. parked/waiting results must carry a ParkedState with a
// non-empty TicketID; timed_out/canceled results are non-success terminal
// outcomes and must not be reported as completed work.
type RunnerResult struct {
	Status  string         `json:"status,omitempty"`
	Content string         `json:"content,omitempty"`
	Output  any            `json:"output,omitempty"`
	Parked  *ParkedState   `json:"parked,omitempty"`
	Meta    map[string]any `json:"meta,omitempty"`
}

// RunnerPort is the injectable Tier 2/3 external execution contract. Run must
// return promptly with either a completed result or a parked/waiting/timed_out/
// canceled outcome; long-running work is tracked by the implementation.
type RunnerPort interface {
	Run(ctx context.Context, scope Scope, request RunnerRequest) (RunnerResult, error)
	Resume(ctx context.Context, scope Scope, ticketID string) (RunnerResult, error)
	Cancel(ctx context.Context, scope Scope, ticketID string) (RunnerResult, error)
}

// DeviceRelayRequest routes a device-bound tool action to a device relay. The
// relay owns transport to lobe-gateway/devices; this package never opens a
// device tunnel. DeviceID/SessionID come from verified Scope/arguments.
type DeviceRelayRequest struct {
	ToolIdentifier string         `json:"toolIdentifier"`
	Action         string         `json:"action"`
	DeviceID       string         `json:"deviceId,omitempty"`
	SessionID      string         `json:"sessionId,omitempty"`
	Arguments      map[string]any `json:"arguments"`
	TimeoutMs      int            `json:"timeoutMs,omitempty"`
}

// DeviceRelayPort is the injectable device-bound execution contract (remote
// device activation, local system operations and browser control).
type DeviceRelayPort interface {
	Call(ctx context.Context, scope Scope, request DeviceRelayRequest) (RunnerResult, error)
	Resume(ctx context.Context, scope Scope, ticketID string) (RunnerResult, error)
	Cancel(ctx context.Context, scope Scope, ticketID string) (RunnerResult, error)
}

// HTTPRequest is a single outbound HTTP request issued by a network tool after
// URL validation. Body is optional and used only by future POST-style tools.
type HTTPRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
}

// HTTPResponse is the bounded response returned by HTTPPort.
type HTTPResponse struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       []byte            `json:"body,omitempty"`
	FinalURL   string            `json:"finalUrl,omitempty"`
}

// HTTPPort is the injectable outbound HTTP client used by network tools.
type HTTPPort interface {
	Do(ctx context.Context, scope Scope, request HTTPRequest) (HTTPResponse, error)
}

// SSRFGuard validates a URL before HTTPPort or a runner touches it.
type SSRFGuard interface {
	ValidateURL(ctx context.Context, scope Scope, rawURL string) error
}

// SSRFGuardFunc adapts a function to SSRFGuard.
type SSRFGuardFunc func(ctx context.Context, scope Scope, rawURL string) error

// ValidateURL implements SSRFGuard.
func (f SSRFGuardFunc) ValidateURL(ctx context.Context, scope Scope, rawURL string) error {
	if f == nil {
		return NewError(ErrorCodeUnavailable, "network policy is not configured")
	}
	return f(ctx, scope, rawURL)
}

// NewPlatformSSRFGuard adapts the existing internal/platform/ssrf client to
// SSRFGuard. Production composition should pass an ssrf.New/NewFromEnv client;
// tests may inject a fake guard.
func NewPlatformSSRFGuard(client *ssrf.Client) SSRFGuard {
	return SSRFGuardFunc(func(ctx context.Context, _ Scope, rawURL string) error {
		if client == nil {
			return NewError(ErrorCodeUnavailable, "network policy is not configured")
		}
		return client.ValidateURL(ctx, rawURL)
	})
}

const defaultHTTPMaxBodyBytes int64 = 8 << 20 // 8 MiB

type httpClientPort struct {
	client   *http.Client
	maxBytes int64
}

// NewHTTPClientPort adapts a standard http.Client into HTTPPort. The caller is
// responsible for supplying an SSRF-hardened transport when egress is untrusted.
func NewHTTPClientPort(client *http.Client) HTTPPort {
	if client == nil {
		client = http.DefaultClient
	}
	return &httpClientPort{client: client, maxBytes: defaultHTTPMaxBodyBytes}
}

// NewHTTPClientPortWithLimit adapts a client with a custom response body cap.
func NewHTTPClientPortWithLimit(client *http.Client, maxBytes int64) HTTPPort {
	if client == nil {
		client = http.DefaultClient
	}
	if maxBytes <= 0 {
		maxBytes = defaultHTTPMaxBodyBytes
	}
	return &httpClientPort{client: client, maxBytes: maxBytes}
}

func (p *httpClientPort) Do(
	ctx context.Context,
	_ Scope,
	request HTTPRequest,
) (HTTPResponse, error) {
	method := strings.TrimSpace(request.Method)
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, request.URL, bytes.NewReader(request.Body))
	if err != nil {
		return HTTPResponse{}, NewError(ErrorCodeInvalidArguments, "invalid web request")
	}
	for key, value := range request.Headers {
		req.Header.Set(key, value)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return HTTPResponse{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, p.maxBytes+1))
	if err != nil {
		return HTTPResponse{}, err
	}
	if int64(len(body)) > p.maxBytes {
		return HTTPResponse{}, NewError(ErrorCodeUnavailable, "web response is too large")
	}
	headers := make(map[string]string, len(resp.Header))
	for key := range resp.Header {
		headers[key] = resp.Header.Get(key)
	}
	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return HTTPResponse{
		StatusCode: resp.StatusCode,
		Headers:    headers,
		Body:       body,
		FinalURL:   finalURL,
	}, nil
}

// AsyncTool is implemented by Tier 2/3 tools whose parked work can be resumed
// or canceled through the injected runner/relay contract.
type AsyncTool interface {
	Tool
	Resume(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error)
	Cancel(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error)
}

func normalizeRunStatus(status string) string {
	normalized := strings.ToLower(strings.TrimSpace(status))
	if normalized == "" {
		return RunStatusCompleted
	}
	return normalized
}

func validateRunStatus(status string) error {
	switch status {
	case RunStatusCompleted, RunStatusParked, RunStatusWaiting, RunStatusTimedOut, RunStatusCanceled:
		return nil
	default:
		return newCodedError(
			ErrorCodeInternal,
			"external runner returned an unknown status",
			fmt.Errorf("unknown runner status %q", status),
		)
	}
}

// runnerResultOutput maps a port/runner result onto the registry ToolOutput
// contract. Parked/waiting/timed_out/canceled outcomes are never marked success.
func runnerResultOutput(result RunnerResult) (ToolOutput, error) {
	status := normalizeRunStatus(result.Status)
	if err := validateRunStatus(status); err != nil {
		return ToolOutput{}, err
	}
	out := ToolOutput{
		Content: result.Content,
		Output:  result.Output,
		Status:  status,
		Parked:  result.Parked,
	}
	switch status {
	case RunStatusParked, RunStatusWaiting:
		if result.Parked == nil || strings.TrimSpace(result.Parked.TicketID) == "" {
			return ToolOutput{}, newCodedError(
				ErrorCodeInternal,
				"external runner returned an invalid parked result",
				nil,
			)
		}
		parked := *result.Parked
		if strings.TrimSpace(parked.Status) == "" {
			parked.Status = status
		}
		out.Parked = &parked
		if strings.TrimSpace(out.Content) == "" {
			out.Content = "operation " + status + " awaiting external completion"
		}
	case RunStatusTimedOut:
		if strings.TrimSpace(out.Content) == "" {
			out.Content = "operation timed out"
		}
	case RunStatusCanceled:
		if strings.TrimSpace(out.Content) == "" {
			out.Content = "operation canceled"
		}
	}
	return out, nil
}

func requireTicket(ticketID string) (string, error) {
	trimmed := strings.TrimSpace(ticketID)
	if trimmed == "" {
		return "", NewError(ErrorCodeInvalidArguments, "ticketId is required")
	}
	return trimmed, nil
}
