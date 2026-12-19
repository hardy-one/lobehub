package wiring_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestWriteFlowRejectsCrossScopeAndInvalidParents(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_ws1", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_ws1_other", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_ws2", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
	})

	insertFolder(t, "docs_bob_private_folder", "bob", "ws_1", "kb_ws1", "", "private", "")
	insertFolder(t, "docs_bob_kb_folder", "bob", "ws_1", "kb_ws1_other", "", "public", "")
	insertFolder(t, "docs_root_folder_ws1", "alice", "ws_1", "kb_ws1", "", "public", "")
	insertFolder(t, "docs_child_folder_ws1", "alice", "ws_1", "kb_ws1",
		"docs_root_folder_ws1", "public", "")
	insertFolder(t, "docs_ws2_folder", "carol", "ws_2", "kb_ws2", "", "public", "")
	insertFolder(t, "docs_bob_personal_folder", "bob", "", "", "", "public", "bob-folder")

	pageContent := "page body"
	insertDocument(t, documentFixture{
		ID:              "docs_bob_public_page",
		UserID:          "bob",
		WorkspaceID:     "ws_1",
		KnowledgeBaseID: "kb_ws1",
		FileType:        core.CustomDocumentFileType,
		Title:           "Bob Public Page",
		Content:         &pageContent,
		Visibility:      "public",
	})
	carolContent := "carol original"
	insertDocument(t, documentFixture{
		ID:              "docs_ws2_doc",
		UserID:          "carol",
		WorkspaceID:     "ws_2",
		KnowledgeBaseID: "kb_ws2",
		FileType:        core.CustomDocumentFileType,
		Title:           "Carol Doc",
		Content:         &carolContent,
		Visibility:      "public",
	})
	bobContent := "bob original"
	insertDocument(t, documentFixture{
		ID:         "docs_bob_personal_doc",
		UserID:     "bob",
		FileType:   core.CustomDocumentFileType,
		Title:      "Bob Personal Doc",
		Content:    &bobContent,
		Visibility: "private",
	})

	baseCount := countDocuments(t)
	ctx := testContext(t)
	actor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	newWorkspaceContext := func() *app.DocumentWriteContext {
		return newWriteContext(
			actor,
			&fakeKnowledgeBaseAccess{},
			&fakeResourcePermissionWriter{},
		)
	}

	assertNoNewDocument := func(t *testing.T) {
		t.Helper()
		if after := countDocuments(t); after != baseCount {
			t.Fatalf("document count = %d, want unchanged %d", after, baseCount)
		}
	}

	t.Run("cross-workspace parent is rejected before insert", func(t *testing.T) {
		content := "cross workspace"
		_, err := app.CreateDocumentFromInput(ctx, newWorkspaceContext(), app.CreateDocumentInput{
			Content:         &content,
			EditorData:      ptr(validEditorJSON),
			KnowledgeBaseID: "kb_ws1",
			ParentID:        "docs_ws2_folder",
			Title:           "Cross Workspace",
		})
		requireAppErrorKind(t, err, app.ErrorKindNotFound, "Parent document not found")
		assertNoNewDocument(t)
	})

	t.Run("another member's private parent is rejected before insert", func(t *testing.T) {
		content := "private parent"
		_, err := app.CreateDocumentFromInput(ctx, newWorkspaceContext(), app.CreateDocumentInput{
			Content:         &content,
			EditorData:      ptr(validEditorJSON),
			KnowledgeBaseID: "kb_ws1",
			ParentID:        "docs_bob_private_folder",
			Title:           "Private Parent",
		})
		requireAppErrorKind(t, err, app.ErrorKindNotFound, "Parent document not found")
		assertNoNewDocument(t)
	})

	t.Run("parent in another knowledge base is rejected before insert", func(t *testing.T) {
		content := "wrong library"
		_, err := app.CreateDocumentFromInput(ctx, newWorkspaceContext(), app.CreateDocumentInput{
			Content:         &content,
			EditorData:      ptr(validEditorJSON),
			KnowledgeBaseID: "kb_ws1",
			ParentID:        "docs_bob_kb_folder",
			Title:           "Wrong Library",
		})
		requireAppErrorKind(
			t, err, app.ErrorKindBadRequest, string(core.DocumentParentOutsideKnowledgeBase),
		)
		assertNoNewDocument(t)
	})

	t.Run("non-folder parent in a knowledge base is rejected before insert", func(t *testing.T) {
		content := "not a folder"
		_, err := app.CreateDocumentFromInput(ctx, newWorkspaceContext(), app.CreateDocumentInput{
			Content:         &content,
			EditorData:      ptr(validEditorJSON),
			KnowledgeBaseID: "kb_ws1",
			ParentID:        "docs_bob_public_page",
			Title:           "Not A Folder",
		})
		requireAppErrorKind(
			t, err, app.ErrorKindBadRequest, string(core.DocumentParentNotFolder),
		)
		assertNoNewDocument(t)
	})

	t.Run("self parent is rejected before update", func(t *testing.T) {
		before := loadDocumentRow(t, "docs_root_folder_ws1")
		_, err := app.UpdateDocumentFromInput(ctx, newWorkspaceContext(), app.UpdateDocumentInput{
			ID:       "docs_root_folder_ws1",
			ParentID: app.StringValue("docs_root_folder_ws1"),
		})
		requireAppErrorKind(
			t, err, app.ErrorKindBadRequest, string(core.DocumentParentSelf),
		)
		after := loadDocumentRow(t, "docs_root_folder_ws1")
		requireNullString(t, after.ParentID)
		if !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("updated_at changed from %v to %v", before.UpdatedAt, after.UpdatedAt)
		}
		assertNoNewDocument(t)
	})

	t.Run("ancestor cycle is rejected before update", func(t *testing.T) {
		before := loadDocumentRow(t, "docs_root_folder_ws1")
		_, err := app.UpdateDocumentFromInput(ctx, newWorkspaceContext(), app.UpdateDocumentInput{
			ID:       "docs_root_folder_ws1",
			ParentID: app.StringValue("docs_child_folder_ws1"),
		})
		requireAppErrorKind(
			t, err, app.ErrorKindBadRequest, string(core.DocumentParentCycle),
		)
		after := loadDocumentRow(t, "docs_root_folder_ws1")
		requireNullString(t, after.ParentID)
		if !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("updated_at changed from %v to %v", before.UpdatedAt, after.UpdatedAt)
		}
		assertNoNewDocument(t)
	})

	t.Run("cross-workspace update leaves the row untouched", func(t *testing.T) {
		before := loadDocumentRow(t, "docs_ws2_doc")
		content := "alice overwrite"
		title := "Alice Overwrite"
		_, err := app.UpdateDocumentFromInput(ctx, newWorkspaceContext(), app.UpdateDocumentInput{
			ID:         "docs_ws2_doc",
			Content:    &content,
			EditorData: ptr(validEditorJSON),
			Title:      &title,
		})
		if err == nil {
			t.Fatal("cross-workspace update returned nil error")
		}
		if !app.IsInternal(err) {
			t.Fatalf("cross-workspace update error = %v, want INTERNAL", err)
		}
		after := loadDocumentRow(t, "docs_ws2_doc")
		requireStringValue(t, after.Content, "carol original")
		requireStringValue(t, after.Title, "Carol Doc")
		if !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("updated_at changed from %v to %v", before.UpdatedAt, after.UpdatedAt)
		}
	})

	t.Run("cross-user personal parent is rejected before insert", func(t *testing.T) {
		personalCtx := newWriteContext(app.Actor{UserID: "alice"}, nil, nil)
		content := "personal cross user"
		_, err := app.CreateDocumentFromInput(ctx, personalCtx, app.CreateDocumentInput{
			Content:    &content,
			EditorData: ptr(validEditorJSON),
			ParentID:   "bob-folder",
			Title:      "Personal Cross User",
		})
		requireAppErrorKind(
			t, err, app.ErrorKindBadRequest, string(core.DocumentParentNotFound),
		)
		assertNoNewDocument(t)
	})

	t.Run("cross-user personal update leaves the row untouched", func(t *testing.T) {
		personalCtx := newWriteContext(app.Actor{UserID: "alice"}, nil, nil)
		before := loadDocumentRow(t, "docs_bob_personal_doc")
		content := "alice overwrite"
		_, err := app.UpdateDocumentFromInput(ctx, personalCtx, app.UpdateDocumentInput{
			ID:         "docs_bob_personal_doc",
			Content:    &content,
			EditorData: ptr(validEditorJSON),
		})
		if err == nil || !app.IsInternal(err) {
			t.Fatalf("cross-user update error = %v, want INTERNAL", err)
		}
		after := loadDocumentRow(t, "docs_bob_personal_doc")
		requireStringValue(t, after.Content, "bob original")
		if !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("updated_at changed from %v to %v", before.UpdatedAt, after.UpdatedAt)
		}
	})
}
