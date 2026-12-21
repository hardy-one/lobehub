package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

const (
	// DefaultFileUploadSessionTTL mirrors FILE_UPLOAD_SESSION_TTL (2 hours).
	DefaultFileUploadSessionTTL = 2 * time.Hour
	// DefaultFileUploadCleanupLease mirrors FILE_UPLOAD_CLEANUP_LEASE (15 minutes).
	DefaultFileUploadCleanupLease = 15 * time.Minute
	// DefaultFileUploadTerminalRetention mirrors FILE_UPLOAD_TERMINAL_RETENTION (7 days).
	DefaultFileUploadTerminalRetention = 7 * 24 * time.Hour
	// MaxFileUploadMultipartParts mirrors the baseline 10,000-part S3 limit.
	MaxFileUploadMultipartParts = 10_000
)

// FileUploadStatus mirrors FileUploadSessionStatus in the frozen baseline.
type FileUploadStatus string

const (
	FileUploadStatusActive   FileUploadStatus = "active"
	FileUploadStatusCleaning FileUploadStatus = "cleaning"
	FileUploadStatusSettled  FileUploadStatus = "settled"
	FileUploadStatusReleased FileUploadStatus = "released"
	FileUploadStatusExpired  FileUploadStatus = "expired"
)

var (
	// ErrUploadNotFound reports that the upload does not exist in the caller's
	// personal/workspace ownership scope.
	ErrUploadNotFound = errors.New("knowledge/store: upload not found")
	// ErrUploadConflict reports a pathname, reservation, or state conflict.
	ErrUploadConflict = errors.New("knowledge/store: upload conflict")
	// ErrUploadExpired reports that the reservation TTL elapsed.
	ErrUploadExpired = errors.New("knowledge/store: upload session expired")
	// ErrUploadInvalidTransition reports a state-machine transition that the
	// schema and baseline lifecycle do not allow.
	ErrUploadInvalidTransition = errors.New("knowledge/store: invalid upload state transition")
)

// FileUploadRecord is the read model for one row of public.file_uploads.
type FileUploadRecord struct {
	ID                string
	UserID            string
	WorkspaceID       string
	Pathname          string
	Size              int
	Status            FileUploadStatus
	MultipartUploadID string
	MultipartPartSize *int
	CompletedAt       *time.Time
	FileID            string
	ExpiresAt         time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// FileUploadStoreOptions configures a per-request file_uploads state store.
type FileUploadStoreOptions struct {
	UserID            string
	WorkspaceID       *string
	Clock             func() time.Time
	SessionTTL        time.Duration
	CleanupLease      time.Duration
	TerminalRetention time.Duration
}

// FileUploadStore implements the file_uploads reservation and settlement state
// machine for one caller/workspace scope.
type FileUploadStore struct {
	db                *sql.DB
	userID            string
	workspaceID       string
	clock             func() time.Time
	sessionTTL        time.Duration
	cleanupLease      time.Duration
	terminalRetention time.Duration
	fileWrites        *FileWriteStore
}

const fileUploadColumns = `id::text, user_id, workspace_id, pathname, size, status,
	multipart_upload_id, multipart_part_size, completed_at, file_id, expires_at,
	created_at, updated_at`

// NewFileUploadStore creates a per-request upload store. A nil db is accepted
// so callers may construct one unconditionally; operations then return ErrNilDB.
func NewFileUploadStore(
	db *sql.DB,
	opts FileUploadStoreOptions,
) *FileUploadStore {
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	sessionTTL := opts.SessionTTL
	if sessionTTL <= 0 {
		sessionTTL = DefaultFileUploadSessionTTL
	}
	cleanupLease := opts.CleanupLease
	if cleanupLease <= 0 {
		cleanupLease = DefaultFileUploadCleanupLease
	}
	terminalRetention := opts.TerminalRetention
	if terminalRetention <= 0 {
		terminalRetention = DefaultFileUploadTerminalRetention
	}
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	workspaceArg := (*string)(nil)
	if workspaceID != "" {
		workspaceArg = &workspaceID
	}
	return &FileUploadStore{
		db:                db,
		userID:            opts.UserID,
		workspaceID:       workspaceID,
		clock:             clock,
		sessionTTL:        sessionTTL,
		cleanupLease:      cleanupLease,
		terminalRetention: terminalRetention,
		fileWrites: NewFileWriteStore(db, FileWriteStoreOptions{
			UserID:      opts.UserID,
			WorkspaceID: workspaceArg,
			Clock:       clock,
		}),
	}
}

func (s *FileUploadStore) validate() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" {
		return ErrInvalidInput
	}
	return nil
}

func (s *FileUploadStore) ownershipPredicate(start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("user_id = $%d AND workspace_id IS NULL", start),
			[]any{s.userID}
	}
	return fmt.Sprintf("user_id = $%d AND workspace_id = $%d", start, start+1),
		[]any{s.userID, s.workspaceID}
}

func (s *FileUploadStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

func (s *FileUploadStore) sameScope(rec *FileUploadRecord) bool {
	return rec != nil && rec.UserID == s.userID && rec.WorkspaceID == s.workspaceID
}

func (s *FileUploadStore) now() time.Time {
	if s == nil || s.clock == nil {
		return time.Now().UTC()
	}
	return s.clock().UTC()
}

func scanFileUpload(row interface{ Scan(...any) error }) (*FileUploadRecord, error) {
	var (
		rec               FileUploadRecord
		workspaceID       sql.NullString
		status            string
		multipartUploadID sql.NullString
		multipartPartSize sql.NullInt64
		completedAt       sql.NullTime
		fileID            sql.NullString
	)
	err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&workspaceID,
		&rec.Pathname,
		&rec.Size,
		&status,
		&multipartUploadID,
		&multipartPartSize,
		&completedAt,
		&fileID,
		&rec.ExpiresAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.WorkspaceID = workspaceID.String
	rec.Status = FileUploadStatus(status)
	rec.MultipartUploadID = multipartUploadID.String
	if multipartPartSize.Valid {
		value := int(multipartPartSize.Int64)
		rec.MultipartPartSize = &value
	}
	if completedAt.Valid {
		value := completedAt.Time
		rec.CompletedAt = &value
	}
	rec.FileID = fileID.String
	return &rec, nil
}

// InitiateUploadInput reserves one pathname/size pair.
type InitiateUploadInput struct {
	Pathname          string
	Size              int
	MultipartPartSize *int
}

// Initiate creates or idempotently resumes the live reservation for pathname.
// A matching active reservation in the same scope is touched; any other live
// pathname owner, size, or multipart part size is a conflict. An elapsed
// reservation returns ErrUploadExpired and is never revived.
func (s *FileUploadStore) Initiate(
	ctx context.Context,
	input InitiateUploadInput,
) (*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Pathname) == "" || input.Size < 0 {
		return nil, ErrInvalidInput
	}
	if input.MultipartPartSize != nil {
		partSize := *input.MultipartPartSize
		if partSize <= 0 || input.Size <= 0 {
			return nil, ErrInvalidInput
		}
		partCount := (input.Size + partSize - 1) / partSize
		if partCount > MaxFileUploadMultipartParts {
			return nil, ErrInvalidInput
		}
	}

	now := s.now()
	expiresAt := now.Add(s.sessionTTL)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("initiate upload", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	live, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE pathname = $1 AND status IN ('active', 'cleaning')
		 ORDER BY created_at DESC, id DESC
		 LIMIT 1 FOR UPDATE`,
		fileUploadColumns,
	), input.Pathname))
	if err != nil {
		return nil, mapWriteError("find live upload", ctx, err)
	}
	if live != nil {
		updated, err := s.resumeOrConflictTx(ctx, tx, live, input, now, expiresAt)
		if err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError("initiate upload", ctx, err)
		}
		return updated, nil
	}

	var partSizeArg any
	if input.MultipartPartSize != nil {
		partSizeArg = *input.MultipartPartSize
	}
	inserted, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`INSERT INTO file_uploads (
			user_id, workspace_id, pathname, size, status,
			multipart_part_size, expires_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, 'active', $5, $6, $7, $7)
		ON CONFLICT DO NOTHING
		RETURNING %s`,
		fileUploadColumns,
	),
		s.userID,
		s.workspaceArg(),
		input.Pathname,
		input.Size,
		partSizeArg,
		expiresAt,
		now,
	))
	if err != nil {
		return nil, mapWriteError("initiate upload", ctx, err)
	}
	if inserted == nil {
		concurrent, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT %s FROM file_uploads
			 WHERE pathname = $1 AND status IN ('active', 'cleaning')
			 ORDER BY created_at DESC, id DESC
			 LIMIT 1 FOR UPDATE`,
			fileUploadColumns,
		), input.Pathname))
		if err != nil {
			return nil, mapWriteError("find concurrent upload", ctx, err)
		}
		if concurrent == nil {
			return nil, ErrUploadConflict
		}
		inserted, err = s.resumeOrConflictTx(ctx, tx, concurrent, input, now, expiresAt)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("initiate upload", ctx, err)
	}
	return inserted, nil
}

func (s *FileUploadStore) resumeOrConflictTx(
	ctx context.Context,
	tx *sql.Tx,
	live *FileUploadRecord,
	input InitiateUploadInput,
	now time.Time,
	expiresAt time.Time,
) (*FileUploadRecord, error) {
	if !s.sameScope(live) || live.Status != FileUploadStatusActive {
		return nil, ErrUploadConflict
	}
	if !live.ExpiresAt.After(now) {
		return nil, ErrUploadExpired
	}
	if live.Size != input.Size ||
		!equalOptionalInt(live.MultipartPartSize, input.MultipartPartSize) {
		return nil, ErrUploadConflict
	}
	touched, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE file_uploads
		 SET expires_at = $1, updated_at = $2
		 WHERE id = $3
		 RETURNING %s`,
		fileUploadColumns,
	), expiresAt, now, live.ID))
	if err != nil {
		return nil, mapWriteError("touch upload", ctx, err)
	}
	if touched == nil {
		return nil, ErrUploadConflict
	}
	return touched, nil
}

func equalOptionalInt(left, right *int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

// FindByID returns one upload in the caller's ownership scope, or (nil, nil)
// when it is missing or belongs to another user/workspace.
func (s *FileUploadStore) FindByID(
	ctx context.Context,
	id string,
) (*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{id}, scopeArgs...)
	rec, err := scanFileUpload(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE id::text = $1 AND (%s)
		 LIMIT 1`,
		fileUploadColumns, scopeSQL,
	), args...))
	if err != nil {
		return nil, mapWriteError("find upload", ctx, err)
	}
	return rec, nil
}

// FindLatestByPathname returns the newest upload for pathname in the caller's
// ownership scope, or (nil, nil) when none exists.
func (s *FileUploadStore) FindLatestByPathname(
	ctx context.Context,
	pathname string,
) (*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(pathname) == "" {
		return nil, nil
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{pathname}, scopeArgs...)
	rec, err := scanFileUpload(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE pathname = $1 AND (%s)
		 ORDER BY created_at DESC, id DESC
		 LIMIT 1`,
		fileUploadColumns, scopeSQL,
	), args...))
	if err != nil {
		return nil, mapWriteError("find upload by pathname", ctx, err)
	}
	return rec, nil
}

// TouchActive extends an active reservation and returns it. Missing/out-of-
// scope rows return (nil, nil); expired active rows return ErrUploadExpired;
// terminal or cleaning rows return ErrUploadInvalidTransition.
func (s *FileUploadStore) TouchActive(
	ctx context.Context,
	id string,
) (*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	now := s.now()
	scopeSQL, scopeArgs := s.ownershipPredicate(4)
	args := append([]any{now.Add(s.sessionTTL), now, id}, scopeArgs...)
	touched, err := scanFileUpload(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE file_uploads
		 SET expires_at = $1, updated_at = $2
		 WHERE id::text = $3 AND (%s) AND status = 'active' AND expires_at > $2
		 RETURNING %s`,
		scopeSQL, fileUploadColumns,
	), args...))
	if err != nil {
		return nil, mapWriteError("touch active upload", ctx, err)
	}
	if touched != nil {
		return touched, nil
	}
	current, err := s.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, nil
	}
	if current.Status == FileUploadStatusActive {
		return nil, ErrUploadExpired
	}
	return nil, ErrUploadInvalidTransition
}

// AttachMultipartUpload persists the S3 multipart upload id on an active
// reservation. Re-attaching the same id is idempotent; a different id conflicts.
func (s *FileUploadStore) AttachMultipartUpload(
	ctx context.Context,
	id string,
	uploadID string,
) (*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" || strings.TrimSpace(uploadID) == "" {
		return nil, ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("attach multipart upload", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{id}, scopeArgs...)
	current, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE id::text = $1 AND (%s)
		 LIMIT 1 FOR UPDATE`,
		fileUploadColumns, scopeSQL,
	), args...))
	if err != nil {
		return nil, mapWriteError("lock upload", ctx, err)
	}
	if current == nil {
		return nil, ErrUploadNotFound
	}
	now := s.now()
	if current.Status != FileUploadStatusActive {
		return nil, ErrUploadInvalidTransition
	}
	if !current.ExpiresAt.After(now) {
		return nil, ErrUploadExpired
	}
	if current.MultipartUploadID != "" {
		if current.MultipartUploadID == uploadID {
			if err := tx.Commit(); err != nil {
				return nil, mapWriteError("attach multipart upload", ctx, err)
			}
			return current, nil
		}
		return nil, ErrUploadConflict
	}
	updated, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE file_uploads
		 SET multipart_upload_id = $1, updated_at = $2
		 WHERE id::text = $3 AND status = 'active'
		 RETURNING %s`,
		fileUploadColumns,
	), uploadID, now, current.ID))
	if err != nil {
		return nil, mapWriteError("attach multipart upload", ctx, err)
	}
	if updated == nil {
		return nil, ErrUploadConflict
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("attach multipart upload", ctx, err)
	}
	return updated, nil
}

func (s *FileUploadStore) claimCleanup(
	ctx context.Context,
	id string,
	op string,
) (*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{id}, scopeArgs...)
	current, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE id::text = $1 AND (%s)
		 LIMIT 1 FOR UPDATE`,
		fileUploadColumns, scopeSQL,
	), args...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if current == nil {
		return nil, nil
	}
	switch current.Status {
	case FileUploadStatusActive:
		now := s.now()
		updated, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
			`UPDATE file_uploads
			 SET status = 'cleaning', updated_at = $1
			 WHERE id::text = $2 AND status = 'active'
			 RETURNING %s`,
			fileUploadColumns,
		), now, current.ID))
		if err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return updated, nil
	case FileUploadStatusCleaning:
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return current, nil
	case FileUploadStatusReleased, FileUploadStatusExpired:
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return current, nil
	default:
		return nil, ErrUploadInvalidTransition
	}
}

// Fail claims an active reservation for cleanup after an operation failure.
// active -> cleaning; already-cleaning/terminal rows are returned idempotently;
// settled rows cannot be failed.
func (s *FileUploadStore) Fail(ctx context.Context, id string) (*FileUploadRecord, error) {
	return s.claimCleanup(ctx, id, "fail upload")
}

// Abort claims an active reservation for explicit caller abort.
// active -> cleaning; already-cleaning/released/expired rows are returned for
// idempotent cleanup; settled rows cannot be aborted.
func (s *FileUploadStore) Abort(ctx context.Context, id string) (*FileUploadRecord, error) {
	return s.claimCleanup(ctx, id, "abort upload")
}

// MarkReleased finalizes object cleanup after an abort (cleaning -> released).
func (s *FileUploadStore) MarkReleased(
	ctx context.Context,
	id string,
) (*FileUploadRecord, error) {
	return s.markTerminal(ctx, id, FileUploadStatusReleased, "mark upload released")
}

// MarkExpired finalizes object cleanup after TTL expiry (cleaning -> expired).
func (s *FileUploadStore) MarkExpired(
	ctx context.Context,
	id string,
) (*FileUploadRecord, error) {
	return s.markTerminal(ctx, id, FileUploadStatusExpired, "mark upload expired")
}

func (s *FileUploadStore) markTerminal(
	ctx context.Context,
	id string,
	target FileUploadStatus,
	op string,
) (*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{id}, scopeArgs...)
	current, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE id::text = $1 AND (%s)
		 LIMIT 1 FOR UPDATE`,
		fileUploadColumns, scopeSQL,
	), args...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if current == nil {
		return nil, nil
	}
	if current.Status == target {
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return current, nil
	}
	if current.Status != FileUploadStatusCleaning {
		return nil, ErrUploadInvalidTransition
	}
	now := s.now()
	updated, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE file_uploads
		 SET status = $1, updated_at = $2
		 WHERE id::text = $3 AND status = 'cleaning'
		 RETURNING %s`,
		fileUploadColumns,
	), string(target), now, current.ID))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if updated == nil {
		return nil, ErrUploadInvalidTransition
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return updated, nil
}

// FileUploadListParams controls scoped upload listing.
type FileUploadListParams struct {
	Statuses       []FileUploadStatus
	PathnamePrefix string
	Limit          *int
	Offset         int
}

// FileUploadListResult is one page of uploads plus the pre-pagination total.
type FileUploadListResult struct {
	Items []*FileUploadRecord
	Total int64
}

// List returns uploads in the caller's scope ordered newest first. Unknown
// statuses or a negative offset return ErrInvalidInput.
func (s *FileUploadStore) List(
	ctx context.Context,
	params FileUploadListParams,
) (FileUploadListResult, error) {
	if err := s.validate(); err != nil {
		return FileUploadListResult{}, err
	}
	if params.Offset < 0 {
		return FileUploadListResult{}, ErrInvalidInput
	}
	if params.Limit != nil && *params.Limit < 0 {
		return FileUploadListResult{}, ErrInvalidInput
	}
	for _, status := range params.Statuses {
		if !status.valid() {
			return FileUploadListResult{}, ErrInvalidInput
		}
	}

	scopeSQL, scopeArgs := s.ownershipPredicate(1)
	conditions := []string{"(" + scopeSQL + ")"}
	args := append([]any(nil), scopeArgs...)
	if params.PathnamePrefix != "" {
		args = append(args, params.PathnamePrefix)
		conditions = append(conditions,
			fmt.Sprintf("starts_with(pathname, $%d)", len(args)))
	}
	if len(params.Statuses) > 0 {
		placeholders := make([]string, 0, len(params.Statuses))
		for _, status := range params.Statuses {
			args = append(args, string(status))
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		}
		conditions = append(conditions,
			"status IN ("+strings.Join(placeholders, ", ")+")")
	}
	where := strings.Join(conditions, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM file_uploads WHERE `+where, args...,
	).Scan(&total); err != nil {
		return FileUploadListResult{}, mapWriteError("count uploads", ctx, err)
	}

	query := fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE %s
		 ORDER BY created_at DESC, id DESC`,
		fileUploadColumns, where,
	)
	if params.Limit != nil {
		args = append(args, *params.Limit)
		query += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if params.Offset > 0 {
		args = append(args, params.Offset)
		query += fmt.Sprintf(" OFFSET $%d", len(args))
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return FileUploadListResult{}, mapWriteError("list uploads", ctx, err)
	}
	defer rows.Close()

	items := make([]*FileUploadRecord, 0)
	for rows.Next() {
		rec, err := scanFileUpload(rows)
		if err != nil {
			return FileUploadListResult{}, mapWriteError("scan upload", ctx, err)
		}
		if rec != nil {
			items = append(items, rec)
		}
	}
	if err := rows.Err(); err != nil {
		return FileUploadListResult{}, mapWriteError("list uploads", ctx, err)
	}
	return FileUploadListResult{Items: items, Total: total}, nil
}

// ClaimExpired claims this scope's expired active reservations (and stale
// cleaning leases) by moving active rows to cleaning. It returns the claimed
// rows for object cleanup; callers finalize each with MarkExpired (or
// MarkReleased after an explicit abort).
func (s *FileUploadStore) ClaimExpired(
	ctx context.Context,
	limit int,
) ([]*FileUploadRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 500
	}
	if limit > 500 {
		limit = 500
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("claim expired uploads", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	now := s.now()
	leaseBefore := now.Add(-s.cleanupLease)
	scopeSQL, scopeArgs := s.ownershipPredicate(3)
	args := append([]any{now, leaseBefore}, scopeArgs...)
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE (%s)
		   AND (
		     (status = 'active' AND expires_at <= $1)
		     OR (status = 'cleaning' AND updated_at <= $2)
		   )
		 ORDER BY expires_at ASC, id ASC
		 LIMIT $%d
		 FOR UPDATE SKIP LOCKED`,
		fileUploadColumns, scopeSQL, len(args),
	), args...)
	if err != nil {
		return nil, mapWriteError("claim expired uploads", ctx, err)
	}

	var candidates []*FileUploadRecord
	for rows.Next() {
		rec, err := scanFileUpload(rows)
		if err != nil {
			rows.Close()
			return nil, mapWriteError("scan expired upload", ctx, err)
		}
		if rec != nil {
			candidates = append(candidates, rec)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapWriteError("claim expired uploads", ctx, err)
	}
	rows.Close()

	claimed := make([]*FileUploadRecord, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Status == FileUploadStatusActive {
			updated, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
				`UPDATE file_uploads
				 SET status = 'cleaning', updated_at = $1
				 WHERE id::text = $2 AND status = 'active'
				 RETURNING %s`,
				fileUploadColumns,
			), now, candidate.ID))
			if err != nil {
				return nil, mapWriteError("claim expired upload", ctx, err)
			}
			if updated != nil {
				claimed = append(claimed, updated)
			}
			continue
		}
		updated, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
			`UPDATE file_uploads
			 SET updated_at = $1
			 WHERE id::text = $2 AND status = 'cleaning'
			 RETURNING %s`,
			fileUploadColumns,
		), now, candidate.ID))
		if err != nil {
			return nil, mapWriteError("renew cleaning lease", ctx, err)
		}
		if updated != nil {
			claimed = append(claimed, updated)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("claim expired uploads", ctx, err)
	}
	return claimed, nil
}

// DeleteTerminal removes this scope's settled/released/expired rows whose
// updated_at is older than TerminalRetention. It is scoped, bounded and
// idempotent; deleting a settled upload row never deletes its files row.
func (s *FileUploadStore) DeleteTerminal(
	ctx context.Context,
	limit int,
) (int64, error) {
	if err := s.validate(); err != nil {
		return 0, err
	}
	if limit <= 0 {
		limit = 500
	}
	if limit > 500 {
		limit = 500
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("delete terminal uploads", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	cutoff := s.now().Add(-s.terminalRetention)
	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{cutoff}, scopeArgs...)
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT id::text FROM file_uploads
		 WHERE (%s)
		   AND status IN ('settled', 'released', 'expired')
		   AND updated_at <= $1
		 ORDER BY updated_at ASC, id ASC
		 LIMIT $%d
		 FOR UPDATE SKIP LOCKED`,
		scopeSQL, len(args),
	), args...)
	if err != nil {
		return 0, mapWriteError("delete terminal uploads", ctx, err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, mapWriteError("scan terminal upload", ctx, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, mapWriteError("delete terminal uploads", ctx, err)
	}
	rows.Close()

	var deleted int64
	for _, id := range ids {
		result, err := tx.ExecContext(ctx,
			`DELETE FROM file_uploads WHERE id::text = $1`, id)
		if err != nil {
			return 0, mapWriteError("delete terminal upload", ctx, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return 0, mapWriteError("delete terminal upload", ctx, err)
		}
		deleted += affected
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("delete terminal uploads", ctx, err)
	}
	return deleted, nil
}

// Complete settles one active upload and creates its files metadata in the
// same transaction. Repeating Complete on an already-settled upload returns the
// existing file without inserting a duplicate. Any file metadata/KB-link/outbox
// failure rolls back both the file row and the upload transition, leaving the
// reservation active for retry.
func (s *FileUploadStore) Complete(
	ctx context.Context,
	id string,
	input CreateFileInput,
) (*FileUploadRecord, *FileRecord, error) {
	if err := s.validate(); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil, ErrInvalidInput
	}
	if strings.TrimSpace(input.FileType) == "" || strings.TrimSpace(input.Name) == "" {
		return nil, nil, ErrInvalidInput
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, mapWriteError("complete upload", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{id}, scopeArgs...)
	current, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM file_uploads
		 WHERE id::text = $1 AND (%s)
		 LIMIT 1 FOR UPDATE`,
		fileUploadColumns, scopeSQL,
	), args...))
	if err != nil {
		return nil, nil, mapWriteError("lock upload", ctx, err)
	}
	if current == nil {
		return nil, nil, nil
	}
	if input.Size != 0 && input.Size != current.Size {
		return nil, nil, ErrInvalidInput
	}
	if input.URL != "" && input.URL != current.Pathname {
		return nil, nil, ErrInvalidInput
	}
	input.Size = current.Size
	input.URL = current.Pathname
	if current.Status == FileUploadStatusSettled {
		file, err := s.findSettledFileTx(ctx, tx, current.FileID)
		if err != nil {
			return nil, nil, err
		}
		if file == nil {
			return nil, nil, ErrUploadConflict
		}
		if !s.settledFileMatchesInput(ctx, tx, file, input) {
			return nil, nil, ErrUploadConflict
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, mapWriteError("complete upload", ctx, err)
		}
		return current, file, nil
	}
	if current.Status != FileUploadStatusActive {
		return nil, nil, ErrUploadInvalidTransition
	}
	now := s.now()
	if !current.ExpiresAt.After(now) {
		return nil, nil, ErrUploadExpired
	}

	file, err := s.fileWrites.createFileTx(ctx, tx, input)
	if err != nil {
		return nil, nil, err
	}
	settled, err := scanFileUpload(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE file_uploads
		 SET status = 'settled', completed_at = $1, file_id = $2, updated_at = $1
		 WHERE id::text = $3 AND status = 'active'
		 RETURNING %s`,
		fileUploadColumns,
	), now, file.ID, current.ID))
	if err != nil {
		return nil, nil, mapWriteError("settle upload", ctx, err)
	}
	if settled == nil {
		return nil, nil, ErrUploadConflict
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, mapWriteError("complete upload", ctx, err)
	}
	return settled, file, nil
}

func (s *FileUploadStore) findSettledFileTx(
	ctx context.Context,
	tx *sql.Tx,
	fileID string,
) (*FileRecord, error) {
	if strings.TrimSpace(fileID) == "" {
		return nil, nil
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{fileID}, scopeArgs...)
	file, err := scanFile(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM files
		 WHERE id = $1 AND (%s)
		 LIMIT 1`,
		fileColumns, scopeSQL,
	), args...))
	if err != nil {
		return nil, mapWriteError("find settled upload file", ctx, err)
	}
	return file, nil
}

func (s *FileUploadStore) settledFileMatchesInput(
	ctx context.Context,
	tx *sql.Tx,
	file *FileRecord,
	input CreateFileInput,
) bool {
	visibility := "public"
	if input.Visibility != nil {
		visibility = *input.Visibility
	}
	if file.FileType != input.FileType ||
		file.Name != input.Name ||
		file.Size != input.Size ||
		file.URL != input.URL ||
		file.FileHash != stringValue(input.FileHash) ||
		file.Source != stringValue(input.Source) ||
		file.ParentID != stringValue(input.ParentID) ||
		file.ClientID != stringValue(input.ClientID) ||
		file.Visibility != visibility {
		return false
	}
	// Parse/embedding tasks are linked onto the settled file after upload
	// completion and are not part of the caller's replay identity. Compare
	// them only when the replay explicitly supplies one, matching the
	// baseline upload retry which never compares async task ids.
	if input.ChunkTaskID != nil && file.ChunkTaskID != *input.ChunkTaskID {
		return false
	}
	if input.EmbeddingTaskID != nil && file.EmbeddingTaskID != *input.EmbeddingTaskID {
		return false
	}
	expectedMetadata := s.fileWrites.scopeFileMetadata(input.Metadata)
	if !metadataMatches(file.Metadata, expectedMetadata) {
		return false
	}
	if input.KnowledgeBaseID != nil && *input.KnowledgeBaseID != "" {
		var exists bool
		err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (
				SELECT 1 FROM knowledge_base_files
				WHERE file_id = $1 AND knowledge_base_id = $2
			)`,
			file.ID, *input.KnowledgeBaseID,
		).Scan(&exists)
		if err != nil || !exists {
			return false
		}
	}
	return true
}

func metadataMatches(actual map[string]any, expected any) bool {
	if expected == nil {
		return actual == nil
	}
	encoded, err := json.Marshal(expected)
	if err != nil {
		return false
	}
	var normalized any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		return false
	}
	expectedMap, ok := normalized.(map[string]any)
	if !ok {
		return false
	}
	return reflect.DeepEqual(actual, expectedMap)
}

func (s FileUploadStatus) valid() bool {
	switch s {
	case FileUploadStatusActive,
		FileUploadStatusCleaning,
		FileUploadStatusSettled,
		FileUploadStatusReleased,
		FileUploadStatusExpired:
		return true
	default:
		return false
	}
}
