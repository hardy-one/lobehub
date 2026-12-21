package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeVerifyPort struct {
	scope  Scope
	input  VerifySubmitInput
	result VerifySubmitResult
	err    error
	calls  int
}

func (f *fakeVerifyPort) SubmitVerifyResult(ctx context.Context, scope Scope, input VerifySubmitInput) (VerifySubmitResult, error) {
	f.calls++
	f.scope = scope
	f.input = input
	if f.err != nil {
		return VerifySubmitResult{}, f.err
	}
	return f.result, nil
}

func verifyScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		OperationID: "op-1",
		Permissions: []string{PermissionVerifySubmit},
	}
}

func TestVerifyToolSubmitVerifyResult(t *testing.T) {
	port := &fakeVerifyPort{result: VerifySubmitResult{Status: "passed"}}
	tool, err := NewVerifyTool(port)
	if err != nil {
		t.Fatalf("NewVerifyTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	result := executeOK(t, registry, Call{
		Identifier: VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments: mustArgs(t, map[string]any{
			"checkItemId":     "criterion-1",
			"verdict":         "passed",
			"evidence":        "go test ./...",
			"reasoning":       "all green",
			"counterEvidence": "none",
			"limitation":      "none",
			"suggestion":      "none",
		}),
		Scope: verifyScope(),
	})
	if port.calls != 1 || port.scope.OperationID != "op-1" || port.scope.AgentID != "agent-1" ||
		port.scope.UserID != "user-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if port.input.CheckItemID != "criterion-1" || port.input.Verdict != "passed" ||
		port.input.Evidence != "go test ./..." || port.input.Reasoning != "all green" ||
		port.input.CounterEvidence != "none" || port.input.Limitation != "none" ||
		port.input.Suggestion != "none" {
		t.Fatalf("input = %#v", port.input)
	}
	if !strings.Contains(result.Content, `Recorded verdict "passed"`) {
		t.Fatalf("content = %q", result.Content)
	}
	output := outputMap(t, result)
	if output["checkItemId"] != "criterion-1" || output["verdict"] != "passed" || output["status"] != "passed" {
		t.Fatalf("output = %#v", output)
	}
}

func TestVerifyToolErrorsAndPermissions(t *testing.T) {
	port := &fakeVerifyPort{}
	tool, _ := NewVerifyTool(port)
	registry := newToolRegistry(t, tool)
	base := Call{
		Identifier: VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments:  mustArgs(t, map[string]any{"checkItemId": "c-1", "verdict": "failed"}),
		Scope:      verifyScope(),
	}

	// Missing operation context.
	noOp := base
	noOp.Scope = Scope{UserID: "user-1", Permissions: []string{PermissionVerifySubmit}}
	toolErr := executeErr(t, registry, noOp)
	if toolErr.Code != ErrorCodeFailedPrecondition || port.calls != 0 {
		t.Fatalf("missing operation = %#v calls=%d", toolErr, port.calls)
	}

	// Permission denied.
	noPerm := base
	noPerm.Scope = Scope{UserID: "user-1", OperationID: "op-1"}
	toolErr = executeErr(t, registry, noPerm)
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	// Invalid verdict rejected by schema.
	badVerdict := base
	badVerdict.Arguments = mustArgs(t, map[string]any{"checkItemId": "c-1", "verdict": "maybe"})
	toolErr = executeErr(t, registry, badVerdict)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("invalid verdict code = %q", toolErr.Code)
	}

	// Blank checkItemId rejected.
	blank := base
	blank.Arguments = mustArgs(t, map[string]any{"checkItemId": "  ", "verdict": "failed"})
	toolErr = executeErr(t, registry, blank)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("blank checkItemId code = %q", toolErr.Code)
	}

	// Raw port error sanitized.
	port.err = errors.New("verify db exploded secret")
	toolErr = executeErr(t, registry, base)
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
}
