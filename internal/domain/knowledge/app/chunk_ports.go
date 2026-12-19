package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// ChunkFileStore replaces FileModel.findById and FileModel.update for the
// chunk orchestration. Implementations own the caller's user/workspace
// ownership filtering and ordinary access scope; FindByID returns (nil, nil)
// when no file is visible to the caller.
type ChunkFileStore interface {
	FindByID(ctx context.Context, fileID string) (*ChunkFileRecord, error)
	Update(ctx context.Context, fileID string, update ChunkFileUpdate) error
}

// AsyncTaskStore replaces AsyncTaskModel.create/findById/update. FindByID
// returns (nil, nil) when the task is not visible in the caller's scope.
type AsyncTaskStore interface {
	Create(ctx context.Context, params AsyncTaskCreateParams) (string, error)
	FindByID(ctx context.Context, taskID string) (*AsyncTaskRecord, error)
	Update(ctx context.Context, taskID string, params AsyncTaskUpdateParams) error
}

// AsyncTaskTrigger replaces the dynamic `createAsyncCaller({ userId })` call
// and the async router file procedures: file.embeddingChunks and
// file.parseFileToChunks. Each method returns nil when the procedure was
// accepted; a non-nil error represents the rejected promise the baseline
// catches (business middleware rejecting the task itself, or a trigger
// failure). The implementation is bound to the caller's user scope, matching
// createAsyncCaller.
type AsyncTaskTrigger interface {
	TriggerEmbeddingChunks(ctx context.Context, params EmbeddingChunksTriggerParams) error
	TriggerParseFileToChunks(ctx context.Context, params ParseFileToChunksTriggerParams) error
}

// ContentChunkWorker replaces chunkContentInWorker: it splits one file into
// chunks on the shared parse worker. Implementations may return
// core.FileParseError / core.FileParseBudgetError so ContentChunk can apply
// the baseline shared-limit short circuit.
type ContentChunkWorker interface {
	ChunkContentInWorker(
		ctx context.Context,
		filename string,
		content []byte,
	) ([]core.DocumentChunk, error)
}

// ContentChunkWorkerFunc adapts a function to ContentChunkWorker.
type ContentChunkWorkerFunc func(
	ctx context.Context,
	filename string,
	content []byte,
) ([]core.DocumentChunk, error)

// ChunkContentInWorker implements ContentChunkWorker.
func (f ContentChunkWorkerFunc) ChunkContentInWorker(
	ctx context.Context,
	filename string,
	content []byte,
) ([]core.DocumentChunk, error) {
	return f(ctx, filename, content)
}

// ContentChunker replaces the ContentChunk module: ChunkService.chunkContent
// delegates to it. *ContentChunk implements this port.
type ContentChunker interface {
	ChunkContent(ctx context.Context, params ChunkContentParams) (core.ChunkResult, error)
}

// ContentChunkerFunc adapts a function to ContentChunker.
type ContentChunkerFunc func(
	ctx context.Context,
	params ChunkContentParams,
) (core.ChunkResult, error)

// ChunkContent implements ContentChunker.
func (f ContentChunkerFunc) ChunkContent(
	ctx context.Context,
	params ChunkContentParams,
) (core.ChunkResult, error) {
	return f(ctx, params)
}
