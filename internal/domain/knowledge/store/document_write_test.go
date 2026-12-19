package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireJSONEqual(t *testing.T, label string, got, want any) {
	t.Helper()
	normalize := func(value any) any {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("%s marshal: %v", label, err)
		}
		var decoded any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("%s unmarshal: %v", label, err)
		}
		return decoded
	}
	if !reflect.DeepEqual(normalize(got), normalize(want)) {
		t.Fatalf("%s = %#v, want %#v", label, got, want)
	}
}

func requireWriteKind(t *testing.T, err error, kind store.WriteErrorKind, sentinel error) *store.WriteError {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want %s", kind)
	}
	var writeErr *store.WriteError
	if !errors.As(err, &writeErr) {
		t.Fatalf("error %v (%T) is not *store.WriteError", err, err)
	}
	if writeErr.Kind != kind {
		t.Fatalf("WriteError.Kind = %q, want %q (err=%v)", writeErr.Kind, kind, err)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("errors.Is(%v, %v) = false", err, sentinel)
	}
	return writeErr
}

func TestDocumentStoreFindOrCreateFolder(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})

	first, err := alice.FindOrCreateFolder(ctx, "bookmark", nil)
	if err != nil {
		t.Fatalf("FindOrCreateFolder: %v", err)
	}
	if !strings.HasPrefix(first.ID, "docs_") || len(first.ID) != len("docs_")+16 {
		t.Fatalf("folder id = %q, want docs_<16>", first.ID)
	}
	if first.FileType != store.DocumentFolderFileType || first.Filename != "bookmark" || first.Title != "bookmark" {
		t.Fatalf("folder fields = %+v", first)
	}
	if first.Source != "" || first.SourceType != "api" {
		t.Fatalf("folder source = %q/%q, want api/empty", first.SourceType, first.Source)
	}
	if first.TotalCharCount != 0 || first.TotalLineCount != 0 {
		t.Fatalf("folder counts = %d/%d, want 0/0", first.TotalCharCount, first.TotalLineCount)
	}
	if first.Content == nil || *first.Content != "" {
		t.Fatalf("folder content = %v, want pointer to empty string", first.Content)
	}
	if first.Visibility != "public" || first.UserID != "alice" || first.WorkspaceID != "" {
		t.Fatalf("folder ownership = %+v", first)
	}
	if first.ParentID != "" || first.Slug == "" {
		t.Fatalf("folder parent/slug = %q/%q", first.ParentID, first.Slug)
	}
	if first.CreatedAt.IsZero() || first.UpdatedAt.IsZero() || first.AccessedAt.IsZero() {
		t.Fatalf("folder timestamps = %+v", first)
	}

	again, err := alice.FindOrCreateFolder(ctx, "bookmark", nil)
	if err != nil {
		t.Fatalf("FindOrCreateFolder repeat: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("repeat folder id = %q, want %q", again.ID, first.ID)
	}

	root, err := alice.FindOrCreateFolder(ctx, "root", nil)
	if err != nil {
		t.Fatalf("create root folder: %v", err)
	}
	nested, err := alice.FindOrCreateFolder(ctx, "bookmark", &root.ID)
	if err != nil {
		t.Fatalf("create nested folder: %v", err)
	}
	if nested.ID == first.ID || nested.ParentID != root.ID {
		t.Fatalf("nested folder = %+v, want distinct id and parent %q", nested, root.ID)
	}
	nestedAgain, err := alice.FindOrCreateFolder(ctx, "bookmark", &root.ID)
	if err != nil {
		t.Fatalf("find nested folder again: %v", err)
	}
	if nestedAgain.ID != nested.ID {
		t.Fatalf("nested repeat id = %q, want %q", nestedAgain.ID, nested.ID)
	}
	emptyParent := ""
	rootAgain, err := alice.FindOrCreateFolder(ctx, "bookmark", &emptyParent)
	if err != nil {
		t.Fatalf("find root folder with empty parent: %v", err)
	}
	if rootAgain.ID != first.ID {
		t.Fatalf("empty parent lookup id = %q, want root %q", rootAgain.ID, first.ID)
	}

	bobFolder, err := bob.FindOrCreateFolder(ctx, "bookmark", nil)
	if err != nil {
		t.Fatalf("bob find or create folder: %v", err)
	}
	if bobFolder.ID == first.ID || bobFolder.UserID != "bob" {
		t.Fatalf("bob folder = %+v, want isolated from alice", bobFolder)
	}

	// Workspace visibility: a public folder is reused by another member, while
	// a private folder is invisible and produces a fresh caller-owned folder.
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})
	shared, err := aliceWS.FindOrCreateFolder(ctx, "shared", nil)
	if err != nil {
		t.Fatalf("alice ws folder: %v", err)
	}
	bobShared, err := bobWS.FindOrCreateFolder(ctx, "shared", nil)
	if err != nil {
		t.Fatalf("bob ws folder: %v", err)
	}
	if bobShared.ID != shared.ID || shared.WorkspaceID != "ws_1" || shared.Visibility != "public" {
		t.Fatalf("shared ws folder = alice %+v / bob %+v", shared, bobShared)
	}
	carolShared, err := carolWS2.FindOrCreateFolder(ctx, "shared", nil)
	if err != nil {
		t.Fatalf("carol ws2 folder: %v", err)
	}
	if carolShared.ID == shared.ID || carolShared.WorkspaceID != "ws_2" {
		t.Fatalf("carol ws2 folder = %+v, want isolated from ws_1", carolShared)
	}

	privateFolder := insertDocumentReturningID(t, documentFixture{
		ID: "alice_private_folder", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", FileType: store.DocumentFolderFileType,
		Filename: "secret", Title: "secret", Content: ptr(""),
	})
	bobSecret, err := bobWS.FindOrCreateFolder(ctx, "secret", nil)
	if err != nil {
		t.Fatalf("bob private-isolated folder: %v", err)
	}
	if bobSecret.ID == privateFolder || bobSecret.UserID != "bob" || bobSecret.Visibility != "public" {
		t.Fatalf("bob secret folder = %+v, want new public folder", bobSecret)
	}
	if removed, err := bobWS.Delete(ctx, bobSecret.ID); err != nil || removed != 1 {
		t.Fatalf("delete bob secret folder = (%d, %v)", removed, err)
	}
	aliceSecret, err := aliceWS.FindOrCreateFolder(ctx, "secret", nil)
	if err != nil {
		t.Fatalf("alice private folder lookup: %v", err)
	}
	if aliceSecret.ID != privateFolder {
		t.Fatalf("alice secret folder id = %q, want %q", aliceSecret.ID, privateFolder)
	}

	// Trashed and agent-share folders are outside readScope and never reused.
	insertDocument(t, documentFixture{
		ID: "trashed_folder", UserID: "alice", FileType: store.DocumentFolderFileType,
		Filename: "trashed", Title: "trashed", IsDeleted: boolPtr(true),
		DeletedAt: timePtr(-time.Hour),
	})
	trashedFolder, err := alice.FindOrCreateFolder(ctx, "trashed", nil)
	if err != nil {
		t.Fatalf("find or create trashed folder: %v", err)
	}
	if trashedFolder.ID == "trashed_folder" {
		t.Fatalf("FindOrCreateFolder reused a trashed folder")
	}
	insertDocument(t, documentFixture{
		ID: "share_folder", UserID: "alice", FileType: store.DocumentFolderFileType,
		Filename: "share", Title: "share",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	shareFolder, err := alice.FindOrCreateFolder(ctx, "share", nil)
	if err != nil {
		t.Fatalf("find or create agent-share folder: %v", err)
	}
	if shareFolder.ID == "share_folder" {
		t.Fatalf("FindOrCreateFolder reused an agent-share folder")
	}
}

func insertDocumentReturningID(t *testing.T, fixture documentFixture) string {
	t.Helper()
	insertDocument(t, fixture)
	return fixture.ID
}

func TestDocumentStoreCreateDefaultsAndScopes(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertFileRow(t, fileFixture{ID: "file_1", UserID: "alice"})
	insertKnowledgeBase(t, "kb_1", "alice", nil)

	ctx := testContext(t)
	alicePersonal := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	editorData := map[string]any{"root": map[string]any{"type": "root", "children": []any{map[string]any{"text": "body"}}}}
	pages := []any{map[string]any{"text": "page"}}
	metadata := map[string]any{
		"purpose": "ordinary",
		"nested":  map[string]any{"agentShare": map[string]any{"shareId": "keep-nested"}},
		"agentShare": map[string]any{
			"shareId": "forged", "topicId": "topic", "visitorUserId": "visitor",
		},
	}
	created, err := alicePersonal.Create(ctx, store.CreateDocumentRecord{
		FileType:        "article",
		Title:           ptr("Title"),
		Description:     ptr("Description"),
		Content:         ptr("body"),
		Filename:        ptr("title.md"),
		Source:          "https://example.com/a",
		SourceType:      "web",
		FileID:          ptr("file_1"),
		KnowledgeBaseID: ptr("kb_1"),
		Metadata:        metadata,
		EditorData:      editorData,
		Pages:           pages,
		TotalCharCount:  4,
		TotalLineCount:  1,
	})
	if err != nil {
		t.Fatalf("Create personal: %v", err)
	}
	if !strings.HasPrefix(created.ID, "docs_") || len(created.ID) != len("docs_")+16 {
		t.Fatalf("created id = %q, want docs_<16>", created.ID)
	}
	if created.Slug == "" || !strings.Contains(created.Slug, "-") {
		t.Fatalf("created slug = %q, want generated hyphenated slug", created.Slug)
	}
	if created.UserID != "alice" || created.WorkspaceID != "" {
		t.Fatalf("personal ownership = user %q workspace %q", created.UserID, created.WorkspaceID)
	}
	if created.Visibility != "public" {
		t.Fatalf("personal default visibility = %q, want public", created.Visibility)
	}
	if created.Title != "Title" || created.Description != "Description" || created.Filename != "title.md" {
		t.Fatalf("created scalar fields = %+v", created)
	}
	if created.Content == nil || *created.Content != "body" {
		t.Fatalf("created content = %v, want body", created.Content)
	}
	if created.Source != "https://example.com/a" || created.SourceType != "web" {
		t.Fatalf("created source = %+v", created)
	}
	if created.FileID != "file_1" || created.KnowledgeBaseID != "kb_1" || created.ParentID != "" {
		t.Fatalf("created links = %+v", created)
	}
	if created.TotalCharCount != 4 || created.TotalLineCount != 1 {
		t.Fatalf("created counts = %d/%d", created.TotalCharCount, created.TotalLineCount)
	}
	requireJSONEqual(t, "created metadata", created.Metadata, map[string]any{
		"purpose": "ordinary",
		"nested":  map[string]any{"agentShare": map[string]any{"shareId": "keep-nested"}},
	})
	requireJSONEqual(t, "created editorData", created.EditorData, editorData)
	requireJSONEqual(t, "created pages", created.Pages, pages)
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() || created.AccessedAt.IsZero() {
		t.Fatalf("created timestamps = %+v", created)
	}
	if _, ok := metadata["agentShare"]; !ok {
		t.Fatalf("Create mutated the caller metadata map: %#v", metadata)
	}

	// The generated insert returns what the baseline does: summary columns
	// from PostgreSQL plus body columns backfilled from the caller.
	bySlug, err := alicePersonal.FindBySlug(ctx, created.Slug)
	if err != nil || bySlug == nil {
		t.Fatalf("FindBySlug(created) = (%+v, %v)", bySlug, err)
	}
	if bySlug.ID != created.ID || bySlug.Content == nil || *bySlug.Content != "body" {
		t.Fatalf("stored document = %+v", bySlug)
	}
	requireJSONEqual(t, "stored metadata", bySlug.Metadata, created.Metadata)
	requireJSONEqual(t, "stored editorData", bySlug.EditorData, editorData)
	requireJSONEqual(t, "stored pages", bySlug.Pages, pages)
	if bySlug.CreatedAt.IsZero() || bySlug.UpdatedAt.IsZero() || bySlug.AccessedAt.IsZero() {
		t.Fatalf("stored timestamps = %+v", bySlug)
	}

	// agentShare-only metadata becomes an empty object, and NULL metadata stays
	// SQL NULL, matching stripAgentShareDocumentProvenance's JS behavior.
	onlyShare, err := alicePersonal.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "x", SourceType: "api",
		Metadata: map[string]any{"agentShare": false},
	})
	if err != nil {
		t.Fatalf("Create agentShare-only metadata: %v", err)
	}
	if onlyShare.Metadata == nil || len(onlyShare.Metadata) != 0 {
		t.Fatalf("agentShare-only metadata = %#v, want non-nil empty map", onlyShare.Metadata)
	}
	noMetadata, err := alicePersonal.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "x", SourceType: "api",
	})
	if err != nil {
		t.Fatalf("Create nil metadata: %v", err)
	}
	if noMetadata.Metadata != nil {
		t.Fatalf("nil metadata = %#v, want nil", noMetadata.Metadata)
	}
	var metadataISNull bool
	if err := testDB.QueryRowContext(ctx,
		`SELECT metadata IS NULL FROM documents WHERE id = $1`, noMetadata.ID).Scan(&metadataISNull); err != nil {
		t.Fatalf("check metadata NULL: %v", err)
	}
	if !metadataISNull {
		t.Fatalf("persisted metadata is not NULL")
	}

	// Workspace mode stores the normalized workspace id and defaults visibility
	// to public; an explicit private value is stored as given.
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("  ws_1  "),
	})
	publicDoc, err := aliceWS.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "ws", SourceType: "api",
	})
	if err != nil {
		t.Fatalf("Create workspace public: %v", err)
	}
	if publicDoc.WorkspaceID != "ws_1" || publicDoc.UserID != "alice" || publicDoc.Visibility != "public" {
		t.Fatalf("workspace public doc = %+v", publicDoc)
	}
	privateDoc, err := aliceWS.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "ws", SourceType: "api",
		Visibility: ptr("private"),
	})
	if err != nil {
		t.Fatalf("Create workspace private: %v", err)
	}
	if privateDoc.Visibility != "private" || privateDoc.WorkspaceID != "ws_1" {
		t.Fatalf("workspace private doc = %+v", privateDoc)
	}
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	if rec, err := bobWS.FindByID(ctx, publicDoc.ID); err != nil || rec == nil {
		t.Fatalf("bob FindByID(public) = (%+v, %v)", rec, err)
	}
	if rec, err := bobWS.FindByID(ctx, privateDoc.ID); err != nil || rec != nil {
		t.Fatalf("bob FindByID(alice private) = (%+v, %v), want nil", rec, err)
	}
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if rec, err := publicAgent.FindByID(ctx, privateDoc.ID); err != nil || rec != nil {
		t.Fatalf("public agent FindByID(private) = (%+v, %v), want nil", rec, err)
	}

	// Personal mode stores visibility as given but ignores it in reads.
	personalPrivate, err := alicePersonal.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "p", SourceType: "api",
		Visibility: ptr("private"),
	})
	if err != nil {
		t.Fatalf("Create personal private: %v", err)
	}
	if personalPrivate.Visibility != "private" || personalPrivate.WorkspaceID != "" {
		t.Fatalf("personal private doc = %+v", personalPrivate)
	}
	if rec, err := alicePersonal.FindByID(ctx, personalPrivate.ID); err != nil || rec == nil {
		t.Fatalf("owner FindByID(personal private) = (%+v, %v)", rec, err)
	}
	bobPersonal := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	if rec, err := bobPersonal.FindByID(ctx, personalPrivate.ID); err != nil || rec != nil {
		t.Fatalf("bob FindByID(alice personal private) = (%+v, %v), want nil", rec, err)
	}

	// Blank workspace options collapse to personal (buildWorkspacePayload).
	blankWorkspace := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})
	personalDoc, err := blankWorkspace.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "blank", SourceType: "api",
	})
	if err != nil {
		t.Fatalf("Create blank workspace: %v", err)
	}
	if personalDoc.WorkspaceID != "" {
		t.Fatalf("blank workspace created workspace_id %q", personalDoc.WorkspaceID)
	}

	// Explicit id/slug/timestamps are inserted verbatim; an explicit NULL slug
	// disables generated-slug defaulting.
	fixedCreated := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)
	fixedUpdated := fixedCreated.Add(2 * time.Hour)
	fixedAccessed := fixedCreated.Add(time.Hour)
	explicit, err := alicePersonal.Create(ctx, store.CreateDocumentRecord{
		ID: "docs_explicit", FileType: "custom/document", Source: "explicit", SourceType: "api",
		Slug:      store.SetOptional(ptr("explicit-slug")),
		CreatedAt: &fixedCreated, UpdatedAt: &fixedUpdated, AccessedAt: &fixedAccessed,
	})
	if err != nil {
		t.Fatalf("Create explicit: %v", err)
	}
	if explicit.ID != "docs_explicit" || explicit.Slug != "explicit-slug" {
		t.Fatalf("explicit id/slug = %+v", explicit)
	}
	if !explicit.CreatedAt.Equal(fixedCreated) || !explicit.UpdatedAt.Equal(fixedUpdated) ||
		!explicit.AccessedAt.Equal(fixedAccessed) {
		t.Fatalf("explicit timestamps = %+v", explicit)
	}
	nullSlug, err := alicePersonal.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "null-slug", SourceType: "api",
		Slug: store.ClearOptional[*string](),
	})
	if err != nil {
		t.Fatalf("Create null slug: %v", err)
	}
	if nullSlug.Slug != "" {
		t.Fatalf("null slug = %q, want empty", nullSlug.Slug)
	}

	// Explicit visibility public is accepted as-is.
	publicExplicit, err := aliceWS.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "public", SourceType: "api",
		Visibility: ptr("public"),
	})
	if err != nil || publicExplicit.Visibility != "public" {
		t.Fatalf("explicit public = (%+v, %v)", publicExplicit, err)
	}
}

func TestDocumentStoreCreateTypedErrors(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	ctx := testContext(t)
	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	// Missing foreign key -> typed reference violation without row values.
	_, err := s.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "fk", SourceType: "api",
		ParentID: ptr("missing-parent-value"),
	})
	writeErr := requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if writeErr.SQLState != "23503" {
		t.Fatalf("reference SQLState = %q, want 23503", writeErr.SQLState)
	}
	if strings.Contains(err.Error(), "missing-parent-value") {
		t.Fatalf("error leaks bound row value: %v", err)
	}

	// Duplicate slug for the same user -> typed conflict.
	if _, err := s.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "one", SourceType: "api",
		Slug: store.SetOptional(ptr("dup-slug")),
	}); err != nil {
		t.Fatalf("first slug create: %v", err)
	}
	_, err = s.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "two", SourceType: "api",
		Slug: store.SetOptional(ptr("dup-slug")),
	})
	writeErr = requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)
	if writeErr.SQLState != "23505" {
		t.Fatalf("conflict SQLState = %q, want 23505", writeErr.SQLState)
	}
	if strings.Contains(err.Error(), "dup-slug") {
		t.Fatalf("conflict error leaks bound row value: %v", err)
	}

	// Duplicate primary key -> typed conflict.
	if _, err := s.Create(ctx, store.CreateDocumentRecord{
		ID: "docs_dup_id", FileType: "custom/document", Source: "x", SourceType: "api",
	}); err != nil {
		t.Fatalf("first id create: %v", err)
	}
	_, err = s.Create(ctx, store.CreateDocumentRecord{
		ID: "docs_dup_id", FileType: "custom/document", Source: "y", SourceType: "api",
	})
	requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)

	// nil database and nil store.
	var nilStore *store.DocumentStore
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"}).
		Create(ctx, store.CreateDocumentRecord{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Create error = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.Create(ctx, store.CreateDocumentRecord{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Create error = %v, want ErrNilDB", err)
	}
}

func TestDocumentStoreUpdate(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{ID: "file_plain", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "file_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertKnowledgeBase(t, "kb_1", "alice", nil)

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})

	fixed := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	doc, err := alice.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Title: ptr("Before"), Filename: ptr("before.md"),
		Content: ptr("old"), Source: "update", SourceType: "api",
		TotalCharCount: 3, TotalLineCount: 1,
		CreatedAt: &fixed, UpdatedAt: &fixed,
	})
	if err != nil {
		t.Fatalf("create doc: %v", err)
	}

	folder, err := alice.FindOrCreateFolder(ctx, "target", nil)
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	updatedAt, err := alice.Update(ctx, doc.ID, store.DocumentUpdate{
		Title:           store.SetOptional(ptr("After")),
		Description:     store.SetOptional(ptr("Desc")),
		Filename:        store.SetOptional(ptr("after.md")),
		Content:         store.SetOptional(ptr("new body")),
		FileID:          store.SetOptional(ptr("file_plain")),
		KnowledgeBaseID: store.SetOptional(ptr("kb_1")),
		ParentID:        store.SetOptional(ptr(folder.ID)),
		TotalCharCount:  store.SetOptional(9),
		TotalLineCount:  store.SetOptional(2),
		EditorData:      store.SetOptionalAny(map[string]any{"root": map[string]any{"type": "root", "children": []any{}}}),
		Pages:           store.SetOptionalAny([]any{map[string]any{"text": "page"}}),
		Metadata:        store.SetOptional(map[string]any{"purpose": "update", "agentShare": map[string]any{"shareId": "forged"}}),
		Visibility:      store.SetOptional("private"), // must be ignored
		UpdatedAt:       store.SetOptional(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updatedAt == nil || !updatedAt.After(fixed) {
		t.Fatalf("Update returned updatedAt = %v, want after %v", updatedAt, fixed)
	}
	rec, err := alice.FindBySlug(ctx, doc.Slug)
	if err != nil || rec == nil {
		t.Fatalf("FindBySlug after update = (%+v, %v)", rec, err)
	}
	if rec.Title != "After" || rec.Description != "Desc" || rec.Filename != "after.md" {
		t.Fatalf("updated scalar fields = %+v", rec)
	}
	if rec.Content == nil || *rec.Content != "new body" {
		t.Fatalf("updated content = %v", rec.Content)
	}
	if rec.FileID != "file_plain" || rec.KnowledgeBaseID != "kb_1" || rec.ParentID != folder.ID {
		t.Fatalf("updated links = %+v", rec)
	}
	if rec.TotalCharCount != 9 || rec.TotalLineCount != 2 {
		t.Fatalf("updated counts = %d/%d", rec.TotalCharCount, rec.TotalLineCount)
	}
	if rec.Visibility != "public" {
		t.Fatalf("Update changed visibility to %q, want public (stripped)", rec.Visibility)
	}
	if !rec.UpdatedAt.Equal(*updatedAt) {
		t.Fatalf("stored updatedAt = %v, returned %v", rec.UpdatedAt, updatedAt)
	}
	requireJSONEqual(t, "updated metadata", rec.Metadata, map[string]any{"purpose": "update"})
	requireJSONEqual(t, "updated editorData", rec.EditorData, map[string]any{
		"root": map[string]any{"type": "root", "children": []any{}},
	})
	requireJSONEqual(t, "updated pages", rec.Pages, []any{map[string]any{"text": "page"}})

	// Empty patch still advances updatedAt.
	bumped, err := alice.Update(ctx, doc.ID, store.DocumentUpdate{})
	if err != nil {
		t.Fatalf("empty Update: %v", err)
	}
	if bumped == nil || !bumped.After(*updatedAt) {
		t.Fatalf("empty update updatedAt = %v, want after %v", bumped, updatedAt)
	}

	// Explicit nulls clear nullable columns; explicit nil metadata clears it.
	clearedAt, err := alice.Update(ctx, doc.ID, store.DocumentUpdate{
		ParentID:   store.ClearOptional[*string](),
		FileID:     store.ClearOptional[*string](),
		Title:      store.ClearOptional[*string](),
		Metadata:   store.ClearOptional[map[string]any](),
		EditorData: store.ClearOptionalAny(),
		Pages:      store.ClearOptionalAny(),
	})
	if err != nil || clearedAt == nil {
		t.Fatalf("clear Update = (%v, %v)", clearedAt, err)
	}
	rec, err = alice.FindBySlug(ctx, doc.Slug)
	if err != nil || rec == nil {
		t.Fatalf("FindBySlug after clear = (%+v, %v)", rec, err)
	}
	if rec.ParentID != "" || rec.FileID != "" || rec.Title != "" {
		t.Fatalf("cleared fields = %+v", rec)
	}
	if rec.Metadata != nil || rec.EditorData != nil || rec.Pages != nil {
		t.Fatalf("cleared json fields = meta %#v editor %#v pages %#v", rec.Metadata, rec.EditorData, rec.Pages)
	}

	// Scope isolation: another user, another workspace, trashed rows,
	// agent-share documents/files and public-agent callers cannot update.
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")})
	carolWS2 := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")})
	insertDocument(t, documentFixture{ID: "alice_private_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private", Title: "keep-private"})
	insertDocument(t, documentFixture{ID: "alice_public_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public", Title: "original"})
	insertDocument(t, documentFixture{ID: "trashed_doc", UserID: "alice", IsDeleted: boolPtr(true), Title: "trashed"})
	insertDocument(t, documentFixture{
		ID: "share_meta_doc", UserID: "alice", Title: "share-meta",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "share_file_doc", UserID: "alice", FileID: "file_share", Title: "share-file"})

	if got, err := bob.Update(ctx, doc.ID, store.DocumentUpdate{Title: store.SetOptional(ptr("hijacked"))}); err != nil || got != nil {
		t.Fatalf("bob personal update = (%v, %v), want nil/nil", got, err)
	}
	if got, err := carolWS2.Update(ctx, "alice_public_ws", store.DocumentUpdate{Title: store.SetOptional(ptr("hijacked"))}); err != nil || got != nil {
		t.Fatalf("cross-workspace update = (%v, %v), want nil/nil", got, err)
	}
	if got, err := bobWS.Update(ctx, "alice_private_ws", store.DocumentUpdate{Title: store.SetOptional(ptr("hijacked"))}); err != nil || got != nil {
		t.Fatalf("bob update alice private = (%v, %v), want nil/nil", got, err)
	}
	if rec, _ := aliceWS.FindByID(ctx, "alice_private_ws"); rec == nil || rec.Title != "keep-private" {
		t.Fatalf("alice private mutated: %+v", rec)
	}
	// Baseline readScope lets workspace members update each other's public rows.
	if got, err := bobWS.Update(ctx, "alice_public_ws", store.DocumentUpdate{Title: store.SetOptional(ptr("member-edit"))}); err != nil || got == nil {
		t.Fatalf("workspace public member update = (%v, %v), want non-nil", got, err)
	}
	if rec, _ := aliceWS.FindByID(ctx, "alice_public_ws"); rec == nil || rec.Title != "member-edit" {
		t.Fatalf("workspace public row after member update = %+v", rec)
	}
	for _, id := range []string{"trashed_doc", "share_meta_doc", "share_file_doc", "missing_doc", "' OR '1'='1"} {
		got, err := alice.Update(ctx, id, store.DocumentUpdate{Title: store.SetOptional(ptr("hijacked"))})
		if err != nil || got != nil {
			t.Fatalf("Update(%q) = (%v, %v), want nil/nil", id, got, err)
		}
	}
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if got, err := publicAgent.Update(ctx, "alice_private_ws", store.DocumentUpdate{Title: store.SetOptional(ptr("hijacked"))}); err != nil || got != nil {
		t.Fatalf("public agent update private = (%v, %v), want nil/nil", got, err)
	}

	// Concurrent updates on one row receive distinct, strictly increasing
	// versions (the baseline nextDocumentUpdatedAt contract).
	versionDoc, err := alice.Create(ctx, store.CreateDocumentRecord{
		FileType: "custom/document", Source: "versions", SourceType: "api",
		CreatedAt: &fixed, UpdatedAt: &fixed,
	})
	if err != nil {
		t.Fatalf("create version doc: %v", err)
	}
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		versions   []time.Time
		versionErr error
	)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			value := "write-" + string(rune('a'+index))
			ts, updateErr := alice.Update(ctx, versionDoc.ID, store.DocumentUpdate{
				Content: store.SetOptional(ptr(value)),
			})
			mu.Lock()
			defer mu.Unlock()
			if updateErr != nil {
				versionErr = updateErr
				return
			}
			if ts == nil {
				versionErr = errors.New("nil updatedAt from concurrent update")
				return
			}
			versions = append(versions, *ts)
		}(i)
	}
	wg.Wait()
	if versionErr != nil {
		t.Fatalf("concurrent updates: %v", versionErr)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i].Before(versions[j]) })
	if len(versions) != 4 {
		t.Fatalf("versions = %d, want 4", len(versions))
	}
	if !versions[0].After(fixed) {
		t.Fatalf("first concurrent version %v is not after %v", versions[0], fixed)
	}
	for i := 1; i < len(versions); i++ {
		if !versions[i].After(versions[i-1]) {
			t.Fatalf("concurrent versions not strictly increasing: %v", versions)
		}
	}
	final, _ := alice.FindBySlug(ctx, versionDoc.Slug)
	if final == nil || !final.UpdatedAt.Equal(versions[3]) {
		t.Fatalf("final updatedAt = %+v, want %v", final, versions[3])
	}

	// Typed FK error on update.
	_, err = alice.Update(ctx, doc.ID, store.DocumentUpdate{
		ParentID: store.SetOptional(ptr("missing-parent")),
	})
	requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)

	var nilStore *store.DocumentStore
	if _, err := nilStore.Update(ctx, "x", store.DocumentUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Update error = %v", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{}).
		Update(ctx, "x", store.DocumentUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Update error = %v", err)
	}
}

func TestDocumentStoreSyncFromFile(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertAgent(t, "agent_1", "alice")
	insertFileRow(t, fileFixture{ID: "file_sync", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "file_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")})

	folderA, err := alice.FindOrCreateFolder(ctx, "folder-a", nil)
	if err != nil {
		t.Fatalf("create folderA: %v", err)
	}
	folderB, err := alice.FindOrCreateFolder(ctx, "folder-b", nil)
	if err != nil {
		t.Fatalf("create folderB: %v", err)
	}
	insertDocument(t, documentFixture{
		ID: "doc_a", UserID: "alice", FileID: "file_sync", FileType: "text/plain",
		SourceType: "file", Source: "file_sync", Title: "Old A", Filename: "old-a.txt",
		Content: ptr("a"), ParentID: folderA.ID,
	})
	insertDocument(t, documentFixture{
		ID: "doc_b", UserID: "alice", FileID: "file_sync", FileType: "text/plain",
		SourceType: "file", Source: "file_sync", Title: "Old B", Filename: "old-b.txt",
		Content: ptr("b"),
	})

	// Empty patch returns [] without touching the database (closed pool proof).
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open probe pool: %v", err)
	}
	_ = closedDB.Close()
	closedStore := store.NewDocumentStore(closedDB, store.DocumentStoreOptions{UserID: "alice"})
	emptyIDs, err := closedStore.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{})
	if err != nil || len(emptyIDs) != 0 {
		t.Fatalf("empty SyncFromFile = (%v, %v), want empty/nil", emptyIDs, err)
	}

	// Name updates both title and filename, and advances updatedAt.
	oldRow := queryDocumentUpdatedAt(t, "doc_a")
	ids, err := alice.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		Name: store.SetOptional("new.md"),
	})
	if err != nil {
		t.Fatalf("SyncFromFile name: %v", err)
	}
	if len(ids) != 2 || ids[0] != "doc_a" || ids[1] != "doc_b" {
		t.Fatalf("SyncFromFile ids = %v, want [doc_a doc_b]", ids)
	}
	for _, id := range []string{"doc_a", "doc_b"} {
		rec := queryDocumentFullByID(t, ctx, id)
		if rec.Title != "new.md" || rec.Filename != "new.md" {
			t.Fatalf("%s name sync = title %q filename %q", id, rec.Title, rec.Filename)
		}
		if !rec.UpdatedAt.After(oldRow) {
			t.Fatalf("%s updatedAt %v not after %v", id, rec.UpdatedAt, oldRow)
		}
	}
	rowA := queryDocumentFullByID(t, ctx, "doc_a")
	if rowA.ParentID != folderA.ID {
		t.Fatalf("name sync changed parent: %q", rowA.ParentID)
	}

	// Parent move and detach.
	if _, err := alice.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		ParentID: store.SetOptional(ptr(folderB.ID)),
	}); err != nil {
		t.Fatalf("SyncFromFile parent move: %v", err)
	}
	if row := queryDocumentFullByID(t, ctx, "doc_a"); row.ParentID != folderB.ID || row.Title != "new.md" {
		t.Fatalf("parent move row = %+v", row)
	}
	if _, err := alice.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		ParentID: store.ClearOptional[*string](),
	}); err != nil {
		t.Fatalf("SyncFromFile detach: %v", err)
	}
	if row := queryDocumentFullByID(t, ctx, "doc_a"); row.ParentID != "" {
		t.Fatalf("detached parent = %q, want empty", row.ParentID)
	}

	// Both fields together.
	if _, err := alice.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		Name:     store.SetOptional("both.txt"),
		ParentID: store.SetOptional(ptr(folderA.ID)),
	}); err != nil {
		t.Fatalf("SyncFromFile both: %v", err)
	}
	if row := queryDocumentFullByID(t, ctx, "doc_a"); row.Title != "both.txt" || row.Filename != "both.txt" || row.ParentID != folderA.ID {
		t.Fatalf("both sync row = %+v", row)
	}

	// Agent-bound copy (same created_at) is excluded; a document associated with
	// an agent later (different created_at) keeps following the file.
	same := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	later := same.Add(time.Second)
	insertDocument(t, documentFixture{
		ID: "agent_copy", UserID: "alice", FileID: "file_sync", SourceType: "file", Source: "file_sync",
		FileType: "text/markdown", Title: "agent-copy", Filename: "vfs/name.md", Content: ptr(""), CreatedAt: &same,
	})
	insertAgentDocument(t, "agent_1", "agent_copy", "alice", same)
	insertDocument(t, documentFixture{
		ID: "associated_doc", UserID: "alice", FileID: "file_sync", SourceType: "file", Source: "file_sync",
		FileType: "text/plain", Title: "associated", Filename: "assoc.txt", Content: ptr("assoc"), CreatedAt: &later,
	})
	insertAgentDocument(t, "agent_1", "associated_doc", "alice", later.Add(time.Minute))
	insertDocument(t, documentFixture{
		ID: "same_time_no_binding", UserID: "alice", FileID: "file_sync", SourceType: "file", Source: "file_sync",
		FileType: "text/plain", Title: "plain", Filename: "plain.txt", Content: ptr("plain"), CreatedAt: &same,
	})

	ids, err = alice.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		Name: store.SetOptional("mirrored.md"),
	})
	if err != nil {
		t.Fatalf("SyncFromFile agent exclusion: %v", err)
	}
	sort.Strings(ids)
	wantIDs := []string{"associated_doc", "doc_a", "doc_b", "same_time_no_binding"}
	if !reflect.DeepEqual(ids, wantIDs) {
		t.Fatalf("SyncFromFile ids = %v, want %v", ids, wantIDs)
	}
	if row := queryDocumentFullByID(t, ctx, "agent_copy"); row.Title != "agent-copy" || row.Filename != "vfs/name.md" {
		t.Fatalf("agent-bound copy was synced: %+v", row)
	}
	if row := queryDocumentFullByID(t, ctx, "associated_doc"); row.Title != "mirrored.md" || row.Filename != "mirrored.md" {
		t.Fatalf("associated doc not synced: %+v", row)
	}

	// Scope isolation: other user, another member's private row, trashed row,
	// document metadata agentShare, and file metadata agentShare.
	workspaceTime := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	insertDocument(t, documentFixture{
		ID: "alice_public_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileID: "file_sync", SourceType: "file", Source: "file_sync", Title: "alice-pub", CreatedAt: &workspaceTime,
	})
	insertDocument(t, documentFixture{
		ID: "alice_private_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileID: "file_sync", SourceType: "file", Source: "file_sync", Title: "alice-priv", CreatedAt: &workspaceTime,
	})
	insertDocument(t, documentFixture{
		ID: "bob_public_ws", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileID: "file_sync", SourceType: "file", Source: "file_sync", Title: "bob-pub", CreatedAt: &workspaceTime,
	})
	insertDocument(t, documentFixture{
		ID: "bob_private_ws", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileID: "file_sync", SourceType: "file", Source: "file_sync", Title: "bob-priv", CreatedAt: &workspaceTime,
	})
	insertDocument(t, documentFixture{
		ID: "trashed_sync", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileID: "file_sync", SourceType: "file", Source: "file_sync",
		Title: "trashed", CreatedAt: &workspaceTime, IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "share_doc_sync", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileID: "file_sync", SourceType: "file", Source: "file_sync",
		Title: "share-doc", CreatedAt: &workspaceTime,
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{
		ID: "share_file_sync", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileID: "file_share", SourceType: "file", Source: "file_share",
		Title: "share-file", CreatedAt: &workspaceTime,
	})

	wsIDs, err := aliceWS.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		Name: store.SetOptional("ws-name.md"),
	})
	if err != nil {
		t.Fatalf("workspace SyncFromFile: %v", err)
	}
	sort.Strings(wsIDs)
	wantWS := []string{"alice_private_ws", "alice_public_ws", "bob_public_ws"}
	if !reflect.DeepEqual(wsIDs, wantWS) {
		t.Fatalf("workspace SyncFromFile ids = %v, want %v", wsIDs, wantWS)
	}
	for _, id := range []string{"bob_private_ws", "trashed_sync", "share_doc_sync", "associated_doc"} {
		rec := queryDocumentFullByID(t, ctx, id)
		if rec.Title == "ws-name.md" {
			t.Fatalf("out-of-scope %s was updated", id)
		}
	}
	if _, err := aliceWS.SyncFromFile(ctx, "file_share", store.SyncFromFilePatch{
		Name: store.SetOptional("hijack"),
	}); err != nil {
		t.Fatalf("agent-share file sync: %v", err)
	}
	if row := queryDocumentFullByID(t, ctx, "share_file_sync"); row.Title != "share-file" {
		t.Fatalf("agent-share file doc was updated: %+v", row)
	}
	if _, err := bobWS.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		Name: store.SetOptional("bob-name.md"),
	}); err != nil {
		t.Fatalf("bob SyncFromFile: %v", err)
	}
	if row := queryDocumentFullByID(t, ctx, "bob_private_ws"); row.Title != "bob-name.md" {
		t.Fatalf("bob private row not updated: %+v", row)
	}

	// FK error maps to typed reference violation.
	_, err = alice.SyncFromFile(ctx, "file_sync", store.SyncFromFilePatch{
		ParentID: store.SetOptional(ptr("missing-folder")),
	})
	requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)

	var nilStore *store.DocumentStore
	if _, err := nilStore.SyncFromFile(ctx, "f", store.SyncFromFilePatch{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store SyncFromFile error = %v", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{}).
		SyncFromFile(ctx, "f", store.SyncFromFilePatch{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db SyncFromFile error = %v", err)
	}
}

func queryDocumentFullByID(t *testing.T, ctx context.Context, id string) *store.DocumentRecord {
	t.Helper()
	return queryDocumentDirect(t, ctx, id)
}

func queryDocumentUpdatedAt(t *testing.T, id string) time.Time {
	t.Helper()
	var updatedAt time.Time
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT updated_at FROM documents WHERE id = $1`, id).Scan(&updatedAt); err != nil {
		t.Fatalf("read updated_at for %q: %v", id, err)
	}
	return updatedAt
}

func TestDocumentStoreDeleteAndDeleteAll(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{
		ID: "file_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})

	// Delete: owner-scoped, in readScope, physically removes the row.
	insertDocument(t, documentFixture{ID: "a1", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "a2", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "b1", UserID: "bob"})
	insertDocument(t, documentFixture{ID: "a_ws", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{ID: "a_trashed", UserID: "alice", IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{
		ID: "a_agent_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "a_file_share", UserID: "alice", FileID: "file_share"})
	insertDocument(t, documentFixture{ID: "a_child", UserID: "alice", ParentID: "a1"})

	affected, err := alice.Delete(ctx, "a1")
	if err != nil || affected != 1 {
		t.Fatalf("Delete(a1) = (%d, %v), want (1, nil)", affected, err)
	}
	if existsInDB(t, "a1") {
		t.Fatalf("a1 still present after Delete")
	}
	// parent_id FK ON DELETE SET NULL detaches the child.
	if child := queryDocumentDirect(t, ctx, "a_child"); child.ParentID != "" {
		t.Fatalf("child parent after delete = %q, want empty", child.ParentID)
	}
	affected, err = alice.Delete(ctx, "a1")
	if err != nil || affected != 0 {
		t.Fatalf("Delete(a1) repeat = (%d, %v), want (0, nil)", affected, err)
	}
	for _, id := range []string{"b1", "a_ws", "a_trashed", "a_agent_share", "a_file_share"} {
		affected, err = alice.Delete(ctx, id)
		if err != nil || affected != 0 {
			t.Fatalf("out-of-scope Delete(%q) = (%d, %v), want (0, nil)", id, affected, err)
		}
		if !existsInDB(t, id) {
			t.Fatalf("out-of-scope row %q was deleted", id)
		}
	}
	if affected, err = alice.Delete(ctx, "a2"); err != nil || affected != 1 {
		t.Fatalf("Delete(a2) = (%d, %v), want (1, nil)", affected, err)
	}
	if affected, err = aliceWS.Delete(ctx, "a_ws"); err != nil || affected != 1 {
		t.Fatalf("Delete(workspace own) = (%d, %v), want (1, nil)", affected, err)
	}

	// DeleteAll: personal scope removes only that user's personal live rows.
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertFileRow(t, fileFixture{
		ID: "file_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "p_a1", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "p_a2", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "p_b1", UserID: "bob"})
	insertDocument(t, documentFixture{ID: "p_a_ws", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{ID: "p_a_trashed", UserID: "alice", IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{
		ID: "p_a_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "p_a_file_share", UserID: "alice", FileID: "file_share"})

	affected, err = alice.DeleteAll(ctx)
	if err != nil || affected != 2 {
		t.Fatalf("personal DeleteAll = (%d, %v), want (2, nil)", affected, err)
	}
	for _, id := range []string{"p_b1", "p_a_ws", "p_a_trashed", "p_a_share", "p_a_file_share"} {
		if !existsInDB(t, id) {
			t.Fatalf("personal DeleteAll removed out-of-scope row %q", id)
		}
	}
	for _, id := range []string{"p_a1", "p_a2"} {
		if existsInDB(t, id) {
			t.Fatalf("personal DeleteAll left %q", id)
		}
	}

	// Workspace DeleteAll: readScope deletes public rows of every member plus
	// the caller's own private row, but never another member's private row.
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{
		ID: "file_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "w_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "w_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "w_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private"})
	insertDocument(t, documentFixture{ID: "w_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private"})
	insertDocument(t, documentFixture{ID: "w_trashed", UserID: "alice", WorkspaceID: ptr("ws_1"), IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{ID: "w_ws2", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public"})
	insertDocument(t, documentFixture{
		ID: "w_share", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "w_file_share", UserID: "alice", WorkspaceID: ptr("ws_1"), FileID: "file_share"})

	aliceWS = store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	affected, err = aliceWS.DeleteAll(ctx)
	if err != nil || affected != 3 {
		t.Fatalf("workspace DeleteAll = (%d, %v), want (3, nil)", affected, err)
	}
	for _, id := range []string{"w_alice_public", "w_bob_public", "w_alice_private"} {
		if existsInDB(t, id) {
			t.Fatalf("workspace DeleteAll left in-scope %q", id)
		}
	}
	for _, id := range []string{"w_bob_private", "w_trashed", "w_ws2", "w_share", "w_file_share"} {
		if !existsInDB(t, id) {
			t.Fatalf("workspace DeleteAll removed out-of-scope %q", id)
		}
	}

	// Public-agent caller only deletes public rows.
	insertDocument(t, documentFixture{ID: "pa_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "pa_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private"})
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	affected, err = publicAgent.DeleteAll(ctx)
	if err != nil || affected != 1 {
		t.Fatalf("public-agent DeleteAll = (%d, %v), want (1, nil)", affected, err)
	}
	if existsInDB(t, "pa_public") || !existsInDB(t, "pa_private") {
		t.Fatalf("public-agent DeleteAll delete set wrong")
	}

	// Another member's private row is invisible to singleton delete.
	if affected, err := aliceWS.Delete(ctx, "pa_private"); err != nil || affected != 0 {
		t.Fatalf("alice Delete(bob private) = (%d, %v), want (0, nil)", affected, err)
	}
	if !existsInDB(t, "pa_private") {
		t.Fatalf("bob private row was deleted by alice")
	}

	var nilStore *store.DocumentStore
	if _, err := nilStore.Delete(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Delete error = %v", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{}).Delete(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Delete error = %v", err)
	}
	if _, err := nilStore.DeleteAll(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store DeleteAll error = %v", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{}).DeleteAll(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db DeleteAll error = %v", err)
	}
}
