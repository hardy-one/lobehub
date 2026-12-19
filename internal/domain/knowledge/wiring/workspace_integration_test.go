package wiring_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

func TestWorkspaceCreateUpdateWithRealAdapters(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_public", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_private", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertFolder(t, "folder_a", "alice", "ws_1", "kb_public", "", "public", "folder-a")
	insertFolder(t, "folder_b", "alice", "ws_1", "kb_public", "", "public", "")

	actor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	kbAccess := &fakeKnowledgeBaseAccess{}
	permissions := &fakeResourcePermissionWriter{}
	wctx := newWriteContext(actor, kbAccess, permissions)
	ctx := testContext(t)

	content := "Hello 😀\nworld"
	created, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
		Content:         &content,
		EditorData:      ptr(validEditorJSON),
		KnowledgeBaseID: "kb_public",
		Metadata: map[string]any{
			"agentShare": map[string]any{"shareId": "forged"},
			"tag":        "workspace",
		},
		ParentID:   "folder_a",
		Title:      "Workspace Note",
		Visibility: ptr("private"),
	})
	requireNoError(t, err)

	if created.Visibility != "public" {
		t.Fatalf("created.Visibility = %q, want inherited public", created.Visibility)
	}
	if created.KnowledgeBaseID != "kb_public" || created.ParentID != "folder_a" {
		t.Fatalf("created kb/parent = %q/%q", created.KnowledgeBaseID, created.ParentID)
	}
	if created.FileID != "" {
		t.Fatalf("created.FileID = %q, want empty (no KB mirror file)", created.FileID)
	}
	if len(permissions.calls) != 1 {
		t.Fatalf("permission writes = %d, want 1", len(permissions.calls))
	}
	if got := permissions.calls[0]; got != (app.SetAccessLevelParams{
		WorkspaceID:  "ws_1",
		ResourceType: app.ResourceTypeDocument,
		ResourceID:   created.ID,
		AccessLevel:  app.DefaultDocumentAccessLevel,
		CreatedBy:    "alice",
	}) {
		t.Fatalf("permission write = %+v", got)
	}
	if len(kbAccess.browsableCalls) != 1 || kbAccess.browsableCalls[0] != "kb_public" {
		t.Fatalf("browsable calls = %v, want [kb_public]", kbAccess.browsableCalls)
	}

	row := loadDocumentRow(t, created.ID)
	if row == nil {
		t.Fatalf("workspace document %q was not persisted", created.ID)
	}
	requireStringValue(t, row.Title, "Workspace Note")
	requireStringValue(t, row.Filename, "Workspace Note")
	requireStringValue(t, row.Content, content)
	requireStringValue(t, row.KnowledgeBaseID, "kb_public")
	requireStringValue(t, row.ParentID, "folder_a")
	requireStringValue(t, row.WorkspaceID, "ws_1")
	requireNullString(t, row.FileID)
	if row.UserID != "alice" || row.Visibility != "public" {
		t.Fatalf("owner/visibility = %q/%q, want alice/public", row.UserID, row.Visibility)
	}
	if row.TotalCharCount != 14 || row.TotalLineCount != 2 {
		t.Fatalf("counts = %d/%d, want 14/2", row.TotalCharCount, row.TotalLineCount)
	}
	if row.Source != "document" || row.SourceType != "api" {
		t.Fatalf("source/source_type = %q/%q", row.Source, row.SourceType)
	}
	metadata := decodeJSONObject(t, row.Metadata)
	if _, ok := metadata["agentShare"]; ok || metadata["tag"] != "workspace" {
		t.Fatalf("metadata = %#v, want agentShare stripped and tag=workspace", metadata)
	}
	if _, ok := decodeJSONObject(t, row.EditorData)["root"]; !ok {
		t.Fatalf("editor_data = %s, want root object", row.EditorData)
	}

	privateContent := "private body"
	privateCreated, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
		Content:         &privateContent,
		EditorData:      ptr(validEditorJSON),
		KnowledgeBaseID: "kb_private",
		Title:           "Private KB Note",
	})
	requireNoError(t, err)
	if privateCreated.Visibility != "private" {
		t.Fatalf("private KB visibility = %q, want private", privateCreated.Visibility)
	}
	privateRow := loadDocumentRow(t, privateCreated.ID)
	if privateRow == nil {
		t.Fatalf("private document %q was not persisted", privateCreated.ID)
	}
	requireStringValue(t, privateRow.KnowledgeBaseID, "kb_private")
	requireStringValue(t, privateRow.WorkspaceID, "ws_1")
	if privateRow.Visibility != "private" {
		t.Fatalf("private row visibility = %q, want private", privateRow.Visibility)
	}
	if len(permissions.calls) != 1 {
		t.Fatalf("permission writes after private create = %d, want 1", len(permissions.calls))
	}

	t.Run("missing knowledge base is refused before insert", func(t *testing.T) {
		before := countDocuments(t)
		missingContent := "missing kb body"
		_, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
			Content:         &missingContent,
			EditorData:      ptr(validEditorJSON),
			KnowledgeBaseID: "kb_missing",
			Title:           "Missing KB",
		})
		requireAppErrorKind(t, err, app.ErrorKindNotFound, "Knowledge base not found: kb_missing")
		if after := countDocuments(t); after != before {
			t.Fatalf("document count = %d, want %d", after, before)
		}
	})

	beforeMove := loadDocumentRow(t, created.ID)
	newContent := "Updated 😀\nsecond line"
	newTitle := "Moved Workspace Note"
	moved, err := app.UpdateDocumentFromInput(ctx, wctx, app.UpdateDocumentInput{
		ID:         created.ID,
		Content:    &newContent,
		EditorData: ptr(validEditorJSON),
		Metadata: map[string]any{
			"agentShare": "forged",
			"phase":      "moved",
		},
		ParentID: app.StringValue("folder_b"),
		Title:    &newTitle,
	})
	requireNoError(t, err)

	if moved.ID != created.ID {
		t.Fatalf("moved.ID = %q, want %q", moved.ID, created.ID)
	}
	if moved.HistoryAppended {
		t.Fatal("moved.HistoryAppended = true, want false")
	}
	if len(moved.AddedMentionUserIDs) != 0 {
		t.Fatalf("added mentions = %v, want empty", moved.AddedMentionUserIDs)
	}
	if moved.SavedAt == nil || !moved.SavedAt.Equal(moved.UpdatedAt) {
		t.Fatalf("savedAt = %v, updatedAt = %v, want equal non-nil timestamps",
			moved.SavedAt, moved.UpdatedAt)
	}
	if !moved.UpdatedAt.After(beforeMove.UpdatedAt) {
		t.Fatalf("updatedAt = %v, want after %v", moved.UpdatedAt, beforeMove.UpdatedAt)
	}

	afterMove := loadDocumentRow(t, created.ID)
	if afterMove == nil {
		t.Fatalf("document %q disappeared after update", created.ID)
	}
	requireStringValue(t, afterMove.ParentID, "folder_b")
	requireStringValue(t, afterMove.Content, newContent)
	requireStringValue(t, afterMove.Title, newTitle)
	requireStringValue(t, afterMove.Filename, newTitle)
	requireStringValue(t, afterMove.KnowledgeBaseID, "kb_public")
	requireStringValue(t, afterMove.WorkspaceID, "ws_1")
	if afterMove.Visibility != "public" {
		t.Fatalf("visibility = %q, want public", afterMove.Visibility)
	}
	if afterMove.TotalCharCount != 22 || afterMove.TotalLineCount != 2 {
		t.Fatalf("counts = %d/%d, want 22/2", afterMove.TotalCharCount, afterMove.TotalLineCount)
	}
	if !afterMove.UpdatedAt.Equal(moved.UpdatedAt) {
		t.Fatalf("db updated_at = %v, result updatedAt = %v", afterMove.UpdatedAt, moved.UpdatedAt)
	}
	if !afterMove.CreatedAt.Equal(beforeMove.CreatedAt) {
		t.Fatalf("created_at changed from %v to %v", beforeMove.CreatedAt, afterMove.CreatedAt)
	}
	movedMetadata := decodeJSONObject(t, afterMove.Metadata)
	if _, ok := movedMetadata["agentShare"]; ok || movedMetadata["phase"] != "moved" {
		t.Fatalf("metadata = %#v, want agentShare stripped and phase=moved", movedMetadata)
	}
	if _, ok := decodeJSONObject(t, afterMove.EditorData)["root"]; !ok {
		t.Fatalf("editor_data = %s, want root object", afterMove.EditorData)
	}

	t.Run("expected updatedAt mismatch returns conflict without a write", func(t *testing.T) {
		wrongVersion := afterMove.UpdatedAt.Add(-time.Hour)
		_, err := app.UpdateDocumentFromInput(ctx, wctx, app.UpdateDocumentInput{
			ID:                created.ID,
			ExpectedUpdatedAt: &wrongVersion,
			Metadata:          map[string]any{"phase": "should-not-persist"},
		})
		requireAppErrorKind(t, err, app.ErrorKindConflict,
			"Document has been updated by another session")
		row := loadDocumentRow(t, created.ID)
		if row == nil {
			t.Fatalf("document %q disappeared", created.ID)
		}
		if !row.UpdatedAt.Equal(afterMove.UpdatedAt) {
			t.Fatalf("updated_at = %v, want unchanged %v", row.UpdatedAt, afterMove.UpdatedAt)
		}
		if metadata := decodeJSONObject(t, row.Metadata); metadata["phase"] != "moved" {
			t.Fatalf("metadata = %#v, want phase=moved", metadata)
		}
	})
}
