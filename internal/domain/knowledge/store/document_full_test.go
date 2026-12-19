package store_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestDocumentStoreFindByIDFull(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{
		ID: "file_share", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertFileRow(t, fileFixture{ID: "file_1", UserID: "alice", WorkspaceID: ptr("ws_1")})

	createdAt := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(2 * time.Hour)
	accessedAt := createdAt.Add(3 * time.Hour)
	content := "full body text"
	editorData := map[string]any{
		"root": map[string]any{
			"type":    "root",
			"version": float64(1),
			"children": []any{
				map[string]any{"type": "text", "text": "hello", "version": float64(1)},
			},
		},
	}
	pages := []any{map[string]any{"text": "page one"}}
	metadata := map[string]any{"purpose": "full-read", "nested": map[string]any{"k": "v"}}

	insertDocument(t, documentFixture{
		ID: "folder_1", UserID: "alice", WorkspaceID: ptr("ws_1"), FileType: "custom/folder",
	})
	insertDocument(t, documentFixture{
		ID: "alice_ws_full", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileType: "article", Title: "Full title", Description: "Full description",
		Content: &content, Filename: "full.md", ParentID: "folder_1", FileID: "file_1",
		Slug: "full-slug", Source: "https://example.com/full", SourceType: "web",
		ClientID: "client_1", CreatedByAgentID: "agent_1",
		Metadata: metadata, EditorData: editorData, Pages: pages,
		TotalCharCount: 15, TotalLineCount: 2,
		AccessedAt: &accessedAt, CreatedAt: &createdAt, UpdatedAt: &updatedAt,
	})
	insertDocument(t, documentFixture{
		ID: "alice_personal_full", UserID: "alice", Visibility: "private",
		FileType: "article", Title: "Personal", Content: &content, EditorData: editorData,
	})
	emptyContent := ""
	insertDocument(t, documentFixture{
		ID: "alice_empty_content", UserID: "alice", Content: &emptyContent,
	})
	insertDocument(t, documentFixture{
		ID: "bob_ws_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		Title: "Bob private", Content: &content,
	})
	insertDocument(t, documentFixture{
		ID: "bob_personal", UserID: "bob", Title: "Bob personal", Content: &content,
	})
	insertDocument(t, documentFixture{
		ID: "carol_ws2", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
		Title: "Carol ws2", Content: &content,
	})
	insertDocument(t, documentFixture{
		ID: "alice_trashed", UserID: "alice", IsDeleted: boolPtr(true), Content: &content,
	})
	insertDocument(t, documentFixture{
		ID: "alice_share_metadata", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}}, Content: &content,
	})
	insertDocument(t, documentFixture{
		ID: "alice_share_file", UserID: "alice", FileID: "file_share", Content: &content,
	})

	ctx := testContext(t)
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	alicePersonal := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	full, err := aliceWS.FindByIDFull(ctx, "alice_ws_full")
	if err != nil {
		t.Fatalf("FindByIDFull(alice_ws_full): %v", err)
	}
	if full == nil {
		t.Fatal("FindByIDFull(alice_ws_full) = nil")
	}
	if full.ID != "alice_ws_full" || full.KnowledgeBaseID != "" || full.ParentID != "folder_1" ||
		full.FileID != "file_1" || full.FileType != "article" || full.UserID != "alice" ||
		full.WorkspaceID != "ws_1" || full.Visibility != "public" ||
		full.Title != "Full title" || full.Description != "Full description" ||
		full.Filename != "full.md" || full.Source != "https://example.com/full" ||
		full.SourceType != "web" || full.ClientID != "client_1" ||
		full.CreatedByAgentID != "agent_1" || full.Slug != "full-slug" ||
		full.TotalCharCount != 15 || full.TotalLineCount != 2 ||
		full.SoftDeleted || full.DeletedAt != nil {
		t.Fatalf("FindByIDFull fields = %+v", full)
	}
	if full.Content == nil || *full.Content != content {
		t.Fatalf("FindByIDFull content = %v, want %q", full.Content, content)
	}
	requireJSONEqual(t, "FindByIDFull metadata", full.Metadata, metadata)
	requireJSONEqual(t, "FindByIDFull editorData", full.EditorData, editorData)
	requireJSONEqual(t, "FindByIDFull pages", full.Pages, pages)
	if !full.AccessedAt.Equal(accessedAt) || !full.CreatedAt.Equal(createdAt) || !full.UpdatedAt.Equal(updatedAt) {
		t.Fatalf("FindByIDFull timestamps = %v/%v/%v", full.AccessedAt, full.CreatedAt, full.UpdatedAt)
	}

	// The existing summary contract is untouched.
	summary, err := aliceWS.FindByID(ctx, "alice_ws_full")
	if err != nil || summary == nil {
		t.Fatalf("FindByID(summary) = (%+v, %v)", summary, err)
	}
	if summary.Content != nil || summary.EditorData != nil || summary.Pages != nil {
		t.Fatalf("FindByID summary unexpectedly populated body: %+v", summary)
	}

	// SQL empty string is preserved as a non-nil pointer.
	empty, err := alicePersonal.FindByIDFull(ctx, "alice_empty_content")
	if err != nil || empty == nil {
		t.Fatalf("FindByIDFull(empty) = (%+v, %v)", empty, err)
	}
	if empty.Content == nil || *empty.Content != "" {
		t.Fatalf("empty content = %v, want pointer to \"\"", empty.Content)
	}

	// Workspace public row visible to another member; private row hidden;
	// own private visible; personal/workspace and workspace/workspace isolated.
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	if rec, err := bobWS.FindByIDFull(ctx, "alice_ws_full"); err != nil || rec == nil {
		t.Fatalf("bob ws FindByIDFull(public) = (%+v, %v)", rec, err)
	}
	if rec, err := aliceWS.FindByIDFull(ctx, "bob_ws_private"); err != nil || rec != nil {
		t.Fatalf("alice ws FindByIDFull(bob private) = (%+v, %v), want nil", rec, err)
	}
	if rec, err := bobWS.FindByIDFull(ctx, "bob_ws_private"); err != nil || rec == nil {
		t.Fatalf("bob ws FindByIDFull(own private) = (%+v, %v)", rec, err)
	}
	if rec, err := aliceWS.FindByIDFull(ctx, "alice_personal_full"); err != nil || rec != nil {
		t.Fatalf("alice ws FindByIDFull(personal) = (%+v, %v), want nil", rec, err)
	}
	if rec, err := alicePersonal.FindByIDFull(ctx, "alice_ws_full"); err != nil || rec != nil {
		t.Fatalf("alice personal FindByIDFull(workspace) = (%+v, %v), want nil", rec, err)
	}
	if rec, err := alicePersonal.FindByIDFull(ctx, "alice_personal_full"); err != nil || rec == nil {
		t.Fatalf("alice personal FindByIDFull(own) = (%+v, %v)", rec, err)
	}
	if rec, err := aliceWS.FindByIDFull(ctx, "carol_ws2"); err != nil || rec != nil {
		t.Fatalf("alice ws1 FindByIDFull(ws2) = (%+v, %v), want nil", rec, err)
	}
	if rec, err := bobWS.FindByIDFull(ctx, "bob_personal"); err != nil || rec != nil {
		t.Fatalf("bob ws FindByIDFull(bob personal) = (%+v, %v), want nil", rec, err)
	}
	bobPersonal := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	if rec, err := bobPersonal.FindByIDFull(ctx, "alice_personal_full"); err != nil || rec != nil {
		t.Fatalf("bob personal FindByIDFull(alice) = (%+v, %v), want nil", rec, err)
	}

	// Soft-deleted, agentShare provenance and missing rows are hidden.
	for _, id := range []string{"alice_trashed", "alice_share_metadata", "alice_share_file", "missing"} {
		if rec, err := alicePersonal.FindByIDFull(ctx, id); err != nil || rec != nil {
			t.Fatalf("alicePersonal FindByIDFull(%q) = (%+v, %v), want nil", id, rec, err)
		}
	}

	// IncludeTrashed skips only the soft-delete gate.
	withTrashed := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", IncludeTrashed: true,
	})
	trashed, err := withTrashed.FindByIDFull(ctx, "alice_trashed")
	if err != nil || trashed == nil || !trashed.SoftDeleted {
		t.Fatalf("IncludeTrashed FindByIDFull(trashed) = (%+v, %v)", trashed, err)
	}

	// Nil DB returns ErrNilDB.
	var nilStore *store.DocumentStore
	if _, err := nilStore.FindByIDFull(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"}).
		FindByIDFull(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}

	// A JSON null editor_data/pages stays nil while metadata object stays a map.
	insertDocument(t, documentFixture{ID: "alice_null_json", UserID: "alice"})
	nullJSON, err := alicePersonal.FindByIDFull(ctx, "alice_null_json")
	if err != nil || nullJSON == nil {
		t.Fatalf("FindByIDFull(null json) = (%+v, %v)", nullJSON, err)
	}
	if nullJSON.EditorData != nil || nullJSON.Pages != nil || !reflect.DeepEqual(nullJSON.Metadata, map[string]any(nil)) {
		t.Fatalf("null json fields = editor:%#v pages:%#v metadata:%#v", nullJSON.EditorData, nullJSON.Pages, nullJSON.Metadata)
	}
}
