package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
)

// DocumentChunkInput pairs a chunk payload with its document_chunks.page_index.
type DocumentChunkInput struct {
	Chunk     ChunkInput
	PageIndex *int
}

// DocumentChunkRecord is the projection returned by
// ChunkStore.FindByDocumentID.
type DocumentChunkRecord struct {
	ChunkRecord
	DocumentID string
	PageIndex  *int
}

// BulkCreateDocumentChunks inserts chunks and links them to documentID in
// document_chunks inside one transaction. It is a native extension for the
// existing public.document_chunks table; the baseline ChunkModel does not
// expose a document-chunk write method.
func (s *ChunkStore) BulkCreateDocumentChunks(
	ctx context.Context,
	documentID string,
	inputs []DocumentChunkInput,
) ([]ChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if len(inputs) == 0 {
		return []ChunkRecord{}, nil
	}

	now := s.clock().UTC()
	chunkInputs := make([]ChunkInput, len(inputs))
	pageIndexes := make([]*int, len(inputs))
	for i, input := range inputs {
		chunkInputs[i] = input.Chunk
		pageIndexes[i] = input.PageIndex
	}
	rows, err := prepareChunkRows(chunkInputs, s.scope.userID, s.workspaceValue(), now)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("bulk create document chunks", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := insertChunkRows(ctx, tx, rows, s.scope.userID, s.workspaceValue(), now); err != nil {
		return nil, err
	}
	if err := insertDocumentChunkRows(
		ctx, tx, rows, pageIndexes, documentID, s.scope.userID, s.workspaceValue(), now,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("bulk create document chunks", ctx, err)
	}
	return rows, nil
}

// FindByDocumentID returns chunks linked through document_chunks for a live
// document in the caller's read scope. This is a native extension: the
// baseline table exists, but ChunkModel exposes no document-chunk query.
//
// Unlike FindByFileID, this query joins documents so soft-deleted documents and
// another workspace member's private document yield no chunks.
func (s *ChunkStore) FindByDocumentID(
	ctx context.Context,
	documentID string,
) ([]DocumentChunkRecord, error) {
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
		`SELECT %s, document_chunks.document_id, document_chunks.page_index
		 FROM chunks
		 INNER JOIN document_chunks ON document_chunks.chunk_id = chunks.id
		 INNER JOIN documents ON documents.id = document_chunks.document_id
		 WHERE document_chunks.document_id = $1
			AND (%s)
			AND (%s)
			AND (%s)
			AND documents.is_deleted IS NOT TRUE
		 ORDER BY chunks.index ASC NULLS LAST,
			document_chunks.page_index ASC NULLS LAST, chunks.id ASC`,
		chunkColumnsAliased, chunkScopeSQL, linkScopeSQL, documentScopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find chunks by document id: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]DocumentChunkRecord, 0)
	for rows.Next() {
		state := newChunkScanState()
		var (
			docID     string
			pageIndex sql.NullInt64
		)
		scanDest := append(state.dest(), &docID, &pageIndex)
		if err := rows.Scan(scanDest...); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan chunk by document id: %w", err)
		}
		chunk := state.finish()
		rec := DocumentChunkRecord{
			ChunkRecord: *chunk,
			DocumentID:  docID,
		}
		if pageIndex.Valid {
			value := int(pageIndex.Int64)
			rec.PageIndex = &value
		}
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate chunks by document id: %w", err)
	}
	return result, nil
}

// FindByKnowledgeBaseID returns distinct chunks reachable from a visible,
// non-deleted knowledge base through either knowledge_base_files → file_chunks
// or documents(knowledge_base_id) → document_chunks.
//
// This is a native extension because the baseline has no KnowledgeBase chunk
// query. Parent files and documents must be non-deleted and the caller must be
// able to read the knowledge base under the store scope. Results are ordered by
// chunks.index (NULL last) and chunks.id.
func (s *ChunkStore) FindByKnowledgeBaseID(
	ctx context.Context,
	knowledgeBaseID string,
) ([]ChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	kbScopeSQL, kbScopeArgs := s.scope.buildPredicate(
		2, "knowledge_bases.user_id", "knowledge_bases.workspace_id", "knowledge_bases.visibility",
	)
	kbArgs := make([]any, 0, len(kbScopeArgs)+1)
	kbArgs = append(kbArgs, knowledgeBaseID)
	kbArgs = append(kbArgs, kbScopeArgs...)
	var marker int
	err := s.db.QueryRowContext(
		ctx,
		fmt.Sprintf(
			`SELECT 1 FROM knowledge_bases
			 WHERE id = $1 AND (%s) AND is_deleted IS NOT TRUE`,
			kbScopeSQL,
		),
		kbArgs...,
	).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return []ChunkRecord{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find chunks by knowledge base id: %w", err)
	}

	byID := make(map[string]ChunkRecord)

	fileChunks, err := s.findKnowledgeBaseFileChunks(ctx, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	for _, rec := range fileChunks {
		byID[rec.ID] = rec
	}

	documentChunks, err := s.findKnowledgeBaseDocumentChunks(ctx, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	for _, rec := range documentChunks {
		byID[rec.ID] = rec
	}

	result := make([]ChunkRecord, 0, len(byID))
	for _, rec := range byID {
		result = append(result, rec)
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i], result[j]
		switch {
		case left.Index == nil && right.Index == nil:
			return left.ID < right.ID
		case left.Index == nil:
			return false
		case right.Index == nil:
			return true
		case *left.Index != *right.Index:
			return *left.Index < *right.Index
		default:
			return left.ID < right.ID
		}
	})
	return result, nil
}

func (s *ChunkStore) findKnowledgeBaseFileChunks(
	ctx context.Context,
	knowledgeBaseID string,
) ([]ChunkRecord, error) {
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2, "chunks.user_id", "chunks.workspace_id", "",
	)
	linkScopeSQL, linkScopeArgs := s.scope.buildPredicate(
		2+len(chunkScopeArgs), "file_chunks.user_id", "file_chunks.workspace_id", "",
	)
	kbFileScopeSQL, kbFileScopeArgs := s.scope.buildPredicate(
		2+len(chunkScopeArgs)+len(linkScopeArgs),
		"knowledge_base_files.user_id", "knowledge_base_files.workspace_id", "",
	)
	fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
		2+len(chunkScopeArgs)+len(linkScopeArgs)+len(kbFileScopeArgs),
		"files.user_id", "files.workspace_id", "files.visibility",
	)
	args := make([]any, 0,
		1+len(chunkScopeArgs)+len(linkScopeArgs)+len(kbFileScopeArgs)+len(fileScopeArgs))
	args = append(args, knowledgeBaseID)
	args = append(args, chunkScopeArgs...)
	args = append(args, linkScopeArgs...)
	args = append(args, kbFileScopeArgs...)
	args = append(args, fileScopeArgs...)

	query := fmt.Sprintf(
		`SELECT DISTINCT %s
		 FROM chunks
		 INNER JOIN file_chunks ON file_chunks.chunk_id = chunks.id
		 INNER JOIN knowledge_base_files ON knowledge_base_files.file_id = file_chunks.file_id
		 INNER JOIN files ON files.id = file_chunks.file_id
		 WHERE knowledge_base_files.knowledge_base_id = $1
			AND (%s)
			AND (%s)
			AND (%s)
			AND (%s)
			AND files.is_deleted IS NOT TRUE`,
		chunkColumnsAliased, chunkScopeSQL, linkScopeSQL, kbFileScopeSQL, fileScopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find knowledge base file chunks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanChunkRows(rows, "knowledge base file chunks")
}

func (s *ChunkStore) findKnowledgeBaseDocumentChunks(
	ctx context.Context,
	knowledgeBaseID string,
) ([]ChunkRecord, error) {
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
	args := make([]any, 0,
		1+len(chunkScopeArgs)+len(linkScopeArgs)+len(documentScopeArgs))
	args = append(args, knowledgeBaseID)
	args = append(args, chunkScopeArgs...)
	args = append(args, linkScopeArgs...)
	args = append(args, documentScopeArgs...)

	query := fmt.Sprintf(
		`SELECT DISTINCT %s
		 FROM chunks
		 INNER JOIN document_chunks ON document_chunks.chunk_id = chunks.id
		 INNER JOIN documents ON documents.id = document_chunks.document_id
		 WHERE documents.knowledge_base_id = $1
			AND (%s)
			AND (%s)
			AND (%s)
			AND documents.is_deleted IS NOT TRUE`,
		chunkColumnsAliased, chunkScopeSQL, linkScopeSQL, documentScopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf(
			"knowledge/store: find knowledge base document chunks: %w", err,
		)
	}
	defer func() { _ = rows.Close() }()
	return scanChunkRows(rows, "knowledge base document chunks")
}

// DeleteByDocumentID deletes chunks linked to documentID in the caller's scope.
func (s *ChunkStore) DeleteByDocumentID(
	ctx context.Context,
	documentID string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	return deleteChunksByDocumentIDTx(ctx, s.db, documentID, s.scope)
}

// ReplaceByDocumentID atomically removes a document's existing chunks in scope
// and inserts the supplied chunks and document_chunks links.
func (s *ChunkStore) ReplaceByDocumentID(
	ctx context.Context,
	documentID string,
	inputs []DocumentChunkInput,
) ([]ChunkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	now := s.clock().UTC()
	chunkInputs := make([]ChunkInput, len(inputs))
	pageIndexes := make([]*int, len(inputs))
	for i, input := range inputs {
		chunkInputs[i] = input.Chunk
		pageIndexes[i] = input.PageIndex
	}
	rows, err := prepareChunkRows(chunkInputs, s.scope.userID, s.workspaceValue(), now)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("replace document chunks", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := deleteChunksByDocumentIDTx(ctx, tx, documentID, s.scope); err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		if err := insertChunkRows(
			ctx, tx, rows, s.scope.userID, s.workspaceValue(), now,
		); err != nil {
			return nil, err
		}
		if err := insertDocumentChunkRows(
			ctx, tx, rows, pageIndexes, documentID,
			s.scope.userID, s.workspaceValue(), now,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("replace document chunks", ctx, err)
	}
	return rows, nil
}

// DeleteOrphanChunks removes chunks in the caller's scope that have neither a
// file_chunks nor a document_chunks link.
//
// ChunkModel.deleteOrphanChunks (packages/database/src/models/chunk.ts:74-93)
// is global and only checks file_chunks. This store scopes the delete to the
// caller and also treats document-linked chunks as non-orphans, which avoids
// deleting rows used by document_chunks.
func (s *ChunkStore) DeleteOrphanChunks(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(1, "user_id", "workspace_id", "")
	query := fmt.Sprintf(
		`DELETE FROM chunks
		 WHERE (%s)
			AND NOT EXISTS (
				SELECT 1 FROM file_chunks WHERE file_chunks.chunk_id = chunks.id
			)
			AND NOT EXISTS (
				SELECT 1 FROM document_chunks WHERE document_chunks.chunk_id = chunks.id
			)`,
		scopeSQL,
	)
	result, err := s.db.ExecContext(ctx, query, scopeArgs...)
	if err != nil {
		return 0, mapWriteError("delete orphan chunks", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("knowledge/store: delete orphan chunks affected rows: %w", err)
	}
	return affected, nil
}
