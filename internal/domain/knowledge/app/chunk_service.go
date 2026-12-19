package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// ChunkService ports apps/server/src/services/chunk/index.ts. Every file read
// and write, async-task create/query/update, chunk content call and async
// task trigger goes through an injected port; the service itself performs no
// I/O.
type ChunkService struct {
	userID      string
	workspaceID string
	files       ChunkFileStore
	asyncTasks  AsyncTaskStore
	chunker     ContentChunker
	trigger     AsyncTaskTrigger
}

// NewChunkService constructs a ChunkService from its dependency set.
func NewChunkService(config ChunkServiceConfig) *ChunkService {
	return &ChunkService{
		userID:      config.UserID,
		workspaceID: config.WorkspaceID,
		files:       config.Files,
		asyncTasks:  config.AsyncTasks,
		chunker:     config.Chunker,
		trigger:     config.Trigger,
	}
}

// ChunkContent mirrors ChunkService.chunkContent: it delegates to the
// ContentChunk port unchanged.
func (s *ChunkService) ChunkContent(
	ctx context.Context,
	params ChunkContentParams,
) (core.ChunkResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return core.ChunkResult{}, err
	}
	if s == nil || s.chunker == nil {
		return core.ChunkResult{}, configError(ErrContentChunkerRequired)
	}
	return s.chunker.ChunkContent(ctx, params)
}

// AsyncEmbeddingFileChunks mirrors ChunkService.asyncEmbeddingFileChunks in
// apps/server/src/services/chunk/index.ts.
//
// A missing file returns (nil, nil). Otherwise it creates a Pending Embedding
// async task, points the file's embeddingTaskId at it, and triggers the
// embedding async procedure. If the trigger rejects, the task's current state
// is read first: a task the business procedure already marked Error keeps that
// error and the task id is returned; otherwise the task is updated to the
// baseline TaskTriggerError and the task id is returned. Port errors
// propagate.
func (s *ChunkService) AsyncEmbeddingFileChunks(
	ctx context.Context,
	fileID string,
) (*string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.files == nil {
		return nil, configError(ErrChunkFileStoreRequired)
	}

	file, err := s.files.FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, nil
	}
	if s.asyncTasks == nil {
		return nil, configError(ErrAsyncTaskStoreRequired)
	}

	taskID, err := s.asyncTasks.Create(ctx, AsyncTaskCreateParams{
		Status: AsyncTaskStatusPending,
		Type:   AsyncTaskTypeEmbedding,
	})
	if err != nil {
		return nil, err
	}

	embeddingTaskID := taskID
	if err := s.files.Update(ctx, fileID, ChunkFileUpdate{
		EmbeddingTaskID: &embeddingTaskID,
	}); err != nil {
		return nil, err
	}

	if s.trigger == nil {
		return nil, configError(ErrAsyncTaskTriggerRequired)
	}
	if err := s.trigger.TriggerEmbeddingChunks(ctx, EmbeddingChunksTriggerParams{
		UserID:      s.userID,
		FileID:      fileID,
		TaskID:      taskID,
		WorkspaceID: s.workspaceID,
	}); err != nil {
		task, findErr := s.asyncTasks.FindByID(ctx, taskID)
		if findErr != nil {
			return nil, findErr
		}
		if task != nil && task.Status == AsyncTaskStatusError {
			// The async procedure ran and rejected the task itself (for example
			// the vector quota middleware recorded an error); keep that error.
			return taskIDPtr(taskID), nil
		}
		status := AsyncTaskStatusError
		if updateErr := s.asyncTasks.Update(ctx, taskID, AsyncTaskUpdateParams{
			Status: &status,
			Error:  NewAsyncTaskError(AsyncTaskErrorTypeTaskTriggerError, TaskTriggerErrorMessage),
		}); updateErr != nil {
			return nil, updateErr
		}
	}

	return taskIDPtr(taskID), nil
}

// AsyncParseFileToChunks mirrors ChunkService.asyncParseFileToChunks in
// apps/server/src/services/chunk/index.ts.
//
// A missing file returns (nil, nil). skipExist with an existing chunkTaskId
// returns (nil, nil). A filename whose extension has no chunking loader
// (core.ChunkingLoaderType is empty) returns (nil, nil) without creating a
// task. Otherwise an async task is created (Error when size >
// core.MaxFileParseSize, else Processing), the file's chunkTaskId is set,
//
//   - oversized files: the task is marked Error with FileTooLargeToParse and
//     core.FileParseSizeLimitErrorMessage and the task id is returned without
//     triggering anything;
//   - otherwise the parse procedure is triggered and the task id is returned.
//     A trigger failure marks the task Error with TaskTriggerError using the
//     baseline message regardless of its current status.
func (s *ChunkService) AsyncParseFileToChunks(
	ctx context.Context,
	fileID string,
	skipExist bool,
) (*string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.files == nil {
		return nil, configError(ErrChunkFileStoreRequired)
	}

	file, err := s.files.FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, nil
	}
	if skipExist && file.ChunkTaskID != "" {
		return nil, nil
	}
	if core.ChunkingLoaderType(file.Name) == "" {
		return nil, nil
	}
	if s.asyncTasks == nil {
		return nil, configError(ErrAsyncTaskStoreRequired)
	}

	initialStatus := AsyncTaskStatusProcessing
	if file.Size > core.MaxFileParseSize {
		initialStatus = AsyncTaskStatusError
	}
	taskID, err := s.asyncTasks.Create(ctx, AsyncTaskCreateParams{
		Status: initialStatus,
		Type:   AsyncTaskTypeChunking,
	})
	if err != nil {
		return nil, err
	}

	chunkTaskID := taskID
	if err := s.files.Update(ctx, fileID, ChunkFileUpdate{
		ChunkTaskID: &chunkTaskID,
	}); err != nil {
		return nil, err
	}

	if file.Size > core.MaxFileParseSize {
		status := AsyncTaskStatusError
		if err := s.asyncTasks.Update(ctx, taskID, AsyncTaskUpdateParams{
			Status: &status,
			Error: NewAsyncTaskError(
				AsyncTaskErrorTypeFileTooLargeToParse,
				core.FileParseSizeLimitErrorMessage,
			),
		}); err != nil {
			return nil, err
		}
		return taskIDPtr(taskID), nil
	}

	if s.trigger == nil {
		return nil, configError(ErrAsyncTaskTriggerRequired)
	}
	if err := s.trigger.TriggerParseFileToChunks(ctx, ParseFileToChunksTriggerParams{
		UserID:      s.userID,
		FileID:      fileID,
		TaskID:      taskID,
		WorkspaceID: s.workspaceID,
	}); err != nil {
		status := AsyncTaskStatusError
		if updateErr := s.asyncTasks.Update(ctx, taskID, AsyncTaskUpdateParams{
			Status: &status,
			Error:  NewAsyncTaskError(AsyncTaskErrorTypeTaskTriggerError, TaskTriggerErrorMessage),
		}); updateErr != nil {
			return nil, updateErr
		}
	}

	return taskIDPtr(taskID), nil
}

func taskIDPtr(taskID string) *string {
	copied := taskID
	return &copied
}
