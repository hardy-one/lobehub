package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakePageAgentPort struct {
	scope  Scope
	input  PageAgentInitInput
	result PageAgentInitResult
	err    error
	calls  int
}

func (f *fakePageAgentPort) InitPage(ctx context.Context, scope Scope, input PageAgentInitInput) (PageAgentInitResult, error) {
	f.calls++
	f.scope = scope
	f.input = input
	if f.err != nil {
		return PageAgentInitResult{}, f.err
	}
	return f.result, nil
}

func pageAgentScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		DocumentID:  "doc-9",
		Permissions: []string{PermissionPageAgentWrite},
	}
}

func TestPageAgentToolInitPage(t *testing.T) {
	port := &fakePageAgentPort{result: PageAgentInitResult{
		Content:   "Page replaced with 2 blocks.",
		Changed:   true,
		NodeCount: 2,
		RootID:    "root",
	}}
	tool, err := NewPageAgentTool(port)
	if err != nil {
		t.Fatalf("NewPageAgentTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	result := executeOK(t, registry, Call{
		Identifier: PageAgentIdentifier,
		Action:     "initPage",
		Arguments:  mustArgs(t, map[string]any{"markdown": "# Title\n\nBody"}),
		Scope:      pageAgentScope(),
	})
	if port.calls != 1 || port.scope.DocumentID != "doc-9" || port.scope.UserID != "user-1" ||
		port.input.Markdown != "# Title\n\nBody" {
		t.Fatalf("port input/scope = %#v / %#v", port.input, port.scope)
	}
	if !strings.Contains(result.Content, "2 blocks") {
		t.Fatalf("content = %q", result.Content)
	}
	output := outputMap(t, result)
	if output["documentId"] != "doc-9" || output["changed"] != true ||
		output["nodeCount"] != 2 || output["rootId"] != "root" {
		t.Fatalf("output = %#v", output)
	}
}

func TestPageAgentToolErrorsAndPermissions(t *testing.T) {
	port := &fakePageAgentPort{}
	tool, _ := NewPageAgentTool(port)
	registry := newToolRegistry(t, tool)

	// Missing document context never reaches the port.
	toolErr := executeErr(t, registry, Call{
		Identifier: PageAgentIdentifier,
		Action:     "initPage",
		Arguments:  mustArgs(t, map[string]any{"markdown": "# Hi"}),
		Scope:      Scope{UserID: "user-1", Permissions: []string{PermissionPageAgentWrite}},
	})
	if toolErr.Code != ErrorCodeFailedPrecondition || port.calls != 0 {
		t.Fatalf("missing document = %#v calls=%d", toolErr, port.calls)
	}

	// Permission denied.
	toolErr = executeErr(t, registry, Call{
		Identifier: PageAgentIdentifier,
		Action:     "initPage",
		Arguments:  mustArgs(t, map[string]any{"markdown": "# Hi"}),
		Scope:      Scope{UserID: "user-1", DocumentID: "doc-9"},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	// Missing markdown fails schema validation.
	toolErr = executeErr(t, registry, Call{
		Identifier: PageAgentIdentifier,
		Action:     "initPage",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      pageAgentScope(),
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("invalid args code = %q", toolErr.Code)
	}

	// Raw port errors are sanitized.
	port.err = errors.New("editor session leaked secret")
	toolErr = executeErr(t, registry, Call{
		Identifier: PageAgentIdentifier,
		Action:     "initPage",
		Arguments:  mustArgs(t, map[string]any{"markdown": "# Hi"}),
		Scope:      pageAgentScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
}
