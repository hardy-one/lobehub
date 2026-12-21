package wiring_test

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

const (
	embeddingChunkID1 = "10000000-0000-4000-8000-000000000001"
	embeddingChunkID2 = "10000000-0000-4000-8000-000000000002"
	embeddingChunkID3 = "10000000-0000-4000-8000-000000000003"
	embeddingChunkID4 = "10000000-0000-4000-8000-000000000004"
)

func textEmbeddingVector(text string, dimensions int) []float32 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(text))
	seed := float32(hash.Sum64()%1_000_000) / 1000
	vector := make([]float32, dimensions)
	for i := range vector {
		vector[i] = seed + float32(i%7)*0.125
	}
	return vector
}

type ingestEmbeddingGenerator struct {
	mu    sync.Mutex
	calls []app.EmbeddingParams
	hook  func(context.Context, app.EmbeddingParams) (app.EmbeddingResponse, error)
}

func (g *ingestEmbeddingGenerator) Embed(
	ctx context.Context,
	params app.EmbeddingParams,
) (app.EmbeddingResponse, error) {
	copied := params
	copied.Inputs = append([]string(nil), params.Inputs...)
	g.mu.Lock()
	g.calls = append(g.calls, copied)
	hook := g.hook
	g.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return app.EmbeddingResponse{}, err
	}
	if hook != nil {
		return hook(ctx, params)
	}
	inputs := params.Inputs
	if len(inputs) == 0 {
		inputs = []string{params.Input}
	}
	vectors := make([][]float32, len(inputs))
	for i, text := range inputs {
		vectors[i] = textEmbeddingVector(text, params.Dimensions)
	}
	return app.EmbeddingResponse{Embeddings: vectors}, nil
}

func (g *ingestEmbeddingGenerator) setHook(
	hook func(context.Context, app.EmbeddingParams) (app.EmbeddingResponse, error),
) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hook = hook
}

func (g *ingestEmbeddingGenerator) snapshot() []app.EmbeddingParams {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]app.EmbeddingParams(nil), g.calls...)
}

type ingestChunkWorker struct {
	mu     sync.Mutex
	chunks []core.DocumentChunk
	err    error
}

func (w *ingestChunkWorker) ChunkContentInWorker(
	ctx context.Context,
	_ string,
	_ []byte,
) ([]core.DocumentChunk, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return nil, w.err
	}
	return append([]core.DocumentChunk(nil), w.chunks...), nil
}

func (w *ingestChunkWorker) setChunks(chunks ...core.DocumentChunk) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.chunks = append([]core.DocumentChunk(nil), chunks...)
}

func newEmbeddingIngestService(
	t *testing.T,
	generator app.SearchEmbeddingGenerator,
	worker app.ContentChunkWorker,
	options ...wiring.KnowledgeIngestOption,
) *wiring.KnowledgeIngestService {
	t.Helper()
	base := []wiring.KnowledgeIngestOption{
		wiring.WithIngestChunkWorker(worker),
		wiring.WithIngestFileContentReader(wiring.FileContentReaderFunc(
			func(_ context.Context, file *store.FileRecord) ([]byte, error) {
				return []byte("content:" + file.ID), nil
			},
		)),
		wiring.WithIngestEmbeddingGenerator(generator),
		wiring.WithIngestEmbeddingBatchSize(2),
		wiring.WithIngestEmbeddingConcurrency(1),
		wiring.WithIngestUserSettingsReader(wiring.NewUserSettingsStore(testDB)),
		wiring.WithIngestDeploymentFilesConfigReader(
			wiring.NewEnvDeploymentFilesConfigReader(func(key string) string {
				if key == "DEFAULT_FILES_CONFIG" {
					return "embedding_model=deploy/embed-model"
				}
				return ""
			}),
		),
	}
	base = append(base, options...)
	return wiring.NewKnowledgeIngestService(testDB, base...)
}

func workspacePtr(workspaceID string) *string {
	if workspaceID == "" {
		return nil
	}
	copied := workspaceID
	return &copied
}

func listIngestEmbeddings(
	t *testing.T,
	userID string,
	workspaceID string,
) []store.EmbeddingRecord {
	t.Helper()
	rows, err := store.NewEmbeddingStore(testDB, store.EmbeddingStoreOptions{
		UserID:      userID,
		WorkspaceID: workspacePtr(workspaceID),
	}).Query(testContext(t))
	if err != nil {
		t.Fatalf("query embeddings: %v", err)
	}
	return rows
}

func listIngestDocumentChunks(
	t *testing.T,
	userID string,
	workspaceID string,
	documentID string,
) []store.ChunkRecord {
	t.Helper()
	records, err := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID:      userID,
		WorkspaceID: workspacePtr(workspaceID),
	}).FindByDocumentID(testContext(t), documentID)
	if err != nil {
		t.Fatalf("find chunks by document: %v", err)
	}
	chunks := make([]store.ChunkRecord, len(records))
	for i, record := range records {
		chunks[i] = record.ChunkRecord
	}
	return chunks
}

func embeddingsByChunkID(rows []store.EmbeddingRecord) map[string]store.EmbeddingRecord {
	result := make(map[string]store.EmbeddingRecord, len(rows))
	for _, row := range rows {
		if row.ChunkID != nil {
			result[*row.ChunkID] = row
		}
	}
	return result
}

func requireIngestTaskRunningResult(
	t *testing.T,
	result *wiring.IngestResult,
	err error,
) {
	t.Helper()
	if err != nil {
		t.Fatalf("IngestUploadedFile: %v", err)
	}
	if result == nil || result.Document == nil {
		t.Fatalf("IngestUploadedFile result = %#v, want document", result)
	}
	if result.TaskStatus != app.AsyncTaskStatusSuccess {
		t.Fatalf("chunk task status = %q, want success", result.TaskStatus)
	}
	if result.EmbeddingTaskID == nil || result.EmbeddingTaskStatus != app.AsyncTaskStatusSuccess {
		t.Fatalf("embedding task = (%v, %q), want success task id",
			result.EmbeddingTaskID, result.EmbeddingTaskStatus)
	}
}

func requireEmbeddingTaskMetadata(
	t *testing.T,
	row *chunkTaskRow,
	model string,
	provider string,
	chunkCount int,
	batchCount int,
	batchSize int,
	concurrency int,
) {
	t.Helper()
	var metadata map[string]any
	if err := json.Unmarshal(row.MetadataRaw, &metadata); err != nil {
		t.Fatalf("decode embedding task metadata: %v (raw=%s)", err, row.MetadataRaw)
	}
	checks := map[string]any{
		"model":       model,
		"provider":    provider,
		"dimensions":  float64(app.EmbeddingDimensions),
		"chunkCount":  float64(chunkCount),
		"batchCount":  float64(batchCount),
		"batchSize":   float64(batchSize),
		"concurrency": float64(concurrency),
		"trigger":     app.RequestTriggerFileEmbedding,
	}
	for key, want := range checks {
		if metadata[key] != want {
			t.Fatalf("embedding task metadata[%q] = %#v, want %#v (all=%#v)",
				key, metadata[key], want, metadata)
		}
	}
	if !row.Duration.Valid || row.Duration.Int64 < 0 {
		t.Fatalf("embedding task duration = %+v, want non-negative duration", row.Duration)
	}
}

func requireEmbeddingTaskErrorContains(
	t *testing.T,
	row *chunkTaskRow,
	wantName string,
	wantDetail string,
) {
	t.Helper()
	if len(row.ErrorRaw) == 0 {
		t.Fatalf("embedding task error is NULL, want %s", wantName)
	}
	var object struct {
		Name string `json:"name"`
		Body struct {
			Detail string `json:"detail"`
		} `json:"body"`
	}
	if err := json.Unmarshal(row.ErrorRaw, &object); err != nil {
		t.Fatalf("decode embedding task error: %v (raw=%s)", err, row.ErrorRaw)
	}
	if object.Name != wantName {
		t.Fatalf("embedding task error name = %q, want %q (raw=%s)",
			object.Name, wantName, row.ErrorRaw)
	}
	if !strings.Contains(object.Body.Detail, wantDetail) {
		t.Fatalf("embedding task error detail = %q, want substring %q",
			object.Body.Detail, wantDetail)
	}
}

func TestKnowledgeIngestAutoEmbeddingPersistsAndIsIdempotentWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_embed_1", UserID: "alice", Name: "notes.md", Size: 1024,
	})

	worker := &ingestChunkWorker{}
	worker.setChunks(
		core.DocumentChunk{ID: embeddingChunkID1, PageContent: "alpha chunk"},
		core.DocumentChunk{ID: embeddingChunkID2, PageContent: "beta chunk"},
		core.DocumentChunk{ID: embeddingChunkID3, PageContent: "gamma chunk"},
	)
	generator := &ingestEmbeddingGenerator{}
	service := newEmbeddingIngestService(t, generator, worker)
	actor := app.Actor{UserID: "alice"}

	result, err := service.IngestUploadedFile(
		testContext(t), actor, "file_embed_1", wiring.IngestFileOptions{},
	)
	requireIngestTaskRunningResult(t, result, err)

	chunks := listIngestDocumentChunks(t, "alice", "", result.Document.ID)
	if len(chunks) != 3 {
		t.Fatalf("document chunks = %d, want 3", len(chunks))
	}
	rows := listIngestEmbeddings(t, "alice", "")
	if len(rows) != 3 {
		t.Fatalf("embedding rows = %d, want 3", len(rows))
	}
	byChunk := embeddingsByChunkID(rows)
	for _, chunk := range chunks {
		row, ok := byChunk[chunk.ID]
		if !ok {
			t.Fatalf("chunk %s has no embedding", chunk.ID)
		}
		text := ""
		if chunk.Text != nil {
			text = *chunk.Text
		}
		if !reflect.DeepEqual(row.Embeddings, textEmbeddingVector(text, app.EmbeddingDimensions)) {
			t.Fatalf("chunk %s embedding does not match content %q", chunk.ID, text)
		}
		if row.Model == nil || *row.Model != "embed-model" {
			t.Fatalf("chunk %s model = %v, want embed-model", chunk.ID, row.Model)
		}
		if row.UserID == nil || *row.UserID != "alice" || row.WorkspaceID != nil {
			t.Fatalf("chunk %s scope = user=%v workspace=%v",
				chunk.ID, row.UserID, row.WorkspaceID)
		}
	}

	calls := generator.snapshot()
	if len(calls) != 2 {
		t.Fatalf("generator batches = %d, want 2 (2 chunks + 1 chunk)", len(calls))
	}
	var sent []string
	for _, call := range calls {
		if call.UserID != "alice" || call.WorkspaceID != "" ||
			call.Provider != "deploy" || call.Model != "embed-model" ||
			call.Dimensions != app.EmbeddingDimensions ||
			call.Trigger != app.RequestTriggerFileEmbedding {
			t.Fatalf("generator params = %+v", call)
		}
		sent = append(sent, call.Inputs...)
	}
	if !reflect.DeepEqual(sent, []string{"alpha chunk", "beta chunk", "gamma chunk"}) {
		t.Fatalf("chunk texts sent = %#v", sent)
	}

	taskIDs := loadChunkTestFileTaskIDs(t, "file_embed_1")
	if taskIDs.ChunkTaskID == "" || taskIDs.EmbeddingTaskID == "" {
		t.Fatalf("file task ids = %+v, want chunk and embedding task ids", taskIDs)
	}
	if *result.EmbeddingTaskID != taskIDs.EmbeddingTaskID {
		t.Fatalf("result embedding task = %q, file embedding task = %q",
			*result.EmbeddingTaskID, taskIDs.EmbeddingTaskID)
	}
	chunkTask := loadChunkTestTask(t, taskIDs.ChunkTaskID)
	if chunkTask.Type != "chunk" || chunkTask.Status != "success" {
		t.Fatalf("chunk task = %+v, want chunk success", chunkTask)
	}
	embeddingTask := loadChunkTestTask(t, taskIDs.EmbeddingTaskID)
	if embeddingTask.Type != "embedding" || embeddingTask.Status != "success" {
		t.Fatalf("embedding task = %+v, want embedding success", embeddingTask)
	}
	requireEmbeddingTaskMetadata(t, embeddingTask, "embed-model", "deploy", 3, 2, 2, 1)

	// Re-running the embedding stage updates the same rows (no duplicates).
	beforeIDs := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.ChunkID != nil {
			beforeIDs[*row.ChunkID] = row.ID
		}
	}
	secondTaskID, err := service.EmbedFileChunks(testContext(t), actor, "file_embed_1")
	if err != nil {
		t.Fatalf("EmbedFileChunks rerun: %v", err)
	}
	if secondTaskID == nil || *secondTaskID == taskIDs.EmbeddingTaskID {
		t.Fatalf("rerun task id = %v, want new task", secondTaskID)
	}
	rerunRows := listIngestEmbeddings(t, "alice", "")
	if len(rerunRows) != 3 {
		t.Fatalf("embedding rows after rerun = %d, want 3", len(rerunRows))
	}
	for _, row := range rerunRows {
		if row.ChunkID == nil || beforeIDs[*row.ChunkID] != row.ID {
			t.Fatalf("rerun changed embedding row identity: %+v", row)
		}
	}
	if secondTask := loadChunkTestTask(t, *secondTaskID); secondTask.Status != "success" {
		t.Fatalf("rerun embedding task = %+v, want success", secondTask)
	}

	// Changing chunk content updates the existing embedding in place.
	execSQL(t, `UPDATE chunks SET text = $1 WHERE id = $2`,
		"alpha chunk updated", embeddingChunkID1)
	beforeUpdated := embeddingsByChunkID(rerunRows)[embeddingChunkID1]
	if _, err := service.EmbedFileChunks(testContext(t), actor, "file_embed_1"); err != nil {
		t.Fatalf("EmbedFileChunks after content update: %v", err)
	}
	updatedRows := listIngestEmbeddings(t, "alice", "")
	if len(updatedRows) != 3 {
		t.Fatalf("embedding rows after update = %d, want 3", len(updatedRows))
	}
	updated := embeddingsByChunkID(updatedRows)[embeddingChunkID1]
	if updated.ID != beforeUpdated.ID {
		t.Fatalf("content update changed embedding row id: %q -> %q",
			beforeUpdated.ID, updated.ID)
	}
	wantUpdated := textEmbeddingVector("alpha chunk updated", app.EmbeddingDimensions)
	if !reflect.DeepEqual(updated.Embeddings, wantUpdated) {
		t.Fatalf("content update did not refresh embedding vector")
	}

	// Re-chunking replaces chunks (cascade deletes old embeddings) and embeds
	// the new content without leaving stale rows.
	worker.setChunks(
		core.DocumentChunk{ID: embeddingChunkID1, PageContent: "alpha re-chunked"},
		core.DocumentChunk{ID: embeddingChunkID2, PageContent: "beta chunk"},
		core.DocumentChunk{ID: embeddingChunkID3, PageContent: "gamma chunk"},
	)
	rechunkResult, err := service.RetryParseFileToChunks(testContext(t), actor, "file_embed_1")
	requireIngestTaskRunningResult(t, rechunkResult, err)
	rechunkedRows := listIngestEmbeddings(t, "alice", "")
	if len(rechunkedRows) != 3 {
		t.Fatalf("embedding rows after re-chunk = %d, want 3", len(rechunkedRows))
	}
	rechunked := embeddingsByChunkID(rechunkedRows)[embeddingChunkID1]
	if !reflect.DeepEqual(
		rechunked.Embeddings,
		textEmbeddingVector("alpha re-chunked", app.EmbeddingDimensions),
	) {
		t.Fatalf("re-chunked embedding does not match new content")
	}
}

func TestKnowledgeIngestEmbeddingModelResolutionWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	execSQL(t, `INSERT INTO user_settings (id, system_agent)
		VALUES ('alice', '{"fileEmbedding":{"model":"personal-model","provider":"personal-provider"}}'::jsonb)`)
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_personal_embed", UserID: "alice", Name: "personal.md", Size: 1024,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ws_embed", UserID: "alice", WorkspaceID: "ws_1",
		Name: "workspace.md", Size: 1024,
	})

	worker := &ingestChunkWorker{}
	worker.setChunks(core.DocumentChunk{
		ID: embeddingChunkID1, PageContent: "personal content",
	})
	generator := &ingestEmbeddingGenerator{}
	service := newEmbeddingIngestService(t, generator, worker)

	personalResult, err := service.IngestUploadedFile(
		testContext(t), app.Actor{UserID: "alice"}, "file_personal_embed",
		wiring.IngestFileOptions{},
	)
	requireIngestTaskRunningResult(t, personalResult, err)
	personalRows := listIngestEmbeddings(t, "alice", "")
	if len(personalRows) != 1 || personalRows[0].Model == nil ||
		*personalRows[0].Model != "personal-model" {
		t.Fatalf("personal embeddings = %+v, want model personal-model", personalRows)
	}
	personalCall := generator.snapshot()[0]
	if personalCall.Provider != "personal-provider" ||
		personalCall.Model != "personal-model" {
		t.Fatalf("personal generator params = %+v", personalCall)
	}
	personalTask := loadChunkTestTask(t, *personalResult.EmbeddingTaskID)
	requireEmbeddingTaskMetadata(t, personalTask, "personal-model", "personal-provider", 1, 1, 2, 1)

	worker.setChunks(core.DocumentChunk{
		ID: embeddingChunkID2, PageContent: "workspace content",
	})
	workspaceActor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	workspaceResult, err := service.IngestUploadedFile(
		testContext(t), workspaceActor, "file_ws_embed", wiring.IngestFileOptions{},
	)
	requireIngestTaskRunningResult(t, workspaceResult, err)
	workspaceRows := listIngestEmbeddings(t, "alice", "ws_1")
	if len(workspaceRows) != 1 || workspaceRows[0].Model == nil ||
		*workspaceRows[0].Model != "embed-model" ||
		workspaceRows[0].WorkspaceID == nil ||
		*workspaceRows[0].WorkspaceID != "ws_1" {
		t.Fatalf("workspace embeddings = %+v, want deploy model in ws_1", workspaceRows)
	}
	workspaceCall := generator.snapshot()[1]
	if workspaceCall.Provider != "deploy" || workspaceCall.Model != "embed-model" ||
		workspaceCall.WorkspaceID != "ws_1" {
		t.Fatalf("workspace generator params = %+v", workspaceCall)
	}
	workspaceTask := loadChunkTestTask(t, *workspaceResult.EmbeddingTaskID)
	requireEmbeddingTaskMetadata(t, workspaceTask, "embed-model", "deploy", 1, 1, 2, 1)
	if personalRows := listIngestEmbeddings(t, "alice", ""); len(personalRows) != 1 {
		t.Fatalf("workspace ingest leaked into personal embeddings: %+v", personalRows)
	}

	// Deployment config fallback uses DEFAULT_FILE_EMBEDDING_MODEL_ITEM when
	// DEFAULT_FILES_CONFIG is unset.
	insertUser(t, "bob")
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_default_embed", UserID: "bob", Name: "default.md", Size: 1024,
	})
	worker.setChunks(core.DocumentChunk{
		ID: embeddingChunkID3, PageContent: "default content",
	})
	fallbackGenerator := &ingestEmbeddingGenerator{}
	fallbackService := newEmbeddingIngestService(
		t,
		fallbackGenerator,
		worker,
		wiring.WithIngestDeploymentFilesConfigReader(
			wiring.NewEnvDeploymentFilesConfigReader(func(string) string { return "" }),
		),
	)
	if _, err := fallbackService.IngestUploadedFile(
		testContext(t), app.Actor{UserID: "bob"}, "file_default_embed",
		wiring.IngestFileOptions{},
	); err != nil {
		t.Fatalf("fallback ingest: %v", err)
	}
	fallbackCall := fallbackGenerator.snapshot()[0]
	if fallbackCall.Provider != app.DefaultFileEmbeddingProvider ||
		fallbackCall.Model != app.DefaultFileEmbeddingModel {
		t.Fatalf("fallback generator params = %+v", fallbackCall)
	}
}

func TestKnowledgeIngestAutoEmbeddingDisabledPreservesBehavior(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_disabled", UserID: "alice", Name: "disabled.md", Size: 1024,
	})
	worker := &ingestChunkWorker{}
	worker.setChunks(
		core.DocumentChunk{ID: embeddingChunkID1, PageContent: "alpha"},
		core.DocumentChunk{ID: embeddingChunkID2, PageContent: "beta"},
	)
	generator := &ingestEmbeddingGenerator{}
	service := newEmbeddingIngestService(
		t,
		generator,
		worker,
		wiring.WithIngestAutoEmbedding(false),
	)
	actor := app.Actor{UserID: "alice"}

	result, err := service.IngestUploadedFile(
		testContext(t), actor, "file_disabled", wiring.IngestFileOptions{},
	)
	if err != nil {
		t.Fatalf("IngestUploadedFile: %v", err)
	}
	if result.TaskStatus != app.AsyncTaskStatusSuccess {
		t.Fatalf("chunk task status = %q, want success", result.TaskStatus)
	}
	if result.EmbeddingTaskID != nil || result.EmbeddingTaskStatus != "" {
		t.Fatalf("disabled embedding result = (%v, %q), want empty",
			result.EmbeddingTaskID, result.EmbeddingTaskStatus)
	}
	if calls := generator.snapshot(); len(calls) != 0 {
		t.Fatalf("disabled config still called generator %d times", len(calls))
	}
	if rows := listIngestEmbeddings(t, "alice", ""); len(rows) != 0 {
		t.Fatalf("disabled config wrote embeddings: %+v", rows)
	}
	if taskCount := countChunkTestTasks(t); taskCount != 1 {
		t.Fatalf("async tasks = %d, want only the chunk task", taskCount)
	}
	if ids := loadChunkTestFileTaskIDs(t, "file_disabled"); ids.EmbeddingTaskID != "" {
		t.Fatalf("disabled config linked embedding task %q", ids.EmbeddingTaskID)
	}
	if _, err := service.EmbedFileChunks(
		testContext(t), actor, "file_disabled",
	); !errors.Is(err, wiring.ErrIngestEmbeddingTriggerUnavailable) {
		t.Fatalf("EmbedFileChunks disabled error = %v, want unavailable", err)
	}

	// No generator at all keeps the previous ingest behavior.
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_no_generator_default", UserID: "alice", Name: "default.md", Size: 1024,
	})
	worker.setChunks(core.DocumentChunk{
		ID: embeddingChunkID3, PageContent: "default content",
	})
	defaultService := newEmbeddingIngestServiceWithoutGenerator(t, worker)
	defaultResult, err := defaultService.IngestUploadedFile(
		testContext(t), actor, "file_no_generator_default", wiring.IngestFileOptions{},
	)
	if err != nil {
		t.Fatalf("default ingest: %v", err)
	}
	if defaultResult.EmbeddingTaskID != nil || countChunkTestTasks(t) != 2 {
		t.Fatalf("no-generator ingest unexpectedly created embedding task: %+v", defaultResult)
	}

	// Explicitly enabling auto-embedding without a generator records a clear
	// task error instead of silently succeeding.
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_no_generator", UserID: "alice", Name: "missing.md", Size: 1024,
	})
	worker.setChunks(core.DocumentChunk{
		ID: embeddingChunkID4, PageContent: "missing generator content",
	})
	misconfigured := wiring.NewKnowledgeIngestService(
		testDB,
		wiring.WithIngestChunkWorker(worker),
		wiring.WithIngestFileContentReader(wiring.FileContentReaderFunc(
			func(context.Context, *store.FileRecord) ([]byte, error) {
				return []byte("content"), nil
			},
		)),
		wiring.WithIngestAutoEmbedding(true),
	)
	misResult, err := misconfigured.IngestUploadedFile(
		testContext(t), actor, "file_no_generator", wiring.IngestFileOptions{},
	)
	if err != nil {
		t.Fatalf("misconfigured ingest: %v", err)
	}
	if misResult.EmbeddingTaskID == nil ||
		misResult.EmbeddingTaskStatus != app.AsyncTaskStatusError {
		t.Fatalf("misconfigured result = %+v, want embedding error task", misResult)
	}
	misTask := loadChunkTestTask(t, *misResult.EmbeddingTaskID)
	requireEmbeddingTaskErrorContains(
		t, misTask, string(app.AsyncTaskErrorTypeTaskTriggerError), "embedding generator is required",
	)
}

func newEmbeddingIngestServiceWithoutGenerator(
	t *testing.T,
	worker app.ContentChunkWorker,
) *wiring.KnowledgeIngestService {
	t.Helper()
	return wiring.NewKnowledgeIngestService(
		testDB,
		wiring.WithIngestChunkWorker(worker),
		wiring.WithIngestFileContentReader(wiring.FileContentReaderFunc(
			func(_ context.Context, file *store.FileRecord) ([]byte, error) {
				return []byte("content:" + file.ID), nil
			},
		)),
	)
}

func TestKnowledgeIngestEmbeddingDimensionMismatchAndRetryWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_bad_dim", UserID: "alice", Name: "bad-dim.md", Size: 1024,
	})
	worker := &ingestChunkWorker{}
	worker.setChunks(
		core.DocumentChunk{ID: embeddingChunkID1, PageContent: "alpha"},
		core.DocumentChunk{ID: embeddingChunkID2, PageContent: "beta"},
	)
	generator := &ingestEmbeddingGenerator{
		hook: func(_ context.Context, params app.EmbeddingParams) (app.EmbeddingResponse, error) {
			inputs := params.Inputs
			if len(inputs) == 0 {
				inputs = []string{params.Input}
			}
			vectors := make([][]float32, len(inputs))
			for i, text := range inputs {
				vectors[i] = textEmbeddingVector(text, params.Dimensions-1)
			}
			return app.EmbeddingResponse{Embeddings: vectors}, nil
		},
	}
	service := newEmbeddingIngestService(t, generator, worker)
	actor := app.Actor{UserID: "alice"}

	result, err := service.IngestUploadedFile(
		testContext(t), actor, "file_bad_dim", wiring.IngestFileOptions{},
	)
	if err != nil {
		t.Fatalf("IngestUploadedFile: %v", err)
	}
	if result.TaskStatus != app.AsyncTaskStatusSuccess {
		t.Fatalf("chunk task status = %q, want success", result.TaskStatus)
	}
	if result.EmbeddingTaskID == nil ||
		result.EmbeddingTaskStatus != app.AsyncTaskStatusError {
		t.Fatalf("embedding task = (%v, %q), want error",
			result.EmbeddingTaskID, result.EmbeddingTaskStatus)
	}
	badTask := loadChunkTestTask(t, *result.EmbeddingTaskID)
	requireEmbeddingTaskErrorContains(
		t,
		badTask,
		string(app.AsyncTaskErrorTypeEmbeddingError),
		"dimension 1023, want 1024",
	)
	if rows := listIngestEmbeddings(t, "alice", ""); len(rows) != 0 {
		t.Fatalf("dimension mismatch wrote embeddings: %d rows", len(rows))
	}
	if chunks := listIngestDocumentChunks(t, "alice", "", result.Document.ID); len(chunks) != 2 {
		t.Fatalf("dimension mismatch lost chunks: %d, want 2", len(chunks))
	}

	// Clearing the provider failure and retrying fills every chunk.
	generator.setHook(nil)
	retryTaskID, err := service.EmbedFileChunks(testContext(t), actor, "file_bad_dim")
	if err != nil {
		t.Fatalf("EmbedFileChunks retry: %v", err)
	}
	if retryTaskID == nil {
		t.Fatal("retry returned nil task id")
	}
	retryTask := loadChunkTestTask(t, *retryTaskID)
	if retryTask.Status != "success" {
		t.Fatalf("retry embedding task = %+v, want success", retryTask)
	}
	if rows := listIngestEmbeddings(t, "alice", ""); len(rows) != 2 {
		t.Fatalf("retry embeddings = %d, want 2", len(rows))
	}
}

func TestKnowledgeIngestEmbeddingBatchFailureAndRetryWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_batch_fail", UserID: "alice", Name: "batch.md", Size: 1024,
	})
	worker := &ingestChunkWorker{}
	worker.setChunks(
		core.DocumentChunk{ID: embeddingChunkID1, PageContent: "first"},
		core.DocumentChunk{ID: embeddingChunkID2, PageContent: "second"},
		core.DocumentChunk{ID: embeddingChunkID3, PageContent: "third"},
	)
	providerErr := errors.New("provider batch failed")
	generator := &ingestEmbeddingGenerator{}
	generator.setHook(func(_ context.Context, params app.EmbeddingParams) (app.EmbeddingResponse, error) {
		for _, text := range params.Inputs {
			if text == "third" {
				return app.EmbeddingResponse{}, providerErr
			}
		}
		vectors := make([][]float32, len(params.Inputs))
		for i, text := range params.Inputs {
			vectors[i] = textEmbeddingVector(text, params.Dimensions)
		}
		return app.EmbeddingResponse{Embeddings: vectors}, nil
	})
	service := newEmbeddingIngestService(t, generator, worker)
	actor := app.Actor{UserID: "alice"}

	result, err := service.IngestUploadedFile(
		testContext(t), actor, "file_batch_fail", wiring.IngestFileOptions{},
	)
	if err != nil {
		t.Fatalf("IngestUploadedFile: %v", err)
	}
	if result.EmbeddingTaskID == nil ||
		result.EmbeddingTaskStatus != app.AsyncTaskStatusError {
		t.Fatalf("embedding task = (%v, %q), want error",
			result.EmbeddingTaskID, result.EmbeddingTaskStatus)
	}
	failedTask := loadChunkTestTask(t, *result.EmbeddingTaskID)
	requireEmbeddingTaskErrorContains(
		t,
		failedTask,
		string(app.AsyncTaskErrorTypeEmbeddingError),
		"provider batch failed",
	)
	partialRows := listIngestEmbeddings(t, "alice", "")
	if len(partialRows) != 2 {
		t.Fatalf("partial embeddings = %d, want valid first batch only (2)", len(partialRows))
	}
	failedBatchByChunk := embeddingsByChunkID(partialRows)
	if _, ok := failedBatchByChunk[embeddingChunkID3]; ok {
		t.Fatalf("failed batch wrote embedding for third chunk")
	}
	if failedTask.Duration.Valid {
		t.Fatalf("failed task duration = %+v, want NULL", failedTask.Duration)
	}

	// Retry fills the missing batch and keeps one row per chunk.
	generator.setHook(nil)
	retryTaskID, err := service.EmbedFileChunks(testContext(t), actor, "file_batch_fail")
	if err != nil {
		t.Fatalf("EmbedFileChunks retry: %v", err)
	}
	if retryTask := loadChunkTestTask(t, *retryTaskID); retryTask.Status != "success" {
		t.Fatalf("retry task = %+v, want success", retryTask)
	}
	retriedRows := listIngestEmbeddings(t, "alice", "")
	if len(retriedRows) != 3 {
		t.Fatalf("retry embeddings = %d, want 3", len(retriedRows))
	}
	retriedByChunk := embeddingsByChunkID(retriedRows)
	for _, chunkID := range []string{
		embeddingChunkID1, embeddingChunkID2, embeddingChunkID3,
	} {
		row, ok := retriedByChunk[chunkID]
		if !ok {
			t.Fatalf("chunk %s missing after retry", chunkID)
		}
		if row.ChunkID == nil || *row.ChunkID != chunkID {
			t.Fatalf("retry embedding scope = %+v", row)
		}
	}
	if len(retriedByChunk[embeddingChunkID1].Embeddings) != app.EmbeddingDimensions {
		t.Fatalf("retry vector is not 1024-dimensional")
	}
}

func TestKnowledgeIngestEmbeddingCancellationPropagatesWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_cancel", UserID: "alice", Name: "cancel.md", Size: 1024,
	})
	worker := &ingestChunkWorker{}
	worker.setChunks(
		core.DocumentChunk{ID: embeddingChunkID1, PageContent: "alpha"},
		core.DocumentChunk{ID: embeddingChunkID2, PageContent: "beta"},
	)
	started := make(chan struct{}, 1)
	generator := &ingestEmbeddingGenerator{}
	generator.setHook(func(ctx context.Context, _ app.EmbeddingParams) (app.EmbeddingResponse, error) {
		started <- struct{}{}
		<-ctx.Done()
		return app.EmbeddingResponse{}, ctx.Err()
	})
	service := newEmbeddingIngestService(t, generator, worker)
	actor := app.Actor{UserID: "alice"}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := service.IngestUploadedFile(
			ctx, actor, "file_cancel", wiring.IngestFileOptions{},
		)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("embedding generator was not called")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("IngestUploadedFile error = %v, want context.Canceled", err)
	}

	taskIDs := loadChunkTestFileTaskIDs(t, "file_cancel")
	if taskIDs.ChunkTaskID == "" || taskIDs.EmbeddingTaskID == "" {
		t.Fatalf("task ids after cancellation = %+v", taskIDs)
	}
	chunkTask := loadChunkTestTask(t, taskIDs.ChunkTaskID)
	if chunkTask.Status != "success" {
		t.Fatalf("chunk task after cancellation = %+v, want success", chunkTask)
	}
	embeddingTask := loadChunkTestTask(t, taskIDs.EmbeddingTaskID)
	if embeddingTask.Status != "error" {
		t.Fatalf("embedding task after cancellation = %+v, want error", embeddingTask)
	}
	requireEmbeddingTaskErrorContains(
		t,
		embeddingTask,
		string(app.AsyncTaskErrorTypeTaskCancelled),
		"context canceled",
	)
	if rows := listIngestEmbeddings(t, "alice", ""); len(rows) != 0 {
		t.Fatalf("canceled embedding wrote %d rows, want 0", len(rows))
	}
}

func TestKnowledgeIngestEmbeddingTimeoutPropagatesWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_timeout", UserID: "alice", Name: "timeout.md", Size: 1024,
	})
	worker := &ingestChunkWorker{}
	worker.setChunks(core.DocumentChunk{ID: embeddingChunkID1, PageContent: "alpha"})
	started := make(chan struct{}, 1)
	generator := &ingestEmbeddingGenerator{}
	generator.setHook(func(ctx context.Context, _ app.EmbeddingParams) (app.EmbeddingResponse, error) {
		started <- struct{}{}
		<-ctx.Done()
		return app.EmbeddingResponse{}, ctx.Err()
	})
	service := newEmbeddingIngestService(t, generator, worker)
	actor := app.Actor{UserID: "alice"}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := service.IngestUploadedFile(
		ctx, actor, "file_timeout", wiring.IngestFileOptions{},
	)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("IngestUploadedFile error = %v, want context.DeadlineExceeded", err)
	}
	select {
	case <-started:
	default:
		t.Fatal("embedding generator was not called before timeout")
	}
	taskIDs := loadChunkTestFileTaskIDs(t, "file_timeout")
	if taskIDs.EmbeddingTaskID == "" {
		t.Fatalf("timeout did not create embedding task: %+v", taskIDs)
	}
	embeddingTask := loadChunkTestTask(t, taskIDs.EmbeddingTaskID)
	if embeddingTask.Status != "error" {
		t.Fatalf("embedding task after timeout = %+v, want error", embeddingTask)
	}
	requireEmbeddingTaskErrorContains(
		t,
		embeddingTask,
		string(app.AsyncTaskErrorTypeTimeout),
		"deadline exceeded",
	)
	if rows := listIngestEmbeddings(t, "alice", ""); len(rows) != 0 {
		t.Fatalf("timed-out embedding wrote %d rows, want 0", len(rows))
	}
}
