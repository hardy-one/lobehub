package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeAgentDocumentsPort struct {
	AgentDocumentsPort
	scope    Scope
	createIn AgentDocumentCreateInput
	listIn   AgentDocumentListInput
	document AgentDocumentRecord
	deleted  bool
	err      error
}

func (f *fakeAgentDocumentsPort) CreateDocument(_ context.Context, scope Scope, input AgentDocumentCreateInput) (AgentDocumentRecord, error) {
	f.scope, f.createIn = scope, input
	return AgentDocumentRecord{ID: "adoc-1", DocumentID: "doc-1", Title: input.Title}, f.err
}

func (f *fakeAgentDocumentsPort) ListDocuments(_ context.Context, scope Scope, input AgentDocumentListInput) ([]AgentDocumentRecord, error) {
	f.scope, f.listIn = scope, input
	return []AgentDocumentRecord{{ID: "adoc-1", Title: "Notes"}}, f.err
}

func (f *fakeAgentDocumentsPort) ReadDocument(_ context.Context, scope Scope, _ string) (AgentDocumentRecord, error) {
	f.scope = scope
	return f.document, f.err
}

func (f *fakeAgentDocumentsPort) RemoveDocument(_ context.Context, scope Scope, _ string, _ bool) (bool, error) {
	f.scope = scope
	return f.deleted, f.err
}

func TestAgentDocumentsToolManifestAndExecution(t *testing.T) {
	port := &fakeAgentDocumentsPort{
		document: AgentDocumentRecord{
			ID: "adoc-1", Title: "Notes", Content: "line1\nline2", LiteXML: "<doc id=\"adoc-1\"/>",
		},
		deleted: true,
	}
	tool, err := NewAgentDocumentsTool(port)
	if err != nil {
		t.Fatalf("NewAgentDocumentsTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 11 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", AgentID: "agent-1", TopicID: "topic-1",
		Permissions: []string{PermissionAgentDocumentsRead, PermissionAgentDocumentsWrite},
	}
	createCall := Call{
		Identifier: AgentDocumentsIdentifier, Action: "createDocument",
		Arguments: mustArgs(t, map[string]any{"title": "Run log", "content": "body", "scope": "currentTopic"}),
		Scope:     scope,
	}
	executeOK(t, registry, createCall)
	if port.scope.AgentID != "agent-1" || port.scope.TopicID != "topic-1" ||
		port.createIn.Scope != "currentTopic" || port.createIn.Title != "Run log" {
		t.Fatalf("create forwarded = %#v / %#v", port.scope, port.createIn)
	}

	listCall := Call{
		Identifier: AgentDocumentsIdentifier, Action: "listDocuments",
		Arguments: mustArgs(t, map[string]any{"limit": 500, "offset": -5}), Scope: scope,
	}
	executeOK(t, registry, listCall)
	if port.listIn.Limit != agentDocumentMaxListLimit || port.listIn.Offset != 0 {
		t.Fatalf("list clamping = %#v", port.listIn)
	}

	readCall := Call{
		Identifier: AgentDocumentsIdentifier, Action: "readDocument",
		Arguments: mustArgs(t, map[string]any{"id": "adoc-1", "format": "both"}), Scope: scope,
	}
	result := executeOK(t, registry, readCall)
	if !strings.Contains(result.Content, "line1") || !strings.Contains(result.Content, "adoc-1") {
		t.Fatalf("read content = %q", result.Content)
	}

	removeCall := Call{
		Identifier: AgentDocumentsIdentifier, Action: "removeDocument",
		Arguments: mustArgs(t, map[string]any{"id": "adoc-1"}), Scope: scope,
	}
	executeOK(t, registry, removeCall)
	port.deleted = false
	if errCode := executeErr(t, registry, removeCall).Code; errCode != ErrorCodeNotFound {
		t.Fatalf("remove false code = %q", errCode)
	}

	// currentTopic requires the topic in Scope, not an argument.
	noTopic := scope
	noTopic.TopicID = ""
	toolErr := executeErr(t, registry, Call{
		Identifier: AgentDocumentsIdentifier, Action: "createDocument",
		Arguments: mustArgs(t, map[string]any{"title": "x", "content": "y", "scope": "currentTopic"}),
		Scope:     noTopic,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing topic code = %q", toolErr.Code)
	}

	noAgent := scope
	noAgent.AgentID = ""
	toolErr = executeErr(t, registry, Call{
		Identifier: AgentDocumentsIdentifier, Action: "listDocuments",
		Arguments: mustArgs(t, map[string]any{}), Scope: noAgent,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing agent code = %q", toolErr.Code)
	}
	assertBatchPermissionDenied(t, registry, readCall)
	assertBatchUnknownAction(t, registry, AgentDocumentsIdentifier, scope)
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: AgentDocumentsIdentifier, Action: "createFolder",
		Arguments: mustArgs(t, map[string]any{"title": "bad/name"}), Scope: scope,
	})
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: AgentDocumentsIdentifier, Action: "modifyNodes",
		Arguments: mustArgs(t, map[string]any{"id": "adoc-1", "operations": []any{}}), Scope: scope,
	})

	port.err = ErrUnavailable
	if errCode := executeErr(t, registry, readCall).Code; errCode != ErrorCodeUnavailable {
		t.Fatalf("port unavailable code = %q", errCode)
	}
	port.err = errors.New("document sql secret")
	assertBatchInternalSanitized(t, registry, readCall)
}
