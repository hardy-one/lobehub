package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMCPTool struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"inputSchema"`
	OutputSchema map[string]any `json:"outputSchema,omitempty"`
}

type fakeMCPRPCError struct {
	Code    int
	Message string
	Data    any
}

type fakeMCPRequestRecord struct {
	Method    string
	ToolName  string
	Auth      string
	Arguments map[string]any
}

type fakeMCPBehavior struct {
	mu             sync.Mutex
	tools          []fakeMCPTool
	requireBearer  string
	requireHeaders map[string]string
	callResults    map[string]any
	callErrors     map[string]fakeMCPRPCError
	listError      *fakeMCPRPCError
	listDelay      time.Duration
	failStatus     int
	failBody       string
	requests       []fakeMCPRequestRecord
	hits           int
}

func newFakeMCPBehavior(tools ...fakeMCPTool) *fakeMCPBehavior {
	return &fakeMCPBehavior{
		tools:       tools,
		callResults: map[string]any{},
		callErrors:  map[string]fakeMCPRPCError{},
	}
}

func (b *fakeMCPBehavior) SetTools(tools ...fakeMCPTool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tools = tools
}

func (b *fakeMCPBehavior) SetRequireBearer(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requireBearer = token
}

func (b *fakeMCPBehavior) SetRequireHeaders(headers map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requireHeaders = headers
}

func (b *fakeMCPBehavior) SetCallResult(toolName string, result any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.callResults[toolName] = result
}

func (b *fakeMCPBehavior) SetCallError(toolName string, code int, message string, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.callErrors[toolName] = fakeMCPRPCError{Code: code, Message: message, Data: data}
}

func (b *fakeMCPBehavior) ClearCallError(toolName string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.callErrors, toolName)
}

func (b *fakeMCPBehavior) SetListError(code int, message string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.listError = &fakeMCPRPCError{Code: code, Message: message}
}

func (b *fakeMCPBehavior) ClearListError() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.listError = nil
}

func (b *fakeMCPBehavior) SetListDelay(delay time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.listDelay = delay
}

func (b *fakeMCPBehavior) SetFailStatus(status int, body string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failStatus = status
	b.failBody = body
}

func (b *fakeMCPBehavior) ClearFailStatus() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failStatus = 0
	b.failBody = ""
}

func (b *fakeMCPBehavior) HitCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hits
}

func (b *fakeMCPBehavior) Requests() []fakeMCPRequestRecord {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]fakeMCPRequestRecord(nil), b.requests...)
}

func (b *fakeMCPBehavior) LastRequest(method string) (fakeMCPRequestRecord, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for index := len(b.requests) - 1; index >= 0; index-- {
		if b.requests[index].Method == method {
			return b.requests[index], true
		}
	}
	return fakeMCPRequestRecord{}, false
}

func (b *fakeMCPBehavior) checkRequest(r *http.Request, recordHit bool) (int, string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if recordHit {
		b.hits++
	}
	if b.failStatus != 0 {
		return b.failStatus, b.failBody, false
	}
	if b.requireBearer != "" && r.Header.Get("Authorization") != "Bearer "+b.requireBearer {
		return http.StatusUnauthorized, "upstream body secret: " + b.requireBearer, false
	}
	for key, want := range b.requireHeaders {
		if r.Header.Get(key) != want {
			return http.StatusUnauthorized, "upstream header secret: " + want, false
		}
	}
	return 0, "", true
}

type fakeMCPIncoming struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (b *fakeMCPBehavior) responseFor(
	msg fakeMCPIncoming,
	headers http.Header,
) (map[string]any, bool) {
	var callParams struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if msg.Method == "tools/call" && len(msg.Params) > 0 {
		_ = json.Unmarshal(msg.Params, &callParams)
	}

	b.mu.Lock()
	b.requests = append(b.requests, fakeMCPRequestRecord{
		Method:    msg.Method,
		ToolName:  callParams.Name,
		Auth:      headers.Get("Authorization"),
		Arguments: callParams.Arguments,
	})
	tools := append([]fakeMCPTool(nil), b.tools...)
	listError := b.listError
	listDelay := b.listDelay
	callResult, hasResult := b.callResults[callParams.Name]
	callError, hasCallError := b.callErrors[callParams.Name]
	b.mu.Unlock()

	if listDelay > 0 && msg.Method == "tools/list" {
		time.Sleep(listDelay)
	}

	hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
	if !hasID {
		return nil, false
	}
	base := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	switch msg.Method {
	case "server/discover":
		base["error"] = map[string]any{
			"code":    -32601,
			"message": "method not found",
		}
	case "initialize":
		base["result"] = map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo":      map[string]any{"name": "fake-mcp", "version": "1.0.0"},
		}
	case "notifications/initialized":
		return nil, false
	case "tools/list":
		if listError != nil {
			errObj := map[string]any{"code": listError.Code, "message": listError.Message}
			if listError.Data != nil {
				errObj["data"] = listError.Data
			}
			base["error"] = errObj
		} else {
			base["result"] = map[string]any{"tools": tools}
		}
	case "tools/call":
		if hasCallError {
			errObj := map[string]any{"code": callError.Code, "message": callError.Message}
			if callError.Data != nil {
				errObj["data"] = callError.Data
			}
			base["error"] = errObj
		} else if hasResult {
			base["result"] = callResult
		} else {
			base["result"] = map[string]any{
				"content": []any{map[string]any{"type": "text", "text": "ok:" + callParams.Name}},
			}
		}
	default:
		base["error"] = map[string]any{"code": -32601, "message": "unknown method"}
	}
	return base, true
}

func newFakeMCPStreamableServer(t *testing.T, behavior *fakeMCPBehavior) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if status, body, ok := behavior.checkRequest(r, true); !ok {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var msg fakeMCPIncoming
		if err := json.Unmarshal(body, &msg); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		response, hasResponse := behavior.responseFor(msg, r.Header)
		if !hasResponse {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func newFakeMCPSSEServer(t *testing.T, behavior *fakeMCPBehavior) *httptest.Server {
	t.Helper()
	messages := make(chan string, 64)
	mux := http.NewServeMux()
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		if status, body, ok := behavior.checkRequest(r, true); !ok {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = io.WriteString(w, "event: endpoint\ndata: /messages?sessionId=fake-sse\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		for {
			select {
			case raw := <-messages:
				_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", raw)
				if flusher != nil {
					flusher.Flush()
				}
			case <-r.Context().Done():
				return
			}
		}
	})
	mux.HandleFunc("/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if status, body, ok := behavior.checkRequest(r, true); !ok {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var msg fakeMCPIncoming
		if err := json.Unmarshal(body, &msg); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		response, hasResponse := behavior.responseFor(msg, r.Header)
		if !hasResponse {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		raw, err := json.Marshal(response)
		if err != nil {
			http.Error(w, "encode response", http.StatusInternalServerError)
			return
		}
		messages <- string(raw)
		w.WriteHeader(http.StatusAccepted)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func waitForMCPRequest(t *testing.T, behavior *fakeMCPBehavior, method string) fakeMCPRequestRecord {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if request, ok := behavior.LastRequest(method); ok {
			return request
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for MCP method %s", method)
	return fakeMCPRequestRecord{}
}

func containsAnySecret(text string, secrets ...string) bool {
	for _, secret := range secrets {
		if secret != "" && strings.Contains(text, secret) {
			return true
		}
	}
	return false
}
