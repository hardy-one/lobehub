package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// DocumentLikeSummaryLikersLimit mirrors DOCUMENT_LIKE_SUMMARY_LIKERS_LIMIT
// in packages/database/src/models/documentLike.ts.
const DocumentLikeSummaryLikersLimit = 200

// DocumentLikeStoreOptions configures a per-request DocumentLikeStore.
type DocumentLikeStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// DocumentLikeLiker is the caller-safe profile projection of one liker.
type DocumentLikeLiker struct {
	ID       string
	Username *string
	FullName *string
	Avatar   *string
}

// DocumentLikeSummary is the aggregate like state for one document.
type DocumentLikeSummary struct {
	Total  int64
	Liked  bool
	Likers []DocumentLikeLiker
}

// DocumentLikeResult is returned by Like.
type DocumentLikeResult struct {
	Created              bool
	DocumentAuthorUserID string
	Summary              DocumentLikeSummary
}

// DocumentUnlikeResult is returned by Unlike.
type DocumentUnlikeResult struct {
	Removed              bool
	DocumentAuthorUserID string
	Summary              DocumentLikeSummary
}

// DocumentLikeStore reads and writes public.document_likes for one workspace
// caller. It is immutable after construction and safe for concurrent use.
type DocumentLikeStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewDocumentLikeStore creates a per-request like store. A nil db is accepted;
// operations then return ErrNilDB.
func NewDocumentLikeStore(db *sql.DB, opts DocumentLikeStoreOptions) *DocumentLikeStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	return &DocumentLikeStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: workspaceID,
		now:         now,
	}
}

func (s *DocumentLikeStore) validate() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" || s.workspaceID == "" {
		return ErrInvalidInput
	}
	return nil
}

func (s *DocumentLikeStore) lockDocument(
	ctx context.Context,
	tx *sql.Tx,
	documentID string,
	mode string,
) (string, error) {
	var userID string
	err := tx.QueryRowContext(ctx, `
		SELECT user_id FROM documents
		WHERE id = $1 AND workspace_id = $2
		  AND is_deleted IS NOT TRUE
		  AND NOT COALESCE(metadata ? 'agentShare', false)
		  AND NOT EXISTS (
			SELECT 1 FROM files
			WHERE files.id = documents.file_id
			  AND COALESCE(files.metadata ? 'agentShare', false)
		  )
		LIMIT 1 `+mode, documentID, s.workspaceID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrDocumentNotFound
	}
	if err != nil {
		return "", err
	}
	return userID, nil
}

func (s *DocumentLikeStore) summarizeInTx(
	ctx context.Context,
	tx *sql.Tx,
	documentID string,
	knownLiked *bool,
) (DocumentLikeSummary, error) {
	var total int64
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM document_likes
		WHERE document_id = $1 AND workspace_id = $2`,
		documentID, s.workspaceID).Scan(&total); err != nil {
		return DocumentLikeSummary{}, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT u.id, u.username, u.full_name, u.avatar
		FROM document_likes dl
		JOIN users u ON u.id = dl.user_id
		WHERE dl.document_id = $1 AND dl.workspace_id = $2
		ORDER BY dl.created_at DESC, dl.id DESC
		LIMIT $3`, documentID, s.workspaceID, DocumentLikeSummaryLikersLimit)
	if err != nil {
		return DocumentLikeSummary{}, err
	}
	defer func() { _ = rows.Close() }()
	likers := make([]DocumentLikeLiker, 0)
	for rows.Next() {
		var (
			liker                      DocumentLikeLiker
			username, fullName, avatar sql.NullString
		)
		if err := rows.Scan(&liker.ID, &username, &fullName, &avatar); err != nil {
			return DocumentLikeSummary{}, err
		}
		liker.Username = nullableStringPtr(username)
		liker.FullName = nullableStringPtr(fullName)
		liker.Avatar = nullableStringPtr(avatar)
		likers = append(likers, liker)
	}
	if err := rows.Err(); err != nil {
		return DocumentLikeSummary{}, err
	}
	liked := false
	if knownLiked != nil {
		liked = *knownLiked
	} else {
		var probe int
		err := tx.QueryRowContext(ctx, `
			SELECT 1 FROM document_likes
			WHERE document_id = $1 AND user_id = $2 AND workspace_id = $3
			LIMIT 1`, documentID, s.userID, s.workspaceID).Scan(&probe)
		if err == nil {
			liked = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return DocumentLikeSummary{}, err
		}
	}
	return DocumentLikeSummary{Total: total, Liked: liked, Likers: likers}, nil
}

// Like inserts the caller's like idempotently under a document row lock and
// returns the post-write summary.
func (s *DocumentLikeStore) Like(ctx context.Context, documentID string) (*DocumentLikeResult, error) {
	const op = "like document"
	if err := s.validate(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, invalidInputError(op, "document id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	author, err := s.lockDocument(ctx, tx, documentID, "FOR UPDATE")
	if err != nil {
		if errors.Is(err, ErrDocumentNotFound) {
			return nil, err
		}
		return nil, mapWriteError(op, ctx, err)
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO document_likes (document_id, user_id, workspace_id, created_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (document_id, user_id) DO NOTHING`,
		documentID, s.userID, s.workspaceID, s.now())
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	created := affected > 0
	known := true
	summary, err := s.summarizeInTx(ctx, tx, documentID, &known)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &DocumentLikeResult{Created: created, DocumentAuthorUserID: author, Summary: summary}, nil
}

// Unlike removes the caller's like idempotently under a document row lock and
// returns the post-write summary.
func (s *DocumentLikeStore) Unlike(ctx context.Context, documentID string) (*DocumentUnlikeResult, error) {
	const op = "unlike document"
	if err := s.validate(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, invalidInputError(op, "document id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	author, err := s.lockDocument(ctx, tx, documentID, "FOR UPDATE")
	if err != nil {
		if errors.Is(err, ErrDocumentNotFound) {
			return nil, err
		}
		return nil, mapWriteError(op, ctx, err)
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM document_likes
		WHERE document_id = $1 AND user_id = $2 AND workspace_id = $3`,
		documentID, s.userID, s.workspaceID)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	removed := affected > 0
	known := false
	summary, err := s.summarizeInTx(ctx, tx, documentID, &known)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &DocumentUnlikeResult{Removed: removed, DocumentAuthorUserID: author, Summary: summary}, nil
}

// Summary reads the aggregate like state for a visible live document under a
// shared document lock.
func (s *DocumentLikeStore) Summary(ctx context.Context, documentID string) (*DocumentLikeSummary, error) {
	const op = "document like summary"
	if err := s.validate(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, invalidInputError(op, "document id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := s.lockDocument(ctx, tx, documentID, "FOR SHARE"); err != nil {
		if errors.Is(err, ErrDocumentNotFound) {
			return nil, err
		}
		return nil, mapWriteError(op, ctx, err)
	}
	summary, err := s.summarizeInTx(ctx, tx, documentID, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &summary, nil
}
