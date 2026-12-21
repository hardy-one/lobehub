package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func mustArgs(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return raw
}

func executeOK(t *testing.T, registry *Registry, call Call) Execution {
	t.Helper()
	result, err := registry.Execute(context.Background(), call)
	if err != nil {
		t.Fatalf("Execute(%s.%s) error: %v", call.Identifier, call.Action, err)
	}
	if !result.Success {
		t.Fatalf("Execute(%s.%s) not successful: %#v", call.Identifier, call.Action, result)
	}
	return result
}

func executeErr(t *testing.T, registry *Registry, call Call) *Error {
	t.Helper()
	result, err := registry.Execute(context.Background(), call)
	if err == nil {
		t.Fatalf("Execute(%s.%s) succeeded unexpectedly: %#v", call.Identifier, call.Action, result)
	}
	if result.Success {
		t.Fatalf("failed Execute marked success: %#v", result)
	}
	var toolErr *Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("error is not *Error: %T %v", err, err)
	}
	return toolErr
}

func newToolRegistry(t *testing.T, tool Tool) *Registry {
	t.Helper()
	registry, err := NewRegistry(tool)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return registry
}

func outputMap(t *testing.T, execution Execution) map[string]any {
	t.Helper()
	output, ok := execution.Output.(map[string]any)
	if !ok {
		t.Fatalf("output is %T, want map[string]any", execution.Output)
	}
	return output
}
