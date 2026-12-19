package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func intValuePtr(value int) *int {
	return &value
}

func insertAsyncTaskRow(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	metadata any,
	errorValue any,
) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Microsecond)
	execSQL(t, `INSERT INTO async_tasks
		(id, user_id, workspace_id, type, status, error, parent_id, metadata,
		 inference_id, duration, created_at, updated_at, accessed_at)
		VALUES ($1, $2, $3, 'chunk', 'pending', $4::jsonb, NULL, $5::jsonb,
		 NULL, NULL, $6, $6, $6)`,
		id, userID, nullStringPtr(workspaceID), jsonbArg(t, errorValue),
		jsonbArg(t, metadata), now)
}

func requireAsyncTask(
	t *testing.T,
	s *store.AsyncTaskStore,
	id string,
) *store.AsyncTaskRecord {
	t.Helper()
	rec, err := s.FindTaskByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindTaskByID(%q) error: %v", id, err)
	}
	if rec == nil {
		t.Fatalf("FindTaskByID(%q) = nil, want task", id)
	}
	return rec
}

func requireNoAsyncTask(t *testing.T, s *store.AsyncTaskStore, id string) {
	t.Helper()
	rec, err := s.FindTaskByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindTaskByID(%q) error: %v", id, err)
	}
	if rec != nil {
		t.Fatalf("FindTaskByID(%q) = %+v, want nil", id, rec)
	}
}

func requireAsyncTaskNotFound(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, store.ErrAsyncTaskNotFound) || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v, want ErrAsyncTaskNotFound/ErrNotFound", err)
	}
}

func TestAsyncTaskStoreCreateFindUpdateAndJSONRoundTrip(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	createdAt := time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)
	now := createdAt
	s := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return now },
	})
	parentID := uuid.NewString()

	taskID, err := s.CreateTask(ctx, store.AsyncTaskCreate{
		Type:     store.AsyncTaskTypeChunking,
		Status:   store.AsyncTaskStatusPending,
		Metadata: map[string]any{"source": "upload", "nested": map[string]any{"size": 12}},
		ParentID: &parentID,
	})
	if err != nil {
		t.Fatalf("CreateTask error: %v", err)
	}
	if _, parseErr := uuid.Parse(taskID); parseErr != nil {
		t.Fatalf("CreateTask id = %q, want uuid: %v", taskID, parseErr)
	}

	rec := requireAsyncTask(t, s, taskID)
	if rec.ID != taskID || rec.UserID != "alice" || rec.WorkspaceID != "" {
		t.Fatalf("unexpected task identity/ownership: %+v", rec)
	}
	if rec.Type != store.AsyncTaskTypeChunking || rec.Status != store.AsyncTaskStatusPending {
		t.Fatalf("task type/status = %q/%q", rec.Type, rec.Status)
	}
	if rec.Error != nil || rec.ParentID != parentID || rec.InferenceID != "" || rec.Duration != nil {
		t.Fatalf("unexpected nullable fields: %+v", rec)
	}
	requireJSONEqual(t, "initial metadata", rec.Metadata,
		map[string]any{"source": "upload", "nested": map[string]any{"size": 12}})
	if rec.Metadata == nil {
		t.Fatalf("initial metadata = nil, want object")
	}
	if !rec.CreatedAt.Equal(createdAt) || !rec.UpdatedAt.Equal(createdAt) ||
		!rec.AccessedAt.Equal(createdAt) {
		t.Fatalf("timestamps = %v/%v/%v, want %v",
			rec.CreatedAt, rec.UpdatedAt, rec.AccessedAt, createdAt)
	}

	// Omitted metadata follows the schema default and reads back as {}.
	defaultMetaID, err := s.CreateTask(ctx, store.AsyncTaskCreate{
		Type:   store.AsyncTaskTypeEmbedding,
		Status: store.AsyncTaskStatusProcessing,
	})
	if err != nil {
		t.Fatalf("CreateTask default metadata: %v", err)
	}
	defaultMeta := requireAsyncTask(t, s, defaultMetaID)
	if defaultMeta.Metadata == nil || len(defaultMeta.Metadata) != 0 {
		t.Fatalf("default metadata = %#v, want non-nil empty map", defaultMeta.Metadata)
	}

	now = createdAt.Add(time.Minute)
	accessedAt := createdAt.Add(2 * time.Minute)
	duration := 42
	inferenceID := "inference_1"
	errorValue := map[string]any{
		"name": "TaskTriggerError",
		"body": "upstream failed",
		"code": 502,
		"labels": []any{
			"chunking",
			"retryable",
		},
	}
	status := store.AsyncTaskStatusProcessing
	if err := s.UpdateTask(ctx, taskID, store.AsyncTaskUpdate{
		Status:      store.SetOptional(status),
		Error:       store.SetOptionalAny(errorValue),
		Duration:    store.SetOptional(&duration),
		AccessedAt:  store.SetOptional(&accessedAt),
		Metadata:    store.SetOptional(map[string]any{"progress": map[string]any{"completed": 2}}),
		InferenceID: store.SetOptional(&inferenceID),
	}); err != nil {
		t.Fatalf("UpdateTask error: %v", err)
	}

	rec = requireAsyncTask(t, s, taskID)
	if rec.Status != store.AsyncTaskStatusProcessing {
		t.Fatalf("updated status = %q", rec.Status)
	}
	requireJSONEqual(t, "error jsonb", rec.Error, errorValue)
	requireJSONEqual(t, "updated metadata", rec.Metadata,
		map[string]any{"progress": map[string]any{"completed": 2}})
	if rec.Duration == nil || *rec.Duration != duration {
		t.Fatalf("duration = %v, want %d", rec.Duration, duration)
	}
	if rec.InferenceID != inferenceID {
		t.Fatalf("inference id = %q, want %q", rec.InferenceID, inferenceID)
	}
	if !rec.UpdatedAt.Equal(now) || !rec.AccessedAt.Equal(accessedAt) ||
		!rec.CreatedAt.Equal(createdAt) {
		t.Fatalf("updated timestamps = %v/%v/%v, want %v/%v/%v",
			rec.CreatedAt, rec.UpdatedAt, rec.AccessedAt, createdAt, now, accessedAt)
	}

	// Structured baseline error object round-trips without type loss.
	structuredError := map[string]any{
		"name": "EmbeddingError",
		"body": map[string]any{"detail": "quota exceeded"},
	}
	updatedParentID := uuid.NewString()
	if err := s.UpdateTask(ctx, taskID, store.AsyncTaskUpdate{
		Type:        store.SetOptional(store.AsyncTaskTypeEmbedding),
		Error:       store.SetOptionalAny(structuredError),
		Status:      store.SetOptional(store.AsyncTaskStatusError),
		ParentID:    store.SetOptional(&updatedParentID),
		Duration:    store.ClearOptional[*int](),
		InferenceID: store.ClearOptional[*string](),
		CreatedAt:   store.SetOptional(&createdAt),
	}); err != nil {
		t.Fatalf("UpdateTask clear optionals error: %v", err)
	}
	rec = requireAsyncTask(t, s, taskID)
	requireJSONEqual(t, "structured error", rec.Error, structuredError)
	if rec.Type != store.AsyncTaskTypeEmbedding || rec.Status != store.AsyncTaskStatusError ||
		rec.ParentID != updatedParentID || rec.Duration != nil || rec.InferenceID != "" ||
		!rec.CreatedAt.Equal(createdAt) {
		t.Fatalf("cleared patch fields = %+v", rec)
	}

	// Explicit NULL error and JSON-null metadata decode to nil.
	if err := s.UpdateTask(ctx, taskID, store.AsyncTaskUpdate{
		Error: store.ClearOptionalAny(),
	}); err != nil {
		t.Fatalf("UpdateTask clear error: %v", err)
	}
	rec = requireAsyncTask(t, s, taskID)
	if rec.Error != nil {
		t.Fatalf("cleared error = %#v, want nil", rec.Error)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`UPDATE async_tasks SET metadata = 'null'::jsonb WHERE id = $1`,
		taskID,
	); err != nil {
		t.Fatalf("set JSON-null metadata: %v", err)
	}
	rec = requireAsyncTask(t, s, taskID)
	if rec.Metadata != nil {
		t.Fatalf("JSON-null metadata = %#v, want nil", rec.Metadata)
	}

	nullMetaID := uuid.NewString()
	insertAsyncTaskRow(t, nullMetaID, "alice", nil, json.RawMessage("null"), nil)
	nullMeta := requireAsyncTask(t, s, nullMetaID)
	if nullMeta.Metadata != nil || nullMeta.Error != nil {
		t.Fatalf("fixture JSON-null metadata/SQL-null error = %+v", nullMeta)
	}

	// metadata is NOT NULL in the baseline schema; clearing it is a typed
	// invalid-input write failure, not silent success.
	err = s.UpdateTask(ctx, taskID, store.AsyncTaskUpdate{
		Metadata: store.ClearOptional[map[string]any](),
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)

	// Invalid UUID input is classified as invalid input.
	err = s.UpdateTask(ctx, "not-a-uuid", store.AsyncTaskUpdate{
		Status: store.SetOptional(store.AsyncTaskStatusProcessing),
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
}

func TestAsyncTaskStoreScopeIsolationAndNotFound(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	ctx := testContext(t)
	alicePersonal := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{UserID: "alice"})
	aliceWS1 := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobPersonal := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{UserID: "bob"})
	bobWS1 := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	create := func(s *store.AsyncTaskStore, taskType store.AsyncTaskType) string {
		t.Helper()
		id, err := s.CreateTask(ctx, store.AsyncTaskCreate{
			Type:   taskType,
			Status: store.AsyncTaskStatusPending,
		})
		if err != nil {
			t.Fatalf("CreateTask: %v", err)
		}
		return id
	}
	alicePersonalID := create(alicePersonal, store.AsyncTaskTypeChunking)
	aliceWS1ID := create(aliceWS1, store.AsyncTaskTypeEmbedding)
	bobWS1ID := create(bobWS1, store.AsyncTaskTypeEmbedding)
	carolWS2ID := create(carolWS2, store.AsyncTaskTypeChunking)
	bobPersonalID := create(bobPersonal, store.AsyncTaskTypeChunking)

	requireAsyncTask(t, alicePersonal, alicePersonalID)
	requireNoAsyncTask(t, alicePersonal, aliceWS1ID)
	requireNoAsyncTask(t, alicePersonal, bobPersonalID)

	requireAsyncTask(t, aliceWS1, aliceWS1ID)
	requireAsyncTask(t, aliceWS1, bobWS1ID)
	requireNoAsyncTask(t, aliceWS1, alicePersonalID)
	requireNoAsyncTask(t, aliceWS1, carolWS2ID)

	requireAsyncTask(t, bobWS1, aliceWS1ID)
	requireAsyncTask(t, bobWS1, bobWS1ID)
	requireNoAsyncTask(t, bobWS1, bobPersonalID)

	requireAsyncTask(t, carolWS2, carolWS2ID)
	requireNoAsyncTask(t, carolWS2, aliceWS1ID)
	requireAsyncTask(t, bobPersonal, bobPersonalID)
	requireNoAsyncTask(t, bobPersonal, alicePersonalID)

	// Blank workspace normalizes to personal; surrounding whitespace is
	// trimmed in workspace mode.
	blank := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})
	requireAsyncTask(t, blank, alicePersonalID)
	requireNoAsyncTask(t, blank, aliceWS1ID)
	trimmed := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{
		UserID: "alice", WorkspaceID: ptr("  ws_1  "),
	})
	requireAsyncTask(t, trimmed, aliceWS1ID)
	requireNoAsyncTask(t, trimmed, alicePersonalID)

	requireNoAsyncTask(t, alicePersonal, uuid.NewString())

	// Missing and out-of-scope updates fail explicitly and leave rows intact.
	status := store.AsyncTaskStatusError
	requireAsyncTaskNotFound(t, alicePersonal.UpdateTask(ctx, aliceWS1ID, store.AsyncTaskUpdate{
		Status: store.SetOptional(status),
	}))
	requireAsyncTaskNotFound(t, carolWS2.UpdateTask(ctx, aliceWS1ID, store.AsyncTaskUpdate{
		Status: store.SetOptional(status),
	}))
	requireAsyncTaskNotFound(t, alicePersonal.UpdateTask(ctx, uuid.NewString(), store.AsyncTaskUpdate{
		Status: store.SetOptional(status),
	}))
	if rec := requireAsyncTask(t, aliceWS1, aliceWS1ID); rec.Status != store.AsyncTaskStatusPending {
		t.Fatalf("out-of-scope update changed task: %+v", rec)
	}

	// Workspace tasks are scoped by workspace, matching buildWorkspaceWhere:
	// another member in the same workspace can update.
	if err := bobWS1.UpdateTask(ctx, aliceWS1ID, store.AsyncTaskUpdate{
		Status: store.SetOptional(store.AsyncTaskStatusProcessing),
	}); err != nil {
		t.Fatalf("same-workspace member UpdateTask: %v", err)
	}
	if rec := requireAsyncTask(t, aliceWS1, aliceWS1ID); rec.Status != store.AsyncTaskStatusProcessing {
		t.Fatalf("same-workspace update status = %q", rec.Status)
	}
}

func TestAsyncTaskStoreNilDBAndContextCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	taskID := uuid.NewString()
	insertAsyncTaskRow(t, taskID, "alice", nil, map[string]any{}, nil)
	ctx := testContext(t)

	var nilStore *store.AsyncTaskStore
	if _, err := nilStore.CreateTask(ctx, store.AsyncTaskCreate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store CreateTask error = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.FindTaskByID(ctx, taskID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store FindTaskByID error = %v, want ErrNilDB", err)
	}
	if err := nilStore.UpdateTask(ctx, taskID, store.AsyncTaskUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store UpdateTask error = %v, want ErrNilDB", err)
	}

	nilDB := store.NewAsyncTaskStore(nil, store.AsyncTaskStoreOptions{UserID: "alice"})
	if _, err := nilDB.CreateTask(ctx, store.AsyncTaskCreate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db CreateTask error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindTaskByID(ctx, taskID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindTaskByID error = %v, want ErrNilDB", err)
	}
	if err := nilDB.UpdateTask(ctx, taskID, store.AsyncTaskUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db UpdateTask error = %v, want ErrNilDB", err)
	}

	s := store.NewAsyncTaskStore(testDB, store.AsyncTaskStoreOptions{UserID: "alice"})
	if rec, err := s.FindTaskByID(ctx, uuid.NewString()); err != nil || rec != nil {
		t.Fatalf("FindTaskByID(missing) = (%v, %v), want nil/nil", rec, err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.CreateTask(canceled, store.AsyncTaskCreate{
		Type:   store.AsyncTaskTypeChunking,
		Status: store.AsyncTaskStatusPending,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled CreateTask error = %v, want context.Canceled", err)
	}
	if _, err := s.FindTaskByID(canceled, taskID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindTaskByID error = %v, want context.Canceled", err)
	}
	if err := s.UpdateTask(canceled, taskID, store.AsyncTaskUpdate{
		Status: store.SetOptional(store.AsyncTaskStatusError),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateTask error = %v, want context.Canceled", err)
	}
	if rec := requireAsyncTask(t, s, taskID); rec.Status != store.AsyncTaskStatusPending {
		t.Fatalf("canceled update changed task: %+v", rec)
	}
}
