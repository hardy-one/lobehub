package device

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	gatewayv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/gateway/v1"
)

type fakeDeviceAuth struct {
	identity Identity
	err      error
}

func (f fakeDeviceAuth) Authenticate(
	_ context.Context,
	message authMessage,
	params ConnectParams,
) (*Identity, error) {
	if f.err != nil || message.Token != "good-token" {
		return nil, ErrUnauthorized
	}
	identity := f.identity
	identity.DeviceID = firstNonEmpty(params.DeviceID, message.DeviceID)
	identity.UserID = firstNonEmpty(params.UserID, message.UserID)
	identity.WorkspaceID = firstNonEmpty(params.WorkspaceID, message.WorkspaceID)
	identity.ConnectionID = firstNonEmpty(params.ConnectionID, message.ConnectionID)
	identity.Channel = firstNonEmpty(params.Channel, message.Channel)
	return &identity, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func TestWSTunnelAuthHeartbeatRPCAndDisconnect(t *testing.T) {
	registry := NewRegistry()
	wsHandler, err := NewWSHandler(fakeDeviceAuth{identity: Identity{UserID: "user_1"}}, registry)
	if err != nil {
		t.Fatalf("NewWSHandler: %v", err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /ws", wsHandler)
	server := httptest.NewServer(mux)
	defer server.Close()

	url := "ws" + strings.TrimPrefix(server.URL, "http") +
		"/ws?deviceId=dev_1&connectionId=conn_1&userId=user_1&channel=cli"
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]any{
		"type":      "auth",
		"token":     "good-token",
		"tokenType": "jwt",
	}); err != nil {
		t.Fatalf("write auth: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var authReply map[string]any
	if err := conn.ReadJSON(&authReply); err != nil {
		t.Fatalf("read auth reply: %v", err)
	}
	if authReply["type"] != "auth_success" {
		t.Fatalf("auth reply = %+v", authReply)
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat"}); err != nil {
		t.Fatalf("write heartbeat: %v", err)
	}
	if err := conn.ReadJSON(&authReply); err != nil || authReply["type"] != "heartbeat_ack" {
		t.Fatalf("heartbeat reply = %+v, %v", authReply, err)
	}

	online, err := registry.Find(Target{UserID: "user_1", DeviceID: "dev_1", Channel: "cli"})
	if err != nil {
		t.Fatalf("Find online: %v", err)
	}
	resultCh := make(chan RPCResult, 1)
	errCh := make(chan error, 1)
	go func() {
		result, callErr := online.Call(
			context.Background(),
			"runCommand",
			json.RawMessage(`{"command":"echo hi"}`),
			time.Second,
		)
		if callErr != nil {
			errCh <- callErr
			return
		}
		resultCh <- result
	}()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	_, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read rpc_request: %v", err)
	}
	var request rpcRequestMessage
	if err := json.Unmarshal(payload, &request); err != nil {
		t.Fatalf("decode rpc_request: %v", err)
	}
	if request.Type != "rpc_request" || request.Method != "runCommand" {
		t.Fatalf("request = %+v", request)
	}
	if err := conn.WriteJSON(rpcResponseMessage{
		Type:      "rpc_response",
		RequestID: request.RequestID,
		Result: RPCResult{
			Success: true,
			Data:    json.RawMessage(`{"output":"hi"}`),
		},
	}); err != nil {
		t.Fatalf("write rpc_response: %v", err)
	}
	select {
	case result := <-resultCh:
		if !result.Success || string(result.Data) != `{"output":"hi"}` {
			t.Fatalf("rpc result = %+v", result)
		}
	case err := <-errCh:
		t.Fatalf("Call: %v", err)
	case <-time.After(time.Second):
		t.Fatal("Call did not receive the device response")
	}
	_ = conn.Close()
	deadline := time.Now().Add(time.Second)
	for {
		if _, findErr := registry.Find(Target{UserID: "user_1", DeviceID: "dev_1"}); errors.Is(findErr, ErrOffline) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("disconnected device was not unregistered")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWSTunnelRejectsBadToken(t *testing.T) {
	registry := NewRegistry()
	wsHandler, err := NewWSHandler(fakeDeviceAuth{}, registry)
	if err != nil {
		t.Fatalf("NewWSHandler: %v", err)
	}
	server := httptest.NewServer(wsHandler)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(server.URL, "http")+"/?deviceId=dev_1",
		nil,
	)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]any{"type": "auth", "token": "bad"}); err != nil {
		t.Fatalf("write auth: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var reply authFailedMessage
	if err := conn.ReadJSON(&reply); err != nil || reply.Type != "auth_failed" {
		t.Fatalf("auth failure = %+v, %v", reply, err)
	}
}

func TestGRPCTunnelAuthRPCAndClose(t *testing.T) {
	registry := NewRegistry()
	service, err := NewGRPCService(
		fakeDeviceAuth{identity: Identity{UserID: "user_1"}},
		registry,
		TunnelOptions{AuthTimeout: time.Second},
	)
	if err != nil {
		t.Fatalf("NewGRPCService: %v", err)
	}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	gatewayv1.RegisterDeviceGatewayServiceServer(server, service)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer conn.Close()
	client := gatewayv1.NewDeviceGatewayServiceClient(conn)
	stream, err := client.Tunnel(ctx)
	if err != nil {
		t.Fatalf("Tunnel: %v", err)
	}
	authPayload, _ := json.Marshal(map[string]any{
		"type":         "auth",
		"token":        "good-token",
		"deviceId":     "grpc-dev",
		"connectionId": "grpc-conn",
		"userId":       "user_1",
		"channel":      "cli",
	})
	if err := stream.Send(&gatewayv1.TunnelRequest{Type: "auth", Payload: authPayload}); err != nil {
		t.Fatalf("Send auth: %v", err)
	}
	first, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv auth: %v", err)
	}
	var authReply map[string]any
	if err := json.Unmarshal(first.GetPayload(), &authReply); err != nil || authReply["type"] != "auth_success" {
		t.Fatalf("auth reply = %+v, %v", authReply, err)
	}
	online, err := registry.Find(Target{UserID: "user_1", DeviceID: "grpc-dev"})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	callResult := make(chan RPCResult, 1)
	go func() {
		result, _ := online.Call(
			context.Background(),
			"gitBranch",
			json.RawMessage(`{}`),
			time.Second,
		)
		callResult <- result
	}()
	requestFrame, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv rpc_request: %v", err)
	}
	var request rpcRequestMessage
	if err := json.Unmarshal(requestFrame.GetPayload(), &request); err != nil {
		t.Fatalf("decode rpc_request: %v", err)
	}
	responsePayload, _ := json.Marshal(rpcResponseMessage{
		Type:      "rpc_response",
		RequestID: request.RequestID,
		Result: RPCResult{
			Success: true,
			Data:    json.RawMessage(`{"branch":"main"}`),
		},
	})
	if err := stream.Send(&gatewayv1.TunnelRequest{
		Type:    "rpc_response",
		Payload: responsePayload,
	}); err != nil {
		t.Fatalf("Send response: %v", err)
	}
	select {
	case result := <-callResult:
		if !result.Success || string(result.Data) != `{"branch":"main"}` {
			t.Fatalf("call result = %+v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("gRPC device response did not resolve Call")
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for {
		if _, findErr := registry.Find(Target{UserID: "user_1", DeviceID: "grpc-dev"}); errors.Is(findErr, ErrOffline) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("closed gRPC tunnel was not unregistered")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
