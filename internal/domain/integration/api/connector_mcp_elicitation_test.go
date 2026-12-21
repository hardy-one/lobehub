package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/mcpelicitation"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

type fakeElicitationMCP struct {
	mu         sync.Mutex
	calls      []map[string]any
	server     *httptest.Server
	failNext   bool
	secondStep bool
}

func newFakeElicitationMCP(t *testing.T, secondStep bool) *fakeElicitationMCP {
	t.Helper()
	fake := &fakeElicitationMCP{secondStep: secondStep}
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", fake.handle)
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeElicitationMCP) handle(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(body, &msg); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if len(msg.ID) == 0 || string(msg.ID) == "null" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	write := func(payload map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	}
	base := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(msg.ID)}
	switch msg.Method {
	case "server/discover":
		base["result"] = map[string]any{
			"supportedVersions": []string{"2026-07-28"},
			"capabilities":      map[string]any{"tools": map[string]any{}},
		}
		write(base)
	case "tools/list":
		base["result"] = map[string]any{
			"tools": []map[string]any{{
				"name":        "needs_input",
				"description": "Needs confirmation",
				"inputSchema": map[string]any{"type": "object"},
			}},
		}
		write(base)
	case "tools/call":
		var params map[string]any
		_ = json.Unmarshal(msg.Params, &params)
		f.mu.Lock()
		f.calls = append(f.calls, params)
		failNext := f.failNext
		f.mu.Unlock()
		if failNext {
			base["error"] = map[string]any{"code": -32000, "message": "upstream secret detail"}
			write(base)
			return
		}
		responses, hasResponses := params["inputResponses"].(map[string]any)
		state, _ := params["requestState"].(string)
		if !hasResponses {
			base["result"] = map[string]any{
				"resultType":   "input_required",
				"requestState": "opaque-request-state",
				"inputRequests": map[string]any{
					"confirm": map[string]any{
						"method": "elicitation/create",
						"params": map[string]any{
							"mode":    "form",
							"message": "Confirm the action?",
							"requestedSchema": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"label": map[string]any{"type": "string"},
								},
								"required": []string{"label"},
							},
						},
					},
				},
			}
			write(base)
			return
		}
		if state != "opaque-request-state" {
			base["error"] = map[string]any{"code": -32602, "message": "request state mismatch"}
			write(base)
			return
		}
		detail, _ := responses["confirm"].(map[string]any)
		content, _ := detail["content"].(map[string]any)
		label, _ := content["label"].(string)
		if f.secondStep && label == "again" && params["inputResponses"] != nil {
			// A multi-round continuation is supported by the MCP state machine;
			// tests exercise the single-round path by only sending one request.
			base["result"] = map[string]any{
				"resultType": "complete",
				"content":    []map[string]any{{"type": "text", "text": "saved:" + label}},
			}
			write(base)
			return
		}
		base["result"] = map[string]any{
			"resultType": "complete",
			"content":    []map[string]any{{"type": "text", "text": "saved:" + label}},
		}
		write(base)
	default:
		base["error"] = map[string]any{"code": -32601, "message": "unknown method"}
		write(base)
	}
}

func (f *fakeElicitationMCP) lastCall(t *testing.T) map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatalf("no tools/call request recorded")
	}
	return f.calls[len(f.calls)-1]
}

func TestConnectorRemoteMCPInteractiveElicitationFlow(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cipher := testCipher(t)

	env := redistest.NewEnv(t)
	store := app.NewRedisMCPElicitationStore(env.Manager, mcpelicitation.WithTTL(time.Hour))
	service := mcp.NewElicitationService(mcp.ElicitationServiceOptions{
		Store:          store,
		Now:            clock,
		DefaultTimeout: time.Minute,
	})
	timeout := 5 * time.Minute
	options := append(
		mcpTestHandlerOptions(cipher, clock, 5*time.Second),
		api.WithMCPElicitationService(service),
		api.WithMCPElicitationTimeout(timeout),
	)
	fake := newFakeElicitationMCP(t, false)
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), options...)
	connectorID := createRemoteConnector(
		t, alice.connector, ctx, "elicit-http", fake.server.URL+"/mcp",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
	)
	if _, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	)); err != nil {
		t.Fatalf("SyncRemoteConnectorTools: %v", err)
	}

	startReq := &integrationv1.StartConnectorToolCallRequest{
		ConnectorId: connectorID,
		ToolName:    "needs_input",
		Arguments:   mustStruct(t, map[string]any{"action": "publish"}),
	}
	started, err := alice.connectorTool.StartConnectorToolCall(ctx, connect.NewRequest(startReq))
	if err != nil {
		t.Fatalf("StartConnectorToolCall: %v", err)
	}
	if !started.Msg.GetInputRequired() || started.Msg.GetElicitation() == nil ||
		started.Msg.GetResult() != nil {
		t.Fatalf("start response = %#v", started.Msg)
	}
	pending := started.Msg.GetElicitation()
	if pending.GetId() == "" || pending.GetKind() != string(mcp.ElicitationKindModernInputRequired) ||
		pending.GetRound() != 1 || pending.GetStatus() != string(mcp.ElicitationStatusPending) ||
		pending.GetDeadline() == nil {
		t.Fatalf("pending projection = %#v", pending)
	}
	if pending.GetRequests() == nil ||
		pending.GetRequests().AsMap()["confirm"] == nil {
		t.Fatalf("pending requests = %#v", pending.GetRequests())
	}
	encoded, err := json.Marshal(started.Msg)
	if err != nil {
		t.Fatalf("marshal start response: %v", err)
	}
	for _, forbidden := range []string{"opaque-request-state", "requestState", "request_state"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("start response leaked %q: %s", forbidden, encoded)
		}
	}
	firstCall := fake.lastCall(t)
	if firstCall["name"] != "needs_input" || firstCall["inputResponses"] != nil {
		t.Fatalf("first tools/call = %#v", firstCall)
	}

	// A second handler over the same Redis store can read the pending item
	// (cross-process persistence), while a different workspace member cannot.
	restartedService := mcp.NewElicitationService(mcp.ElicitationServiceOptions{
		Store:          app.NewRedisMCPElicitationStore(env.Manager),
		Now:            clock,
		DefaultTimeout: time.Minute,
	})
	restarted := startIntegrationServer(
		t, pgtest.DB, testActor(t, "alice", ""),
		append(mcpTestHandlerOptions(cipher, clock, 5*time.Second),
			api.WithMCPElicitationService(restartedService),
			api.WithMCPElicitationTimeout(timeout),
		)...,
	)
	got, err := restarted.connectorTool.GetConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.GetConnectorToolCallRequest{
			ConnectorId: connectorID, ElicitationId: pending.GetId(),
		},
	))
	if err != nil || got.Msg.GetElicitation().GetId() != pending.GetId() {
		t.Fatalf("GetConnectorToolCall after restart = (%v, %v)", got, err)
	}
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), options...)
	_, err = bob.connectorTool.GetConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.GetConnectorToolCallRequest{
			ConnectorId: connectorID, ElicitationId: pending.GetId(),
		},
	))
	requireCode(t, err, connect.CodeNotFound)

	resolveReq := &integrationv1.ResolveConnectorToolCallRequest{
		ConnectorId:         connectorID,
		ElicitationId:       pending.GetId(),
		ResolutionRequestId: "resolution-1",
		ToolName:            "needs_input",
		Arguments:           mustStruct(t, map[string]any{"action": "publish"}),
		Responses: map[string]*integrationv1.ConnectorToolElicitResult{
			"confirm": {
				Action:  "accept",
				Content: mustStruct(t, map[string]any{"label": "hello"}),
			},
		},
	}
	resolved, err := restarted.connectorTool.ResolveConnectorToolCall(ctx, connect.NewRequest(resolveReq))
	if err != nil {
		t.Fatalf("ResolveConnectorToolCall: %v", err)
	}
	if resolved.Msg.GetInputRequired() || resolved.Msg.GetResult() == nil ||
		resolved.Msg.GetStatus() != string(mcp.ElicitationStatusResolved) {
		t.Fatalf("resolve response = %#v", resolved.Msg)
	}
	if texts := resolved.Msg.GetResult().GetContent(); len(texts) != 1 ||
		texts[0].GetText() != "saved:hello" {
		t.Fatalf("result content = %#v", texts)
	}
	continuation := fake.lastCall(t)
	if continuation["requestState"] != "opaque-request-state" ||
		continuation["inputResponses"] == nil {
		t.Fatalf("continuation tools/call = %#v", continuation)
	}

	// Replaying the same resolution does not issue another remote call.
	callsBefore := len(fake.calls)
	replayed, err := restarted.connectorTool.ResolveConnectorToolCall(ctx, connect.NewRequest(resolveReq))
	if err != nil || replayed.Msg.GetStatus() != string(mcp.ElicitationStatusResolved) {
		t.Fatalf("replayed resolve = (%#v, %v)", replayed, err)
	}
	if len(fake.calls) != callsBefore {
		t.Fatalf("replayed resolution issued another remote call")
	}
	donePending, err := restarted.connectorTool.GetConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.GetConnectorToolCallRequest{
			ConnectorId: connectorID, ElicitationId: pending.GetId(),
		},
	))
	if err != nil || donePending.Msg.GetElicitation().GetStatus() != string(mcp.ElicitationStatusResolved) {
		t.Fatalf("Get after resolve = (%#v, %v)", donePending, err)
	}
}

func TestConnectorRemoteMCPInteractiveElicitationCancelDeclineTimeout(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	now := time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC)
	mutableNow := now
	clock := func() time.Time { return mutableNow }
	cipher := testCipher(t)
	env := redistest.NewEnv(t)
	service := mcp.NewElicitationService(mcp.ElicitationServiceOptions{
		Store:          app.NewRedisMCPElicitationStore(env.Manager),
		Now:            clock,
		DefaultTimeout: 30 * time.Second,
	})
	options := append(
		mcpTestHandlerOptions(cipher, clock, 5*time.Second),
		api.WithMCPElicitationService(service),
		api.WithMCPElicitationTimeout(30*time.Second),
	)
	fake := newFakeElicitationMCP(t, false)
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), options...)
	connectorID := createRemoteConnector(
		t, alice.connector, ctx, "elicit-http-2", fake.server.URL+"/mcp",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
	)
	if _, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	)); err != nil {
		t.Fatalf("SyncRemoteConnectorTools: %v", err)
	}
	start := func() *integrationv1.ConnectorToolElicitation {
		response, err := alice.connectorTool.StartConnectorToolCall(ctx, connect.NewRequest(
			&integrationv1.StartConnectorToolCallRequest{
				ConnectorId: connectorID,
				ToolName:    "needs_input",
				Arguments:   mustStruct(t, map[string]any{}),
			},
		))
		if err != nil {
			t.Fatalf("StartConnectorToolCall: %v", err)
		}
		return response.Msg.GetElicitation()
	}

	// Cancel transitions to canceled and blocks any later continuation.
	cancelPending := start()
	canceled, err := alice.connectorTool.CancelConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.CancelConnectorToolCallRequest{
			ConnectorId: connectorID, ElicitationId: cancelPending.GetId(),
		},
	))
	if err != nil || canceled.Msg.GetStatus() != string(mcp.ElicitationStatusCanceled) {
		t.Fatalf("CancelConnectorToolCall = (%#v, %v)", canceled, err)
	}
	_, err = alice.connectorTool.ResolveConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorToolCallRequest{
			ConnectorId:         connectorID,
			ElicitationId:       cancelPending.GetId(),
			ResolutionRequestId: "res-after-cancel",
			ToolName:            "needs_input",
			Responses: map[string]*integrationv1.ConnectorToolElicitResult{
				"confirm": {Action: "accept", Content: mustStruct(t, map[string]any{"label": "late"})},
			},
		},
	))
	requireCode(t, err, connect.CodeCanceled)

	// Decline is terminal and reported in status without a continuation.
	declinePending := start()
	declined, err := alice.connectorTool.ResolveConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorToolCallRequest{
			ConnectorId:         connectorID,
			ElicitationId:       declinePending.GetId(),
			ResolutionRequestId: "res-decline",
			ToolName:            "needs_input",
			Responses: map[string]*integrationv1.ConnectorToolElicitResult{
				"confirm": {Action: "decline"},
			},
		},
	))
	if err != nil || declined.Msg.GetStatus() != string(mcp.ElicitationStatusDeclined) {
		t.Fatalf("decline resolve = (%#v, %v)", declined, err)
	}

	// Deadline expiry is reflected by Get as timed_out and Resolve returns deadline exceeded.
	timeoutPending := start()
	mutableNow = mutableNow.Add(31 * time.Second)
	expired, err := alice.connectorTool.GetConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.GetConnectorToolCallRequest{
			ConnectorId: connectorID, ElicitationId: timeoutPending.GetId(),
		},
	))
	if err != nil || expired.Msg.GetElicitation().GetStatus() != string(mcp.ElicitationStatusTimedOut) {
		t.Fatalf("Get expired = (%#v, %v)", expired, err)
	}
	_, err = alice.connectorTool.ResolveConnectorToolCall(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorToolCallRequest{
			ConnectorId:         connectorID,
			ElicitationId:       timeoutPending.GetId(),
			ResolutionRequestId: "res-expired",
			ToolName:            "needs_input",
			Responses: map[string]*integrationv1.ConnectorToolElicitResult{
				"confirm": {Action: "accept", Content: mustStruct(t, map[string]any{"label": "late"})},
			},
		},
	))
	requireCode(t, err, connect.CodeDeadlineExceeded)
}
