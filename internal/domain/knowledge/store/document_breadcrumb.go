package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// FolderBreadcrumbItem mirrors the object returned by
// documentRouter.getFolderBreadcrumb in
// apps/server/src/routers/lambda/document.ts:371-395:
//
//	{ id, name: title || filename || 'Untitled', slug: slug || id }
type FolderBreadcrumbItem struct {
	ID   string
	Name string
	Slug string
}

// folderBreadcrumbQuery walks the parent chain with a depth-capped recursive
// CTE. Each step applies the caller's readScope so an invisible, trashed or
// provenance-tagged parent stops the chain at the same point the baseline
// `findById(parentId)` loop does. The path array breaks pre-existing cycles and
// depth < MaxParentWalkDepth caps the walk at 512 nodes (start included),
// matching the IsAncestorOf walk limit. Rows are returned root-first so the
// result order matches the baseline unshift loop.
var folderBreadcrumbQuery = fmt.Sprintf(`WITH RECURSIVE chain (id, parent_id, title, filename, slug, depth, path) AS (
	SELECT documents.id, documents.parent_id, documents.title, documents.filename,
		documents.slug, 1, ARRAY[documents.id::text]
	FROM documents
	WHERE documents.id = $1 AND (%s)
	UNION ALL
	SELECT documents.id, documents.parent_id, documents.title, documents.filename,
		documents.slug, chain.depth + 1, chain.path || documents.id::text
	FROM documents
	JOIN chain ON documents.id = chain.parent_id
	WHERE chain.depth < %d
		AND (%s)
		AND NOT (documents.id::text = ANY(chain.path))
)
SELECT id, title, filename, slug FROM chain ORDER BY depth DESC`, "%s", MaxParentWalkDepth, "%s")

// FolderBreadcrumb mirrors documentRouter.getFolderBreadcrumb
// (document.ts:371-395): resolve slugOrID by slug first, then by id (folder
// URLs carry the id while older links carry the slug), then return the chain
// root → ... → current document inclusive.
//
// Every node is read through the store's readScope (ownership/visibility,
// is_deleted IS NOT TRUE, ordinary agentShare provenance), so a missing,
// trashed or invisible document returns a non-nil empty slice with a nil error
// (baseline returns []), and an invisible parent stops the chain before it
// (baseline findById returns undefined). Name and Slug apply the baseline
// fallbacks title → filename → "Untitled" and slug → id.
//
// Differences from the router baseline: the walk is capped at
// MaxParentWalkDepth (512 nodes including the current document) and a
// pre-existing cycle terminates instead of looping forever.
func (s *DocumentStore) FolderBreadcrumb(
	ctx context.Context,
	slugOrID string,
) ([]FolderBreadcrumbItem, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}

	startID, err := s.resolveBreadcrumbStart(ctx, slugOrID)
	if err != nil {
		return nil, err
	}
	if startID == "" {
		return []FolderBreadcrumbItem{}, nil
	}

	args := make([]any, 0, 5)
	args = append(args, startID)

	scopeSQL, scopeArgs := s.readScopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	recursiveScopeSQL, recursiveScopeArgs := s.readScopePredicate(len(args) + 1)
	args = append(args, recursiveScopeArgs...)

	query := fmt.Sprintf(folderBreadcrumbQuery, scopeSQL, recursiveScopeSQL)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: folder breadcrumb: %w", err)
	}
	defer func() { _ = rows.Close() }()

	chain := make([]FolderBreadcrumbItem, 0, 8)
	for rows.Next() {
		var (
			id              string
			title, filename sql.NullString
			slug            sql.NullString
		)
		if err := rows.Scan(&id, &title, &filename, &slug); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan folder breadcrumb row: %w", err)
		}
		name := title.String
		if name == "" {
			name = filename.String
		}
		if name == "" {
			name = "Untitled"
		}
		itemSlug := slug.String
		if itemSlug == "" {
			itemSlug = id
		}
		chain = append(chain, FolderBreadcrumbItem{
			ID:   id,
			Name: name,
			Slug: itemSlug,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate folder breadcrumb rows: %w", err)
	}
	return chain, nil
}

// resolveBreadcrumbStart mirrors the baseline resolution order
// `findBySlug(slug) ?? findById(slug)`, both under readScope.
func (s *DocumentStore) resolveBreadcrumbStart(ctx context.Context, slugOrID string) (string, error) {
	scopeSQL, scopeArgs := s.readScopePredicate(2)
	args := append([]any{slugOrID}, scopeArgs...)

	var id string
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT id FROM documents WHERE slug = $1 AND (%s) LIMIT 1`, scopeSQL,
	), args...).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("knowledge/store: resolve folder breadcrumb slug: %w", err)
	}

	err = s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT id FROM documents WHERE id = $1 AND (%s) LIMIT 1`, scopeSQL,
	), args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("knowledge/store: resolve folder breadcrumb id: %w", err)
	}
	return id, nil
}
