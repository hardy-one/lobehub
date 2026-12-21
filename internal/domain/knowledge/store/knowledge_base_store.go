package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// knowledgeBaseColumns is the full knowledge_bases projection read by both
// FindByID and Query. The baseline query selects a subset (it omits
// workspace_id, client_id, accessed_at and the recycle-bin columns); returning
// the full read model keeps one record type for both reads.
const knowledgeBaseColumns = `id, name, description, avatar, type, user_id,
	client_id, is_public, settings, workspace_id, visibility,
	is_deleted, deleted_at, accessed_at, created_at, updated_at`

// isUserKnowledgeBasePredicate mirrors isUserKnowledgeBase() in
// packages/database/src/utils/knowledgeBaseType.ts: a NULL type is an ordinary
// user library, while the dedicated owner types ('agent', 'project') are
// excluded from library lists.
const isUserKnowledgeBasePredicate = `(type IS NULL OR type NOT IN ('agent', 'project'))`

// KnowledgeBaseStoreOptions configures a per-request KnowledgeBaseStore.
type KnowledgeBaseStoreOptions struct {
	// UserID is the authenticated caller. It scopes personal reads and the
	// caller's own private rows in workspace mode.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// CallerAgentVisibility is the default callerAgentVisibility for
	// FindByID and Query. "public" excludes creator-private and owner rows in
	// workspace mode; empty, "private" or any other value uses the standard
	// filter. Personal mode ignores it.
	CallerAgentVisibility CallerAgentVisibility
	// DeleteOptions controls the cascade Delete / DeleteAll perform against
	// exclusive linked files (baseline KnowledgeBaseModel.deleteWithFiles).
	DeleteOptions KnowledgeBaseDeleteOptions
}

// KnowledgeBaseQueryOptions mirrors the options of KnowledgeBaseModel.query.
type KnowledgeBaseQueryOptions struct {
	// CallerAgentVisibility overrides the store default when non-empty.
	CallerAgentVisibility CallerAgentVisibility
	// Visibility mirrors options.visibility: when non-empty, only knowledge
	// bases with that visibility are returned ('private' or 'public').
	Visibility string
}

// KnowledgeBaseRecord is the knowledge base read model returned by
// KnowledgeBaseStore.
//
// SQL NULL values for Description, Avatar, Type, ClientID, WorkspaceID and
// Visibility are represented as empty strings. IsPublic is nil when is_public
// IS NULL, matching the nullable boolean in the schema. Settings is decoded
// when the stored jsonb value is an object; SQL NULL, JSON null and non-object
// JSON yield a nil map. SoftDeleted is true only when is_deleted IS TRUE;
// FindByID and Query always filter trashed rows out, so they return false and
// a nil DeletedAt, but the fields keep the record complete for callers that
// build records from the same schema.
type KnowledgeBaseRecord struct {
	ID          string
	Name        string
	Description string
	Avatar      string
	Type        string
	UserID      string
	ClientID    string
	IsPublic    *bool
	Settings    map[string]any
	WorkspaceID string
	Visibility  string
	SoftDeleted bool
	DeletedAt   *time.Time
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// KnowledgeBaseStore reads knowledge bases and their file links for one
// caller and scope.
//
// A KnowledgeBaseStore is immutable after construction and safe for concurrent
// use. Construct one per request so caller and workspace options never leak
// across requests.
type KnowledgeBaseStore struct {
	db            *sql.DB
	scope         readScope
	deleteOptions KnowledgeBaseDeleteOptions
}

// NewKnowledgeBaseStore creates a per-request knowledge base read store. A
// nil db is accepted so callers can build a store unconditionally; all queries
// then return ErrNilDB.
func NewKnowledgeBaseStore(db *sql.DB, opts KnowledgeBaseStoreOptions) *KnowledgeBaseStore {
	return &KnowledgeBaseStore{
		db:            db,
		scope:         makeReadScope(opts.UserID, opts.WorkspaceID, opts.CallerAgentVisibility),
		deleteOptions: opts.DeleteOptions,
	}
}

// FindByID returns the knowledge base in the caller's read scope, or nil when
// the row does not exist, is outside scope, is private to another workspace
// member, or is soft-deleted.
//
// Like the baseline findById, this does not apply isUserKnowledgeBase: a
// dedicated 'agent' or 'project' library remains reachable by id for its
// owner flows. An optional callerAgentVisibility argument overrides the store
// default; pass CallerAgentVisibilityPublic to tighten a workspace read or
// CallerAgentVisibilityPrivate to force the standard filter.
func (s *KnowledgeBaseStore) FindByID(
	ctx context.Context,
	id string,
	callerAgentVisibility ...CallerAgentVisibility,
) (*KnowledgeBaseRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scope := s.scope
	if len(callerAgentVisibility) > 0 && callerAgentVisibility[0] != "" {
		scope = scope.withCallerAgentVisibility(callerAgentVisibility[0])
	}
	scopeSQL, scopeArgs := scope.predicate(2)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM knowledge_bases
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
		 LIMIT 1`,
		knowledgeBaseColumns, scopeSQL,
	)
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, id)
	args = append(args, scopeArgs...)

	rec, err := scanKnowledgeBase(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find knowledge base by id: %w", err)
	}
	return rec, nil
}

// Query returns the user knowledge bases in the caller's read scope ordered by
// updated_at DESC, mirroring KnowledgeBaseModel.query.
//
// Dedicated 'agent' and 'project' libraries are excluded like the baseline
// isUserKnowledgeBase predicate. The baseline has no pagination, limit,
// keyword or parent filter, so all matching rows are returned. Ties in
// updated_at keep PostgreSQL's unspecified order, matching the baseline
// ORDER BY.
func (s *KnowledgeBaseStore) Query(
	ctx context.Context,
	options KnowledgeBaseQueryOptions,
) ([]KnowledgeBaseRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scope := s.scope
	if options.CallerAgentVisibility != "" {
		scope = scope.withCallerAgentVisibility(options.CallerAgentVisibility)
	}
	scopeSQL, scopeArgs := scope.predicate(1)
	args := append([]any{}, scopeArgs...)
	conditions := []string{
		"(" + scopeSQL + ")",
		"is_deleted IS NOT TRUE",
		isUserKnowledgeBasePredicate,
	}
	if options.Visibility != "" {
		args = append(args, options.Visibility)
		conditions = append(conditions, fmt.Sprintf("visibility = $%d", len(args)))
	}

	query := fmt.Sprintf(
		`SELECT %s
		 FROM knowledge_bases
		 WHERE %s
		 ORDER BY updated_at DESC`,
		knowledgeBaseColumns, strings.Join(conditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: query knowledge bases: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]KnowledgeBaseRecord, 0)
	for rows.Next() {
		rec, scanErr := scanKnowledgeBase(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: scan knowledge base row: %w", scanErr)
		}
		if rec != nil {
			result = append(result, *rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate knowledge base rows: %w", err)
	}
	return result, nil
}

// CountFileUsage returns the sum of files.size for every knowledge_base_files
// row linked to id within the caller's scope, mirroring
// KnowledgeBaseModel.countFileUsage.
//
// Like the baseline, the scope predicate is applied to knowledge_base_files
// (not to files), the inner join does not filter trashed files, and a
// knowledge base with no scoped links returns 0.
func (s *KnowledgeBaseStore) CountFileUsage(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		2,
		"knowledge_base_files.user_id",
		"knowledge_base_files.workspace_id",
		"",
	)
	query := fmt.Sprintf(
		`SELECT COALESCE(SUM(files.size), 0)
		 FROM knowledge_base_files
		 INNER JOIN files ON files.id = knowledge_base_files.file_id
		 WHERE knowledge_base_files.knowledge_base_id = $1
			AND (%s)`,
		scopeSQL,
	)
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, id)
	args = append(args, scopeArgs...)

	var total int64
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("knowledge/store: count knowledge base file usage: %w", err)
	}
	return total, nil
}

// HasForeignLinkedRows reports whether the knowledge base's cascade (linked
// files plus documents linked by knowledge_base_id or by a linked file_id)
// contains a row owned by another user, mirroring
// KnowledgeBaseModel.hasForeignLinkedRows.
//
// Like the baseline, neither lookup applies a workspace, visibility or
// soft-delete filter: it checks raw link rows by knowledge_base_id and any
// document attached through them.
func (s *KnowledgeBaseStore) HasForeignLinkedRows(ctx context.Context, id string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	const query = `
SELECT EXISTS (
	SELECT 1
	FROM files
	WHERE files.id IN (
		SELECT knowledge_base_files.file_id
		FROM knowledge_base_files
		WHERE knowledge_base_files.knowledge_base_id = $1
	)
		AND files.user_id <> $2
) OR EXISTS (
	SELECT 1
	FROM documents
	WHERE (
		documents.knowledge_base_id = $1
		OR documents.file_id IN (
			SELECT knowledge_base_files.file_id
			FROM knowledge_base_files
			WHERE knowledge_base_files.knowledge_base_id = $1
		)
	)
		AND documents.user_id <> $2
)`

	var foreign bool
	if err := s.db.QueryRowContext(ctx, query, id, s.scope.userID).Scan(&foreign); err != nil {
		return false, fmt.Errorf("knowledge/store: check knowledge base foreign linked rows: %w", err)
	}
	return foreign, nil
}

// FindExclusiveFileIDs returns the file ids linked to knowledgeBaseID that are
// linked to exactly one knowledge base among the links visible in the caller's
// scope, mirroring KnowledgeBaseModel.findExclusiveFileIds.
//
// Like the baseline, the count is scoped by knowledge_base_files' workspace (or
// personal user/workspace) and ignores links outside that scope. The baseline
// does not order the result; callers needing deterministic order must sort it.
func (s *KnowledgeBaseStore) FindExclusiveFileIDs(
	ctx context.Context,
	knowledgeBaseID string,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		2,
		"knowledge_base_files.user_id",
		"knowledge_base_files.workspace_id",
		"",
	)
	query := fmt.Sprintf(
		`SELECT knowledge_base_files.file_id
		 FROM knowledge_base_files
		 WHERE (%s)
			AND knowledge_base_files.file_id IN (
				SELECT knowledge_base_files.file_id
				FROM knowledge_base_files
				WHERE knowledge_base_files.knowledge_base_id = $1
					AND (%s)
			)
		 GROUP BY knowledge_base_files.file_id
		 HAVING count(*) = 1`,
		scopeSQL, scopeSQL,
	)
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, knowledgeBaseID)
	args = append(args, scopeArgs...)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find exclusive knowledge base file ids: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]string, 0)
	for rows.Next() {
		var fileID string
		if err := rows.Scan(&fileID); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan exclusive file id: %w", err)
		}
		result = append(result, fileID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate exclusive file ids: %w", err)
	}
	return result, nil
}

func scanKnowledgeBase(row rowScanner) (*KnowledgeBaseRecord, error) {
	var (
		rec           KnowledgeBaseRecord
		description   sql.NullString
		avatar        sql.NullString
		knowledgeType sql.NullString
		clientID      sql.NullString
		isPublic      sql.NullBool
		settingsRaw   []byte
		workspaceID   sql.NullString
		visibility    sql.NullString
		isDeleted     sql.NullBool
		deletedAt     sql.NullTime
	)
	err := row.Scan(
		&rec.ID,
		&rec.Name,
		&description,
		&avatar,
		&knowledgeType,
		&rec.UserID,
		&clientID,
		&isPublic,
		&settingsRaw,
		&workspaceID,
		&visibility,
		&isDeleted,
		&deletedAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	rec.Description = description.String
	rec.Avatar = avatar.String
	rec.Type = knowledgeType.String
	rec.ClientID = clientID.String
	if isPublic.Valid {
		value := isPublic.Bool
		rec.IsPublic = &value
	}
	rec.Settings = decodeMetadata(settingsRaw)
	rec.WorkspaceID = workspaceID.String
	rec.Visibility = visibility.String
	rec.SoftDeleted = isDeleted.Valid && isDeleted.Bool
	if deletedAt.Valid {
		value := deletedAt.Time
		rec.DeletedAt = &value
	}
	return &rec, nil
}
