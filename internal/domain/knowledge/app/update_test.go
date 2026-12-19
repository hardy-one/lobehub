package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestUpdateMoveGuardBaselineScenarios(t *testing.T) {
	folder := &app.DocumentRecord{
		ID:              "docs_folder",
		FileType:        core.CustomFolderFileType,
		KnowledgeBaseID: "kb_1",
	}

	t.Run("refuses to make a folder its own parent before writing", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:       "docs_folder",
			FileType: core.CustomFolderFileType,
			ParentID: "",
		})
		env.lookup.setRecord(folder)

		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_folder",
			ParentID: app.StringValue("docs_folder"),
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != string(core.DocumentParentSelf) {
			t.Fatalf("message = %q, want DOCUMENT_PARENT_SELF", appErr.Message())
		}
		if len(env.room.calls) != 0 {
			t.Fatalf("room writer calls = %d, want 0", len(env.room.calls))
		}
		if !reflect.DeepEqual(env.lookup.findIDCalls, []string{"docs_folder"}) {
			t.Fatalf("findById calls = %v, want [docs_folder]", env.lookup.findIDCalls)
		}
		if len(env.lookup.ancestorCalls) != 0 {
			t.Fatalf("isAncestorOf calls = %v, want none", env.lookup.ancestorCalls)
		}
	})

	t.Run("refuses a move under the document's own descendant", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_top",
			FileType:        core.CustomFolderFileType,
			KnowledgeBaseID: "kb_1",
			ParentID:        "",
		})
		env.lookup.setRecord(folder)
		env.lookup.setAncestor("docs_top", "docs_folder", true)

		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_top",
			ParentID: app.StringValue("docs_folder"),
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != string(core.DocumentParentCycle) {
			t.Fatalf("message = %q, want DOCUMENT_PARENT_CYCLE", appErr.Message())
		}
		if !reflect.DeepEqual(env.lookup.ancestorCalls, [][2]string{{"docs_top", "docs_folder"}}) {
			t.Fatalf("isAncestorOf calls = %v, want [[docs_top docs_folder]]", env.lookup.ancestorCalls)
		}
		if !reflect.DeepEqual(env.lookup.findIDCalls, []string{"docs_top", "docs_folder"}) {
			t.Fatalf("findById calls = %v, want [docs_top docs_folder]", env.lookup.findIDCalls)
		}
		if len(env.room.calls) != 0 {
			t.Fatalf("room writer calls = %d, want 0", len(env.room.calls))
		}
	})

	t.Run("moves an uploaded file's page into a library folder", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_pdf_page",
			FileID:          "file_pdf",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "",
			ParentID:        "",
		})
		env.lookup.setRecord(folder)

		result, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_pdf_page",
			ParentID: app.StringValue("docs_folder"),
		})
		requireNoError(t, err)
		if result.ID != "docs_pdf_page" {
			t.Fatalf("result.ID = %q, want docs_pdf_page", result.ID)
		}
		if len(env.room.calls) != 1 {
			t.Fatalf("room writer calls = %d, want 1", len(env.room.calls))
		}
		call := env.room.calls[0]
		if call.DocumentID != "docs_pdf_page" {
			t.Fatalf("documentId = %q", call.DocumentID)
		}
		if !call.Params.ParentID.Set || call.Params.ParentID.Value == nil || *call.Params.ParentID.Value != "docs_folder" {
			t.Fatalf("parentId = %#v, want docs_folder", call.Params.ParentID)
		}
		if !reflect.DeepEqual(env.lookup.findIDCalls, []string{"docs_pdf_page", "docs_folder"}) {
			t.Fatalf("findById calls = %v", env.lookup.findIDCalls)
		}
		if !reflect.DeepEqual(env.lookup.ancestorCalls, [][2]string{{"docs_pdf_page", "docs_folder"}}) {
			t.Fatalf("isAncestorOf calls = %v", env.lookup.ancestorCalls)
		}
	})

	t.Run("does not re-check an unchanged parent", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_note",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_folder",
		})

		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_note",
			ParentID: app.StringValue("docs_folder"),
		})
		requireNoError(t, err)
		if !reflect.DeepEqual(env.lookup.findIDCalls, []string{"docs_note"}) {
			t.Fatalf("findById calls = %v, want [docs_note]", env.lookup.findIDCalls)
		}
		if len(env.lookup.ancestorCalls) != 0 {
			t.Fatalf("isAncestorOf calls = %v, want none", env.lookup.ancestorCalls)
		}
		if len(env.room.calls) != 1 {
			t.Fatalf("room writer calls = %d, want 1", len(env.room.calls))
		}
	})

	t.Run("workspace unchanged parent does not re-check parent metadata", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_note",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_folder",
		})
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_note",
			ParentID: app.StringValue("docs_folder"),
		})
		requireNoError(t, err)
		if len(env.meta.calls) != 0 {
			t.Fatalf("resource meta calls = %v, want none", env.meta.calls)
		}
		if len(env.kb.restrictedCalls) != 1 || !reflect.DeepEqual(env.kb.restrictedCalls[0], []string{"docs_note"}) {
			t.Fatalf("restricted calls = %v, want [[docs_note]]", env.kb.restrictedCalls)
		}
		if !reflect.DeepEqual(env.lookup.findIDCalls, []string{"docs_note"}) {
			t.Fatalf("findById calls = %v, want [docs_note]", env.lookup.findIDCalls)
		}
		if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
			"AssertRestricted:docs_note",
			"FindByID:docs_note",
			"RoomWriter:docs_note",
		}) {
			t.Fatalf("call order = %v", got)
		}
	})
}

func TestUpdateParentIdStates(t *testing.T) {
	t.Run("explicit null detaches from the old parent", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_note",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_folder",
		})

		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_note",
			ParentID: app.NullString(),
		})
		requireNoError(t, err)
		if len(env.room.calls) != 1 {
			t.Fatalf("room calls = %d, want 1", len(env.room.calls))
		}
		got := env.room.calls[0].Params.ParentID
		if !got.Set || got.Value != nil {
			t.Fatalf("writer parentId = %#v, want explicit null", got)
		}
		if len(env.meta.calls) != 0 {
			t.Fatalf("resource meta calls = %v, want none in personal scope", env.meta.calls)
		}
		if len(env.lookup.ancestorCalls) != 0 {
			t.Fatalf("isAncestorOf calls = %v, want none for detach", env.lookup.ancestorCalls)
		}
	})

	t.Run("workspace explicit null checks only the old parent", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_note",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_folder",
		})
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "docs_folder")] = &app.ResourceMeta{
			UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
		}

		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_note",
			ParentID: app.NullString(),
		})
		requireNoError(t, err)
		if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
			"AssertRestricted:docs_note",
			"FindByID:docs_note",
			"ResourceMeta:document:docs_folder",
			"AssertRestricted:docs_folder",
			"RoomWriter:docs_note",
		}) {
			t.Fatalf("call order = %v", got)
		}
		if len(env.lookup.ancestorCalls) != 0 {
			t.Fatalf("isAncestorOf calls = %v, want none", env.lookup.ancestorCalls)
		}
	})

	t.Run("absent parent leaves the document untouched and skips current lookup", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_note",
			Title:    strPtr("Renamed"),
			Metadata: map[string]any{"k": "v"},
		})
		requireNoError(t, err)
		if len(env.lookup.findIDCalls) != 0 {
			t.Fatalf("findById calls = %v, want none", env.lookup.findIDCalls)
		}
		got := env.room.calls[0].Params.ParentID
		if got.Set {
			t.Fatalf("writer parentId = %#v, want absent", got)
		}
	})

	t.Run("workspace parent change checks old and new parents in order", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_1",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "kb_1",
			ParentID:        "folder_a",
		})
		env.lookup.setRecord(&app.DocumentRecord{
			ID: "folder_a", FileType: core.CustomFolderFileType, KnowledgeBaseID: "kb_1",
		})
		env.lookup.setRecord(&app.DocumentRecord{
			ID: "folder_b", FileType: core.CustomFolderFileType, KnowledgeBaseID: "kb_1",
		})
		for _, id := range []string{"folder_a", "folder_b"} {
			env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, id)] = &app.ResourceMeta{
				UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
			}
		}

		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			ParentID: app.StringValue("folder_b"),
		})
		requireNoError(t, err)
		wantOrder := []string{
			"AssertRestricted:docs_1",
			"FindByID:docs_1",
			"ResourceMeta:document:folder_a",
			"AssertRestricted:folder_a",
			"ResourceMeta:document:folder_b",
			"AssertRestricted:folder_b",
			"FindByID:folder_b",
			"IsAncestorOf:docs_1->folder_b",
			"RoomWriter:docs_1",
		}
		if got := env.rec.snapshot(); !reflect.DeepEqual(got, wantOrder) {
			t.Fatalf("call order = %v, want %v", got, wantOrder)
		}
		if !reflect.DeepEqual(env.kb.restrictedCalls, [][]string{
			{"docs_1"}, {"folder_a"}, {"folder_b"},
		}) {
			t.Fatalf("restricted calls = %v", env.kb.restrictedCalls)
		}
		if !reflect.DeepEqual(env.lookup.findIDCalls, []string{"docs_1", "folder_b"}) {
			t.Fatalf("findById calls = %v", env.lookup.findIDCalls)
		}
	})

	t.Run("explicit null from a null parent is unchanged", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.lookup.setRecord(&app.DocumentRecord{
			ID: "docs_note", FileType: core.CustomDocumentFileType, KnowledgeBaseID: "kb_1", ParentID: "",
		})
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_note",
			ParentID: app.NullString(),
		})
		requireNoError(t, err)
		if len(env.meta.calls) != 0 {
			t.Fatalf("resource meta calls = %v, want none", env.meta.calls)
		}
		if len(env.lookup.findIDCalls) != 1 || env.lookup.findIDCalls[0] != "docs_note" {
			t.Fatalf("findById calls = %v", env.lookup.findIDCalls)
		}
	})
}

func TestUpdateEditorDataAndLookupRules(t *testing.T) {
	validEditorJSON := `{"root":{"type":"root","children":[{"type":"paragraph"}]}}`

	t.Run("content+fileType+title update does not fetch the current document", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			Content:  strPtr("# Heading\nbody"),
			FileType: strPtr(core.CustomDocumentFileType),
			Title:    strPtr("Heading"),
		})
		requireNoError(t, err)
		if len(env.lookup.findIDCalls) != 0 {
			t.Fatalf("findById calls = %v, want none", env.lookup.findIDCalls)
		}
		if !reflect.DeepEqual(env.snapshot.calls, []string{"body"}) {
			t.Fatalf("snapshot calls = %v, want [body]", env.snapshot.calls)
		}
		params := env.room.calls[0].Params
		assertStringPtrEqual(t, "content", params.Content, "body")
		if !reflect.DeepEqual(params.EditorData, env.snapshot.result.EditorData) {
			t.Fatalf("editorData = %#v", params.EditorData)
		}
		if params.FileType == nil || *params.FileType != core.CustomDocumentFileType {
			t.Fatalf("fileType = %v", params.FileType)
		}
		if params.Title == nil || *params.Title != "Heading" {
			t.Fatalf("title = %v", params.Title)
		}
	})

	t.Run("content-only update fetches current document for fileType/title fallback", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:       "docs_1",
			FileType: core.CustomDocumentFileType,
			Title:    "My Page",
		})
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:      "docs_1",
			Content: strPtr("# My Page\nbody"),
		})
		requireNoError(t, err)
		if !reflect.DeepEqual(env.lookup.findIDCalls, []string{"docs_1"}) {
			t.Fatalf("findById calls = %v, want [docs_1]", env.lookup.findIDCalls)
		}
		if !reflect.DeepEqual(env.snapshot.calls, []string{"body"}) {
			t.Fatalf("snapshot calls = %v, want [body]", env.snapshot.calls)
		}
		params := env.room.calls[0].Params
		assertStringPtrEqual(t, "content", params.Content, "body")
		if params.FileType != nil {
			t.Fatalf("writer fileType = %v, want nil (input absent)", params.FileType)
		}
		if params.Title != nil {
			t.Fatalf("writer title = %v, want nil (input absent)", params.Title)
		}
	})

	t.Run("editorData string skips stored-document lookup", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:       "docs_html",
			FileType: core.HTMLDocumentFileType,
			Title:    "Page",
		})
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:         "docs_html",
			Content:    strPtr("<p>hi</p>"),
			EditorData: strPtr(validEditorJSON),
		})
		requireNoError(t, err)
		if len(env.lookup.findIDCalls) != 0 {
			t.Fatalf("findById calls = %v, want none", env.lookup.findIDCalls)
		}
		// A present editorData string means the baseline writeFlow does not
		// need the stored document; resolveDocumentWrite receives no fileType,
		// so valid editorData is passed through and HTML dropping remains the
		// RoomWriter/service responsibility.
		params := env.room.calls[0].Params
		assertStringPtrEqual(t, "content", params.Content, "<p>hi</p>")
		if params.EditorData == nil {
			t.Fatalf("editorData = nil, want resolved editorData passed to writer")
		}
	})

	t.Run("HTML fileType input drops editorData during resolve", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:         "docs_1",
			Content:    strPtr("<p>hi</p>"),
			EditorData: strPtr(validEditorJSON),
			FileType:   strPtr(core.HTMLDocumentFileType),
		})
		requireNoError(t, err)
		if env.room.calls[0].Params.EditorData != nil {
			t.Fatalf("editorData = %#v, want nil", env.room.calls[0].Params.EditorData)
		}
	})

	t.Run("editorData-only update does not fetch current document", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:         "docs_1",
			EditorData: strPtr(validEditorJSON),
		})
		requireNoError(t, err)
		if len(env.lookup.findIDCalls) != 0 {
			t.Fatalf("findById calls = %v, want none", env.lookup.findIDCalls)
		}
		params := env.room.calls[0].Params
		if params.Content != nil {
			t.Fatalf("content = %v, want nil", params.Content)
		}
		record, ok := params.EditorData.(map[string]any)
		if !ok || record["root"] == nil {
			t.Fatalf("editorData = %#v", params.EditorData)
		}
	})

	t.Run("content and editorData keep both", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:         "docs_1",
			Content:    strPtr("markdown"),
			EditorData: strPtr(validEditorJSON),
		})
		requireNoError(t, err)
		if len(env.lookup.findIDCalls) != 0 {
			t.Fatalf("findById calls = %v, want none", env.lookup.findIDCalls)
		}
		if len(env.snapshot.calls) != 0 {
			t.Fatalf("snapshot calls = %v, want none", env.snapshot.calls)
		}
		params := env.room.calls[0].Params
		assertStringPtrEqual(t, "content", params.Content, "markdown")
		if params.EditorData == nil {
			t.Fatalf("editorData = nil")
		}
	})

	t.Run("invalid editorData JSON fails after restricted check and before writer", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:         "docs_1",
			EditorData: strPtr("{bad"),
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "Invalid editorData JSON" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if len(env.room.calls) != 0 || len(env.lookup.findIDCalls) != 0 {
			t.Fatalf("room/lookup calls = %d/%d", len(env.room.calls), len(env.lookup.findIDCalls))
		}
	})

	t.Run("workspace restricted document rejection precedes JSON parsing", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:         "docs_1",
			EditorData: strPtr("{bad"),
		})
		appErr := requireErrorKind(t, err, app.ErrorKindForbidden)
		if appErr.Message() != "Only knowledge base managers can view this document" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{"AssertRestricted:docs_1"}) {
			t.Fatalf("calls = %v", got)
		}
	})

	t.Run("snapshot builder failure prevents writer call", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		sentinel := errors.New("editor worker down")
		env.snapshot.err = sentinel
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			Content:  strPtr("body"),
			FileType: strPtr(core.CustomDocumentFileType),
			Title:    strPtr("Doc"),
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, sentinel) {
			t.Fatalf("error = %v, want sentinel", err)
		}
		if len(env.room.calls) != 0 {
			t.Fatalf("room calls = %d, want 0", len(env.room.calls))
		}
	})
}

func TestUpdateParamsPassThrough(t *testing.T) {
	env := newTestEnv("user-1", "")
	env.lookup.setRecord(&app.DocumentRecord{
		ID:              "docs_1",
		FileType:        core.CustomDocumentFileType,
		KnowledgeBaseID: "kb_1",
		ParentID:        "parent-1",
		Title:           "Old title",
	})
	editorJSON := `{"root":{"type":"root","children":[{"type":"paragraph"}]}}`
	expectedUpdatedAt := fixedTime.Add(time.Hour)
	history := &app.DocumentHistoryAttribution{
		AgentID:     "agt_1",
		EditorIDs:   []string{"user-1", "user-2"},
		OperationID: "op-1",
	}
	metadata := map[string]any{"k": "v", "nested": map[string]any{"a": 1.0}}

	_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
		ID:                   "docs_1",
		BreakAutosaveWindow:  boolPtr(true),
		Content:              strPtr("body"),
		EditorData:           strPtr(editorJSON),
		ExpectedUpdatedAt:    &expectedUpdatedAt,
		FileType:             strPtr(core.CustomDocumentFileType),
		History:              history,
		LockOwnerID:          strPtr("owner-1"),
		Metadata:             metadata,
		Origin:               "room-projection",
		ParentID:             app.StringValue("parent-1"),
		RestoreFromHistoryID: strPtr("hist-1"),
		SaveSource:           "manual",
		Title:                strPtr("New title"),
		WriteSource:          core.DocumentWriteSourceSystem,
	})
	requireNoError(t, err)
	if len(env.room.calls) != 1 {
		t.Fatalf("room calls = %d, want 1", len(env.room.calls))
	}
	call := env.room.calls[0]
	if call.DocumentID != "docs_1" {
		t.Fatalf("documentID = %q", call.DocumentID)
	}
	if call.Actor != (app.Actor{UserID: "user-1", WorkspaceID: ""}) {
		t.Fatalf("actor = %#v", call.Actor)
	}
	params := call.Params
	if params.BreakAutosaveWindow == nil || !*params.BreakAutosaveWindow {
		t.Fatalf("breakAutosaveWindow = %v", params.BreakAutosaveWindow)
	}
	assertStringPtrEqual(t, "content", params.Content, "body")
	if record, ok := params.EditorData.(map[string]any); !ok || record["root"] == nil {
		t.Fatalf("editorData = %#v", params.EditorData)
	}
	if params.ExpectedUpdatedAt == nil || !params.ExpectedUpdatedAt.Equal(expectedUpdatedAt) {
		t.Fatalf("expectedUpdatedAt = %v", params.ExpectedUpdatedAt)
	}
	if params.FileType == nil || *params.FileType != core.CustomDocumentFileType {
		t.Fatalf("fileType = %v", params.FileType)
	}
	if params.History != history {
		t.Fatalf("history pointer not forwarded: %#v", params.History)
	}
	if params.LockOwnerID == nil || *params.LockOwnerID != "owner-1" {
		t.Fatalf("lockOwnerId = %v", params.LockOwnerID)
	}
	if !reflect.DeepEqual(params.Metadata, metadata) {
		t.Fatalf("metadata = %#v", params.Metadata)
	}
	if params.Origin != "room-projection" {
		t.Fatalf("origin = %q", params.Origin)
	}
	if !params.ParentID.Set || params.ParentID.Value == nil || *params.ParentID.Value != "parent-1" {
		t.Fatalf("parentId = %#v", params.ParentID)
	}
	if params.RestoreFromHistoryID == nil || *params.RestoreFromHistoryID != "hist-1" {
		t.Fatalf("restoreFromHistoryId = %v", params.RestoreFromHistoryID)
	}
	if params.SaveSource != "manual" {
		t.Fatalf("saveSource = %q", params.SaveSource)
	}
	if params.Title == nil || *params.Title != "New title" {
		t.Fatalf("title = %v", params.Title)
	}
	if params.WriteSource != core.DocumentWriteSourceSystem {
		t.Fatalf("writeSource = %q", params.WriteSource)
	}
}

func TestUpdateRoomWriterErrors(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantKind  app.ErrorKind
		wantMsg   string
		wantCause error
	}{
		{
			name:     "typed conflict preserved",
			err:      app.NewConflictError("Document has been updated by another session"),
			wantKind: app.ErrorKindConflict,
			wantMsg:  "Document has been updated by another session",
		},
		{
			name:     "typed precondition preserved",
			err:      app.NewPreconditionFailedError("This page is open in a room that cannot take conditional writes; send no version"),
			wantKind: app.ErrorKindPreconditionFailed,
			wantMsg:  "This page is open in a room that cannot take conditional writes; send no version",
		},
		{
			name:     "typed forbidden preserved",
			err:      app.NewForbiddenError("Only knowledge base managers can view this document"),
			wantKind: app.ErrorKindForbidden,
			wantMsg:  "Only knowledge base managers can view this document",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv("user-1", "")
			env.room.err = tc.err
			result, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
				ID:       "docs_1",
				Metadata: map[string]any{"k": "v"},
			})
			appErr := requireErrorKind(t, err, tc.wantKind)
			if appErr.Message() != tc.wantMsg {
				t.Fatalf("message = %q, want %q", appErr.Message(), tc.wantMsg)
			}
			if result.ID != "" {
				t.Fatalf("result = %#v, want zero", result)
			}
		})
	}

	t.Run("generic error becomes internal with cause", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		sentinel := errors.New("room write failed")
		env.room.err = sentinel
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID: "docs_1",
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, sentinel) {
			t.Fatalf("error chain = %v", err)
		}
	})

	t.Run("context error preserved", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.room.err = context.DeadlineExceeded
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID: "docs_1",
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want DeadlineExceeded", err)
		}
		if _, ok := app.AsError(err); ok {
			t.Fatalf("context error should not be wrapped in app.Error: %v", err)
		}
	})

	t.Run("core parent guard error from writer maps to BAD_REQUEST", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.room.err = &core.DocumentParentError{Code: core.DocumentParentCycle, ParentID: "p"}
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID: "docs_1",
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != string(core.DocumentParentCycle) {
			t.Fatalf("message = %q", appErr.Message())
		}
	})
}

func TestUpdatePortAndInputGuards(t *testing.T) {
	t.Run("nil write context", func(t *testing.T) {
		_, err := app.UpdateDocumentFromInput(context.Background(), nil, app.UpdateDocumentInput{ID: "docs_1"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentWriteContextRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("nil room writer", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.RoomWriter = nil
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrRoomWriterRequired) {
			t.Fatalf("error = %v", err)
		}
		if len(env.kb.restrictedCalls) != 0 {
			t.Fatalf("restricted calls = %v, want none", env.kb.restrictedCalls)
		}
	})

	t.Run("workspace restricted check requires knowledge base access", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.KnowledgeBaseAccess = nil
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrKnowledgeBaseAccessRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("parent update requires lookup", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.Documents = nil
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			ParentID: app.NullString(),
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentLookupRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("content-only update requires lookup", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.Documents = nil
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:      "docs_1",
			Content: strPtr("body"),
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentLookupRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("workspace parent change requires resource meta reader", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
		env.ctx.ResourceMeta = nil
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			ParentID: app.StringValue("folder_b"),
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrResourceMetaReaderRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("markdown update requires snapshot builder", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.SnapshotBuilder = nil
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			Content:  strPtr("body"),
			FileType: strPtr(core.CustomDocumentFileType),
			Title:    strPtr("Doc"),
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, core.ErrMarkdownSnapshotBuilderRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("nil context defaults to background", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.UpdateDocumentFromInput(nil, env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireNoError(t, err)
		if len(env.room.calls) != 1 {
			t.Fatalf("room calls = %d, want 1", len(env.room.calls))
		}
	})
}

func TestUpdateContextCancellation(t *testing.T) {
	t.Run("pre-canceled context stops before ports", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := app.UpdateDocumentFromInput(ctx, env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.rec.snapshot()) != 0 {
			t.Fatalf("calls = %v", env.rec.snapshot())
		}
	})

	t.Run("cancellation during restricted check stops before writer", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		env.kb.onRestricted = func() { cancel() }
		_, err := app.UpdateDocumentFromInput(ctx, env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			Metadata: map[string]any{"k": "v"},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.room.calls) != 0 {
			t.Fatalf("room calls = %d, want 0", len(env.room.calls))
		}
	})

	t.Run("cancellation during lookup stops before writer", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1", ParentID: "docs_folder"})
		env.lookup.onFindID = func(context.Context, string) { cancel() }
		_, err := app.UpdateDocumentFromInput(ctx, env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			ParentID: app.NullString(),
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.room.calls) != 0 {
			t.Fatalf("room calls = %d, want 0", len(env.room.calls))
		}
	})

	t.Run("cancellation during snapshot stops before writer", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		env.snapshot.onCall = func(context.Context, string) { cancel() }
		_, err := app.UpdateDocumentFromInput(ctx, env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			Content:  strPtr("body"),
			FileType: strPtr(core.CustomDocumentFileType),
			Title:    strPtr("Doc"),
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.room.calls) != 0 {
			t.Fatalf("room calls = %d, want 0", len(env.room.calls))
		}
	})
}

func TestUpdateRestrictedAndIdentityFromContext(t *testing.T) {
	t.Run("restricted document rejection passes actor scope and ids", func(t *testing.T) {
		env := newTestEnv("user-42", "ws-9")
		env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			Metadata: map[string]any{"k": "v"},
		})
		appErr := requireErrorKind(t, err, app.ErrorKindForbidden)
		if appErr.Message() != "Only knowledge base managers can view this document" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if len(env.kb.restrictedCalls) != 1 || !reflect.DeepEqual(env.kb.restrictedCalls[0], []string{"docs_1"}) {
			t.Fatalf("restricted calls = %v", env.kb.restrictedCalls)
		}
		if len(env.kb.actors) != 1 || env.kb.actors[0] != (app.Actor{UserID: "user-42", WorkspaceID: "ws-9"}) {
			t.Fatalf("actors = %#v", env.kb.actors)
		}
		if len(env.room.calls) != 0 {
			t.Fatalf("room calls = %d, want 0", len(env.room.calls))
		}
	})

	t.Run("generic restricted error becomes internal with cause", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		sentinel := errors.New("restricted lookup failed")
		env.kb.restrictedErr = sentinel
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, sentinel) {
			t.Fatalf("error chain = %v", err)
		}
	})

	t.Run("room writer receives context actor", func(t *testing.T) {
		env := newTestEnv("user-42", "ws-9")
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
			ID:       "docs_1",
			Metadata: map[string]any{"k": "v"},
		})
		requireNoError(t, err)
		if got := env.room.calls[0].Actor; got != (app.Actor{UserID: "user-42", WorkspaceID: "ws-9"}) {
			t.Fatalf("room actor = %#v", got)
		}
	})
}

// Compile-time check that the test time import participates in a realistic
// comparison when result timestamps are asserted.
func TestUpdateResultIsReturnedUnchanged(t *testing.T) {
	env := newTestEnv("user-1", "")
	savedAt := fixedTime.Add(-time.Minute)
	env.room.result = app.UpdateDocumentResult{
		AddedMentionUserIDs: nil,
		HistoryAppended:     true,
		ID:                  "docs_1",
		SavedAt:             &savedAt,
		UpdatedAt:           fixedTime,
	}
	got, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
		ID: "docs_1",
	})
	requireNoError(t, err)
	if !got.HistoryAppended || got.ID != "docs_1" || !got.UpdatedAt.Equal(fixedTime) ||
		got.SavedAt == nil || !got.SavedAt.Equal(savedAt) {
		t.Fatalf("result = %#v", got)
	}
	if len(env.mentions.calls) != 0 {
		t.Fatalf("mention calls = %d, want 0", len(env.mentions.calls))
	}
}

func TestUpdateMoveOldParentVisibilityChecked(t *testing.T) {
	env := newTestEnv("user-1", "ws-1")
	env.lookup.setRecord(&app.DocumentRecord{
		ID: "docs_1", KnowledgeBaseID: "kb_1", ParentID: "old_parent", FileType: core.CustomDocumentFileType,
	})
	env.lookup.setRecord(&app.DocumentRecord{
		ID: "new_parent", KnowledgeBaseID: "kb_1", FileType: core.CustomFolderFileType,
	})
	// The old parent is not visible to the caller (missing resource meta).
	env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "new_parent")] = &app.ResourceMeta{
		UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
	}

	_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
		ID:       "docs_1",
		ParentID: app.StringValue("new_parent"),
	})
	appErr := requireErrorKind(t, err, app.ErrorKindNotFound)
	if appErr.Message() != "Parent document not found" {
		t.Fatalf("message = %q", appErr.Message())
	}
	if len(env.room.calls) != 0 {
		t.Fatalf("room calls = %d, want 0", len(env.room.calls))
	}
	if calls := env.meta.calls; len(calls) != 1 || calls[0].ResourceID != "old_parent" {
		t.Fatalf("resource meta calls = %v, want only old_parent", calls)
	}
}
