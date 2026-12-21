package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeA2UIPort struct {
	scope         Scope
	lastAction    string
	renderInput   A2UIRenderInput
	docsInput     A2UICardDocsInput
	liveInput     A2UILiveSurfaceInput
	repairInput   A2UIRepairLiveSurfaceInput
	renderOutcome A2UIRenderOutcome
	docsContent   string
	liveOutcome   A2UILiveSurfaceOutcome
	repairOutcome A2UILiveSurfaceOutcome
	err           error
}

func (f *fakeA2UIPort) record(action string, scope Scope) error {
	f.lastAction = action
	f.scope = scope
	return f.err
}

func (f *fakeA2UIPort) RenderUI(_ context.Context, scope Scope, input A2UIRenderInput) (A2UIRenderOutcome, error) {
	f.renderInput = input
	if err := f.record("renderUI", scope); err != nil {
		return A2UIRenderOutcome{}, err
	}
	return f.renderOutcome, nil
}

func (f *fakeA2UIPort) ReadCardDocs(_ context.Context, scope Scope, input A2UICardDocsInput) (string, error) {
	f.docsInput = input
	if err := f.record("readCardDocs", scope); err != nil {
		return "", err
	}
	return f.docsContent, nil
}

func (f *fakeA2UIPort) CreateLiveSurface(_ context.Context, scope Scope, input A2UILiveSurfaceInput) (A2UILiveSurfaceOutcome, error) {
	f.liveInput = input
	if err := f.record("createLiveSurface", scope); err != nil {
		return A2UILiveSurfaceOutcome{}, err
	}
	return f.liveOutcome, nil
}

func (f *fakeA2UIPort) RepairLiveSurfaceScript(_ context.Context, scope Scope, input A2UIRepairLiveSurfaceInput) (A2UILiveSurfaceOutcome, error) {
	f.repairInput = input
	if err := f.record("repairLiveSurfaceScript", scope); err != nil {
		return A2UILiveSurfaceOutcome{}, err
	}
	return f.repairOutcome, nil
}

func a2uiScope(permissions ...string) Scope {
	if len(permissions) == 0 {
		permissions = []string{PermissionA2UIRead, PermissionA2UIWrite}
	}
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		MessageID:   "msg-1",
		OperationID: "op-1",
		Permissions: permissions,
	}
}

func newA2UIPort() *fakeA2UIPort {
	return &fakeA2UIPort{
		renderOutcome: A2UIRenderOutcome{
			OK:      true,
			Content: "Card drawn and shown to the user: Offsite plan.",
			Surface: map[string]any{"surfaceId": "plan", "title": "Offsite plan"},
		},
		docsContent: "Chart schema",
		liveOutcome: A2UILiveSurfaceOutcome{
			OK:    true,
			RunID: "lsr_1",
			Surface: A2UILiveSurface{
				ID:           "ls_1",
				Title:        "Weekly PRs",
				Fallback:     "Weekly PRs: 12",
				Operations:   []map[string]any{{"createSurface": map[string]any{"surfaceId": "ls_1"}}},
				LatestData:   map[string]any{"count": "12"},
				Presentation: "full",
			},
		},
		repairOutcome: A2UILiveSurfaceOutcome{
			OK:      true,
			RunID:   "lsr_2",
			Surface: A2UILiveSurface{ID: "ls_1", Title: "Weekly PRs"},
		},
	}
}

func newA2UIRegistry(t *testing.T, port *fakeA2UIPort) *Registry {
	t.Helper()
	tool, err := NewA2UITool(port)
	if err != nil {
		t.Fatalf("NewA2UITool: %v", err)
	}
	return newToolRegistry(t, tool)
}

func validA2UISandbox() map[string]any {
	return map[string]any{
		"allowedNetworkDomains": []any{"api.github.com"},
		"command":               []any{"node", "fetch.mjs"},
		"credentialKeys":        []any{"GITHUB_TOKEN"},
		"entryFile":             "fetch.mjs",
		"files":                 map[string]any{"fetch.mjs": "console.log('{}')"},
		"timeoutMs":             30000,
	}
}

func validA2UILiveArgs() map[string]any {
	return map[string]any{
		"title":        "Weekly PRs",
		"operations":   []any{map[string]any{"createSurface": map[string]any{"surfaceId": "ls_1"}}},
		"outputSchema": map[string]any{"type": "object"},
		"presentation": "full",
		"sandbox":      validA2UISandbox(),
	}
}

func TestA2UIRenderUIAndReadDocs(t *testing.T) {
	port := newA2UIPort()
	registry := newA2UIRegistry(t, port)

	result := executeOK(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "renderUI",
		Arguments: mustArgs(t, map[string]any{
			"operations": []any{map[string]any{"updateComponents": map[string]any{"surfaceId": "plan"}}},
		}),
		Scope: a2uiScope(),
	})
	if len(port.renderInput.Operations) != 1 || port.renderInput.Operations[0]["updateComponents"] == nil {
		t.Fatalf("render input = %#v", port.renderInput)
	}
	if port.scope.MessageID != "msg-1" || port.scope.OperationID != "op-1" || port.scope.TopicID != "topic-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if !strings.Contains(result.Content, "Card drawn") {
		t.Fatalf("content = %q", result.Content)
	}
	output := outputMap(t, result)
	surface, ok := output["surface"].(map[string]any)
	if !ok || surface["surfaceId"] != "plan" {
		t.Fatalf("output = %#v", output)
	}

	docs := executeOK(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "readCardDocs",
		Arguments:  mustArgs(t, map[string]any{"components": []any{"Chart", "Table"}}),
		Scope:      a2uiScope(PermissionA2UIRead),
	})
	if docs.Content != "Chart schema" || len(port.docsInput.Components) != 2 {
		t.Fatalf("docs = %#v, input = %#v", docs, port.docsInput)
	}
}

func TestA2UIRenderValidationFailureAndDocsGuidance(t *testing.T) {
	port := newA2UIPort()
	port.renderOutcome = A2UIRenderOutcome{
		OK:     false,
		Errors: []string{`Unknown component "Map"`},
	}
	registry := newA2UIRegistry(t, port)
	toolErr := executeErr(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "renderUI",
		Arguments:  mustArgs(t, map[string]any{"operations": []any{map[string]any{}}}),
		Scope:      a2uiScope(),
	})
	if toolErr.Code != ErrorCodeInvalidArguments ||
		!strings.Contains(toolErr.Message, `Unknown component "Map"`) {
		t.Fatalf("render error = %#v", toolErr)
	}

	tool, err := NewA2UITool(port)
	if err != nil {
		t.Fatalf("NewA2UITool: %v", err)
	}
	output, err := tool.Execute(context.Background(), Invocation{
		Action:    "readCardDocs",
		Arguments: map[string]any{"components": []any{}},
		Scope:     a2uiScope(),
	})
	if err != nil {
		t.Fatalf("direct readCardDocs: %v", err)
	}
	if !strings.Contains(output.Content, "Name the components or functions") {
		t.Fatalf("empty docs content = %q", output.Content)
	}
}

func TestA2UICreateAndRepairLiveSurface(t *testing.T) {
	port := newA2UIPort()
	registry := newA2UIRegistry(t, port)

	result := executeOK(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "createLiveSurface",
		Arguments:  mustArgs(t, validA2UILiveArgs()),
		Scope:      a2uiScope(),
	})
	input := port.liveInput
	if input.Title != "Weekly PRs" || input.Presentation != "full" ||
		input.Sandbox.EntryFile != "fetch.mjs" ||
		len(input.Sandbox.Command) != 2 ||
		input.Sandbox.Files["fetch.mjs"] != "console.log('{}')" ||
		input.Sandbox.TimeoutMs == nil || *input.Sandbox.TimeoutMs != 30000 {
		t.Fatalf("live input = %#v", input)
	}
	if !strings.Contains(result.Content, `Live report "Weekly PRs" created (surfaceId: ls_1, runId: lsr_1). Weekly PRs: 12`) {
		t.Fatalf("content = %q", result.Content)
	}
	output := outputMap(t, result)
	if output["liveSurfaceId"] != "ls_1" {
		t.Fatalf("output = %#v", output)
	}
	record, ok := output["surface"].(map[string]any)
	if !ok || record["catalogId"] != A2UICatalogID || record["version"] != A2UIVersion ||
		record["presentation"] != "full" || record["fallback"] != "Weekly PRs: 12" {
		t.Fatalf("surface record = %#v", record)
	}
	operations, ok := record["operations"].([]map[string]any)
	if !ok || len(operations) != 2 {
		t.Fatalf("operations = %#v", record["operations"])
	}
	update, ok := operations[1]["updateDataModel"].(map[string]any)
	if !ok || update["path"] != "/" || update["surfaceId"] != "ls_1" {
		t.Fatalf("data model update = %#v", operations[1])
	}

	repaired := executeOK(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "repairLiveSurfaceScript",
		Arguments: mustArgs(t, map[string]any{
			"surfaceId": "ls_1",
			"sandbox":   validA2UISandbox(),
		}),
		Scope: a2uiScope(),
	})
	if port.repairInput.SurfaceID != "ls_1" || !strings.Contains(repaired.Content, "lsr_2") {
		t.Fatalf("repair input = %#v, content = %q", port.repairInput, repaired.Content)
	}
	repairedState := outputMap(t, repaired)
	if repairedState["liveSurfaceId"] != "ls_1" || repairedState["runId"] != "lsr_2" {
		t.Fatalf("repair output = %#v", repairedState)
	}
}

func TestA2UILiveSurfaceFailureAndSanitization(t *testing.T) {
	port := newA2UIPort()
	port.liveOutcome = A2UILiveSurfaceOutcome{
		OK: false,
		Failure: &A2UILiveSurfaceFailure{
			Code:    "SCHEMA_INVALID",
			Message: "mismatch",
			Details: []string{"count must be a number"},
			Stderr:  "TypeError: bad field",
		},
	}
	registry := newA2UIRegistry(t, port)
	toolErr := executeErr(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "createLiveSurface",
		Arguments:  mustArgs(t, validA2UILiveArgs()),
		Scope:      a2uiScope(),
	})
	if toolErr.Code != ErrorCodeFailedPrecondition ||
		!strings.Contains(toolErr.Message, "SCHEMA_INVALID") ||
		!strings.Contains(toolErr.Message, "count must be a number") ||
		!strings.Contains(toolErr.Message, "TypeError: bad field") {
		t.Fatalf("live failure = %#v", toolErr)
	}

	port.liveOutcome = A2UILiveSurfaceOutcome{}
	port.err = errors.New("sandbox RPC dial tcp 10.0.0.9:50051")
	toolErr = executeErr(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "createLiveSurface",
		Arguments:  mustArgs(t, validA2UILiveArgs()),
		Scope:      a2uiScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("sanitized error = %#v", toolErr)
	}

	port.err = nil
	port.repairOutcome = A2UILiveSurfaceOutcome{
		OK:      false,
		Failure: &A2UILiveSurfaceFailure{Code: "SCHEMA_INVALID", Message: "bad script"},
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "repairLiveSurfaceScript",
		Arguments: mustArgs(t, map[string]any{
			"surfaceId": "ls_1", "sandbox": validA2UISandbox(),
		}),
		Scope: a2uiScope(),
	})
	if toolErr.Code != ErrorCodeFailedPrecondition ||
		!strings.Contains(toolErr.Message, "Script repair dry-run failed (SCHEMA_INVALID): bad script") {
		t.Fatalf("repair failure = %#v", toolErr)
	}
}

func TestA2UIValidationPermissionsAndAuth(t *testing.T) {
	port := newA2UIPort()
	registry := newA2UIRegistry(t, port)

	invalidCalls := []Call{
		{Action: "renderUI", Arguments: mustArgs(t, map[string]any{}), Scope: a2uiScope()},
		{Action: "renderUI", Arguments: mustArgs(t, map[string]any{"operations": "bad"}), Scope: a2uiScope()},
		{Action: "readCardDocs", Arguments: mustArgs(t, map[string]any{"components": []any{}}), Scope: a2uiScope()},
		{Action: "readCardDocs", Arguments: mustArgs(t, map[string]any{"components": []any{"a", "b", "c", "d", "e", "f", "g", "h", "i"}}), Scope: a2uiScope()},
		{Action: "createLiveSurface", Arguments: mustArgs(t, map[string]any{
			"operations": []any{}, "outputSchema": map[string]any{}, "sandbox": validA2UISandbox(),
		}), Scope: a2uiScope()},
		{Action: "createLiveSurface", Arguments: mustArgs(t, map[string]any{
			"title": "x", "operations": []any{}, "outputSchema": map[string]any{},
			"sandbox": map[string]any{"entryFile": "a", "files": map[string]any{}, "command": []any{}},
		}), Scope: a2uiScope()},
		{Action: "createLiveSurface", Arguments: mustArgs(t, map[string]any{
			"title": "x", "operations": []any{}, "outputSchema": map[string]any{}, "presentation": "wide",
			"sandbox": validA2UISandbox(),
		}), Scope: a2uiScope()},
		{Action: "repairLiveSurfaceScript", Arguments: mustArgs(t, map[string]any{"sandbox": validA2UISandbox()}), Scope: a2uiScope()},
	}
	for index, call := range invalidCalls {
		call.Identifier = A2UIIdentifier
		toolErr := executeErr(t, registry, call)
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("invalid call %d: code = %q (%s)", index, toolErr.Code, toolErr.Message)
		}
	}

	toolErr := executeErr(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "renderUI",
		Arguments:  mustArgs(t, map[string]any{"operations": []any{}}),
		Scope:      Scope{UserID: "user-1"},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("render write permission = %q", toolErr.Code)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "readCardDocs",
		Arguments:  mustArgs(t, map[string]any{"components": []any{"Chart"}}),
		Scope:      a2uiScope(PermissionA2UIWrite),
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("docs read permission = %q", toolErr.Code)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: A2UIIdentifier,
		Action:     "renderUI",
		Arguments:  mustArgs(t, map[string]any{"operations": []any{}}),
		Scope:      Scope{Permissions: []string{PermissionA2UIWrite}},
	})
	if toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %q", toolErr.Code)
	}
}

func TestA2UIManifest(t *testing.T) {
	tool, err := NewA2UITool(newA2UIPort())
	if err != nil {
		t.Fatalf("NewA2UITool: %v", err)
	}
	manifest := tool.Manifest()
	if manifest.Identifier != A2UIIdentifier || !manifest.RequiresActor || manifest.Type != "builtin" {
		t.Fatalf("manifest = %#v", manifest)
	}
	if len(manifest.Actions) != 4 {
		t.Fatalf("actions = %d, want 4", len(manifest.Actions))
	}
	for _, name := range []string{"renderUI", "readCardDocs", "createLiveSurface", "repairLiveSurfaceScript"} {
		if _, ok := manifest.Action(name); !ok {
			t.Fatalf("missing action %s", name)
		}
	}
	if _, err := json.Marshal(manifest); err != nil {
		t.Fatalf("manifest not serializable: %v", err)
	}
}
