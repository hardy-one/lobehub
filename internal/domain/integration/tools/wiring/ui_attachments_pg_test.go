package wiring_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

const filePrivateBob = "file_tools_bob_private"

func TestAttachmentsPortRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	addWorkspaceMember(t, wsOne, carolID, "viewer")
	seedWorkspace(t, wsTwo, daveID)
	seedAgent(t, agentOneID, aliceID, workspaceIDPtr(wsOne), "public")

	seedFile(t, fileWorkspaceID, "notes.md", aliceID, workspaceIDPtr(wsOne), "public")
	original := float64(120)
	seedParsedFileCache(
		t, "doc_attach_one", fileWorkspaceID, "notes.md",
		"line one\nline two\nline three", aliceID, workspaceIDPtr(wsOne), &original,
	)
	seedFile(t, filePersonalID, "personal.md", aliceID, nil, "public")
	seedParsedFileCache(
		t, "doc_attach_personal", filePersonalID, "personal.md",
		"personal attachment", aliceID, nil, nil,
	)
	seedFile(t, filePrivateBob, "bob.md", bobID, workspaceIDPtr(wsOne), "private")
	seedParsedFileCache(
		t, "doc_attach_bob", filePrivateBob, "bob.md",
		"bob private", bobID, workspaceIDPtr(wsOne), nil,
	)
	seedRestrictedKnowledgeBase(t, wsOne, kbRestrictedID, fileRestrictedID, aliceID)
	seedParsedFileCache(
		t, "doc_attach_restricted", fileRestrictedID, "restricted.md",
		"restricted content", aliceID, workspaceIDPtr(wsOne), nil,
	)

	registry := uiRegistry(t)
	readPerm := []string{tools.PermissionAttachmentsRead}
	alice := uiScope(aliceID, wsOne, agentOneID, "", readPerm...)
	bob := uiScope(bobID, wsOne, agentOneID, "", readPerm...)
	carol := uiScope(carolID, wsOne, agentOneID, "", readPerm...)
	dave := uiScope(daveID, wsOne, agentOneID, "", readPerm...)

	result := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileWorkspaceID, "limit": 2, "offset": 2}),
		Scope:      alice,
	})
	if !strings.Contains(result.Content, `<file id="`+fileWorkspaceID+`" name="notes.md"`) {
		t.Fatalf("content = %q, want file wrapper", result.Content)
	}
	if !strings.Contains(result.Content, "line two\nline three") {
		t.Fatalf("content = %q, want second window lines", result.Content)
	}
	state := outputMap(t, result)
	if numberValue(state["startLine"]) != 2 || numberValue(state["endLine"]) != 3 ||
		numberValue(state["totalLineCount"]) != 3 {
		t.Fatalf("attachments state = %#v", state)
	}

	// A workspace member can read a teammate's public parsed attachment.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileWorkspaceID}),
		Scope:      bob,
	})
	// A viewer is still an active workspace member for reads.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileWorkspaceID}),
		Scope:      carol,
	})

	// Missing file, private teammate file and personal file leak only NotFound.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": "file_missing"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("missing attachment code = %s, want not_found", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": filePrivateBob}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("private teammate attachment code = %s, want not_found", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": filePersonalID}),
		Scope:      bob,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("personal attachment in workspace scope code = %s, want not_found", code.Code)
	}

	// Personal scope can read the owner's personal file.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": filePersonalID}),
		Scope:      uiScope(aliceID, "", "", "", readPerm...),
	})

	// Restricted knowledge-base contents are permission_denied for non-creators.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileRestrictedID}),
		Scope:      bob,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("restricted attachment code = %s, want permission_denied", code.Code)
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileRestrictedID}),
		Scope:      alice,
	})

	// Non-members, missing actors and missing permission fail closed.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileWorkspaceID}),
		Scope:      dave,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("non-member attachment code = %s, want permission_denied", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileWorkspaceID}),
		Scope:      uiScope("", wsOne, "", "", readPerm...),
	}); code.Code != tools.ErrorCodeUnauthenticated {
		t.Fatalf("missing user attachment code = %s, want unauthenticated", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileWorkspaceID}),
		Scope:      uiScope(aliceID, wsOne, agentOneID, ""),
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("missing permission code = %s, want permission_denied", code.Code)
	}

	// Parameter validation comes from the registry schema.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"limit": 10}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing fileId code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustJSONArgs(t, map[string]any{"fileId": fileWorkspaceID, "limit": 5000}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("limit over max code = %s, want invalid_arguments", code.Code)
	}

	// Direct adapter fail-closed behavior when no DB is configured.
	if _, err := toolswiring.NewUIBuiltinDependencies(nil); err == nil {
		t.Fatal("NewUIBuiltinDependencies(nil) succeeded, want fail-closed error")
	}
	ctx := context.Background()
	adapter := knowledgewiring.NewAttachmentsAdapter(nil)
	if _, err := adapter.GetFileContents(ctx, alice, []string{fileWorkspaceID}); err == nil {
		t.Fatal("attachments adapter with nil DB succeeded, want error")
	}
}
