package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeAttachmentsPort struct {
	scope   Scope
	fileIDs []string
	calls   int
	result  []AttachmentContent
	err     error
}

func (f *fakeAttachmentsPort) GetFileContents(_ context.Context, scope Scope, fileIDs []string) ([]AttachmentContent, error) {
	f.scope = scope
	f.fileIDs = append([]string(nil), fileIDs...)
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func attachmentsScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		OperationID: "op-1",
		Permissions: []string{PermissionAttachmentsRead},
	}
}

func newAttachmentsRegistry(t *testing.T, port *fakeAttachmentsPort) *Registry {
	t.Helper()
	tool, err := NewAttachmentsTool(port)
	if err != nil {
		t.Fatalf("NewAttachmentsTool: %v", err)
	}
	return newToolRegistry(t, tool)
}

func TestAttachmentsReadAttachmentPagesAndForwardsScope(t *testing.T) {
	port := &fakeAttachmentsPort{
		result: []AttachmentContent{{
			Content:  numberedLines(1000),
			FileID:   "file_1",
			Filename: "sales.csv",
		}},
	}
	registry := newAttachmentsRegistry(t, port)
	result := executeOK(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_1", "limit": 10, "offset": 401}),
		Scope:      attachmentsScope(),
	})

	if port.calls != 1 || len(port.fileIDs) != 1 || port.fileIDs[0] != "file_1" {
		t.Fatalf("port calls = %d, ids = %#v", port.calls, port.fileIDs)
	}
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" ||
		port.scope.AgentID != "agent-1" || port.scope.TopicID != "topic-1" ||
		port.scope.OperationID != "op-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if !strings.Contains(result.Content, `lines="401-410" total_lines="1000"`) ||
		!strings.Contains(result.Content, "row 401\n") ||
		!strings.Contains(result.Content, `To continue, call readAttachment with fileId="file_1" and offset=411.`) {
		t.Fatalf("content = %q", result.Content)
	}
	output := outputMap(t, result)
	if output["startLine"] != 401 || output["endLine"] != 410 || output["truncated"] != true ||
		output["filename"] != "sales.csv" || output["fileId"] != "file_1" {
		t.Fatalf("output = %#v", output)
	}
}

func TestAttachmentsStoredCutAndDefaultPaging(t *testing.T) {
	original := 9000
	port := &fakeAttachmentsPort{
		result: []AttachmentContent{{
			Content:           "head",
			FileID:            "file_1",
			Filename:          "big.txt",
			OriginalCharCount: &original,
		}},
	}
	registry := newAttachmentsRegistry(t, port)
	result := executeOK(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_1"}),
		Scope:      attachmentsScope(),
	})
	if !strings.Contains(result.Content, `original_chars="9000"`) ||
		!strings.Contains(result.Content, "The stored text is incomplete") {
		t.Fatalf("content = %q", result.Content)
	}
	output := outputMap(t, result)
	if output["startLine"] != 1 || output["endLine"] != 1 || output["totalLineCount"] != 1 {
		t.Fatalf("output = %#v", output)
	}
}

func TestAttachmentsErrorIsSanitized(t *testing.T) {
	port := &fakeAttachmentsPort{result: []AttachmentContent{{
		FileID: "file_x",
		Error:  "SQLSTATE 28P01 dbuser=postgres at /var/lib/postgres",
	}}}
	registry := newAttachmentsRegistry(t, port)
	toolErr := executeErr(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_x"}),
		Scope:      attachmentsScope(),
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("code = %q", toolErr.Code)
	}
	if strings.Contains(toolErr.Message, "SQLSTATE") || strings.Contains(toolErr.Message, "secret") {
		t.Fatalf("message leaked upstream details: %q", toolErr.Message)
	}

	port.result = []AttachmentContent{{FileID: "file_x", Error: "permission denied for workspace"}}
	toolErr = executeErr(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_x"}),
		Scope:      attachmentsScope(),
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	port.result = nil
	toolErr = executeErr(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_missing"}),
		Scope:      attachmentsScope(),
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("missing file code = %q", toolErr.Code)
	}
}

func TestAttachmentsPortErrorClassification(t *testing.T) {
	port := &fakeAttachmentsPort{err: ErrUnavailable}
	registry := newAttachmentsRegistry(t, port)
	toolErr := executeErr(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_1"}),
		Scope:      attachmentsScope(),
	})
	if toolErr.Code != ErrorCodeUnavailable {
		t.Fatalf("unavailable code = %q", toolErr.Code)
	}

	port.err = errors.New("pgx: connection refused at 10.0.0.5")
	toolErr = executeErr(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_1"}),
		Scope:      attachmentsScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("internal error = %#v", toolErr)
	}
	if strings.Contains(toolErr.Message, "pgx") {
		t.Fatalf("message leaked cause: %q", toolErr.Message)
	}
}

func TestAttachmentsValidationAuthAndPermissions(t *testing.T) {
	port := &fakeAttachmentsPort{}
	registry := newAttachmentsRegistry(t, port)

	for name, args := range map[string]map[string]any{
		"missing fileId": {},
		"blank fileId":   {"fileId": "   "},
		"limit zero":     {"fileId": "file_1", "limit": 0},
		"limit too big":  {"fileId": "file_1", "limit": MaxReadWindowLines + 1},
		"offset zero":    {"fileId": "file_1", "offset": 0},
		"extra field":    {"fileId": "file_1", "extra": true},
	} {
		toolErr := executeErr(t, registry, Call{
			Identifier: AttachmentsIdentifier,
			Action:     "readAttachment",
			Arguments:  mustArgs(t, args),
			Scope:      attachmentsScope(),
		})
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("%s: code = %q (%s)", name, toolErr.Code, toolErr.Message)
		}
	}

	toolErr := executeErr(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_1"}),
		Scope:      Scope{Permissions: []string{PermissionAttachmentsRead}},
	})
	if toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated code = %q", toolErr.Code)
	}

	toolErr = executeErr(t, registry, Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  mustArgs(t, map[string]any{"fileId": "file_1"}),
		Scope:      Scope{UserID: "user-1"},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}
	if port.calls != 0 {
		t.Fatalf("port called %d times on invalid calls", port.calls)
	}
}

func TestAttachmentsManifest(t *testing.T) {
	tool, err := NewAttachmentsTool(&fakeAttachmentsPort{})
	if err != nil {
		t.Fatalf("NewAttachmentsTool: %v", err)
	}
	manifest := tool.Manifest()
	if manifest.Identifier != AttachmentsIdentifier || !manifest.RequiresActor || manifest.Type != "builtin" {
		t.Fatalf("manifest = %#v", manifest)
	}
	action, ok := manifest.Action("readAttachment")
	if !ok {
		t.Fatal("readAttachment action missing")
	}
	if len(action.Permissions) != 1 || action.Permissions[0] != PermissionAttachmentsRead {
		t.Fatalf("permissions = %#v", action.Permissions)
	}
	if action.Intervention.Normalized().Mode != InterventionNever {
		t.Fatalf("intervention = %#v", action.Intervention)
	}
	if _, err := json.Marshal(manifest); err != nil {
		t.Fatalf("manifest not serializable: %v", err)
	}
}
