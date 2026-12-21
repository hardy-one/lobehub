package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ArtboardCommentRecord mirrors one public.artboard_comments row.
type ArtboardCommentRecord struct {
	ID              string
	ArtboardID      string
	ParentCommentID *string
	AuthorUserID    *string
	AuthorAgentID   *string
	PageID          *string
	GroupID         *string
	BoardID         *string
	Content         string
	DeliveredAt     *time.Time
	ResolvedAt      *time.Time
	ResolvedByID    *string
	Metadata        map[string]any
	CreatedAt       time.Time
}

// ArtboardCommentCreate is the root comment payload.
type ArtboardCommentCreate struct {
	ArtboardID    string
	AuthorUserID  string
	AuthorAgentID *string
	PageID        *string
	GroupID       *string
	BoardID       *string
	Content       string
	ClientID      string
	Metadata      map[string]any
}

const artboardCommentColumns = `c.id::text, c.artboard_id,
	c.parent_comment_id::text, c.author_user_id, c.author_agent_id,
	c.page_id, c.group_id, c.board_id::text, c.content, c.delivered_at,
	c.resolved_at, c.resolved_by_user_id, c.metadata, c.created_at`

func scanArtboardComment(row rowScanner) (*ArtboardCommentRecord, error) {
	var (
		rec                             ArtboardCommentRecord
		parent, authorUser, authorAgent sql.NullString
		page, groupID, board            sql.NullString
		deliveredAt, resolvedAt         sql.NullTime
		resolvedBy                      sql.NullString
		metadataRaw                     []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.ArtboardID, &parent, &authorUser, &authorAgent,
		&page, &groupID, &board, &rec.Content, &deliveredAt, &resolvedAt,
		&resolvedBy, &metadataRaw, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.ParentCommentID = nullableString(parent)
	rec.AuthorUserID = nullableString(authorUser)
	rec.AuthorAgentID = nullableString(authorAgent)
	rec.PageID = nullableString(page)
	rec.GroupID = nullableString(groupID)
	rec.BoardID = nullableString(board)
	rec.DeliveredAt = nullableTime(deliveredAt)
	rec.ResolvedAt = nullableTime(resolvedAt)
	rec.ResolvedByID = nullableString(resolvedBy)
	rec.Metadata, _ = decodeJSONObject(metadataRaw)
	return &rec, nil
}

// ListComments returns all comments of an artboard in creation order.
func (s *ArtboardStore) ListComments(
	ctx context.Context,
	artboardID string,
) ([]ArtboardCommentRecord, error) {
	artboard, err := s.FindByID(ctx, artboardID)
	if err != nil {
		return nil, err
	}
	if artboard == nil {
		return nil, ErrArtboardNotFound
	}
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM artboard_comments c
		WHERE c.artboard_id = $1
		ORDER BY c.created_at ASC, c.id ASC`, artboardCommentColumns),
		artboardID)
	if err != nil {
		return nil, mapDBError("list artboard comments", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	comments := make([]ArtboardCommentRecord, 0)
	for rows.Next() {
		rec, scanErr := scanArtboardComment(rows)
		if scanErr != nil {
			return nil, mapDBError("scan artboard comment", ctx, scanErr)
		}
		comments = append(comments, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate artboard comments", ctx, err)
	}
	return comments, nil
}

// CreateComment inserts one root comment.
func (s *ArtboardStore) CreateComment(
	ctx context.Context,
	input ArtboardCommentCreate,
) (*ArtboardCommentRecord, error) {
	artboard, err := s.FindByID(ctx, input.ArtboardID)
	if err != nil {
		return nil, err
	}
	if artboard == nil {
		return nil, ErrArtboardNotFound
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return nil, fmt.Errorf("%w: comment content is required", ErrArtboardInvalid)
	}
	clientID := strings.TrimSpace(input.ClientID)
	if clientID == "" {
		clientID = uuid.NewString()
	}
	id := uuid.NewString()
	now := s.now()
	var metadata any
	if len(input.Metadata) > 0 {
		raw, err := encodeJSONObject(input.Metadata)
		if err != nil {
			return nil, err
		}
		metadata = raw
	}
	_, err = s.q.ExecContext(ctx, `
		INSERT INTO artboard_comments (
			id, artboard_id, parent_comment_id, author_user_id, author_agent_id,
			user_id, workspace_id, page_id, group_id, board_id, content,
			client_id, metadata, created_at, updated_at, accessed_at
		) VALUES (
			$1::uuid, $2, NULL, $3, $4, $5, $6, $7, $8, $9::uuid, $10,
			$11, $12::jsonb, $13, $13, $13
		)`,
		id, input.ArtboardID, input.AuthorUserID, nullableStringArg(input.AuthorAgentID),
		artboard.UserID, nullableStringArg(artboard.WorkspaceID),
		nullableStringArg(input.PageID), nullableStringArg(input.GroupID),
		nullableStringArg(input.BoardID), content, clientID, metadata, now,
	)
	if err != nil {
		return nil, mapDBError("create artboard comment", ctx, err)
	}
	return &ArtboardCommentRecord{
		ID: id, ArtboardID: input.ArtboardID,
		AuthorUserID:  nonEmptyStringPtr(input.AuthorUserID),
		AuthorAgentID: input.AuthorAgentID, PageID: input.PageID,
		GroupID: input.GroupID, BoardID: input.BoardID, Content: content,
		Metadata: input.Metadata, CreatedAt: now,
	}, nil
}

func nonEmptyStringPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	copied := value
	return &copied
}

// ReplyComment inserts a reply attached to the root of commentID's thread.
func (s *ArtboardStore) ReplyComment(
	ctx context.Context,
	commentID, content string,
	authorAgentID *string,
) (*ArtboardCommentRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	target, err := s.findReachableComment(ctx, commentID)
	if err != nil {
		return nil, err
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("%w: comment content is required", ErrArtboardInvalid)
	}
	rootID := target.ID
	if target.ParentCommentID != nil && *target.ParentCommentID != "" {
		rootID = *target.ParentCommentID
	}
	artboard, err := s.FindByID(ctx, target.ArtboardID)
	if err != nil {
		return nil, err
	}
	if artboard == nil {
		return nil, ErrArtboardNotFound
	}
	id := uuid.NewString()
	now := s.now()
	_, err = s.q.ExecContext(ctx, `
		INSERT INTO artboard_comments (
			id, artboard_id, parent_comment_id, author_user_id, author_agent_id,
			user_id, workspace_id, page_id, content, client_id,
			created_at, updated_at, accessed_at
		) VALUES (
			$1::uuid, $2, $3::uuid, $4, $5, $6, $7, $8, $9, $10,
			$11, $11, $11
		)`,
		id, target.ArtboardID, rootID, s.scope.userID, nullableStringArg(authorAgentID),
		artboard.UserID, nullableStringArg(artboard.WorkspaceID),
		nullableStringArg(target.PageID), content, uuid.NewString(), now,
	)
	if err != nil {
		return nil, mapDBError("reply artboard comment", ctx, err)
	}
	return &ArtboardCommentRecord{
		ID: id, ArtboardID: target.ArtboardID, ParentCommentID: &rootID,
		AuthorUserID: nonEmptyStringPtr(s.scope.userID), AuthorAgentID: authorAgentID,
		PageID: target.PageID, Content: content, CreatedAt: now,
	}, nil
}

// ResolveComment marks a root thread resolved.
func (s *ArtboardStore) ResolveComment(
	ctx context.Context,
	commentID string,
) (*ArtboardCommentRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	target, err := s.findReachableComment(ctx, commentID)
	if err != nil {
		return nil, err
	}
	if target.ParentCommentID != nil && *target.ParentCommentID != "" {
		return nil, fmt.Errorf("%w: only a thread root can be resolved", ErrArtboardCommentInvalid)
	}
	now := s.now()
	_, err = s.q.ExecContext(ctx, `
		UPDATE artboard_comments
		SET resolved_at = $1, resolved_by_user_id = $2, updated_at = $1, accessed_at = $1
		WHERE id = $3::uuid AND parent_comment_id IS NULL`,
		now, s.scope.userID, commentID)
	if err != nil {
		return nil, mapDBError("resolve artboard comment", ctx, err)
	}
	target.ResolvedAt = &now
	target.ResolvedByID = nonEmptyStringPtr(s.scope.userID)
	return target, nil
}

func (s *ArtboardStore) findReachableComment(
	ctx context.Context,
	commentID string,
) (*ArtboardCommentRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" {
		return nil, ErrArtboardCommentNotFound
	}
	b := &workSQLBuilder{}
	where := s.artboardAccessSQL(b, "a")
	idArg := b.bind(commentID)
	rec, err := scanArtboardComment(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM artboard_comments c
		INNER JOIN artboards a ON a.id = c.artboard_id
		WHERE c.id = %s::uuid AND %s
		LIMIT 1`, artboardCommentColumns, idArg, where), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArtboardCommentNotFound
	}
	if err != nil {
		return nil, mapDBError("find artboard comment", ctx, err)
	}
	return rec, nil
}

// MarkDelivered stamps delivered_at on comments that had no delivery record.
func (s *ArtboardStore) MarkDelivered(
	ctx context.Context,
	commentIDs []string,
) error {
	if len(commentIDs) == 0 {
		return nil
	}
	now := s.now()
	for _, id := range commentIDs {
		if _, err := s.q.ExecContext(ctx, `
			UPDATE artboard_comments
			SET delivered_at = COALESCE(delivered_at, $1)
			WHERE id = $2::uuid`, now, id); err != nil {
			return mapDBError("mark artboard comment delivered", ctx, err)
		}
	}
	return nil
}
