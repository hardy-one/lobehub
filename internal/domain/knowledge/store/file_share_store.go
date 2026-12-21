package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// FileShareStoreOptions configures a per-request FileShareStore.
type FileShareStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
	// ShareTTL optionally expires file share links after the duration since
	// created_at. Zero/negative disables expiry.
	ShareTTL time.Duration
}

// FileShareRecord mirrors one public.file_shares row for its owner.
type FileShareRecord struct {
	ID            string
	FileID        string
	UserID        string
	WorkspaceID   *string
	PageViewCount int64
	Config        map[string]any
	Metadata      map[string]any
	Visibility    string
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ExpiresAt     *time.Time
	Expired       bool
}

// FileShareCreateResult is returned by CreateShare.
type FileShareCreateResult struct {
	Share   *FileShareRecord
	Created bool
}

// FileShareUpdate is the patch accepted by UpdateShare.
type FileShareUpdate struct {
	Visibility *string
	Config     Optional[map[string]any]
	Metadata   Optional[map[string]any]
}

// SharedFileRecord is the public projection of a shared file. It deliberately
// omits the share token, owner id, stored object URL, config and metadata.
type SharedFileRecord struct {
	FileID           string
	Name             string
	FileType         string
	Size             int
	Visibility       string
	IsOwner          bool
	OwnerAvatar      *string
	OwnerDisplayName *string
	PageViewCount    int64
	ExpiresAt        *time.Time
}

// FileShareStore manages public.file_shares for one caller scope. It is
// immutable after construction and safe for concurrent use.
type FileShareStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	scope       readScope
	now         func() time.Time
	ttl         time.Duration
}

// NewFileShareStore creates a per-request file share store.
func NewFileShareStore(db *sql.DB, opts FileShareStoreOptions) *FileShareStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	return &FileShareStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: workspaceID,
		scope:       makeReadScope(opts.UserID, opts.WorkspaceID, CallerAgentVisibilityPrivate),
		now:         now,
		ttl:         opts.ShareTTL,
	}
}

func (s *FileShareStore) validateOwner() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" {
		return ErrInvalidInput
	}
	return nil
}

func (s *FileShareStore) requireDB() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func (s *FileShareStore) ownershipPredicate(start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("user_id = $%d AND workspace_id IS NULL", start), []any{s.userID}
	}
	return fmt.Sprintf("workspace_id = $%d", start), []any{s.workspaceID}
}

func (s *FileShareStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

func (s *FileShareStore) fileVisiblePredicate(start int) (string, []any) {
	scopeSQL, scopeArgs := s.scope.predicate(start + 1)
	predicate := fmt.Sprintf(`id = $%d AND (%s)
		AND is_deleted IS NOT TRUE
		AND NOT COALESCE(metadata ? 'agentShare', false)`, start, scopeSQL)
	return predicate, scopeArgs
}

const fileShareColumns = `id, file_id, user_id, workspace_id, page_view_count,
	config, metadata, visibility, accessed_at, created_at, updated_at`

func scanFileShare(row rowScanner) (*FileShareRecord, error) {
	var (
		rec         FileShareRecord
		workspaceID sql.NullString
		configRaw   []byte
		metadataRaw []byte
	)
	err := row.Scan(
		&rec.ID, &rec.FileID, &rec.UserID, &workspaceID, &rec.PageViewCount,
		&configRaw, &metadataRaw, &rec.Visibility,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableStringPtr(workspaceID)
	rec.Config = decodeMetadata(configRaw)
	rec.Metadata = decodeMetadata(metadataRaw)
	return &rec, nil
}

func (s *FileShareStore) decorate(rec *FileShareRecord, now time.Time) *FileShareRecord {
	if rec == nil {
		return nil
	}
	rec.ExpiresAt = core.DocumentShareExpiresAt(rec.CreatedAt, s.ttl)
	rec.Expired = core.IsShareExpired(now, rec.CreatedAt, s.ttl)
	return rec
}

// generateFileShareToken mirrors generateShareToken in
// packages/database/src/utils/idGenerator.ts: base64url(16 random bytes)
// without padding, 22 characters.
func generateFileShareToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// CreateShare creates or returns the existing share for a visible file. New
// share rows keep the file creator as share user_id (schema semantics), even
// when a workspace member created it.
func (s *FileShareStore) CreateShare(
	ctx context.Context,
	fileID string,
	visibility string,
	config map[string]any,
	metadata map[string]any,
) (*FileShareCreateResult, error) {
	const op = "create file share"
	if err := s.validateOwner(); err != nil {
		return nil, err
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, invalidInputError(op, "file id is required")
	}
	visibility, err := validateShareVisibilityValue(visibility, core.ShareVisibilityPrivate)
	if err != nil {
		return nil, err
	}
	configArg, err := encodeJSONArg("config", config)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	metadataArg, err := encodeJSONArg("metadata", metadata)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	filePred, fileArgs := s.fileVisiblePredicate(1)
	args := append([]any{fileID}, fileArgs...)
	var fileOwner string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT user_id FROM files WHERE %s LIMIT 1 FOR UPDATE`, filePred), args...).Scan(&fileOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFileNotFound
	}
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	token, err := generateFileShareToken()
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	now := s.now()
	inserted, err := scanFileShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO file_shares (
			id, file_id, user_id, workspace_id, page_view_count, config, metadata,
			visibility, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, 0, $5::jsonb, $6::jsonb, $7, $8, $8, $8)
		ON CONFLICT (file_id) DO NOTHING
		RETURNING %s`, fileShareColumns),
		token, fileID, fileOwner, s.workspaceArg(), configArg, metadataArg, visibility, now))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if inserted != nil {
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return &FileShareCreateResult{Share: s.decorate(inserted, now), Created: true}, nil
	}
	ownerPred, ownerArgs := s.ownershipPredicate(2)
	existing, err := scanFileShare(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM file_shares
		WHERE file_id = $1 AND %s LIMIT 1`, fileShareColumns, ownerPred),
		append([]any{fileID}, ownerArgs...)...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if existing == nil {
		return nil, ErrFileShareConflict
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &FileShareCreateResult{Share: s.decorate(existing, now), Created: false}, nil
}

// GetByFileID returns the share row visible in caller ownership scope, or nil.
func (s *FileShareStore) GetByFileID(
	ctx context.Context,
	fileID string,
) (*FileShareRecord, error) {
	const op = "get file share"
	if err := s.validateOwner(); err != nil {
		return nil, err
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, nil
	}
	ownerPred, ownerArgs := s.ownershipPredicate(2)
	args := append([]any{fileID}, ownerArgs...)
	rec, err := scanFileShare(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM file_shares
		WHERE file_id = $1 AND %s LIMIT 1`, fileShareColumns, ownerPred), args...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if rec == nil {
		return nil, nil
	}
	return s.decorate(rec, s.now()), nil
}

// UpdateShare patches visibility, config and/or metadata of an existing share
// in caller ownership scope. It returns nil when no share matches.
func (s *FileShareStore) UpdateShare(
	ctx context.Context,
	fileID string,
	patch FileShareUpdate,
) (*FileShareRecord, error) {
	const op = "update file share"
	if err := s.validateOwner(); err != nil {
		return nil, err
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, invalidInputError(op, "file id is required")
	}
	if patch.Visibility == nil && !patch.Config.Set && !patch.Metadata.Set {
		return nil, invalidInputError(op, "at least one field is required")
	}
	setParts := make([]string, 0, 4)
	args := make([]any, 0, 6)
	if patch.Visibility != nil {
		value, err := validateShareVisibilityValue(*patch.Visibility, "")
		if err != nil {
			return nil, err
		}
		args = append(args, value)
		setParts = append(setParts, fmt.Sprintf("visibility = $%d", len(args)))
	}
	if patch.Config.Set {
		configArg, err := encodeJSONArg("config", patch.Config.Value)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		args = append(args, configArg)
		setParts = append(setParts, fmt.Sprintf("config = $%d::jsonb", len(args)))
	}
	if patch.Metadata.Set {
		metadataArg, err := encodeJSONArg("metadata", patch.Metadata.Value)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		args = append(args, metadataArg)
		setParts = append(setParts, fmt.Sprintf("metadata = $%d::jsonb", len(args)))
	}
	now := s.now()
	args = append(args, now)
	setParts = append(setParts, fmt.Sprintf("updated_at = $%d", len(args)))
	filePos := len(args) + 1
	ownerPred, ownerArgs := s.ownershipPredicate(filePos + 1)
	args = append(args, fileID)
	args = append(args, ownerArgs...)
	rec, err := scanFileShare(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE file_shares SET %s
		WHERE file_id = $%d AND %s
		RETURNING %s`, strings.Join(setParts, ", "), filePos, ownerPred, fileShareColumns), args...))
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
func (s *FileShareStore) DeleteShare(ctx context.Context, fileID string) (int64, error) {
	const op = "delete file share"
	if err := s.validateOwner(); err != nil {
		return 0, err
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return 0, invalidInputError(op, "file id is required")
	}
	ownerPred, ownerArgs := s.ownershipPredicate(2)
	args := append([]any{fileID}, ownerArgs...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM file_shares WHERE file_id = $1 AND %s`, ownerPred), args...)
	if err != nil {
		return 0, mapWriteError(op, ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapWriteError(op, ctx, err)
	}
	return deleted, nil
}

// GetSharedFile resolves a public shared file by share token. The share owner
// can view a non-expired private share; all other callers require a live,
// non-expired link share. A successful non-owner view increments
// page_view_count.
func (s *FileShareStore) GetSharedFile(
	ctx context.Context,
	shareID string,
	accessUserID string,
) (*SharedFileRecord, error) {
	const op = "get shared file"
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	shareID = strings.TrimSpace(shareID)
	if shareID == "" {
		return nil, invalidInputError(op, "share id is required")
	}
	var (
		rec              SharedFileRecord
		ownerID          string
		visibility       string
		createdAt        time.Time
		ownerAvatar      sql.NullString
		ownerDisplayName sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT s.file_id, s.user_id, s.page_view_count, s.visibility, s.created_at,
		       f.name, f.file_type, f.size, u.avatar, u.full_name
		FROM file_shares s
		INNER JOIN files f
		  ON f.id = s.file_id
		 AND f.is_deleted IS NOT TRUE
		 AND NOT COALESCE(f.metadata ? 'agentShare', false)
		LEFT JOIN users u ON u.id = s.user_id
		WHERE s.id = $1
		LIMIT 1`, shareID).Scan(
		&rec.FileID, &ownerID, &rec.PageViewCount, &visibility, &createdAt,
		&rec.Name, &rec.FileType, &rec.Size, &ownerAvatar, &ownerDisplayName,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFileShareNotFound
	}
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	rec.OwnerAvatar = nullableStringPtr(ownerAvatar)
	rec.OwnerDisplayName = nullableStringPtr(ownerDisplayName)
	rec.Visibility = visibility
	rec.IsOwner = accessUserID != "" && accessUserID == ownerID
	now := s.now()
	rec.ExpiresAt = core.DocumentShareExpiresAt(createdAt, s.ttl)
	expired := core.IsShareExpired(now, createdAt, s.ttl)
	if !rec.IsOwner && visibility != core.ShareVisibilityLink {
		return nil, ErrFileShareForbidden
	}
	if expired {
		return nil, ErrShareExpired
	}
	if !rec.IsOwner {
		var updatedCount int64
		if err := s.db.QueryRowContext(ctx, `
			UPDATE file_shares SET page_view_count = page_view_count + 1
			WHERE id = $1
			RETURNING page_view_count`, shareID).Scan(&updatedCount); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		rec.PageViewCount = updatedCount
	}
	return &rec, nil
}
