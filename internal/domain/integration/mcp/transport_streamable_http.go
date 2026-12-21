package mcp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

const defaultMaxMessageBytes = 8 << 20

// HTTPTransportOptions configures a Streamable HTTP transport.
type HTTPTransportOptions struct {
	Endpoint        string
	Client          *http.Client
	Headers         http.Header
	MaxMessageBytes int64
}

// StreamableHTTPTransport implements MCP Streamable HTTP: JSON-RPC messages
// are POSTed to one endpoint, and each response may be either JSON or an SSE
// stream carrying server requests, notifications and the final response.
type StreamableHTTPTransport struct {
	endpoint        string
	client          *http.Client
	headers         http.Header
	maxMessageBytes int64

	mu              sync.RWMutex
	sessionID       string
	protocolVersion string

	inbound      chan []byte
	asyncErr     chan error
	closedCtx    context.Context
	closedCancel context.CancelFunc
	closedOnce   sync.Once
}

// NewStreamableHTTPTransport builds a Streamable HTTP transport.
func NewStreamableHTTPTransport(opts HTTPTransportOptions) (*StreamableHTTPTransport, error) {
	endpoint, err := validateHTTPEndpoint(opts.Endpoint)
	if err != nil {
		return nil, err
	}
	client := opts.Client
	if client == nil {
		client = http.DefaultClient
	}
	maxBytes := opts.MaxMessageBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxMessageBytes
	}
	closedCtx, closedCancel := context.WithCancel(context.Background())
	return &StreamableHTTPTransport{
		endpoint:        endpoint,
		client:          client,
		headers:         cloneHeader(opts.Headers),
		maxMessageBytes: maxBytes,
		inbound:         make(chan []byte, 64),
		asyncErr:        make(chan error, 1),
		closedCtx:       closedCtx,
		closedCancel:    closedCancel,
	}, nil
}

func validateHTTPEndpoint(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", invalidArgumentError("transport", "MCP endpoint URL is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", invalidArgumentError("transport", "invalid MCP endpoint URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", invalidArgumentError("transport", "MCP endpoint URL must use http or https")
	}
	if parsed.User != nil {
		return "", invalidArgumentError("transport", "MCP endpoint URL must not contain credentials")
	}
	return parsed.String(), nil
}

func cloneHeader(in http.Header) http.Header {
	if len(in) == 0 {
		return http.Header{}
	}
	return in.Clone()
}

// SetProtocolVersion sets the MCP-Protocol-Version header for future requests.
func (t *StreamableHTTPTransport) SetProtocolVersion(version string) {
	t.mu.Lock()
	t.protocolVersion = version
	t.mu.Unlock()
}

// SensitiveValues returns header and query credential values for redaction.
func (t *StreamableHTTPTransport) SensitiveValues() []string {
	values := sensitiveHeaderValues(t.headers)
	if parsed, err := url.Parse(t.endpoint); err == nil {
		values = append(values, sensitiveQueryValues(parsed)...)
	}
	return values
}

// Send POSTs one JSON-RPC message to the MCP endpoint.
func (t *StreamableHTTPTransport) Send(ctx context.Context, message []byte) error {
	if t.closedCtx.Err() != nil {
		return transportClosedError
	}
	reqCtx, release := mergeCancel(ctx, t.closedCtx)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, t.endpoint, bytes.NewReader(message))
	if err != nil {
		release()
		return invalidArgumentError("transport", "cannot build MCP HTTP request")
	}
	t.applyHeaders(req)
	resp, err := t.client.Do(req)
	if err != nil {
		release()
		if t.closedCtx.Err() != nil {
			return transportClosedError
		}
		return normalizeError("transport", err)
	}
	t.rememberSession(resp.Header)
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_ = resp.Body.Close()
		release()
		return httpStatusError("transport", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		_ = resp.Body.Close()
		release()
		return nil
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if isEventStreamContentType(contentType) {
		go t.readSSEStream(reqCtx, release, resp.Body)
		return nil
	}
	defer resp.Body.Close()
	defer release()

	body, err := io.ReadAll(io.LimitReader(resp.Body, t.maxMessageBytes+1))
	if err != nil {
		return normalizeError("receive", err)
	}
	if int64(len(body)) > t.maxMessageBytes {
		return protocolError("receive", "MCP response exceeds the maximum message size")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	if contentType != "" && !isJSONContentType(contentType) {
		return protocolError("receive", "unexpected MCP response content type")
	}
	if _, decodeErr := core.DecodeMessages(body); decodeErr != nil {
		return protocolError("receive", "invalid MCP JSON-RPC response")
	}
	if !t.enqueue(reqCtx, body) {
		return normalizeError("receive", reqCtx.Err())
	}
	return nil
}

func (t *StreamableHTTPTransport) readSSEStream(ctx context.Context, release func(), body io.ReadCloser) {
	defer body.Close()
	defer release()
	parser := newSSEParser(body, defaultMaxSSELineBytes)
	for {
		event, err := parser.Next()
		if err != nil {
			if !errors.Is(err, io.EOF) && t.closedCtx.Err() == nil && ctx.Err() == nil {
				t.reportAsyncError(protocolError("receive", "MCP SSE stream failed"))
			}
			return
		}
		data := strings.TrimSpace(event.Data)
		if data == "" {
			continue
		}
		if len(data) > int(t.maxMessageBytes) {
			t.reportAsyncError(protocolError("receive", "MCP SSE message exceeds the maximum message size"))
			return
		}
		if _, decodeErr := core.DecodeMessages([]byte(data)); decodeErr != nil {
			t.reportAsyncError(protocolError("receive", "invalid MCP SSE message"))
			return
		}
		if !t.enqueue(ctx, []byte(data)) {
			return
		}
	}
}

func (t *StreamableHTTPTransport) applyHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for key, values := range t.headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	t.mu.RLock()
	sessionID := t.sessionID
	protocolVersion := t.protocolVersion
	t.mu.RUnlock()
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	if protocolVersion != "" {
		req.Header.Set("MCP-Protocol-Version", protocolVersion)
	}
}

func (t *StreamableHTTPTransport) rememberSession(header http.Header) {
	sessionID := strings.TrimSpace(header.Get("Mcp-Session-Id"))
	if sessionID == "" {
		return
	}
	t.mu.Lock()
	t.sessionID = sessionID
	t.mu.Unlock()
}

func (t *StreamableHTTPTransport) enqueue(ctx context.Context, data []byte) bool {
	copied := append([]byte(nil), data...)
	select {
	case t.inbound <- copied:
		return true
	case <-ctx.Done():
		return false
	case <-t.closedCtx.Done():
		return false
	}
}

func (t *StreamableHTTPTransport) reportAsyncError(err error) {
	select {
	case t.asyncErr <- err:
	default:
	}
}

// Receive returns the next inbound JSON-RPC message.
func (t *StreamableHTTPTransport) Receive(ctx context.Context) ([]byte, error) {
	select {
	case data := <-t.inbound:
		return append([]byte(nil), data...), nil
	case err := <-t.asyncErr:
		return nil, err
	case <-t.closedCtx.Done():
		return nil, transportClosedError
	case <-ctx.Done():
		return nil, contextError("receive", ctx.Err())
	}
}

// Close closes the transport and cancels any active streams.
func (t *StreamableHTTPTransport) Close() error {
	t.closedOnce.Do(func() {
		t.closedCancel()
	})
	return nil
}

func isJSONContentType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.TrimSpace(strings.Split(contentType, ";")[0])
	}
	mediaType = strings.ToLower(mediaType)
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

func isEventStreamContentType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.TrimSpace(strings.Split(contentType, ";")[0])
	}
	return strings.EqualFold(mediaType, "text/event-stream")
}

func sensitiveHeaderValues(headers http.Header) []string {
	var values []string
	for key, entries := range headers {
		if !isSensitiveName(key) {
			continue
		}
		for _, value := range entries {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				values = append(values, trimmed)
				if parts := strings.Fields(trimmed); len(parts) > 1 {
					values = append(values, parts[len(parts)-1])
				}
			}
		}
	}
	return values
}

func sensitiveQueryValues(parsed *url.URL) []string {
	var values []string
	for key, entries := range parsed.Query() {
		if !isSensitiveName(key) {
			continue
		}
		for _, value := range entries {
			if trimmed := strings.TrimSpace(value); len(trimmed) >= 3 {
				values = append(values, trimmed)
			}
		}
	}
	return values
}

func isSensitiveName(name string) bool {
	lower := strings.ToLower(name)
	for _, needle := range []string{
		"authorization", "cookie", "token", "secret", "passwd", "password",
		"api-key", "apikey", "api_key", "signature", "credential",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}
