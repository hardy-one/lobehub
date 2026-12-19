package comfyui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const (
	// DefaultRequestTimeout mirrors COMFYUI_DEFAULTS.ConnectionTimeoutMs
	// (apps/server/src/services/comfyui/config/constants.ts:10-14).
	DefaultRequestTimeout = 30 * time.Second
	// DefaultMaxResponseBytes caps one ComfyUI response body. It matches the
	// native image runtime's 64 MiB upstream response limit.
	DefaultMaxResponseBytes int64 = 64 << 20
	// DefaultMaxRedirects mirrors the ssrf package default.
	DefaultMaxRedirects = 5
)

// NormalizeBaseURL validates and canonicalizes a ComfyUI base URL by removing
// surrounding whitespace and trailing slashes. It rejects non-http(s) schemes,
// credentials embedded in the URL, and query/fragment components.
func NormalizeBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("base URL is required")
	}
	for _, r := range trimmed {
		if r <= 0x20 || r == 0x7f {
			return "", fmt.Errorf("base URL contains whitespace or control characters")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("parse base URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("base URL scheme must be http or https")
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return "", fmt.Errorf("base URL host is required")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("base URL must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", fmt.Errorf("base URL must not contain query or fragment")
	}
	parsed.Scheme = scheme
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

type requestExecutorOptions struct {
	SSRFClient       *ssrf.Client
	HTTPClient       *http.Client
	RequestTimeout   time.Duration
	MaxResponseBytes int64
	MaxRedirects     int
}

type requestExecutor struct {
	ssrfClient       *ssrf.Client
	httpClient       *http.Client
	requestTimeout   time.Duration
	maxResponseBytes int64
	maxRedirects     int
}

func newRequestExecutor(options requestExecutorOptions) (*requestExecutor, error) {
	timeout := options.RequestTimeout
	if timeout < 0 {
		timeout = 0
	}
	maxBytes := options.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	maxRedirects := options.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = DefaultMaxRedirects
	}

	ssrfClient := options.SSRFClient
	if ssrfClient == nil {
		config := ssrf.ConfigFromEnv()
		if config.Timeout == 0 && timeout > 0 {
			config.Timeout = timeout
		}
		created, err := ssrf.New(config)
		if err != nil {
			return nil, err
		}
		ssrfClient = created
	}

	return &requestExecutor{
		ssrfClient:       ssrfClient,
		httpClient:       options.HTTPClient,
		requestTimeout:   timeout,
		maxResponseBytes: maxBytes,
		maxRedirects:     maxRedirects,
	}, nil
}

// do executes one request through the SSRF policy. Redirects are followed
// manually so every hop is re-validated, redirect depth is bounded, and
// sensitive headers are dropped when the origin changes.
func (e *requestExecutor) do(
	ctx context.Context,
	method string,
	rawURL string,
	body []byte,
	headers http.Header,
) (*http.Response, error) {
	if e == nil || e.ssrfClient == nil {
		return nil, fmt.Errorf("comfyui transport is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	parentCtx := ctx
	requestCtx := ctx
	var cancel context.CancelFunc
	if e.requestTimeout > 0 {
		requestCtx, cancel = context.WithTimeout(ctx, e.requestTimeout)
	}
	stopCancel := func() {
		if cancel != nil {
			cancel()
		}
	}

	currentURL := rawURL
	currentMethod := strings.ToUpper(strings.TrimSpace(method))
	if currentMethod == "" {
		currentMethod = http.MethodGet
	}
	currentBody := body
	currentHeaders := cloneHTTPHeader(headers)

	for redirects := 0; ; redirects++ {
		if err := e.validateURL(requestCtx, parentCtx, currentURL); err != nil {
			stopCancel()
			return nil, err
		}
		req, err := buildHTTPRequest(requestCtx, currentMethod, currentURL, currentBody, currentHeaders)
		if err != nil {
			stopCancel()
			return nil, fmt.Errorf("comfyui build request: %w", err)
		}

		client := e.client()
		resp, err := client.Do(req)
		if err != nil {
			stopCancel()
			return nil, classifyTransportError(parentCtx, requestCtx, e.requestTimeout, err)
		}
		if resp == nil {
			stopCancel()
			return nil, fmt.Errorf("comfyui request failed: empty response")
		}

		location := resp.Header.Get("Location")
		if !isRedirectStatus(resp.StatusCode) || location == "" {
			// The response body is read after do() returns, so the
			// per-request timeout must stay alive until the caller closes the
			// body. Canceling here (as the old defer did) aborts larger body
			// reads with context.Canceled.
			if cancel != nil {
				if resp.Body != nil {
					resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancel}
				} else {
					cancel()
				}
			}
			return resp, nil
		}
		if redirects >= e.maxRedirects {
			stopCancel()
			closeResponse(resp)
			return nil, fmt.Errorf("comfyui request stopped after %d redirects", e.maxRedirects)
		}

		nextURL, parseErr := resolveRedirectURL(resp, currentURL, location)
		if parseErr != nil {
			stopCancel()
			closeResponse(resp)
			return nil, fmt.Errorf("comfyui invalid redirect location: %w", parseErr)
		}

		nextMethod := currentMethod
		nextBody := currentBody
		switch resp.StatusCode {
		case http.StatusSeeOther:
			if currentMethod != http.MethodHead {
				nextMethod = http.MethodGet
				nextBody = nil
			}
		case http.StatusMovedPermanently, http.StatusFound:
			if currentMethod == http.MethodPost {
				nextMethod = http.MethodGet
				nextBody = nil
			}
		}

		nextHeaders := cloneHTTPHeader(currentHeaders)
		if nextBody == nil || nextMethod == http.MethodGet || nextMethod == http.MethodHead {
			nextHeaders.Del("Content-Type")
			nextHeaders.Del("Content-Length")
		}
		if !sameOrigin(currentURL, nextURL.String()) {
			stripHeadersOnCrossOriginRedirect(nextHeaders)
		}
		closeResponse(resp)

		currentURL = nextURL.String()
		currentMethod = nextMethod
		currentBody = nextBody
		currentHeaders = nextHeaders
	}
}

// cancelOnCloseBody cancels the request context only when the response body
// is closed, keeping it alive for the body read that follows do().
type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	if b.cancel != nil {
		b.cancel()
	}
	return err
}

func (e *requestExecutor) client() *http.Client {
	var client http.Client
	if e.httpClient != nil {
		client = *e.httpClient
		if client.Transport == nil {
			client.Transport = e.ssrfClient.HTTPClient().Transport
		}
	} else {
		client = *e.ssrfClient.HTTPClient()
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &client
}

func (e *requestExecutor) validateURL(
	requestCtx, parentCtx context.Context,
	rawURL string,
) error {
	if err := e.ssrfClient.ValidateURL(requestCtx, rawURL); err != nil {
		if errors.Is(err, ssrf.ErrBlocked) {
			return fmt.Errorf("SSRF blocked: %w", err)
		}
		if parentCtx != nil && parentCtx.Err() != nil {
			return parentCtx.Err()
		}
		if requestCtx != nil && requestCtx.Err() != nil &&
			errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
			return NewServicesErrorWithCause(
				"ComfyUI request timed out",
				ServicesReasonTimeout,
				map[string]any{"timeout": e.requestTimeout.String()},
				context.DeadlineExceeded,
			)
		}
		return fmt.Errorf("comfyui resolve destination: %w", err)
	}
	return nil
}

func (e *requestExecutor) readResponseBody(resp *http.Response) ([]byte, error) {
	return readResponseBodyLimit(resp, e.maxResponseBytes)
}

func readResponseBodyLimit(resp *http.Response, limit int64) ([]byte, error) {
	if resp == nil {
		return nil, fmt.Errorf("comfyui response is nil")
	}
	defer closeResponse(resp)
	if resp.Body == nil {
		return []byte{}, nil
	}
	if limit <= 0 {
		limit = DefaultMaxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("comfyui read response: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, NewServicesError(
			fmt.Sprintf("ComfyUI response body exceeds the maximum size of %d bytes", limit),
			ServicesReasonResponseTooLarge,
			map[string]any{"limit": limit},
		)
	}
	return data, nil
}

func buildHTTPRequest(
	ctx context.Context,
	method, rawURL string,
	body []byte,
	headers http.Header,
) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	req.Header = cloneHTTPHeader(headers)
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	return req, nil
}

func cloneHTTPHeader(source http.Header) http.Header {
	if source == nil {
		return nil
	}
	return source.Clone()
}

func classifyTransportError(
	parentCtx, requestCtx context.Context,
	timeout time.Duration,
	err error,
) error {
	if parentCtx != nil && parentCtx.Err() != nil {
		if errors.Is(parentCtx.Err(), context.DeadlineExceeded) {
			return NewServicesErrorWithCause(
				"ComfyUI request timed out",
				ServicesReasonTimeout,
				map[string]any{"timeout": timeout.String()},
				errors.Join(context.DeadlineExceeded, err),
			)
		}
		return fmt.Errorf("comfyui request canceled: %w", parentCtx.Err())
	}
	if requestCtx != nil && errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
		return NewServicesErrorWithCause(
			"ComfyUI request timed out",
			ServicesReasonTimeout,
			map[string]any{"timeout": timeout.String()},
			errors.Join(context.DeadlineExceeded, err),
		)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return NewServicesErrorWithCause(
			"ComfyUI request timed out",
			ServicesReasonTimeout,
			map[string]any{"timeout": timeout.String()},
			errors.Join(context.DeadlineExceeded, err),
		)
	}
	return fmt.Errorf("comfyui request failed: %w", err)
}

func isRedirectStatus(status int) bool {
	switch status {
	case http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func resolveRedirectURL(resp *http.Response, currentURL, location string) (*url.URL, error) {
	base, err := url.Parse(currentURL)
	if err == nil && resp != nil && resp.Request != nil && resp.Request.URL != nil {
		base = resp.Request.URL
	}
	if err != nil {
		return nil, err
	}
	return base.Parse(location)
}

func sameOrigin(first, second string) bool {
	a, err := url.Parse(first)
	if err != nil {
		return false
	}
	b, err := url.Parse(second)
	if err != nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func effectivePort(target *url.URL) string {
	if port := target.Port(); port != "" {
		return port
	}
	switch strings.ToLower(target.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func stripHeadersOnCrossOriginRedirect(headers http.Header) {
	if headers == nil {
		return
	}
	for key := range headers {
		switch http.CanonicalHeaderKey(key) {
		case "Accept", "Accept-Language", "Content-Type", "Range", "User-Agent":
			// Safe to preserve.
		default:
			headers.Del(key)
		}
	}
}

func closeResponse(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
}
