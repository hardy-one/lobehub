package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	itools "github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/gateway/device"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func testSSRFAllowLocal() ssrf.Config {
	return ssrf.Config{
		AllowPrivateIP: true,
		AllowPrefixes:  []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
	}
}

func testScope(permissions ...string) itools.Scope {
	return itools.Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		DeviceID:    "dev-1",
		Permissions: permissions,
	}
}

type fakeRunnerRecord struct {
	Path string
	Body map[string]any
}

func TestTier2RunnerParkedResumeCancelExpiry(t *testing.T) {
	var mu sync.Mutex
	var calls []fakeRunnerRecord
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		calls = append(calls, fakeRunnerRecord{Path: r.URL.Path, Body: body})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/run":
			_, _ = io.WriteString(w, `{"status":"parked","parked":{"reason":"waiting for runner slot"}}`)
		case "/resume":
			_, _ = io.WriteString(w, `{"status":"completed","content":"runner finished","output":{"images":[]}}`)
		case "/cancel":
			_, _ = io.WriteString(w, `{"status":"canceled","content":"runner canceled"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	bundle, err := NewBundle(BundleConfig{
		DeviceRegistry: device.NewRegistry(),
		Runner:         HTTPRunnerConfig{Default: &RunnerEndpoint{BaseURL: server.URL}},
		HTTP:           testSSRFAllowLocal(),
	})
	if err != nil {
		t.Fatalf("NewBundle: %v", err)
	}
	if got := bundle.Registry.Identifiers(); len(got) != len(itools.Tier2Identifiers()) {
		t.Fatalf("registered tools = %v", got)
	}
	scope := testScope(itools.PermissionImageGenerationRead)
	call := itools.Call{
		Identifier: itools.ImageGenerationIdentifier,
		Action:     "listImageModels",
		Arguments:  json.RawMessage(`{}`),
		Scope:      scope,
	}
	execution, err := bundle.Service.Execute(context.Background(), call)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if execution.Success || execution.Status != itools.RunStatusParked ||
		execution.Parked == nil || execution.Parked.TicketID == "" {
		t.Fatalf("parked execution = %+v", execution)
	}
	ticketID := execution.Parked.TicketID
	ticket, err := bundle.Tickets.Get(context.Background(), ticketID)
	if err != nil || ticket.Kind != TicketKindRunner || ticket.Scope.UserID != "user-1" {
		t.Fatalf("ticket = %+v, %v", ticket, err)
	}
	resumed, err := bundle.Service.Resume(context.Background(), scope, ticketID)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if !resumed.Success || resumed.Status != itools.RunStatusCompleted || resumed.Content != "runner finished" {
		t.Fatalf("resumed = %+v", resumed)
	}
	ticket, _ = bundle.Tickets.Get(context.Background(), ticketID)
	if ticket.Status != TicketStatusCompleted {
		t.Fatalf("ticket after resume = %+v", ticket)
	}
	// Cross-scope resume is hidden as NotFound.
	other := testScope(itools.PermissionImageGenerationRead)
	other.UserID = "user-2"
	if _, err := bundle.Service.Resume(context.Background(), other, ticketID); err == nil ||
		itools.ErrorCategory(err).Code != itools.ErrorCodeNotFound {
		t.Fatalf("cross-scope resume err = %v", err)
	}

	// Second parked call can be canceled.
	second, err := bundle.Service.Execute(context.Background(), call)
	if err != nil || second.Parked == nil || second.Parked.TicketID == "" {
		t.Fatalf("second Execute = %+v, %v", second, err)
	}
	canceled, err := bundle.Service.Cancel(context.Background(), scope, second.Parked.TicketID)
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if canceled.Success || canceled.Status != itools.RunStatusCanceled {
		t.Fatalf("canceled = %+v", canceled)
	}
	mu.Lock()
	paths := make([]string, 0, len(calls))
	for _, entry := range calls {
		paths = append(paths, entry.Path)
	}
	lastRun := calls[0]
	mu.Unlock()
	if strings.Join(paths, ",") != "/run,/resume,/run,/cancel" {
		t.Fatalf("runner calls = %v", paths)
	}
	if lastRun.Body["toolIdentifier"] != itools.ImageGenerationIdentifier ||
		lastRun.Body["action"] != "listImageModels" {
		t.Fatalf("runner request body = %+v", lastRun.Body)
	}

	// Expired ticket returns timed_out.
	expired, err := bundle.Tickets.Create(context.Background(), Ticket{
		Kind:           TicketKindRunner,
		Scope:          scope,
		ToolIdentifier: itools.ImageGenerationIdentifier,
		Action:         "listImageModels",
		Status:         TicketStatusParked,
		Payload:        json.RawMessage(`{"toolIdentifier":"lobe-image-generation","action":"listImageModels"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	if _, err := bundle.Tickets.Update(context.Background(), *expired); err != nil {
		t.Fatal(err)
	}
	timedOut, err := bundle.Service.Resume(context.Background(), scope, expired.ID)
	if err != nil {
		t.Fatalf("expired Resume: %v", err)
	}
	if timedOut.Status != itools.RunStatusTimedOut || timedOut.Success {
		t.Fatalf("expired execution = %+v", timedOut)
	}
}

func TestTier2DynamicApprovalPendingDecideAndDeny(t *testing.T) {
	var mu sync.Mutex
	runnerHits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		runnerHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"completed","content":"sandbox completed"}`)
	}))
	defer server.Close()

	decision := ApprovalPending
	var resolverMu sync.Mutex
	approvals := ApprovalResolverFunc(func(_ context.Context, req ApprovalRequest) (ApprovalDecision, string, error) {
		resolverMu.Lock()
		defer resolverMu.Unlock()
		if req.Policy.Type != "sandboxOperation" || req.ToolIdentifier != itools.CloudSandboxIdentifier {
			t.Errorf("unexpected approval request = %+v", req)
		}
		return decision, "needs review", nil
	})
	bundle, err := NewBundle(BundleConfig{
		DeviceRegistry: device.NewRegistry(),
		Runner:         HTTPRunnerConfig{Default: &RunnerEndpoint{BaseURL: server.URL}},
		HTTP:           testSSRFAllowLocal(),
		Approvals:      approvals,
	})
	if err != nil {
		t.Fatal(err)
	}
	scope := testScope(itools.PermissionCloudSandboxWrite)
	call := itools.Call{
		Identifier: itools.CloudSandboxIdentifier,
		Action:     "executeCode",
		Arguments:  json.RawMessage(`{"description":"run","language":"python","code":"print(1)"}`),
		Scope:      scope,
	}
	parked, err := bundle.Service.Execute(context.Background(), call)
	if err != nil {
		t.Fatalf("pending Execute: %v", err)
	}
	if parked.Status != itools.RunStatusParked || parked.Parked == nil ||
		parked.Parked.Kind != "approval" || parked.Parked.TicketID == "" {
		t.Fatalf("pending execution = %+v", parked)
	}
	if runnerHits != 0 {
		t.Fatalf("runner invoked before approval: %d", runnerHits)
	}
	// Resume before decision is rejected.
	if _, err := bundle.Service.Resume(context.Background(), scope, parked.Parked.TicketID); err == nil ||
		itools.ErrorCategory(err).Code != itools.ErrorCodeFailedPrecondition {
		t.Fatalf("Resume before decision err = %v", err)
	}
	// Approve and execute.
	approved, err := bundle.Service.DecideApproval(context.Background(), scope, parked.Parked.TicketID, true)
	if err != nil {
		t.Fatalf("DecideApproval approved: %v", err)
	}
	if !approved.Success || approved.Content != "sandbox completed" || runnerHits != 1 {
		t.Fatalf("approved execution = %+v hits=%d", approved, runnerHits)
	}
	// Reject parks then cancels.
	rejectedPark, err := bundle.Service.Execute(context.Background(), call)
	if err != nil || rejectedPark.Parked == nil {
		t.Fatalf("second pending = %+v, %v", rejectedPark, err)
	}
	rejected, err := bundle.Service.DecideApproval(context.Background(), scope, rejectedPark.Parked.TicketID, false)
	if err != nil || rejected.Status != itools.RunStatusCanceled || rejected.Success {
		t.Fatalf("rejected execution = %+v, %v", rejected, err)
	}
	// Denied resolver returns intervention_required.
	resolverMu.Lock()
	decision = ApprovalDenied
	resolverMu.Unlock()
	denied, err := bundle.Service.Execute(context.Background(), call)
	if err == nil || itools.ErrorCategory(err).Code != itools.ErrorCodeInterventionRequired || denied.Success {
		t.Fatalf("denied execution = %+v, err=%v", denied, err)
	}
	// Approved resolver bypasses parked.
	resolverMu.Lock()
	decision = ApprovalApproved
	resolverMu.Unlock()
	direct, err := bundle.Service.Execute(context.Background(), call)
	if err != nil || !direct.Success || runnerHits != 2 {
		t.Fatalf("approved resolver execution = %+v hits=%d err=%v", direct, runnerHits, err)
	}
}

type fakeDeviceCaller struct {
	mu     sync.Mutex
	online bool
	calls  []fakeDeviceCall
}

type fakeDeviceCall struct {
	Method string
	Target device.Target
	Params string
}

func (f *fakeDeviceCaller) Call(
	_ context.Context,
	target device.Target,
	method string,
	params json.RawMessage,
	_ time.Duration,
) (device.RPCResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakeDeviceCall{Method: method, Target: target, Params: string(params)})
	if !f.online {
		return device.RPCResult{}, device.ErrOffline
	}
	return device.RPCResult{Success: true, Data: json.RawMessage(`{"stdout":"ok"}`)}, nil
}

func TestTier2DeviceRelayParkedResumeCancel(t *testing.T) {
	caller := &fakeDeviceCaller{online: false}
	bundle, err := NewBundle(BundleConfig{
		DeviceRegistry: device.NewRegistry(),
		DeviceCaller:   caller,
		Runner:         HTTPRunnerConfig{},
		HTTP:           testSSRFAllowLocal(),
	})
	if err != nil {
		t.Fatal(err)
	}
	scope := testScope(itools.PermissionLocalSystemWrite)
	call := itools.Call{
		Identifier: itools.LocalSystemIdentifier,
		Action:     "runCommand",
		Arguments:  json.RawMessage(`{"command":"echo hi","description":"say hi"}`),
		Scope:      scope,
		Approved:   true,
	}
	parked, err := bundle.Service.Execute(context.Background(), call)
	if err != nil {
		t.Fatalf("device Execute: %v", err)
	}
	if parked.Success || parked.Status != itools.RunStatusParked || parked.Parked == nil ||
		parked.Parked.Kind != "device_call" || parked.Parked.TicketID == "" {
		t.Fatalf("device parked = %+v", parked)
	}
	caller.mu.Lock()
	caller.online = true
	caller.mu.Unlock()
	resumed, err := bundle.Service.Resume(context.Background(), scope, parked.Parked.TicketID)
	if err != nil {
		t.Fatalf("device Resume: %v", err)
	}
	if !resumed.Success || resumed.Status != itools.RunStatusCompleted {
		t.Fatalf("device resumed = %+v", resumed)
	}
	caller.mu.Lock()
	if len(caller.calls) < 2 {
		caller.mu.Unlock()
		t.Fatalf("device calls = %+v", caller.calls)
	}
	last := caller.calls[len(caller.calls)-1]
	caller.mu.Unlock()
	if last.Method != "runCommand" || last.Target.DeviceID != "dev-1" ||
		last.Target.UserID != "user-1" || !strings.Contains(last.Params, "echo hi") {
		t.Fatalf("device call = %+v", last)
	}
	// Browser cancel path.
	browserScope := testScope(itools.PermissionBrowserControl)
	browserScope.TopicID = "topic-1"
	caller.mu.Lock()
	caller.online = false
	caller.mu.Unlock()
	browserCall := itools.Call{
		Identifier: itools.BrowserIdentifier,
		Action:     "navigate",
		Arguments:  json.RawMessage(`{"url":"https://example.com"}`),
		Scope:      browserScope,
	}
	parkedBrowser, err := bundle.Service.Execute(context.Background(), browserCall)
	if err != nil || parkedBrowser.Parked == nil {
		t.Fatalf("browser parked = %+v, %v", parkedBrowser, err)
	}
	canceled, err := bundle.Service.Cancel(context.Background(), browserScope, parkedBrowser.Parked.TicketID)
	if err != nil || canceled.Status != itools.RunStatusCanceled {
		t.Fatalf("browser cancel = %+v, %v", canceled, err)
	}
	// Missing device id fails closed.
	noDevice := testScope(itools.PermissionLocalSystemRead)
	noDevice.DeviceID = ""
	_, err = bundle.Service.Execute(context.Background(), itools.Call{
		Identifier: itools.LocalSystemIdentifier,
		Action:     "readFile",
		Arguments:  json.RawMessage(`{"path":"/tmp/a"}`),
		Scope:      noDevice,
		Approved:   true,
	})
	if err == nil || itools.ErrorCategory(err).Code != itools.ErrorCodeInvalidArguments {
		t.Fatalf("missing device err = %v", err)
	}
}

func TestTier2WebBrowsingHTTPAndSSRFCutoff(t *testing.T) {
	var mu sync.Mutex
	hits := 0
	pageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body>hello crawl</body></html>")
	}))
	defer pageServer.Close()

	allowed, err := NewBundle(BundleConfig{
		DeviceRegistry: device.NewRegistry(),
		Runner:         HTTPRunnerConfig{},
		HTTP:           testSSRFAllowLocal(),
	})
	if err != nil {
		t.Fatal(err)
	}
	scope := testScope(itools.PermissionWebBrowsingRead)
	result, err := allowed.Service.Execute(context.Background(), itools.Call{
		Identifier: itools.WebBrowsingIdentifier,
		Action:     "crawlSinglePage",
		Arguments:  json.RawMessage(`{"url":"` + pageServer.URL + `"}`),
		Scope:      scope,
	})
	if err != nil {
		t.Fatalf("crawl: %v", err)
	}
	if !result.Success || !strings.Contains(result.Content, "hello crawl") || hits != 1 {
		t.Fatalf("crawl result = %+v hits=%d", result, hits)
	}

	denied, err := NewBundle(BundleConfig{
		DeviceRegistry: device.NewRegistry(),
		Runner:         HTTPRunnerConfig{},
		HTTP:           ssrf.Config{},
	})
	if err != nil {
		t.Fatal(err)
	}
	blocked, err := denied.Service.Execute(context.Background(), itools.Call{
		Identifier: itools.WebBrowsingIdentifier,
		Action:     "crawlSinglePage",
		Arguments:  json.RawMessage(`{"url":"` + pageServer.URL + `"}`),
		Scope:      scope,
	})
	if err == nil || itools.ErrorCategory(err).Code != itools.ErrorCodePermissionDenied || blocked.Success {
		t.Fatalf("blocked crawl = %+v err=%v", blocked, err)
	}
	if hits != 1 {
		t.Fatalf("SSRF-blocked crawl still contacted server: hits=%d", hits)
	}

	// Missing runner endpoint fails closed with unavailable.
	search, err := allowed.Service.Execute(context.Background(), itools.Call{
		Identifier: itools.WebBrowsingIdentifier,
		Action:     "search",
		Arguments:  json.RawMessage(`{"query":"lobehub"}`),
		Scope:      scope,
	})
	if err == nil || itools.ErrorCategory(err).Code != itools.ErrorCodeUnavailable || search.Success {
		t.Fatalf("unconfigured runner search = %+v err=%v", search, err)
	}

	// SSRF guard adapter itself rejects private targets and allows explicit prefixes.
	_, guard, err := NewHTTPDeps(ssrf.Config{}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err := guard.ValidateURL(context.Background(), scope, pageServer.URL); !errors.Is(err, ssrf.ErrBlocked) {
		t.Fatalf("guard default = %v, want ErrBlocked", err)
	}
	_, allowGuard, err := NewHTTPDeps(testSSRFAllowLocal(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err := allowGuard.ValidateURL(context.Background(), scope, pageServer.URL); err != nil {
		t.Fatalf("allow guard = %v", err)
	}
}
