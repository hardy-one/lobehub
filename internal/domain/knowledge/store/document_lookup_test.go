package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestDocumentStoreFindBySlug(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{
		ID: "file_share_slug", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")})
	carolWS2 := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")})

	created, err := alice.Create(ctx, store.CreateDocumentRecord{
		FileType: "article", Title: ptr("Slug title"), Description: ptr("Slug description"),
		Content: ptr("slug body"), Filename: ptr("slug.md"), Source: "https://example.com/slug",
		SourceType: "web", Metadata: map[string]any{"purpose": "slug"},
		EditorData:     map[string]any{"root": map[string]any{"type": "root"}},
		Pages:          []any{map[string]any{"text": "slug page"}},
		TotalCharCount: 9, TotalLineCount: 1,
		Slug: store.SetOptional(ptr("alice-slug")),
	})
	if err != nil {
		t.Fatalf("create alice slug doc: %v", err)
	}
	found, err := alice.FindBySlug(ctx, "alice-slug")
	if err != nil || found == nil {
		t.Fatalf("FindBySlug(alice-slug) = (%+v, %v)", found, err)
	}
	if found.ID != created.ID || found.Title != "Slug title" || found.Description != "Slug description" {
		t.Fatalf("FindBySlug fields = %+v", found)
	}
	if found.Content == nil || *found.Content != "slug body" {
		t.Fatalf("FindBySlug content = %v", found.Content)
	}
	if found.Filename != "slug.md" || found.Source != "https://example.com/slug" || found.SourceType != "web" {
		t.Fatalf("FindBySlug source fields = %+v", found)
	}
	if found.TotalCharCount != 9 || found.TotalLineCount != 1 || found.Slug != "alice-slug" {
		t.Fatalf("FindBySlug counts/slug = %+v", found)
	}
	requireJSONEqual(t, "FindBySlug metadata", found.Metadata, map[string]any{"purpose": "slug"})
	requireJSONEqual(t, "FindBySlug editorData", found.EditorData, map[string]any{"root": map[string]any{"type": "root"}})
	requireJSONEqual(t, "FindBySlug pages", found.Pages, []any{map[string]any{"text": "slug page"}})

	// The same slug is allowed for another user in personal mode; each caller
	// only finds their own row.
	insertDocument(t, documentFixture{
		ID: "bob_same_slug", UserID: "bob", Slug: "alice-slug", Content: ptr("bob body"),
		FileType: "article", Source: "bob", SourceType: "api",
	})
	if rec, err := alice.FindBySlug(ctx, "alice-slug"); err != nil || rec == nil || rec.ID != created.ID {
		t.Fatalf("alice FindBySlug = (%+v, %v), want alice doc", rec, err)
	}
	if rec, err := bob.FindBySlug(ctx, "alice-slug"); err != nil || rec == nil || rec.ID != "bob_same_slug" {
		t.Fatalf("bob FindBySlug = (%+v, %v), want bob doc", rec, err)
	}
	if rec, err := alice.FindBySlug(ctx, "missing-slug"); err != nil || rec != nil {
		t.Fatalf("FindBySlug(missing) = (%+v, %v), want nil/nil", rec, err)
	}

	// Workspace visibility: public rows are shared; private rows are creator-only.
	insertDocument(t, documentFixture{
		ID: "ws_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		Slug: "ws-public-slug", FileType: "article", Source: "ws", SourceType: "api", Content: ptr("public"),
	})
	insertDocument(t, documentFixture{
		ID: "ws_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		Slug: "ws-private-slug", FileType: "article", Source: "ws", SourceType: "api", Content: ptr("private"),
	})
	insertDocument(t, documentFixture{
		ID: "ws2_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
		Slug: "ws-public-slug", FileType: "article", Source: "ws2", SourceType: "api", Content: ptr("ws2"),
	})
	if rec, err := bobWS.FindBySlug(ctx, "ws-public-slug"); err != nil || rec == nil || rec.ID != "ws_public" {
		t.Fatalf("bob ws FindBySlug(public) = (%+v, %v)", rec, err)
	}
	if rec, err := bobWS.FindBySlug(ctx, "ws-private-slug"); err != nil || rec == nil || rec.ID != "ws_private" {
		t.Fatalf("bob ws FindBySlug(own private) = (%+v, %v)", rec, err)
	}
	if rec, err := aliceWS.FindBySlug(ctx, "ws-private-slug"); err != nil || rec != nil {
		t.Fatalf("alice ws FindBySlug(bob private) = (%+v, %v), want nil", rec, err)
	}
	if rec, err := carolWS2.FindBySlug(ctx, "ws-public-slug"); err != nil || rec == nil || rec.ID != "ws2_public" {
		t.Fatalf("carol ws2 FindBySlug(public) = (%+v, %v)", rec, err)
	}
	if rec, err := aliceWS.FindBySlug(ctx, "ws-public-slug"); err != nil || rec == nil || rec.ID != "ws_public" {
		t.Fatalf("alice ws FindBySlug(ws_1 public) = (%+v, %v)", rec, err)
	}
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if rec, err := publicAgent.FindBySlug(ctx, "ws-private-slug"); err != nil || rec != nil {
		t.Fatalf("public agent FindBySlug(private) = (%+v, %v), want nil", rec, err)
	}

	// Trashed rows, agentShare document provenance and agentShare file
	// provenance are all outside readScope.
	insertDocument(t, documentFixture{ID: "trashed_slug", UserID: "alice", Slug: "trashed-slug", IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{
		ID: "share_slug", UserID: "alice", Slug: "share-slug",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{
		ID: "share_file_slug", UserID: "alice", Slug: "share-file-slug", FileID: "file_share_slug",
	})
	for _, slug := range []string{"trashed-slug", "share-slug", "share-file-slug"} {
		if rec, err := alice.FindBySlug(ctx, slug); err != nil || rec != nil {
			t.Fatalf("FindBySlug(%q) = (%+v, %v), want nil/nil", slug, rec, err)
		}
	}

	// Injection-like slugs stay bound parameters.
	for _, slug := range []string{"' OR '1'='1", "alice-slug' --", "$1", "%", "缺失"} {
		if rec, err := alice.FindBySlug(ctx, slug); err != nil || rec != nil {
			t.Fatalf("FindBySlug(%q) = (%+v, %v), want nil/nil", slug, rec, err)
		}
	}
}

func TestDocumentStoreFindBySource(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{
		ID: "file_share_source", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")})
	carolWS2 := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")})

	url := "https://example.com/pull/1"
	webDoc, err := alice.Create(ctx, store.CreateDocumentRecord{
		FileType: "article", Source: url, SourceType: "web", Content: ptr("pr body"),
		Title: ptr("PR"),
	})
	if err != nil {
		t.Fatalf("create web source doc: %v", err)
	}
	apiDoc, err := alice.Create(ctx, store.CreateDocumentRecord{
		FileType: "article", Source: url, SourceType: "api", Content: ptr("api body"),
	})
	if err != nil {
		t.Fatalf("create api source doc: %v", err)
	}
	emptyDoc, err := alice.Create(ctx, store.CreateDocumentRecord{
		FileType: "article", Source: "https://example.com/empty", SourceType: "web",
	})
	if err != nil {
		t.Fatalf("create empty source doc: %v", err)
	}
	blankDoc, err := alice.Create(ctx, store.CreateDocumentRecord{
		FileType: "article", Source: "https://example.com/blank", SourceType: "web",
		Content: ptr(""),
	})
	if err != nil {
		t.Fatalf("create blank source doc: %v", err)
	}

	found, err := alice.FindBySource(ctx, url, "web")
	if err != nil || found == nil {
		t.Fatalf("FindBySource(web) = (%+v, %v)", found, err)
	}
	if found.ID != webDoc.ID || found.Content == nil || *found.Content != "pr body" {
		t.Fatalf("FindBySource(web) = %+v", found)
	}
	found, err = alice.FindBySource(ctx, url, "api")
	if err != nil || found == nil || found.ID != apiDoc.ID || found.Content == nil || *found.Content != "api body" {
		t.Fatalf("FindBySource(api) = (%+v, %v)", found, err)
	}
	// SQL NULL content stays nil, distinct from an empty body.
	found, err = alice.FindBySource(ctx, "https://example.com/empty", "web")
	if err != nil || found == nil || found.ID != emptyDoc.ID || found.Content != nil {
		t.Fatalf("FindBySource(NULL content) = (%+v, %v)", found, err)
	}
	// An empty body stays a non-nil pointer, distinct from SQL NULL.
	found, err = alice.FindBySource(ctx, "https://example.com/blank", "web")
	if err != nil || found == nil || found.ID != blankDoc.ID || found.Content == nil || *found.Content != "" {
		t.Fatalf("FindBySource(empty content) = (%+v, %v)", found, err)
	}
	if found, err := alice.FindBySource(ctx, url, "topic"); err != nil || found != nil {
		t.Fatalf("FindBySource(wrong type) = (%+v, %v), want nil", found, err)
	}
	if found, err := alice.FindBySource(ctx, "missing", "web"); err != nil || found != nil {
		t.Fatalf("FindBySource(missing) = (%+v, %v), want nil", found, err)
	}

	// Personal and workspace scopes are isolated by user/workspace.
	if found, err := bob.FindBySource(ctx, url, "web"); err != nil || found != nil {
		t.Fatalf("bob FindBySource(alice personal) = (%+v, %v), want nil", found, err)
	}
	if found, err := aliceWS.FindBySource(ctx, url, "web"); err != nil || found != nil {
		t.Fatalf("alice ws FindBySource(personal) = (%+v, %v), want nil", found, err)
	}

	insertDocument(t, documentFixture{
		ID: "ws_public_source", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		Source: "https://example.com/ws", SourceType: "web", Content: ptr("ws public"),
	})
	insertDocument(t, documentFixture{
		ID: "ws_private_source", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		Source: "https://example.com/private", SourceType: "web", Content: ptr("ws private"),
	})
	insertDocument(t, documentFixture{
		ID: "ws2_source", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
		Source: "https://example.com/ws", SourceType: "web", Content: ptr("ws2"),
	})
	if found, err := bobWS.FindBySource(ctx, "https://example.com/ws", "web"); err != nil || found == nil || found.ID != "ws_public_source" {
		t.Fatalf("bob ws FindBySource(public) = (%+v, %v)", found, err)
	}
	if found, err := bobWS.FindBySource(ctx, "https://example.com/private", "web"); err != nil || found == nil || found.ID != "ws_private_source" {
		t.Fatalf("bob ws FindBySource(own private) = (%+v, %v)", found, err)
	}
	if found, err := aliceWS.FindBySource(ctx, "https://example.com/private", "web"); err != nil || found != nil {
		t.Fatalf("alice ws FindBySource(bob private) = (%+v, %v), want nil", found, err)
	}
	if found, err := carolWS2.FindBySource(ctx, "https://example.com/ws", "web"); err != nil || found == nil || found.ID != "ws2_source" {
		t.Fatalf("carol ws2 FindBySource = (%+v, %v)", found, err)
	}
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if found, err := publicAgent.FindBySource(ctx, "https://example.com/private", "web"); err != nil || found != nil {
		t.Fatalf("public agent FindBySource(private) = (%+v, %v), want nil", found, err)
	}

	// Trashed and agent-share rows are excluded.
	insertDocument(t, documentFixture{
		ID: "trashed_source", UserID: "alice", Source: "https://example.com/trashed", SourceType: "web",
		IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "share_source", UserID: "alice", Source: "https://example.com/share", SourceType: "web",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{
		ID: "share_file_source", UserID: "alice", Source: "https://example.com/share-file", SourceType: "web",
		FileID: "file_share_source",
	})
	for _, source := range []string{
		"https://example.com/trashed", "https://example.com/share", "https://example.com/share-file",
		"' OR '1'='1", "$1",
	} {
		if found, err := alice.FindBySource(ctx, source, "web"); err != nil || found != nil {
			t.Fatalf("FindBySource(%q) = (%+v, %v), want nil/nil", source, found, err)
		}
	}
}

func TestDocumentStoreFindByFileID(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{ID: "file_plain", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "file_placeholder_only", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "file_share_obj", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertFileRow(t, fileFixture{
		ID: "file_share_null", UserID: "alice",
		Metadata: map[string]any{"agentShare": nil},
	})
	insertFileRow(t, fileFixture{
		ID: "file_share_false", UserID: "alice",
		Metadata: map[string]any{"agentShare": false},
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")})
	carolWS2 := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")})

	oldest := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := oldest.Add(24 * time.Hour)
	older := oldest.Add(-24 * time.Hour)
	evenOlder := older.Add(-24 * time.Hour)

	// Two placeholders sort before the real rows; they must be skipped.
	insertDocument(t, documentFixture{
		ID: "placeholder_empty", UserID: "alice", FileID: "file_plain",
		SourceType: "file", FileType: "text/markdown", Content: ptr(""), CreatedAt: &evenOlder,
		Source: "file_plain",
	})
	insertDocument(t, documentFixture{
		ID: "placeholder_null", UserID: "alice", FileID: "file_plain",
		SourceType: "file", FileType: "text/markdown", Content: nil, CreatedAt: &older,
		Source: "file_plain",
	})
	insertDocument(t, documentFixture{
		ID: "oldest_real", UserID: "alice", FileID: "file_plain",
		SourceType: "file", FileType: "custom/document", Content: ptr("oldest body"), CreatedAt: &oldest,
		Source: "file_plain", Title: "Oldest", Filename: "oldest.md",
	})
	insertDocument(t, documentFixture{
		ID: "newer_real", UserID: "alice", FileID: "file_plain",
		SourceType: "file", FileType: "custom/document", Content: ptr("newer body"), CreatedAt: &newer,
		Source: "file_plain",
	})
	// A non-file source with empty content is not a file-backed placeholder.
	insertDocument(t, documentFixture{
		ID: "web_empty", UserID: "alice", FileID: "file_plain",
		SourceType: "web", FileType: "text/markdown", Content: ptr(""), CreatedAt: &newer,
		Source: "https://example.com/file-page",
	})

	found, err := alice.FindByFileID(ctx, "file_plain")
	if err != nil || found == nil {
		t.Fatalf("FindByFileID(file_plain) = (%+v, %v)", found, err)
	}
	if found.ID != "oldest_real" || found.Content == nil || *found.Content != "oldest body" {
		t.Fatalf("FindByFileID = %+v, want oldest_real", found)
	}
	if found.Title != "Oldest" || found.Filename != "oldest.md" || found.FileID != "file_plain" ||
		found.SourceType != "file" || found.FileType != "custom/document" {
		t.Fatalf("FindByFileID full fields = %+v", found)
	}

	// Tie-break by id ascending when created_at equals.
	tie := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	insertFileRow(t, fileFixture{ID: "file_tie", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "document-tie-b", UserID: "alice", FileID: "file_tie",
		SourceType: "file", FileType: "custom/document", Content: ptr("b"), CreatedAt: &tie,
	})
	insertDocument(t, documentFixture{
		ID: "document-tie-a", UserID: "alice", FileID: "file_tie",
		SourceType: "file", FileType: "custom/document", Content: ptr("a"), CreatedAt: &tie,
	})
	if found, err := alice.FindByFileID(ctx, "file_tie"); err != nil || found == nil || found.ID != "document-tie-a" {
		t.Fatalf("FindByFileID tie = (%+v, %v), want document-tie-a", found, err)
	}

	// A parse cache with custom/document is not a placeholder even when empty;
	// a lone placeholder yields no match.
	insertDocument(t, documentFixture{
		ID: "placeholder_only", UserID: "alice", FileID: "file_placeholder_only",
		SourceType: "file", FileType: "text/markdown", Content: ptr(""), CreatedAt: &evenOlder,
	})
	if found, err := alice.FindByFileID(ctx, "file_placeholder_only"); err != nil || found != nil {
		t.Fatalf("lone placeholder FindByFileID = (%+v, %v), want nil", found, err)
	}
	insertDocument(t, documentFixture{
		ID: "empty_parse_cache", UserID: "alice", FileID: "file_placeholder_only",
		SourceType: "file", FileType: "custom/document", Content: ptr(""), CreatedAt: &older,
	})
	if found, err := alice.FindByFileID(ctx, "file_placeholder_only"); err != nil || found == nil || found.ID != "empty_parse_cache" {
		t.Fatalf("empty parse cache FindByFileID = (%+v, %v), want empty_parse_cache", found, err)
	}

	// Ordinary file access scope excludes files whose metadata carries an
	// agentShare key (any value), but does not filter document metadata in this
	// baseline method.
	for _, fileID := range []string{"file_share_obj", "file_share_null", "file_share_false"} {
		insertDocument(t, documentFixture{
			ID: "doc_" + fileID, UserID: "alice", FileID: fileID,
			SourceType: "file", FileType: "custom/document", Content: ptr("share body"),
		})
		if found, err := alice.FindByFileID(ctx, fileID); err != nil || found != nil {
			t.Fatalf("FindByFileID(agent-share %s) = (%+v, %v), want nil", fileID, found, err)
		}
	}
	insertFileRow(t, fileFixture{ID: "file_doc_share_meta", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "doc_share_meta", UserID: "alice", FileID: "file_doc_share_meta",
		SourceType: "file", FileType: "custom/document", Content: ptr("body"),
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	if found, err := alice.FindByFileID(ctx, "file_doc_share_meta"); err != nil || found == nil || found.ID != "doc_share_meta" {
		t.Fatalf("FindByFileID(document agentShare metadata) = (%+v, %v), want doc_share_meta", found, err)
	}

	// Scope isolation and visibility.
	insertFileRow(t, fileFixture{ID: "file_scoped", UserID: "bob"})
	insertDocument(t, documentFixture{
		ID: "bob_personal_file", UserID: "bob", FileID: "file_scoped",
		SourceType: "file", FileType: "custom/document", Content: ptr("bob personal"),
	})
	if found, err := alice.FindByFileID(ctx, "file_scoped"); err != nil || found != nil {
		t.Fatalf("alice FindByFileID(bob personal) = (%+v, %v), want nil", found, err)
	}
	if found, err := bob.FindByFileID(ctx, "file_scoped"); err != nil || found == nil || found.ID != "bob_personal_file" {
		t.Fatalf("bob FindByFileID(own personal) = (%+v, %v)", found, err)
	}

	insertFileRow(t, fileFixture{ID: "file_ws", UserID: "alice"})
	wsOldest := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	wsNewer := wsOldest.Add(time.Hour)
	insertDocument(t, documentFixture{
		ID: "ws_public_file", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileID: "file_ws", SourceType: "file", FileType: "custom/document", Content: ptr("ws public"),
		CreatedAt: &wsOldest,
	})
	insertDocument(t, documentFixture{
		ID: "ws_private_file", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileID: "file_ws", SourceType: "file", FileType: "custom/document", Content: ptr("ws private"),
		CreatedAt: &wsNewer,
	})
	if found, err := bobWS.FindByFileID(ctx, "file_ws"); err != nil || found == nil || found.ID != "ws_public_file" {
		t.Fatalf("bob ws FindByFileID(public) = (%+v, %v)", found, err)
	}
	// Verify alice cannot see bob's private row when it is the only candidate.
	insertFileRow(t, fileFixture{ID: "file_ws_private", UserID: "bob"})
	insertDocument(t, documentFixture{
		ID: "ws_only_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileID: "file_ws_private", SourceType: "file", FileType: "custom/document", Content: ptr("secret"),
	})
	if found, err := aliceWS.FindByFileID(ctx, "file_ws_private"); err != nil || found != nil {
		t.Fatalf("alice ws FindByFileID(bob private) = (%+v, %v), want nil", found, err)
	}
	if found, err := carolWS2.FindByFileID(ctx, "file_ws"); err != nil || found != nil {
		t.Fatalf("carol ws2 FindByFileID(ws_1) = (%+v, %v), want nil", found, err)
	}
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if found, err := publicAgent.FindByFileID(ctx, "file_ws_private"); err != nil || found != nil {
		t.Fatalf("public agent FindByFileID(private) = (%+v, %v), want nil", found, err)
	}

	// Trashed rows are invisible.
	insertFileRow(t, fileFixture{ID: "file_trashed", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "trashed_file_doc", UserID: "alice", FileID: "file_trashed",
		SourceType: "file", FileType: "custom/document", Content: ptr("trashed"),
		IsDeleted: boolPtr(true),
	})
	if found, err := alice.FindByFileID(ctx, "file_trashed"); err != nil || found != nil {
		t.Fatalf("FindByFileID(trashed) = (%+v, %v), want nil", found, err)
	}

	for _, fileID := range []string{"missing-file", "' OR '1'='1", "$1", "文件"} {
		if found, err := alice.FindByFileID(ctx, fileID); err != nil || found != nil {
			t.Fatalf("FindByFileID(%q) = (%+v, %v), want nil/nil", fileID, found, err)
		}
	}
}

func TestDocumentStoreWriteAPINilDB(t *testing.T) {
	ctx := testContext(t)
	var nilStore *store.DocumentStore
	nilDB := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"})

	checks := []struct {
		name string
		call func(s *store.DocumentStore) error
	}{
		{"FindBySlug", func(s *store.DocumentStore) error { _, err := s.FindBySlug(ctx, "x"); return err }},
		{"FindBySource", func(s *store.DocumentStore) error { _, err := s.FindBySource(ctx, "x", "web"); return err }},
		{"FindByFileID", func(s *store.DocumentStore) error { _, err := s.FindByFileID(ctx, "x"); return err }},
		{"FindOrCreateFolder", func(s *store.DocumentStore) error {
			_, err := s.FindOrCreateFolder(ctx, "x", nil)
			return err
		}},
		{"Create", func(s *store.DocumentStore) error {
			_, err := s.Create(ctx, store.CreateDocumentRecord{})
			return err
		}},
		{"Update", func(s *store.DocumentStore) error {
			_, err := s.Update(ctx, "x", store.DocumentUpdate{})
			return err
		}},
		{"SyncFromFile", func(s *store.DocumentStore) error {
			_, err := s.SyncFromFile(ctx, "f", store.SyncFromFilePatch{Name: store.SetOptional("n")})
			return err
		}},
		{"Delete", func(s *store.DocumentStore) error { _, err := s.Delete(ctx, "x"); return err }},
		{"DeleteAll", func(s *store.DocumentStore) error { _, err := s.DeleteAll(ctx); return err }},
	}
	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(nilStore); !errors.Is(err, store.ErrNilDB) {
				t.Fatalf("nil store %s error = %v, want ErrNilDB", tc.name, err)
			}
			if err := tc.call(nilDB); !errors.Is(err, store.ErrNilDB) {
				t.Fatalf("nil db %s error = %v, want ErrNilDB", tc.name, err)
			}
		})
	}
}

func TestDocumentStoreWriteSQLInjectionAndSpecialCharacters(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_' OR '1'='1", "alice")
	insertFileRow(t, fileFixture{ID: "file; DROP TABLE documents; --", UserID: "alice"})

	ctx := testContext(t)
	weird := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_' OR '1'='1"),
	})

	name := "folder'); DROP TABLE documents; --"
	folder, err := weird.FindOrCreateFolder(ctx, name, nil)
	if err != nil {
		t.Fatalf("FindOrCreateFolder(weird name): %v", err)
	}
	if folder.Filename != name || folder.Title != name {
		t.Fatalf("weird folder = %+v", folder)
	}
	again, err := weird.FindOrCreateFolder(ctx, name, nil)
	if err != nil || again.ID != folder.ID {
		t.Fatalf("weird folder repeat = (%+v, %v)", again, err)
	}

	slug := "slug' OR '1'='1; --"
	source := "https://example.com/%_' OR '1'='1\n$1"
	created, err := weird.Create(ctx, store.CreateDocumentRecord{
		FileType: "article", Title: ptr("title'); DROP TABLE documents; --"),
		Content: ptr("line1\n$1 % _ üñï 文档"), Source: source, SourceType: "web",
		FileID:   ptr("file; DROP TABLE documents; --"),
		Metadata: map[string]any{"k' OR '1'='1": "v"},
		Slug:     store.SetOptional(ptr(slug)),
	})
	if err != nil {
		t.Fatalf("weird create: %v", err)
	}
	if rec, err := weird.FindBySlug(ctx, slug); err != nil || rec == nil || rec.ID != created.ID {
		t.Fatalf("FindBySlug(weird) = (%+v, %v)", rec, err)
	}
	if rec, err := weird.FindBySource(ctx, source, "web"); err != nil || rec == nil || rec.ID != created.ID {
		t.Fatalf("FindBySource(weird) = (%+v, %v)", rec, err)
	}
	if rec, err := weird.FindByFileID(ctx, "file; DROP TABLE documents; --"); err != nil || rec == nil || rec.ID != created.ID {
		t.Fatalf("FindByFileID(weird) = (%+v, %v)", rec, err)
	}
	if rec, err := weird.FindBySlug(ctx, "' OR '1'='1"); err != nil || rec != nil {
		t.Fatalf("FindBySlug(injection) = (%+v, %v), want nil", rec, err)
	}
	if ts, err := weird.Update(ctx, created.ID, store.DocumentUpdate{
		Title: store.SetOptional(ptr("updated' -- $1")),
	}); err != nil || ts == nil {
		t.Fatalf("Update(weird) = (%v, %v)", ts, err)
	}
	var count int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM documents`).Scan(&count); err != nil {
		t.Fatalf("documents table unreadable after injection probes: %v", err)
	}
	if count != 2 {
		t.Fatalf("documents count = %d, want 2 (folder + document)", count)
	}
	// A literal '%' or '_' in a lookup must not act as a wildcard.
	if rec, err := weird.FindBySlug(ctx, "slug"); err != nil || rec != nil {
		t.Fatalf("FindBySlug wildcard prefix = (%+v, %v), want nil", rec, err)
	}
	if strings.Contains(created.Metadata["k' OR '1'='1"].(string), "hacked") {
		t.Fatalf("unexpected metadata mutation")
	}
}
