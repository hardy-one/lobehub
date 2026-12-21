package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const (
	// ChunkInsertBatchSize mirrors INSERT_BATCH_SIZE in
	// packages/database/src/utils/batchInsert.ts:8. Every ChunkStore batch
	// write executes in one transaction and splits statements at this size so
	// wide inserts stay below PostgreSQL's 65,535 bind-parameter limit.
	ChunkInsertBatchSize = 500
	// ChunkFilePageSize mirrors the hard-coded page size of
	// ChunkModel.findByFileId in packages/database/src/models/chunk.ts:101-118.
	ChunkFilePageSize = 20
)

// ChunkStoreOptions configures a per-request ChunkStore.
type ChunkStoreOptions struct {
	// UserID is the authenticated caller. It is always written as user_id and
	// is matched in personal reads.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts:136-140.
	WorkspaceID *string
	// Clock supplies timestamps written by chunk inserts. It defaults to
	// time.Now.
	Clock func() time.Time
}

// ChunkStore reads and writes public.chunks and its file/document association
// tables for one caller and scope.
//
// A ChunkStore is immutable after construction and safe for concurrent use.
// Construct one per request so caller and workspace options never leak across
// requests.
type ChunkStore struct {
	db    *sql.DB
	scope readScope
	clock func() time.Time
}

// NewChunkStore creates a per-request chunk store. A nil db is accepted so
// callers can build a store unconditionally; all operations then return
// ErrNilDB.
func NewChunkStore(db *sql.DB, opts ChunkStoreOptions) *ChunkStore {
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	return &ChunkStore{
		db:    db,
		scope: makeReadScope(opts.UserID, opts.WorkspaceID, CallerAgentVisibilityPrivate),
		clock: clock,
	}
}

// ChunkInput is the writable payload for a public.chunks row.
//
// UserID and WorkspaceID always come from the store scope, mirroring
// buildWorkspacePayload in packages/database/src/utils/workspace.ts:137-154.
// An empty ID generates a UUID; otherwise the supplied UUID is preserved.
// Nil pointer fields store SQL NULL, and a pointer to an empty string stores
// an empty string, preserving the baseline's null/empty distinction.
type ChunkInput struct {
	ID       string
	Text     *string
	Abstract *string
	Metadata map[string]any
	Index    *int
	Type     *string
	ClientID *string
}

// ChunkRecord is the full projection of a public.chunks row.
//
// SQL NULL values for Text, Abstract, Type, ClientID, UserID and WorkspaceID
// are represented as nil pointers. Metadata is decoded when the stored jsonb
// value is an object; SQL NULL, JSON null and non-object JSON yield a nil map.
type ChunkRecord struct {
	ID          string
	Text        *string
	Abstract    *string
	Metadata    map[string]any
	Index       *int
	Type        *string
	ClientID    *string
	UserID      *string
	WorkspaceID *string
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// FileChunkRecord is the projection returned by ChunkStore.FindByFileID.
//
// PageNumber mirrors the baseline's metadata?.pageNumber convenience field.
// It is nil when metadata is SQL NULL or does not contain pageNumber.
type FileChunkRecord struct {
	ChunkRecord
	PageNumber any
}

// ChunkTextRecord mirrors the {id, text} projection returned by
// ChunkModel.getChunksTextByFileId.
type ChunkTextRecord struct {
	ID   string
	Text string
}

// FileChunkCount mirrors one group returned by ChunkModel.countByFileIds.
type FileChunkCount struct {
	ID    string
	Count int64
}

// BulkCreate inserts chunks and links each one to fileID in file_chunks inside
// one transaction. With an empty input it returns an empty slice without
// querying the database.
//
// The returned slice preserves input order. Chunk IDs are generated before the
// insert so order does not depend on RETURNING. A failure in any batch rolls
// back every chunk and file link from this call, matching
// ChunkModel.bulkCreate in packages/database/src/models/chunk.ts:29-60.
func (s *ChunkStore) BulkCreate(
	ctx context.Context,
	inputs []ChunkInput,
	fileID string,
) ([]ChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if len(inputs) == 0 {
		return []ChunkRecord{}, nil
	}

	now := s.clock().UTC()
	rows, err := prepareChunkRows(inputs, s.scope.userID, s.workspaceValue(), now)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("bulk create chunks", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := insertChunkRows(ctx, tx, rows, s.scope.userID, s.workspaceValue(), now); err != nil {
		return nil, err
	}
	if err := insertFileChunkRows(
		ctx, tx, rows, fileID, s.scope.userID, s.workspaceValue(), now,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("bulk create chunks", ctx, err)
	}
	return rows, nil
}

// FindByID returns the chunk in the caller's ownership scope, or nil when it
// does not exist or is outside scope. Database and context errors are wrapped
// with %w and are never converted into not-found.
func (s *ChunkStore) FindByID(ctx context.Context, id string) (*ChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(2, "user_id", "workspace_id", "")
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, id)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM chunks WHERE id = $1 AND (%s) LIMIT 1`,
		chunkColumns, scopeSQL,
	)
	rec, err := scanChunk(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find chunk by id: %w", err)
	}
	return rec, nil
}

// FindByFileID mirrors ChunkModel.findByFileId
// (packages/database/src/models/chunk.ts:101-125): rows are ordered by
// chunks.index and paged in groups of 20. Unlike the baseline read, a stable
// chunks.id tie-breaker is added for deterministic pages.
//
// The query applies the ownership scope to both chunks and file_chunks. Like
// the baseline it does not join files, so soft-deleted files keep returning
// their links until file deletion removes them.
func (s *ChunkStore) FindByFileID(
	ctx context.Context,
	fileID string,
	page int,
) ([]FileChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if page < 0 {
		return nil, &WriteError{Op: "find chunks by file id", Kind: WriteErrorInvalidInput}
	}
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2, "chunks.user_id", "chunks.workspace_id", "",
	)
	fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
		2+len(chunkScopeArgs), "file_chunks.user_id", "file_chunks.workspace_id", "",
	)
	limitPlaceholder := 2 + len(chunkScopeArgs) + len(fileScopeArgs)
	offsetPlaceholder := limitPlaceholder + 1
	args := make([]any, 0, 1+len(chunkScopeArgs)+len(fileScopeArgs)+2)
	args = append(args, fileID)
	args = append(args, chunkScopeArgs...)
	args = append(args, fileScopeArgs...)
	args = append(args, ChunkFilePageSize, page*ChunkFilePageSize)

	query := fmt.Sprintf(
		`SELECT %s
		 FROM chunks
		 INNER JOIN file_chunks ON file_chunks.chunk_id = chunks.id
		 WHERE file_chunks.file_id = $1
			AND (%s)
			AND (%s)
		 ORDER BY chunks.index ASC NULLS LAST, chunks.id ASC
		 LIMIT $%d OFFSET $%d`,
		chunkColumnsAliased, chunkScopeSQL, fileScopeSQL,
		limitPlaceholder, offsetPlaceholder,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find chunks by file id: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]FileChunkRecord, 0, ChunkFilePageSize)
	for rows.Next() {
		state := newChunkScanState()
		if err := rows.Scan(state.dest()...); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan chunk by file id: %w", err)
		}
		chunk := state.finish()
		var pageNumber any
		if chunk.Metadata != nil {
			pageNumber = chunk.Metadata["pageNumber"]
		}
		result = append(result, FileChunkRecord{ChunkRecord: *chunk, PageNumber: pageNumber})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate chunks by file id: %w", err)
	}
	return result, nil
}

// GetChunksTextByFileID mirrors ChunkModel.getChunksTextByFileId
// (packages/database/src/models/chunk.ts:127-138). Table chunks keep the
// baseline text_as_html suffix; empty text is filtered out. The baseline query
// has no ORDER BY; this implementation orders by chunks.index then id.
func (s *ChunkStore) GetChunksTextByFileID(
	ctx context.Context,
	fileID string,
) ([]ChunkTextRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2, "chunks.user_id", "chunks.workspace_id", "",
	)
	fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
		2+len(chunkScopeArgs), "file_chunks.user_id", "file_chunks.workspace_id", "",
	)
	args := make([]any, 0, 1+len(chunkScopeArgs)+len(fileScopeArgs))
	args = append(args, fileID)
	args = append(args, chunkScopeArgs...)
	args = append(args, fileScopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM chunks
		 INNER JOIN file_chunks ON file_chunks.chunk_id = chunks.id
		 WHERE file_chunks.file_id = $1
			AND (%s)
			AND (%s)
		 ORDER BY chunks.index ASC NULLS LAST, chunks.id ASC`,
		chunkColumnsAliased, chunkScopeSQL, fileScopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: get chunk texts by file id: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]ChunkTextRecord, 0)
	for rows.Next() {
		state := newChunkScanState()
		if err := rows.Scan(state.dest()...); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan chunk text by file id: %w", err)
		}
		chunk := state.finish()
		if text, ok := mapChunkText(chunk); ok {
			result = append(result, ChunkTextRecord{ID: chunk.ID, Text: text})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate chunk texts by file id: %w", err)
	}
	return result, nil
}

// GetChunksTextByDocumentID mirrors ChunkModel.getChunksTextByFileId for the
// document_chunks relation written by the ingest pipeline. Table chunks keep
// the baseline text_as_html suffix and empty text is filtered out. The
// document, link and chunk rows all honor the caller's scope and deleted
// documents yield no chunks. Results are ordered by chunks.index then id.
func (s *ChunkStore) GetChunksTextByDocumentID(
	ctx context.Context,
	documentID string,
) ([]ChunkTextRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2, "chunks.user_id", "chunks.workspace_id", "",
	)
	linkScopeSQL, linkScopeArgs := s.scope.buildPredicate(
		2+len(chunkScopeArgs), "document_chunks.user_id", "document_chunks.workspace_id", "",
	)
	documentScopeSQL, documentScopeArgs := s.scope.buildPredicate(
		2+len(chunkScopeArgs)+len(linkScopeArgs),
		"documents.user_id", "documents.workspace_id", "documents.visibility",
	)
	args := make([]any, 0, 1+len(chunkScopeArgs)+len(linkScopeArgs)+len(documentScopeArgs))
	args = append(args, documentID)
	args = append(args, chunkScopeArgs...)
	args = append(args, linkScopeArgs...)
	args = append(args, documentScopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM chunks
		 INNER JOIN document_chunks ON document_chunks.chunk_id = chunks.id
		 INNER JOIN documents ON documents.id = document_chunks.document_id
		 WHERE document_chunks.document_id = $1
			AND (%s)
			AND (%s)
			AND (%s)
			AND documents.is_deleted IS NOT TRUE
		 ORDER BY chunks.index ASC NULLS LAST, chunks.id ASC`,
		chunkColumnsAliased, chunkScopeSQL, linkScopeSQL, documentScopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: get chunk texts by document id: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]ChunkTextRecord, 0)
	for rows.Next() {
		state := newChunkScanState()
		if err := rows.Scan(state.dest()...); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan chunk text by document id: %w", err)
		}
		chunk := state.finish()
		if text, ok := mapChunkText(chunk); ok {
			result = append(result, ChunkTextRecord{ID: chunk.ID, Text: text})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate chunk texts by document id: %w", err)
	}
	return result, nil
}

// CountByFileIDs mirrors ChunkModel.countByFileIds
// (packages/database/src/models/chunk.ts:140-151). Empty input returns an empty
// slice without querying the database. Results follow the input order.
func (s *ChunkStore) CountByFileIDs(
	ctx context.Context,
	fileIDs []string,
) ([]FileChunkCount, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if len(fileIDs) == 0 {
		return []FileChunkCount{}, nil
	}

	unique := make([]string, 0, len(fileIDs))
	seen := make(map[string]struct{}, len(fileIDs))
	for _, id := range fileIDs {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}

	placeholders := make([]string, len(unique))
	args := make([]any, 0, len(unique)+2)
	for i, id := range unique {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args = append(args, id)
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		len(unique)+1, "user_id", "workspace_id", "",
	)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT file_id, count(chunk_id)
		 FROM file_chunks
		 WHERE file_id IN (%s)
			AND (%s)
		 GROUP BY file_id`,
		strings.Join(placeholders, ", "), scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: count chunks by file ids: %w", err)
	}
	defer func() { _ = rows.Close() }()

	counts := make(map[string]int64, len(unique))
	for rows.Next() {
		var id string
		var count int64
		if err := rows.Scan(&id, &count); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan chunk count: %w", err)
		}
		counts[id] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate chunk counts: %w", err)
	}

	result := make([]FileChunkCount, 0, len(counts))
	for _, id := range unique {
		if count, ok := counts[id]; ok {
			result = append(result, FileChunkCount{ID: id, Count: count})
		}
	}
	return result, nil
}

// CountByFileID mirrors ChunkModel.countByFileId
// (packages/database/src/models/chunk.ts:153-164). Missing and out-of-scope
// files return zero.
func (s *ChunkStore) CountByFileID(ctx context.Context, fileID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(2, "user_id", "workspace_id", "")
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, fileID)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT count(chunk_id) FROM file_chunks WHERE file_id = $1 AND (%s)`,
		scopeSQL,
	)
	var count int64
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("knowledge/store: count chunks by file id: %w", err)
	}
	return count, nil
}

// Delete removes a chunk in the caller's ownership scope. Foreign keys cascade
// to file_chunks, document_chunks and embeddings. A missing or out-of-scope id
// returns (0, nil), matching ChunkModel.delete's no-op behavior
// (packages/database/src/models/chunk.ts:70-72).
func (s *ChunkStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(2, "user_id", "workspace_id", "")
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, id)
	args = append(args, scopeArgs...)
	result, err := s.db.ExecContext(
		ctx,
		fmt.Sprintf(`DELETE FROM chunks WHERE id = $1 AND (%s)`, scopeSQL),
		args...,
	)
	if err != nil {
		return 0, mapWriteError("delete chunk", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("knowledge/store: delete chunk affected rows: %w", err)
	}
	return affected, nil
}

// DeleteByFileID deletes chunks linked to fileID in the caller's scope; foreign
// keys cascade their links and embeddings. This mirrors deleteFileChunks in
// packages/database/src/repositories/fileDeletion/index.ts:38-65, scoped to one
// file.
func (s *ChunkStore) DeleteByFileID(ctx context.Context, fileID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	return deleteChunksByFileIDTx(ctx, s.db, fileID, s.scope)
}

// ReplaceByFileID atomically removes the file's existing chunks in scope and
// inserts the supplied chunks and file links. Old chunks cascade-delete their
// embeddings and document_chunks links. On failure every change rolls back.
func (s *ChunkStore) ReplaceByFileID(
	ctx context.Context,
	fileID string,
	inputs []ChunkInput,
) ([]ChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	now := s.clock().UTC()
	rows, err := prepareChunkRows(inputs, s.scope.userID, s.workspaceValue(), now)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("replace file chunks", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := deleteChunksByFileIDTx(ctx, tx, fileID, s.scope); err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		if err := insertChunkRows(
			ctx, tx, rows, s.scope.userID, s.workspaceValue(), now,
		); err != nil {
			return nil, err
		}
		if err := insertFileChunkRows(
			ctx, tx, rows, fileID, s.scope.userID, s.workspaceValue(), now,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("replace file chunks", ctx, err)
	}
	return rows, nil
}
