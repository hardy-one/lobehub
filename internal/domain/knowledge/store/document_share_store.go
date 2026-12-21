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

// DocumentShareStoreOptions configures a per-request DocumentShareStore.
type DocumentShareStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
	// ShareTTL optionally expires document share links after the duration
	// since created_at. Zero/negative disables expiry.
	ShareTTL time.Duration
}

// DocumentShareRecord mirrors one public.document_shares row.
type DocumentShareRecord struct {
	ID            string
	DocumentID    string
	UserID        string
	Visibility    string
	Permission    string
	PageViewCount int64
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	WorkspaceID   *string
	ExpiresAt     *time.Time
	Expired       bool
}

// DocumentShareCreateResult is returned by CreateShare.
type DocumentShareCreateResult struct {
	Share   *DocumentShareRecord
	Created bool
}

// DocumentShareUpdate is the patch accepted by UpdateShare.
type DocumentShareUpdate struct {
	Visibility *string
	Permission *string
}

// DocumentShareAccessRecord is the public projection of a shared document
// joined with its owner profile and optional share row. It deliberately omits
// the share row id, workspace id and share owner id.
type DocumentShareAccessRecord struct {
	DocumentID       string
	DocumentUserID   string
	Title            *string
	Description      *string
	Content          *string
	EditorData       any
	Pages            any
	Metadata         map[string]any
	FileType         string
	UpdatedAt        time.Time
	OwnerAvatar      *string
	OwnerDisplayName *string
	IsOwner          bool
	Visibility       string
	Permission       string
	PageViewCount    int64
	ExpiresAt        *time.Time
	Expired          bool
}

// DocumentShareStore manages public.document_shares for one caller scope.
// It is immutable after construction and safe for concurrent use.
type DocumentShareStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	scope       readScope
	now         func() time.Time
	ttl         time.Duration
}

// NewDocumentShareStore creates a per-request document share store.
func NewDocumentShareStore(db *sql.DB, opts DocumentShareStoreOptions) *DocumentShareStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	return &DocumentShareStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: workspaceID,
		scope:       makeReadScope(opts.UserID, opts.WorkspaceID, CallerAgentVisibilityPrivate),
		now:         now,
		ttl:         opts.ShareTTL,
	}
}

func (s *DocumentShareStore) validateOwner() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" {
		return ErrInvalidInput
	}
	return nil
}

func (s *DocumentShareStore) requireDB() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

// ownershipPredicate mirrors DocumentShareModel.ownership via
// buildWorkspaceWhere: personal scope matches user_id + NULL workspace;
// workspace scope matches workspace_id for every workspace member.
func (s *DocumentShareStore) ownershipPredicate(start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("user_id = $%d AND workspace_id IS NULL", start), []any{s.userID}
	}
	return fmt.Sprintf("workspace_id = $%d", start), []any{s.workspaceID}
}

func (s *DocumentShareStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

func (s *DocumentShareStore) documentVisiblePredicate(start int) (string, []any) {
	scopeSQL, scopeArgs := s.scope.predicate(start + 1)
	predicate := fmt.Sprintf(`id = $%d AND (%s)
		AND is_deleted IS NOT TRUE
		AND NOT COALESCE(metadata ? 'agentShare', false)
		AND NOT EXISTS (
			SELECT 1 FROM files
			WHERE files.id = documents.file_id
			  AND COALESCE(files.metadata ? 'agentShare', false)
		)`, start, scopeSQL)
	return predicate, scopeArgs
}

const documentShareColumns = `id::text, document_id, user_id, visibility, permission,
	page_view_count, accessed_at, created_at, updated_at, workspace_id`

func scanDocumentShare(row rowScanner) (*DocumentShareRecord, error) {
	var (
		rec         DocumentShareRecord
		workspaceID sql.NullString
	)
	err := row.Scan(
		&rec.ID, &rec.DocumentID, &rec.UserID, &rec.Visibility, &rec.Permission,
		&rec.PageViewCount, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
		&workspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableStringPtr(workspaceID)
	return &rec, nil
}

func (s *DocumentShareStore) decorate(rec *DocumentShareRecord, now time.Time) *DocumentShareRecord {
	if rec == nil {
		return nil
	}
	rec.ExpiresAt = core.DocumentShareExpiresAt(rec.CreatedAt, s.ttl)
	rec.Expired = core.IsShareExpired(now, rec.CreatedAt, s.ttl)
	return rec
}

func validateShareVisibilityValue(value string, fallback string) (string, error) {
	if value == "" {
		value = fallback
	}
	if !core.IsValidShareVisibility(value) {
		return "", fmt.Errorf("%w: visibility must be private or link", ErrInvalidInput)
	}
	return value, nil
}

func validateDocumentSharePermissionValue(value string, fallback string) (string, error) {
	if value == "" {
		value = fallback
	}
	if !core.IsValidDocumentSharePermission(value) {
		return "", fmt.Errorf("%w: permission must be read, comment or edit", ErrInvalidInput)
	}
	return value, nil
}

// CreateShare creates or returns the existing share for a visible document.
func (s *DocumentShareStore) CreateShare(
	ctx context.Context,
	documentID string,
	visibility string,
	permission string,
) (*DocumentShareCreateResult, error) {
	const op = "create document share"
	if err := s.validateOwner(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, invalidInputError(op, "document id is required")
	}
	visibility, err := validateShareVisibilityValue(visibility, core.ShareVisibilityPrivate)
	if err != nil {
		return nil, err
	}
	permission, err = validateDocumentSharePermissionValue(permission, core.DocumentSharePermissionRead)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	docPred, docArgs := s.documentVisiblePredicate(1)
	args := append([]any{documentID}, docArgs...)
	var docFound int
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM documents WHERE %s LIMIT 1 FOR UPDATE`, docPred), args...).Scan(&docFound)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	now := s.now()
	inserted, err := scanDocumentShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO document_shares (
			document_id, user_id, visibility, permission, page_view_count,
			accessed_at, created_at, updated_at, workspace_id
		) VALUES ($1, $2, $3, $4, 0, $5, $5, $5, $6)
		ON CONFLICT (document_id) DO NOTHING
		RETURNING %s`, documentShareColumns),
		documentID, s.userID, visibility, permission, now, s.workspaceArg()))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if inserted != nil {
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return &DocumentShareCreateResult{Share: s.decorate(inserted, now), Created: true}, nil
	}
	ownerPred, ownerArgs := s.ownershipPredicate(2)
	existing, err := scanDocumentShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM document_shares
		WHERE document_id = $1 AND %s LIMIT 1`, documentShareColumns, ownerPred),
		append([]any{documentID}, ownerArgs...)...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if existing == nil {
		return nil, ErrDocumentShareConflict
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &DocumentShareCreateResult{Share: s.decorate(existing, now), Created: false}, nil
}

// GetByDocumentID returns the share row visible in caller ownership scope, or
// nil when none exists (including when the document is trashed).
func (s *DocumentShareStore) GetByDocumentID(
	ctx context.Context,
	documentID string,
) (*DocumentShareRecord, error) {
	const op = "get document share"
	if err := s.validateOwner(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, nil
	}
	ownerPred, ownerArgs := s.ownershipPredicate(2)
	args := append([]any{documentID}, ownerArgs...)
	rec, err := scanDocumentShare(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM document_shares
		WHERE document_id = $1 AND %s
		  AND EXISTS (
			SELECT 1 FROM documents d
			WHERE d.id = document_shares.document_id AND d.is_deleted IS NOT TRUE
		  )
		LIMIT 1`, documentShareColumns, ownerPred), args...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if rec == nil {
		return nil, nil
	}
	return s.decorate(rec, s.now()), nil
}

// UpdateShare patches visibility and/or permission of an existing share in
// caller ownership scope. It returns nil when no share matches.
func (s *DocumentShareStore) UpdateShare(
	ctx context.Context,
	documentID string,
	patch DocumentShareUpdate,
) (*DocumentShareRecord, error) {
	const op = "update document share"
	if err := s.validateOwner(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, invalidInputError(op, "document id is required")
	}
	if patch.Visibility == nil && patch.Permission == nil {
		return nil, invalidInputError(op, "at least one field is required")
	}
	setParts := make([]string, 0, 3)
	args := make([]any, 0, 5)
	if patch.Visibility != nil {
		value, err := validateShareVisibilityValue(*patch.Visibility, "")
		if err != nil {
			return nil, err
		}
		args = append(args, value)
		setParts = append(setParts, fmt.Sprintf("visibility = $%d", len(args)))
	}
	if patch.Permission != nil {
		value, err := validateDocumentSharePermissionValue(*patch.Permission, "")
		if err != nil {
			return nil, err
		}
		args = append(args, value)
		setParts = append(setParts, fmt.Sprintf("permission = $%d", len(args)))
	}
	now := s.now()
	args = append(args, now)
	setParts = append(setParts, fmt.Sprintf("updated_at = $%d", len(args)))
	docPos := len(args) + 1
	ownerPred, ownerArgs := s.ownershipPredicate(docPos + 1)
	args = append(args, documentID)
	args = append(args, ownerArgs...)
	rec, err := scanDocumentShare(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE document_shares SET %s
		WHERE document_id = $%d AND %s
		  AND EXISTS (
			SELECT 1 FROM documents d
			WHERE d.id = document_shares.document_id AND d.is_deleted IS NOT TRUE
		  )
		RETURNING %s`, strings.Join(setParts, ", "), docPos, ownerPred, documentShareColumns), args...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if rec == nil {
		return nil, nil
	}
	return s.decorate(rec, now), nil
}

// DeleteShare removes the share row in caller ownership scope and returns the
// affected row count.
func (s *DocumentShareStore) DeleteShare(ctx context.Context, documentID string) (int64, error) {
	const op = "delete document share"
	if err := s.validateOwner(); err != nil {
		return 0, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return 0, invalidInputError(op, "document id is required")
	}
	ownerPred, ownerArgs := s.ownershipPredicate(2)
	args := append([]any{documentID}, ownerArgs...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM document_shares WHERE document_id = $1 AND %s`, ownerPred), args...)
	if err != nil {
		return 0, mapWriteError(op, ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapWriteError(op, ctx, err)
	}
	return deleted, nil
}

// GetSharedDocument resolves a public shared document by document id. The
// document owner can always view it; non-owners require a live, non-expired
// link share. A successful non-owner view increments page_view_count.
func (s *DocumentShareStore) GetSharedDocument(
	ctx context.Context,
	documentID string,
	accessUserID string,
) (*DocumentShareAccessRecord, error) {
	const op = "get shared document"
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, invalidInputError(op, "document id is required")
	}
	var (
		rec                DocumentShareAccessRecord
		title              sql.NullString
		description        sql.NullString
		content            sql.NullString
		editorRaw          []byte
		pagesRaw           []byte
		metadataRaw        []byte
		ownerAvatar        sql.NullString
		ownerDisplayName   sql.NullString
		shareID            sql.NullString
		shareVisibility    sql.NullString
		sharePermission    sql.NullString
		sharePageViewCount sql.NullInt64
		shareCreatedAt     sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT d.id, d.user_id, d.title, d.description, d.content, d.editor_data,
		       d.pages, d.file_type, d.metadata, d.updated_at,
		       u.avatar, u.full_name,
		       s.id::text, s.visibility, s.permission,
		       s.page_view_count, s.created_at
		FROM documents d
		LEFT JOIN users u ON u.id = d.user_id
		LEFT JOIN document_shares s ON s.document_id = d.id
		WHERE d.id = $1
		  AND d.is_deleted IS NOT TRUE
		  AND NOT COALESCE(d.metadata ? 'agentShare', false)
		  AND NOT EXISTS (
			SELECT 1 FROM files
			WHERE files.id = d.file_id
			  AND COALESCE(files.metadata ? 'agentShare', false)
		  )
		LIMIT 1`, documentID).Scan(
		&rec.DocumentID, &rec.DocumentUserID, &title, &description, &content,
		&editorRaw, &pagesRaw, &rec.FileType, &metadataRaw, &rec.UpdatedAt,
		&ownerAvatar, &ownerDisplayName,
		&shareID, &shareVisibility, &sharePermission,
		&sharePageViewCount, &shareCreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	rec.Title = nullableStringPtr(title)
	rec.Description = nullableStringPtr(description)
	rec.Content = nullableStringPtr(content)
	rec.EditorData = decodeJSONValue(editorRaw)
	rec.Pages = decodeJSONValue(pagesRaw)
	rec.Metadata = decodeMetadata(metadataRaw)
	rec.OwnerAvatar = nullableStringPtr(ownerAvatar)
	rec.OwnerDisplayName = nullableStringPtr(ownerDisplayName)
	rec.IsOwner = accessUserID != "" && rec.DocumentUserID == accessUserID

	hasShare := shareID.Valid
	rec.Visibility = core.ShareVisibilityPrivate
	rec.Permission = core.DocumentSharePermissionRead
	if hasShare {
		if shareVisibility.Valid && shareVisibility.String != "" {
			rec.Visibility = shareVisibility.String
		}
		if sharePermission.Valid && sharePermission.String != "" {
			rec.Permission = sharePermission.String
		}
		if sharePageViewCount.Valid {
			rec.PageViewCount = sharePageViewCount.Int64
		}
	}
	now := s.now()
	if hasShare && shareCreatedAt.Valid {
		rec.ExpiresAt = core.DocumentShareExpiresAt(shareCreatedAt.Time, s.ttl)
		rec.Expired = core.IsShareExpired(now, shareCreatedAt.Time, s.ttl)
	}
	if !rec.IsOwner {
		if !hasShare || rec.Visibility != core.ShareVisibilityLink {
			return nil, ErrDocumentShareForbidden
		}
	}
	if hasShare && rec.Expired {
		return nil, ErrShareExpired
	}
	if !rec.IsOwner && hasShare {
		var updatedCount int64
		if err := s.db.QueryRowContext(ctx, `
			UPDATE document_shares
			SET page_view_count = page_view_count + 1
			WHERE id = $1::uuid
			RETURNING page_view_count`, shareID.String).Scan(&updatedCount); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		rec.PageViewCount = updatedCount
	}
	return &rec, nil
}
