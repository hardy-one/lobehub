package tools

import (
	"testing"
)

func assertBatchUnknownAction(t *testing.T, registry *Registry, identifier string, scope Scope) {
	t.Helper()
	toolErr := executeErr(t, registry, Call{
		Identifier: identifier,
		Action:     "__unsupported_action__",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      scope,
	})
	if toolErr.Code != ErrorCodeUnknownAction {
		t.Fatalf("unsupported action code = %q (%s)", toolErr.Code, toolErr.Message)
	}
}

func assertBatchPermissionDenied(t *testing.T, registry *Registry, call Call) {
	t.Helper()
	call.Scope.Permissions = nil
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q (%s)", toolErr.Code, toolErr.Message)
	}
}

func assertBatchInvalidArguments(t *testing.T, registry *Registry, call Call) {
	t.Helper()
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("invalid arguments code = %q (%s)", toolErr.Code, toolErr.Message)
	}
}

func assertBatchInternalSanitized(t *testing.T, registry *Registry, call Call) {
	t.Helper()
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("internal classification = %#v", toolErr)
	}
}
