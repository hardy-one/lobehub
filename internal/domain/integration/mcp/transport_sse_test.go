package mcp

import (
	"context"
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

func TestSSETransportLegacyFlow(t *testing.T) {
	t.Parallel()
	type sseRecord struct {
		method        string
		authorization string
		protocol      string
	}
	var (
		mu       sync.Mutex
		records  []sseRecord
		messages = make(chan string, 32)
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/sse":
			if !strings.Contains(request.Header.Get("Accept"), "text/event-stream") {
				http.Error(writer, "missing accept", http.StatusBadRequest)
				return
			}
			if request.Header.Get("Authorization") != "Bearer sse-token" {
				http.Error(writer, "missing auth", http.StatusUnauthorized)
				return
			}
			writer.Header().Set("Content-Type", "text/event-stream")
			writer.WriteHeader(http.StatusOK)
			flusher, _ := writer.(http.Flusher)
			if flusher != nil {
				flusher.Flush()
			}
			// Delay the endpoint event so Send exercises readiness waiting.
			time.Sleep(15 * time.Millisecond)
			_, _ = io.WriteString(writer, "event: endpoint\ndata: /messages?sessionId=sse-session\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			for {
				select {
				case message := <-messages:
					_, _ = fmt.Fprintf(writer, "event: message\ndata: %s\n\n", message)
					if flusher != nil {
						flusher.Flush()
					}
				case <-request.Context().Done():
					return
				}
			}
		case "/messages":
			body, _ := io.ReadAll(request.Body)
			decoded, err := core.DecodeMessages(body)
			if err != nil || len(decoded) != 1 {
				http.Error(writer, "bad rpc", http.StatusBadRequest)
				return
			}
			message := decoded[0]
			mu.Lock()
			records = append(records, sseRecord{
				method:        message.Method,
				authorization: request.Header.Get("Authorization"),
				protocol:      request.Header.Get("MCP-Protocol-Version"),
			})
			mu.Unlock()
			writer.WriteHeader(http.StatusAccepted)
			switch message.Method {
			case "initialize":
				messages <- fmt.Sprintf(
					`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"sse-fixture","version":"1"}}}`,
					message.ID,
				)
			case "notifications/initialized":
			case "tools/list":
				messages <- fmt.Sprintf(
					`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}}`,
					message.ID,
				)
			case "tools/call":
				messages <- fmt.Sprintf(
					`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"sse:ok"}]}}`,
					message.ID,
				)
			}
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	transport, err := NewSSETransport(SSETransportOptions{
		Endpoint: server.URL + "/sse",
		Headers:  http.Header{"Authorization": {"Bearer sse-token"}},
	})
	if err != nil {
		t.Fatalf("NewSSETransport: %v", err)
	}
	client := NewClient(transport, ClientOptions{NegotiationMode: NegotiationLegacy})
	defer func() { _ = client.Close() }()
	if err := client.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	if client.ProtocolVersion() != core.ProtocolVersion2025_06_18 {
		t.Fatalf("protocol version = %q", client.ProtocolVersion())
	}
	tools, err := client.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "echo" {
		t.Fatalf("ListTools = %+v, %v", tools, err)
	}
	result, err := client.CallTool(context.Background(), core.CallToolParams{Name: "echo"}, CallOptions{})
	if err != nil || len(result.Content) != 1 || result.Content[0].Text != "sse:ok" {
		t.Fatalf("CallTool = %+v, %v", result, err)
	}

	mu.Lock()
	copied := append([]sseRecord(nil), records...)
	mu.Unlock()
	if len(copied) < 4 {
		t.Fatalf("expected 4 requests, got %+v", copied)
	}
	for index, record := range copied {
		if record.authorization != "Bearer sse-token" {
			t.Fatalf("request %d missing auth: %+v", index, record)
		}
	}
	if copied[0].protocol != "" {
		t.Fatalf("initialize should not carry negotiated protocol header: %+v", copied[0])
	}
	for _, record := range copied[1:] {
		if record.protocol != core.ProtocolVersion2025_06_18 {
			t.Fatalf("missing negotiated protocol header: %+v", record)
		}
	}
}

func TestSSETransportRejectsCrossOriginEndpoint(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		writer.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(writer, "event: endpoint\ndata: https://evil.example/messages\n\n")
		flusher, _ := writer.(http.Flusher)
		if flusher != nil {
			flusher.Flush()
		}
		<-request.Context().Done()
	}))
	defer server.Close()

	transport, err := NewSSETransport(SSETransportOptions{Endpoint: server.URL + "/sse"})
	if err != nil {
		t.Fatalf("NewSSETransport: %v", err)
	}
	defer func() { _ = transport.Close() }()
	sendErr := transport.Send(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if sendErr == nil || errorKindOf(t, sendErr) != ErrorKindProtocol {
		t.Fatalf("cross-origin endpoint err = %v", sendErr)
	}
}

func TestSSETransportRejectsHTTPErrorWithoutBodyLeak(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(writer, `Bearer sse-body-secret`)
	}))
	defer server.Close()

	_, err := NewSSETransport(SSETransportOptions{Endpoint: server.URL + "/sse"})
	if err == nil || errorKindOf(t, err) != ErrorKindAuth {
		t.Fatalf("expected auth error, got %v", err)
	}
	if strings.Contains(err.Error(), "sse-body-secret") {
		t.Fatalf("error leaked body: %v", err)
	}
}

func TestSSETransportStreamCloseFailsPendingRequest(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/sse" {
			writer.Header().Set("Content-Type", "text/event-stream")
			writer.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(writer, "event: endpoint\ndata: /messages\n\n")
			flusher, _ := writer.(http.Flusher)
			if flusher != nil {
				flusher.Flush()
			}
			return
		}
		writer.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	transport, err := NewSSETransport(SSETransportOptions{Endpoint: server.URL + "/sse"})
	if err != nil {
		t.Fatalf("NewSSETransport: %v", err)
	}
	client := NewClient(transport, ClientOptions{NegotiationMode: NegotiationLegacy})
	defer func() { _ = client.Close() }()
	initErr := client.Initialize(context.Background())
	if initErr == nil || errorKindOf(t, initErr) != ErrorKindNetwork {
		t.Fatalf("expected network error after stream close, got %v", initErr)
	}
}
