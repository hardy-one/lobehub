package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeWorkPort struct {
	WorkPort
	scope    Scope
	createIn WorkCreateInput
	updateIn WorkUpdateInput
	deleteID string
	summary  WorkSummary
	deleted  WorkDeleted
	err      error
}

func (f *fakeWorkPort) CreateWork(_ context.Context, scope Scope, input WorkCreateInput) (WorkSummary, error) {
	f.scope, f.createIn = scope, input
	return f.summary, f.err
}

func (f *fakeWorkPort) UpdateWork(_ context.Context, scope Scope, input WorkUpdateInput) (WorkSummary, error) {
	f.scope, f.updateIn = scope, input
	return f.summary, f.err
}

func (f *fakeWorkPort) DeleteWork(_ context.Context, scope Scope, workID string) (WorkDeleted, error) {
	f.scope, f.deleteID = scope, workID
	return f.deleted, f.err
}

func TestWorkToolManifestAndExecution(t *testing.T) {
	port := &fakeWorkPort{
		summary: WorkSummary{WorkID: "work_1", Title: "Launch", Type: "collection", ImageCount: 2},
		deleted: WorkDeleted{WorkID: "work_1", Title: "Launch"},
	}
	tool, err := NewWorkTool(port)
	if err != nil {
		t.Fatalf("NewWorkTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	manifest := tool.Manifest()
	if len(manifest.Actions) != 3 {
		t.Fatalf("actions = %d", len(manifest.Actions))
	}
	for _, action := range []string{"createWork", "updateWork", "deleteWork"} {
		if _, ok := manifest.Action(action); !ok {
			t.Fatalf("missing action %s", action)
		}
	}
	scope := Scope{UserID: "user-1", WorkspaceID: "ws-1", TopicID: "topic-1", OperationID: "op-1",
		Permissions: []string{PermissionWorkWrite}}
	call := Call{
		Identifier: WorkIdentifier,
		Action:     "createWork",
		Arguments: mustArgs(t, map[string]any{
			"type":  "collection",
			"title": "Launch",
			"items": []any{map[string]any{"image": "file_1"}, map[string]any{"image": "file_2", "caption": "Two"}},
		}),
		Scope: scope,
	}
	result := executeOK(t, registry, call)
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" || port.scope.OperationID != "op-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if port.createIn.Type != "collection" || port.createIn.Title != "Launch" || len(port.createIn.Items) != 2 ||
		port.createIn.Items[1].Caption != "Two" {
		t.Fatalf("create input = %#v", port.createIn)
	}
	output := outputMap(t, result)
	if output["work"].(WorkSummary).WorkID != "work_1" {
		t.Fatalf("output = %#v", output)
	}

	call.Action = "updateWork"
	call.Arguments = mustArgs(t, map[string]any{"workId": "work_1", "title": "Launch v2"})
	executeOK(t, registry, call)
	if port.updateIn.WorkID != "work_1" || port.updateIn.Title == nil || *port.updateIn.Title != "Launch v2" {
		t.Fatalf("update input = %#v", port.updateIn)
	}

	call.Action = "deleteWork"
	call.Arguments = mustArgs(t, map[string]any{"workId": "work_1"})
	executeOK(t, registry, call)
	if port.deleteID != "work_1" {
		t.Fatalf("delete id = %q", port.deleteID)
	}

	assertBatchPermissionDenied(t, registry, call)
	assertBatchUnknownAction(t, registry, WorkIdentifier, scope)

	invalid := []Call{
		{Identifier: WorkIdentifier, Action: "createWork", Arguments: mustArgs(t, map[string]any{"type": "collection", "title": "x"}), Scope: scope},
		{Identifier: WorkIdentifier, Action: "createWork", Arguments: mustArgs(t, map[string]any{"type": "link", "title": "x", "items": []any{map[string]any{"image": "a"}}}), Scope: scope},
		{Identifier: WorkIdentifier, Action: "updateWork", Arguments: mustArgs(t, map[string]any{"workId": "work_1"}), Scope: scope},
		{Identifier: WorkIdentifier, Action: "deleteWork", Arguments: mustArgs(t, map[string]any{}), Scope: scope},
	}
	for _, invalidCall := range invalid {
		assertBatchInvalidArguments(t, registry, invalidCall)
	}

	port.err = ErrNotFound
	toolErr := executeErr(t, registry, Call{
		Identifier: WorkIdentifier, Action: "deleteWork",
		Arguments: mustArgs(t, map[string]any{"workId": "missing"}), Scope: scope,
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("port not_found = %#v", toolErr)
	}
	port.err = errors.New("db secret payload")
	assertBatchInternalSanitized(t, registry, Call{
		Identifier: WorkIdentifier, Action: "deleteWork",
		Arguments: mustArgs(t, map[string]any{"workId": "work_1"}), Scope: scope,
	})
}
