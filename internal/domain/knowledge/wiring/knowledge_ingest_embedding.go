package wiring

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var (
	// ErrIngestEmbeddingGeneratorRequired reports auto-embedding enabled
	// without an injected SearchEmbeddingGenerator.
	ErrIngestEmbeddingGeneratorRequired = errors.New(
		"knowledge/wiring: ingest embedding generator is required",
	)
	// ErrIngestEmbeddingModelRequired reports an empty provider/model resolved
	// for file chunk embedding.
	ErrIngestEmbeddingModelRequired = errors.New(
		"knowledge/wiring: ingest embedding provider and model are required",
	)
)

func (s *KnowledgeIngestService) embeddingEnabled() bool {
	if s == nil {
		return false
	}
	if s.autoEmbedding != nil {
		return *s.autoEmbedding
	}
	return s.embedding != nil
}

func (s *KnowledgeIngestService) embeddingWriterFor(
	actor app.Actor,
) app.ChunkEmbeddingWriter {
	if s.embeddingWriter != nil {
		return s.embeddingWriter
	}
	return &embeddingStoreWriter{
		store: store.NewEmbeddingStore(s.db, store.EmbeddingStoreOptions{
			UserID:      actor.UserID,
			WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		}),
	}
}

// embeddingStoreWriter adapts store.EmbeddingStore bulk upsert to the app
// chunk embedding writer port. It is immutable after construction and safe for
// concurrent use because the underlying store is request-scoped and uses the
// database/sql pool.
type embeddingStoreWriter struct {
	store *store.EmbeddingStore
}

var _ app.ChunkEmbeddingWriter = (*embeddingStoreWriter)(nil)

func (w *embeddingStoreWriter) UpsertChunkEmbeddings(
	ctx context.Context,
	inputs []app.ChunkEmbeddingInput,
) (int64, error) {
	if w == nil || w.store == nil {
		return 0, store.ErrNilDB
	}
	if len(inputs) == 0 {
		return 0, nil
	}
	records := make([]store.EmbeddingInput, len(inputs))
	for i, input := range inputs {
		chunkID := input.ChunkID
		model := input.Model
		records[i] = store.EmbeddingInput{
			ChunkID:    &chunkID,
			Embeddings: input.Embeddings,
			Model:      &model,
		}
	}
	return w.store.BulkUpsert(ctx, records)
}

// TriggerEmbeddingChunks executes the baseline file.embeddingChunks procedure
// synchronously. It resolves the embedding model/provider, reads chunk texts
// from document_chunks (falling back to file_chunks), embeds them in batches
// through the injected SearchEmbeddingGenerator and upserts the validated
// vectors into the embedding store.
//
// Task semantics mirror the baseline procedure:
//   - the task transitions pending -> processing -> success or error;
//   - provider, validation and database failures are recorded as the task's
//     EmbeddingError (or ServerError while loading inputs) and returned;
//   - caller cancellation/deadline is recorded as TaskCancelled/Timeout with a
//     detached context and the original context error is returned;
//   - success stores duration and embedding metadata (model/provider/dimensions
//     /chunkCount/batchCount/batchSize/concurrency/trigger).
func (t *ingestParseTrigger) TriggerEmbeddingChunks(
	ctx context.Context,
	params app.EmbeddingChunksTriggerParams,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil || t.service == nil || t.service.db == nil {
		return store.ErrNilDB
	}
	service := t.service
	if !service.embeddingEnabled() {
		return ErrIngestEmbeddingTriggerUnavailable
	}
	if service.embedding == nil {
		return t.recordEmbeddingFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeTaskTriggerError,
			ErrIngestEmbeddingGeneratorRequired.Error(),
			ErrIngestEmbeddingGeneratorRequired,
		)
	}

	file, err := t.files.FindByID(ctx, params.FileID)
	if err != nil {
		return err
	}
	if file == nil {
		return t.recordEmbeddingFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeTaskTriggerError,
			"File not found",
			store.ErrFileNotFound,
		)
	}
	task, err := t.tasks.FindByID(ctx, params.TaskID)
	if err != nil {
		return err
	}
	if task == nil {
		return store.ErrAsyncTaskNotFound
	}

	model, err := app.ResolveFileEmbeddingModel(
		ctx,
		app.FileEmbeddingModelDependencies{
			UserSettings:          service.userSettings,
			DeploymentFilesConfig: service.deploymentFilesConfig,
		},
		params.UserID,
		params.WorkspaceID,
	)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return t.failCanceled(ctx, params.TaskID, ctxErr)
		}
		return t.recordEmbeddingFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeTaskTriggerError,
			err.Error(),
			err,
		)
	}
	if strings.TrimSpace(model.Provider) == "" || strings.TrimSpace(model.Model) == "" {
		modelErr := fmt.Errorf(
			"%w: provider=%q model=%q",
			ErrIngestEmbeddingModelRequired, model.Provider, model.Model,
		)
		return t.recordEmbeddingFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeTaskTriggerError,
			modelErr.Error(),
			modelErr,
		)
	}

	processing := app.AsyncTaskStatusProcessing
	if err := t.tasks.Update(ctx, params.TaskID, app.AsyncTaskUpdateParams{
		Status: &processing,
	}); err != nil {
		return err
	}
	startedAt := time.Now()

	chunks, err := t.embeddingChunkTexts(ctx, params.FileID)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return t.failCanceled(ctx, params.TaskID, ctxErr)
		}
		return t.recordEmbeddingFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeServerError,
			err.Error(),
			err,
		)
	}

	embedder := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
		UserID:      t.actor.UserID,
		WorkspaceID: t.actor.WorkspaceID,
		Provider:    model.Provider,
		Model:       model.Model,
		Dimensions:  app.EmbeddingDimensions,
		BatchSize:   service.embeddingBatchSize,
		Concurrency: service.embeddingConcurrency,
		Trigger:     app.RequestTriggerFileEmbedding,
		Generator:   service.embedding,
		Writer:      service.embeddingWriterFor(t.actor),
	})
	if err := embedder.EmbedChunks(ctx, chunks); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return t.failCanceled(ctx, params.TaskID, ctxErr)
		}
		errorType := app.AsyncTaskErrorTypeEmbeddingError
		if errors.Is(err, context.Canceled) {
			errorType = app.AsyncTaskErrorTypeTaskCancelled
		} else if errors.Is(err, context.DeadlineExceeded) {
			errorType = app.AsyncTaskErrorTypeTimeout
		}
		return t.recordEmbeddingFailure(
			ctx, params.TaskID, errorType, err.Error(), err,
		)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return t.failCanceled(ctx, params.TaskID, ctxErr)
	}

	duration := int(time.Since(startedAt).Milliseconds())
	success := app.AsyncTaskStatusSuccess
	return t.tasks.Update(ctx, params.TaskID, app.AsyncTaskUpdateParams{
		Status:   &success,
		Duration: &duration,
		Metadata: embeddingSuccessMetadata(
			model,
			len(chunks),
			service.embeddingBatchSize,
			service.embeddingConcurrency,
		),
	})
}

func (t *ingestParseTrigger) recordEmbeddingFailure(
	ctx context.Context,
	taskID string,
	errorType app.AsyncTaskErrorType,
	detail string,
	cause error,
) error {
	recordErr := t.recordFailure(ctx, taskID, errorType, detail)
	if recordErr != nil {
		return errors.Join(cause, recordErr)
	}
	return cause
}

func (t *ingestParseTrigger) embeddingChunkTexts(
	ctx context.Context,
	fileID string,
) ([]app.EmbeddingChunk, error) {
	document, err := t.service.documentStore(t.actor).FindByFileID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	var texts []store.ChunkTextRecord
	if document != nil {
		texts, err = t.chunks.GetChunksTextByDocumentID(ctx, document.ID)
		if err != nil {
			return nil, err
		}
	}
	if len(texts) == 0 {
		texts, err = t.chunks.GetChunksTextByFileID(ctx, fileID)
		if err != nil {
			return nil, err
		}
	}
	chunks := make([]app.EmbeddingChunk, len(texts))
	for i, item := range texts {
		chunks[i] = app.EmbeddingChunk{ID: item.ID, Text: item.Text}
	}
	return chunks, nil
}

func embeddingSuccessMetadata(
	model app.FilesConfigItem,
	chunkCount int,
	batchSize int,
	concurrency int,
) map[string]any {
	batchCount := 0
	if chunkCount > 0 && batchSize > 0 {
		batchCount = (chunkCount + batchSize - 1) / batchSize
	}
	return map[string]any{
		"model":       model.Model,
		"provider":    model.Provider,
		"dimensions":  app.EmbeddingDimensions,
		"chunkCount":  chunkCount,
		"batchCount":  batchCount,
		"batchSize":   batchSize,
		"concurrency": concurrency,
		"trigger":     app.RequestTriggerFileEmbedding,
	}
}
