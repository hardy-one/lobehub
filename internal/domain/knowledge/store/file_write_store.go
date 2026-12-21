package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// FileWriteStoreOptions configures a per-request FileWriteStore.
type FileWriteStoreOptions struct {
	// UserID is the authenticated caller. It is written as files.user_id on
	// create and used by the personal / workspace read scope for write
	// targeting, matching FileStoreOptions.UserID.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// Clock supplies created_at / updated_at / accessed_at on create,
	// updated_at on update and deleted_at on delete. It defaults to time.Now.
	Clock func() time.Time
	// AccessScope selects the file provenance boundary for writes. The zero
	// value is ordinaryFileAccessScope: caller metadata loses top-level
	// agentShare provenance and ordinary reads/updates/deletes exclude
	// agentShare rows. An agentShare scope injects {shareId, visitorUserId}
	// into created/updated metadata and scopes updates/deletes to matching
	// provenance. QueryFiles always keeps the baseline ordinary listing
	// predicate. Invalid scope shapes make operations fail with
	// core.ErrInvalidFileAccessScope.
	AccessScope core.FileAccessScope
}

// FileWriteStore writes rows of public.files for one caller and scope.
//
// It mirrors the write side of the baseline FileModel (create / update /
// delete / deleteMany / query) while reusing the ordinary FileStore scope:
// personal vs workspace ownership, visibility, is_deleted IS NOT TRUE and
// exclusion of agentShare-provenance rows. It does not touch storage objects,
// chunks, mirror documents, async tasks, global_files or file_shares; those
// remain outside this store.
//
// A FileWriteStore is immutable after construction and safe for concurrent
// use. Construct one per request so caller and workspace options never leak
// across requests.
type FileWriteStore struct {
	db          *sql.DB
	scope       readScope
	clock       func() time.Time
	accessScope core.FileAccessScope
	accessErr   error
}

// NewFileWriteStore creates a per-request file write store. A nil db is
// accepted so callers can build a store unconditionally; all operations then
// return ErrNilDB.
func NewFileWriteStore(db *sql.DB, opts FileWriteStoreOptions) *FileWriteStore {
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	accessScope, accessErr := normalizeFileWriteAccessScope(opts.AccessScope)
	return &FileWriteStore{
		db:          db,
		scope:       makeReadScope(opts.UserID, opts.WorkspaceID, CallerAgentVisibilityPrivate),
		clock:       clock,
		accessScope: accessScope,
		accessErr:   accessErr,
	}
}

func normalizeFileWriteAccessScope(
	scope core.FileAccessScope,
) (core.FileAccessScope, error) {
	if scope.Type == "" && scope.ShareID == "" && scope.TopicID == "" && scope.VisitorUserID == "" {
		return core.OrdinaryFileAccessScope(), nil
	}
	if err := scope.Validate(); err != nil {
		return core.FileAccessScope{}, err
	}
	return scope, nil
}

func (s *FileWriteStore) validateAccessScope() error {
	if s.accessErr != nil {
		return s.accessErr
	}
	return s.accessScope.Validate()
}

func resolveDeleteAccessScope(
	storeScope core.FileAccessScope,
	storeErr error,
	options []FileDeleteOptions,
) (core.FileAccessScope, error) {
	scope := storeScope
	if len(options) > 0 && options[0].AccessScope != nil {
		scope = *options[0].AccessScope
		if err := scope.Validate(); err != nil {
			return core.FileAccessScope{}, err
		}
		return scope, nil
	}
	if storeErr != nil {
		return core.FileAccessScope{}, storeErr
	}
	if err := scope.Validate(); err != nil {
		return core.FileAccessScope{}, err
	}
	return scope, nil
}

// CreateFileInput is the write payload for FileWriteStore.CreateFile.
//
// UserID and WorkspaceID always come from the store options, mirroring
// buildWorkspacePayload in packages/database/src/utils/workspace.ts. A nil
// Visibility stores the schema default 'public'. A nil CreatedAt / UpdatedAt
// / AccessedAt stores the store clock's current time (mirroring the schema's
// now() defaults). An empty ID generates file_<12> like idGenerator('files').
//
// KnowledgeBaseID is optional and mirrors FileModel.create's knowledgeBaseId
// argument: a non-empty value inserts the knowledge_base_files link in the
// same transaction as the file row. Global-file dedup (insertToGlobalFiles)
// is not part of this store.
type CreateFileInput struct {
	ID              string
	FileType        string
	Name            string
	Size            int
	URL             string
	FileHash        *string
	Source          *string
	ParentID        *string
	ClientID        *string
	Metadata        any
	ChunkTaskID     *string
	EmbeddingTaskID *string
	Visibility      *string
	KnowledgeBaseID *string
	AccessedAt      *time.Time
	CreatedAt       *time.Time
	UpdatedAt       *time.Time
	IsDeleted       *bool
	DeletedAt       *time.Time
}

// FileUpdate is the patch accepted by FileWriteStore.UpdateFile.
//
// Optional distinguishes an omitted field from an explicitly supplied value;
// pointer fields also distinguish an explicit SQL NULL (ClearOptional /
// SetOptional(nil)) from omission. Ownership columns (id, user_id,
// workspace_id), created_at, accessed_at, is_deleted and deleted_at are not
// patchable here: soft deletion is only performed by DeleteFile / DeleteFiles.
// Every update advances updated_at with the store clock, even when the patch
// sets no other field.
type FileUpdate struct {
	FileType        Optional[string]
	Name            Optional[string]
	Size            Optional[int]
	URL             Optional[string]
	Metadata        Optional[any]
	FileHash        Optional[*string]
	Source          Optional[*string]
	ParentID        Optional[*string]
	ClientID        Optional[*string]
	ChunkTaskID     Optional[*string]
	EmbeddingTaskID Optional[*string]
	Visibility      Optional[string]
}

// FileDeleteOptions mirrors the optional switches of
// FileDeletionRepository.deleteMany. Remove-global-file and
// only-unreferenced behavior are out of scope (no storage-object or reference
// counting here).
type FileDeleteOptions struct {
	// RestrictToCreator limits a workspace bulk delete to rows created by the
	// caller, matching deleteMany's restrictToCreator option. Personal mode
	// already requires user_id = caller, so the switch is redundant there.
	RestrictToCreator bool
	// AccessScope overrides the store's configured file provenance scope for
	// this call, mirroring FileModel.delete(id, { accessScope }). A nil value
	// uses the scope supplied to NewFileWriteStore.
	AccessScope *core.FileAccessScope
}

// FileQuerySortField mirrors the sortable fields of FileModel.query in
// packages/database/src/models/file.ts.
type FileQuerySortField string

const (
	FileQuerySortCreatedAt FileQuerySortField = "createdAt"
	FileQuerySortUpdatedAt FileQuerySortField = "updatedAt"
	FileQuerySortName      FileQuerySortField = "name"
	FileQuerySortSize      FileQuerySortField = "size"
)

// QueryFilesParams mirrors the core filters of FileModel.query plus explicit
// fileType / parentId / pagination controls.
//
// Field mapping:
//   - Category: the baseline FilesTabs category filter ("audios", "documents",
//     "files", "images", "videos", "websites", "pages"); "all", "home" and
//     any unknown value add no constraint, and "pages" matches no uploaded
//     file, matching buildFileCategoryFilter.
//   - FileType: exact files.file_type match when non-nil and non-empty.
//   - ParentID: unset means no filter; Set(nil) means root rows
//     (parent_id IS NULL); Set with a non-empty string filters direct
//     children; Set with an empty string applies no filter.
//   - Keyword: case-insensitive substring match on files.name using the
//     baseline's raw ILIKE pattern (wildcards in the input are not escaped).
//   - Visibility: exact files.visibility match when non-nil and non-empty.
//   - Sorter / SortType: mirrors FileModel.query — a recognized sorter
//     (name, size, createdAt, updatedAt) with a non-empty sortType is ordered
//     ascending only for "asc" (case-insensitive) and descending otherwise;
//     any other combination falls back to created_at DESC.
//   - Limit / Offset: optional pagination; negative values are rejected with
//     ErrInvalidInput. nil means no limit / zero offset.
//
// The result always applies the ordinary library listing predicate from
// FileModel.query (read scope, is_deleted IS NOT TRUE, agentShare exclusion
// and hidden-source filtering with the caller's own chat attachments kept).
type QueryFilesParams struct {
	Category   string
	FileType   *string
	ParentID   Optional[*string]
	Keyword    string
	Visibility *string
	Sorter     string
	SortType   string
	Limit      *int
	Offset     *int
}

// QueryFilesResult is the paginated listing returned by QueryFiles. Total is
// the number of matching rows before Limit / Offset.
type QueryFilesResult struct {
	Items []*FileRecord
	Total int64
}

// fileLibraryHiddenSources mirrors LIBRARY_HIDDEN_FILE_SOURCES in
// packages/types/src/files/index.ts. Only the caller's own chat-attachment
// rows are restored by FileModel.query's library visibility predicate.
const fileLibraryHiddenSourcesSQL = `('acceptance', 'agent-document', 'artboard', 'canvas', 'meeting', 'tool-result', 'chat-attachment', 'skill')`

// documentApplicationPrefixes mirrors DOCUMENT_APPLICATION_PREFIXES in
// packages/database/src/utils/fileTypeCategory.ts.
var documentApplicationPrefixes = []string{
	"application/epub",
	"application/msword",
	"application/pdf",
	"application/rtf",
	"application/vnd.apple.keynote",
	"application/vnd.apple.numbers",
	"application/vnd.apple.pages",
	"application/vnd.ms-excel",
	"application/vnd.ms-powerpoint",
	"application/vnd.oasis.opendocument",
	"application/vnd.openxmlformats-officedocument",
}

// CreateFile inserts a file row in the store's caller/workspace scope and
// returns the complete stored row.
//
// It mirrors FileModel.create:
//   - user_id and workspace_id come from the store (buildWorkspacePayload),
//     with a blank workspace normalized to personal (NULL);
//   - visibility defaults to the schema's 'public';
//   - metadata has top-level agentShare provenance stripped, matching
//     stripAgentShareFileProvenance before the upload path calls create;
//   - id is generated as file_<12> when omitted;
//   - created_at / updated_at / accessed_at default to the store clock;
//   - a non-empty KnowledgeBaseID inserts the knowledge_base_files link in
//     the same transaction, so a failing link rolls the file insert back.
//
// Unique / foreign-key / constraint failures are returned as *WriteError;
// context cancellation and deadlines propagate with %w.
func (s *FileWriteStore) CreateFile(
	ctx context.Context,
	input CreateFileInput,
) (*FileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("create file", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := s.createFileTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("create file", ctx, err)
	}
	return rec, nil
}

func (s *FileWriteStore) createFileTx(
	ctx context.Context,
	tx *sql.Tx,
	input CreateFileInput,
) (*FileRecord, error) {
	if s == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}

	id := input.ID
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceFiles)
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: generate file id: %w", err)
		}
		id = generated.String()
	}

	visibility := "public"
	if input.Visibility != nil {
		visibility = *input.Visibility
	}

	now := s.clock().UTC()
	createdAt := timeOr(now, input.CreatedAt)
	updatedAt := timeOr(now, input.UpdatedAt)
	accessedAt := timeOr(now, input.AccessedAt)

	metadataArg, err := encodeJSONArg("metadata", s.scopeFileMetadata(input.Metadata))
	if err != nil {
		return nil, err
	}

	var workspaceArg any
	if s.scope.kind != scopePersonal {
		workspaceArg = s.scope.workspaceID
	}

	query := fmt.Sprintf(`INSERT INTO files (
		id, user_id, file_type, name, size, url, metadata,
		created_at, updated_at, file_hash, chunk_task_id, embedding_task_id,
		accessed_at, client_id, source, parent_id, workspace_id, visibility,
		deleted_at, is_deleted
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7,
		$8, $9, $10, $11, $12,
		$13, $14, $15, $16, $17, $18,
		$19, $20
	) RETURNING %s`, fileColumns)
	args := []any{
		id,
		s.scope.userID,
		input.FileType,
		input.Name,
		input.Size,
		input.URL,
		metadataArg,
		createdAt,
		updatedAt,
		nullableString(input.FileHash),
		nullableString(input.ChunkTaskID),
		nullableString(input.EmbeddingTaskID),
		accessedAt,
		nullableString(input.ClientID),
		nullableString(input.Source),
		nullableString(input.ParentID),
		workspaceArg,
		visibility,
		nullableTime(input.DeletedAt),
		nullableBool(input.IsDeleted),
	}

	// The baseline files AFTER INSERT trigger enqueues the file row at
	// priority 10; a knowledge_base_files link written in the same transaction
	// additionally fans out the file and its mirror documents at priority 0
	// (the outbox upsert keeps the lower priority). Both writes share tx so a
	// failing link or outbox enqueue rolls the file row back.
	rec, err := scanFile(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapWriteError("create file", ctx, err)
	}
	if rec == nil {
		return nil, &WriteError{Op: "create file", Kind: WriteErrorDatabase}
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, FileFtsOutboxEntity, []string{id}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}

	if input.KnowledgeBaseID != nil && *input.KnowledgeBaseID != "" {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO knowledge_base_files
				(knowledge_base_id, file_id, user_id, workspace_id)
			 VALUES ($1, $2, $3, $4)`,
			*input.KnowledgeBaseID,
			id,
			s.scope.userID,
			workspaceArg,
		); err != nil {
			return nil, mapWriteError("create file knowledge base link", ctx, err)
		}
		if err := enqueueKnowledgeBaseFilesFanoutTx(ctx, tx, []string{id}); err != nil {
			return nil, err
		}
	}
	return rec, nil
}

// UpdateFile applies patch within the ordinary file scope and returns the
// updated row, or (nil, nil) when no live, visible, ordinary file matched.
//
// updated_at is always set to the store clock's current time, including for
// an empty patch, matching FileModel.update. Caller metadata has top-level
// agentShare provenance stripped, matching the baseline write path; non-object
// JSON metadata is written unchanged.
//
// Rows that are missing, soft-deleted, outside the caller's personal/workspace
// visibility or carrying agentShare provenance are not updated. Database and
// constraint failures are returned as *WriteError.
func (s *FileWriteStore) UpdateFile(
	ctx context.Context,
	id string,
	patch FileUpdate,
) (*FileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}

	sets := make([]string, 0, 13)
	args := []any{id}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}

	if patch.FileType.Set {
		add("file_type", patch.FileType.Value)
	}
	if patch.Name.Set {
		add("name", patch.Name.Value)
	}
	if patch.Size.Set {
		add("size", patch.Size.Value)
	}
	if patch.URL.Set {
		add("url", patch.URL.Value)
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONArg("metadata", s.scopeFileMetadata(patch.Metadata.Value))
		if err != nil {
			return nil, err
		}
		args = append(args, encoded)
		sets = append(sets, fmt.Sprintf("metadata = $%d", len(args)))
	}
	if patch.FileHash.Set {
		add("file_hash", nullableString(patch.FileHash.Value))
	}
	if patch.Source.Set {
		add("source", nullableString(patch.Source.Value))
	}
	if patch.ParentID.Set {
		add("parent_id", nullableString(patch.ParentID.Value))
	}
	if patch.ClientID.Set {
		add("client_id", nullableString(patch.ClientID.Value))
	}
	if patch.ChunkTaskID.Set {
		add("chunk_task_id", nullableString(patch.ChunkTaskID.Value))
	}
	if patch.EmbeddingTaskID.Set {
		add("embedding_task_id", nullableString(patch.EmbeddingTaskID.Value))
	}
	if patch.Visibility.Set {
		add("visibility", patch.Visibility.Value)
	}
	add("updated_at", s.clock().UTC())

	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	accessSQL, accessArgs := fileAccessPredicate(len(args)+1+len(scopeArgs), s.accessScope)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)
	query := fmt.Sprintf(
		`UPDATE files SET %s
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
			AND (%s)
		 RETURNING %s`,
		strings.Join(sets, ", "), scopeSQL, accessSQL, fileColumns,
	)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("update file", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var syncedDocumentIDs []string
	if patch.Name.Set || patch.ParentID.Set {
		syncedDocumentIDs, err = syncDocumentsFromFileTx(ctx, tx, s.scope, id, SyncFromFilePatch{
			Name:     patch.Name,
			ParentID: patch.ParentID,
		})
		if err != nil {
			return nil, err
		}
	}

	lockScopeSQL, lockScopeArgs := s.scope.predicate(2)
	lockAccessSQL, lockAccessArgs := fileAccessPredicate(2+len(lockScopeArgs), s.accessScope)
	lockArgs := make([]any, 0, len(lockScopeArgs)+len(lockAccessArgs)+1)
	lockArgs = append(lockArgs, id)
	lockArgs = append(lockArgs, lockScopeArgs...)
	lockArgs = append(lockArgs, lockAccessArgs...)
	var oldVisibility sql.NullString
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT visibility FROM files
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
			AND (%s)
		 FOR UPDATE`,
		lockScopeSQL, lockAccessSQL,
	), lockArgs...).Scan(&oldVisibility)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError("update file", ctx, err)
	}

	rec, err := scanFile(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapWriteError("update file", ctx, err)
	}
	if rec == nil {
		return nil, nil
	}
	priority := queue.OutboxPriorityDefault
	if patch.Visibility.Set && (!oldVisibility.Valid || oldVisibility.String != patch.Visibility.Value) {
		priority = queue.OutboxPriorityDestructive
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, FileFtsOutboxEntity, []string{id}, priority,
	); err != nil {
		return nil, err
	}
	if len(syncedDocumentIDs) > 0 {
		if err := enqueueDocumentFtsOutboxTx(
			ctx, tx, syncedDocumentIDs, queue.OutboxPriorityDefault,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("update file", ctx, err)
	}
	return rec, nil
}

// DeleteFile soft-deletes the visible ordinary file with id and returns the
// number of affected rows (0 or 1).
//
// Soft deletion stamps is_deleted = true and deleted_at = the store clock,
// matching the recycle-bin trashStamp contract in
// packages/database/src/utils/softDelete.ts. The row stays in place (chunks,
// mirror documents and storage objects are not touched here) and becomes
// visible again to FileStore reads built with IncludeTrashed. The baseline
// FileModel.delete hard-deletes; this store deliberately soft-deletes as
// required by L3-30 and documents the difference in the README.
//
// Rows that are missing, already soft-deleted, out of scope or carrying
// agentShare provenance affect zero rows without error.
func (s *FileWriteStore) DeleteFile(
	ctx context.Context,
	id string,
	options ...FileDeleteOptions,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	fileScope, err := resolveDeleteAccessScope(s.accessScope, s.accessErr, options)
	if err != nil {
		return 0, err
	}

	scopeSQL, scopeArgs := s.scope.predicate(3)
	accessSQL, accessArgs := fileAccessPredicate(3+len(scopeArgs), fileScope)
	args := make([]any, 0, 2+len(scopeArgs)+len(accessArgs))
	args = append(args, s.clock().UTC(), id)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)
	query := fmt.Sprintf(
		`UPDATE files
		 SET is_deleted = true, deleted_at = $1
		 WHERE id = $2
			AND (%s)
			AND is_deleted IS NOT TRUE
			AND (%s)`,
		scopeSQL, accessSQL,
	)

	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete file", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapWriteError("delete file", ctx, err)
	}
	return affected, nil
}

// DeleteFiles soft-deletes every live, visible ordinary file among ids and
// returns the number of affected rows.
//
// An empty input returns 0 without querying the database. Duplicate ids are
// collapsed. Filtering mirrors FileDeletionRepository.deleteMany: the caller's
// scope, ordinary agentShare provenance and live rows only; the baseline's
// restrictToCreator switch is supported through FileDeleteOptions. Rows
// already soft-deleted, missing or out of scope are left untouched.
func (s *FileWriteStore) DeleteFiles(
	ctx context.Context,
	ids []string,
	options ...FileDeleteOptions,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	fileScope, scopeErr := resolveDeleteAccessScope(s.accessScope, s.accessErr, options)
	if scopeErr != nil {
		return 0, scopeErr
	}

	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return 0, nil
	}

	args := make([]any, 0, len(unique)+4)
	addArg := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}
	nowPlaceholder := addArg(s.clock().UTC())
	placeholders := make([]string, len(unique))
	for i, id := range unique {
		placeholders[i] = addArg(id)
	}

	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	accessSQL, accessArgs := fileAccessPredicate(len(args)+1+len(scopeArgs), fileScope)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)

	conditions := []string{
		"id IN (" + strings.Join(placeholders, ", ") + ")",
		"(" + scopeSQL + ")",
		"is_deleted IS NOT TRUE",
		"(" + accessSQL + ")",
	}
	if len(options) > 0 && options[0].RestrictToCreator {
		conditions = append(conditions, "user_id = "+addArg(s.scope.userID))
	}

	query := fmt.Sprintf(
		`UPDATE files
		 SET is_deleted = true, deleted_at = %s
		 WHERE %s`,
		nowPlaceholder, strings.Join(conditions, " AND "),
	)

	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete files", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapWriteError("delete files", ctx, err)
	}
	return affected, nil
}

// QueryFiles lists files visible to the caller's ordinary listing scope.
//
// It mirrors the core of FileModel.query (scope, optional visibility and
// category filters, case-insensitive name search, library visibility with
// hidden sources and agentShare provenance excluded, and baseline field
// sorting) and adds explicit fileType / parentId filters plus optional
// limit/offset pagination and a total count. It never lists soft-deleted rows.
//
// The baseline model leaves ordering ties to PostgreSQL and returns all rows
// regardless of the router's limit/offset; this store appends id ASC as a
// deterministic tie-breaker and applies the requested pagination.
func (s *FileWriteStore) QueryFiles(
	ctx context.Context,
	params QueryFilesParams,
) (QueryFilesResult, error) {
	if s == nil || s.db == nil {
		return QueryFilesResult{}, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return QueryFilesResult{}, err
	}
	if params.Limit != nil && *params.Limit < 0 {
		return QueryFilesResult{}, fmt.Errorf(
			"%w: negative file query limit %d", ErrInvalidInput, *params.Limit,
		)
	}
	if params.Offset != nil && *params.Offset < 0 {
		return QueryFilesResult{}, fmt.Errorf(
			"%w: negative file query offset %d", ErrInvalidInput, *params.Offset,
		)
	}

	args := make([]any, 0, 16)
	addArg := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}

	conditions := make([]string, 0, 12)
	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	conditions = append(conditions, "("+scopeSQL+")", "is_deleted IS NOT TRUE")

	// Mirror libraryVisibleFile(source, metadata) OR ownChatAttachment(source,
	// user_id, caller): hidden sources stay out of listings except the
	// caller's own chat attachments, and agentShare provenance is always
	// excluded.
	callerPlaceholder := addArg(s.scope.userID)
	conditions = append(conditions, fmt.Sprintf(
		`(((source IS NULL OR source NOT IN %s) AND %s)
			OR (source = 'chat-attachment' AND user_id = %s AND %s))`,
		fileLibraryHiddenSourcesSQL, ordinaryFileAccessPredicate, callerPlaceholder,
		ordinaryFileAccessPredicate,
	))

	if params.Visibility != nil && *params.Visibility != "" {
		conditions = append(conditions, "visibility = "+addArg(*params.Visibility))
	}
	if params.FileType != nil && *params.FileType != "" {
		conditions = append(conditions, "file_type = "+addArg(*params.FileType))
	}
	if params.ParentID.Set {
		if params.ParentID.Value == nil {
			conditions = append(conditions, "parent_id IS NULL")
		} else if *params.ParentID.Value != "" {
			conditions = append(conditions, "parent_id = "+addArg(*params.ParentID.Value))
		}
	}
	if params.Keyword != "" {
		conditions = append(conditions, "name ILIKE "+addArg("%"+params.Keyword+"%"))
	}

	categorySQL, categoryNone := fileCategoryCondition(params.Category, addArg)
	if categoryNone {
		conditions = append(conditions, "false")
	} else if categorySQL != "" {
		conditions = append(conditions, categorySQL)
	}

	orderBy := "created_at DESC, id ASC"
	if params.Sorter != "" && params.SortType != "" {
		direction := "DESC"
		if strings.EqualFold(params.SortType, "asc") {
			direction = "ASC"
		}
		switch FileQuerySortField(params.Sorter) {
		case FileQuerySortCreatedAt:
			orderBy = "created_at " + direction + ", id ASC"
		case FileQuerySortUpdatedAt:
			orderBy = "updated_at " + direction + ", id ASC"
		case FileQuerySortName:
			orderBy = "name " + direction + ", id ASC"
		case FileQuerySortSize:
			orderBy = "size " + direction + ", id ASC"
		}
	}

	whereSQL := strings.Join(conditions, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM files WHERE `+whereSQL,
		args...,
	).Scan(&total); err != nil {
		return QueryFilesResult{}, mapWriteError("query files count", ctx, err)
	}

	query := fmt.Sprintf(
		`SELECT %s FROM files WHERE %s ORDER BY %s`,
		fileColumns, whereSQL, orderBy,
	)
	if params.Limit != nil {
		query += " LIMIT " + addArg(*params.Limit)
	}
	if params.Offset != nil {
		query += " OFFSET " + addArg(*params.Offset)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryFilesResult{}, mapWriteError("query files", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*FileRecord, 0)
	for rows.Next() {
		rec, scanErr := scanFile(rows)
		if scanErr != nil {
			return QueryFilesResult{}, mapWriteError("scan queried file row", ctx, scanErr)
		}
		if rec != nil {
			items = append(items, rec)
		}
	}
	if err := rows.Err(); err != nil {
		return QueryFilesResult{}, mapWriteError("iterate queried file rows", ctx, err)
	}

	return QueryFilesResult{Items: items, Total: total}, nil
}

// fileCategoryCondition mirrors buildFileCategoryFilter in
// packages/database/src/utils/fileTypeCategory.ts for the files table. It
// returns the SQL condition and whether the category can never match a row.
func fileCategoryCondition(
	category string,
	addArg func(any) string,
) (condition string, none bool) {
	documentCondition := func() string {
		parts := make([]string, 0, 1+len(documentApplicationPrefixes))
		parts = append(parts, "file_type ILIKE "+addArg("text/%"))
		for _, prefix := range documentApplicationPrefixes {
			parts = append(parts, "file_type ILIKE "+addArg(prefix+"%"))
		}
		return "(" + strings.Join(parts, " OR ") + ")"
	}

	switch category {
	case "audios":
		return "file_type ILIKE " + addArg("audio%"), false
	case "documents":
		return documentCondition(), false
	case "files":
		parts := []string{
			"NOT " + documentCondition(),
			"file_type NOT ILIKE " + addArg("audio%"),
			"file_type NOT ILIKE " + addArg("image%"),
			"file_type NOT ILIKE " + addArg("video%"),
			"file_type NOT ILIKE " + addArg("custom/%"),
		}
		return "(" + strings.Join(parts, " AND ") + ")", false
	case "images":
		return "file_type ILIKE " + addArg("image%"), false
	case "pages":
		return "", true
	case "videos":
		return "file_type ILIKE " + addArg("video%"), false
	case "websites":
		return "file_type ILIKE " + addArg("text/html%"), false
	default:
		return "", false
	}
}

// scopeFileMetadata mirrors stripAgentShareFileProvenance from
// packages/types/src/files/upload.ts: a JSON object loses its top-level
// agentShare key; non-object JSON is returned unchanged. For an agentShare
// access scope the store injects its own {shareId, visitorUserId} provenance
// into object metadata. The caller's map is never mutated.
func (s *FileWriteStore) scopeFileMetadata(metadata any) any {
	object, ok := metadata.(map[string]any)
	if !ok {
		if s.accessScope.Type != core.FileAccessScopeTypeAgentShare {
			return metadata
		}
		return map[string]any{
			"agentShare": map[string]any{
				"shareId":       s.accessScope.ShareID,
				"visitorUserId": s.accessScope.VisitorUserID,
			},
		}
	}
	if object == nil {
		if s.accessScope.Type != core.FileAccessScopeTypeAgentShare {
			return nil
		}
		object = map[string]any{}
	}
	sanitized := make(map[string]any, len(object)+1)
	for key, value := range object {
		if key == "agentShare" {
			continue
		}
		sanitized[key] = value
	}
	if s.accessScope.Type == core.FileAccessScopeTypeAgentShare {
		sanitized["agentShare"] = map[string]any{
			"shareId":       s.accessScope.ShareID,
			"visitorUserId": s.accessScope.VisitorUserID,
		}
	}
	return sanitized
}

func timeOr(fallback time.Time, value *time.Time) time.Time {
	if value == nil {
		return fallback
	}
	return value.UTC()
}
