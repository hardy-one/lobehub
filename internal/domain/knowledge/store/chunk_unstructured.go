package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// UnstructuredChunkInput is the writable payload for public.unstructured_chunks.
//
// Unlike the baseline bulkCreateUnstructuredChunks, UserID and WorkspaceID
// always come from the store scope; callers cannot override the scope on a row.
type UnstructuredChunkInput struct {
	ID          string
	Text        *string
	Metadata    map[string]any
	Index       *int
	Type        *string
	ParentID    *string
	CompositeID *string
	ClientID    *string
	FileID      *string
}

// UnstructuredChunkRecord is the full projection of a public.unstructured_chunks
// row returned by BulkCreateUnstructuredChunks.
type UnstructuredChunkRecord struct {
	ID          string
	Text        *string
	Metadata    map[string]any
	Index       *int
	Type        *string
	ParentID    *string
	CompositeID *string
	ClientID    *string
	UserID      *string
	WorkspaceID *string
	FileID      *string
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const unstructuredChunkColumns = `id, text, metadata, index, type, created_at,
	updated_at, parent_id, composite_id, user_id, file_id, accessed_at,
	client_id, workspace_id`

// BulkCreateUnstructuredChunks inserts unstructured chunks in the caller's
// scope. Empty input returns an empty slice without querying the database.
func (s *ChunkStore) BulkCreateUnstructuredChunks(
	ctx context.Context,
	inputs []UnstructuredChunkInput,
) ([]UnstructuredChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if len(inputs) == 0 {
		return []UnstructuredChunkRecord{}, nil
	}

	now := s.clock().UTC()
	rows := make([]UnstructuredChunkRecord, len(inputs))
	metadataArgs := make([]any, len(inputs))
	for i, input := range inputs {
		id := input.ID
		if id == "" {
			id = uuid.NewString()
		}
		metadataArg, err := encodeJSONArg("metadata", input.Metadata)
		if err != nil {
			return nil, err
		}
		metadataArgs[i] = metadataArg
		rows[i] = UnstructuredChunkRecord{
			ID:          id,
			Text:        cloneStringPtr(input.Text),
			Metadata:    decodeJSONArg(metadataArg),
			Index:       cloneIntPtr(input.Index),
			Type:        cloneStringPtr(input.Type),
			ParentID:    cloneStringPtr(input.ParentID),
			CompositeID: cloneStringPtr(input.CompositeID),
			ClientID:    cloneStringPtr(input.ClientID),
			UserID:      stringPtrOrNil(s.scope.userID),
			WorkspaceID: s.workspaceStringPtr(),
			FileID:      cloneStringPtr(input.FileID),
			AccessedAt:  now,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("bulk create unstructured chunks", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	for start := 0; start < len(rows); start += ChunkInsertBatchSize {
		end := start + ChunkInsertBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		placeholders := make([]string, 0, end-start)
		args := make([]any, 0, (end-start)*14)
		for i := start; i < end; i++ {
			base := len(args) + 1
			placeholders = append(placeholders, fmt.Sprintf(
				"($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d)",
				base, base+1, base+2, base+3, base+4, base+5, base+6,
				base+7, base+8, base+9, base+10, base+11, base+12, base+13,
			))
			row := rows[i]
			args = append(args,
				row.ID,
				nullableString(row.Text),
				metadataArgs[i],
				nullableInt(row.Index),
				nullableString(row.Type),
				row.CreatedAt,
				row.UpdatedAt,
				nullableString(row.ParentID),
				nullableString(row.CompositeID),
				s.scope.userID,
				nullableString(row.FileID),
				row.AccessedAt,
				nullableString(row.ClientID),
				s.workspaceValue(),
			)
		}
		query := `INSERT INTO unstructured_chunks (` + unstructuredChunkColumns + `)
			VALUES ` + strings.Join(placeholders, ", ")
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return nil, mapWriteError("bulk create unstructured chunks", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("bulk create unstructured chunks", ctx, err)
	}
	return rows, nil
}
