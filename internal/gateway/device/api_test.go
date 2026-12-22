package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type recordingAuthorizer struct {
	mu    sync.Mutex
	calls []string
	deny  bool
}

func (a *recordingAuthorizer) Authorize(
	_ context.Context,
	actor RequestActor,
	target Identity,
	operation string,
) error {
	a.mu.Lock()
	a.calls = append(a.calls, operation)
	a.mu.Unlock()
	if a.deny || actor.UserID == "" || target.DeviceID == "" {
		return ErrForbidden
	}
	if target.WorkspaceID != "" && actor.WorkspaceID != target.WorkspaceID {
		return ErrForbidden
	}
	return nil
}

type fakeTicketIssuer struct {
	grant DeviceTicketGrant
}

func (i *fakeTicketIssuer) Issue(_ context.Context, grant DeviceTicketGrant) (string, bool, error) {
	i.grant = grant
	return "ticket-1", true, nil
}

func startFakeDevice(
	t *testing.T,
	identity Identity,
	handler func(rpcRequestMessage) RPCResult,
) (*Registry, *Connection) {
	t.Helper()
	registry := NewRegistry()
	conn := newConnection(identity, registry, 16)
	registry.Register(conn)
	go func() {
		for {
			select {
			case payload := <-conn.outbound():
				var request rpcRequestMessage
				if json.Unmarshal(payload, &request) != nil || request.Type != "rpc_request" {
					continue
				}
				conn.resolve(rpcResponseMessage{
					Type:      "rpc_response",
					RequestID: request.RequestID,
					Result:    handler(request),
				})
			case <-conn.Done():
				return
			}
		}
	}()
	t.Cleanup(func() { registry.CloseAll(nil) })
	return registry, conn
}

func newTestAPI(
	t *testing.T,
	registry *Registry,
	authorizer *recordingAuthorizer,
	issuer TicketIssuer,
) *httptest.Server {
	t.Helper()
	api, err := NewAPI(
		registry,
		WithHTTPAuthenticator(func(_ context.Context, req *http.Request) (RequestActor, error) {
			userID := req.Header.Get("X-Test-User")
			if userID == "" {
				return RequestActor{}, errors.New("no user")
			}
			return RequestActor{
				UserID:      userID,
				WorkspaceID: req.Header.Get("X-Test-Workspace"),
			}, nil
		}),
		WithAuthorizer(authorizer),
		WithTicketIssuer(issuer),
	)
	if err != nil {
		t.Fatalf("NewAPI: %v", err)
	}
	mux := http.NewServeMux()
	api.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func doDeviceRequest(
	t *testing.T,
	method, url string,
	body any,
) (*http.Response, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		payload, _ := json.Marshal(body)
		reader = bytes.NewReader(payload)
	}
	req, _ := http.NewRequest(method, url, reader)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", "user_1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp, decoded
}

func TestDeviceAPIShellGitFilesAndPTYRoutes(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	registry, conn := startFakeDevice(t, Identity{
		UserID:       "user_1",
		DeviceID:     "dev_1",
		ConnectionID: "conn_1",
		Channel:      "cli",
	}, func(request rpcRequestMessage) RPCResult {
		mu.Lock()
		methods = append(methods, request.Method)
		mu.Unlock()
		switch request.Method {
		case "runCommand":
			return RPCResult{Success: true, Data: json.RawMessage(`{"content":"hi"}`)}
		case "createTerminalSession":
			return RPCResult{Success: true, Data: json.RawMessage(`{"id":"pty_1"}`)}
		case "readTerminal":
			return RPCResult{Success: true, Data: json.RawMessage(`{"cursor":1,"data":"hello"}`)}
		default:
			return RPCResult{Success: true, Data: json.RawMessage(`{"ok":true}`)}
		}
	})
	_ = conn
	authorizer := &recordingAuthorizer{}
	issuer := &fakeTicketIssuer{}
	server := newTestAPI(t, registry, authorizer, issuer)

	resp, decoded := doDeviceRequest(t, http.MethodPost, server.URL+"/api/device/exec", map[string]any{
		"deviceId": "dev_1",
		"command":  "echo hi",
		"cwd":      "/tmp",
	})
	if resp.StatusCode != http.StatusOK || decoded["success"] != true {
		t.Fatalf("exec = %d %+v", resp.StatusCode, decoded)
	}

	resp, _ = doDeviceRequest(t, http.MethodPost, server.URL+"/api/device/git/read", map[string]any{
		"deviceId": "dev_1",
		"method":   "gitBranch",
		"params":   map[string]any{"path": "/repo"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("git read status = %d", resp.StatusCode)
	}
	resp, _ = doDeviceRequest(t, http.MethodPost, server.URL+"/api/device/git/read", map[string]any{
		"deviceId": "dev_1",
		"method":   "checkoutGitBranch",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("git read write-method status = %d", resp.StatusCode)
	}
	resp, _ = doDeviceRequest(t, http.MethodPost, server.URL+"/api/device/git/write", map[string]any{
		"deviceId": "dev_1",
		"method":   "checkoutGitBranch",
		"params":   map[string]any{"path": "/repo", "branch": "main"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("git write status = %d", resp.StatusCode)
	}
	resp, _ = doDeviceRequest(t, http.MethodPost, server.URL+"/api/device/files", map[string]any{
		"deviceId": "dev_1",
		"method":   "getProjectFileIndex",
		"params":   map[string]any{"scope": "/repo"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("files status = %d", resp.StatusCode)
	}

	resp, _ = doDeviceRequest(t, http.MethodPost, server.URL+"/api/device/pty", map[string]any{
		"deviceId": "dev_1",
		"cwd":      "/repo",
		"cols":     80,
		"rows":     24,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pty create status = %d", resp.StatusCode)
	}
	for _, path := range []string{
		"/api/device/pty/pty_1/input",
		"/api/device/pty/pty_1/resize",
	} {
		resp, _ = doDeviceRequest(t, http.MethodPost, server.URL+path, map[string]any{
			"deviceId": "dev_1",
			"data":     "ls\n",
			"cols":     100,
			"rows":     30,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", path, resp.StatusCode)
		}
	}
	resp, _ = doDeviceRequest(
		t,
		http.MethodGet,
		server.URL+"/api/device/pty/pty_1?deviceId=dev_1&cursor=0",
		nil,
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pty read status = %d", resp.StatusCode)
	}
	resp, _ = doDeviceRequest(
		t,
		http.MethodDelete,
		server.URL+"/api/device/pty/pty_1?deviceId=dev_1",
		nil,
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pty close status = %d", resp.StatusCode)
	}

	resp, decoded = doDeviceRequest(t, http.MethodGet, server.URL+"/api/device/status", nil)
	if resp.StatusCode != http.StatusOK || decoded["online"] != true {
		t.Fatalf("status = %d %+v", resp.StatusCode, decoded)
	}
	resp, decoded = doDeviceRequest(t, http.MethodPost, server.URL+"/api/device/tickets", map[string]any{
		"deviceId": "dev_1",
	})
	if resp.StatusCode != http.StatusOK || decoded["ticket"] != "ticket-1" {
		t.Fatalf("ticket = %d %+v", resp.StatusCode, decoded)
	}
	if issuer.grant.DeviceID != "dev_1" || issuer.grant.UserID != "user_1" {
		t.Fatalf("issued grant = %+v", issuer.grant)
	}
	mu.Lock()
	defer mu.Unlock()
	expected := []string{
		"runCommand",
		"gitBranch",
		"checkoutGitBranch",
		"getProjectFileIndex",
		"createTerminalSession",
		"writeTerminal",
		"resizeTerminal",
		"readTerminal",
		"closeTerminal",
	}
	if len(methods) != len(expected) {
		t.Fatalf("methods = %v, want %v", methods, expected)
	}
	for i := range expected {
		if methods[i] != expected[i] {
			t.Fatalf("methods = %v, want %v", methods, expected)
		}
	}
}

func TestDeviceAPIPTYStream(t *testing.T) {
	written := make(chan string, 1)
	registry, _ := startFakeDevice(t, Identity{
		UserID:       "user_1",
		DeviceID:     "dev_1",
		ConnectionID: "conn_1",
	}, func(request rpcRequestMessage) RPCResult {
		if request.Method == "writeTerminal" {
			var params struct {
				Data string `json:"data"`
			}
			_ = json.Unmarshal(request.Params, &params)
			written <- params.Data
			return RPCResult{Success: true}
		}
		return RPCResult{Success: true, Data: json.RawMessage(`{"cursor":1,"data":"hello"}`)}
	})
	server := newTestAPI(t, registry, &recordingAuthorizer{}, &fakeTicketIssuer{})
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") +
		"/api/device/pty/sess_1/stream?deviceId=dev_1"
	headers := http.Header{"X-Test-User": {"user_1"}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("Dial PTY stream: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var frame map[string]any
	if err := conn.ReadJSON(&frame); err != nil {
		t.Fatalf("read PTY frame: %v", err)
	}
	if frame["type"] != "terminal" {
		t.Fatalf("PTY frame = %+v", frame)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("ls\n")); err != nil {
		t.Fatalf("write PTY input: %v", err)
	}
	select {
	case data := <-written:
		if data != "ls\n" {
			t.Fatalf("written data = %q", data)
		}
	case <-time.After(time.Second):
		t.Fatal("PTY input was not forwarded")
	}
}

func TestDeviceAPIRequiresAuthentication(t *testing.T) {
	registry, _ := startFakeDevice(t, Identity{
		UserID:   "user_1",
		DeviceID: "dev_1",
	}, func(rpcRequestMessage) RPCResult { return RPCResult{Success: true} })
	server := newTestAPI(t, registry, &recordingAuthorizer{}, &fakeTicketIssuer{})
	resp, err := http.Get(server.URL + "/api/device/status")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}
