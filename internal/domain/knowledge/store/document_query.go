package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// DocumentQuerySortBy mirrors DocumentQuerySortBy in
// packages/database/src/models/document.ts:83. The empty value defaults to
// updatedAt.
type DocumentQuerySortBy string

const (
	DocumentQuerySortByUpdatedAt DocumentQuerySortBy = "updatedAt"
	DocumentQuerySortByCreatedAt DocumentQuerySortBy = "createdAt"
	DocumentQuerySortByTitle     DocumentQuerySortBy = "title"
)

// DocumentQueryCreator mirrors the creator option of QueryDocumentParams in
// packages/database/src/models/document.ts:72-75.
type DocumentQueryCreator string

const (
	DocumentQueryCreatorSelf   DocumentQueryCreator = "self"
	DocumentQueryCreatorOthers DocumentQueryCreator = "others"
)

const (
	// DefaultDocumentQueryPageSize mirrors the baseline default pageSize of
	// 9999 in DocumentModel.query. The tRPC router caps pageSize at 100; that
	// cap belongs to the API layer, not the model/store.
	DefaultDocumentQueryPageSize = 9999

	// agentArtifactSourceTypeAgent / agentArtifactSourceTypeAgentSignal mirror
	// AGENT_ARTIFACT_SOURCE_TYPES in packages/const/src/agentDocument.ts:40.
	// They are excluded when SourceTypes is empty, matching the baseline.
	agentArtifactSourceTypeAgent       = "agent"
	agentArtifactSourceTypeAgentSignal = "agent-signal"
)

// QueryDocumentsParams mirrors QueryDocumentParams in
// packages/database/src/models/document.ts:70-102.
//
// Field mapping:
//   - Creator: "" (no filter), "self" (user_id = caller) or "others"
//     (user_id <> caller). Any other value is rejected with ErrInvalidInput.
//   - Current / PageSize: baseline current (default 0) and pageSize (default
//     9999). Negative values are rejected with ErrInvalidInput.
//   - Offset: row offset; when non-nil it takes precedence over Current *
//     PageSize, matching the baseline.
//   - ParentID: unset means no parent filter (baseline `undefined`); Set with
//     nil means root rows (parent_id IS NULL, baseline `null`); Set with a
//     non-empty string filters direct children; Set with an empty string also
//     applies no filter, matching the baseline `else if (parentId)` guard.
//   - FileTypes / SourceTypes: non-empty slices produce IN filters. An empty
//     SourceTypes mirrors the baseline default NOT IN ('agent','agent-signal').
//   - Keyword: trimmed; case-insensitive substring match on title with %, _, \
//     matched literally (the baseline escapes them before ILIKE).
//   - StandaloneOnly: knowledge_base_id IS NULL and file_id is either NULL or
//     not referenced by any knowledge_base_files row.
//   - ExcludeKnowledgeBaseIDs: drops rows whose knowledge_base_id is in the
//     list, and rows whose file_id is linked to a knowledge base in the list.
//     Applied inside the query so pagination and total stay consistent.
//   - SortBy: "updatedAt" (default) and "createdAt" order newest first, "title"
//     orders A→Z with updated_at DESC, id ASC as tie-breakers. Any other value
//     is rejected with ErrInvalidInput.
type QueryDocumentsParams struct {
	Creator                 DocumentQueryCreator
	Current                 *int
	PageSize                *int
	Offset                  *int
	ParentID                Optional[*string]
	FileTypes               []string
	KnowledgeBaseIDs        []string
	Keyword                 string
	SortBy                  DocumentQuerySortBy
	SourceTypes             []string
	StandaloneOnly          bool
	ExcludeKnowledgeBaseIDs []string
}

// QueryDocumentsResult mirrors the `{ items, total }` result of
// DocumentModel.query in packages/database/src/models/document.ts:236-358.
//
// Items use the baseline summary projection (content, editorData and pages are
// nil, and columns the baseline does not SELECT — knowledge_base_id,
// description, created_by_agent_id, is_deleted, deleted_at — stay at their
// zero values). Total is the count of all matching rows before limit/offset.
type QueryDocumentsResult struct {
	Items []*DocumentRecord
	Total int64
}

// queryDocumentColumns is the exact column set selected by DocumentModel.query
// (document.ts:317-343): the returned summary columns with content, pages and
// editorData omitted (the baseline maps those three to null).
const queryDocumentColumns = `id, title, file_type, filename, metadata, source_type, source,
	file_id, user_id, client_id, accessed_at, created_at, updated_at, parent_id, slug,
	total_char_count, total_line_count, visibility, workspace_id`

// QueryDocuments mirrors DocumentModel.query (document.ts:236-358): scoped
// document listing with the baseline filters, ordering, pagination and total.
//
// Like the baseline, it always applies readScope (ownership/visibility,
// is_deleted IS NOT TRUE, ordinary document and file agentShare provenance),
// regardless of DocumentStoreOptions.IncludeTrashed.
func (s *DocumentStore) QueryDocuments(
	ctx context.Context,
	params QueryDocumentsParams,
) (QueryDocumentsResult, error) {
	if s == nil || s.db == nil {
		return QueryDocumentsResult{}, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return QueryDocumentsResult{}, err
	}

	sortBy := params.SortBy
	if sortBy == "" {
		sortBy = DocumentQuerySortByUpdatedAt
	}
	switch sortBy {
	case DocumentQuerySortByUpdatedAt, DocumentQuerySortByCreatedAt, DocumentQuerySortByTitle:
	default:
		return QueryDocumentsResult{}, fmt.Errorf(
			"%w: unknown document query sortBy %q", ErrInvalidInput, params.SortBy,
		)
	}

	switch params.Creator {
	case "", DocumentQueryCreatorSelf, DocumentQueryCreatorOthers:
	default:
		return QueryDocumentsResult{}, fmt.Errorf(
			"%w: unknown document query creator %q", ErrInvalidInput, params.Creator,
		)
	}

	current := 0
	if params.Current != nil {
		current = *params.Current
	}
	pageSize := DefaultDocumentQueryPageSize
	if params.PageSize != nil {
		pageSize = *params.PageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryDocumentsResult{}, fmt.Errorf(
			"%w: negative document query pagination (current=%d pageSize=%d)",
			ErrInvalidInput, current, pageSize,
		)
	}
	offset := current * pageSize
	if params.Offset != nil {
		offset = *params.Offset
	}
	if offset < 0 {
		return QueryDocumentsResult{}, fmt.Errorf(
			"%w: negative document query offset %d", ErrInvalidInput, offset,
		)
	}

	args := make([]any, 0, 16)
	addArg := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}
	addArgs := func(values []any) []string {
		placeholders := make([]string, len(values))
		for i, value := range values {
			placeholders[i] = addArg(value)
		}
		return placeholders
	}

	conditions := make([]string, 0, 12)
	scopeSQL, scopeArgs := s.readScopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	conditions = append(conditions, "("+scopeSQL+")")

	if keyword := strings.TrimSpace(params.Keyword); keyword != "" {
		escaped := strings.NewReplacer(
			`\`, `\\`,
			`%`, `\%`,
			`_`, `\_`,
		).Replace(keyword)
		conditions = append(conditions, "title ILIKE "+addArg("%"+escaped+"%"))
	}

	if params.ParentID.Set {
		if params.ParentID.Value == nil {
			conditions = append(conditions, "parent_id IS NULL")
		} else if *params.ParentID.Value != "" {
			conditions = append(conditions, "parent_id = "+addArg(*params.ParentID.Value))
		}
	}

	if len(params.FileTypes) > 0 {
		values := make([]any, len(params.FileTypes))
		for i, fileType := range params.FileTypes {
			values[i] = fileType
		}
		conditions = append(conditions, "file_type IN ("+strings.Join(addArgs(values), ", ")+")")
	}

	switch params.Creator {
	case DocumentQueryCreatorSelf:
		conditions = append(conditions, "user_id = "+addArg(s.scope.userID))
	case DocumentQueryCreatorOthers:
		conditions = append(conditions, "user_id <> "+addArg(s.scope.userID))
	}

	if params.StandaloneOnly {
		conditions = append(conditions,
			"knowledge_base_id IS NULL",
			"(file_id IS NULL OR file_id NOT IN (SELECT file_id FROM knowledge_base_files))",
		)
	}

	if len(params.ExcludeKnowledgeBaseIDs) > 0 {
		values := make([]any, len(params.ExcludeKnowledgeBaseIDs))
		for i, id := range params.ExcludeKnowledgeBaseIDs {
			values[i] = id
		}
		placeholders := strings.Join(addArgs(values), ", ")
		conditions = append(conditions,
			fmt.Sprintf(
				"(knowledge_base_id IS NULL OR knowledge_base_id NOT IN (%s))", placeholders,
			),
			fmt.Sprintf(
				`(file_id IS NULL OR file_id NOT IN (
					SELECT file_id FROM knowledge_base_files WHERE knowledge_base_id IN (%s)
				))`,
				placeholders,
			),
		)
	}

	if len(params.KnowledgeBaseIDs) > 0 {
		values := make([]any, len(params.KnowledgeBaseIDs))
		for i, id := range params.KnowledgeBaseIDs {
			values[i] = id
		}
		conditions = append(conditions,
			"knowledge_base_id IN ("+strings.Join(addArgs(values), ", ")+")",
		)
	}

	if len(params.SourceTypes) > 0 {
		values := make([]any, len(params.SourceTypes))
		for i, sourceType := range params.SourceTypes {
			values[i] = sourceType
		}
		conditions = append(conditions, "source_type IN ("+strings.Join(addArgs(values), ", ")+")")
	} else {
		excluded := addArgs([]any{agentArtifactSourceTypeAgent, agentArtifactSourceTypeAgentSignal})
		conditions = append(conditions,
			"source_type NOT IN ("+strings.Join(excluded, ", ")+")",
		)
	}

	var orderBy string
	switch sortBy {
	case DocumentQuerySortByTitle:
		orderBy = "title ASC, updated_at DESC, id ASC"
	case DocumentQuerySortByCreatedAt:
		orderBy = "created_at DESC, id ASC"
	default:
		orderBy = "updated_at DESC, id ASC"
	}

	whereSQL := strings.Join(conditions, " AND ")

	var total int64
	countQuery := "SELECT count(id) FROM documents WHERE " + whereSQL
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return QueryDocumentsResult{}, fmt.Errorf("knowledge/store: count documents: %w", err)
	}

	limitPlaceholder := addArg(pageSize)
	offsetPlaceholder := addArg(offset)
	itemsQuery := fmt.Sprintf(
		"SELECT %s FROM documents WHERE %s ORDER BY %s LIMIT %s OFFSET %s",
		queryDocumentColumns, whereSQL, orderBy, limitPlaceholder, offsetPlaceholder,
	)
	rows, err := s.db.QueryContext(ctx, itemsQuery, args...)
	if err != nil {
		return QueryDocumentsResult{}, fmt.Errorf("knowledge/store: query documents: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*DocumentRecord, 0)
	for rows.Next() {
		rec, scanErr := scanQueryDocument(rows)
		if scanErr != nil {
			return QueryDocumentsResult{}, fmt.Errorf("knowledge/store: scan document query row: %w", scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryDocumentsResult{}, fmt.Errorf("knowledge/store: iterate document query rows: %w", err)
	}

	return QueryDocumentsResult{Items: items, Total: total}, nil
}

// scanQueryDocument scans the baseline DocumentModel.query projection.
func scanQueryDocument(row rowScanner) (*DocumentRecord, error) {
	var (
		rec                     DocumentRecord
		title, filename         sql.NullString
		metadataRaw             []byte
		sourceType, source      sql.NullString
		fileID, clientID        sql.NullString
		parentID, slug          sql.NullString
		visibility, workspaceID sql.NullString
	)
	err := row.Scan(
		&rec.ID,
		&title,
		&rec.FileType,
		&filename,
		&metadataRaw,
		&sourceType,
		&source,
		&fileID,
		&rec.UserID,
		&clientID,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&parentID,
		&slug,
		&rec.TotalCharCount,
		&rec.TotalLineCount,
		&visibility,
		&workspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Title = title.String
	rec.Filename = filename.String
	rec.Metadata = decodeMetadata(metadataRaw)
	rec.SourceType = sourceType.String
	rec.Source = source.String
	rec.FileID = fileID.String
	rec.ClientID = clientID.String
	rec.ParentID = parentID.String
	rec.Slug = slug.String
	rec.Visibility = visibility.String
	rec.WorkspaceID = workspaceID.String
	return &rec, nil
}
