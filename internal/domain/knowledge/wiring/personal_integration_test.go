package wiring_test

import (
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestPersonalCreateDocumentEndToEnd(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	insertDocument(t, documentFixture{
		ID:         "docs_parent_folder",
		UserID:     "alice",
		FileType:   core.CustomFolderFileType,
		Title:      "Projects",
		Slug:       "project-folder",
		Visibility: "private",
	})

	actor := app.Actor{UserID: "alice"}
	wctx := newWriteContext(actor, nil, nil)
	content := "Hi 😀\nnext"
	slug := "my-note"
	metadata := map[string]any{
		"agentShare": map[string]any{"shareId": "forged"},
		"tag":        "personal",
		"nested":     map[string]any{"agentShare": "keep"},
	}

	created, err := app.CreateDocumentFromInput(t.Context(), wctx, app.CreateDocumentInput{
		Content:    &content,
		EditorData: ptr(validEditorJSON),
		Metadata:   metadata,
		ParentID:   "project-folder",
		Slug:       &slug,
		Title:      "Personal Note",
		Visibility: ptr("private"),
	})
	requireNoError(t, err)

	if !strings.HasPrefix(created.ID, "docs_") {
		t.Fatalf("created.ID = %q, want docs_ prefix", created.ID)
	}
	if created.ParentID != "docs_parent_folder" {
		t.Fatalf("created.ParentID = %q, want docs_parent_folder", created.ParentID)
	}
	if created.FileID != "" || created.KnowledgeBaseID != "" {
		t.Fatalf("created file/KB = %q/%q, want empty", created.FileID, created.KnowledgeBaseID)
	}
	if created.FileType != core.CustomDocumentFileType || created.Title != "Personal Note" {
		t.Fatalf("created type/title = %q/%q", created.FileType, created.Title)
	}
	if created.Visibility != "private" {
		t.Fatalf("created.Visibility = %q, want private", created.Visibility)
	}
	if created.Content == nil || *created.Content != content {
		t.Fatalf("created.Content = %v, want %q", created.Content, content)
	}
	if created.EditorData == nil {
		t.Fatal("created.EditorData = nil")
	}
	if _, ok := created.EditorData.(map[string]any); !ok {
		t.Fatalf("created.EditorData = %T, want object", created.EditorData)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("created timestamps are zero: %+v", created)
	}

	row := loadDocumentRow(t, created.ID)
	if row == nil {
		t.Fatalf("document %q was not persisted", created.ID)
	}
	requireStringValue(t, row.Title, "Personal Note")
	requireStringValue(t, row.Filename, "Personal Note")
	requireStringValue(t, row.Content, content)
	requireStringValue(t, row.ParentID, "docs_parent_folder")
	requireStringValue(t, row.Slug, "my-note")
	requireNullString(t, row.FileID)
	requireNullString(t, row.KnowledgeBaseID)
	requireNullString(t, row.WorkspaceID)
	if row.UserID != "alice" || row.Visibility != "private" {
		t.Fatalf("ownership/visibility = %q/%q", row.UserID, row.Visibility)
	}
	if row.FileType != core.CustomDocumentFileType {
		t.Fatalf("file_type = %q, want %q", row.FileType, core.CustomDocumentFileType)
	}
	if row.TotalCharCount != 10 || row.TotalLineCount != 2 {
		t.Fatalf("counts = %d/%d, want 10/2", row.TotalCharCount, row.TotalLineCount)
	}
	if row.Source != "document" || row.SourceType != "api" {
		t.Fatalf("source/source_type = %q/%q, want document/api", row.Source, row.SourceType)
	}
	if row.IsDeleted.Valid {
		t.Fatalf("is_deleted = %#v, want NULL", row.IsDeleted)
	}
	if !row.CreatedAt.Equal(created.CreatedAt) || !row.UpdatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("row timestamps %v/%v != result %v/%v",
			row.CreatedAt, row.UpdatedAt, created.CreatedAt, created.UpdatedAt)
	}

	editorData := decodeJSONObject(t, row.EditorData)
	if _, ok := editorData["root"].(map[string]any); !ok {
		t.Fatalf("editor_data = %#v, want root object", editorData)
	}
	storedMetadata := decodeJSONObject(t, row.Metadata)
	if _, ok := storedMetadata["agentShare"]; ok {
		t.Fatalf("top-level agentShare was not stripped: %#v", storedMetadata)
	}
	if storedMetadata["tag"] != "personal" {
		t.Fatalf("metadata.tag = %#v, want personal", storedMetadata["tag"])
	}
	nested, ok := storedMetadata["nested"].(map[string]any)
	if !ok || nested["agentShare"] != "keep" {
		t.Fatalf("nested metadata = %#v, want nested.agentShare=keep", storedMetadata["nested"])
	}

	t.Run("missing parent is refused before an insert", func(t *testing.T) {
		before := countDocuments(t)
		rejectedContent := "should not persist"
		_, err := app.CreateDocumentFromInput(t.Context(), wctx, app.CreateDocumentInput{
			Content:    &rejectedContent,
			EditorData: ptr(validEditorJSON),
			ParentID:   "missing-parent",
			Title:      "Rejected",
		})
		requireAppErrorKind(t, err, app.ErrorKindBadRequest, string(core.DocumentParentNotFound))
		if after := countDocuments(t); after != before {
			t.Fatalf("document count = %d, want %d after refusal", after, before)
		}
	})
}
