package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The recursive CTEs are a direct port of DocumentModel.isAncestorOf and
// DocumentModel.isFileOnParentChain in packages/database/src/models/document.ts:
// the starting node is depth 1 and counts as its own ancestor, each step walks
// documents.parent_id, and the walk stops after MaxParentWalkDepth rows so a
// pre-existing cycle still terminates. Like the baseline, these walks do not
// apply workspace, visibility, provenance or trash filters.
var (
	isAncestorQuery = fmt.Sprintf(`WITH RECURSIVE ancestors (id, parent_id, depth) AS (
		SELECT documents.id, documents.parent_id, 1
		FROM documents
		WHERE documents.id = $1
		UNION ALL
		SELECT documents.id, documents.parent_id, ancestors.depth + 1
		FROM documents
		JOIN ancestors ON documents.id = ancestors.parent_id
		WHERE ancestors.depth < %d
	)
	SELECT 1 AS found FROM ancestors WHERE ancestors.id = $2 LIMIT 1`, MaxParentWalkDepth)

	isFileOnParentChainQuery = fmt.Sprintf(`WITH RECURSIVE ancestors (id, parent_id, file_id, depth) AS (
		SELECT documents.id, documents.parent_id, documents.file_id, 1
		FROM documents
		WHERE documents.id = $1
		UNION ALL
		SELECT documents.id, documents.parent_id, documents.file_id, ancestors.depth + 1
		FROM documents
		JOIN ancestors ON documents.id = ancestors.parent_id
		WHERE ancestors.depth < %d
	)
	SELECT 1 AS found FROM ancestors WHERE ancestors.file_id = $2 LIMIT 1`, MaxParentWalkDepth)
)

// IsAncestorOf reports whether ancestorID sits on nodeID's parent chain.
// nodeID itself counts as its own ancestor, and the walk is capped at
// MaxParentWalkDepth (the node is depth 1, so at most 511 parent hops).
//
// The walk follows parent_id without scope, visibility or trash filters,
// matching the baseline CTE. Callers that expose this result to a user must
// gate entry with a scoped FindByID (the core DocumentLookup adapter does
// this for the document parent guard).
func (s *DocumentStore) IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error) {
	return s.parentWalkFound(ctx, "is ancestor of", isAncestorQuery, nodeID, ancestorID)
}

// IsFileOnParentChain reports whether a document backed by fileID sits on
// nodeID's parent chain, including nodeID itself. It uses the same depth cap
// and unscoped walk as IsAncestorOf, matching the baseline CTE.
func (s *DocumentStore) IsFileOnParentChain(ctx context.Context, fileID, nodeID string) (bool, error) {
	return s.parentWalkFound(ctx, "is file on parent chain", isFileOnParentChainQuery, nodeID, fileID)
}

func (s *DocumentStore) parentWalkFound(
	ctx context.Context,
	operation string,
	query string,
	startID string,
	needle string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	var found int
	err := s.db.QueryRowContext(ctx, query, startID, needle).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("knowledge/store: %s: %w", operation, err)
	}
	return true, nil
}
