package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// FileStoreOptions configures a per-request FileStore.
type FileStoreOptions struct {
	// UserID is the authenticated caller. It is always required for personal
	// reads and for seeing the caller's own private rows in workspace mode.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// IncludeTrashed skips the is_deleted IS NOT TRUE filter. It is intended
	// for recycle-bin and internal test reads only; the default is false.
	IncludeTrashed bool
}

// FileRecord is the read model for a row of public.files.
//
// SQL NULL values for FileHash, ChunkTaskID, EmbeddingTaskID, ClientID,
// Source, ParentID, WorkspaceID and Visibility are represented as empty
// strings, matching DocumentRecord. Metadata is decoded only when the stored
// jsonb value is an object; SQL NULL, JSON null and non-object JSON yield a
// nil map. SoftDeleted is true only when is_deleted IS TRUE; false and NULL
// both read as false. DeletedAt is nil when deleted_at IS NULL.
type FileRecord struct {
	ID              string
	UserID          string
	FileType        string
	Name            string
	Size            int
	URL             string
	Metadata        map[string]any
	CreatedAt       time.Time
	UpdatedAt       time.Time
	FileHash        string
	ChunkTaskID     string
	EmbeddingTaskID string
	AccessedAt      time.Time
	ClientID        string
	Source          string
	ParentID        string
	WorkspaceID     string
	Visibility      string
	SoftDeleted     bool
	DeletedAt       *time.Time
}

// fileColumns is the full public.files projection in db/schema.sql column
// order (id, user_id, file_type, name, size, url, metadata, created_at,
// updated_at, file_hash, chunk_task_id, embedding_task_id, accessed_at,
// client_id, source, parent_id, workspace_id, visibility, deleted_at,
// is_deleted).
const fileColumns = `id, user_id, file_type, name, size, url, metadata,
	created_at, updated_at, file_hash, chunk_task_id, embedding_task_id,
	accessed_at, client_id, source, parent_id, workspace_id, visibility,
	deleted_at, is_deleted`

// ordinaryFileAccessPredicate mirrors notAgentShareFile / ordinary
// fileMatchesAccessScope in packages/database/src/utils/fileVisibility.ts:
// files whose metadata carries the agentShare key are excluded, regardless of
// the key's value (null and false included). Only key presence matters.
const ordinaryFileAccessPredicate = `NOT COALESCE(metadata ? 'agentShare', false)`

// normalizeFileAccessScope applies the baseline default ordinary scope when no
// explicit scope is supplied and validates explicit scopes without silently
// widening or narrowing them.
func normalizeFileAccessScope(scopes []core.FileAccessScope) (core.FileAccessScope, error) {
	scope := core.OrdinaryFileAccessScope()
	if len(scopes) > 0 {
		scope = scopes[0]
	}
	if err := scope.Validate(); err != nil {
		return core.FileAccessScope{}, err
	}
	return scope, nil
}

// fileAccessPredicate renders fileMatchesAccessScope for files.metadata using
// placeholders starting at start. The agentShare variant binds shareId and
// visitorUserId; TopicID is carried by callers but is not part of the baseline
// file provenance predicate.
func fileAccessPredicate(start int, scope core.FileAccessScope) (string, []any) {
	if scope.Type == core.FileAccessScopeTypeAgentShare {
		return fmt.Sprintf(
			`metadata -> 'agentShare' ->> 'shareId' = $%d
				AND metadata -> 'agentShare' ->> 'visitorUserId' = $%d`,
			start, start+1,
		), []any{scope.ShareID, scope.VisitorUserID}
	}
	return ordinaryFileAccessPredicate, nil
}

// FileStore reads files for one caller and scope.
//
// A FileStore is immutable after construction and safe for concurrent use.
// Construct one per request so caller and workspace options never leak across
// requests.
type FileStore struct {
	db             *sql.DB
	scope          readScope
	includeTrashed bool
}

// NewFileStore creates a per-request file read store. A nil db is accepted so
// callers can build a store unconditionally; all queries then return
// ErrNilDB.
func NewFileStore(db *sql.DB, opts FileStoreOptions) *FileStore {
	return &FileStore{
		db:             db,
		scope:          makeReadScope(opts.UserID, opts.WorkspaceID, CallerAgentVisibilityPrivate),
		includeTrashed: opts.IncludeTrashed,
	}
}

// FindByID returns the file in the caller's read scope with the ordinary file
// access scope, or nil when the row does not exist, is outside scope, is
// private to another workspace member, carries agent-share provenance, or is
// soft-deleted (unless the store was built with IncludeTrashed).
//
// Database and context errors are wrapped with %w and never converted into
// not-found.
func (s *FileStore) FindByID(
	ctx context.Context,
	id string,
	fileScopes ...core.FileAccessScope,
) (*FileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	fileScope, err := normalizeFileAccessScope(fileScopes)
	if err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.scope.predicate(2)
	accessSQL, accessArgs := fileAccessPredicate(2+len(scopeArgs), fileScope)
	trashPlaceholder := 2 + len(scopeArgs) + len(accessArgs)
	args := make([]any, 0, 2+len(scopeArgs)+len(accessArgs))
	args = append(args, id)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)
	args = append(args, s.includeTrashed)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM files
		 WHERE id = $1
			AND (%s)
			AND ($%d::boolean OR is_deleted IS NOT TRUE)
			AND (%s)
			LIMIT 1`,
		fileColumns, scopeSQL, trashPlaceholder, accessSQL,
	)
	rec, err := scanFile(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find file by id: %w", err)
	}
	return rec, nil
}

// FindByIDs returns the visible files for ids with the ordinary file access
// scope.
//
// An empty input returns an empty slice without querying the database. The
// result preserves the input order and contains each matching row once, even
// when an id is repeated. Ids that do not exist or are outside the caller's
// read scope are omitted. This differs from the baseline findByIds, which
// leaves row order to PostgreSQL; callers needing deterministic order get the
// input order here.
//
// Database and context errors are wrapped with %w and never converted into
// not-found.
func (s *FileStore) FindByIDs(
	ctx context.Context,
	ids []string,
	fileScopes ...core.FileAccessScope,
) ([]*FileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	fileScope, err := normalizeFileAccessScope(fileScopes)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*FileRecord{}, nil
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

	placeholders := make([]string, len(unique))
	args := make([]any, 0, len(unique)+3)
	for i, id := range unique {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args = append(args, id)
	}
	next := len(unique) + 1
	scopeSQL, scopeArgs := s.scope.predicate(next)
	accessSQL, accessArgs := fileAccessPredicate(next+len(scopeArgs), fileScope)
	trashPlaceholder := next + len(scopeArgs) + len(accessArgs)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)
	args = append(args, s.includeTrashed)

	query := fmt.Sprintf(
		`SELECT %s
		 FROM files
		 WHERE id IN (%s)
			AND (%s)
			AND ($%d::boolean OR is_deleted IS NOT TRUE)
			AND (%s)`,
		fileColumns, strings.Join(placeholders, ", "), scopeSQL,
		trashPlaceholder, accessSQL,
	)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find files by ids: %w", err)
	}
	defer func() { _ = rows.Close() }()

	found := make(map[string]*FileRecord, len(unique))
	for rows.Next() {
		rec, scanErr := scanFile(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: scan file row: %w", scanErr)
		}
		if rec != nil {
			found[rec.ID] = rec
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate file rows: %w", err)
	}

	result := make([]*FileRecord, 0, len(found))
	for _, id := range unique {
		if rec, ok := found[id]; ok {
			result = append(result, rec)
		}
	}
	return result, nil
}

func scanFile(row rowScanner) (*FileRecord, error) {
	var (
		rec             FileRecord
		metadataRaw     []byte
		fileHash        sql.NullString
		chunkTaskID     sql.NullString
		embeddingTaskID sql.NullString
		clientID        sql.NullString
		source          sql.NullString
		parentID        sql.NullString
		workspaceID     sql.NullString
		visibility      sql.NullString
		deletedAt       sql.NullTime
		isDeleted       sql.NullBool
	)
	err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&rec.FileType,
		&rec.Name,
		&rec.Size,
		&rec.URL,
		&metadataRaw,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&fileHash,
		&chunkTaskID,
		&embeddingTaskID,
		&rec.AccessedAt,
		&clientID,
		&source,
		&parentID,
		&workspaceID,
		&visibility,
		&deletedAt,
		&isDeleted,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	rec.Metadata = decodeMetadata(metadataRaw)
	rec.FileHash = fileHash.String
	rec.ChunkTaskID = chunkTaskID.String
	rec.EmbeddingTaskID = embeddingTaskID.String
	rec.ClientID = clientID.String
	rec.Source = source.String
	rec.ParentID = parentID.String
	rec.WorkspaceID = workspaceID.String
	rec.Visibility = visibility.String
	rec.SoftDeleted = isDeleted.Valid && isDeleted.Bool
	if deletedAt.Valid {
		value := deletedAt.Time
		rec.DeletedAt = &value
	}
	return &rec, nil
}

// FileStoreAttachmentLookup adapts FileStore to core.AttachmentFileLookup.
//
// Both valid scope variants are supported: ordinary filters out agentShare
// provenance, and agentShare matches files whose metadata.agentShare carries
// the requested shareId and visitorUserId. Invalid scopes return
// core.ErrInvalidFileAccessScope without touching the database.
type FileStoreAttachmentLookup struct {
	store *FileStore
}

var _ core.AttachmentFileLookup = (*FileStoreAttachmentLookup)(nil)

// NewFileStoreAttachmentLookup wraps a FileStore for core attachment
// resolution.
func NewFileStoreAttachmentLookup(store *FileStore) *FileStoreAttachmentLookup {
	return &FileStoreAttachmentLookup{store: store}
}

// FindByIDs implements core.AttachmentFileLookup. It validates scope first and
// delegates the scoped read to FileStore.FindByIDs.
func (l *FileStoreAttachmentLookup) FindByIDs(
	ctx context.Context,
	ids []string,
	scope core.FileAccessScope,
) ([]core.AttachmentFileRecord, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if l == nil || l.store == nil {
		return nil, ErrNilDB
	}
	records, err := l.store.FindByIDs(ctx, ids, scope)
	if err != nil {
		return nil, err
	}
	result := make([]core.AttachmentFileRecord, 0, len(records))
	for _, rec := range records {
		if rec == nil {
			continue
		}
		size := int64(rec.Size)
		result = append(result, core.AttachmentFileRecord{
			ID:       rec.ID,
			FileType: rec.FileType,
			Name:     rec.Name,
			Size:     &size,
			URL:      rec.URL,
			Metadata: rec.Metadata,
		})
	}
	return result, nil
}
