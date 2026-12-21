package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

type fakeTransport struct {
	httpMode bool

	sent      chan []byte
	inbound   chan []byte
	closed    chan struct{}
	closeOnce sync.Once
	sendHook  func(ctx context.Context, message []byte) error
}

func newFakeTransport(httpMode bool) *fakeTransport {
	return &fakeTransport{
		httpMode: httpMode,
		sent:     make(chan []byte, 128),
		inbound:  make(chan []byte, 128),
		closed:   make(chan struct{}),
	}
}

func (f *fakeTransport) SupportsModernNegotiation() bool {
	return f.httpMode
}

func (f *fakeTransport) Send(ctx context.Context, message []byte) error {
	if f.sendHook != nil {
		if err := f.sendHook(ctx, message); err != nil {
			return err
		}
	}
	copied := append([]byte(nil), message...)
	select {
	case f.sent <- copied:
		return nil
	case <-f.closed:
		return transportClosedError
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeTransport) Receive(ctx context.Context) ([]byte, error) {
	select {
	case data := <-f.inbound:
		return append([]byte(nil), data...), nil
	case <-f.closed:
		return nil, transportClosedError
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *fakeTransport) Close() error {
	f.closeOnce.Do(func() {
		close(f.closed)
	})
	return nil
}

func (f *fakeTransport) push(raw string) {
	select {
	case f.inbound <- []byte(raw):
	case <-f.closed:
	}
}

func (f *fakeTransport) nextSent(t *testing.T) []byte {
	t.Helper()
	select {
	case raw := <-f.sent:
		return raw
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for client message")
		return nil
	}
}

func (f *fakeTransport) assertNoSent(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case raw := <-f.sent:
		t.Fatalf("unexpected client message: %s", raw)
	case <-time.After(wait):
	}
}

func decodeSentMessage(t *testing.T, raw []byte) core.Message {
	t.Helper()
	messages, err := core.DecodeMessages(raw)
	if err != nil || len(messages) != 1 {
		t.Fatalf("decode client message %s: %v (%d messages)", raw, err, len(messages))
	}
	return messages[0]
}

type callResult[T any] struct {
	value T
	err   error
}

func asyncCall[T any](fn func() (T, error)) <-chan callResult[T] {
	ch := make(chan callResult[T], 1)
	go func() {
		value, err := fn()
		ch <- callResult[T]{value: value, err: err}
	}()
	return ch
}

func awaitCall[T any](t *testing.T, ch <-chan callResult[T]) callResult[T] {
	t.Helper()
	select {
	case result := <-ch:
		return result
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for client call")
		return callResult[T]{}
	}
}

func pushRPCResponse(t *testing.T, transport *fakeTransport, id json.RawMessage, result any) {
	t.Helper()
	raw, err := json.Marshal(core.RPCResponse{
		JSONRPC: core.JSONRPCVersion,
		ID:      id,
		Result:  mustMarshal(result),
	})
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	transport.push(string(raw))
}

func pushRPCError(
	t *testing.T,
	transport *fakeTransport,
	id json.RawMessage,
	code int,
	message string,
	data any,
) {
	t.Helper()
	rpcErr := &core.RPCError{Code: code, Message: message}
	if data != nil {
		rpcErr.Data = mustMarshal(data)
	}
	raw, err := json.Marshal(core.RPCResponse{
		JSONRPC: core.JSONRPCVersion,
		ID:      id,
		Error:   rpcErr,
	})
	if err != nil {
		t.Fatalf("marshal error response: %v", err)
	}
	transport.push(string(raw))
}

func pushRPCRequest(
	t *testing.T,
	transport *fakeTransport,
	id string,
	method string,
	params any,
) {
	t.Helper()
	raw, err := json.Marshal(core.RPCRequest{
		JSONRPC: core.JSONRPCVersion,
		ID:      mustMarshal(id),
		Method:  method,
		Params:  mustMarshal(params),
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	transport.push(string(raw))
}

func errorKindOf(t *testing.T, err error) ErrorKind {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	kind, ok := ErrorKindOf(err)
	if !ok {
		var mcpErr *Error
		if errors.As(err, &mcpErr) {
			return mcpErr.Kind
		}
		t.Fatalf("error has no MCP classification: %v", err)
	}
	return kind
}

func initializeLegacyClient(
	t *testing.T,
	transport *fakeTransport,
	opts ClientOptions,
) *Client {
	t.Helper()
	if opts.NegotiationMode == "" {
		opts.NegotiationMode = NegotiationLegacy
	}
	client := NewClient(transport, opts)
	initDone := asyncCall(func() (struct{}, error) {
		return struct{}{}, client.Initialize(context.Background())
	})
	request := decodeSentMessage(t, transport.nextSent(t))
	if request.Method != "initialize" {
		t.Fatalf("expected initialize, got %s", request.Method)
	}
	pushRPCResponse(t, transport, request.ID, map[string]any{
		"protocolVersion": core.ProtocolVersion2025_06_18,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
		"serverInfo":      map[string]any{"name": "fixture", "version": "1.0.0"},
	})
	notification := decodeSentMessage(t, transport.nextSent(t))
	if notification.Method != "notifications/initialized" || notification.ID != nil {
		t.Fatalf("unexpected notification: %+v", notification)
	}
	if result := awaitCall(t, initDone); result.err != nil {
		t.Fatalf("initialize: %v", result.err)
	}
	return client
}

func initializeModernClient(
	t *testing.T,
	transport *fakeTransport,
	opts ClientOptions,
) *Client {
	t.Helper()
	if opts.NegotiationMode == "" {
		opts.NegotiationMode = NegotiationAuto
	}
	client := NewClient(transport, opts)
	initDone := asyncCall(func() (struct{}, error) {
		return struct{}{}, client.Initialize(context.Background())
	})
	request := decodeSentMessage(t, transport.nextSent(t))
	if request.Method != "server/discover" {
		t.Fatalf("expected server/discover, got %s", request.Method)
	}
	pushRPCResponse(t, transport, request.ID, map[string]any{
		"supportedVersions": []string{core.ProtocolVersion2026_07_28},
		"capabilities":      map[string]any{"tools": map[string]any{}},
		"instructions":      "modern fixture",
	})
	if result := awaitCall(t, initDone); result.err != nil {
		t.Fatalf("initialize: %v", result.err)
	}
	return client
}
