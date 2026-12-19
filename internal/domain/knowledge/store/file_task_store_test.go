package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireFileNotFound(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, store.ErrFileNotFound) || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v, want ErrFileNotFound/ErrNotFound", err)
	}
}

func TestFileStoreUpdateTaskIDsAndScopeIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	taskOne := uuid.NewString()
	taskTwo := uuid.NewString()
	insertAsyncTaskRow(t, taskOne, "alice", nil, map[string]any{}, nil)
	insertAsyncTaskRow(t, taskTwo, "alice", ptr("ws_1"), map[string]any{}, nil)

	oldUpdatedAt := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	insertFileRow(t, fileFixture{
		ID: "file_personal", UserID: "alice", Name: "personal.txt", UpdatedAt: &oldUpdatedAt,
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", Name: "public.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", Name: "alice-private.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "private", Name: "bob-private.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"),
		Visibility: "public", Name: "carol.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "file_deleted", UserID: "alice", Name: "deleted.txt",
		IsDeleted: boolPtr(true), DeletedAt: &oldUpdatedAt,
	})
	insertFileRow(t, fileFixture{
		ID: "file_agent_share", UserID: "alice", Name: "shared.txt",
		Metadata: map[string]any{"agentShare": map[string]any{}},
	})

	ctx := testContext(t)
	alicePersonal := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})
	aliceWS1 := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS1 := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	if err := alicePersonal.UpdateTaskIDs(ctx, "file_personal", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}); err != nil {
		t.Fatalf("UpdateTaskIDs personal chunk task: %v", err)
	}
	rec := requireFile(t, alicePersonal, "file_personal")
	if rec.ChunkTaskID != taskOne || rec.EmbeddingTaskID != "" {
		t.Fatalf("personal task ids = %q/%q", rec.ChunkTaskID, rec.EmbeddingTaskID)
	}
	if !rec.UpdatedAt.After(oldUpdatedAt) {
		t.Fatalf("UpdatedAt = %v, want after %v", rec.UpdatedAt, oldUpdatedAt)
	}

	if err := alicePersonal.UpdateTaskIDs(ctx, "file_personal", store.FileTaskUpdate{
		EmbeddingTaskID: store.SetOptional(&taskOne),
	}); err != nil {
		t.Fatalf("UpdateTaskIDs personal embedding task: %v", err)
	}
	rec = requireFile(t, alicePersonal, "file_personal")
	if rec.ChunkTaskID != taskOne || rec.EmbeddingTaskID != taskOne {
		t.Fatalf("personal both task ids = %q/%q", rec.ChunkTaskID, rec.EmbeddingTaskID)
	}

	// Explicit null clears both task links, matching FileModel.update.
	if err := alicePersonal.UpdateTaskIDs(ctx, "file_personal", store.FileTaskUpdate{
		ChunkTaskID:     store.ClearOptional[*string](),
		EmbeddingTaskID: store.ClearOptional[*string](),
	}); err != nil {
		t.Fatalf("UpdateTaskIDs clear tasks: %v", err)
	}
	rec = requireFile(t, alicePersonal, "file_personal")
	if rec.ChunkTaskID != "" || rec.EmbeddingTaskID != "" {
		t.Fatalf("cleared task ids = %q/%q", rec.ChunkTaskID, rec.EmbeddingTaskID)
	}

	// Personal scope cannot update workspace rows.
	requireFileNotFound(t, alicePersonal.UpdateTaskIDs(ctx, "ws1_alice_public", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskTwo),
	}))
	if rec := requireFile(t, aliceWS1, "ws1_alice_public"); rec.ChunkTaskID != "" {
		t.Fatalf("out-of-scope update changed file: %+v", rec)
	}

	// Workspace visibility: alice may update her own private row and works on
	// public rows, but not bob's private row; bob has the symmetric isolation.
	if err := aliceWS1.UpdateTaskIDs(ctx, "ws1_alice_public", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskTwo),
	}); err != nil {
		t.Fatalf("UpdateTaskIDs workspace public: %v", err)
	}
	if err := aliceWS1.UpdateTaskIDs(ctx, "ws1_alice_private", store.FileTaskUpdate{
		EmbeddingTaskID: store.SetOptional(&taskOne),
	}); err != nil {
		t.Fatalf("UpdateTaskIDs workspace own private: %v", err)
	}
	requireFileNotFound(t, aliceWS1.UpdateTaskIDs(ctx, "ws1_bob_private", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}))
	requireFileNotFound(t, bobWS1.UpdateTaskIDs(ctx, "ws1_alice_private", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}))
	if rec := requireFile(t, bobWS1, "ws1_bob_private"); rec.ChunkTaskID != "" {
		t.Fatalf("private isolation leaked update: %+v", rec)
	}

	// Cross-workspace isolation.
	requireFileNotFound(t, carolWS2.UpdateTaskIDs(ctx, "ws1_alice_public", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}))
	if err := carolWS2.UpdateTaskIDs(ctx, "ws2_carol_public", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}); err != nil {
		t.Fatalf("UpdateTaskIDs carol workspace: %v", err)
	}

	// Soft-deleted, agent-share and missing files are not writable, including
	// when a read store opts into IncludeTrashed.
	requireFileNotFound(t, alicePersonal.UpdateTaskIDs(ctx, "file_deleted", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}))
	trashed := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", IncludeTrashed: true,
	})
	requireFile(t, trashed, "file_deleted")
	requireFileNotFound(t, trashed.UpdateTaskIDs(ctx, "file_deleted", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}))
	requireFileNotFound(t, alicePersonal.UpdateTaskIDs(ctx, "file_agent_share", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}))
	requireFileNotFound(t, alicePersonal.UpdateTaskIDs(ctx, "missing", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskOne),
	}))

	// Foreign-key failures distinguish malformed ids from missing task rows.
	missingTaskID := uuid.NewString()
	err := alicePersonal.UpdateTaskIDs(ctx, "file_personal", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&missingTaskID),
	})
	requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	badTaskID := "not-a-uuid"
	err = alicePersonal.UpdateTaskIDs(ctx, "file_personal", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&badTaskID),
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)

	// The empty patch still touches updated_at and verifies visibility.
	before := time.Now().UTC().Add(-time.Second)
	if err := alicePersonal.UpdateTaskIDs(ctx, "file_personal", store.FileTaskUpdate{}); err != nil {
		t.Fatalf("UpdateTaskIDs empty patch: %v", err)
	}
	rec = requireFile(t, alicePersonal, "file_personal")
	if rec.UpdatedAt.Before(before) {
		t.Fatalf("empty patch UpdatedAt = %v, want >= %v", rec.UpdatedAt, before)
	}
}

func TestFileStoreUpdateTaskIDsNilDBAndCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	taskID := uuid.NewString()
	insertAsyncTaskRow(t, taskID, "alice", nil, map[string]any{}, nil)
	insertFileRow(t, fileFixture{ID: "file_cancel", UserID: "alice"})
	ctx := testContext(t)

	var nilStore *store.FileStore
	if err := nilStore.UpdateTaskIDs(ctx, "file_cancel", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskID),
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store UpdateTaskIDs error = %v, want ErrNilDB", err)
	}
	nilDB := store.NewFileStore(nil, store.FileStoreOptions{UserID: "alice"})
	if err := nilDB.UpdateTaskIDs(ctx, "file_cancel", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskID),
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db UpdateTaskIDs error = %v, want ErrNilDB", err)
	}

	s := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})
	if err := s.UpdateTaskIDs(ctx, "missing", store.FileTaskUpdate{}); !errors.Is(
		err, store.ErrFileNotFound,
	) {
		t.Fatalf("missing UpdateTaskIDs error = %v, want ErrFileNotFound", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.UpdateTaskIDs(canceled, "file_cancel", store.FileTaskUpdate{
		ChunkTaskID: store.SetOptional(&taskID),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateTaskIDs error = %v, want context.Canceled", err)
	}
	if rec := requireFile(t, s, "file_cancel"); rec.ChunkTaskID != "" {
		t.Fatalf("canceled update changed file: %+v", rec)
	}
}
