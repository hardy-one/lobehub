package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// FindBySlug mirrors DocumentModel.findBySlug: readScope + slug, limit 1. It
// returns the full row (including body columns) or nil when nothing matches.
func (s *DocumentStore) FindBySlug(ctx context.Context, slug string) (*DocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.readScopePredicate(2)
	args := append([]any{slug}, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM documents WHERE slug = $1 AND (%s) LIMIT 1`,
		documentFullColumns, scopeSQL,
	)
	rec, err := scanDocumentFull(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapWriteError("find document by slug", ctx, err)
	}
	return rec, nil
}

// FindBySource mirrors DocumentModel.findBySource: readScope + (source,
// sourceType), returning only id and content, limit 1.
func (s *DocumentStore) FindBySource(
	ctx context.Context,
	source string,
	sourceType string,
) (*DocumentSourceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.readScopePredicate(3)
	args := append([]any{source, sourceType}, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT id, content FROM documents
		 WHERE source = $1 AND source_type = $2 AND (%s)
		 LIMIT 1`,
		scopeSQL,
	)

	var (
		rec     DocumentSourceRecord
		content sql.NullString
	)
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&rec.ID, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError("find document by source", ctx, err)
	}
	if content.Valid {
		value := content.String
		rec.Content = &value
	}
	return &rec, nil
}

// FindByFileID mirrors DocumentModel.findByFileId with
// ordinaryFileAccessScope: ownership (including is_deleted IS NOT TRUE),
// file_id match, notFileBackedPlaceholder, and ordinary file-reference
// access scope, ordered by created_at ASC, id ASC, limit 1.
//
// Like the baseline, this method does not apply the document-metadata
// agentShare exclusion: a document whose own metadata carries agentShare is
// still returned when its file does not. Only the file's provenance is
// checked here (fileReferenceMatchesAccessScope). The agentShare
// FileAccessScope variant is intentionally not implemented.
func (s *DocumentStore) FindByFileID(ctx context.Context, fileID string) (*DocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{fileID}, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM documents
		 WHERE file_id = $1
			AND (%s)
			AND %s
			AND %s
		 ORDER BY created_at ASC, id ASC
		 LIMIT 1`,
		documentFullColumns, scopeSQL, notFileBackedPlaceholderPredicate, ordinaryFileReferencePredicate,
	)
	rec, err := scanDocumentFull(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapWriteError("find document by file id", ctx, err)
	}
	return rec, nil
}
