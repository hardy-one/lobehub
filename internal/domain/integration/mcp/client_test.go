package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

func TestLegacyInitializeToolsAndContentMapping(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	client := initializeLegacyClient(t, transport, ClientOptions{ElicitationEnabled: true})
	defer func() { _ = client.Close() }()

	if client.Era() != "legacy" || client.ProtocolVersion() != core.ProtocolVersion2025_06_18 {
		t.Fatalf("era=%q version=%q", client.Era(), client.ProtocolVersion())
	}
	if client.ServerInfo().Name != "fixture" {
		t.Fatalf("serverInfo=%+v", client.ServerInfo())
	}
	if client.ServerCapabilities().Tools == nil || !client.ServerCapabilities().Tools.ListChanged {
		t.Fatalf("capabilities=%+v", client.ServerCapabilities())
	}

	// tools/list pagination through ListAllTools.
	listDone := asyncCall(func() ([]core.Tool, error) {
		return client.ListAllTools(context.Background(), 10)
	})
	first := decodeSentMessage(t, transport.nextSent(t))
	if first.Method != "tools/list" {
		t.Fatalf("expected tools/list, got %s", first.Method)
	}
	pushRPCResponse(t, transport, first.ID, map[string]any{
		"tools": []map[string]any{{
			"name":        "echo",
			"description": "Echo text",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		}},
		"nextCursor": "p2",
	})
	second := decodeSentMessage(t, transport.nextSent(t))
	if second.Method != "tools/list" || !strings.Contains(string(second.Params), `"cursor":"p2"`) {
		t.Fatalf("second tools/list=%+v params=%s", second, second.Params)
	}
	pushRPCResponse(t, transport, second.ID, map[string]any{
		"tools": []map[string]any{{
			"name":        "calc",
			"inputSchema": map[string]any{"type": "object"},
		}},
	})
	toolsResult := awaitCall(t, listDone)
	if toolsResult.err != nil || len(toolsResult.value) != 2 || toolsResult.value[1].Name != "calc" {
		t.Fatalf("ListAllTools = %+v, %v", toolsResult.value, toolsResult.err)
	}

	// tools/call content mapping (text + image + resource + resource_link).
	callDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{
			Name:      "echo",
			Arguments: json.RawMessage(`{"text":"hi"}`),
		}, CallOptions{})
	})
	callReq := decodeSentMessage(t, transport.nextSent(t))
	if callReq.Method != "tools/call" || !strings.Contains(string(callReq.Params), `"name":"echo"`) {
		t.Fatalf("tools/call request=%+v params=%s", callReq, callReq.Params)
	}
	pushRPCResponse(t, transport, callReq.ID, map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": "hello"},
			{"type": "image", "data": "aGVsbG8=", "mimeType": "image/png"},
			{"type": "resource", "resource": map[string]any{"uri": "file:///a", "text": "body"}},
			{"type": "resource_link", "uri": "https://example.com", "name": "site"},
		},
		"isError": false,
	})
	callResult := awaitCall(t, callDone)
	if callResult.err != nil {
		t.Fatalf("tools/call: %v", callResult.err)
	}
	if len(callResult.value.Content) != 4 || callResult.value.Content[0].Text != "hello" {
		t.Fatalf("content mapping: %+v", callResult.value.Content)
	}
	if callResult.value.Content[1].MimeType != "image/png" || callResult.value.Content[2].Resource == nil || callResult.value.Content[3].Name != "site" {
		t.Fatalf("content mapping details: %+v", callResult.value.Content)
	}

	// isError results remain results, not Go errors.
	errorDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "fail"}, CallOptions{})
	})
	errorReq := decodeSentMessage(t, transport.nextSent(t))
	pushRPCResponse(t, transport, errorReq.ID, map[string]any{
		"content": []map[string]any{{"type": "text", "text": "tool failed"}},
		"isError": true,
	})
	errorResult := awaitCall(t, errorDone)
	if errorResult.err != nil || !errorResult.value.IsError {
		t.Fatalf("isError result = %+v, %v", errorResult.value, errorResult.err)
	}

	// Invalid parameters never touch the wire.
	if _, err := client.CallTool(context.Background(), core.CallToolParams{}, CallOptions{}); err == nil {
		t.Fatal("invalid tool params were accepted")
	} else if errorKindOf(t, err) != ErrorKindInvalidArgument {
		t.Fatalf("invalid tool params err = %v", err)
	}
}

func TestRepeatedCursorRejectedAcrossPages(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	client := initializeLegacyClient(t, transport, ClientOptions{})
	defer func() { _ = client.Close() }()

	done := asyncCall(func() ([]core.Tool, error) {
		return client.ListAllTools(context.Background(), 10)
	})
	first := decodeSentMessage(t, transport.nextSent(t))
	pushRPCResponse(t, transport, first.ID, map[string]any{"tools": []any{}, "nextCursor": "same"})
	second := decodeSentMessage(t, transport.nextSent(t))
	pushRPCResponse(t, transport, second.ID, map[string]any{"tools": []any{}, "nextCursor": "same"})
	result := awaitCall(t, done)
	if result.err == nil || errorKindOf(t, result.err) != ErrorKindProtocol {
		t.Fatalf("expected protocol error, got %v", result.err)
	}
}

func TestModernNegotiationAndRequestEnvelope(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	client := initializeModernClient(t, transport, ClientOptions{ElicitationEnabled: true})
	defer func() { _ = client.Close() }()

	if client.Era() != "modern" || client.ProtocolVersion() != core.ProtocolVersion2026_07_28 {
		t.Fatalf("era=%q version=%q", client.Era(), client.ProtocolVersion())
	}
	if client.Instructions() != "modern fixture" {
		t.Fatalf("instructions=%q", client.Instructions())
	}

	listDone := asyncCall(func() (*core.ListToolsResult, error) {
		return client.ListTools(context.Background(), nil)
	})
	listReq := decodeSentMessage(t, transport.nextSent(t))
	if listReq.Method != "tools/list" {
		t.Fatalf("expected tools/list, got %s", listReq.Method)
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(listReq.Params, &params); err != nil {
		t.Fatalf("list params: %v", err)
	}
	var meta map[string]json.RawMessage
	if err := json.Unmarshal(params["_meta"], &meta); err != nil {
		t.Fatalf("_meta: %v", err)
	}
	if string(meta[core.ProtocolVersionMetaKey]) != `"2026-07-28"` {
		t.Fatalf("protocol meta = %s", meta[core.ProtocolVersionMetaKey])
	}
	if _, ok := meta[core.ClientInfoMetaKey]; !ok {
		t.Fatalf("missing clientInfo meta: %s", listReq.Params)
	}
	if _, ok := meta[core.ClientCapabilitiesMetaKey]; !ok {
		t.Fatalf("missing clientCapabilities meta: %s", listReq.Params)
	}
	pushRPCResponse(t, transport, listReq.ID, map[string]any{
		"resultType": "complete",
		"tools": []map[string]any{{
			"name":        "echo",
			"inputSchema": map[string]any{"type": "object"},
		}},
	})
	if result := awaitCall(t, listDone); result.err != nil || len(result.value.Tools) != 1 {
		t.Fatalf("modern tools/list = %+v, %v", result.value, result.err)
	}

	callDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "echo"}, CallOptions{})
	})
	callReq := decodeSentMessage(t, transport.nextSent(t))
	pushRPCResponse(t, transport, callReq.ID, map[string]any{"resultType": "complete", "content": []any{}})
	if result := awaitCall(t, callDone); result.err != nil || len(result.value.Content) != 0 {
		t.Fatalf("modern tools/call = %+v, %v", result.value, result.err)
	}

	// User-supplied _meta keys take precedence over the injected envelope.
	injected, err := client.injectModernEnvelope(json.RawMessage(
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"custom","traceparent":"00-abc"}}`,
	))
	if err != nil {
		t.Fatalf("injectModernEnvelope: %v", err)
	}
	var injectedObj struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if err := json.Unmarshal(injected, &injectedObj); err != nil {
		t.Fatalf("decode injected: %v", err)
	}
	if string(injectedObj.Meta[core.ProtocolVersionMetaKey]) != `"custom"` {
		t.Fatalf("user meta did not win: %s", injected)
	}
	if string(injectedObj.Meta["traceparent"]) != `"00-abc"` {
		t.Fatalf("custom meta lost: %s", injected)
	}
}

func TestAutoNegotiationFallbackAndVersionFailure(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	client := NewClient(transport, ClientOptions{NegotiationMode: NegotiationAuto})
	initDone := asyncCall(func() (struct{}, error) {
		return struct{}{}, client.Initialize(context.Background())
	})
	discover := decodeSentMessage(t, transport.nextSent(t))
	if discover.Method != "server/discover" {
		t.Fatalf("expected discover, got %s", discover.Method)
	}
	pushRPCError(t, transport, discover.ID, core.CodeMethodNotFound, "Method not found", nil)
	initialize := decodeSentMessage(t, transport.nextSent(t))
	if initialize.Method != "initialize" {
		t.Fatalf("expected legacy fallback initialize, got %s", initialize.Method)
	}
	var initParams core.InitializeParams
	if err := json.Unmarshal(initialize.Params, &initParams); err != nil {
		t.Fatalf("initialize params: %v", err)
	}
	if initParams.ProtocolVersion != core.LatestLegacyProtocolVersion {
		t.Fatalf("legacy initialize version = %q", initParams.ProtocolVersion)
	}
	pushRPCResponse(t, transport, initialize.ID, map[string]any{
		"protocolVersion": core.ProtocolVersion2025_03_26,
		"capabilities":    map[string]any{},
		"serverInfo":      map[string]any{"name": "legacy", "version": "1"},
	})
	notification := decodeSentMessage(t, transport.nextSent(t))
	if notification.Method != "notifications/initialized" {
		t.Fatalf("expected initialized notification, got %s", notification.Method)
	}
	if result := awaitCall(t, initDone); result.err != nil {
		t.Fatalf("fallback initialize: %v", result.err)
	}
	if client.Era() != "legacy" || client.ProtocolVersion() != core.ProtocolVersion2025_03_26 {
		t.Fatalf("fallback era=%q version=%q", client.Era(), client.ProtocolVersion())
	}
	_ = client.Close()

	// Authorization/HTTP failures never fall back to legacy initialize.
	authTransport := newFakeTransport(true)
	var authMessages []string
	authTransport.sendHook = func(_ context.Context, message []byte) error {
		authMessages = append(authMessages, string(message))
		return httpStatusError("send", http.StatusUnauthorized)
	}
	authClient := NewClient(authTransport, ClientOptions{NegotiationMode: NegotiationAuto})
	authErr := authClient.Initialize(context.Background())
	if authErr == nil || errorKindOf(t, authErr) != ErrorKindAuth {
		t.Fatalf("auth discover error = %v", authErr)
	}
	if len(authMessages) != 1 || !strings.Contains(authMessages[0], "server/discover") {
		t.Fatalf("auth failure should send only the probe: %v", authMessages)
	}
	_ = authClient.Close()

	// A JSON-RPC probe failure falls back to legacy negotiate in auto mode.
	rpcFallbackTransport := newFakeTransport(true)
	rpcFallbackClient := NewClient(rpcFallbackTransport, ClientOptions{NegotiationMode: NegotiationAuto})
	rpcFallbackDone := asyncCall(func() (struct{}, error) {
		return struct{}{}, rpcFallbackClient.Initialize(context.Background())
	})
	rpcProbe := decodeSentMessage(t, rpcFallbackTransport.nextSent(t))
	pushRPCError(t, rpcFallbackTransport, rpcProbe.ID, -32001, "unsupported", nil)
	rpcInitialize := decodeSentMessage(t, rpcFallbackTransport.nextSent(t))
	if rpcInitialize.Method != "initialize" {
		t.Fatalf("expected fallback initialize after JSON-RPC probe error, got %s", rpcInitialize.Method)
	}
	pushRPCResponse(t, rpcFallbackTransport, rpcInitialize.ID, map[string]any{
		"protocolVersion": core.ProtocolVersion2025_11_25,
		"capabilities":    map[string]any{},
		"serverInfo":      map[string]any{"name": "legacy", "version": "1"},
	})
	_ = decodeSentMessage(t, rpcFallbackTransport.nextSent(t)) // notifications/initialized
	if result := awaitCall(t, rpcFallbackDone); result.err != nil {
		t.Fatalf("rpc probe fallback: %v", result.err)
	}
	_ = rpcFallbackClient.Close()

	// Version mismatch is a protocol error.
	mismatchTransport := newFakeTransport(true)
	mismatchClient := NewClient(mismatchTransport, ClientOptions{NegotiationMode: NegotiationModern})
	mismatchDone := asyncCall(func() (struct{}, error) {
		return struct{}{}, mismatchClient.Initialize(context.Background())
	})
	mismatchProbe := decodeSentMessage(t, mismatchTransport.nextSent(t))
	pushRPCResponse(t, mismatchTransport, mismatchProbe.ID, map[string]any{
		"supportedVersions": []string{"2025-11-25"},
		"capabilities":      map[string]any{},
	})
	mismatchResult := awaitCall(t, mismatchDone)
	if mismatchResult.err == nil || errorKindOf(t, mismatchResult.err) != ErrorKindProtocol {
		t.Fatalf("version mismatch err = %v", mismatchResult.err)
	}
	_ = mismatchClient.Close()
}

func TestClientErrorsClassificationAndSanitization(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	client := initializeLegacyClient(t, transport, ClientOptions{})
	defer func() { _ = client.Close() }()

	// JSON-RPC protocol error keeps code and drops the server message.
	protoDone := asyncCall(func() (*core.ListToolsResult, error) {
		return client.ListTools(context.Background(), nil)
	})
	protoReq := decodeSentMessage(t, transport.nextSent(t))
	pushRPCError(
		t,
		transport,
		protoReq.ID,
		core.CodeInvalidParams,
		"bad api_key=super-secret-value https://user:pass@internal.example/x?token=tok123",
		nil,
	)
	protoResult := awaitCall(t, protoDone)
	mcpErr, ok := protoResult.err.(*Error)
	if !ok || mcpErr.Kind != ErrorKindProtocol || mcpErr.Code != core.CodeInvalidParams {
		t.Fatalf("protocol error = %#v", protoResult.err)
	}
	errorText := mcpErr.Error()
	for _, forbidden := range []string{"super-secret-value", "internal.example", "tok123", "user:pass", "bad "} {
		if strings.Contains(errorText, forbidden) {
			t.Fatalf("protocol error leaked %q: %s", forbidden, errorText)
		}
	}

	// Context deadline is a timeout.
	timeoutCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := client.ListTools(timeoutCtx, nil); err == nil || errorKindOf(t, err) != ErrorKindTimeout || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout err = %v", err)
	}
	// Consume the request the timed-out call sent.
	_ = decodeSentMessage(t, transport.nextSent(t))

	// Context cancellation is a canceled error.
	cancelCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := client.ListTools(cancelCtx, nil); err == nil || errorKindOf(t, err) != ErrorKindCanceled || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err = %v", err)
	}

	// Transport error is a network error without raw cause leakage.
	netTransport := newFakeTransport(true)
	netClient := initializeLegacyClient(t, netTransport, ClientOptions{})
	netTransport.sendHook = func(context.Context, []byte) error {
		return errors.New("dial tcp internal.example:443: token=top-secret")
	}
	_, netErr := netClient.ListTools(context.Background(), nil)
	if netErr == nil || errorKindOf(t, netErr) != ErrorKindNetwork {
		t.Fatalf("network err = %v", netErr)
	}
	if strings.Contains(netErr.Error(), "internal.example") || strings.Contains(netErr.Error(), "top-secret") {
		t.Fatalf("network error leaked cause: %v", netErr)
	}
	_ = netClient.Close()
}

func TestRedactorSanitize(t *testing.T) {
	t.Parallel()
	redactor := NewRedactor("configured-secret-value")
	input := "failed Bearer abc.def.ghi https://user:pass@internal.example/a?token=tok123 api_key=key123 configured-secret-value eyJabcde.fghij.klmno\nnext"
	out := redactor.Sanitize(input)
	for _, forbidden := range []string{"abc.def.ghi", "user:pass", "internal.example/a?token=tok123", "key123", "configured-secret-value", "eyJabcde"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("sanitized output still contains %q: %s", forbidden, out)
		}
	}
	if strings.ContainsAny(out, "\r\n") {
		t.Fatalf("control characters survived: %q", out)
	}
	if !strings.Contains(out, "[redacted]") {
		t.Fatalf("expected redaction marker: %s", out)
	}
}
