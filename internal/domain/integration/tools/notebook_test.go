package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeNotebookPort struct {
	scope   Scope
	created NotebookCreateInput
	updated NotebookUpdateInput
	docs    map[string]NotebookDocument
	err     error
	calls   int
}

func newFakeNotebookPort() *fakeNotebookPort {
	return &fakeNotebookPort{docs: map[string]NotebookDocument{}}
}

func (f *fakeNotebookPort) CreateDocument(ctx context.Context, scope Scope, input NotebookCreateInput) (NotebookDocument, error) {
	f.calls++
	f.scope = scope
	f.created = input
	if f.err != nil {
		return NotebookDocument{}, f.err
	}
	doc := NotebookDocument{
		ID:          "doc-1",
		Title:       input.Title,
		Description: input.Description,
		Content:     input.Content,
		Type:        input.Type,
		SourceType:  "ai",
		WordCount:   input.WordCount,
		CreatedAt:   "2026-12-21T00:00:00Z",
		UpdatedAt:   "2026-12-21T00:00:00Z",
	}
	f.docs[doc.ID] = doc
	return doc, nil
}

func (f *fakeNotebookPort) UpdateDocument(ctx context.Context, scope Scope, input NotebookUpdateInput) (NotebookDocument, error) {
	f.calls++
	f.scope = scope
	f.updated = input
	if f.err != nil {
		return NotebookDocument{}, f.err
	}
	doc, ok := f.docs[input.ID]
	if !ok {
		return NotebookDocument{}, ErrNotFound
	}
	if input.Title != nil {
		doc.Title = *input.Title
	}
	if input.Content != nil {
		doc.Content = *input.Content
	}
	f.docs[doc.ID] = doc
	return doc, nil
}

func (f *fakeNotebookPort) GetDocument(ctx context.Context, scope Scope, id string) (NotebookDocument, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return NotebookDocument{}, f.err
	}
	doc, ok := f.docs[id]
	if !ok {
		return NotebookDocument{}, ErrNotFound
	}
	return doc, nil
}

func (f *fakeNotebookPort) DeleteDocument(ctx context.Context, scope Scope, id string) error {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return f.err
	}
	if _, ok := f.docs[id]; !ok {
		return ErrNotFound
	}
	delete(f.docs, id)
	return nil
}

func notebookScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		TaskID:      "task-1",
		Permissions: []string{PermissionNotebookRead, PermissionNotebookWrite},
	}
}

func TestNotebookToolActionsAndScope(t *testing.T) {
	port := newFakeNotebookPort()
	tool, err := NewNotebookTool(port)
	if err != nil {
		t.Fatalf("NewNotebookTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	scope := notebookScope()

	created := executeOK(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "createDocument",
		Arguments: mustArgs(t, map[string]any{
			"title":       "Report",
			"description": "A summary",
			"content":     "hello world\nsecond line",
		}),
		Scope: scope,
	})
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" ||
		port.scope.AgentID != "agent-1" || port.scope.TopicID != "topic-1" ||
		port.scope.TaskID != "task-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if port.created.Type != "markdown" || port.created.WordCount != 4 || port.created.LineCount != 2 ||
		port.created.TopicID != "topic-1" || port.created.TaskID != "task-1" {
		t.Fatalf("create input = %#v", port.created)
	}
	if !strings.Contains(created.Content, `Created document: "Report"`) {
		t.Fatalf("create content = %q", created.Content)
	}
	docMap := outputMap(t, created)["document"].(map[string]any)
	if docMap["id"] != "doc-1" || docMap["wordCount"] != 4 {
		t.Fatalf("create output = %#v", docMap)
	}

	got := executeOK(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "getDocument",
		Arguments:  mustArgs(t, map[string]any{"id": "doc-1"}),
		Scope:      scope,
	})
	if !strings.Contains(got.Content, "hello world") {
		t.Fatalf("get content = %q", got.Content)
	}

	updated := executeOK(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "updateDocument",
		Arguments: mustArgs(t, map[string]any{
			"id":      "doc-1",
			"title":   "Updated",
			"content": "more",
			"append":  true,
		}),
		Scope: scope,
	})
	if port.updated.Title == nil || *port.updated.Title != "Updated" ||
		port.updated.Content == nil || *port.updated.Content != "hello world\nsecond line\n\nmore" {
		t.Fatalf("update input = %#v", port.updated)
	}
	if !strings.Contains(updated.Content, `Appended to document: "Updated"`) {
		t.Fatalf("update content = %q", updated.Content)
	}

	deleted := executeOK(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "deleteDocument",
		Arguments:  mustArgs(t, map[string]any{"id": "doc-1"}),
		Scope:      scope,
	})
	if outputMap(t, deleted)["deletedId"] != "doc-1" {
		t.Fatalf("delete output = %#v", deleted.Output)
	}
}

func TestNotebookToolErrorsAndPermissions(t *testing.T) {
	port := newFakeNotebookPort()
	tool, _ := NewNotebookTool(port)
	registry := newToolRegistry(t, tool)

	// Missing topic context is a failed precondition and never reaches the port.
	toolErr := executeErr(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "createDocument",
		Arguments:  mustArgs(t, map[string]any{"title": "t", "description": "d", "content": "c"}),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionNotebookWrite}},
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing topic code = %q", toolErr.Code)
	}
	if port.calls != 0 {
		t.Fatalf("port called without topic: %d", port.calls)
	}

	// Permission denied for read action without read permission.
	toolErr = executeErr(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "getDocument",
		Arguments:  mustArgs(t, map[string]any{"id": "doc-1"}),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionNotebookWrite}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	// Invalid arguments are rejected by schema before the port.
	toolErr = executeErr(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "createDocument",
		Arguments:  mustArgs(t, map[string]any{"title": "t"}),
		Scope:      notebookScope(),
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("invalid args code = %q", toolErr.Code)
	}

	// Not found is classified.
	toolErr = executeErr(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "getDocument",
		Arguments:  mustArgs(t, map[string]any{"id": "missing"}),
		Scope:      notebookScope(),
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("not found code = %q", toolErr.Code)
	}

	// Raw port error is sanitized.
	port.err = errors.New("database exploded secret=xyz")
	toolErr = executeErr(t, registry, Call{
		Identifier: NotebookIdentifier,
		Action:     "getDocument",
		Arguments:  mustArgs(t, map[string]any{"id": "doc-1"}),
		Scope:      notebookScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
	if strings.Contains(toolErr.Message, "secret") {
		t.Fatalf("error leaked cause: %q", toolErr.Message)
	}
}
