package wiring_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func mustJSONArgs(t *testing.T, value map[string]any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return encoded
}

func executeToolOK(
	t *testing.T,
	registry *tools.Registry,
	call tools.Call,
) tools.Execution {
	t.Helper()
	result, err := registry.Execute(context.Background(), call)
	if err != nil {
		t.Fatalf("execute %s.%s: %v", call.Identifier, call.Action, err)
	}
	if !result.Success {
		t.Fatalf("execute %s.%s: success=false", call.Identifier, call.Action)
	}
	return result
}

func requireToolErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error code %s, got nil", code)
	}
	category := tools.ErrorCategory(err)
	if category == nil || category.Code != code {
		t.Fatalf("error code = %v, want %s (error: %v)", category, code, err)
	}
}

func TestNewRegistryFailClosedAndRegistersSixTools(t *testing.T) {
	resetTables(t)

	if _, err := toolswiring.NewBuiltinTools(nil); err == nil {
		t.Fatal("NewBuiltinTools(nil) succeeded, want fail-closed error")
	}
	if _, err := toolswiring.NewBuiltinDependencies(nil); err == nil {
		t.Fatal("NewBuiltinDependencies(nil) succeeded, want fail-closed error")
	}
	if _, err := toolswiring.NewRegistry(nil); err == nil {
		t.Fatal("NewRegistry(nil) succeeded, want fail-closed error")
	}

	registry, err := toolswiring.NewRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewRegistry(db): %v", err)
	}
	wantIdentifiers := []string{
		tools.GoalIdentifier,
		tools.CalculatorIdentifier,
		tools.KnowledgeBaseIdentifier,
		tools.MessageIdentifier,
		tools.TaskIdentifier,
		tools.MemoryIdentifier,
	}
	got := registry.Identifiers()
	if len(got) != len(wantIdentifiers) {
		t.Fatalf("identifiers = %v, want %v", got, wantIdentifiers)
	}
	for _, identifier := range wantIdentifiers {
		if !registry.Has(identifier) {
			t.Fatalf("registry missing %s", identifier)
		}
	}

	result := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CalculatorIdentifier,
		Action:     "calculate",
		Arguments:  mustJSONArgs(t, map[string]any{"expression": "2 + 3 * 4"}),
		Scope: tools.Scope{
			Permissions: []string{tools.PermissionCalculatorUse},
		},
	})
	if result.Content != "14" {
		t.Fatalf("calculator content = %q, want 14", result.Content)
	}
}

func TestBuiltinIdentifiersContainsSixCanonicalTools(t *testing.T) {
	identifiers := tools.BuiltinIdentifiers()
	if len(identifiers) != 30 {
		t.Fatalf("BuiltinIdentifiers len = %d, want 30", len(identifiers))
	}
	for _, want := range []string{
		tools.GoalIdentifier,
		tools.CalculatorIdentifier,
		tools.KnowledgeBaseIdentifier,
		tools.MessageIdentifier,
		tools.TaskIdentifier,
		tools.MemoryIdentifier,
	} {
		found := false
		for _, identifier := range identifiers {
			if identifier == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("BuiltinIdentifiers missing %s", want)
		}
	}
}
