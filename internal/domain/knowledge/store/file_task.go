package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrFileNotFound reports that a file does not exist, is soft-deleted, carries
// agent-share provenance, or is outside the caller's scope.
var ErrFileNotFound = fmt.Errorf("%w: file", ErrNotFound)

// FileTaskUpdate patches the async-task links on a file. Optional
// distinguishes an omitted field from an explicit SQL NULL.
type FileTaskUpdate struct {
	ChunkTaskID     Optional[*string]
	EmbeddingTaskID Optional[*string]
}

// UpdateTaskIDs writes chunk_task_id / embedding_task_id for a file in the
// caller's read scope and refreshes updated_at, matching FileModel.update.
//
// The scope, ordinary file-access provenance filter and is_deleted IS NOT TRUE
// guard match FileStore.FindByID with IncludeTrashed unset. A missing,
// soft-deleted or out-of-scope file returns ErrFileNotFound. The database
// still enforces the async_tasks foreign keys, so an unknown task id surfaces
// as a reference WriteError.
func (s *FileStore) UpdateTaskIDs(
	ctx context.Context,
	fileID string,
	patch FileTaskUpdate,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}

	sets := make([]string, 0, 3)
	args := []any{fileID}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}

	if patch.ChunkTaskID.Set {
		add("chunk_task_id", nullableString(patch.ChunkTaskID.Value))
	}
	if patch.EmbeddingTaskID.Set {
		add("embedding_task_id", nullableString(patch.EmbeddingTaskID.Value))
	}
	add("updated_at", time.Now().UTC())

	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE files
		 SET %s
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
			AND %s
		 RETURNING id`,
		strings.Join(sets, ", "), scopeSQL, ordinaryFileAccessPredicate,
	)

	var updatedID string
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFileNotFound
	}
	if err != nil {
		return mapWriteError("update file task ids", ctx, err)
	}
	return nil
}
