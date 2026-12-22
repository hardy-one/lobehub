package mcpbridge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	"github.com/hardy-one/lobehub-native/internal/gateway/device"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func fakeMCPServer(t *testing.T, hits *int) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if hits != nil {
			*hits++
		}
		mu.Unlock()
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "bad rpc", http.StatusBadRequest)
			return
		}
		if req.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_, _ = fmt.Fprintf(w,
				`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{"listChanged":true}},"serverInfo":{"name":"fake-mcp","version":"1.2.3"},"instructions":"use echo"}}`,
				string(req.ID))
		case "tools/list":
			_, _ = fmt.Fprintf(w,
				`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"echo","description":"Echo input","inputSchema":{"type":"object","properties":{"text":{"type":"string"}}}}]}}`,
				string(req.ID))
		default:
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"not found"}}`, string(req.ID))
		}
	}))
}

func localSSRFConfig(port string) ssrf.Config {
	prefix := netip.MustParsePrefix("127.0.0.1/32")
	return ssrf.Config{
		AllowPrivateIP: true,
		AllowPrefixes:  []netip.Prefix{prefix},
	}
}

func TestHandshakeHTTPCloudAndSSRFCutoff(t *testing.T) {
	transport := &http.Transport{}
	_ = transport
	hits := 0
	server := fakeMCPServer(t, &hits)
	defer server.Close()
	parsedHostPort := strings.TrimPrefix(server.URL, "http://")
	allow := localSSRFConfig(parsedHostPort)

	var seenAuth string
	recording := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		server.Config.Handler.ServeHTTP(w, r)
	}))
	defer recording.Close()

	session, err := Handshake(context.Background(), HandshakeRequest{
		ConnectionType:  ConnectionHTTP,
		Endpoint:        recording.URL + "/mcp",
		Headers:         map[string]string{"Authorization": "Bearer http-secret"},
		Secrets:         []string{"http-secret"},
		SSRFConfig:      &allow,
		NegotiationMode: mcp.NegotiationLegacy,
	})
	if err != nil {
		t.Fatalf("HTTP Handshake: %v", err)
	}
	if seenAuth != "Bearer http-secret" {
		t.Fatalf("Authorization header = %q", seenAuth)
	}
	if session.Result.ServerInfo.Name != "fake-mcp" || session.Result.ProtocolVersion != "2025-11-25" ||
		len(session.Result.Tools) != 1 || session.Result.Tools[0].Name != "echo" ||
		session.Result.Instructions != "use echo" {
		t.Fatalf("HTTP handshake result = %+v", session.Result)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Cloud handshake resolves endpoint/headers through the injected resolver.
	var resolvedTarget CloudTarget
	resolver := cloudResolverFunc(func(_ context.Context, target CloudTarget) (CloudEndpoint, error) {
		resolvedTarget = target
		return CloudEndpoint{
			Endpoint: recording.URL + "/mcp",
			Headers:  http.Header{"Authorization": {"Bearer cloud-secret"}},
		}, nil
	})
	cloudSession, err := Handshake(context.Background(), HandshakeRequest{
		ConnectionType:  ConnectionCloud,
		Cloud:           &CloudTarget{ConnectorID: "conn_1"},
		CloudResolver:   resolver,
		SSRFConfig:      &allow,
		NegotiationMode: mcp.NegotiationLegacy,
	})
	if err != nil {
		t.Fatalf("Cloud Handshake: %v", err)
	}
	if resolvedTarget.ConnectorID != "conn_1" || seenAuth != "Bearer cloud-secret" ||
		len(cloudSession.Result.Tools) != 1 {
		t.Fatalf("cloud handshake resolved=%+v auth=%q result=%+v", resolvedTarget, seenAuth, cloudSession.Result)
	}
	_ = cloudSession.Close()

	// Default SSRF policy blocks loopback destinations before any HTTP request.
	blockedHits := hits
	_, err = Handshake(context.Background(), HandshakeRequest{
		ConnectionType:  ConnectionHTTP,
		Endpoint:        server.URL + "/mcp",
		SSRFConfig:      &ssrf.Config{},
		NegotiationMode: mcp.NegotiationLegacy,
	})
	if err == nil || !strings.Contains(err.Error(), "SSRF") {
		t.Fatalf("expected SSRF refusal, got %v", err)
	}
	if hits != blockedHits {
		t.Fatalf("blocked endpoint was still contacted: %d -> %d", blockedHits, hits)
	}
}

type cloudResolverFunc func(context.Context, CloudTarget) (CloudEndpoint, error)

func (f cloudResolverFunc) ResolveCloud(ctx context.Context, target CloudTarget) (CloudEndpoint, error) {
	return f(ctx, target)
}

// fakeDeviceMCP acts as a fake device tunnel running a minimal MCP stdio
// server. It exercises DeviceTunnelRelay's framed RPCs end to end.
type fakeDeviceMCP struct {
	mu      sync.Mutex
	kinds   []string
	queue   chan []byte
	closed  chan struct{}
	once    sync.Once
	readErr error
}

func newFakeDeviceMCP() *fakeDeviceMCP {
	return &fakeDeviceMCP{
		queue:  make(chan []byte, 16),
		closed: make(chan struct{}),
	}
}

func (f *fakeDeviceMCP) Call(
	_ context.Context,
	_ device.Target,
	method string,
	params json.RawMessage,
	_ time.Duration,
) (device.RPCResult, error) {
	f.mu.Lock()
	f.kinds = append(f.kinds, method)
	f.mu.Unlock()
	switch method {
	case "mcp.stdio.open":
		return device.RPCResult{Success: true, Data: json.RawMessage(`{"sessionId":"sess-1"}`)}, nil
	case "mcp.stdio.write":
		var payload struct {
			SessionID  string `json:"sessionId"`
			DataBase64 string `json:"dataBase64"`
		}
		if err := json.Unmarshal(params, &payload); err != nil || payload.SessionID != "sess-1" {
			return device.RPCResult{Success: false, Error: "bad write"}, nil
		}
		raw, _ := base64.StdEncoding.DecodeString(payload.DataBase64)
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			f.handleClientLine([]byte(line))
		}
		return device.RPCResult{Success: true, Data: json.RawMessage(`{}`)}, nil
	case "mcp.stdio.read":
		select {
		case line := <-f.queue:
			data, _ := json.Marshal(map[string]any{
				"dataBase64": base64.StdEncoding.EncodeToString(line),
				"eof":        false,
			})
			return device.RPCResult{Success: true, Data: data}, nil
		case <-f.closed:
			return device.RPCResult{Success: true, Data: json.RawMessage(`{"eof":true}`)}, nil
		case <-time.After(3 * time.Second):
			return device.RPCResult{Success: true, Data: json.RawMessage(`{"eof":true}`)}, nil
		}
	case "mcp.stdio.close":
		f.close()
		return device.RPCResult{Success: true, Data: json.RawMessage(`{}`)}, nil
	default:
		return device.RPCResult{Success: false, Error: "unknown method"}, nil
	}
}

func (f *fakeDeviceMCP) close() {
	f.once.Do(func() { close(f.closed) })
}

func (f *fakeDeviceMCP) handleClientLine(line []byte) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	if req.Method == "notifications/initialized" || len(req.ID) == 0 {
		return
	}
	var response string
	switch req.Method {
	case "initialize":
		response = fmt.Sprintf(
			`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"device-mcp","version":"1.0.0"}}}`,
			string(req.ID))
	case "tools/list":
		response = fmt.Sprintf(
			`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"remote_tool","inputSchema":{"type":"object"}}]}}`,
			string(req.ID))
	default:
		response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"missing"}}`, string(req.ID))
	}
	f.queue <- append([]byte(response), '\n')
}

func TestHandshakeDeviceTunnelStdio(t *testing.T) {
	fake := newFakeDeviceMCP()
	relay := NewDeviceTunnelRelay(fake)
	session, err := Handshake(context.Background(), HandshakeRequest{
		ConnectionType: ConnectionStdio,
		Stdio: &mcp.DeviceStdioRequest{
			UserID:   "user-1",
			DeviceID: "dev-1",
			Command:  "mcp-server",
			Args:     []string{"--stdio"},
		},
		StdioRelay: relay,
	})
	if err != nil {
		t.Fatalf("stdio Handshake: %v", err)
	}
	if session.Result.ServerInfo.Name != "device-mcp" ||
		len(session.Result.Tools) != 1 || session.Result.Tools[0].Name != "remote_tool" {
		t.Fatalf("stdio handshake result = %+v", session.Result)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	fake.mu.Lock()
	methods := append([]string(nil), fake.kinds...)
	fake.mu.Unlock()
	joined := strings.Join(methods, ",")
	for _, want := range []string{"mcp.stdio.open", "mcp.stdio.write", "mcp.stdio.read", "mcp.stdio.close"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("device relay methods %s missing %s", joined, want)
		}
	}
	// Missing relay/device id fails closed.
	if _, err := Handshake(context.Background(), HandshakeRequest{
		ConnectionType: ConnectionStdio,
		Stdio:          &mcp.DeviceStdioRequest{UserID: "u", DeviceID: "d", Command: "x"},
	}); err == nil {
		t.Fatal("stdio handshake without relay succeeded")
	}
	if _, err := relay.OpenStdio(context.Background(), mcp.DeviceStdioRequest{UserID: "u", Command: "x"}); err == nil {
		t.Fatal("OpenStdio without device id succeeded")
	}
}

var _ = net.Listen
