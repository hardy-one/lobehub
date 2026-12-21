package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

type fakeTool struct {
	manifest Manifest
	exec     func(ctx context.Context, inv Invocation) (ToolOutput, error)
	calls    int
	lastInv  Invocation
	mu       sync.Mutex
}

func (f *fakeTool) Manifest() Manifest { return f.manifest }

func (f *fakeTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	f.mu.Lock()
	f.calls++
	f.lastInv = inv
	f.mu.Unlock()
	if f.exec != nil {
		return f.exec(ctx, inv)
	}
	return ToolOutput{Content: "ok", Output: map[string]any{"action": inv.Action}}, nil
}

func (f *fakeTool) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func testManifest(identifier string) Manifest {
	return Manifest{
		Identifier:    identifier,
		Name:          "Test",
		Description:   "test tool",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "echo",
				Description:  "echo",
				Intervention: InterventionPolicy{Mode: InterventionNever},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"message": map[string]any{"type": "string"},
					},
					"required": []string{"message"},
				},
			},
			{
				Name:        "danger",
				Description: "requires approval",
				Permissions: []string{"test:write"},
				Intervention: InterventionPolicy{
					Mode:   InterventionRequired,
					Type:   "approval",
					Reason: "needs approval",
				},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{},
				},
			},
		},
	}
}

func TestRegistryRegisterListLookupAndDuplicates(t *testing.T) {
	alpha := &fakeTool{manifest: testManifest("alpha")}
	betaManifest := testManifest("beta")
	betaManifest.Aliases = []string{"beta-old"}
	beta := &fakeTool{manifest: betaManifest}

	registry, err := NewRegistry(alpha)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	if err := registry.Register(beta); err != nil {
		t.Fatalf("Register beta: %v", err)
	}
	if got := registry.Identifiers(); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Fatalf("Identifiers = %#v", got)
	}
	if len(registry.List()) != 2 {
		t.Fatalf("List length = %d", len(registry.List()))
	}
	if tool, ok := registry.Get("alpha"); !ok || tool != alpha {
		t.Fatal("Get alpha failed")
	}
	if tool, ok := registry.Get("beta-old"); !ok || tool != beta {
		t.Fatal("Get alias failed")
	}
	if !registry.Has("beta-old") || registry.Has("missing") {
		t.Fatal("Has mismatch")
	}
	if _, _, ok := registry.Lookup("missing"); ok {
		t.Fatal("Lookup missing succeeded")
	}

	if err := registry.Register(&fakeTool{manifest: testManifest("alpha")}); !errors.Is(err, ErrDuplicateTool) {
		t.Fatalf("duplicate identifier error = %v", err)
	}
	aliasClash := testManifest("gamma")
	aliasClash.Aliases = []string{"beta-old"}
	if err := registry.Register(&fakeTool{manifest: aliasClash}); !errors.Is(err, ErrDuplicateTool) {
		t.Fatalf("duplicate alias error = %v", err)
	}
	if err := registry.Register(nil); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("nil tool error = %v", err)
	}
	if err := registry.Register(&fakeTool{manifest: Manifest{Identifier: "x"}}); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("empty manifest error = %v", err)
	}

	// A failed registration must not leave partial state behind.
	if registry.Has("gamma") {
		t.Fatal("failed registration leaked tool")
	}
	if err := registry.Register(&fakeTool{manifest: testManifest("gamma")}); err != nil {
		t.Fatalf("Register gamma after failed attempt: %v", err)
	}
}

func TestRegistryInvalidManifests(t *testing.T) {
	cases := []struct {
		name     string
		manifest Manifest
	}{
		{
			name: "no actions",
			manifest: Manifest{
				Identifier: "no-actions",
				Name:       "No actions",
				Actions:    nil,
			},
		},
		{
			name: "duplicate action",
			manifest: Manifest{
				Identifier: "dup-action",
				Name:       "Dup",
				Actions: []ActionManifest{
					{Name: "a", Parameters: map[string]any{"type": "object"}, Intervention: InterventionPolicy{Mode: InterventionNever}},
					{Name: "a", Parameters: map[string]any{"type": "object"}, Intervention: InterventionPolicy{Mode: InterventionNever}},
				},
			},
		},
		{
			name: "missing schema",
			manifest: Manifest{
				Identifier: "no-schema",
				Name:       "No schema",
				Actions: []ActionManifest{
					{Name: "a", Intervention: InterventionPolicy{Mode: InterventionNever}},
				},
			},
		},
		{
			name: "invalid intervention mode",
			manifest: Manifest{
				Identifier: "bad-mode",
				Name:       "Bad mode",
				Actions: []ActionManifest{
					{Name: "a", Parameters: map[string]any{"type": "object"}, Intervention: InterventionPolicy{Mode: "sometimes"}},
				},
			},
		},
		{
			name: "approval without type",
			manifest: Manifest{
				Identifier: "no-type",
				Name:       "No type",
				Actions: []ActionManifest{
					{Name: "a", Parameters: map[string]any{"type": "object"}, Intervention: InterventionPolicy{Mode: InterventionAlways}},
				},
			},
		},
		{
			name: "blank permission",
			manifest: Manifest{
				Identifier: "blank-perm",
				Name:       "Blank perm",
				Actions: []ActionManifest{
					{
						Name:         "a",
						Parameters:   map[string]any{"type": "object"},
						Intervention: InterventionPolicy{Mode: InterventionNever},
						Permissions:  []string{" "},
					},
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry, err := NewRegistry()
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			if err := registry.Register(&fakeTool{manifest: tc.manifest}); !errors.Is(err, ErrInvalidManifest) {
				t.Fatalf("Register error = %v, want ErrInvalidManifest", err)
			}
		})
	}
}

func TestRegistryExecuteSuccessAndScopePassthrough(t *testing.T) {
	alpha := &fakeTool{manifest: testManifest("alpha")}
	alpha.exec = func(_ context.Context, inv Invocation) (ToolOutput, error) {
		return ToolOutput{
			Content: "echo:" + stringArg(inv.Arguments, "message"),
			Output:  map[string]any{"message": inv.Arguments["message"]},
		}, nil
	}
	registry, err := NewRegistry(alpha)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	scope := Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		Permissions: []string{"test:read"},
	}
	result, err := registry.Execute(context.Background(), Call{
		Identifier: "alpha",
		Action:     "echo",
		Arguments:  json.RawMessage(`{"message":"hello"}`),
		Scope:      scope,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !result.Success || result.ToolIdentifier != "alpha" || result.Action != "echo" ||
		result.Content != "echo:hello" {
		t.Fatalf("result = %#v", result)
	}
	if alpha.lastInv.Scope.UserID != "user-1" || alpha.lastInv.Scope.WorkspaceID != "ws-1" ||
		alpha.lastInv.Scope.AgentID != "agent-1" {
		t.Fatalf("scope not forwarded: %#v", alpha.lastInv.Scope)
	}

	// Alias resolves to the canonical identifier in the execution result.
	aliasManifest := testManifest("aliased")
	aliasManifest.Aliases = []string{"old-alias"}
	aliasTool := &fakeTool{manifest: aliasManifest}
	registry.MustRegister(aliasTool)
	result, err = registry.Execute(context.Background(), Call{
		Identifier: "old-alias",
		Action:     "echo",
		Arguments:  json.RawMessage(`{"message":"x"}`),
		Scope:      scope,
	})
	if err != nil || result.ToolIdentifier != "aliased" {
		t.Fatalf("alias execute result=%#v err=%v", result, err)
	}
}

func TestRegistryExecuteErrors(t *testing.T) {
	manifest := testManifest("alpha")
	manifest.Actions = append(manifest.Actions, ActionManifest{
		Name:         "explode",
		Description:  "explode",
		Intervention: InterventionPolicy{Mode: InterventionNever},
		Parameters:   map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
	})
	alpha := &fakeTool{manifest: manifest}
	alpha.exec = func(_ context.Context, inv Invocation) (ToolOutput, error) {
		switch inv.Action {
		case "explode":
			return ToolOutput{}, errors.New("postgres password=super-secret")
		case "notfound":
			return ToolOutput{}, ErrNotFound
		case "panic":
			panic("boom")
		}
		return ToolOutput{Content: "ok"}, nil
	}
	// Add a notfound/panic action to the manifest for execution.
	for _, name := range []string{"notfound", "panic"} {
		manifest.Actions = append(manifest.Actions, ActionManifest{
			Name:         name,
			Description:  name,
			Intervention: InterventionPolicy{Mode: InterventionNever},
			Parameters:   map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		})
	}
	alpha.manifest = manifest
	registry, err := NewRegistry(alpha)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	scope := Scope{UserID: "u", Permissions: []string{"test:write"}}

	cases := []struct {
		name string
		call Call
		code string
	}{
		{
			name: "unknown tool",
			call: Call{Identifier: "missing", Action: "echo", Scope: scope},
			code: ErrorCodeUnknownTool,
		},
		{
			name: "unknown action",
			call: Call{Identifier: "alpha", Action: "missing", Scope: scope},
			code: ErrorCodeUnknownAction,
		},
		{
			name: "unauthenticated",
			call: Call{Identifier: "alpha", Action: "echo", Arguments: json.RawMessage(`{"message":"x"}`)},
			code: ErrorCodeUnauthenticated,
		},
		{
			name: "missing required argument",
			call: Call{Identifier: "alpha", Action: "echo", Scope: scope, Arguments: json.RawMessage(`{}`)},
			code: ErrorCodeInvalidArguments,
		},
		{
			name: "wrong argument type",
			call: Call{Identifier: "alpha", Action: "echo", Scope: scope, Arguments: json.RawMessage(`{"message":1}`)},
			code: ErrorCodeInvalidArguments,
		},
		{
			name: "additional property",
			call: Call{Identifier: "alpha", Action: "echo", Scope: scope, Arguments: json.RawMessage(`{"message":"x","extra":1}`)},
			code: ErrorCodeInvalidArguments,
		},
		{
			name: "non-object arguments",
			call: Call{Identifier: "alpha", Action: "echo", Scope: scope, Arguments: json.RawMessage(`[1]`)},
			code: ErrorCodeInvalidArguments,
		},
		{
			name: "malformed json",
			call: Call{Identifier: "alpha", Action: "echo", Scope: scope, Arguments: json.RawMessage(`{`)},
			code: ErrorCodeInvalidArguments,
		},
		{
			name: "permission denied",
			call: Call{Identifier: "alpha", Action: "danger", Scope: Scope{UserID: "u"}},
			code: ErrorCodePermissionDenied,
		},
		{
			name: "intervention required",
			call: Call{Identifier: "alpha", Action: "danger", Scope: scope},
			code: ErrorCodeInterventionRequired,
		},
		{
			name: "internal error sanitized",
			call: Call{Identifier: "alpha", Action: "explode", Scope: scope},
			code: ErrorCodeInternal,
		},
		{
			name: "sentinel mapping",
			call: Call{Identifier: "alpha", Action: "notfound", Scope: scope},
			code: ErrorCodeNotFound,
		},
		{
			name: "panic recovered",
			call: Call{Identifier: "alpha", Action: "panic", Scope: scope},
			code: ErrorCodeInternal,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := registry.Execute(context.Background(), tc.call)
			if err == nil {
				t.Fatalf("expected error, got result %#v", result)
			}
			if result.Success {
				t.Fatalf("failed execution marked success: %#v", result)
			}
			var toolErr *Error
			if !errors.As(err, &toolErr) {
				t.Fatalf("error is not *Error: %T %v", err, err)
			}
			if toolErr.Code != tc.code {
				t.Fatalf("error code = %q, want %q (%v)", toolErr.Code, tc.code, err)
			}
			if strings.Contains(toolErr.Message, "super-secret") {
				t.Fatalf("internal error leaked cause: %q", toolErr.Message)
			}
		})
	}

	// Intervention metadata is exposed on the error.
	_, err = registry.Execute(context.Background(), Call{
		Identifier: "alpha",
		Action:     "danger",
		Scope:      scope,
	})
	var interventionErr *Error
	if !errors.As(err, &interventionErr) || interventionErr.Intervention == nil {
		t.Fatalf("intervention metadata missing: %#v", err)
	}
	if interventionErr.Intervention.Mode != InterventionRequired ||
		interventionErr.Intervention.Type != "approval" {
		t.Fatalf("intervention metadata = %#v", interventionErr.Intervention)
	}

	// Approved calls bypass the intervention gate, and wildcard permissions work.
	result, err := registry.Execute(context.Background(), Call{
		Identifier: "alpha",
		Action:     "danger",
		Scope:      Scope{UserID: "u", Permissions: []string{"test:*"}},
		Approved:   true,
	})
	if err != nil || !result.Success {
		t.Fatalf("approved danger call result=%#v err=%v", result, err)
	}
}

func TestScopeHasPermission(t *testing.T) {
	cases := []struct {
		permissions []string
		want        bool
	}{
		{[]string{"memory:read"}, true},
		{[]string{"memory:*"}, true},
		{[]string{"*"}, true},
		{[]string{" memory:read "}, true},
		{[]string{"memory:write"}, false},
		{[]string{"memory"}, false},
		{nil, false},
	}
	for _, tc := range cases {
		scope := Scope{Permissions: tc.permissions}
		if got := scope.HasPermission("memory:read"); got != tc.want {
			t.Fatalf("HasPermission(%#v) = %v, want %v", tc.permissions, got, tc.want)
		}
	}
}
