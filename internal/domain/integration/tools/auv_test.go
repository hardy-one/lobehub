package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeAUVPort struct {
	scope            Scope
	input            AUVCommandInput
	calls            int
	hasDeadline      bool
	deadlineRemained time.Duration
	result           AUVCommandResult
	err              error
}

func (f *fakeAUVPort) RunCommand(ctx context.Context, scope Scope, input AUVCommandInput) (AUVCommandResult, error) {
	f.calls++
	f.scope = scope
	f.input = input
	if deadline, ok := ctx.Deadline(); ok {
		f.hasDeadline = true
		f.deadlineRemained = time.Until(deadline)
	}
	if f.err != nil {
		return AUVCommandResult{}, f.err
	}
	return f.result, nil
}

func auvScope(permissions ...string) Scope {
	if len(permissions) == 0 {
		permissions = []string{PermissionComputerUseExecute}
	}
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		OperationID: "op-1",
		Permissions: permissions,
	}
}

func newAUVRegistry(t *testing.T, port *fakeAUVPort) *Registry {
	t.Helper()
	tool, err := NewAUVTool(port)
	if err != nil {
		t.Fatalf("NewAUVTool: %v", err)
	}
	return newToolRegistry(t, tool)
}

func TestAUVRunCommandRequiresApprovalAndForwardsScope(t *testing.T) {
	port := &fakeAUVPort{
		result: AUVCommandResult{
			Argv:     []string{"invoke", "display.list"},
			ExitCode: 0,
			Output:   map[string]any{"screens": []any{}},
		},
	}
	registry := newAUVRegistry(t, port)
	call := Call{
		Identifier: AUVIdentifier,
		Action:     "runCommand",
		Arguments: mustArgs(t, map[string]any{
			"argv":      []any{"invoke", "display.list"},
			"reasoning": "Find the screen to inspect",
		}),
		Scope: auvScope(),
	}
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired {
		t.Fatalf("unapproved code = %q", toolErr.Code)
	}
	if toolErr.Intervention == nil || toolErr.Intervention.Mode != InterventionRequired ||
		toolErr.Intervention.Type != "computer_use_command" {
		t.Fatalf("intervention metadata = %#v", toolErr.Intervention)
	}
	if port.calls != 0 {
		t.Fatal("port called without approval")
	}

	// Permission is still checked before approval.
	noPermission := call
	noPermission.Scope = Scope{UserID: "user-1"}
	if toolErr := executeErr(t, registry, noPermission); toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("missing permission code = %q", toolErr.Code)
	}

	call.Approved = true
	result := executeOK(t, registry, call)
	if port.calls != 1 || len(port.input.Argv) != 2 || port.input.Argv[0] != "invoke" ||
		port.input.Reasoning != "Find the screen to inspect" {
		t.Fatalf("port input = %#v", port.input)
	}
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" ||
		port.scope.AgentID != "agent-1" || port.scope.TopicID != "topic-1" ||
		port.scope.OperationID != "op-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if !port.hasDeadline || port.deadlineRemained > auvDefaultTimeout ||
		port.deadlineRemained < auvDefaultTimeout-5*time.Second {
		t.Fatalf("default deadline = %v (set=%v)", port.deadlineRemained, port.hasDeadline)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(result.Content), &payload); err != nil {
		t.Fatalf("content is not JSON: %v (%q)", err, result.Content)
	}
	if payload["exitCode"].(float64) != 0 {
		t.Fatalf("content = %#v", payload)
	}
	output, ok := result.Output.(AUVCommandResult)
	if !ok || output.ExitCode != 0 || output.Argv[1] != "display.list" {
		t.Fatalf("output = %#v", result.Output)
	}
}

func TestAUVPreservesCallerDeadline(t *testing.T) {
	port := &fakeAUVPort{result: AUVCommandResult{Argv: []string{"invoke", "display.list"}}}
	tool, err := NewAUVTool(port)
	if err != nil {
		t.Fatalf("NewAUVTool: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := tool.Execute(ctx, Invocation{
		Action:    "runCommand",
		Arguments: map[string]any{"argv": []any{"invoke", "display.list"}},
		Scope:     auvScope(),
	}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !port.hasDeadline || port.deadlineRemained > 5*time.Second {
		t.Fatalf("caller deadline was replaced: %v", port.deadlineRemained)
	}
}

func TestAUVNonZeroExitPreservesStructuredResult(t *testing.T) {
	port := &fakeAUVPort{
		result: AUVCommandResult{
			Argv:     []string{"invoke", "display.capture"},
			ExitCode: 2,
			Output:   map[string]any{"error": "no display"},
			Stderr:   "auv: no display available",
		},
	}
	registry := newAUVRegistry(t, port)
	toolErr := executeErr(t, registry, Call{
		Identifier: AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustArgs(t, map[string]any{"argv": []any{"invoke", "display.capture"}}),
		Scope:      auvScope(),
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("nonzero code = %q", toolErr.Code)
	}
	if toolErr.Message != "auv: no display available" {
		t.Fatalf("nonzero message = %q", toolErr.Message)
	}
	var commandErr *AUVCommandError
	if !errors.As(toolErr, &commandErr) {
		t.Fatalf("structured command error not preserved: %v", toolErr)
	}
	if commandErr.Result.ExitCode != 2 || commandErr.Result.Output.(map[string]any)["error"] != "no display" {
		t.Fatalf("command result = %#v", commandErr.Result)
	}
	if commandErr.Error() == "" || errors.Unwrap(commandErr) != nil {
		t.Fatalf("command error methods = %q / %v", commandErr.Error(), errors.Unwrap(commandErr))
	}
	var nilError *AUVCommandError
	if nilError.Error() != "" || nilError.Unwrap() != nil {
		t.Fatal("nil AUVCommandError did not stay safe")
	}

	port.result.Stderr = ""
	toolErr = executeErr(t, registry, Call{
		Identifier: AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustArgs(t, map[string]any{"argv": []any{"invoke", "display.capture"}}),
		Scope:      auvScope(),
		Approved:   true,
	})
	if toolErr.Message != "Computer Use exited with code 2" {
		t.Fatalf("fallback message = %q", toolErr.Message)
	}
}

func TestAUVArgvValidationAndErrors(t *testing.T) {
	port := &fakeAUVPort{}
	registry := newAUVRegistry(t, port)

	invalid := []map[string]any{
		{},
		{"argv": "invoke display.list"},
		{"argv": []any{"invoke"}},
		{"argv": []any{1, "display.list"}},
		{"argv": []any{"run", "display.list"}},
		{"argv": []any{"invoke", "   "}},
		{"argv": []any{"invoke", "display.list\u0000"}},
	}
	for index, args := range invalid {
		toolErr := executeErr(t, registry, Call{
			Identifier: AUVIdentifier,
			Action:     "runCommand",
			Arguments:  mustArgs(t, args),
			Scope:      auvScope(),
			Approved:   true,
		})
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("invalid argv %d: code = %q (%s)", index, toolErr.Code, toolErr.Message)
		}
	}
	if port.calls != 0 {
		t.Fatalf("port called %d times on invalid argv", port.calls)
	}

	// Invalid arguments and unauthenticated are rejected before approval.
	toolErr := executeErr(t, registry, Call{
		Identifier: AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustArgs(t, map[string]any{"argv": []any{"invoke", "display.list"}}),
		Scope:      Scope{Permissions: []string{PermissionComputerUseExecute}},
	})
	if toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %q", toolErr.Code)
	}

	port.err = context.DeadlineExceeded
	toolErr = executeErr(t, registry, Call{
		Identifier: AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustArgs(t, map[string]any{"argv": []any{"invoke", "display.list"}}),
		Scope:      auvScope(),
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeUnavailable || toolErr.Message != "operation timed out" {
		t.Fatalf("deadline error = %#v", toolErr)
	}

	port.err = errors.New("device gateway: websocket closed with token abc")
	toolErr = executeErr(t, registry, Call{
		Identifier: AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustArgs(t, map[string]any{"argv": []any{"invoke", "display.list"}}),
		Scope:      auvScope(),
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("sanitized error = %#v", toolErr)
	}
	if strings.Contains(toolErr.Message, "token") {
		t.Fatalf("message leaked cause: %q", toolErr.Message)
	}
}

func TestAUVManifest(t *testing.T) {
	tool, err := NewAUVTool(&fakeAUVPort{})
	if err != nil {
		t.Fatalf("NewAUVTool: %v", err)
	}
	manifest := tool.Manifest()
	if manifest.Identifier != AUVIdentifier || !manifest.RequiresActor ||
		manifest.Name != "Computer Use" || manifest.Type != "builtin" {
		t.Fatalf("manifest = %#v", manifest)
	}
	if len(manifest.Actions) != 1 {
		t.Fatalf("actions = %d, want 1", len(manifest.Actions))
	}
	action := manifest.Actions[0]
	if action.Name != "runCommand" || action.Intervention.Mode != InterventionRequired ||
		action.Intervention.Type != "computer_use_command" {
		t.Fatalf("action = %#v", action)
	}
	if len(action.Permissions) != 1 || action.Permissions[0] != PermissionComputerUseExecute {
		t.Fatalf("permissions = %#v", action.Permissions)
	}
	properties := action.Parameters["properties"].(map[string]any)
	argv := properties["argv"].(map[string]any)
	if argv["minItems"] != 2 {
		t.Fatalf("argv schema = %#v", argv)
	}
	if _, err := json.Marshal(manifest); err != nil {
		t.Fatalf("manifest not serializable: %v", err)
	}
}
