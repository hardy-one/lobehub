package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestTier2ToolsRouteThroughRunnerAndRelay(t *testing.T) {
	deps, runner, relay, _, _ := tier2TestDeps()
	registry, err := NewTier2BuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewTier2BuiltinRegistry: %v", err)
	}
	scope := tier2Scope()

	cases := []struct {
		name        string
		call        Call
		port        string
		toolID      string
		action      string
		wantTimeout int
	}{
		{
			name: "remote-device list",
			call: Call{Identifier: RemoteDeviceIdentifier, Action: "listOnlineDevices", Scope: scope},
			port: "relay", toolID: RemoteDeviceIdentifier, action: "listOnlineDevices", wantTimeout: 30_000,
		},
		{
			name: "remote-device activate",
			call: Call{Identifier: RemoteDeviceIdentifier, Action: "activateDevice", Arguments: mustArgs(t, map[string]any{"deviceId": "dev-arg"}), Scope: scope},
			port: "relay", toolID: RemoteDeviceIdentifier, action: "activateDevice", wantTimeout: 60_000,
		},
		{
			name: "local-system readFile",
			call: Call{Identifier: LocalSystemIdentifier, Action: "readFile", Arguments: mustArgs(t, map[string]any{"path": "/work/a.txt"}), Scope: scope, Approved: true},
			port: "relay", toolID: LocalSystemIdentifier, action: "readFile", wantTimeout: 30_000,
		},
		{
			name: "local-system runCommand clamps timeout",
			call: Call{Identifier: LocalSystemIdentifier, Action: "runCommand", Arguments: mustArgs(t, map[string]any{"description": "list", "command": "ls", "timeout": 9_999_999}), Scope: scope, Approved: true},
			port: "relay", toolID: LocalSystemIdentifier, action: "runCommand", wantTimeout: maxShellTimeoutMs,
		},
		{
			name: "browser navigate",
			call: Call{Identifier: BrowserIdentifier, Action: "navigate", Arguments: mustArgs(t, map[string]any{"url": "https://example.com"}), Scope: scope},
			port: "relay", toolID: BrowserIdentifier, action: "navigate", wantTimeout: 30_000,
		},
		{
			name: "claude-code Bash",
			call: Call{Identifier: ClaudeCodeIdentifier, Action: "Bash", Arguments: mustArgs(t, map[string]any{"command": "echo hi"}), Scope: scope, Approved: true},
			port: "runner", toolID: ClaudeCodeIdentifier, action: "Bash", wantTimeout: 120_000,
		},
		{
			name: "cloud-sandbox executeCode",
			call: Call{Identifier: CloudSandboxIdentifier, Action: "executeCode", Arguments: mustArgs(t, map[string]any{"description": "run", "language": "python", "code": "print(1)"}), Scope: scope, Approved: true},
			port: "runner", toolID: CloudSandboxIdentifier, action: "executeCode", wantTimeout: 120_000,
		},
		{
			name: "agent-email waitForMessage clamps timeout",
			call: Call{Identifier: AgentEmailIdentifier, Action: "waitForMessage", Arguments: mustArgs(t, map[string]any{"timeoutMs": 200_000}), Scope: scope},
			port: "runner", toolID: AgentEmailIdentifier, action: "waitForMessage", wantTimeout: 125_000,
		},
		{
			name: "mcp-events listEventTypes",
			call: Call{Identifier: McpEventsIdentifier, Action: "listEventTypes", Arguments: mustArgs(t, map[string]any{"connector": "github"}), Scope: scope},
			port: "runner", toolID: McpEventsIdentifier, action: "listEventTypes", wantTimeout: 60_000,
		},
		{
			name: "image-generation generateImage timeout",
			call: Call{Identifier: ImageGenerationIdentifier, Action: "generateImage", Arguments: mustArgs(t, map[string]any{"prompt": "cat", "waitTimeoutMs": 5000}), Scope: scope},
			port: "runner", toolID: ImageGenerationIdentifier, action: "generateImage", wantTimeout: 5000,
		},
		{
			name: "video-generation generateVideo timeout",
			call: Call{Identifier: VideoGenerationIdentifier, Action: "generateVideo", Arguments: mustArgs(t, map[string]any{"prompt": "cat", "waitTimeoutMs": 150000}), Scope: scope},
			port: "runner", toolID: VideoGenerationIdentifier, action: "generateVideo", wantTimeout: 150_000,
		},
		{
			name: "web-browsing search",
			call: Call{Identifier: WebBrowsingIdentifier, Action: "search", Arguments: mustArgs(t, map[string]any{"query": "golang"}), Scope: scope},
			port: "runner", toolID: WebBrowsingIdentifier, action: "search", wantTimeout: 60_000,
		},
		{
			name: "webhook listWebhooks",
			call: Call{Identifier: WebhookIdentifier, Action: "listWebhooks", Scope: scope},
			port: "runner", toolID: WebhookIdentifier, action: "listWebhooks", wantTimeout: 30_000,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			beforeRunner := runner.callCount()
			beforeRelay := relay.callCount()
			result := executeTier2OK(t, registry, tc.call)
			if tc.port == "runner" {
				if runner.callCount() != beforeRunner+1 {
					t.Fatalf("runner calls = %d, want %d", runner.callCount(), beforeRunner+1)
				}
				if relay.callCount() != beforeRelay {
					t.Fatalf("relay unexpectedly called")
				}
				call := runner.lastCall(t)
				if call.Request.ToolIdentifier != tc.toolID || call.Request.Action != tc.action {
					t.Fatalf("runner request = %#v", call.Request)
				}
				if call.Request.TimeoutMs != tc.wantTimeout {
					t.Fatalf("runner timeout = %d, want %d", call.Request.TimeoutMs, tc.wantTimeout)
				}
				if !reflect.DeepEqual(call.Scope, scope) {
					t.Fatalf("runner scope = %#v, want %#v", call.Scope, scope)
				}
				if !strings.HasPrefix(result.Content, "runner") {
					t.Fatalf("result = %#v", result)
				}
			} else {
				if relay.callCount() != beforeRelay+1 {
					t.Fatalf("relay calls = %d, want %d", relay.callCount(), beforeRelay+1)
				}
				if runner.callCount() != beforeRunner {
					t.Fatalf("runner unexpectedly called")
				}
				call := relay.lastCall(t)
				if call.Request.ToolIdentifier != tc.toolID || call.Request.Action != tc.action {
					t.Fatalf("relay request = %#v", call.Request)
				}
				if call.Request.TimeoutMs != tc.wantTimeout {
					t.Fatalf("relay timeout = %d, want %d", call.Request.TimeoutMs, tc.wantTimeout)
				}
				if !reflect.DeepEqual(call.Scope, scope) {
					t.Fatalf("relay scope = %#v, want %#v", call.Scope, scope)
				}
				if tc.action == "activateDevice" {
					if call.Request.DeviceID != "dev-arg" {
						t.Fatalf("relay deviceId = %q, want dev-arg", call.Request.DeviceID)
					}
				} else if call.Request.DeviceID != scope.DeviceID {
					t.Fatalf("relay deviceId = %q, want %q", call.Request.DeviceID, scope.DeviceID)
				}
				if tc.action == "navigate" && call.Request.SessionID != "topic:"+scope.TopicID {
					t.Fatalf("relay sessionId = %q", call.Request.SessionID)
				}
				if !strings.HasPrefix(result.Content, "relay") {
					t.Fatalf("result = %#v", result)
				}
			}
			if result.Status != RunStatusCompleted {
				t.Fatalf("status = %q, want completed", result.Status)
			}
		})
	}

	// Claude Code ScheduleWakeup clamps delaySeconds to [60, 3600].
	result := executeTier2OK(t, registry, Call{
		Identifier: ClaudeCodeIdentifier,
		Action:     "ScheduleWakeup",
		Arguments:  mustArgs(t, map[string]any{"delaySeconds": 5}),
		Scope:      scope,
		Approved:   true,
	})
	_ = result
	call := runner.lastCall(t)
	if got := call.Request.Arguments["delaySeconds"]; got != 60 {
		t.Fatalf("delaySeconds = %#v, want 60", got)
	}
}

func TestTier2PermissionsAndApprovalGate(t *testing.T) {
	deps, runner, relay, _, _ := tier2TestDeps()
	registry, err := NewTier2BuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewTier2BuiltinRegistry: %v", err)
	}
	scope := tier2Scope()

	// Actor required.
	noActor := scope
	noActor.UserID = ""
	err = executeErrCode(t, registry, Call{
		Identifier: RemoteDeviceIdentifier,
		Action:     "listOnlineDevices",
		Scope:      noActor,
	}, ErrorCodeUnauthenticated)
	_ = err

	// Permission denied before intervention/schema.
	noPerm := Scope{UserID: "user-1"}
	executeErrCode(t, registry, Call{
		Identifier: CloudSandboxIdentifier,
		Action:     "deleteFiles",
		Arguments:  mustArgs(t, map[string]any{"paths": []string{"/a"}}),
		Scope:      noPerm,
	}, ErrorCodePermissionDenied)
	if relay.callCount() != 0 || runner.callCount() != 0 {
		t.Fatalf("ports called after auth/permission failures")
	}

	approvalCases := []struct {
		name       string
		call       Call
		policyMode string
		policyType string
		port       string
	}{
		{
			name:       "local-system pathScopeAudit",
			call:       Call{Identifier: LocalSystemIdentifier, Action: "readFile", Arguments: mustArgs(t, map[string]any{"path": "/work/a.txt"})},
			policyMode: InterventionRequired, policyType: "pathScopeAudit", port: "relay",
		},
		{
			name:       "claude-code Bash",
			call:       Call{Identifier: ClaudeCodeIdentifier, Action: "Bash", Arguments: mustArgs(t, map[string]any{"command": "echo hi"})},
			policyMode: InterventionRequired, policyType: "claudeCodeExecution", port: "runner",
		},
		{
			name:       "cloud-sandbox deleteFiles always",
			call:       Call{Identifier: CloudSandboxIdentifier, Action: "deleteFiles", Arguments: mustArgs(t, map[string]any{"paths": []string{"/a"}})},
			policyMode: InterventionAlways, policyType: "cloudSandboxDeleteAudit", port: "runner",
		},
		{
			name:       "agent-email sendMessage always",
			call:       Call{Identifier: AgentEmailIdentifier, Action: "sendMessage", Arguments: mustArgs(t, map[string]any{"to": "a@example.com", "text": "hi"})},
			policyMode: InterventionAlways, policyType: "agentEmailOutboundAudit", port: "runner",
		},
		{
			name:       "mcp-events subscribeEvent",
			call:       Call{Identifier: McpEventsIdentifier, Action: "subscribeEvent", Arguments: mustArgs(t, map[string]any{"connector": "github", "name": "issues", "instructions": "notify me"})},
			policyMode: InterventionRequired, policyType: "mcpEventsSubscription", port: "runner",
		},
		{
			name:       "webhook createWebhook",
			call:       Call{Identifier: WebhookIdentifier, Action: "createWebhook", Arguments: mustArgs(t, map[string]any{"name": "calls"})},
			policyMode: InterventionRequired, policyType: "webhookManagement", port: "runner",
		},
	}

	for _, tc := range approvalCases {
		t.Run(tc.name, func(t *testing.T) {
			call := tc.call
			call.Scope = scope
			beforeRunner, beforeRelay := runner.callCount(), relay.callCount()
			result, err := registry.Execute(context.Background(), call)
			if err == nil {
				t.Fatalf("expected intervention error, got %#v", result)
			}
			if result.Success {
				t.Fatalf("failed execution marked success")
			}
			var toolErr *Error
			if !errors.As(err, &toolErr) {
				t.Fatalf("error type %T", err)
			}
			if toolErr.Code != ErrorCodeInterventionRequired {
				t.Fatalf("code = %q, want intervention_required", toolErr.Code)
			}
			if toolErr.Intervention == nil ||
				toolErr.Intervention.Mode != tc.policyMode ||
				toolErr.Intervention.Type != tc.policyType {
				t.Fatalf("intervention = %#v", toolErr.Intervention)
			}
			if runner.callCount() != beforeRunner || relay.callCount() != beforeRelay {
				t.Fatalf("port called despite missing approval")
			}

			call.Approved = true
			executeTier2OK(t, registry, call)
			if tc.port == "runner" && runner.callCount() != beforeRunner+1 {
				t.Fatalf("approved call did not reach runner")
			}
			if tc.port == "relay" && relay.callCount() != beforeRelay+1 {
				t.Fatalf("approved call did not reach relay")
			}
		})
	}
}

func TestTier2ParkedResumeCancelTimeout(t *testing.T) {
	deps, runner, relay, _, _ := tier2TestDeps()
	registry, err := NewTier2BuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewTier2BuiltinRegistry: %v", err)
	}
	scope := tier2Scope()

	runner.runFn = func(_ context.Context, _ Scope, request RunnerRequest) (RunnerResult, error) {
		switch request.Action {
		case "waitForMessage":
			return RunnerResult{
				Status:  RunStatusWaiting,
				Content: "waiting for mail",
				Output:  map[string]any{"mailbox": "inbox"},
				Parked: &ParkedState{
					TicketID:     "tkt-mail",
					Kind:         "external_callback",
					PollAction:   "waitForMessage",
					ResumeAction: "waitForMessage",
				},
			}, nil
		case "generateVideo":
			return RunnerResult{Status: RunStatusTimedOut, Content: "still processing"}, nil
		default:
			return RunnerResult{Status: RunStatusParked, Parked: &ParkedState{TicketID: "tkt-generic"}}, nil
		}
	}

	// Parked result is not automatic success.
	result, err := registry.Execute(context.Background(), Call{
		Identifier: AgentEmailIdentifier,
		Action:     "waitForMessage",
		Arguments:  mustArgs(t, map[string]any{"timeoutMs": 5000}),
		Scope:      scope,
	})
	if err != nil {
		t.Fatalf("parked Execute error: %v", err)
	}
	if result.Success || result.Status != RunStatusWaiting {
		t.Fatalf("parked result = %#v", result)
	}
	if result.Parked == nil || result.Parked.TicketID != "tkt-mail" ||
		result.Parked.Status != RunStatusWaiting ||
		result.Parked.Kind != "external_callback" {
		t.Fatalf("parked state = %#v", result.Parked)
	}

	// Resume/Cancel through AsyncTool and the injected RunnerPort.
	rawTool, ok := registry.Get(AgentEmailIdentifier)
	if !ok {
		t.Fatal("agent-email tool missing")
	}
	async, ok := rawTool.(AsyncTool)
	if !ok {
		t.Fatal("agent-email tool does not implement AsyncTool")
	}
	runner.resumeFn = func(_ context.Context, s Scope, ticket string) (RunnerResult, error) {
		if ticket != "tkt-mail" {
			t.Fatalf("resume ticket = %q", ticket)
		}
		return RunnerResult{Status: RunStatusCompleted, Content: "message arrived", Output: map[string]any{"id": "m1"}}, nil
	}
	resumed, err := async.Resume(context.Background(), scope, "tkt-mail")
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if resumed.Status != RunStatusCompleted || resumed.Content != "message arrived" {
		t.Fatalf("resumed = %#v", resumed)
	}
	runner.cancelFn = func(_ context.Context, _ Scope, ticket string) (RunnerResult, error) {
		return RunnerResult{Status: RunStatusCanceled, Parked: &ParkedState{TicketID: ticket}}, nil
	}
	canceled, err := async.Cancel(context.Background(), scope, "tkt-mail")
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if canceled.Status != RunStatusCanceled || canceled.Content != "operation canceled" {
		t.Fatalf("canceled = %#v", canceled)
	}
	if _, err := async.Resume(context.Background(), scope, " "); err == nil {
		t.Fatal("empty ticket accepted")
	}

	// Relay parked/resume/cancel.
	relay.callFn = func(_ context.Context, _ Scope, request DeviceRelayRequest) (RunnerResult, error) {
		return RunnerResult{
			Status: RunStatusParked,
			Parked: &ParkedState{TicketID: "tkt-device", Kind: "device_call", ResumeAction: "activateDevice"},
		}, nil
	}
	result, err = registry.Execute(context.Background(), Call{
		Identifier: RemoteDeviceIdentifier,
		Action:     "activateDevice",
		Arguments:  mustArgs(t, map[string]any{"deviceId": "dev-1"}),
		Scope:      scope,
	})
	if err != nil {
		t.Fatalf("relay parked Execute: %v", err)
	}
	if result.Success || result.Status != RunStatusParked || result.Parked.TicketID != "tkt-device" {
		t.Fatalf("relay parked result = %#v", result)
	}
	rawRelayTool, _ := registry.Get(RemoteDeviceIdentifier)
	relayAsync, ok := rawRelayTool.(AsyncTool)
	if !ok {
		t.Fatal("remote-device does not implement AsyncTool")
	}
	relay.resumeFn = func(_ context.Context, _ Scope, _ string) (RunnerResult, error) {
		return RunnerResult{Status: RunStatusCompleted, Content: "device online"}, nil
	}
	relay.cancelFn = func(_ context.Context, _ Scope, _ string) (RunnerResult, error) {
		return RunnerResult{Status: RunStatusCanceled}, nil
	}
	resumedRelay, err := relayAsync.Resume(context.Background(), scope, "tkt-device")
	if err != nil || resumedRelay.Status != RunStatusCompleted {
		t.Fatalf("relay Resume = %#v, %v", resumedRelay, err)
	}
	canceledRelay, err := relayAsync.Cancel(context.Background(), scope, "tkt-device")
	if err != nil || canceledRelay.Status != RunStatusCanceled {
		t.Fatalf("relay Cancel = %#v, %v", canceledRelay, err)
	}

	// Timed-out result is non-success and preserves content.
	result, err = registry.Execute(context.Background(), Call{
		Identifier: VideoGenerationIdentifier,
		Action:     "generateVideo",
		Arguments:  mustArgs(t, map[string]any{"prompt": "a cat"}),
		Scope:      scope,
	})
	if err != nil {
		t.Fatalf("timeout Execute: %v", err)
	}
	if result.Success || result.Status != RunStatusTimedOut || result.Content != "still processing" {
		t.Fatalf("timeout result = %#v", result)
	}

	// Invalid parked result without ticket id is an internal contract error.
	runner.runFn = func(context.Context, Scope, RunnerRequest) (RunnerResult, error) {
		return RunnerResult{Status: RunStatusParked}, nil
	}
	_, err = registry.Execute(context.Background(), Call{
		Identifier: AgentEmailIdentifier,
		Action:     "listMailboxes",
		Scope:      scope,
	})
	if err == nil {
		t.Fatal("parked result without ticket accepted")
	}
	var toolErr *Error
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodeInternal ||
		toolErr.Message != "external runner returned an invalid parked result" {
		t.Fatalf("invalid parked error = %v", err)
	}

	// Port deadline error is classified and sanitized by the registry.
	runner.runFn = func(context.Context, Scope, RunnerRequest) (RunnerResult, error) {
		return RunnerResult{}, context.DeadlineExceeded
	}
	_, err = registry.Execute(context.Background(), Call{
		Identifier: AgentEmailIdentifier,
		Action:     "listMailboxes",
		Scope:      scope,
	})
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodeUnavailable || toolErr.Message != "operation timed out" {
		t.Fatalf("port deadline error = %v", err)
	}

	// All 11 Tier2 tools expose the async contract.
	for _, id := range Tier2Identifiers() {
		tool, ok := registry.Get(id)
		if !ok {
			t.Fatalf("tool %s missing", id)
		}
		if _, ok := tool.(AsyncTool); !ok {
			t.Fatalf("tool %s does not implement AsyncTool", id)
		}
	}
}

func TestTier2ErrorSanitizationAndValidation(t *testing.T) {
	deps, runner, relay, _, _ := tier2TestDeps()
	registry, err := NewTier2BuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewTier2BuiltinRegistry: %v", err)
	}
	scope := tier2Scope()

	// Raw port errors are sanitized and never leak cause text.
	secret := "postgres {{PASSWORD_abc123}}=super-secret"
	runner.runFn = func(context.Context, Scope, RunnerRequest) (RunnerResult, error) {
		return RunnerResult{}, errors.New(secret)
	}
	_, err = registry.Execute(context.Background(), Call{
		Identifier: AgentEmailIdentifier,
		Action:     "listMailboxes",
		Scope:      scope,
	})
	var toolErr *Error
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodeInternal {
		t.Fatalf("sanitized error = %v", err)
	}
	if strings.Contains(toolErr.Message, "super-secret") || strings.Contains(toolErr.Message, "PASSWORD") {
		t.Fatalf("error leaked cause: %q", toolErr.Message)
	}
	if toolErr.Message != "tool execution failed" {
		t.Fatalf("internal message = %q", toolErr.Message)
	}

	relay.callFn = func(context.Context, Scope, DeviceRelayRequest) (RunnerResult, error) {
		return RunnerResult{}, ErrNotFound
	}
	_, err = registry.Execute(context.Background(), Call{
		Identifier: RemoteDeviceIdentifier,
		Action:     "listOnlineDevices",
		Scope:      scope,
	})
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("sentinel classification = %v", err)
	}

	runner.runFn = nil
	relay.callFn = nil

	invalidCalls := []struct {
		name string
		call Call
	}{
		{
			name: "remote-device missing deviceId",
			call: Call{Identifier: RemoteDeviceIdentifier, Action: "activateDevice", Arguments: mustArgs(t, map[string]any{}), Scope: scope},
		},
		{
			name: "remote-device blank deviceId",
			call: Call{Identifier: RemoteDeviceIdentifier, Action: "activateDevice", Arguments: mustArgs(t, map[string]any{"deviceId": "  "}), Scope: scope},
		},
		{
			name: "local-system missing path",
			call: Call{Identifier: LocalSystemIdentifier, Action: "readFile", Arguments: mustArgs(t, map[string]any{}), Scope: scope, Approved: true},
		},
		{
			name: "local-system edit same text",
			call: Call{Identifier: LocalSystemIdentifier, Action: "editFile", Arguments: mustArgs(t, map[string]any{"file_path": "/a", "old_string": "x", "new_string": "x"}), Scope: scope, Approved: true},
		},
		{
			name: "browser missing topic",
			call: Call{Identifier: BrowserIdentifier, Action: "snapshot", Scope: Scope{UserID: "u", Permissions: allTier2Permissions()}},
		},
		{
			name: "browser click without ref or coords",
			call: Call{Identifier: BrowserIdentifier, Action: "click", Arguments: mustArgs(t, map[string]any{}), Scope: scope},
		},
		{
			name: "browser navigate non-http url",
			call: Call{Identifier: BrowserIdentifier, Action: "navigate", Arguments: mustArgs(t, map[string]any{"url": "javascript:alert(1)"}), Scope: scope},
		},
		{
			name: "claude-code invalid enum",
			call: Call{Identifier: ClaudeCodeIdentifier, Action: "ExitWorktree", Arguments: mustArgs(t, map[string]any{"action": "bogus"}), Scope: scope, Approved: true},
		},
		{
			name: "claude-code SendMessage missing body",
			call: Call{Identifier: ClaudeCodeIdentifier, Action: "SendMessage", Arguments: mustArgs(t, map[string]any{"to": "peer"}), Scope: scope, Approved: true},
		},
		{
			name: "cloud-sandbox missing language",
			call: Call{Identifier: CloudSandboxIdentifier, Action: "executeCode", Arguments: mustArgs(t, map[string]any{"description": "run", "code": "x"}), Scope: scope, Approved: true},
		},
		{
			name: "cloud-sandbox empty delete paths",
			call: Call{Identifier: CloudSandboxIdentifier, Action: "deleteFiles", Arguments: mustArgs(t, map[string]any{"paths": []string{}}), Scope: scope, Approved: true},
		},
		{
			name: "agent-email bad since",
			call: Call{Identifier: AgentEmailIdentifier, Action: "searchMessages", Arguments: mustArgs(t, map[string]any{"since": "yesterday"}), Scope: scope},
		},
		{
			name: "agent-email missing message id",
			call: Call{Identifier: AgentEmailIdentifier, Action: "readMessage", Arguments: mustArgs(t, map[string]any{}), Scope: scope},
		},
		{
			name: "mcp-events missing instructions",
			call: Call{Identifier: McpEventsIdentifier, Action: "subscribeEvent", Arguments: mustArgs(t, map[string]any{"connector": "github", "name": "issues"}), Scope: scope, Approved: true},
		},
		{
			name: "image-generation blank prompt",
			call: Call{Identifier: ImageGenerationIdentifier, Action: "generateImage", Arguments: mustArgs(t, map[string]any{"prompt": "   "}), Scope: scope},
		},
		{
			name: "video-generation end frame without first frame",
			call: Call{Identifier: VideoGenerationIdentifier, Action: "generateVideo", Arguments: mustArgs(t, map[string]any{"prompt": "x", "endImageUrl": "https://example.com/end.png"}), Scope: scope},
		},
		{
			name: "web-browsing invalid url",
			call: Call{Identifier: WebBrowsingIdentifier, Action: "crawlSinglePage", Arguments: mustArgs(t, map[string]any{"url": "ftp://example.com"}), Scope: scope},
		},
		{
			name: "web-browsing too many urls",
			call: Call{Identifier: WebBrowsingIdentifier, Action: "crawlMultiPages", Arguments: mustArgs(t, map[string]any{"urls": []string{
				"https://a.com", "https://b.com", "https://c.com", "https://d.com",
				"https://e.com", "https://f.com", "https://g.com", "https://h.com",
				"https://i.com", "https://j.com", "https://k.com", "https://l.com",
				"https://m.com",
			}}), Scope: scope},
		},
		{
			name: "webhook update without settings",
			call: Call{Identifier: WebhookIdentifier, Action: "updateWebhook", Arguments: mustArgs(t, map[string]any{"webhookId": "wh-1"}), Scope: scope, Approved: true},
		},
		{
			name: "webhook missing webhookId",
			call: Call{Identifier: WebhookIdentifier, Action: "listWebhookCalls", Arguments: mustArgs(t, map[string]any{}), Scope: scope},
		},
	}

	for _, tc := range invalidCalls {
		t.Run(tc.name, func(t *testing.T) {
			call := tc.call
			if call.Arguments == nil {
				call.Arguments = json.RawMessage(`{}`)
			}
			_, err := registry.Execute(context.Background(), call)
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			var classified *Error
			if !errors.As(err, &classified) {
				t.Fatalf("error type %T", err)
			}
			if classified.Code != ErrorCodeInvalidArguments && classified.Code != ErrorCodeFailedPrecondition {
				t.Fatalf("code = %q (%v)", classified.Code, err)
			}
		})
	}

	// SSRF rejection on Claude Code WebFetch happens before RunnerPort.
	ssrfCalls := 0
	deps.SSRF.(*fakeSSRFGuard).check = func(context.Context, Scope, string) error {
		ssrfCalls++
		return errors.New("blocked by policy secret detail")
	}
	beforeRunner := runner.callCount()
	_, err = registry.Execute(context.Background(), Call{
		Identifier: ClaudeCodeIdentifier,
		Action:     "WebFetch",
		Arguments:  mustArgs(t, map[string]any{"url": "http://169.254.169.254/latest/meta-data"}),
		Scope:      scope,
	})
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodePermissionDenied ||
		toolErr.Message != "URL is not allowed by network policy" {
		t.Fatalf("web fetch ssrf error = %v", err)
	}
	if strings.Contains(toolErr.Message, "secret detail") {
		t.Fatalf("ssrf error leaked detail: %q", toolErr.Message)
	}
	if ssrfCalls != 1 || runner.callCount() != beforeRunner {
		t.Fatalf("ssrfCalls=%d runnerCalls=%d", ssrfCalls, runner.callCount())
	}
}

func TestWebBrowsingHTTPSSRFAndSearch(t *testing.T) {
	requestCount := 0
	var lastAccept string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestCount++
		lastAccept = request.Header.Get("Accept")
		switch request.URL.Path {
		case "/page1":
			_, _ = writer.Write([]byte("page-one"))
		case "/page2":
			_, _ = writer.Write([]byte("page-two"))
		case "/fail":
			writer.WriteHeader(http.StatusInternalServerError)
			_, _ = writer.Write([]byte("internal secret body"))
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	runner := &fakeRunner{}
	guard := &fakeSSRFGuard{check: func(_ context.Context, _ Scope, rawURL string) error {
		if strings.HasPrefix(rawURL, server.URL) {
			return nil
		}
		return errors.New("ssrf blocked secret detail")
	}}
	deps := Tier2Dependencies{
		Runner:      runner,
		DeviceRelay: &fakeRelay{},
		HTTP:        NewHTTPClientPort(server.Client()),
		SSRF:        guard,
	}
	registry, err := NewTier2BuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewTier2BuiltinRegistry: %v", err)
	}
	scope := tier2Scope()

	result := executeTier2OK(t, registry, Call{
		Identifier: WebBrowsingIdentifier,
		Action:     "crawlSinglePage",
		Arguments:  mustArgs(t, map[string]any{"url": server.URL + "/page1", "offset": 1}),
		Scope:      scope,
	})
	if result.Content != "page-one" || result.Status != RunStatusCompleted {
		t.Fatalf("crawl result = %#v", result)
	}
	output, ok := result.Output.(map[string]any)
	if !ok || output["statusCode"] != 200 || output["url"] != server.URL+"/page1" {
		t.Fatalf("crawl output = %#v", result.Output)
	}
	if requestCount != 1 || !strings.Contains(lastAccept, "text/html") {
		t.Fatalf("requestCount=%d accept=%q", requestCount, lastAccept)
	}
	if guard.callCount() != 1 {
		t.Fatalf("ssrf guard calls = %d", guard.callCount())
	}
	guard.mu.Lock()
	ssrfScope := guard.calls[0].Scope
	ssrfURL := guard.calls[0].URL
	guard.mu.Unlock()
	if ssrfURL != server.URL+"/page1" || !reflect.DeepEqual(ssrfScope, scope) {
		t.Fatalf("ssrf guard scope/url mismatch: %q %#v", ssrfURL, ssrfScope)
	}

	result = executeTier2OK(t, registry, Call{
		Identifier: WebBrowsingIdentifier,
		Action:     "crawlMultiPages",
		Arguments:  mustArgs(t, map[string]any{"urls": []string{server.URL + "/page1", server.URL + "/page2"}}),
		Scope:      scope,
	})
	if !strings.Contains(result.Content, "page-one") || !strings.Contains(result.Content, "page-two") {
		t.Fatalf("multi crawl content = %q", result.Content)
	}
	multiOutput, _ := result.Output.(map[string]any)
	if multiOutput["count"] != 2 || multiOutput["requested"] != 2 {
		t.Fatalf("multi output = %#v", result.Output)
	}

	beforeRequests := requestCount
	_, err = registry.Execute(context.Background(), Call{
		Identifier: WebBrowsingIdentifier,
		Action:     "crawlSinglePage",
		Arguments:  mustArgs(t, map[string]any{"url": "https://blocked.example/x"}),
		Scope:      scope,
	})
	var toolErr *Error
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodePermissionDenied ||
		toolErr.Message != "URL is not allowed by network policy" {
		t.Fatalf("ssrf error = %v", err)
	}
	if strings.Contains(toolErr.Message, "secret") || requestCount != beforeRequests {
		t.Fatalf("ssrf rejection leaked or requested page: %v count=%d", err, requestCount-beforeRequests)
	}

	_, err = registry.Execute(context.Background(), Call{
		Identifier: WebBrowsingIdentifier,
		Action:     "crawlSinglePage",
		Arguments:  mustArgs(t, map[string]any{"url": server.URL + "/fail"}),
		Scope:      scope,
	})
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodeUnavailable ||
		!strings.Contains(toolErr.Message, "status 500") {
		t.Fatalf("http failure = %v", err)
	}
	if strings.Contains(toolErr.Message, "secret body") {
		t.Fatalf("http failure leaked body: %q", toolErr.Message)
	}

	// Search routes through RunnerPort and does not call HTTP/SSRF.
	beforeGuard := guard.callCount()
	result = executeTier2OK(t, registry, Call{
		Identifier: WebBrowsingIdentifier,
		Action:     "search",
		Arguments:  mustArgs(t, map[string]any{"query": "lobehub"}),
		Scope:      scope,
	})
	if runner.callCount() != 1 || guard.callCount() != beforeGuard {
		t.Fatalf("search routing mismatch runner=%d guard=%d", runner.callCount(), guard.callCount())
	}
	searchCall := runner.lastCall(t)
	if searchCall.Request.Action != "search" ||
		searchCall.Request.Arguments["query"] != "lobehub" ||
		!reflect.DeepEqual(searchCall.Scope, scope) {
		t.Fatalf("search call = %#v", searchCall)
	}
	if result.Status != RunStatusCompleted {
		t.Fatalf("search result = %#v", result)
	}
}

func TestPlatformSSRFGuardAdapter(t *testing.T) {
	client, err := ssrf.New(ssrf.Config{})
	if err != nil {
		t.Fatalf("ssrf.New: %v", err)
	}
	guard := NewPlatformSSRFGuard(client)
	if err := guard.ValidateURL(
		context.Background(),
		tier2Scope(),
		"http://169.254.169.254/latest/meta-data",
	); err == nil {
		t.Fatal("metadata IP was not blocked by platform SSRF guard")
	}
	if err := guard.ValidateURL(context.Background(), tier2Scope(), "not-a-url"); err == nil {
		t.Fatal("invalid URL was not rejected")
	}
}

func executeErrCode(t *testing.T, registry *Registry, call Call, want string) *Error {
	t.Helper()
	result, err := registry.Execute(context.Background(), call)
	if err == nil {
		t.Fatalf("expected error code %s, got %#v", want, result)
	}
	if result.Success {
		t.Fatalf("failed execution marked success")
	}
	var toolErr *Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("error type %T", err)
	}
	if toolErr.Code != want {
		t.Fatalf("code = %q, want %q (%v)", toolErr.Code, want, err)
	}
	return toolErr
}
