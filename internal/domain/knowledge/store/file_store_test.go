package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireFile(t *testing.T, s *store.FileStore, id string) *store.FileRecord {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q) error: %v", id, err)
	}
	if rec == nil {
		t.Fatalf("FindByID(%q) = nil, want file", id)
	}
	return rec
}

func requireNoFile(t *testing.T, s *store.FileStore, id string) {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q) error: %v", id, err)
	}
	if rec != nil {
		t.Fatalf("FindByID(%q) = %+v, want nil", id, rec)
	}
}

func insertGlobalFile(t *testing.T, hashID, creator string) {
	t.Helper()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url, creator)
		VALUES ($1::text, 'application/pdf', 1234, 'https://global.test/' || $1::text, $2)`,
		hashID, creator)
}

func TestFileStorePersonalScopeAndRecordMapping(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertDocument(t, documentFixture{ID: "parent_doc", UserID: "alice"})
	insertGlobalFile(t, "hash_1", "alice")

	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)
	updatedAt := createdAt.Add(time.Hour)
	accessedAt := createdAt.Add(2 * time.Hour)
	deletedAt := createdAt.Add(3 * time.Hour)

	insertFileRow(t, fileFixture{
		ID:          "file_full",
		UserID:      "alice",
		FileType:    "application/pdf",
		Name:        "Report.pdf",
		Size:        1234,
		URL:         "https://files.test/report.pdf",
		Metadata:    map[string]any{"mimeType": "application/pdf", "nested": map[string]any{"k": "v"}},
		Visibility:  "private",
		FileHash:    "hash_1",
		ClientID:    "client_1",
		Source:      "upload",
		ParentID:    "parent_doc",
		AccessedAt:  &accessedAt,
		CreatedAt:   &createdAt,
		UpdatedAt:   &updatedAt,
		IsDeleted:   boolPtr(false),
		DeletedAt:   nil,
		WorkspaceID: nil,
	})
	insertFileRow(t, fileFixture{
		ID: "file_null_metadata", UserID: "alice", Metadata: nil, IsDeleted: nil,
	})
	insertFileRow(t, fileFixture{
		ID: "file_array_metadata", UserID: "alice", Metadata: []any{"x", 1},
	})
	insertFileRow(t, fileFixture{
		ID: "file_scalar_metadata", UserID: "alice", Metadata: "scalar",
	})
	insertFileRow(t, fileFixture{
		ID: "file_json_null_metadata", UserID: "alice", Metadata: json.RawMessage("null"),
	})
	insertFileRow(t, fileFixture{
		ID: "file_deleted_false", UserID: "alice", IsDeleted: boolPtr(false),
	})
	insertFileRow(t, fileFixture{
		ID: "file_deleted_not_set", UserID: "alice", IsDeleted: nil,
	})
	insertFileRow(t, fileFixture{
		ID: "file_deleted_true", UserID: "alice", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertFileRow(t, fileFixture{
		ID: "file_deleted_at_only", UserID: "alice", IsDeleted: nil, DeletedAt: &deletedAt,
	})
	insertFileRow(t, fileFixture{ID: "bob_personal", UserID: "bob"})
	insertFileRow(t, fileFixture{ID: "alice_workspace", UserID: "alice", WorkspaceID: ptr("ws_1")})

	alice := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})

	rec := requireFile(t, alice, "file_full")
	if rec.ID != "file_full" || rec.UserID != "alice" || rec.WorkspaceID != "" {
		t.Fatalf("unexpected identity/ownership: %+v", rec)
	}
	if rec.FileType != "application/pdf" || rec.Name != "Report.pdf" || rec.Size != 1234 ||
		rec.URL != "https://files.test/report.pdf" {
		t.Fatalf("unexpected file fields: %+v", rec)
	}
	if rec.FileHash != "hash_1" || rec.ClientID != "client_1" || rec.Source != "upload" ||
		rec.ParentID != "parent_doc" {
		t.Fatalf("unexpected nullable string mapping: %+v", rec)
	}
	if rec.ChunkTaskID != "" || rec.EmbeddingTaskID != "" {
		t.Fatalf("null uuid columns should map to empty string: %+v", rec)
	}
	if rec.Visibility != "private" {
		t.Fatalf("personal visibility should be preserved, got %q", rec.Visibility)
	}
	if rec.SoftDeleted || rec.DeletedAt != nil {
		t.Fatalf("live row marked deleted: %+v", rec)
	}
	if !rec.CreatedAt.Equal(createdAt) || !rec.UpdatedAt.Equal(updatedAt) ||
		!rec.AccessedAt.Equal(accessedAt) {
		t.Fatalf("timestamps = %v/%v/%v, want %v/%v/%v",
			rec.CreatedAt, rec.UpdatedAt, rec.AccessedAt, createdAt, updatedAt, accessedAt)
	}
	if rec.Metadata["mimeType"] != "application/pdf" {
		t.Fatalf("metadata = %#v", rec.Metadata)
	}
	nested, ok := rec.Metadata["nested"].(map[string]any)
	if !ok || nested["k"] != "v" {
		t.Fatalf("nested metadata = %#v", rec.Metadata["nested"])
	}

	// SQL NULL, JSON null and non-object JSON metadata decode to nil maps.
	for _, id := range []string{
		"file_null_metadata", "file_array_metadata", "file_scalar_metadata", "file_json_null_metadata",
	} {
		rec := requireFile(t, alice, id)
		if rec.Metadata != nil {
			t.Fatalf("%s.Metadata = %#v, want nil", id, rec.Metadata)
		}
		if rec.FileHash != "" || rec.ChunkTaskID != "" || rec.EmbeddingTaskID != "" ||
			rec.ClientID != "" || rec.Source != "" || rec.ParentID != "" || rec.WorkspaceID != "" {
			t.Fatalf("%s null string columns not empty: %+v", id, rec)
		}
	}

	// Personal mode ignores visibility; only is_deleted IS TRUE hides a row.
	rec = requireFile(t, alice, "file_deleted_false")
	if rec.SoftDeleted || rec.DeletedAt != nil {
		t.Fatalf("is_deleted=false should be visible and not soft-deleted: %+v", rec)
	}
	rec = requireFile(t, alice, "file_deleted_not_set")
	if rec.SoftDeleted || rec.DeletedAt != nil {
		t.Fatalf("is_deleted=NULL should be visible and not soft-deleted: %+v", rec)
	}
	rec = requireFile(t, alice, "file_deleted_at_only")
	if rec.SoftDeleted || rec.DeletedAt == nil || !rec.DeletedAt.Equal(deletedAt) {
		t.Fatalf("deleted_at-only row: SoftDeleted=%v DeletedAt=%v", rec.SoftDeleted, rec.DeletedAt)
	}

	requireNoFile(t, alice, "file_deleted_true")
	requireNoFile(t, alice, "bob_personal")
	requireNoFile(t, alice, "alice_workspace")
	requireNoFile(t, alice, "missing")

	// IncludeTrashed reveals the soft-deleted row but keeps scope isolation.
	aliceTrashed := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", IncludeTrashed: true,
	})
	rec = requireFile(t, aliceTrashed, "file_deleted_true")
	if !rec.SoftDeleted || rec.DeletedAt == nil || !rec.DeletedAt.Equal(deletedAt) {
		t.Fatalf("trashed row mapping: SoftDeleted=%v DeletedAt=%v", rec.SoftDeleted, rec.DeletedAt)
	}
	requireNoFile(t, aliceTrashed, "bob_personal")
	requireNoFile(t, aliceTrashed, "alice_workspace")

	// Baseline normalizeWorkspaceId: blank workspace falls back to personal,
	// non-blank workspace ids are trimmed.
	blankWorkspace := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})
	requireFile(t, blankWorkspace, "file_full")
	requireNoFile(t, blankWorkspace, "alice_workspace")

	trimmedWorkspace := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", WorkspaceID: ptr("  ws_1  "),
	})
	requireFile(t, trimmedWorkspace, "alice_workspace")
	requireNoFile(t, trimmedWorkspace, "file_full")
}

func TestFileStoreWorkspaceScopeMatrix(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	deletedAt := time.Now().UTC().Truncate(time.Microsecond)

	insertFileRow(t, fileFixture{ID: "personal_alice", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_alice_owner", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "owner",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_owner", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "owner",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_deleted", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "public", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertFileRow(t, fileFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "ws2_alice_public", UserID: "alice", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})

	alice := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	requireFile(t, alice, "ws1_alice_public")
	requireFile(t, alice, "ws1_alice_private")
	requireFile(t, alice, "ws1_alice_owner")
	requireFile(t, alice, "ws1_bob_public")
	requireNoFile(t, alice, "ws1_bob_private")
	requireNoFile(t, alice, "ws1_bob_owner")
	requireNoFile(t, alice, "ws1_bob_deleted")
	requireNoFile(t, alice, "personal_alice")
	requireNoFile(t, alice, "ws2_carol_public")
	requireNoFile(t, alice, "ws2_alice_public")

	bob := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")})
	requireFile(t, bob, "ws1_bob_public")
	requireFile(t, bob, "ws1_bob_private")
	requireFile(t, bob, "ws1_bob_owner")
	requireFile(t, bob, "ws1_alice_public")
	requireNoFile(t, bob, "ws1_alice_private")
	requireNoFile(t, bob, "ws1_alice_owner")
	requireNoFile(t, bob, "personal_alice")
	requireNoFile(t, bob, "ws2_carol_public")

	carol := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")})
	requireFile(t, carol, "ws2_carol_public")
	requireFile(t, carol, "ws2_alice_public")
	requireNoFile(t, carol, "ws1_alice_public")
	requireNoFile(t, carol, "ws1_bob_public")

	bobTrashed := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"), IncludeTrashed: true,
	})
	rec := requireFile(t, bobTrashed, "ws1_bob_deleted")
	if !rec.SoftDeleted || rec.DeletedAt == nil {
		t.Fatalf("trashed workspace file mapping: %+v", rec)
	}
	requireNoFile(t, bobTrashed, "ws1_alice_private")
	requireNoFile(t, bobTrashed, "ws1_alice_owner")

	aliceTrashed := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), IncludeTrashed: true,
	})
	requireFile(t, aliceTrashed, "ws1_bob_deleted")
	rec = requireFile(t, aliceTrashed, "ws1_bob_deleted")
	if rec.UserID != "bob" || rec.WorkspaceID != "ws_1" || rec.Visibility != "public" {
		t.Fatalf("workspace record mapping: %+v", rec)
	}
	requireNoFile(t, aliceTrashed, "ws1_bob_private")
}

func TestFileStoreOrdinaryScopeAndFindByIDs(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	deletedAt := time.Now().UTC().Truncate(time.Microsecond)

	insertFileRow(t, fileFixture{ID: "f1", UserID: "alice", Name: "one.txt", Size: 1})
	insertFileRow(t, fileFixture{ID: "f2", UserID: "alice", Name: "two.txt", Size: 2})
	insertFileRow(t, fileFixture{ID: "f3", UserID: "alice", Name: "three.txt", Size: 3})
	insertFileRow(t, fileFixture{
		ID: "f_agent_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share_1", "visitorUserId": "visitor_1",
		}},
	})
	insertFileRow(t, fileFixture{
		ID: "f_agent_share_null", UserID: "alice", Metadata: map[string]any{"agentShare": nil},
	})
	insertFileRow(t, fileFixture{
		ID: "f_agent_share_false", UserID: "alice", Metadata: map[string]any{"agentShare": false},
	})
	insertFileRow(t, fileFixture{
		ID: "f_nested", UserID: "alice",
		Metadata: map[string]any{"nested": map[string]any{"agentShare": "x"}},
	})
	insertFileRow(t, fileFixture{
		ID: "f_json_null", UserID: "alice", Metadata: json.RawMessage("null"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_deleted", UserID: "alice", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertFileRow(t, fileFixture{ID: "f' OR '1'='1", UserID: "alice", Name: "weird.txt"})

	alice := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})
	ctx := testContext(t)

	requireFile(t, alice, "f1")
	requireFile(t, alice, "f_nested")
	requireFile(t, alice, "f_json_null")
	requireNoFile(t, alice, "f_agent_share")
	requireNoFile(t, alice, "f_agent_share_null")
	requireNoFile(t, alice, "f_agent_share_false")
	requireNoFile(t, alice, "f_deleted")

	// IncludeTrashed skips soft-delete but never bypasses ordinary provenance.
	trashed := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", IncludeTrashed: true,
	})
	rec := requireFile(t, trashed, "f_deleted")
	if !rec.SoftDeleted || rec.DeletedAt == nil {
		t.Fatalf("trashed file mapping: %+v", rec)
	}
	requireNoFile(t, trashed, "f_agent_share")
	requireNoFile(t, trashed, "f_agent_share_null")
	requireNoFile(t, trashed, "f_agent_share_false")

	// FindByIDs preserves input order, dedupes repeated ids, omits invisible.
	result, err := alice.FindByIDs(ctx, []string{
		"f3", "f1", "f3", "missing", "f2",
		"f_agent_share", "f_agent_share_null", "f_agent_share_false",
		"f_deleted", "f_nested",
	})
	if err != nil {
		t.Fatalf("FindByIDs error: %v", err)
	}
	gotIDs := make([]string, 0, len(result))
	for _, r := range result {
		gotIDs = append(gotIDs, r.ID)
	}
	wantIDs := []string{"f3", "f1", "f2", "f_nested"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("FindByIDs ids = %v, want %v", gotIDs, wantIDs)
	}
	if result[0].Name != "three.txt" || result[0].Size != 3 {
		t.Fatalf("FindByIDs row mapping = %+v", result[0])
	}
	if result[3].Metadata == nil {
		t.Fatalf("nested metadata should decode for f_nested")
	}

	trashedResult, err := trashed.FindByIDs(ctx, []string{"f3", "f_deleted", "f_agent_share"})
	if err != nil {
		t.Fatalf("trashed FindByIDs error: %v", err)
	}
	if len(trashedResult) != 2 || trashedResult[0].ID != "f3" ||
		trashedResult[1].ID != "f_deleted" || !trashedResult[1].SoftDeleted {
		t.Fatalf("trashed FindByIDs = %+v", trashedResult)
	}

	// Injection-shaped ids are bound parameters and cannot expand the result.
	injected, err := alice.FindByIDs(ctx, []string{"' OR '1'='1", "x' OR '1'='1", "f1"})
	if err != nil {
		t.Fatalf("injected FindByIDs error: %v", err)
	}
	if len(injected) != 1 || injected[0].ID != "f1" {
		t.Fatalf("injected FindByIDs = %+v, want only f1", injected)
	}
	requireNoFile(t, alice, "x' OR '1'='1")

	// Empty input does not touch the database: a closed pool succeeds for
	// empty input and fails once a query would run.
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open closed-pool probe db: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close probe db: %v", err)
	}
	closedStore := store.NewFileStore(closedDB, store.FileStoreOptions{UserID: "alice"})
	empty, err := closedStore.FindByIDs(ctx, nil)
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("closed FindByIDs(nil) = (%v, %v), want non-nil empty/nil", empty, err)
	}
	empty, err = closedStore.FindByIDs(ctx, []string{})
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("closed FindByIDs(empty) = (%v, %v), want non-nil empty/nil", empty, err)
	}
	if _, err := closedStore.FindByIDs(ctx, []string{"f1"}); err == nil {
		t.Fatalf("closed FindByIDs(non-empty) succeeded, want query error")
	}
	if _, err := closedStore.FindByID(ctx, "f1"); err == nil {
		t.Fatalf("closed FindByID succeeded, want query error")
	}
}

func TestFileStoreNilDBAndContextCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFileRow(t, fileFixture{ID: "f_cancel", UserID: "alice"})
	ctx := testContext(t)

	var nilStore *store.FileStore
	if _, err := nilStore.FindByID(ctx, "f_cancel"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store FindByID error = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.FindByIDs(ctx, []string{"f_cancel"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store FindByIDs error = %v, want ErrNilDB", err)
	}
	nilDB := store.NewFileStore(nil, store.FileStoreOptions{UserID: "alice"})
	if _, err := nilDB.FindByID(ctx, "f_cancel"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindByID error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindByIDs(ctx, []string{"f_cancel"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindByIDs error = %v, want ErrNilDB", err)
	}

	s := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})
	if rec, err := s.FindByID(ctx, "missing"); err != nil || rec != nil {
		t.Fatalf("FindByID(missing) = (%v, %v), want nil/nil", rec, err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.FindByID(canceled, "f_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindByID canceled error = %v, want context.Canceled", err)
	}
	if _, err := s.FindByIDs(canceled, []string{"f_cancel"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindByIDs canceled error = %v, want context.Canceled", err)
	}
}

type fakeFileURLAccessor struct {
	fullCalls int
	fullFn    func(ctx context.Context, storedURL string) (string, error)
}

func (f *fakeFileURLAccessor) GetFileAccessURL(
	ctx context.Context,
	file core.AttachmentFileRecord,
) (string, error) {
	return "", nil
}

func (f *fakeFileURLAccessor) GetFullFileURL(
	ctx context.Context,
	storedURL string,
) (string, error) {
	f.fullCalls++
	if f.fullFn != nil {
		return f.fullFn(ctx, storedURL)
	}
	return "", nil
}

func TestFileStoreAttachmentLookupAndCoreIntegration(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	insertFileRow(t, fileFixture{
		ID:       "f_audio",
		UserID:   "alice",
		FileType: "audio/mpeg",
		Name:     "clip.mp3",
		Size:     4096,
		URL:      "https://files.test/clip.mp3",
		Metadata: map[string]any{
			"codec": "mp3", "durationMs": 1500.2, "mimeType": "audio/mpeg",
		},
	})
	insertFileRow(t, fileFixture{
		ID:       "f_text",
		UserID:   "alice",
		FileType: "text/plain",
		Name:     "notes.txt",
		Size:     42,
		URL:      "https://files.test/notes.txt",
		Metadata: map[string]any{"originalCharCount": 10},
	})
	insertFileRow(t, fileFixture{
		ID:       "f_hidden",
		UserID:   "bob",
		FileType: "text/plain",
		Name:     "bob.txt",
		Size:     1,
		URL:      "https://files.test/bob.txt",
	})
	insertFileRow(t, fileFixture{
		ID:       "f_agent_share",
		UserID:   "alice",
		FileType: "text/plain",
		Name:     "share.txt",
		Size:     1,
		URL:      "https://files.test/share.txt",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share_1", "visitorUserId": "visitor_1",
		}},
	})

	ctx := testContext(t)
	s := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})
	lookup := store.NewFileStoreAttachmentLookup(s)
	ordinary := core.OrdinaryFileAccessScope()

	// Scope validation: malformed scopes are rejected before any query.
	for name, scope := range map[string]core.FileAccessScope{
		"zero":               {},
		"unknown type":       {Type: "other"},
		"ordinary+share":     {Type: "ordinary", ShareID: "share_1"},
		"agentShare no args": {Type: "agentShare"},
		"agentShare no visitor": {
			Type: "agentShare", ShareID: "share_1",
		},
	} {
		if _, err := lookup.FindByIDs(ctx, []string{"f_audio"}, scope); !errors.Is(
			err, core.ErrInvalidFileAccessScope,
		) {
			t.Fatalf("%s: error = %v, want ErrInvalidFileAccessScope", name, err)
		}
	}

	// Valid agentShare scope resolves only files carrying matching provenance.
	agentShare := core.AgentShareFileAccessScope("share_1", "visitor_1")
	shareRecords, err := lookup.FindByIDs(
		ctx, []string{"f_audio", "f_text", "f_agent_share", "f_agent_share"}, agentShare,
	)
	if err != nil {
		t.Fatalf("agentShare lookup error: %v", err)
	}
	if len(shareRecords) != 1 || shareRecords[0].ID != "f_agent_share" ||
		shareRecords[0].Name != "share.txt" || shareRecords[0].URL != "https://files.test/share.txt" {
		t.Fatalf("agentShare lookup = %+v, want only f_agent_share", shareRecords)
	}
	wrongVisitor, err := lookup.FindByIDs(
		ctx, []string{"f_agent_share"},
		core.AgentShareFileAccessScope("share_1", "visitor_2"),
	)
	if err != nil || len(wrongVisitor) != 0 {
		t.Fatalf("wrong visitor lookup = (%+v, %v), want empty/nil", wrongVisitor, err)
	}
	wrongShare, err := lookup.FindByIDs(
		ctx, []string{"f_agent_share"},
		core.AgentShareFileAccessScope("share_2", "visitor_1"),
	)
	if err != nil || len(wrongShare) != 0 {
		t.Fatalf("wrong share lookup = (%+v, %v), want empty/nil", wrongShare, err)
	}
	topicScoped, err := lookup.FindByIDs(
		ctx, []string{"f_agent_share"},
		core.AgentShareFileAccessScopeWithTopic("share_1", "visitor_1", "topic_1"),
	)
	if err != nil || len(topicScoped) != 1 || topicScoped[0].ID != "f_agent_share" {
		t.Fatalf("agentShare+topic lookup = (%+v, %v), want f_agent_share", topicScoped, err)
	}

	// nil lookup / nil store.
	var nilLookup *store.FileStoreAttachmentLookup
	if _, err := nilLookup.FindByIDs(ctx, []string{"f_audio"}, ordinary); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil lookup error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewFileStoreAttachmentLookup(nil).FindByIDs(
		ctx, []string{"f_audio"}, ordinary,
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store lookup error = %v, want ErrNilDB", err)
	}

	// Ordinary scope delegates to the real PostgreSQL FileStore.
	records, err := lookup.FindByIDs(ctx, []string{"f_audio", "f_hidden", "f_agent_share", "f_audio"}, ordinary)
	if err != nil {
		t.Fatalf("lookup ordinary error: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("lookup ordinary records = %+v, want only f_audio", records)
	}
	rec := records[0]
	if rec.ID != "f_audio" || rec.FileType != "audio/mpeg" || rec.Name != "clip.mp3" ||
		rec.URL != "https://files.test/clip.mp3" {
		t.Fatalf("lookup record mapping = %+v", rec)
	}
	if rec.Size == nil || *rec.Size != 4096 {
		t.Fatalf("lookup size = %v, want 4096", rec.Size)
	}
	if rec.Metadata["codec"] != "mp3" || rec.Metadata["mimeType"] != "audio/mpeg" {
		t.Fatalf("lookup metadata = %#v", rec.Metadata)
	}
	empty, err := lookup.FindByIDs(ctx, nil, ordinary)
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("lookup empty ids = (%v, %v), want non-nil empty/nil", empty, err)
	}

	// core.ResolveAttachmentMetadata over the real FileStore adapter + fake URL/proxy ports.
	accessor := &fakeFileURLAccessor{
		fullFn: func(_ context.Context, storedURL string) (string, error) {
			return "https://cdn.test/" + strings.TrimPrefix(storedURL, "https://files.test/"), nil
		},
	}
	proxyBuilder := core.NewFileProxyURLBuilder("https://lobe.test/", "")
	items, err := core.ResolveAttachmentMetadata(
		ctx,
		core.ResolveAttachmentMetadataInput{
			FileIDs: []string{"f_text", "f_audio", "f_text", "missing", "f_hidden", "f_agent_share"},
			Scope:   ordinary,
		},
		lookup,
		accessor,
		proxyBuilder,
	)
	if err != nil {
		t.Fatalf("ResolveAttachmentMetadata error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("ResolveAttachmentMetadata items = %+v, want 2", items)
	}
	if items[0].ID != "f_text" || items[0].FileType != "text/plain" ||
		items[0].Name != "notes.txt" || items[0].Size != 42 ||
		items[0].URL != "https://cdn.test/notes.txt" ||
		items[0].DownloadURL != "https://lobe.test/f/f_text" {
		t.Fatalf("first metadata item = %+v", items[0])
	}
	if items[1].ID != "f_audio" || items[1].FileType != "audio/mpeg" ||
		items[1].Name != "clip.mp3" || items[1].Size != 4096 ||
		items[1].URL != "https://cdn.test/clip.mp3" ||
		items[1].DownloadURL != "https://lobe.test/f/f_audio" {
		t.Fatalf("second metadata item = %+v", items[1])
	}
	if accessor.fullCalls != 2 {
		t.Fatalf("GetFullFileURL calls = %d, want 2", accessor.fullCalls)
	}

	// signUrls=false keeps stored URLs and never calls the URL accessor.
	noSignAccessor := &fakeFileURLAccessor{
		fullFn: func(context.Context, string) (string, error) {
			t.Fatalf("GetFullFileURL called with signUrls=false")
			return "", nil
		},
	}
	signFalse := false
	unsigned, err := core.ResolveAttachmentMetadata(
		ctx,
		core.ResolveAttachmentMetadataInput{
			FileIDs:  []string{"f_audio"},
			Scope:    ordinary,
			SignURLs: &signFalse,
		},
		lookup,
		noSignAccessor,
		proxyBuilder,
	)
	if err != nil {
		t.Fatalf("ResolveAttachmentMetadata signUrls=false error: %v", err)
	}
	if len(unsigned) != 1 || unsigned[0].URL != "https://files.test/clip.mp3" ||
		unsigned[0].DownloadURL != "https://lobe.test/f/f_audio" {
		t.Fatalf("unsigned items = %+v", unsigned)
	}
	if noSignAccessor.fullCalls != 0 {
		t.Fatalf("GetFullFileURL calls = %d, want 0", noSignAccessor.fullCalls)
	}

	// agentShare scope resolves provenance-tagged attachments through core too.
	shareAccessor := &fakeFileURLAccessor{
		fullFn: func(_ context.Context, storedURL string) (string, error) {
			return "https://cdn.test/" + strings.TrimPrefix(storedURL, "https://files.test/"), nil
		},
	}
	shareItems, err := core.ResolveAttachmentMetadata(
		ctx,
		core.ResolveAttachmentMetadataInput{
			FileIDs: []string{"f_agent_share", "f_audio", "missing"},
			Scope:   agentShare,
		},
		lookup,
		shareAccessor,
		proxyBuilder,
	)
	if err != nil {
		t.Fatalf("ResolveAttachmentMetadata agentShare error: %v", err)
	}
	if len(shareItems) != 1 || shareItems[0].ID != "f_agent_share" ||
		shareItems[0].Name != "share.txt" ||
		shareItems[0].URL != "https://cdn.test/share.txt" ||
		shareItems[0].DownloadURL != "https://lobe.test/f/f_agent_share" {
		t.Fatalf("agentShare metadata items = %+v, want f_agent_share", shareItems)
	}
}
