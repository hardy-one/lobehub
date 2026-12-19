package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrNilDB is returned when a DocumentStore is built without a database
// handle.
var ErrNilDB = errors.New("knowledge/store: nil database")

const documentColumns = `id, knowledge_base_id, parent_id, file_id, file_type, user_id,
	workspace_id, visibility, title, filename, metadata,
	is_deleted, deleted_at, created_at, updated_at`

// ordinaryAccessPredicate mirrors DocumentModel.readScope() for the ordinary
// document access scope:
//   - documentMatchesAccessScope(documents.metadata, ordinary): documents
//     whose metadata carries an agentShare provenance key are excluded.
//   - notAgentShareFileReference(documents.fileId): documents backed by a file
//     whose metadata carries an agentShare provenance key are excluded.
const ordinaryAccessPredicate = `NOT COALESCE(metadata ? 'agentShare', false)
	AND NOT EXISTS (
		SELECT 1
		FROM files
		WHERE files.id = documents.file_id
			AND COALESCE(files.metadata ? 'agentShare', false)
	)`

type scopeKind int

const (
	scopePersonal scopeKind = iota
	scopeWorkspace
	scopeWorkspacePublic
)

// readScope is the immutable ownership/visibility predicate derived from
// DocumentStoreOptions. It mirrors buildWorkspaceWhere /
// buildScopeWhere in packages/database/src/utils/workspace.ts.
type readScope struct {
	kind        scopeKind
	userID      string
	workspaceID string
}

func newReadScope(opts DocumentStoreOptions) readScope {
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	if workspaceID == "" {
		return readScope{kind: scopePersonal, userID: opts.UserID}
	}
	if opts.CallerAgentVisibility == CallerAgentVisibilityPublic {
		return readScope{kind: scopeWorkspacePublic, workspaceID: workspaceID}
	}
	return readScope{kind: scopeWorkspace, userID: opts.UserID, workspaceID: workspaceID}
}

// predicate renders the scope SQL using the given starting placeholder index.
// Only fixed fragments and integer placeholder numbers are formatted; caller
// values are always passed as bind parameters.
func (r readScope) predicate(start int) (string, []any) {
	switch r.kind {
	case scopePersonal:
		return fmt.Sprintf("user_id = $%d AND workspace_id IS NULL", start), []any{r.userID}
	case scopeWorkspacePublic:
		return fmt.Sprintf(
			"workspace_id = $%d AND (visibility IS NULL OR visibility = 'public')",
			start,
		), []any{r.workspaceID}
	default:
		return fmt.Sprintf(
			"workspace_id = $%d AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $%d))",
			start, start+1,
		), []any{r.workspaceID, r.userID}
	}
}

// DocumentStore reads documents for one caller and scope.
//
// A DocumentStore is immutable after construction and safe for concurrent use.
// Construct one per request so caller and workspace options never leak across
// requests.
type DocumentStore struct {
	db             *sql.DB
	scope          readScope
	includeTrashed bool
}

// NewDocumentStore creates a per-request document read store. A nil db is
// accepted so callers can build a store unconditionally; all queries then
// return ErrNilDB.
func NewDocumentStore(db *sql.DB, opts DocumentStoreOptions) *DocumentStore {
	return &DocumentStore{
		db:             db,
		scope:          newReadScope(opts),
		includeTrashed: opts.IncludeTrashed,
	}
}

// FindByID returns the document in the caller's read scope, or nil when the
// row does not exist, is outside scope, is private to another workspace
// member, carries agent-share provenance, or is soft-deleted (unless the
// store was built with IncludeTrashed).
func (s *DocumentStore) FindByID(ctx context.Context, id string) (*DocumentRecord, error) {
	if s == nil {
		return nil, ErrNilDB
	}
	return s.findByID(ctx, id, s.includeTrashed)
}

// FindByIDWithTrashed is FindByID without the is_deleted IS NOT TRUE filter.
// Ownership, visibility and agent-share provenance still apply, so a trashed
// row outside the caller's scope is still not visible.
func (s *DocumentStore) FindByIDWithTrashed(ctx context.Context, id string) (*DocumentRecord, error) {
	if s == nil {
		return nil, ErrNilDB
	}
	return s.findByID(ctx, id, true)
}

func (s *DocumentStore) findByID(ctx context.Context, id string, includeTrashed bool) (*DocumentRecord, error) {
	if s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.predicate(2)
	trashPlaceholder := len(scopeArgs) + 2
	query := fmt.Sprintf(
		`SELECT %s
		 FROM documents
		 WHERE id = $1
			AND (%s)
			AND ($%d::boolean OR is_deleted IS NOT TRUE)
			AND %s
		 LIMIT 1`,
		documentColumns, scopeSQL, trashPlaceholder, ordinaryAccessPredicate,
	)
	args := make([]any, 0, len(scopeArgs)+2)
	args = append(args, id)
	args = append(args, scopeArgs...)
	args = append(args, includeTrashed)

	rec, err := scanDocument(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find document by id: %w", err)
	}
	return rec, nil
}

// FindByIDs returns the visible documents for ids.
//
// An empty input returns an empty slice without querying the database. The
// result preserves the input order and contains each matching row once, even
// when an id is repeated. Ids that do not exist or are outside the caller's
// read scope are omitted. This differs from the baseline findByIds, which
// leaves row order to PostgreSQL; callers needing deterministic order get the
// input order here.
func (s *DocumentStore) FindByIDs(ctx context.Context, ids []string) ([]*DocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if len(ids) == 0 {
		return []*DocumentRecord{}, nil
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
	args = append(args, scopeArgs...)
	trashPlaceholder := next + len(scopeArgs)
	args = append(args, s.includeTrashed)

	query := fmt.Sprintf(
		`SELECT %s
		 FROM documents
		 WHERE id IN (%s)
			AND (%s)
			AND ($%d::boolean OR is_deleted IS NOT TRUE)
			AND %s`,
		documentColumns, strings.Join(placeholders, ", "), scopeSQL,
		trashPlaceholder, ordinaryAccessPredicate,
	)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find documents by ids: %w", err)
	}
	defer func() { _ = rows.Close() }()

	found := make(map[string]*DocumentRecord, len(unique))
	for rows.Next() {
		rec, scanErr := scanDocument(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: scan document row: %w", scanErr)
		}
		if rec != nil {
			found[rec.ID] = rec
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate document rows: %w", err)
	}

	result := make([]*DocumentRecord, 0, len(found))
	for _, id := range unique {
		if rec, ok := found[id]; ok {
			result = append(result, rec)
		}
	}
	return result, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDocument(row rowScanner) (*DocumentRecord, error) {
	var (
		rec             DocumentRecord
		knowledgeBaseID sql.NullString
		parentID        sql.NullString
		fileID          sql.NullString
		workspaceID     sql.NullString
		visibility      sql.NullString
		title           sql.NullString
		filename        sql.NullString
		metadataRaw     []byte
		isDeleted       sql.NullBool
		deletedAt       sql.NullTime
	)
	err := row.Scan(
		&rec.ID,
		&knowledgeBaseID,
		&parentID,
		&fileID,
		&rec.FileType,
		&rec.UserID,
		&workspaceID,
		&visibility,
		&title,
		&filename,
		&metadataRaw,
		&isDeleted,
		&deletedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	rec.KnowledgeBaseID = knowledgeBaseID.String
	rec.ParentID = parentID.String
	rec.FileID = fileID.String
	rec.WorkspaceID = workspaceID.String
	rec.Visibility = visibility.String
	rec.Title = title.String
	rec.Filename = filename.String
	rec.SoftDeleted = isDeleted.Valid && isDeleted.Bool
	if deletedAt.Valid {
		value := deletedAt.Time
		rec.DeletedAt = &value
	}
	rec.Metadata = decodeMetadata(metadataRaw)
	return &rec, nil
}

func decodeMetadata(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}
	object, _ := value.(map[string]any)
	return object
}
