package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeUserInteractionPort struct {
	scope   Scope
	states  map[string]InteractionState
	counter int
	err     error
	calls   int
}

func newFakeUserInteractionPort() *fakeUserInteractionPort {
	return &fakeUserInteractionPort{states: map[string]InteractionState{}}
}

func (f *fakeUserInteractionPort) AskUserQuestion(ctx context.Context, scope Scope, payload InteractionQuestionPayload) (InteractionState, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return InteractionState{}, f.err
	}
	f.counter++
	id := "ask_1"
	state := InteractionState{
		RequestID: id,
		Status:    "pending",
		Question:  &payload,
	}
	f.states[id] = state
	return state, nil
}

func (f *fakeUserInteractionPort) SubmitUserResponse(ctx context.Context, scope Scope, requestID string, response map[string]any) (InteractionState, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return InteractionState{}, f.err
	}
	state, ok := f.states[requestID]
	if !ok {
		return InteractionState{}, ErrNotFound
	}
	if state.Status != "pending" {
		return InteractionState{}, ErrFailedPrecondition
	}
	state.Status = "submitted"
	state.Response = response
	f.states[requestID] = state
	return state, nil
}

func (f *fakeUserInteractionPort) SkipUserResponse(ctx context.Context, scope Scope, requestID, reason string) (InteractionState, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return InteractionState{}, f.err
	}
	state, ok := f.states[requestID]
	if !ok {
		return InteractionState{}, ErrNotFound
	}
	if state.Status != "pending" {
		return InteractionState{}, ErrFailedPrecondition
	}
	state.Status = "skipped"
	state.SkipReason = reason
	f.states[requestID] = state
	return state, nil
}

func (f *fakeUserInteractionPort) CancelUserResponse(ctx context.Context, scope Scope, requestID string) (InteractionState, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return InteractionState{}, f.err
	}
	state, ok := f.states[requestID]
	if !ok {
		return InteractionState{}, ErrNotFound
	}
	if state.Status != "pending" {
		return InteractionState{}, ErrFailedPrecondition
	}
	state.Status = "cancelled"
	f.states[requestID] = state
	return state, nil
}

func (f *fakeUserInteractionPort) GetInteractionState(ctx context.Context, scope Scope, requestID string) (InteractionState, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return InteractionState{}, f.err
	}
	state, ok := f.states[requestID]
	if !ok {
		return InteractionState{}, ErrNotFound
	}
	return state, nil
}

func interactionScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		Permissions: []string{
			PermissionUserInteractionAsk, PermissionUserInteractionRespond, PermissionUserInteractionRead,
		},
	}
}

func validInteractionArgs() map[string]any {
	return map[string]any{
		"questions": []any{
			map[string]any{
				"header":   "Scope",
				"question": "Which scope?",
				"options": []any{
					map[string]any{"label": "This file", "description": "Only the current file"},
					map[string]any{"label": "Whole project", "description": "The entire project"},
				},
			},
		},
	}
}

func TestUserInteractionToolLifecycle(t *testing.T) {
	port := newFakeUserInteractionPort()
	tool, err := NewUserInteractionTool(port)
	if err != nil {
		t.Fatalf("NewUserInteractionTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	scope := interactionScope()
	call := Call{
		Identifier: UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments:  mustArgs(t, validInteractionArgs()),
		Scope:      scope,
	}

	// The question pauses for human intervention and is never auto-confirmed.
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired || toolErr.Intervention == nil ||
		toolErr.Intervention.Mode != InterventionAlways ||
		toolErr.Intervention.Type != InterventionTypeUserInteractionAsk {
		t.Fatalf("unapproved ask = %#v", toolErr)
	}
	if port.calls != 0 {
		t.Fatal("ask port called without approval")
	}

	call.Approved = true
	asked := executeOK(t, registry, call)
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" ||
		port.scope.AgentID != "agent-1" || port.scope.TopicID != "topic-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	state := outputMap(t, asked)
	if state["requestId"] != "ask_1" || state["status"] != "pending" {
		t.Fatalf("ask state = %#v", state)
	}
	if _, hasResponse := state["response"]; hasResponse {
		t.Fatalf("ask auto-confirmed response: %#v", state)
	}

	// Inspect pending state.
	got := executeOK(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustArgs(t, map[string]any{"requestId": "ask_1"}),
		Scope:      scope,
	})
	if !strings.Contains(got.Content, "Interaction ask_1 is pending.") {
		t.Fatalf("get content = %q", got.Content)
	}

	// Submit response.
	submitted := executeOK(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "submitUserResponse",
		Arguments: mustArgs(t, map[string]any{
			"requestId": "ask_1",
			"response":  map[string]any{"Which scope?": "This file"},
		}),
		Scope: scope,
	})
	state = outputMap(t, submitted)
	if state["status"] != "submitted" || state["response"].(map[string]any)["Which scope?"] != "This file" {
		t.Fatalf("submit state = %#v", state)
	}

	// Non-pending interaction cannot be submitted again.
	toolErr = executeErr(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "submitUserResponse",
		Arguments: mustArgs(t, map[string]any{
			"requestId": "ask_1",
			"response":  map[string]any{"late": true},
		}),
		Scope: scope,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("non-pending submit code = %q", toolErr.Code)
	}

	// Skip and cancel paths on fresh requests.
	for _, action := range []string{"skipUserResponse", "cancelUserResponse"} {
		port.counter++
		id := "ask_" + string(rune('0'+port.counter))
		port.states[id] = InteractionState{
			RequestID: id, Status: "pending",
			Question: &InteractionQuestionPayload{Questions: []InteractionQuestion{{
				Header: "H", Question: "Q",
				Options: []InteractionOption{{Label: "A", Description: "a"}, {Label: "B", Description: "b"}},
			}}},
		}
		args := map[string]any{"requestId": id}
		if action == "skipUserResponse" {
			args["reason"] = "Not relevant"
		}
		result := executeOK(t, registry, Call{
			Identifier: UserInteractionIdentifier,
			Action:     action,
			Arguments:  mustArgs(t, args),
			Scope:      scope,
		})
		state := outputMap(t, result)
		if action == "skipUserResponse" {
			if state["status"] != "skipped" || state["skipReason"] != "Not relevant" {
				t.Fatalf("skip state = %#v", state)
			}
		} else if state["status"] != "cancelled" {
			t.Fatalf("cancel state = %#v", state)
		}
	}
}

func TestUserInteractionToolValidationPermissionsAndRedaction(t *testing.T) {
	port := newFakeUserInteractionPort()
	tool, _ := NewUserInteractionTool(port)
	registry := newToolRegistry(t, tool)
	scope := interactionScope()

	// Permission denied.
	toolErr := executeErr(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments:  mustArgs(t, validInteractionArgs()),
		Scope:      Scope{UserID: "user-1"},
		Approved:   true,
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	// Fewer than 2 options rejected by schema.
	bad := validInteractionArgs()
	bad["questions"].([]any)[0].(map[string]any)["options"] = []any{
		map[string]any{"label": "Only", "description": "one"},
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments:  mustArgs(t, bad),
		Scope:      scope,
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("few options code = %q", toolErr.Code)
	}

	// More than 4 questions rejected.
	tooMany := map[string]any{"questions": []any{}}
	for i := 0; i < 5; i++ {
		tooMany["questions"] = append(tooMany["questions"].([]any), validInteractionArgs()["questions"].([]any)[0])
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments:  mustArgs(t, tooMany),
		Scope:      scope,
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("too many questions code = %q", toolErr.Code)
	}

	// Unknown request maps to not_found.
	toolErr = executeErr(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustArgs(t, map[string]any{"requestId": "missing"}),
		Scope:      scope,
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("missing request code = %q", toolErr.Code)
	}

	// Identity in tool args cannot override scope: extra fields are ignored and
	// the port receives only the verified Scope.
	port.counter = 0
	spoof := validInteractionArgs()
	spoof["userId"] = "victim"
	spoof["workspaceId"] = "other-ws"
	_, err := registry.Execute(context.Background(), Call{
		Identifier: UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments:  mustArgs(t, spoof),
		Scope:      scope,
		Approved:   true,
	})
	if err != nil {
		t.Fatalf("spoofed extra args failed: %v", err)
	}
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" {
		t.Fatalf("scope overridden by args: %#v", port.scope)
	}

	// Raw port error sanitized.
	port.err = errors.New("interaction store secret leaked")
	toolErr = executeErr(t, registry, Call{
		Identifier: UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustArgs(t, map[string]any{"requestId": "ask_1"}),
		Scope:      scope,
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
}
