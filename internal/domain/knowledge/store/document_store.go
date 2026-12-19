package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNilDB is returned when a DocumentStore is built without a database
// handle.
var ErrNilDB = errors.New("knowledge/store: nil database")

const documentColumns = `id, knowledge_base_id, parent_id, file_id, file_type, user_id,
	workspace_id, visibility, title, filename, metadata,
	is_deleted, deleted_at, created_at, updated_at`

// documentSummaryColumns is every documents column except the three body
// columns (content, editor_data, pages), mirroring documentSummaryColumns in
// packages/database/src/models/document.ts:54-58.
const documentSummaryColumns = `id, knowledge_base_id, parent_id, file_id, file_type, user_id,
	workspace_id, visibility, title, filename, description, slug, source, source_type,
	client_id, created_by_agent_id, metadata, total_char_count, total_line_count,
	is_deleted, deleted_at, accessed_at, created_at, updated_at`

// documentFullColumns adds the three body columns for reads that mirror
// select().from(documents) in the baseline.
const documentFullColumns = documentSummaryColumns + `, content, editor_data, pages`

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
	return makeReadScope(opts.UserID, opts.WorkspaceID, opts.CallerAgentVisibility)
}

func makeReadScope(
	userID string,
	workspaceID *string,
	callerAgentVisibility CallerAgentVisibility,
) readScope {
	normalizedWorkspaceID := ""
	if workspaceID != nil {
		normalizedWorkspaceID = strings.TrimSpace(*workspaceID)
	}
	if normalizedWorkspaceID == "" {
		return readScope{kind: scopePersonal, userID: userID}
	}
	if callerAgentVisibility == CallerAgentVisibilityPublic {
		return readScope{
			kind:        scopeWorkspacePublic,
			userID:      userID,
			workspaceID: normalizedWorkspaceID,
		}
	}
	return readScope{
		kind:        scopeWorkspace,
		userID:      userID,
		workspaceID: normalizedWorkspaceID,
	}
}

// predicate renders the scope SQL using the given starting placeholder index.
// Only fixed fragments and integer placeholder numbers are formatted; caller
// values are always passed as bind parameters.
func (r readScope) predicate(start int) (string, []any) {
	return r.buildPredicate(start, "user_id", "workspace_id", "visibility")
}

// buildPredicate renders the scope SQL against the supplied column names.
// Only fixed fragments, fixed column identifiers supplied by the package and
// integer placeholder numbers are formatted; caller values are always passed
// as bind parameters.
//
// An empty visibilityCol is used for tables without a visibility column (such
// as knowledge_base_files). In that case team mode matches workspace_id alone,
// while personal mode still requires workspace_id IS NULL and user_id.
func (r readScope) buildPredicate(
	start int,
	userCol string,
	workspaceCol string,
	visibilityCol string,
) (string, []any) {
	switch r.kind {
	case scopePersonal:
		return fmt.Sprintf("%s = $%d AND %s IS NULL", userCol, start, workspaceCol), []any{r.userID}
	case scopeWorkspacePublic:
		if visibilityCol == "" {
			return fmt.Sprintf("%s = $%d", workspaceCol, start), []any{r.workspaceID}
		}
		return fmt.Sprintf(
			"%s = $%d AND (%s IS NULL OR %s = 'public')",
			workspaceCol, start, visibilityCol, visibilityCol,
		), []any{r.workspaceID}
	default:
		if visibilityCol == "" {
			return fmt.Sprintf("%s = $%d", workspaceCol, start), []any{r.workspaceID}
		}
		return fmt.Sprintf(
			"%s = $%d AND (%s IS NULL OR %s = 'public' OR (%s IN ('private', 'owner') AND %s = $%d))",
			workspaceCol, start, visibilityCol, visibilityCol, visibilityCol, userCol, start+1,
		), []any{r.workspaceID, r.userID}
	}
}

// withCallerAgentVisibility returns a copy of r using the given per-call
// callerAgentVisibility override. Personal scopes ignore the value, matching
// buildScopeWhere. Any value other than "public" selects the standard filter.
func (r readScope) withCallerAgentVisibility(callerAgentVisibility CallerAgentVisibility) readScope {
	if r.kind == scopePersonal {
		return r
	}
	if callerAgentVisibility == CallerAgentVisibilityPublic {
		return readScope{
			kind:        scopeWorkspacePublic,
			userID:      r.userID,
			workspaceID: r.workspaceID,
		}
	}
	return readScope{
		kind:        scopeWorkspace,
		userID:      r.userID,
		workspaceID: r.workspaceID,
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

// FindByIDFull returns the complete document row (including content,
// editor_data and pages) in the caller's read scope, applying the same
// visibility, soft-delete and agent-share provenance gates as FindByID. It
// returns (nil, nil) when no visible row exists, leaving FindByID's summary
// projection contract unchanged for existing callers.
func (s *DocumentStore) FindByIDFull(ctx context.Context, id string) (*DocumentRecord, error) {
	if s == nil {
		return nil, ErrNilDB
	}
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
		documentFullColumns, scopeSQL, trashPlaceholder, ordinaryAccessPredicate,
	)
	args := make([]any, 0, len(scopeArgs)+2)
	args = append(args, id)
	args = append(args, scopeArgs...)
	args = append(args, s.includeTrashed)

	rec, err := scanDocumentFull(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find document by id full: %w", err)
	}
	return rec, nil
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

// readScopePredicate mirrors DocumentModel.readScope() for the ordinary
// document access scope: ownership/visibility (including is_deleted IS NOT
// TRUE because documents is a trash-aware table), ordinary document
// provenance, and ordinary file-reference provenance.
func (s *DocumentStore) readScopePredicate(start int) (string, []any) {
	scopeSQL, scopeArgs := s.scope.predicate(start)
	return fmt.Sprintf("(%s) AND is_deleted IS NOT TRUE AND %s", scopeSQL, ordinaryAccessPredicate), scopeArgs
}

// ownershipPredicate mirrors DocumentModel.ownership(): workspace/visibility
// scope plus is_deleted IS NOT TRUE, without agentShare provenance.
func (s *DocumentStore) ownershipPredicate(start int) (string, []any) {
	scopeSQL, scopeArgs := s.scope.predicate(start)
	return fmt.Sprintf("(%s) AND is_deleted IS NOT TRUE", scopeSQL), scopeArgs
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

// documentSummaryAux holds the nullable scan targets shared by the summary and
// full projections. Its field order must match documentSummaryColumns.
type documentSummaryAux struct {
	knowledgeBaseID  sql.NullString
	parentID         sql.NullString
	fileID           sql.NullString
	workspaceID      sql.NullString
	visibility       sql.NullString
	title            sql.NullString
	filename         sql.NullString
	description      sql.NullString
	slug             sql.NullString
	source           sql.NullString
	sourceType       sql.NullString
	clientID         sql.NullString
	createdByAgentID sql.NullString
	metadataRaw      []byte
	isDeleted        sql.NullBool
	deletedAt        sql.NullTime
	accessedAt       time.Time
}

func (a *documentSummaryAux) destinations(rec *DocumentRecord) []any {
	return []any{
		&rec.ID,
		&a.knowledgeBaseID,
		&a.parentID,
		&a.fileID,
		&rec.FileType,
		&rec.UserID,
		&a.workspaceID,
		&a.visibility,
		&a.title,
		&a.filename,
		&a.description,
		&a.slug,
		&a.source,
		&a.sourceType,
		&a.clientID,
		&a.createdByAgentID,
		&a.metadataRaw,
		&rec.TotalCharCount,
		&rec.TotalLineCount,
		&a.isDeleted,
		&a.deletedAt,
		&a.accessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	}
}

func (a *documentSummaryAux) apply(rec *DocumentRecord) {
	rec.KnowledgeBaseID = a.knowledgeBaseID.String
	rec.ParentID = a.parentID.String
	rec.FileID = a.fileID.String
	rec.WorkspaceID = a.workspaceID.String
	rec.Visibility = a.visibility.String
	rec.Title = a.title.String
	rec.Filename = a.filename.String
	rec.Description = a.description.String
	rec.Slug = a.slug.String
	rec.Source = a.source.String
	rec.SourceType = a.sourceType.String
	rec.ClientID = a.clientID.String
	rec.CreatedByAgentID = a.createdByAgentID.String
	rec.Metadata = decodeMetadata(a.metadataRaw)
	rec.SoftDeleted = a.isDeleted.Valid && a.isDeleted.Bool
	if a.deletedAt.Valid {
		value := a.deletedAt.Time
		rec.DeletedAt = &value
	}
	rec.AccessedAt = a.accessedAt
}

func scanDocumentSummary(row rowScanner) (*DocumentRecord, error) {
	var (
		rec DocumentRecord
		aux documentSummaryAux
	)
	if err := row.Scan(aux.destinations(&rec)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	aux.apply(&rec)
	return &rec, nil
}

func scanDocumentFull(row rowScanner) (*DocumentRecord, error) {
	var (
		rec           DocumentRecord
		aux           documentSummaryAux
		content       sql.NullString
		editorDataRaw []byte
		pagesRaw      []byte
	)
	destinations := append(aux.destinations(&rec), &content, &editorDataRaw, &pagesRaw)
	if err := row.Scan(destinations...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	aux.apply(&rec)
	if content.Valid {
		value := content.String
		rec.Content = &value
	}
	rec.EditorData = decodeJSONValue(editorDataRaw)
	rec.Pages = decodeJSONValue(pagesRaw)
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

func decodeJSONValue(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}
	return value
}
