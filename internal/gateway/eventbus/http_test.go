package eventbus

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/encoding/protojson"

	commonv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/common/v1"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
)

func testActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func testStreamServer(t *testing.T, store *memoryStore, heartbeat time.Duration) *httptest.Server {
	t.Helper()
	hub, err := NewHub(store, WithSubscriberQueue(16), WithReadBlock(10*time.Millisecond))
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	handler, err := NewHTTPHandler(
		hub,
		WithAuthenticator(func(_ context.Context, req *http.Request) (*kernel.ActorContext, error) {
			if req.Header.Get("Authorization") != "good" {
				return nil, errors.New("bad token")
			}
			return testActor(t, "user_1", ""), nil
		}),
		WithAuthorizer(&StreamAuthorizer{}),
		WithStreamInfoStore(store),
		WithHeartbeatInterval(heartbeat),
	)
	if err != nil {
		t.Fatalf("NewHTTPHandler: %v", err)
	}
	t.Cleanup(func() { _ = hub.Close() })
	mux := http.NewServeMux()
	mux.HandleFunc("GET /events/{streamID}", handler.ServeSSE)
	mux.HandleFunc("GET /events/{streamID}/ws", handler.ServeWS)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func decodeEnvelope(t *testing.T, payload []byte) *commonv1.StreamEnvelope {
	t.Helper()
	var envelope commonv1.StreamEnvelope
	if err := protojson.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("Unmarshal StreamEnvelope %q: %v", payload, err)
	}
	return &envelope
}

func TestSSEReplayHeartbeatAndAuthorization(t *testing.T) {
	store := newMemoryStore()
	for i := 0; i < 3; i++ {
		store.publish(eventstream.Event{
			StreamID:    "conversation:1",
			Type:        "delta",
			Payload:     []byte(`{"text":"hello"}`),
			OwnerUserID: "user_1",
		})
	}
	server := testStreamServer(t, store, 20*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		server.URL+"/events/conversation:1?last_seq_id=1",
		nil,
	)
	req.Header.Set("Authorization", "good")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	var events []uint64
	heartbeatSeen := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			envelope := decodeEnvelope(t, []byte(strings.TrimPrefix(line, "data: ")))
			if envelope.GetEvent() != nil {
				events = append(events, envelope.GetSeqId())
			}
			if envelope.GetHeartbeat() != nil {
				heartbeatSeen = true
			}
		}
		if len(events) == 2 && heartbeatSeen {
			break
		}
	}
	if len(events) != 2 || events[0] != 2 || events[1] != 3 {
		t.Fatalf("replayed seqs = %v", events)
	}
	if !heartbeatSeen {
		t.Fatal("no heartbeat envelope was received")
	}

	unauthorized, err := http.Get(server.URL + "/events/conversation:1")
	if err != nil {
		t.Fatalf("unauthorized GET: %v", err)
	}
	_ = unauthorized.Body.Close()
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", unauthorized.StatusCode)
	}
	deniedReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/events/conversation:1", nil)
	deniedReq.Header.Set("Authorization", "bad")
	denied, err := http.DefaultClient.Do(deniedReq)
	if err != nil {
		t.Fatalf("denied GET: %v", err)
	}
	_ = denied.Body.Close()
	if denied.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token status = %d, want 401", denied.StatusCode)
	}
}

func TestWSReconnectResumesFromLastSeq(t *testing.T) {
	store := newMemoryStore()
	for i := 0; i < 2; i++ {
		store.publish(eventstream.Event{
			StreamID:    "conversation:ws",
			Type:        "delta",
			Payload:     []byte(`{"n":1}`),
			OwnerUserID: "user_1",
		})
	}
	server := testStreamServer(t, store, 20*time.Millisecond)
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/events/conversation:ws/ws"

	headers := http.Header{"Authorization": {"good"}}
	first, _, err := websocket.DefaultDialer.Dial(wsURL+"?last_seq_id=0", headers)
	if err != nil {
		t.Fatalf("dial first: %v", err)
	}
	_ = first.SetReadDeadline(time.Now().Add(time.Second))
	_, firstPayload, err := first.ReadMessage()
	if err != nil {
		t.Fatalf("first message: %v", err)
	}
	if envelope := decodeEnvelope(t, firstPayload); envelope.GetSeqId() != 1 {
		t.Fatalf("first seq = %d, want 1", envelope.GetSeqId())
	}
	_ = first.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		time.Now().Add(time.Second),
	)
	_ = first.Close()

	second, _, err := websocket.DefaultDialer.Dial(wsURL+"?last_seq_id=1", headers)
	if err != nil {
		t.Fatalf("dial second: %v", err)
	}
	defer second.Close()
	_ = second.SetReadDeadline(time.Now().Add(time.Second))
	_, secondPayload, err := second.ReadMessage()
	if err != nil {
		t.Fatalf("second message: %v", err)
	}
	envelope := decodeEnvelope(t, secondPayload)
	if envelope.GetSeqId() != 2 || envelope.GetEvent() == nil {
		t.Fatalf("resumed envelope = %+v", envelope)
	}
	_ = second.SetReadDeadline(time.Now().Add(time.Second))
	_, heartbeatPayload, err := second.ReadMessage()
	if err != nil {
		t.Fatalf("heartbeat message: %v", err)
	}
	if decodeEnvelope(t, heartbeatPayload).GetHeartbeat() == nil {
		t.Fatal("expected a heartbeat envelope")
	}
}

func TestStreamAuthorizerWorkspaceMembership(t *testing.T) {
	authorizer := &StreamAuthorizer{Workspace: fakeWorkspaceAccess{allowed: false}}
	actor := testActor(t, "member", "ws_1")
	err := authorizer.Authorize(context.Background(), actor, &eventstream.StreamInfo{
		StreamID:    "doc:1",
		WorkspaceID: "ws_1",
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("Authorize = %v, want ErrForbidden", err)
	}
	authorizer.Workspace = fakeWorkspaceAccess{allowed: true}
	if err := authorizer.Authorize(context.Background(), actor, &eventstream.StreamInfo{
		StreamID:    "doc:1",
		WorkspaceID: "ws_1",
	}); err != nil {
		t.Fatalf("authorized membership: %v", err)
	}
}

type fakeWorkspaceAccess struct {
	allowed bool
}

func (f fakeWorkspaceAccess) HasActiveWorkspaceMembership(context.Context, string, string) (bool, error) {
	return f.allowed, nil
}

func (f fakeWorkspaceAccess) CanUseWorkspaceAPIKeys(context.Context, string) (bool, error) {
	return f.allowed, nil
}
