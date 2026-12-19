package wiring

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.ChunkFileStore = (*ChunkFileStore)(nil)

// ChunkFileStore adapts the request-scoped store.FileStore to
// app.ChunkFileStore for the chunk orchestration.
//
// FindByID maps the file row (including chunkTaskId / embeddingTaskId) to
// app.ChunkFileRecord, returning (nil, nil) when the file is missing, outside
// the caller's scope, soft-deleted or carries agentShare provenance. Update
// writes the provided task-id fields through store.FileStore.UpdateTaskIDs
// with the same scope, provenance and soft-delete guards as FileStore.FindByID.
//
// The adapter is immutable after construction and safe for concurrent use.
// Build one per authenticated request so the caller and workspace scope are
// never shared across requests.
type ChunkFileStore struct {
	db    *sql.DB
	actor app.Actor
}

// NewChunkFileStore builds a chunk file store bound to actor's request scope.
// actor.WorkspaceID empty or whitespace-only selects personal mode, matching
// store.NewFileStore and the baseline FileModel constructor.
func NewChunkFileStore(db *sql.DB, actor app.Actor) *ChunkFileStore {
	return &ChunkFileStore{
		db:    db,
		actor: actor,
	}
}

func (s *ChunkFileStore) newFileStore() *store.FileStore {
	return store.NewFileStore(s.db, store.FileStoreOptions{
		UserID:      s.actor.UserID,
		WorkspaceID: workspaceIDPtr(s.actor.WorkspaceID),
	})
}

// FindByID returns the visible file mapped to app.ChunkFileRecord, or
// (nil, nil) when no row is visible to the caller's scope.
func (s *ChunkFileStore) FindByID(
	ctx context.Context,
	fileID string,
) (*app.ChunkFileRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}

	record, err := s.newFileStore().FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	return &app.ChunkFileRecord{
		ID:              record.ID,
		Name:            record.Name,
		Size:            int64(record.Size),
		ChunkTaskID:     record.ChunkTaskID,
		EmbeddingTaskID: record.EmbeddingTaskID,
	}, nil
}

// Update writes chunkTaskId and/or embeddingTaskId for a visible file. Nil
// pointers are left untouched, matching FileModel.update's partial payloads.
// Missing, soft-deleted or out-of-scope files surface as
// store.ErrFileNotFound; foreign-key and UUID errors stay typed store
// WriteErrors.
func (s *ChunkFileStore) Update(
	ctx context.Context,
	fileID string,
	update app.ChunkFileUpdate,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.db == nil {
		return store.ErrNilDB
	}

	patch := store.FileTaskUpdate{}
	if update.ChunkTaskID != nil {
		patch.ChunkTaskID = store.SetOptional(copyStringPtr(update.ChunkTaskID))
	}
	if update.EmbeddingTaskID != nil {
		patch.EmbeddingTaskID = store.SetOptional(copyStringPtr(update.EmbeddingTaskID))
	}
	return s.newFileStore().UpdateTaskIDs(ctx, fileID, patch)
}
