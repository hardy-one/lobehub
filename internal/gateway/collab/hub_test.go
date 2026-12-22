package collab

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

type fakeMerger struct {
	mu    sync.Mutex
	calls []MergeRequest
	err   error
}

func (f *fakeMerger) Merge(_ context.Context, req MergeRequest) (MergeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	if f.err != nil {
		return MergeResult{}, f.err
	}
	merged := append([]byte("merged:"), req.Updates[0]...)
	return MergeResult{
		Snapshot:    append([]byte("snap:"), merged...),
		StateUpdate: merged,
		StateVector: []byte("vec"),
		Changed:     true,
	}, nil
}

func (f *fakeMerger) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type recordedSnapshot struct {
	mu    sync.Mutex
	items []RoomSnapshot
	ch    chan RoomSnapshot
}

func (r *recordedSnapshot) Persist(_ context.Context, snapshot RoomSnapshot) error {
	r.mu.Lock()
	r.items = append(r.items, snapshot)
	r.mu.Unlock()
	select {
	case r.ch <- snapshot:
	default:
	}
	return nil
}

func (r *recordedSnapshot) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.items)
}

func testAuthenticator(_ context.Context, req *http.Request) (Actor, error) {
	user := strings.TrimSpace(req.Header.Get("X-Test-User"))
	if user == "" {
		return Actor{}, ErrUnauthorized
	}
	return Actor{UserID: user, WorkspaceID: "ws1", UserName: user}, nil
}

func testAuthorizer(_ context.Context, actor Actor, documentID string) (Access, error) {
	if documentID != "doc1" {
		return AccessNone, nil
	}
	switch actor.UserID {
	case "alice", "bob":
		return AccessEdit, nil
	case "viewer":
		return AccessView, nil
	default:
		return AccessNone, nil
	}
}

func dialCollab(t *testing.T, serverURL, path, user string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(serverURL, "http") + path
	header := http.Header{}
	if user != "" {
		header.Set("X-Test-User", user)
	}
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		if resp != nil {
			t.Fatalf("dial %s: %v (status %d)", path, err, resp.StatusCode)
		}
		t.Fatalf("dial %s: %v", path, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func readMessage(t *testing.T, conn *websocket.Conn) (int, []byte) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	msgType, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	return msgType, payload
}

func readJSON(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	msgType, payload := readMessage(t, conn)
	if msgType != websocket.TextMessage {
		t.Fatalf("message type = %d, want text; payload=%s", msgType, payload)
	}
	var out map[string]any
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatalf("json: %v (%s)", err, payload)
	}
	return out
}

func TestCollabRoomOnlineAwarenessUpdatesAndPersistence(t *testing.T) {
	merger := &fakeMerger{}
	persister := &recordedSnapshot{ch: make(chan RoomSnapshot, 8)}
	hub := NewHub(
		WithMerger(merger),
		WithPersister(persister),
		WithAuthenticator(testAuthenticator),
		WithAuthorizer(AuthorizerFunc(testAuthorizer)),
		WithPersistInterval(25*time.Millisecond),
	)
	defer func() { _ = hub.Close(context.Background()) }()
	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	alice := dialCollab(t, server.URL, "/api/collab/ws/doc1", "alice")
	welcomeAlice := readJSON(t, alice)
	if welcomeAlice["type"] != "welcome" || welcomeAlice["documentId"] != "doc1" {
		t.Fatalf("alice welcome = %+v", welcomeAlice)
	}
	bob := dialCollab(t, server.URL, "/api/collab/ws/doc1", "bob")
	welcomeBob := readJSON(t, bob)
	if welcomeBob["type"] != "welcome" {
		t.Fatalf("bob welcome = %+v", welcomeBob)
	}
	// Alice receives the presence broadcast after Bob joins.
	presence := readJSON(t, alice)
	if presence["type"] != "presence" {
		t.Fatalf("alice presence = %+v", presence)
	}
	users, _ := presence["users"].([]any)
	if len(users) != 2 {
		t.Fatalf("presence users = %+v", presence["users"])
	}

	// Awareness broadcast reaches the other participant only.
	if err := alice.WriteJSON(map[string]any{
		"type":  "awareness",
		"state": map[string]any{"cursor": 7},
	}); err != nil {
		t.Fatalf("write awareness: %v", err)
	}
	awareness := readJSON(t, bob)
	if awareness["type"] != "awareness" || awareness["userId"] != "alice" ||
		awareness["clientId"] != welcomeAlice["clientId"] {
		t.Fatalf("bob awareness = %+v", awareness)
	}

	// Binary incremental update goes through the merger port and fans out.
	frame := append([]byte{FrameVersion, FrameUpdate}, []byte("update-bytes")...)
	if err := alice.WriteMessage(websocket.BinaryMessage, frame); err != nil {
		t.Fatalf("write update: %v", err)
	}
	msgType, merged := readMessage(t, bob)
	if msgType != websocket.BinaryMessage || len(merged) < 2 || merged[0] != FrameVersion ||
		merged[1] != FrameUpdate || string(merged[2:]) != "merged:update-bytes" {
		t.Fatalf("bob binary update = type %d payload %q", msgType, merged)
	}
	ack := readJSON(t, alice)
	if ack["type"] != "update_ack" || ack["seq"].(float64) != 1 {
		t.Fatalf("alice ack = %+v", ack)
	}
	if merger.callCount() != 1 {
		t.Fatalf("merger calls = %d", merger.callCount())
	}
	merger.mu.Lock()
	call := merger.calls[0]
	merger.mu.Unlock()
	if call.DocumentID != "doc1" || len(call.Updates) != 1 || string(call.Updates[0]) != "update-bytes" {
		t.Fatalf("merge request = %+v", call)
	}

	// Third participant joins and sees the merged base update in welcome.
	carol := dialCollab(t, server.URL, "/ws/collab/doc1", "alice")
	welcomeCarol := readJSON(t, carol)
	baseUpdate, _ := welcomeCarol["baseUpdate"].(string)
	if baseUpdate == "" {
		t.Fatalf("welcome baseUpdate missing: %+v", welcomeCarol)
	}

	// Online rooms endpoint reports both participants.
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/collab/rooms", nil)
	req.Header.Set("X-Test-User", "alice")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("rooms request: %v", err)
	}
	defer resp.Body.Close()
	var roomsResp struct {
		Rooms []RoomInfo `json:"rooms"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&roomsResp); err != nil {
		t.Fatalf("decode rooms: %v", err)
	}
	if len(roomsResp.Rooms) != 1 || roomsResp.Rooms[0].DocumentID != "doc1" || len(roomsResp.Rooms[0].Users) != 3 {
		t.Fatalf("rooms = %+v", roomsResp.Rooms)
	}

	// Awareness/room info APIs agree on online users.
	info, ok := hub.RoomInfo("doc1")
	if !ok || len(info.Users) != 3 {
		t.Fatalf("RoomInfo = %+v, %v", info, ok)
	}

	// Periodic persistence receives the merged snapshot.
	select {
	case snapshot := <-persister.ch:
		if snapshot.DocumentID != "doc1" || string(snapshot.Update) != "merged:update-bytes" ||
			snapshot.Users < 2 || snapshot.PersistedAt.IsZero() {
			t.Fatalf("snapshot = %+v", snapshot)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("periodic persistence did not run")
	}

	// Read-only members cannot write updates.
	viewer := dialCollab(t, server.URL, "/api/collab/ws/doc1", "viewer")
	_ = readJSON(t, viewer) // welcome
	if err := viewer.WriteMessage(websocket.BinaryMessage, frame); err != nil {
		t.Fatalf("viewer write: %v", err)
	}
	// Skip presence broadcasts until the error frame arrives.
	for i := 0; i < 4; i++ {
		reply := readJSON(t, viewer)
		if reply["type"] == "error" {
			if reply["code"] != "forbidden" {
				t.Fatalf("viewer error = %+v", reply)
			}
			if merger.callCount() != 1 {
				t.Fatalf("viewer triggered merger: %d", merger.callCount())
			}
			break
		}
		if i == 3 {
			t.Fatalf("viewer did not receive forbidden error")
		}
	}

	// Unauthorized and forbidden handshakes fail before upgrade.
	_, resp401, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/collab/ws/doc1", nil)
	if err == nil || resp401 == nil || resp401.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated dial: err=%v resp=%v", err, resp401)
	}
	_, resp403, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/collab/ws/doc1",
		http.Header{"X-Test-User": []string{"mallory"}})
	if err == nil || resp403 == nil || resp403.StatusCode != http.StatusForbidden {
		t.Fatalf("forbidden dial: err=%v resp=%v", err, resp403)
	}
}

func TestCollabMergeFailureAndCloseSemantics(t *testing.T) {
	merger := &fakeMerger{err: errors.New("worker down")}
	hub := NewHub(
		WithMerger(merger),
		WithAuthenticator(testAuthenticator),
		WithAuthorizer(AuthorizerFunc(testAuthorizer)),
	)
	mux := http.NewServeMux()
	hub.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	conn := dialCollab(t, server.URL, "/api/collab/ws/doc1", "alice")
	_ = readJSON(t, conn) // welcome
	if err := conn.WriteMessage(websocket.BinaryMessage, append([]byte{FrameVersion, FrameUpdate}, []byte("x")...)); err != nil {
		t.Fatal(err)
	}
	reply := readJSON(t, conn)
	if reply["type"] != "error" || reply["code"] != "merge_failed" {
		t.Fatalf("merge failure reply = %+v", reply)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := hub.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Connection is closed by hub shutdown.
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("connection stayed open after hub close")
	}
	if rooms := hub.Rooms(); len(rooms) != 0 {
		t.Fatalf("rooms after close = %+v", rooms)
	}
}

type fakeWorkerServer struct {
	internalv1.UnimplementedWorkerServiceServer
	created int
	applied int
}

func (s *fakeWorkerServer) CreateCollabDocument(
	_ context.Context, req *internalv1.CreateCollabDocumentRequest,
) (*internalv1.CreateCollabDocumentResponse, error) {
	s.created++
	return &internalv1.CreateCollabDocumentResponse{
		Snapshot:    []byte("base-snap"),
		StateUpdate: []byte("base-update"),
		StateVector: []byte("base-vec"),
		ClientId:    1,
	}, nil
}

func (s *fakeWorkerServer) ApplyCollabUpdates(
	_ context.Context, req *internalv1.ApplyCollabUpdatesRequest,
) (*internalv1.ApplyCollabUpdatesResponse, error) {
	s.applied++
	if string(req.GetSnapshot()) == "base-snap" && len(req.GetUpdates()) == 1 &&
		string(req.GetUpdates()[0]) == "inc" {
		return &internalv1.ApplyCollabUpdatesResponse{
			Snapshot:    []byte("merged-snap"),
			StateUpdate: []byte("merged-update"),
			StateVector: []byte("merged-vec"),
			Changed:     true,
		}, nil
	}
	return &internalv1.ApplyCollabUpdatesResponse{
		Snapshot:    []byte("merged-snap"),
		StateUpdate: []byte("merged-update"),
		StateVector: []byte("merged-vec"),
		Changed:     true,
	}, nil
}

func TestWorkerMergerUsesInternalGRPC(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := grpc.NewServer()
	fake := &fakeWorkerServer{}
	internalv1.RegisterWorkerServiceServer(server, fake)
	go func() { _ = server.Serve(listener) }()
	defer func() {
		server.Stop()
		_ = listener.Close()
	}()
	client, err := workerclient.New(workerclient.Config{Addr: listener.Addr().String()})
	if err != nil {
		t.Fatalf("workerclient.New: %v", err)
	}
	defer func() { _ = client.Close() }()
	merger, err := NewWorkerMerger(client)
	if err != nil {
		t.Fatalf("NewWorkerMerger: %v", err)
	}
	result, err := merger.Merge(context.Background(), MergeRequest{
		DocumentID: "doc1",
		Updates:    [][]byte{[]byte("inc")},
	})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if fake.created != 1 || fake.applied != 1 {
		t.Fatalf("worker calls created=%d applied=%d", fake.created, fake.applied)
	}
	if string(result.Snapshot) != "merged-snap" || string(result.StateUpdate) != "merged-update" ||
		string(result.StateVector) != "merged-vec" || !result.Changed {
		t.Fatalf("merge result = %+v", result)
	}
	// With an existing base snapshot, no bootstrap RPC is needed.
	if _, err := merger.Merge(context.Background(), MergeRequest{
		BaseSnapshot: []byte("base-snap"),
		Updates:      [][]byte{[]byte("inc")},
	}); err != nil {
		t.Fatalf("Merge with base: %v", err)
	}
	if fake.created != 1 || fake.applied != 2 {
		t.Fatalf("worker calls after base merge created=%d applied=%d", fake.created, fake.applied)
	}
}
