package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

type recordedHTTPRequest struct {
	method        string
	path          string
	authorization string
	sessionID     string
	protocol      string
	accept        string
	body          string
}

func TestStreamableHTTPTransportJSONHeadersAndErrors(t *testing.T) {
	t.Parallel()
	var (
		mu       sync.Mutex
		requests []recordedHTTPRequest
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		messages, err := core.DecodeMessages(body)
		if err != nil || len(messages) != 1 {
			http.Error(writer, "bad rpc", http.StatusBadRequest)
			return
		}
		message := messages[0]
		mu.Lock()
		requests = append(requests, recordedHTTPRequest{
			method:        message.Method,
			path:          request.URL.Path,
			authorization: request.Header.Get("Authorization"),
			sessionID:     request.Header.Get("Mcp-Session-Id"),
			protocol:      request.Header.Get("MCP-Protocol-Version"),
			accept:        request.Header.Get("Accept"),
			body:          string(body),
		})
		mu.Unlock()
		if request.Method != http.MethodPost {
			http.Error(writer, "method", http.StatusMethodNotAllowed)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		switch message.Method {
		case "initialize":
			writer.Header().Set("Mcp-Session-Id", "session-abc")
			_, _ = writer.Write([]byte(fmt.Sprintf(
				`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{"listChanged":true}},"serverInfo":{"name":"fixture","version":"1"}}}`,
				message.ID,
			)))
		case "notifications/initialized":
			writer.WriteHeader(http.StatusAccepted)
		case "tools/list":
			_, _ = writer.Write([]byte(fmt.Sprintf(
				`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}}`,
				message.ID,
			)))
		case "tools/call":
			var params map[string]json.RawMessage
			_ = json.Unmarshal(message.Params, &params)
			var name string
			_ = json.Unmarshal(params["name"], &name)
			switch name {
			case "echo":
				_, _ = writer.Write([]byte(fmt.Sprintf(
					`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"http:ok"}]}}`,
					message.ID,
				)))
			case "auth_error":
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusUnauthorized)
				_, _ = writer.Write([]byte(`{"error":"Bearer upstream-secret-token"}`))
			case "server_error":
				writer.WriteHeader(http.StatusInternalServerError)
				_, _ = writer.Write([]byte(`{"error":"internal stack trace secret"}`))
			case "malformed":
				_, _ = writer.Write([]byte(`{not-json`))
			case "slow":
				select {
				case <-request.Context().Done():
				case <-time.After(2 * time.Second):
				}
			default:
				_, _ = writer.Write([]byte(fmt.Sprintf(
					`{"jsonrpc":"2.0","id":%s,"error":{"code":-32602,"message":"bad secret-token"}}`,
					message.ID,
				)))
			}
		default:
			writer.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	transport, err := NewStreamableHTTPTransport(HTTPTransportOptions{
		Endpoint: server.URL + "/mcp",
		Headers:  http.Header{"Authorization": {"Bearer test-token"}},
	})
	if err != nil {
		t.Fatalf("NewStreamableHTTPTransport: %v", err)
	}
	client := NewClient(transport, ClientOptions{NegotiationMode: NegotiationLegacy})
	defer func() { _ = client.Close() }()
	if err := client.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	list, err := client.ListTools(context.Background(), nil)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != "echo" {
		t.Fatalf("ListTools = %+v, %v", list, err)
	}
	call, err := client.CallTool(context.Background(), core.CallToolParams{Name: "echo"}, CallOptions{})
	if err != nil || len(call.Content) != 1 || call.Content[0].Text != "http:ok" {
		t.Fatalf("CallTool = %+v, %v", call, err)
	}

	mu.Lock()
	seen := append([]recordedHTTPRequest(nil), requests...)
	mu.Unlock()
	if len(seen) < 4 {
		t.Fatalf("expected >=4 requests, got %d: %+v", len(seen), seen)
	}
	if seen[0].method != "initialize" || seen[0].authorization != "Bearer test-token" || !strings.Contains(seen[0].accept, "text/event-stream") {
		t.Fatalf("initialize request: %+v", seen[0])
	}
	if seen[0].sessionID != "" || seen[0].protocol != "" {
		t.Fatalf("pre-negotiation headers: %+v", seen[0])
	}
	for _, entry := range seen[1:] {
		if entry.authorization != "Bearer test-token" {
			t.Fatalf("missing auth on %+v", entry)
		}
		if entry.sessionID != "session-abc" || entry.protocol != core.ProtocolVersion2025_11_25 {
			t.Fatalf("missing session/protocol on %+v", entry)
		}
	}

	// HTTP 401 maps to auth and never leaks the body.
	_, authErr := client.CallTool(context.Background(), core.CallToolParams{Name: "auth_error"}, CallOptions{})
	if authErr == nil || errorKindOf(t, authErr) != ErrorKindAuth || strings.Contains(authErr.Error(), "upstream-secret-token") {
		t.Fatalf("auth error = %v", authErr)
	}
	// HTTP 500 maps to protocol with the HTTP status code.
	_, serverErr := client.CallTool(context.Background(), core.CallToolParams{Name: "server_error"}, CallOptions{})
	if serverErr == nil || errorKindOf(t, serverErr) != ErrorKindProtocol || strings.Contains(serverErr.Error(), "stack trace") {
		t.Fatalf("server error = %v", serverErr)
	}
	var mcpErr *Error
	if errors.As(serverErr, &mcpErr); mcpErr.Code != http.StatusInternalServerError {
		t.Fatalf("server error code = %d", mcpErr.Code)
	}
	// Malformed JSON maps to protocol.
	_, malformedErr := client.CallTool(context.Background(), core.CallToolParams{Name: "malformed"}, CallOptions{})
	if malformedErr == nil || errorKindOf(t, malformedErr) != ErrorKindProtocol {
		t.Fatalf("malformed error = %v", malformedErr)
	}
	// Request timeout maps to timeout.
	timeoutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, timeoutErr := client.CallTool(timeoutCtx, core.CallToolParams{Name: "slow"}, CallOptions{})
	if timeoutErr == nil || errorKindOf(t, timeoutErr) != ErrorKindTimeout {
		t.Fatalf("timeout error = %v", timeoutErr)
	}
	// JSON-RPC error drops server message.
	_, rpcErr := client.CallTool(context.Background(), core.CallToolParams{Name: "rpc_error"}, CallOptions{})
	if rpcErr == nil || errorKindOf(t, rpcErr) != ErrorKindProtocol || strings.Contains(rpcErr.Error(), "secret-token") {
		t.Fatalf("rpc error = %v", rpcErr)
	}
}

func TestStreamableHTTPSSEBidirectionalElicitation(t *testing.T) {
	t.Parallel()
	var (
		mu             sync.Mutex
		clientReplyRaw []byte
		replyActions   []string
		replySeen      = make(chan struct{}, 1)
		callCount      int
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		messages, err := core.DecodeMessages(body)
		if err != nil || len(messages) != 1 {
			http.Error(writer, "bad", http.StatusBadRequest)
			return
		}
		message := messages[0]
		if message.Kind == core.MessageKindResponse {
			mu.Lock()
			clientReplyRaw = append([]byte(nil), body...)
			mu.Unlock()
			select {
			case replySeen <- struct{}{}:
			default:
			}
			writer.WriteHeader(http.StatusAccepted)
			return
		}
		switch message.Method {
		case "initialize":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(fmt.Sprintf(
				`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"sse-fixture","version":"1"}}}`,
				message.ID,
			)))
		case "notifications/initialized":
			writer.WriteHeader(http.StatusAccepted)
		case "tools/call":
			mu.Lock()
			callCount++
			current := callCount
			mu.Unlock()
			writer.Header().Set("Content-Type", "text/event-stream")
			writer.WriteHeader(http.StatusOK)
			flusher, _ := writer.(http.Flusher)
			if flusher != nil {
				flusher.Flush()
			}
			if current == 2 {
				// The second tool call is a decline round; still send a fresh
				// legacy elicitation request and let the server decide the final text.
			}
			reqParams := `{"mode":"form","message":"Label?","requestedSchema":{"type":"object","properties":{"label":{"type":"string","minLength":2}},"required":["label"]}}`
			_, _ = fmt.Fprintf(writer, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":\"srv-%d\",\"method\":\"elicitation/create\",\"params\":%s}\n\n", current, reqParams)
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-replySeen:
			case <-request.Context().Done():
				return
			case <-time.After(3 * time.Second):
				return
			}
			mu.Lock()
			reply := append([]byte(nil), clientReplyRaw...)
			mu.Unlock()
			replyMessages, _ := core.DecodeMessages(reply)
			action := ""
			if len(replyMessages) == 1 && replyMessages[0].Error == nil {
				var result struct {
					Action string `json:"action"`
				}
				_ = json.Unmarshal(replyMessages[0].Result, &result)
				action = result.Action
			}
			mu.Lock()
			replyActions = append(replyActions, action)
			mu.Unlock()
			text := "saved:" + action
			if current == 2 {
				text = "declined-round"
			}
			_, _ = fmt.Fprintf(writer, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"content\":[{\"type\":\"text\",\"text\":%q}]}}\n\n", message.ID, text)
			if flusher != nil {
				flusher.Flush()
			}
		default:
			http.Error(writer, "unknown", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	transport, err := NewStreamableHTTPTransport(HTTPTransportOptions{Endpoint: server.URL + "/mcp"})
	if err != nil {
		t.Fatalf("NewStreamableHTTPTransport: %v", err)
	}
	pendingCh := make(chan PendingElicitation, 4)
	service := NewElicitationService(ElicitationServiceOptions{
		OnPending: func(pending PendingElicitation) {
			pendingCh <- pending
		},
	})
	client := NewClient(transport, ClientOptions{
		NegotiationMode:    NegotiationLegacy,
		ElicitationEnabled: true,
		Elicitation:        service,
	})
	defer func() { _ = client.Close() }()
	if err := client.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	callDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "form"}, CallOptions{
			Interactive: true,
		})
	})
	pending := waitPending(t, pendingCh)
	if pending.Kind != ElicitationKindLegacyRequest || pending.Requests["input"].Message != "Label?" {
		t.Fatalf("unexpected pending: %+v", pending)
	}
	encodedPending, _ := json.Marshal(pending)
	if strings.Contains(string(encodedPending), "requestState") {
		t.Fatalf("pending projection leaked requestState: %s", encodedPending)
	}
	if _, err := service.Resolve(context.Background(), pending.ID, "res-1", map[string]core.ElicitResult{
		"input": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "hello"}},
	}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	result := awaitCall(t, callDone)
	if result.err != nil || len(result.value.Content) != 1 || result.value.Content[0].Text != "saved:accept" {
		t.Fatalf("interactive call = %+v, %v", result.value, result.err)
	}
	mu.Lock()
	replyRaw := append([]byte(nil), clientReplyRaw...)
	mu.Unlock()
	replyMessages, err := core.DecodeMessages(replyRaw)
	if err != nil || len(replyMessages) != 1 {
		t.Fatalf("client reply %s: %v", replyRaw, err)
	}
	var replyResult core.ElicitResult
	if err := json.Unmarshal(replyMessages[0].Result, &replyResult); err != nil {
		t.Fatalf("reply result: %v", err)
	}
	if replyResult.Action != core.ElicitActionAccept || replyResult.Content["label"] != "hello" {
		t.Fatalf("reply = %+v", replyResult)
	}

	// Decline round: the server receives decline and keeps its terminal state.
	declineDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "form-decline"}, CallOptions{Interactive: true})
	})
	declinedPending := waitPending(t, pendingCh)
	if _, err := service.Resolve(context.Background(), declinedPending.ID, "res-2", map[string]core.ElicitResult{
		"input": {Action: core.ElicitActionDecline},
	}); err != nil {
		t.Fatalf("Resolve decline: %v", err)
	}
	declineResult := awaitCall(t, declineDone)
	if declineResult.err != nil || declineResult.value.Content[0].Text != "declined-round" {
		t.Fatalf("decline call = %+v, %v", declineResult.value, declineResult.err)
	}
	stored, err := service.Get(context.Background(), declinedPending.ID)
	if err != nil || stored.Status != ElicitationStatusDeclined {
		t.Fatalf("declined state = %+v, %v", stored, err)
	}
	mu.Lock()
	actions := append([]string(nil), replyActions...)
	mu.Unlock()
	if len(actions) != 2 || actions[0] != "accept" || actions[1] != "decline" {
		t.Fatalf("server received actions %v", actions)
	}
}

func waitPending(t *testing.T, ch <-chan PendingElicitation) PendingElicitation {
	t.Helper()
	select {
	case pending := <-ch:
		return pending
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for pending elicitation")
		return PendingElicitation{}
	}
}

func TestStreamableHTTPTransportSSEParser(t *testing.T) {
	t.Parallel()
	stream := ": comment\r\n\r\nevent: message\ndata: {\"jsonrpc\":\"2.0\",\ndata: \"id\":1,\"result\":{}}\n\n"
	parser := newSSEParser(bufio.NewReader(strings.NewReader(stream)), 1024)
	event, err := parser.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if event.Event != "message" || event.Data != "{\"jsonrpc\":\"2.0\",\n\"id\":1,\"result\":{}}" {
		t.Fatalf("event = %+v", event)
	}
	if _, err := parser.Next(); err != io.EOF {
		t.Fatalf("expected EOF, got %v", err)
	}
}
