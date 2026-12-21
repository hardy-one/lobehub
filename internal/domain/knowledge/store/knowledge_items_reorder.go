package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// ReorderKnowledgeItemsParams mirrors ReorderKnowledgeItemsParams in
// packages/database/src/repositories/knowledge/index.ts.
type ReorderKnowledgeItemsParams struct {
	// KnowledgeBaseID is the library being reordered. Required.
	KnowledgeBaseID string
	// DragIDs are the item ids (page or file ids) being moved, 1..10000.
	DragIDs []string
	// TargetID is the sibling the items are positioned relative to.
	TargetID string
	// Position is "before" or "after".
	Position string
	// ParentID is the folder id (or slug) whose children are reordered; nil
	// selects the library root (baseline parentId: null).
	ParentID *string
	// Sorter is "" (custom), "custom", "name", "createdAt", "size" or
	// "updatedAt".
	Sorter string
	// SortType is "", "asc" or "desc".
	SortType string
}

const (
	reorderPositionBefore = "before"
	reorderPositionAfter  = "after"

	knowledgeItemSorterCustom    = "custom"
	knowledgeItemSorterName      = "name"
	knowledgeItemSorterCreatedAt = "createdAt"
	knowledgeItemSorterSize      = "size"
	knowledgeItemSorterUpdatedAt = "updatedAt"

	maxReorderDragIDs = 10_000
	reorderSortStride = 1000

	agentToolResultsDirName = ".tool-results"
	untitledKnowledgeItem   = "Untitled"
)

// libraryHiddenFileSources mirrors LIBRARY_HIDDEN_FILE_SOURCES in
// packages/types/src/files/index.ts:61-71.
var libraryHiddenFileSources = []string{
	"acceptance",
	"agent-document",
	"artboard",
	"canvas",
	"meeting",
	"tool-result",
	"chat-attachment",
	"skill",
}

type knowledgeItemSibling struct {
	id         string
	documentID string
	fileID     string
	fileType   string
	name       string
	createdAt  int64 // unix micros for stable comparison
	updatedAt  int64
	size       int64
	sortOrder  *float64
	folderRank int64
}

// ReorderItems persists a sibling order for the knowledge items inside one
// library folder, mirroring KnowledgeRepo.reorderItems.
//
// The sibling list is the same file/document UNION the baseline queries
// (folders first, then the requested sorter), the dragged items are inserted
// before/after the target within their own folder/file group (including the
// folder↔file boundary case), and every sibling receives a sortOrder of
// (index+1)*1000 in documents.metadata/file.metadata. When the knowledge base
// is not visible in the caller's scope the method returns (false, nil),
// matching the baseline { success: false } result.
func (s *KnowledgeBaseStore) ReorderItems(
	ctx context.Context,
	params ReorderKnowledgeItemsParams,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := validateReorderParams(params); err != nil {
		return false, err
	}

	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWriteError("reorder knowledge items", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := scope.predicate(2)
	findArgs := make([]any, 0, len(scopeArgs)+1)
	findArgs = append(findArgs, params.KnowledgeBaseID)
	findArgs = append(findArgs, scopeArgs...)
	var foundID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT id FROM knowledge_bases
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
		 LIMIT 1`,
		scopeSQL,
	), findArgs...).Scan(&foundID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError("find knowledge base for reorder", ctx, err)
	}

	parentID, err := resolveReorderParentTx(ctx, tx, scope, params.ParentID)
	if err != nil {
		return false, err
	}

	linkedFileIDs, err := queryStringColumnTx(
		ctx, tx, "list reordered knowledge base files",
		`SELECT file_id FROM knowledge_base_files
		 WHERE knowledge_base_id = $1
		 ORDER BY file_id`,
		params.KnowledgeBaseID,
	)
	if err != nil {
		return false, err
	}

	siblings, err := queryKnowledgeItemSiblingsTx(
		ctx, tx, scope, params.KnowledgeBaseID, linkedFileIDs, parentID,
	)
	if err != nil {
		return false, err
	}
	sorter := params.Sorter
	if sorter == "" {
		sorter = knowledgeItemSorterCustom
	}
	sortType := params.SortType
	if sortType == "" {
		sortType = "asc"
	}
	sortKnowledgeItemSiblings(siblings, sorter, sortType)

	result, err := computeKnowledgeItemReorder(siblings, params)
	if err != nil {
		return false, err
	}
	if !result.changed {
		if commitErr := tx.Commit(); commitErr != nil {
			return false, mapWriteError("reorder knowledge items", ctx, commitErr)
		}
		return true, nil
	}

	if err := persistKnowledgeItemOrderTx(
		ctx, tx, scope, params.KnowledgeBaseID, linkedFileIDs, result.ordered,
	); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, mapWriteError("reorder knowledge items", ctx, err)
	}
	return true, nil
}

func validateReorderParams(params ReorderKnowledgeItemsParams) error {
	if strings.TrimSpace(params.KnowledgeBaseID) == "" {
		return fmt.Errorf("%w: knowledge base id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(params.TargetID) == "" {
		return fmt.Errorf("%w: target id is required", ErrInvalidInput)
	}
	if len(params.DragIDs) == 0 || len(params.DragIDs) > maxReorderDragIDs {
		return fmt.Errorf(
			"%w: drag ids must contain between 1 and %d entries",
			ErrInvalidInput, maxReorderDragIDs,
		)
	}
	if params.Position != reorderPositionBefore && params.Position != reorderPositionAfter {
		return fmt.Errorf("%w: position must be before or after", ErrInvalidInput)
	}
	switch params.Sorter {
	case "", knowledgeItemSorterCustom, knowledgeItemSorterName,
		knowledgeItemSorterCreatedAt, knowledgeItemSorterSize, knowledgeItemSorterUpdatedAt:
	default:
		return fmt.Errorf("%w: unknown sorter %q", ErrInvalidInput, params.Sorter)
	}
	switch strings.ToLower(params.SortType) {
	case "", "asc", "desc":
	default:
		return fmt.Errorf("%w: unknown sort type %q", ErrInvalidInput, params.SortType)
	}
	return nil
}

// resolveReorderParentTx mirrors KnowledgeRepo.query's slug resolution: when a
// parent id is supplied, a visible document carrying that slug is resolved to
// its id first; otherwise the value is assumed to already be an id.
func resolveReorderParentTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	parentID *string,
) (*string, error) {
	if parentID == nil {
		return nil, nil
	}
	resolved := *parentID
	if resolved != "" {
		scopeSQL, scopeArgs := scope.predicate(2)
		args := make([]any, 0, len(scopeArgs)+1)
		args = append(args, resolved)
		args = append(args, scopeArgs...)
		query := fmt.Sprintf(
			`SELECT id FROM documents
			 WHERE slug = $1
				AND (%s)
				AND is_deleted IS NOT TRUE
				AND %s
				AND %s
			 LIMIT 1`,
			scopeSQL, ordinaryDocumentAccessPredicate, ordinaryFileReferencePredicate,
		)
		var slugID string
		err := tx.QueryRowContext(ctx, query, args...).Scan(&slugID)
		switch {
		case err == nil:
			resolved = slugID
		case err == sql.ErrNoRows:
			// Keep the caller-provided value; it may already be a document id.
		default:
			return nil, mapWriteError("resolve reorder parent slug", ctx, err)
		}
	}
	return &resolved, nil
}

func queryKnowledgeItemSiblingsTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	knowledgeBaseID string,
	linkedFileIDs []string,
	parentID *string,
) ([]knowledgeItemSibling, error) {
	args := make([]any, 0, 16)
	args = append(args, knowledgeBaseID) // $1

	fileScopeSQL, fileScopeArgs := scope.buildPredicate(
		len(args)+1, "f.user_id", "f.workspace_id", "f.visibility",
	)
	args = append(args, fileScopeArgs...)
	fileCallerPlaceholder := len(args) + 1
	args = append(args, scope.userID)

	hiddenStart := len(args) + 1
	hiddenPlaceholders := placeholderList(hiddenStart, len(libraryHiddenFileSources))
	hiddenArgs := make([]any, len(libraryHiddenFileSources))
	for i, source := range libraryHiddenFileSources {
		hiddenArgs[i] = source
	}
	args = append(args, hiddenArgs...)
	fileParentClause := "f.parent_id IS NULL"
	if parentID != nil {
		args = append(args, *parentID)
		fileParentClause = fmt.Sprintf("f.parent_id = $%d", len(args))
	}

	documentScopeSQL, documentScopeArgs := scope.buildPredicate(
		len(args)+1, "d.user_id", "d.workspace_id", "d.visibility",
	)
	args = append(args, documentScopeArgs...)
	documentParentClause := "d.parent_id IS NULL"
	if parentID != nil {
		args = append(args, *parentID)
		documentParentClause = fmt.Sprintf("d.parent_id = $%d", len(args))
	}

	fileArm := fmt.Sprintf(`
		SELECT
			COALESCE(d.id, f.id)::text AS id,
			d.id AS document_id,
			f.id AS file_id,
			f.file_type,
			f.name AS name,
			f.created_at,
			f.updated_at,
			f.size::bigint AS size,
			CASE
				WHEN jsonb_typeof(COALESCE(d.metadata, f.metadata) -> 'sortOrder') = 'number'
					THEN (COALESCE(d.metadata, f.metadata) ->> 'sortOrder')::double precision
				ELSE NULL
			END AS sort_order,
			CASE WHEN f.file_type = 'custom/folder' THEN 0 ELSE 1 END AS folder_rank
		FROM files f
		INNER JOIN knowledge_base_files kbf
			ON kbf.file_id = f.id AND kbf.knowledge_base_id = $1
		LEFT JOIN documents d
			ON d.file_id = f.id
			AND (%s)
			AND d.is_deleted IS NOT TRUE
		WHERE (%s)
			AND f.is_deleted IS NOT TRUE
			AND (f.source IS NULL
				OR f.source NOT IN (%s)
				OR (f.source = 'chat-attachment' AND f.user_id = $%d))
			AND %s
			AND %s`,
		documentScopeSQL, fileScopeSQL, hiddenPlaceholders, fileCallerPlaceholder,
		"NOT COALESCE(f.metadata ? 'agentShare', false)", fileParentClause,
	)

	documentArm := fmt.Sprintf(`
		SELECT
			d.id::text AS id,
			d.id AS document_id,
			NULL::text AS file_id,
			d.file_type,
			COALESCE(d.title, d.filename, '%s') AS name,
			d.created_at,
			d.updated_at,
			d.total_char_count::bigint AS size,
			CASE
				WHEN jsonb_typeof(d.metadata -> 'sortOrder') = 'number'
					THEN (d.metadata ->> 'sortOrder')::double precision
				ELSE NULL
			END AS sort_order,
			CASE WHEN d.file_type = 'custom/folder' THEN 0 ELSE 1 END AS folder_rank
		FROM documents d
		WHERE (%s)
			AND d.is_deleted IS NOT TRUE
			AND d.source_type <> 'file'
			AND d.file_id IS NULL
			AND d.knowledge_base_id = $1
			AND NOT (
				d.filename IS NOT DISTINCT FROM '%s'
				AND d.source_type IN ('agent', 'agent-signal')
			)
			AND %s`,
		untitledKnowledgeItem, documentScopeSQL, agentToolResultsDirName, documentParentClause,
	)

	query := fmt.Sprintf(
		`SELECT id, document_id, file_id, file_type, name, created_at, updated_at,
			size, sort_order, folder_rank
		 FROM (%s UNION ALL %s) AS resources`,
		fileArm, documentArm,
	)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("query knowledge item siblings", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	siblings := make([]knowledgeItemSibling, 0)
	for rows.Next() {
		var (
			item      knowledgeItemSibling
			document  sql.NullString
			file      sql.NullString
			sortOrder sql.NullFloat64
			createdAt sql.NullTime
			updatedAt sql.NullTime
		)
		if scanErr := rows.Scan(
			&item.id, &document, &file, &item.fileType, &item.name,
			&createdAt, &updatedAt, &item.size, &sortOrder, &item.folderRank,
		); scanErr != nil {
			return nil, mapWriteError("scan knowledge item sibling", ctx, scanErr)
		}
		item.documentID = document.String
		item.fileID = file.String
		if createdAt.Valid {
			item.createdAt = createdAt.Time.UnixMicro()
		}
		if updatedAt.Valid {
			item.updatedAt = updatedAt.Time.UnixMicro()
		}
		if sortOrder.Valid {
			value := sortOrder.Float64
			item.sortOrder = &value
		}
		siblings = append(siblings, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate knowledge item siblings", ctx, err)
	}
	return siblings, nil
}

func sortKnowledgeItemSiblings(
	siblings []knowledgeItemSibling,
	sorter string,
	sortType string,
) {
	if sorter == "" {
		sorter = knowledgeItemSorterCustom
	}
	asc := true
	switch strings.ToLower(sortType) {
	case "asc":
		asc = true
	case "desc":
		asc = false
	default:
		asc = sorter == knowledgeItemSorterCustom
	}

	sort.SliceStable(siblings, func(i, j int) bool {
		left, right := siblings[i], siblings[j]
		if left.folderRank != right.folderRank {
			return left.folderRank < right.folderRank
		}
		switch sorter {
		case knowledgeItemSorterCustom:
			if comparison := compareSortOrder(left.sortOrder, right.sortOrder, asc); comparison != 0 {
				return comparison < 0
			}
		case knowledgeItemSorterName:
			if comparison := compareNaturalNamesWithResult(left.name, right.name); comparison != 0 {
				return orderedComparison(comparison < 0, asc)
			}
		case knowledgeItemSorterCreatedAt:
			if left.createdAt != right.createdAt {
				return orderedComparison(left.createdAt < right.createdAt, asc)
			}
		case knowledgeItemSorterSize:
			if left.size != right.size {
				return orderedComparison(left.size < right.size, asc)
			}
		case knowledgeItemSorterUpdatedAt:
			if left.updatedAt != right.updatedAt {
				return orderedComparison(left.updatedAt < right.updatedAt, asc)
			}
		}
		if comparison := compareNaturalNamesWithResult(left.name, right.name); comparison != 0 {
			return orderedComparison(comparison < 0, asc)
		}
		return left.id < right.id
	})
}

func orderedComparison(less bool, asc bool) bool {
	if asc {
		return less
	}
	return !less
}

func compareSortOrder(left, right *float64, asc bool) int {
	switch {
	case left == nil && right == nil:
		return 0
	case left == nil:
		return 1
	case right == nil:
		return -1
	case *left == *right:
		return 0
	case *left < *right:
		if asc {
			return -1
		}
		return 1
	default:
		if asc {
			return 1
		}
		return -1
	}
}

func compareNaturalNamesWithResult(left, right string) int {
	leftKey := naturalSortKey(left)
	rightKey := naturalSortKey(right)
	return strings.Compare(leftKey, rightKey)
}

// naturalSortKey mirrors naturalNameKey in
// packages/database/src/repositories/knowledge/naturalSort.ts: lowercase the
// name, split on ASCII digit/non-digit runs, zero-pad numeric runs up to 20
// digits (with a length-tagged fallback for longer runs), and append the
// lowercased name behind chr(1) as the final tie-breaker.
func naturalSortKey(name string) string {
	lowered := strings.ToLower(name)
	var builder strings.Builder
	for index := 0; index < len(lowered); {
		start := index
		isDigit := lowered[index] >= '0' && lowered[index] <= '9'
		for index < len(lowered) {
			nextDigit := lowered[index] >= '0' && lowered[index] <= '9'
			if nextDigit != isDigit {
				break
			}
			index++
		}
		token := lowered[start:index]
		if !isDigit {
			builder.WriteString(token)
			continue
		}
		stripped := strings.TrimLeft(token, "0")
		if stripped == "" {
			stripped = "0"
		}
		if len(stripped) <= 20 {
			builder.WriteString(strings.Repeat("0", 20-len(stripped)))
			builder.WriteString(stripped)
			continue
		}
		builder.WriteString("99999999999999999999:")
		builder.WriteString(fmt.Sprintf("%010d:", len(stripped)))
		builder.WriteString(stripped)
	}
	builder.WriteString("\x01")
	builder.WriteString(lowered)
	return builder.String()
}

type knowledgeItemReorderPlan struct {
	changed bool
	ordered []knowledgeItemSibling
}

func computeKnowledgeItemReorder(
	siblings []knowledgeItemSibling,
	params ReorderKnowledgeItemsParams,
) (knowledgeItemReorderPlan, error) {
	byID := make(map[string]knowledgeItemSibling, len(siblings)*2)
	for _, sibling := range siblings {
		byID[sibling.id] = sibling
		if sibling.fileID != "" {
			byID[sibling.fileID] = sibling
		}
	}
	target, ok := byID[params.TargetID]
	if !ok {
		return knowledgeItemReorderPlan{changed: false}, nil
	}

	dragged := make([]knowledgeItemSibling, 0, len(params.DragIDs))
	seenDragged := make(map[string]struct{}, len(params.DragIDs))
	for _, dragID := range params.DragIDs {
		item, found := byID[dragID]
		if !found || item.id == target.id {
			continue
		}
		if _, dup := seenDragged[item.id]; dup {
			continue
		}
		seenDragged[item.id] = struct{}{}
		dragged = append(dragged, item)
	}
	isFolder := func(item knowledgeItemSibling) bool {
		return item.fileType == DocumentFolderFileType
	}
	moving := make([]knowledgeItemSibling, 0, len(dragged))
	for _, item := range dragged {
		if isFolder(item) == isFolder(target) {
			moving = append(moving, item)
		}
	}
	boundary := false
	if len(moving) == 0 {
		folders := make([]knowledgeItemSibling, 0)
		var firstFile *knowledgeItemSibling
		for i := range siblings {
			if isFolder(siblings[i]) {
				folders = append(folders, siblings[i])
			} else if firstFile == nil {
				firstFile = &siblings[i]
			}
		}
		boundary = (isFolder(target) &&
			params.Position == reorderPositionAfter &&
			len(folders) > 0 &&
			folders[len(folders)-1].id == target.id) ||
			(!isFolder(target) &&
				params.Position == reorderPositionBefore &&
				firstFile != nil &&
				firstFile.id == target.id)
		if !boundary {
			return knowledgeItemReorderPlan{changed: false}, nil
		}
		for _, item := range dragged {
			if isFolder(item) != isFolder(target) {
				moving = append(moving, item)
			}
		}
	}
	if len(moving) == 0 {
		return knowledgeItemReorderPlan{changed: false}, nil
	}

	movingIDs := make(map[string]struct{}, len(moving))
	for _, item := range moving {
		movingIDs[item.id] = struct{}{}
	}
	folderGroup := make([]knowledgeItemSibling, 0)
	fileGroup := make([]knowledgeItemSibling, 0)
	for _, sibling := range siblings {
		if _, movingItem := movingIDs[sibling.id]; movingItem {
			continue
		}
		if isFolder(sibling) {
			folderGroup = append(folderGroup, sibling)
		} else {
			fileGroup = append(fileGroup, sibling)
		}
	}

	group := &fileGroup
	if isFolder(moving[0]) {
		group = &folderGroup
	}
	index := 0
	if boundary {
		if isFolder(moving[0]) {
			index = len(*group)
		}
	} else {
		index = -1
		for i, item := range *group {
			if item.id == target.id {
				index = i
				break
			}
		}
		if params.Position == reorderPositionAfter {
			index++
		}
		if index < 0 {
			index = 0
		}
		if index > len(*group) {
			index = len(*group)
		}
	}
	inserted := make([]knowledgeItemSibling, 0, len(*group)+len(moving))
	inserted = append(inserted, (*group)[:index]...)
	inserted = append(inserted, moving...)
	inserted = append(inserted, (*group)[index:]...)
	*group = inserted

	ordered := make([]knowledgeItemSibling, 0, len(folderGroup)+len(fileGroup))
	ordered = append(ordered, folderGroup...)
	ordered = append(ordered, fileGroup...)
	return knowledgeItemReorderPlan{changed: true, ordered: ordered}, nil
}

func persistKnowledgeItemOrderTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	knowledgeBaseID string,
	linkedFileIDs []string,
	ordered []knowledgeItemSibling,
) error {
	documentIDs := make([]string, 0, len(ordered))
	documentOrders := make([]int32, 0, len(ordered))
	fileIDs := make([]string, 0, len(ordered))
	fileOrders := make([]int32, 0, len(ordered))
	linkedFiles := make(map[string]struct{}, len(linkedFileIDs))
	for _, fileID := range linkedFileIDs {
		linkedFiles[fileID] = struct{}{}
	}
	for index, item := range ordered {
		sortOrder := int32((index + 1) * reorderSortStride)
		if item.documentID != "" {
			documentIDs = append(documentIDs, item.documentID)
			documentOrders = append(documentOrders, sortOrder)
		}
		if item.fileID != "" {
			if _, linked := linkedFiles[item.fileID]; linked {
				fileIDs = append(fileIDs, item.fileID)
				fileOrders = append(fileOrders, sortOrder)
			}
		}
	}

	if len(documentIDs) > 0 {
		scopeSQL, scopeArgs := scope.buildPredicate(
			5, "documents.user_id", "documents.workspace_id", "documents.visibility",
		)
		args := make([]any, 0, len(scopeArgs)+4)
		args = append(args, documentIDs, documentOrders, knowledgeBaseID, linkedFileIDs)
		args = append(args, scopeArgs...)
		query := fmt.Sprintf(
			`UPDATE documents
			 SET metadata = jsonb_set(
				COALESCE(documents.metadata, '{}'::jsonb),
				'{sortOrder}',
				to_jsonb(v.sort_order),
				true
			 )
			 FROM unnest($1::text[], $2::int[]) AS v(id, sort_order)
			 WHERE documents.id = v.id
				AND (
					documents.knowledge_base_id = $3
					OR documents.file_id = ANY($4::text[])
				)
				AND (%s)
				AND documents.is_deleted IS NOT TRUE
			 RETURNING documents.id`,
			scopeSQL,
		)
		updated, err := queryStringColumnTx(ctx, tx, "reorder knowledge documents", query, args...)
		if err != nil {
			return err
		}
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, DocumentFtsOutboxEntity, updated, queue.OutboxPriorityDefault,
		); err != nil {
			return err
		}
	}

	if len(fileIDs) > 0 {
		scopeSQL, scopeArgs := scope.buildPredicate(
			3, "files.user_id", "files.workspace_id", "files.visibility",
		)
		args := make([]any, 0, len(scopeArgs)+2)
		args = append(args, fileIDs, fileOrders)
		args = append(args, scopeArgs...)
		query := fmt.Sprintf(
			`UPDATE files
			 SET metadata = jsonb_set(
				COALESCE(files.metadata, '{}'::jsonb),
				'{sortOrder}',
				to_jsonb(v.sort_order),
				true
			 )
			 FROM unnest($1::text[], $2::int[]) AS v(id, sort_order)
			 WHERE files.id = v.id
				AND (%s)
				AND files.is_deleted IS NOT TRUE
			 RETURNING files.id`,
			scopeSQL,
		)
		updated, err := queryStringColumnTx(ctx, tx, "reorder knowledge files", query, args...)
		if err != nil {
			return err
		}
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, FileFtsOutboxEntity, updated, queue.OutboxPriorityDefault,
		); err != nil {
			return err
		}
	}
	return nil
}
