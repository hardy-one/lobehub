package mcp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

// SSETransportOptions configures the legacy HTTP+SSE MCP transport.
type SSETransportOptions struct {
	Endpoint        string
	Client          *http.Client
	Headers         http.Header
	MaxMessageBytes int64
}

// SSETransport implements the MCP HTTP+SSE transport: a GET request opens an
// event stream whose endpoint event names the POST URL used for messages.
type SSETransport struct {
	sseURL          *url.URL
	client          *http.Client
	headers         http.Header
	maxMessageBytes int64

	inbound      chan []byte
	asyncErr     chan error
	closedCtx    context.Context
	closedCancel context.CancelFunc
	closedOnce   sync.Once

	mu              sync.Mutex
	messageURL      *url.URL
	protocolVersion string
	readyErr        error
	readyOnce       sync.Once
	ready           chan struct{}
}

// NewSSETransport opens the SSE stream and returns a ready transport. The
// endpoint event may arrive asynchronously; Send waits for it.
func NewSSETransport(opts SSETransportOptions) (*SSETransport, error) {
	parsed, err := parseHTTPURL(opts.Endpoint)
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
	transport := &SSETransport{
		sseURL:          parsed,
		client:          client,
		headers:         cloneHeader(opts.Headers),
		maxMessageBytes: maxBytes,
		inbound:         make(chan []byte, 64),
		asyncErr:        make(chan error, 1),
		closedCtx:       closedCtx,
		closedCancel:    closedCancel,
		ready:           make(chan struct{}),
	}
	req, err := http.NewRequestWithContext(closedCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		closedCancel()
		return nil, invalidArgumentError("connect", "cannot build MCP SSE request")
	}
	transport.applyHeaders(req, true)
	resp, err := client.Do(req)
	if err != nil {
		closedCancel()
		return nil, normalizeError("connect", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_ = resp.Body.Close()
		closedCancel()
		return nil, httpStatusError("connect", resp.StatusCode)
	}
	if !isEventStreamContentType(resp.Header.Get("Content-Type")) {
		_ = resp.Body.Close()
		closedCancel()
		return nil, protocolError("connect", "MCP SSE endpoint did not return text/event-stream")
	}
	go transport.readStream(resp.Body)
	return transport, nil
}

func parseHTTPURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, invalidArgumentError("transport", "MCP endpoint URL is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Opaque != "" {
		return nil, invalidArgumentError("transport", "invalid MCP endpoint URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, invalidArgumentError("transport", "MCP endpoint URL must use http or https")
	}
	if parsed.User != nil {
		return nil, invalidArgumentError("transport", "MCP endpoint URL must not contain credentials")
	}
	return parsed, nil
}

func (t *SSETransport) readStream(body io.ReadCloser) {
	defer body.Close()
	parser := newSSEParser(body, defaultMaxSSELineBytes)
	for {
		event, err := parser.Next()
		if err != nil {
			if t.closedCtx.Err() != nil {
				return
			}
			connectErr := normalizeError("receive", err)
			if errors.Is(err, io.EOF) {
				connectErr = &Error{Kind: ErrorKindNetwork, Op: "receive", Message: "MCP SSE stream closed"}
			}
			t.setReadyError(connectErr)
			t.reportAsyncError(connectErr)
			return
		}
		data := strings.TrimSpace(event.Data)
		if event.Event == "endpoint" {
			if data == "" {
				err := protocolError("connect", "MCP SSE endpoint event is empty")
				t.setReadyError(err)
				return
			}
			messageURL, resolveErr := t.resolveEndpoint(data)
			if resolveErr != nil {
				t.setReadyError(resolveErr)
				t.reportAsyncError(resolveErr)
				return
			}
			t.setMessageURL(messageURL)
			continue
		}
		if data == "" {
			continue
		}
		if len(data) > int(t.maxMessageBytes) {
			err := protocolError("receive", "MCP SSE message exceeds the maximum message size")
			t.reportAsyncError(err)
			return
		}
		if _, decodeErr := core.DecodeMessages([]byte(data)); decodeErr != nil {
			t.reportAsyncError(protocolError("receive", "invalid MCP SSE message"))
			return
		}
		select {
		case t.inbound <- []byte(data):
		case <-t.closedCtx.Done():
			return
		}
	}
}

func (t *SSETransport) resolveEndpoint(raw string) (*url.URL, error) {
	reference, err := url.Parse(raw)
	if err != nil {
		return nil, protocolError("connect", "invalid MCP SSE endpoint")
	}
	resolved := t.sseURL.ResolveReference(reference)
	if resolved.Scheme != t.sseURL.Scheme || !strings.EqualFold(resolved.Host, t.sseURL.Host) {
		return nil, protocolError("connect", "MCP SSE endpoint must share the SSE origin")
	}
	if resolved.User != nil {
		return nil, protocolError("connect", "MCP SSE endpoint must not contain credentials")
	}
	return resolved, nil
}

func (t *SSETransport) setMessageURL(messageURL *url.URL) {
	t.mu.Lock()
	t.messageURL = messageURL
	t.mu.Unlock()
	t.readyOnce.Do(func() {
		close(t.ready)
	})
}

func (t *SSETransport) setReadyError(err error) {
	t.mu.Lock()
	if t.readyErr == nil {
		t.readyErr = err
	}
	t.mu.Unlock()
	t.readyOnce.Do(func() {
		close(t.ready)
	})
}

func (t *SSETransport) waitMessageURL(ctx context.Context) (*url.URL, error) {
	select {
	case <-t.ready:
	case <-t.closedCtx.Done():
		return nil, transportClosedError
	case <-ctx.Done():
		return nil, contextError("send", ctx.Err())
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.readyErr != nil {
		return nil, t.readyErr
	}
	if t.messageURL == nil {
		return nil, protocolError("send", "MCP SSE endpoint is unavailable")
	}
	return t.messageURL, nil
}

// SetProtocolVersion sets the MCP-Protocol-Version header on later POSTs.
func (t *SSETransport) SetProtocolVersion(version string) {
	t.mu.Lock()
	t.protocolVersion = version
	t.mu.Unlock()
}

// SensitiveValues returns header and query credential values.
func (t *SSETransport) SensitiveValues() []string {
	values := sensitiveHeaderValues(t.headers)
	if t.sseURL != nil {
		values = append(values, sensitiveQueryValues(t.sseURL)...)
	}
	t.mu.Lock()
	if t.messageURL != nil {
		values = append(values, sensitiveQueryValues(t.messageURL)...)
	}
	t.mu.Unlock()
	return values
}

// Send POSTs one JSON-RPC message to the endpoint advertised by the SSE stream.
func (t *SSETransport) Send(ctx context.Context, message []byte) error {
	if t.closedCtx.Err() != nil {
		return transportClosedError
	}
	messageURL, err := t.waitMessageURL(ctx)
	if err != nil {
		return err
	}
	reqCtx, release := mergeCancel(ctx, t.closedCtx)
	defer release()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, messageURL.String(), bytes.NewReader(message))
	if err != nil {
		return invalidArgumentError("send", "cannot build MCP SSE POST request")
	}
	t.applyHeaders(req, false)
	resp, err := t.client.Do(req)
	if err != nil {
		if t.closedCtx.Err() != nil {
			return transportClosedError
		}
		return normalizeError("send", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return httpStatusError("send", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, t.maxMessageBytes+1))
	if err != nil {
		return normalizeError("send", err)
	}
	if int64(len(body)) > t.maxMessageBytes {
		return protocolError("send", "MCP SSE POST response exceeds the maximum message size")
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}
	if _, decodeErr := core.DecodeMessages(trimmed); decodeErr == nil {
		select {
		case t.inbound <- append([]byte(nil), trimmed...):
		case <-t.closedCtx.Done():
			return transportClosedError
		}
	}
	return nil
}

func (t *SSETransport) applyHeaders(req *http.Request, stream bool) {
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
	}
	for key, values := range t.headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if stream {
		return
	}
	t.mu.Lock()
	protocolVersion := t.protocolVersion
	t.mu.Unlock()
	if protocolVersion != "" {
		req.Header.Set("MCP-Protocol-Version", protocolVersion)
	}
}

func (t *SSETransport) reportAsyncError(err error) {
	select {
	case t.asyncErr <- err:
	default:
	}
}

// Receive returns the next message delivered over the SSE stream.
func (t *SSETransport) Receive(ctx context.Context) ([]byte, error) {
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

// Close closes the SSE stream and fails future operations.
func (t *SSETransport) Close() error {
	t.closedOnce.Do(func() {
		t.closedCancel()
	})
	return nil
}
