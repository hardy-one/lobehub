package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// nextDocumentUpdatedAtExpr mirrors nextDocumentUpdatedAt in
// packages/database/src/schemas/file.ts:34-35:
// GREATEST(date_trunc('milliseconds', clock_timestamp()), updated_at + 1ms).
const nextDocumentUpdatedAtExpr = `GREATEST(date_trunc('milliseconds', clock_timestamp()), documents.updated_at + interval '1 millisecond')`

// notFileBackedPlaceholderPredicate mirrors notFileBackedPlaceholder in
// packages/database/src/utils/fileBackedPlaceholder.ts.
const notFileBackedPlaceholderPredicate = `NOT (
	source_type = 'file'
	AND file_id IS NOT NULL
	AND COALESCE(content, '') = ''
	AND file_type IS DISTINCT FROM 'custom/document'
)`

// FindOrCreateFolder returns the caller's folder with the given name under
// parentID (nil or empty means root), creating one when no visible folder
// matches.
//
// The lookup uses the same readScope as the baseline: ownership/visibility,
// is_deleted IS NOT TRUE and ordinary agentShare provenance. A matching folder
// created by another workspace member is reused only when it is visible to the
// caller; a private folder is invisible and therefore produces a new folder.
func (s *DocumentStore) FindOrCreateFolder(
	ctx context.Context,
	name string,
	parentID *string,
) (*DocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}

	args := []any{name, DocumentFolderFileType}
	conditions := []string{"filename = $1", "file_type = $2"}
	if parentID != nil && *parentID != "" {
		args = append(args, *parentID)
		conditions = append(conditions, fmt.Sprintf("parent_id = $%d", len(args)))
	} else {
		conditions = append(conditions, "parent_id IS NULL")
	}
	scopeSQL, scopeArgs := s.readScopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM documents WHERE (%s) AND %s LIMIT 1`,
		documentFullColumns, scopeSQL, strings.Join(conditions, " AND "),
	)

	rec, err := scanDocumentFull(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapWriteError("find or create folder", ctx, err)
	}
	if rec != nil {
		return rec, nil
	}

	var normalizedParent *string
	if parentID != nil && *parentID != "" {
		normalizedParent = parentID
	}
	empty := ""
	return s.Create(ctx, CreateDocumentRecord{
		Content:        &empty,
		FileType:       DocumentFolderFileType,
		Filename:       &name,
		ParentID:       normalizedParent,
		Source:         "",
		SourceType:     "api",
		Title:          &name,
		TotalCharCount: 0,
		TotalLineCount: 0,
	})
}

// Create inserts a document in the store's caller/workspace scope and returns
// the complete row.
//
// It mirrors DocumentModel.create:
//   - userId/workspaceId come from the store (buildWorkspacePayload), with a
//     blank workspace normalized to personal (NULL);
//   - visibility defaults to the schema's 'public';
//   - metadata has top-level agentShare provenance stripped (scopeMetadata);
//   - id and slug receive the baseline client-side defaults when omitted;
//   - INSERT ... RETURNING omits content/editor_data/pages and the returned
//     record backfills those three fields from the caller's input.
func (s *DocumentStore) Create(ctx context.Context, input CreateDocumentRecord) (*DocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin create document", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := s.createDocumentTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, []string{rec.ID}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit create document", ctx, err)
	}

	backfillCreatedDocumentBodies(rec, input)
	return rec, nil
}

// createDocumentTx inserts one document row inside tx without committing or
// enqueueing the FTS outbox. Callers own the transaction and outbox write.
func (s *DocumentStore) createDocumentTx(
	ctx context.Context,
	tx *sql.Tx,
	input CreateDocumentRecord,
) (*DocumentRecord, error) {
	id := input.ID
	if id == "" {
		generated, err := kernel.NewPrefixedIDSize(kernel.NamespaceDocuments, 16)
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: generate document id: %w", err)
		}
		id = generated.String()
	}

	var slugArg any
	if input.Slug.Set {
		slugArg = nullableString(input.Slug.Value)
	} else {
		slug, err := newDocumentSlug()
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: generate document slug: %w", err)
		}
		slugArg = slug
	}

	visibility := "public"
	if input.Visibility != nil {
		visibility = *input.Visibility
	}

	metadataArg, err := encodeJSONArg("metadata", s.scopeMetadata(input.Metadata))
	if err != nil {
		return nil, err
	}
	editorDataArg, err := encodeJSONArg("editor_data", input.EditorData)
	if err != nil {
		return nil, err
	}
	pagesArg, err := encodeJSONArg("pages", input.Pages)
	if err != nil {
		return nil, err
	}

	var workspaceArg any
	if s.scope.kind != scopePersonal {
		workspaceArg = s.scope.workspaceID
	}

	query := fmt.Sprintf(`INSERT INTO documents (
		id, knowledge_base_id, parent_id, file_id, file_type, user_id, workspace_id,
		visibility, title, description, content, filename, source, source_type,
		client_id, slug, created_by_agent_id, metadata, editor_data, pages,
		total_char_count, total_line_count, is_deleted, deleted_at,
		accessed_at, created_at, updated_at
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7,
		$8, $9, $10, $11, $12, $13, $14,
		$15, $16, $17, $18, $19, $20,
		$21, $22, $23, $24,
		COALESCE($25::timestamptz, now()), COALESCE($26::timestamptz, now()),
		COALESCE($27::timestamptz, now())
	) RETURNING %s`, documentSummaryColumns)

	args := []any{
		id,
		nullableString(input.KnowledgeBaseID),
		nullableString(input.ParentID),
		nullableString(input.FileID),
		input.FileType,
		s.scope.userID,
		workspaceArg,
		visibility,
		nullableString(input.Title),
		nullableString(input.Description),
		nullableString(input.Content),
		nullableString(input.Filename),
		input.Source,
		input.SourceType,
		nullableString(input.ClientID),
		slugArg,
		nullableString(input.CreatedByAgentID),
		metadataArg,
		editorDataArg,
		pagesArg,
		input.TotalCharCount,
		input.TotalLineCount,
		nullableBool(input.IsDeleted),
		nullableTime(input.DeletedAt),
		nullableTime(input.AccessedAt),
		nullableTime(input.CreatedAt),
		nullableTime(input.UpdatedAt),
	}

	rec, err := scanDocumentSummary(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapWriteError("create document", ctx, err)
	}
	if rec == nil {
		return nil, &WriteError{Op: "create document", Kind: WriteErrorDatabase}
	}
	return rec, nil
}

// backfillCreatedDocumentBodies mirrors DocumentModel.create: the caller just
// sent these bodies, so avoid serializing them back through RETURNING.
func backfillCreatedDocumentBodies(rec *DocumentRecord, input CreateDocumentRecord) {
	if rec == nil {
		return
	}
	rec.Content = input.Content
	rec.EditorData = normalizeJSONValue(input.EditorData)
	rec.Pages = normalizeJSONValue(input.Pages)
}

// Update applies patch within the caller's readScope and returns the committed
// updated_at, or nil when no visible row matched.
//
// Visibility and any caller-supplied UpdatedAt are ignored, matching
// DocumentModel.update. updated_at is always advanced with
// nextDocumentUpdatedAt(), so concurrent writes receive distinct increasing
// timestamps. A patch with no fields still advances updated_at, as in the
// baseline.
func (s *DocumentStore) Update(
	ctx context.Context,
	id string,
	patch DocumentUpdate,
) (*time.Time, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}

	sets := make([]string, 0, 12)
	args := []any{id}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}

	if patch.KnowledgeBaseID.Set {
		add("knowledge_base_id", nullableString(patch.KnowledgeBaseID.Value))
	}
	if patch.ParentID.Set {
		add("parent_id", nullableString(patch.ParentID.Value))
	}
	if patch.FileID.Set {
		add("file_id", nullableString(patch.FileID.Value))
	}
	if patch.FileType.Set {
		add("file_type", patch.FileType.Value)
	}
	if patch.Title.Set {
		add("title", nullableString(patch.Title.Value))
	}
	if patch.Description.Set {
		add("description", nullableString(patch.Description.Value))
	}
	if patch.Content.Set {
		add("content", nullableString(patch.Content.Value))
	}
	if patch.Filename.Set {
		add("filename", nullableString(patch.Filename.Value))
	}
	if patch.Source.Set {
		add("source", patch.Source.Value)
	}
	if patch.SourceType.Set {
		add("source_type", patch.SourceType.Value)
	}
	if patch.ClientID.Set {
		add("client_id", nullableString(patch.ClientID.Value))
	}
	if patch.Slug.Set {
		add("slug", nullableString(patch.Slug.Value))
	}
	if patch.CreatedByAgentID.Set {
		add("created_by_agent_id", nullableString(patch.CreatedByAgentID.Value))
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONArg("metadata", s.scopeMetadata(patch.Metadata.Value))
		if err != nil {
			return nil, err
		}
		add("metadata", encoded)
	}
	if patch.EditorData.Set {
		encoded, err := encodeJSONArg("editor_data", patch.EditorData.Value)
		if err != nil {
			return nil, err
		}
		add("editor_data", encoded)
	}
	if patch.Pages.Set {
		encoded, err := encodeJSONArg("pages", patch.Pages.Value)
		if err != nil {
			return nil, err
		}
		add("pages", encoded)
	}
	if patch.TotalCharCount.Set {
		add("total_char_count", patch.TotalCharCount.Value)
	}
	if patch.TotalLineCount.Set {
		add("total_line_count", patch.TotalLineCount.Value)
	}
	if patch.IsDeleted.Set {
		add("is_deleted", nullableBool(patch.IsDeleted.Value))
	}
	if patch.DeletedAt.Set {
		add("deleted_at", nullableTime(patch.DeletedAt.Value))
	}

	// Visibility and UpdatedAt are intentionally stripped.
	sets = append(sets, "updated_at = "+nextDocumentUpdatedAtExpr)
	scopeSQL, scopeArgs := s.readScopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)

	query := fmt.Sprintf(
		`UPDATE documents SET %s WHERE id = $1 AND (%s) RETURNING updated_at`,
		strings.Join(sets, ", "), scopeSQL,
	)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin update document", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var updatedAt time.Time
	err = tx.QueryRowContext(ctx, query, args...).Scan(&updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError("update document", ctx, err)
	}
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, []string{id}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit update document", ctx, err)
	}
	return &updatedAt, nil
}

// SyncFromFile mirrors DocumentModel.syncFromFile: it copies a file's name
// onto title/filename and its parent onto parent_id for every document backed
// by fileID in the caller's readScope.
//
// Documents that are an agent's own import copy (an agent_documents binding
// with the same created_at) are excluded. A patch with neither field set
// returns an empty slice without touching the database. Returned ids are
// sorted for deterministic callers; the baseline leaves returning order
// unspecified.
func (s *DocumentStore) SyncFromFile(
	ctx context.Context,
	fileID string,
	patch SyncFromFilePatch,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}
	if !patch.Name.Set && !patch.ParentID.Set {
		return []string{}, nil
	}

	sets := make([]string, 0, 4)
	args := []any{fileID}
	if patch.Name.Set {
		args = append(args, patch.Name.Value)
		sets = append(sets,
			fmt.Sprintf("title = $%d", len(args)),
			fmt.Sprintf("filename = $%d", len(args)),
		)
	}
	if patch.ParentID.Set {
		args = append(args, nullableString(patch.ParentID.Value))
		sets = append(sets, fmt.Sprintf("parent_id = $%d", len(args)))
	}
	sets = append(sets, "updated_at = "+nextDocumentUpdatedAtExpr)

	scopeSQL, scopeArgs := s.readScopePredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(`UPDATE documents SET %s
		WHERE file_id = $1
			AND (%s)
			AND NOT EXISTS (
				SELECT 1 FROM agent_documents
				WHERE agent_documents.document_id = documents.id
					AND agent_documents.created_at = documents.created_at
			)
		RETURNING id`, strings.Join(sets, ", "), scopeSQL)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin sync document from file", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("sync document from file", ctx, err)
	}

	ids := make([]string, 0, 4)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return nil, mapWriteError("sync document from file", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapWriteError("sync document from file", ctx, err)
	}
	if err := rows.Close(); err != nil {
		return nil, mapWriteError("sync document from file", ctx, err)
	}
	sort.Strings(ids)
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, ids, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit sync document from file", ctx, err)
	}
	return ids, nil
}

// Delete hard-deletes the document when it is in the caller's readScope and
// returns the number of affected rows.
//
// DocumentModel.delete issues a hard DELETE (it does not stamp is_deleted).
// Because readScope includes is_deleted IS NOT TRUE, rows that are already
// trashed are not touched. Foreign-key cascades and SET NULL actions are left
// to PostgreSQL, exactly as in the baseline.
func (s *DocumentStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return 0, err
	}
	scopeSQL, scopeArgs := s.readScopePredicate(2)
	args := append([]any{id}, scopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM documents WHERE id = $1 AND (%s) RETURNING id`,
		scopeSQL,
	)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("begin delete document", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var deletedID string
	err = tx.QueryRowContext(ctx, query, args...).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, mapWriteError("delete document", ctx, err)
	}
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, []string{deletedID}, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("commit delete document", ctx, err)
	}
	return 1, nil
}

// DeleteSubtree hard-deletes the visible document with id together with its
// visible folder descendants and returns the number of affected rows.
//
// It mirrors the baseline DocumentService.deleteDocument folder cascade: the
// root must be visible in the caller's ordinary readScope (ownership,
// visibility, is_deleted and agent-share provenance, exactly like Delete);
// when the node is a `custom/folder`, its direct children matching the
// caller's workspace/owner visibility and not trashed are deleted, and each
// deleted child that is itself a folder recurses the same way. Children of a
// non-folder document are not deleted (the baseline only recurses folders);
// the parent_id foreign key detaches them. The recursive child walk follows
// the baseline child query, which filters ownership/visibility and is_deleted
// only.
//
// Rows outside scope, another workspace member's private rows and rows that
// are already trashed are left untouched. Cycles are tolerated because UNION
// deduplicates visited ids. An empty id deletes nothing.
func (s *DocumentStore) DeleteSubtree(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return 0, err
	}
	if id == "" {
		return 0, nil
	}

	firstScope, firstArgs := s.readScopePredicate(2)
	secondScope, secondArgs := s.ownershipPredicate(2 + len(firstArgs))
	args := make([]any, 0, 1+len(firstArgs)+len(secondArgs))
	args = append(args, id)
	args = append(args, firstArgs...)
	args = append(args, secondArgs...)

	query := fmt.Sprintf(`WITH RECURSIVE subtree AS (
		SELECT documents.id, documents.file_type
		FROM documents
		WHERE documents.id = $1
			AND (%s)
		UNION
		SELECT documents.id, documents.file_type
		FROM documents
		JOIN subtree ON documents.parent_id = subtree.id
		WHERE subtree.file_type = '%s'
			AND (%s)
	)
	DELETE FROM documents WHERE id IN (SELECT id FROM subtree)
	RETURNING id`,
		firstScope, DocumentFolderFileType, secondScope,
	)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("begin delete document subtree", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete document subtree", ctx, err)
	}
	deletedIDs, err := scanStringColumn(rows)
	if err != nil {
		return 0, mapWriteError("delete document subtree", ctx, err)
	}
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, deletedIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("commit delete document subtree", ctx, err)
	}
	return int64(len(deletedIDs)), nil
}

// DeleteAll hard-deletes every live document in the caller's readScope and
// returns the number of affected rows. Rows outside the scope and rows that
// are already trashed are left untouched, matching DocumentModel.deleteAll.
func (s *DocumentStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return 0, err
	}
	scopeSQL, scopeArgs := s.readScopePredicate(1)
	query := fmt.Sprintf(`DELETE FROM documents WHERE (%s) RETURNING id`, scopeSQL)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("begin delete all documents", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, query, scopeArgs...)
	if err != nil {
		return 0, mapWriteError("delete all documents", ctx, err)
	}
	deletedIDs, err := scanStringColumn(rows)
	if err != nil {
		return 0, mapWriteError("delete all documents", ctx, err)
	}
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, deletedIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("commit delete all documents", ctx, err)
	}
	return int64(len(deletedIDs)), nil
}

func scanStringColumn(rows *sql.Rows) ([]string, error) {
	defer func() { _ = rows.Close() }()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

// scopeMetadata mirrors DocumentModel.scopeMetadata: strip top-level
// agentShare provenance from caller metadata, and for an agentShare access
// scope inject this store's provenance ({shareId, topicId, visitorUserId}).
// It returns a new map and never mutates the caller's map. Ordinary scope with
// nil metadata keeps nil (SQL NULL); agentShare scope with nil metadata returns
// a map containing only the provenance.
func (s *DocumentStore) scopeMetadata(metadata map[string]any) map[string]any {
	if s.accessScope.Type != core.DocumentAccessScopeTypeAgentShare {
		if metadata == nil {
			return nil
		}
		sanitized := make(map[string]any, len(metadata))
		for key, value := range metadata {
			if key == "agentShare" {
				continue
			}
			sanitized[key] = value
		}
		return sanitized
	}

	size := len(metadata)
	if metadata == nil {
		size = 0
	}
	sanitized := make(map[string]any, size+1)
	for key, value := range metadata {
		if key == "agentShare" {
			continue
		}
		sanitized[key] = value
	}
	sanitized["agentShare"] = map[string]any{
		"shareId":       s.accessScope.ShareID,
		"topicId":       s.accessScope.TopicID,
		"visitorUserId": s.accessScope.VisitorUserID,
	}
	return sanitized
}

func nullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableBool(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

func encodeJSONArg(field string, value any) (any, error) {
	value = normalizeJSONValue(value)
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: encode %s: %w", field, err)
	}
	return string(encoded), nil
}

// normalizeJSONValue turns typed nil maps/slices/pointers into an untyped nil
// so they persist as SQL NULL instead of JSON null and read back as nil.
func normalizeJSONValue(value any) any {
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if rv.IsNil() {
			return nil
		}
	}
	return value
}

const documentSlugAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

// newDocumentSlug produces three hyphen-separated lowercase tokens, matching
// the randomSlug(3) shape in packages/database/src/utils/idGenerator.ts
// without reproducing the random-words dictionary.
func newDocumentSlug() (string, error) {
	const (
		tokens      = 3
		tokenLength = 5
	)
	buf := make([]byte, tokens*tokenLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var builder strings.Builder
	builder.Grow(tokens*tokenLength + tokens - 1)
	for i, b := range buf {
		if i > 0 && i%tokenLength == 0 {
			builder.WriteByte('-')
		}
		builder.WriteByte(documentSlugAlphabet[int(b)%len(documentSlugAlphabet)])
	}
	return builder.String(), nil
}
