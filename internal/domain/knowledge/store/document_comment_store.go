package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

const (
	// DefaultDocumentCommentThreadLimit mirrors the baseline listThreads
	// default page size.
	DefaultDocumentCommentThreadLimit = 20
	// DefaultDocumentCommentReplyLimit mirrors listReplies' default page size.
	DefaultDocumentCommentReplyLimit = 50
	// MaxDocumentCommentPageLimit mirrors the router pageSchema upper bound.
	MaxDocumentCommentPageLimit = 50
)

// DocumentCommentSelectionAnchor aliases the core anchor type so callers of
// the store need not import core explicitly.
type DocumentCommentSelectionAnchor = core.DocumentCommentSelectionAnchor

// DocumentCommentStoreOptions configures a per-request DocumentCommentStore.
type DocumentCommentStoreOptions struct {
	// UserID is the authenticated caller and comment author.
	UserID string
	// WorkspaceID selects workspace mode. Document comments require a
	// non-blank workspace scope; nil/blank values fail validation.
	WorkspaceID *string
	// Clock supplies created_at / updated_at / deleted_at writes.
	Clock func() time.Time
}

// DocumentCommentRecord is one public.document_comments row plus its
// mentioned workspace member ids.
type DocumentCommentRecord struct {
	ID               string
	DocumentID       string
	ParentCommentID  *string
	ReplyToCommentID *string
	AuthorUserID     *string
	WorkspaceID      string
	Content          string
	EditorData       any
	ClientID         string
	SelectionAnchor  *DocumentCommentSelectionAnchor
	DeletedAt        *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
	MentionedUserIDs []string
}

// CreateDocumentCommentInput is the writable payload for
// DocumentCommentStore.Create.
type CreateDocumentCommentInput struct {
	DocumentID       string
	ClientID         string
	Content          string
	EditorData       any
	ParentCommentID  *string
	SelectionAnchor  *DocumentCommentSelectionAnchor
	MentionedUserIDs []string
}

// CreateDocumentCommentResult mirrors the baseline DocumentCommentModel.create
// result fields used by callers.
type CreateDocumentCommentResult struct {
	Comment              *DocumentCommentRecord
	IsDuplicate          bool
	AddedMentionUserIDs  []string
	DocumentAuthorUserID string
	ParentAuthorUserID   *string
}

// DocumentCommentUpdate is the patch accepted by DocumentCommentStore.Update.
type DocumentCommentUpdate struct {
	Content          Optional[string]
	EditorData       Optional[any]
	MentionedUserIDs Optional[[]string]
}

// UpdateDocumentCommentResult mirrors the baseline update result.
type UpdateDocumentCommentResult struct {
	Comment             *DocumentCommentRecord
	AddedMentionUserIDs []string
}

// DocumentCommentDeleteOptions configures Delete.
type DocumentCommentDeleteOptions struct {
	// OverrideAuthorScope allows deleting a comment authored by another user
	// (mirroring the baseline moderator delete:all path).
	OverrideAuthorScope bool
}

// DocumentCommentThreadsParams controls ListThreads pagination/filtering.
type DocumentCommentThreadsParams struct {
	DocumentID string
	Anchored   *bool
	Cursor     string
	Limit      int
}

// DocumentCommentThread pairs one root with its reply count.
type DocumentCommentThread struct {
	Root       *DocumentCommentRecord
	ReplyCount int64
}

// DocumentCommentThreadsPage is one keyset page of root threads.
type DocumentCommentThreadsPage struct {
	Items      []DocumentCommentThread
	NextCursor string
}

// DocumentCommentRepliesParams controls ListReplies pagination.
type DocumentCommentRepliesParams struct {
	RootCommentID string
	Cursor        string
	Limit         int
}

// DocumentCommentRepliesPage is one keyset page of replies.
type DocumentCommentRepliesPage struct {
	Items      []*DocumentCommentRecord
	NextCursor string
	Total      *int64
}

// DocumentCommentAnchorRecord is one anchored root reference.
type DocumentCommentAnchorRecord struct {
	ID              string
	SelectionAnchor DocumentCommentSelectionAnchor
}

// DocumentCommentStore reads and writes public.document_comments and
// public.document_comment_mentions for one workspace caller.
//
// It is immutable after construction and safe for concurrent use. Construct
// one per request so caller and workspace scope never leak across requests.
type DocumentCommentStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewDocumentCommentStore creates a per-request comment store. A nil db is
// accepted so callers may construct one unconditionally; operations then
// return ErrNilDB.
func NewDocumentCommentStore(db *sql.DB, opts DocumentCommentStoreOptions) *DocumentCommentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	return &DocumentCommentStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: workspaceID,
		now:         now,
	}
}

func (s *DocumentCommentStore) validate() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" {
		return ErrInvalidInput
	}
	if s.workspaceID == "" {
		return ErrInvalidInput
	}
	return nil
}

const documentCommentColumns = `id::text, document_id, parent_comment_id::text,
	reply_to_comment_id::text, author_user_id, workspace_id, content, editor_data,
	client_id, selection_anchor, deleted_at, created_at, updated_at`

func scanDocumentComment(row rowScanner) (*DocumentCommentRecord, error) {
	var (
		rec       DocumentCommentRecord
		parentID  sql.NullString
		replyToID sql.NullString
		authorID  sql.NullString
		editorRaw []byte
		anchorRaw []byte
		deletedAt sql.NullTime
	)
	err := row.Scan(
		&rec.ID, &rec.DocumentID, &parentID, &replyToID, &authorID,
		&rec.WorkspaceID, &rec.Content, &editorRaw, &rec.ClientID,
		&anchorRaw, &deletedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.ParentCommentID = nullableStringPtr(parentID)
	rec.ReplyToCommentID = nullableStringPtr(replyToID)
	rec.AuthorUserID = nullableStringPtr(authorID)
	rec.EditorData = decodeJSONValue(editorRaw)
	if len(anchorRaw) > 0 {
		var decoded *DocumentCommentSelectionAnchor
		if err := json.Unmarshal(anchorRaw, &decoded); err != nil {
			return nil, fmt.Errorf("decode selection_anchor: %w", err)
		}
		rec.SelectionAnchor = decoded
	}
	if deletedAt.Valid {
		value := deletedAt.Time
		rec.DeletedAt = &value
	}
	return &rec, nil
}

type socialQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func loadDocumentCommentMentions(
	ctx context.Context,
	q socialQueryer,
	workspaceID string,
	commentIDs []string,
) (map[string][]string, error) {
	out := make(map[string][]string, len(commentIDs))
	if len(commentIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(commentIDs)+1)
	args = append(args, workspaceID)
	placeholders := make([]string, len(commentIDs))
	for i, id := range commentIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, id)
	}
	query := fmt.Sprintf(`SELECT comment_id::text, mentioned_user_id
		FROM document_comment_mentions
		WHERE workspace_id = $1 AND comment_id::text IN (%s)
		ORDER BY comment_id::text, created_at, mentioned_user_id`,
		strings.Join(placeholders, ", "))
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var commentID, userID string
		if err := rows.Scan(&commentID, &userID); err != nil {
			return nil, err
		}
		out[commentID] = append(out[commentID], userID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func attachDocumentCommentMentions(
	ctx context.Context,
	q socialQueryer,
	workspaceID string,
	records ...*DocumentCommentRecord,
) error {
	if len(records) == 0 {
		return nil
	}
	ids := make([]string, 0, len(records))
	for _, rec := range records {
		if rec != nil {
			ids = append(ids, rec.ID)
		}
	}
	mentions, err := loadDocumentCommentMentions(ctx, q, workspaceID, ids)
	if err != nil {
		return err
	}
	for _, rec := range records {
		if rec != nil {
			rec.MentionedUserIDs = mentions[rec.ID]
		}
	}
	return nil
}

func normalizeStringList(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

// FilterActiveWorkspaceMemberIDs keeps candidate member ids that are active
// members of the store's workspace, preserving first-seen order and dropping
// duplicates and the caller themself (the baseline mention validator excludes
// the actor).
func (s *DocumentCommentStore) FilterActiveWorkspaceMemberIDs(
	ctx context.Context,
	candidateIDs []string,
) ([]string, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	candidates := normalizeStringList(candidateIDs)
	filtered := candidates[:0]
	for _, id := range candidates {
		if id != s.userID {
			filtered = append(filtered, id)
		}
	}
	candidates = filtered
	if len(candidates) == 0 {
		return []string{}, nil
	}
	placeholders := make([]string, len(candidates))
	args := make([]any, 0, len(candidates)+1)
	args = append(args, s.workspaceID)
	for i, id := range candidates {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, id)
	}
	query := fmt.Sprintf(`SELECT user_id FROM workspace_members
		WHERE workspace_id = $1 AND deleted_at IS NULL
		AND user_id IN (%s)`, strings.Join(placeholders, ", "))
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("filter active workspace members", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	active := make(map[string]struct{})
	for rows.Next() {
		var userID string
		if err := rows.Scan(&userID); err != nil {
			return nil, mapWriteError("filter active workspace members", ctx, err)
		}
		active[userID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("filter active workspace members", ctx, err)
	}
	out := make([]string, 0, len(candidates))
	for _, id := range candidates {
		if _, ok := active[id]; ok {
			out = append(out, id)
		}
	}
	return out, nil
}

func encodeDocumentCommentAnchor(anchor *DocumentCommentSelectionAnchor) (any, error) {
	if anchor == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(anchor)
	if err != nil {
		return nil, fmt.Errorf("encode selection_anchor: %w", err)
	}
	return string(encoded), nil
}

// Create inserts one root comment or reply idempotently by
// (document_id, author_user_id, client_id), persisting validated mentions in
// the same transaction. A reply drops any supplied anchor and inherits the
// root thread's anchor.
func (s *DocumentCommentStore) Create(
	ctx context.Context,
	input CreateDocumentCommentInput,
) (*CreateDocumentCommentResult, error) {
	const op = "create document comment"
	if err := s.validate(); err != nil {
		return nil, err
	}
	input.DocumentID = strings.TrimSpace(input.DocumentID)
	input.ClientID = strings.TrimSpace(input.ClientID)
	if input.DocumentID == "" || input.ClientID == "" {
		return nil, invalidInputError(op, "document id and client id are required")
	}
	parentID := ""
	if input.ParentCommentID != nil {
		parentID = strings.TrimSpace(*input.ParentCommentID)
	}
	editorArg, err := encodeJSONArg("editor_data", input.EditorData)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	anchorArg, err := encodeDocumentCommentAnchor(input.SelectionAnchor)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	mentioned := normalizeStringList(input.MentionedUserIDs)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var documentAuthor string
	err = tx.QueryRowContext(ctx, `
		SELECT user_id FROM documents
		WHERE id = $1 AND workspace_id = $2
		  AND is_deleted IS NOT TRUE
		  AND NOT COALESCE(metadata ? 'agentShare', false)
		  AND NOT EXISTS (
			SELECT 1 FROM files
			WHERE files.id = documents.file_id
			  AND COALESCE(files.metadata ? 'agentShare', false)
		  )
		LIMIT 1 FOR UPDATE`, input.DocumentID, s.workspaceID).Scan(&documentAuthor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}

	var (
		resolvedParentID *string
		replyToID        *string
		parentAuthorID   *string
	)
	if parentID != "" {
		var (
			parentRowID     string
			parentDocID     string
			parentCommentID sql.NullString
			parentAuthor    sql.NullString
			parentDeletedAt sql.NullTime
		)
		err := tx.QueryRowContext(ctx, `
			SELECT id::text, document_id, parent_comment_id::text, author_user_id, deleted_at
			FROM document_comments
			WHERE id::text = $1 AND workspace_id = $2
			LIMIT 1 FOR KEY SHARE`, parentID, s.workspaceID).Scan(
			&parentRowID, &parentDocID, &parentCommentID, &parentAuthor, &parentDeletedAt,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDocumentCommentParentNotFound
		}
		if err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		if parentDocID != input.DocumentID {
			return nil, ErrDocumentCommentParentNotFound
		}
		if parentCommentID.Valid {
			value := parentCommentID.String
			resolvedParentID = &value
			replyToID = &parentRowID
		} else {
			resolvedParentID = &parentRowID
		}
		if !parentDeletedAt.Valid && parentAuthor.Valid {
			value := parentAuthor.String
			parentAuthorID = &value
		}
	}

	now := s.now()
	if resolvedParentID != nil {
		anchorArg = nil
	}
	inserted, err := scanDocumentComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO document_comments (
			document_id, parent_comment_id, reply_to_comment_id, author_user_id,
			workspace_id, content, editor_data, client_id, selection_anchor,
			created_at, updated_at
		) VALUES (
			$1, $2::uuid, $3::uuid, $4, $5, $6, $7::jsonb, $8, $9::jsonb, $10, $11
		)
		ON CONFLICT (document_id, author_user_id, client_id) DO NOTHING
		RETURNING %s`, documentCommentColumns),
		input.DocumentID, nullableString(resolvedParentID), nullableString(replyToID),
		s.userID, s.workspaceID, input.Content, editorArg, input.ClientID, anchorArg,
		now, now,
	))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if inserted != nil {
		for _, mentionedUserID := range mentioned {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO document_comment_mentions
					(comment_id, mentioned_user_id, workspace_id, created_at)
				VALUES ($1::uuid, $2, $3, $4)
				ON CONFLICT (comment_id, mentioned_user_id) DO NOTHING`,
				inserted.ID, mentionedUserID, s.workspaceID, now); err != nil {
				return nil, mapWriteError(op, ctx, err)
			}
		}
		if err := attachDocumentCommentMentions(ctx, tx, s.workspaceID, inserted); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return &CreateDocumentCommentResult{
			Comment:              inserted,
			IsDuplicate:          false,
			AddedMentionUserIDs:  mentioned,
			DocumentAuthorUserID: documentAuthor,
			ParentAuthorUserID:   parentAuthorID,
		}, nil
	}

	existing, err := scanDocumentComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM document_comments
		WHERE document_id = $1 AND workspace_id = $2
		  AND author_user_id = $3 AND client_id = $4
		LIMIT 1`, documentCommentColumns),
		input.DocumentID, s.workspaceID, s.userID, input.ClientID))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if existing == nil {
		return nil, mapWriteError(op, ctx, errors.New("duplicate comment row not found"))
	}
	if err := attachDocumentCommentMentions(ctx, tx, s.workspaceID, existing); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &CreateDocumentCommentResult{
		Comment:              existing,
		IsDuplicate:          true,
		AddedMentionUserIDs:  []string{},
		DocumentAuthorUserID: documentAuthor,
		ParentAuthorUserID:   parentAuthorID,
	}, nil
}

// Update edits one live comment authored by the caller (enforced by the
// store's user scope) and diffs its mention rows when MentionedUserIDs is
// supplied.
func (s *DocumentCommentStore) Update(
	ctx context.Context,
	id string,
	patch DocumentCommentUpdate,
) (*UpdateDocumentCommentResult, error) {
	const op = "update document comment"
	if err := s.validate(); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "comment id is required")
	}
	if !patch.Content.Set && !patch.EditorData.Set && !patch.MentionedUserIDs.Set {
		return nil, invalidInputError(op, "at least one field is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		authorID  sql.NullString
		deletedAt sql.NullTime
	)
	err = tx.QueryRowContext(ctx, `
		SELECT author_user_id, deleted_at FROM document_comments
		WHERE id::text = $1 AND workspace_id = $2
		LIMIT 1 FOR UPDATE`, id, s.workspaceID).Scan(&authorID, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDocumentCommentNotFound
	}
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if !authorID.Valid || authorID.String != s.userID || deletedAt.Valid {
		return nil, ErrDocumentCommentForbidden
	}

	setParts := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if patch.Content.Set {
		args = append(args, patch.Content.Value)
		setParts = append(setParts, fmt.Sprintf("content = $%d", len(args)))
	}
	if patch.EditorData.Set {
		editorArg, encodeErr := encodeJSONArg("editor_data", patch.EditorData.Value)
		if encodeErr != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, encodeErr)
		}
		args = append(args, editorArg)
		setParts = append(setParts, fmt.Sprintf("editor_data = $%d::jsonb", len(args)))
	}
	args = append(args, s.now())
	setParts = append(setParts, fmt.Sprintf("updated_at = $%d", len(args)))
	args = append(args, id, s.workspaceID, s.userID)
	idPos := len(args) - 2
	wsPos := len(args) - 1
	userPos := len(args)
	updated, err := scanDocumentComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE document_comments SET %s
		WHERE id::text = $%d AND workspace_id = $%d AND author_user_id = $%d
		  AND deleted_at IS NULL
		RETURNING %s`,
		strings.Join(setParts, ", "), idPos, wsPos, userPos, documentCommentColumns),
		args...))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if updated == nil {
		return nil, ErrDocumentCommentForbidden
	}

	added := []string{}
	if patch.MentionedUserIDs.Set {
		next := normalizeStringList(patch.MentionedUserIDs.Value)
		existingRows, queryErr := tx.QueryContext(ctx, `
			SELECT mentioned_user_id FROM document_comment_mentions
			WHERE comment_id::text = $1 AND workspace_id = $2
			ORDER BY mentioned_user_id`, id, s.workspaceID)
		if queryErr != nil {
			return nil, mapWriteError(op, ctx, queryErr)
		}
		existingSet := make(map[string]struct{})
		for existingRows.Next() {
			var mentionedUserID string
			if scanErr := existingRows.Scan(&mentionedUserID); scanErr != nil {
				_ = existingRows.Close()
				return nil, mapWriteError(op, ctx, scanErr)
			}
			existingSet[mentionedUserID] = struct{}{}
		}
		if rowsErr := existingRows.Err(); rowsErr != nil {
			_ = existingRows.Close()
			return nil, mapWriteError(op, ctx, rowsErr)
		}
		_ = existingRows.Close()

		nextSet := make(map[string]struct{}, len(next))
		for _, mentionedUserID := range next {
			nextSet[mentionedUserID] = struct{}{}
			if _, exists := existingSet[mentionedUserID]; !exists {
				added = append(added, mentionedUserID)
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO document_comment_mentions
						(comment_id, mentioned_user_id, workspace_id, created_at)
					VALUES ($1::uuid, $2, $3, $4)
					ON CONFLICT (comment_id, mentioned_user_id) DO NOTHING`,
					id, mentionedUserID, s.workspaceID, s.now()); err != nil {
					return nil, mapWriteError(op, ctx, err)
				}
			}
		}
		removed := make([]string, 0)
		for mentionedUserID := range existingSet {
			if _, keep := nextSet[mentionedUserID]; !keep {
				removed = append(removed, mentionedUserID)
			}
		}
		for _, mentionedUserID := range removed {
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM document_comment_mentions
				WHERE comment_id::text = $1 AND workspace_id = $2
				  AND mentioned_user_id = $3`, id, s.workspaceID, mentionedUserID); err != nil {
				return nil, mapWriteError(op, ctx, err)
			}
		}
	}
	if err := attachDocumentCommentMentions(ctx, tx, s.workspaceID, updated); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &UpdateDocumentCommentResult{Comment: updated, AddedMentionUserIDs: added}, nil
}

// Delete removes or tombstones one comment. Roots with replies are tombstoned
// (content/editorData cleared, mentions deleted, deleted_at stamped); leaf
// comments are hard-deleted and a tombstoned parent is purged when its last
// reply disappears. It returns "soft", "hard" or "" when no eligible row
// matched.
func (s *DocumentCommentStore) Delete(
	ctx context.Context,
	id string,
	options ...DocumentCommentDeleteOptions,
) (string, error) {
	const op = "delete document comment"
	if err := s.validate(); err != nil {
		return "", err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", invalidInputError(op, "comment id is required")
	}
	override := false
	if len(options) > 0 {
		override = options[0].OverrideAuthorScope
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	conditions := "id::text = $1 AND workspace_id = $2"
	args := []any{id, s.workspaceID}
	if !override {
		conditions += " AND author_user_id = $3"
		args = append(args, s.userID)
	}
	var (
		candidateID sql.NullString
		parentID    sql.NullString
		deletedAt   sql.NullTime
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id::text, parent_comment_id::text, deleted_at
		FROM document_comments WHERE %s LIMIT 1`, conditions), args...).Scan(
		&candidateID, &parentID, &deletedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	if !candidateID.Valid || deletedAt.Valid {
		return "", nil
	}

	var rootID string
	if parentID.Valid {
		rootID = parentID.String
	} else {
		rootID = id
	}
	var lockedRoot string
	err = tx.QueryRowContext(ctx, `
		SELECT id::text FROM document_comments
		WHERE id::text = $1 AND workspace_id = $2 AND parent_comment_id IS NULL
		LIMIT 1 FOR UPDATE`, rootID, s.workspaceID).Scan(&lockedRoot)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapWriteError(op, ctx, err)
	}

	// Re-read under the root lock so a concurrent delete cannot race.
	var recheckDeleted sql.NullTime
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT deleted_at FROM document_comments WHERE %s LIMIT 1`, conditions),
		args...).Scan(&recheckDeleted)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	if recheckDeleted.Valid {
		return "", nil
	}

	var replyCount int64
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM document_comments
		WHERE workspace_id = $1 AND parent_comment_id::text = $2`,
		s.workspaceID, id).Scan(&replyCount); err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	now := s.now()
	if replyCount > 0 {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM document_comment_mentions
			WHERE comment_id::text = $1 AND workspace_id = $2`, id, s.workspaceID); err != nil {
			return "", mapWriteError(op, ctx, err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE document_comments
			SET content = '', editor_data = NULL, deleted_at = $3, updated_at = $3
			WHERE id::text = $1 AND workspace_id = $2`,
			id, s.workspaceID, now); err != nil {
			return "", mapWriteError(op, ctx, err)
		}
		if err := tx.Commit(); err != nil {
			return "", mapWriteError(op, ctx, err)
		}
		return "soft", nil
	}

	if _, err := tx.ExecContext(ctx, `
		DELETE FROM document_comments WHERE id::text = $1 AND workspace_id = $2`,
		id, s.workspaceID); err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	if parentID.Valid {
		var parentDeleted sql.NullTime
		err := tx.QueryRowContext(ctx, `
			SELECT deleted_at FROM document_comments
			WHERE id::text = $1 AND workspace_id = $2 LIMIT 1`,
			parentID.String, s.workspaceID).Scan(&parentDeleted)
		if err == nil && parentDeleted.Valid {
			var siblings int64
			if err := tx.QueryRowContext(ctx, `
				SELECT count(*) FROM document_comments
				WHERE workspace_id = $1 AND parent_comment_id::text = $2`,
				s.workspaceID, parentID.String).Scan(&siblings); err != nil {
				return "", mapWriteError(op, ctx, err)
			}
			if siblings == 0 {
				if _, err := tx.ExecContext(ctx, `
					DELETE FROM document_comments WHERE id::text = $1 AND workspace_id = $2`,
					parentID.String, s.workspaceID); err != nil {
					return "", mapWriteError(op, ctx, err)
				}
			}
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", mapWriteError(op, ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return "", mapWriteError(op, ctx, err)
	}
	return "hard", nil
}

// FindByID returns one comment in the store's workspace, including tombstoned
// roots, or nil when missing/out-of-scope.
func (s *DocumentCommentStore) FindByID(
	ctx context.Context,
	id string,
) (*DocumentCommentRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	rec, err := scanDocumentComment(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM document_comments
		WHERE id::text = $1 AND workspace_id = $2 LIMIT 1`,
		documentCommentColumns), id, s.workspaceID))
	if err != nil {
		return nil, mapWriteError("find document comment", ctx, err)
	}
	if rec == nil {
		return nil, nil
	}
	if err := attachDocumentCommentMentions(ctx, s.db, s.workspaceID, rec); err != nil {
		return nil, mapWriteError("find document comment mentions", ctx, err)
	}
	return rec, nil
}

func encodeDocumentCommentCursor(createdAt time.Time, id string) string {
	return createdAt.UTC().Format(time.RFC3339Nano) + "|" + id
}

func decodeDocumentCommentCursor(cursor string) (time.Time, string, error) {
	if cursor == "" {
		return time.Time{}, "", nil
	}
	separator := strings.LastIndex(cursor, "|")
	if separator <= 0 || separator == len(cursor)-1 {
		return time.Time{}, "", fmt.Errorf("%w: invalid cursor", ErrInvalidInput)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, cursor[:separator])
	if err != nil {
		return time.Time{}, "", fmt.Errorf("%w: invalid cursor", ErrInvalidInput)
	}
	id := cursor[separator+1:]
	// Comments use UUID ids; validating the cursor id keeps malformed cursors
	// out of SQL casts.
	if !isUUIDString(id) {
		return time.Time{}, "", fmt.Errorf("%w: invalid cursor", ErrInvalidInput)
	}
	return createdAt, id, nil
}

func isUUIDString(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return false
			}
		}
	}
	return true
}

// ListThreads returns root comments of a document ordered by (created_at,id)
// ascending with keyset cursor pagination, optional anchored filtering and
// live reply counts.
func (s *DocumentCommentStore) ListThreads(
	ctx context.Context,
	params DocumentCommentThreadsParams,
) (*DocumentCommentThreadsPage, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	documentID := strings.TrimSpace(params.DocumentID)
	if documentID == "" {
		return nil, invalidInputError("list document comment threads", "document id is required")
	}
	limit := params.Limit
	if limit == 0 {
		limit = DefaultDocumentCommentThreadLimit
	}
	if limit < 1 || limit > MaxDocumentCommentPageLimit {
		return nil, invalidInputError("list document comment threads", "limit must be 1..50")
	}
	cursorTime, cursorID, err := decodeDocumentCommentCursor(params.Cursor)
	if err != nil {
		return nil, err
	}

	args := []any{documentID, s.workspaceID}
	conditions := []string{
		"document_id = $1", "workspace_id = $2", "parent_comment_id IS NULL",
	}
	if params.Anchored != nil {
		if *params.Anchored {
			conditions = append(conditions, "selection_anchor IS NOT NULL")
		} else {
			conditions = append(conditions, "selection_anchor IS NULL")
		}
	}
	if params.Cursor != "" {
		args = append(args, cursorTime, cursorID)
		conditions = append(conditions, fmt.Sprintf(
			"(created_at, id) > ($%d::timestamptz, $%d::uuid)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	query := fmt.Sprintf(`SELECT %s FROM document_comments
		WHERE %s ORDER BY created_at ASC, id ASC LIMIT $%d`,
		documentCommentColumns, strings.Join(conditions, " AND "), len(args))
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("list document comment threads", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	roots := make([]*DocumentCommentRecord, 0, limit+1)
	for rows.Next() {
		rec, scanErr := scanDocumentComment(rows)
		if scanErr != nil {
			return nil, mapWriteError("list document comment threads", ctx, scanErr)
		}
		if rec != nil {
			roots = append(roots, rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("list document comment threads", ctx, err)
	}
	hasMore := len(roots) > limit
	if hasMore {
		roots = roots[:limit]
	}
	if len(roots) == 0 {
		return &DocumentCommentThreadsPage{Items: []DocumentCommentThread{}}, nil
	}

	rootArgs := []any{s.workspaceID}
	placeholders := make([]string, len(roots))
	for i, root := range roots {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		rootArgs = append(rootArgs, root.ID)
	}
	countRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT parent_comment_id::text, count(*) FROM document_comments
		WHERE workspace_id = $1 AND deleted_at IS NULL
		  AND parent_comment_id::text IN (%s)
		GROUP BY parent_comment_id::text`, strings.Join(placeholders, ", ")), rootArgs...)
	if err != nil {
		return nil, mapWriteError("count document comment replies", ctx, err)
	}
	counts := make(map[string]int64, len(roots))
	for countRows.Next() {
		var parentID string
		var total int64
		if scanErr := countRows.Scan(&parentID, &total); scanErr != nil {
			_ = countRows.Close()
			return nil, mapWriteError("count document comment replies", ctx, scanErr)
		}
		counts[parentID] = total
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return nil, mapWriteError("count document comment replies", ctx, err)
	}
	_ = countRows.Close()
	if err := attachDocumentCommentMentions(ctx, s.db, s.workspaceID, roots...); err != nil {
		return nil, mapWriteError("load document comment threads", ctx, err)
	}
	items := make([]DocumentCommentThread, 0, len(roots))
	for _, root := range roots {
		items = append(items, DocumentCommentThread{Root: root, ReplyCount: counts[root.ID]})
	}
	var nextCursor string
	if hasMore {
		last := roots[len(roots)-1]
		nextCursor = encodeDocumentCommentCursor(last.CreatedAt, last.ID)
	}
	return &DocumentCommentThreadsPage{Items: items, NextCursor: nextCursor}, nil
}

// ListReplies returns the replies under one root in ascending (created_at,id)
// order with keyset pagination. Total is the live reply count and is only
// populated on the first (uncursored) page.
func (s *DocumentCommentStore) ListReplies(
	ctx context.Context,
	params DocumentCommentRepliesParams,
) (*DocumentCommentRepliesPage, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	rootID := strings.TrimSpace(params.RootCommentID)
	if rootID == "" {
		return nil, invalidInputError("list document comment replies", "root comment id is required")
	}
	limit := params.Limit
	if limit == 0 {
		limit = DefaultDocumentCommentReplyLimit
	}
	if limit < 1 || limit > MaxDocumentCommentPageLimit {
		return nil, invalidInputError("list document comment replies", "limit must be 1..50")
	}
	cursorTime, cursorID, err := decodeDocumentCommentCursor(params.Cursor)
	if err != nil {
		return nil, err
	}
	args := []any{rootID, s.workspaceID}
	conditions := []string{"parent_comment_id::text = $1", "workspace_id = $2"}
	if params.Cursor != "" {
		args = append(args, cursorTime, cursorID)
		conditions = append(conditions, fmt.Sprintf(
			"(created_at, id) > ($%d::timestamptz, $%d::uuid)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM document_comments
		WHERE %s ORDER BY created_at ASC, id ASC LIMIT $%d`,
		documentCommentColumns, strings.Join(conditions, " AND "), len(args)), args...)
	if err != nil {
		return nil, mapWriteError("list document comment replies", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*DocumentCommentRecord, 0, limit+1)
	for rows.Next() {
		rec, scanErr := scanDocumentComment(rows)
		if scanErr != nil {
			return nil, mapWriteError("list document comment replies", ctx, scanErr)
		}
		if rec != nil {
			items = append(items, rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("list document comment replies", ctx, err)
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	if err := attachDocumentCommentMentions(ctx, s.db, s.workspaceID, items...); err != nil {
		return nil, mapWriteError("load document comment replies", ctx, err)
	}
	var total *int64
	if params.Cursor == "" {
		var count int64
		if err := s.db.QueryRowContext(ctx, `
			SELECT count(*) FROM document_comments
			WHERE parent_comment_id::text = $1 AND workspace_id = $2
			  AND deleted_at IS NULL`, rootID, s.workspaceID).Scan(&count); err != nil {
			return nil, mapWriteError("count document comment replies", ctx, err)
		}
		total = &count
	}
	var nextCursor string
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		nextCursor = encodeDocumentCommentCursor(last.CreatedAt, last.ID)
	}
	return &DocumentCommentRepliesPage{Items: items, NextCursor: nextCursor, Total: total}, nil
}

// ListAnchors returns every anchored root of a document ordered by
// (created_at,id), including tombstoned roots that still carry replies.
func (s *DocumentCommentStore) ListAnchors(
	ctx context.Context,
	documentID string,
) ([]DocumentCommentAnchorRecord, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, invalidInputError("list document comment anchors", "document id is required")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, selection_anchor FROM document_comments
		WHERE document_id = $1 AND workspace_id = $2
		  AND parent_comment_id IS NULL AND selection_anchor IS NOT NULL
		ORDER BY created_at ASC, id ASC`, documentID, s.workspaceID)
	if err != nil {
		return nil, mapWriteError("list document comment anchors", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]DocumentCommentAnchorRecord, 0)
	for rows.Next() {
		var (
			id     string
			raw    []byte
			anchor *DocumentCommentSelectionAnchor
		)
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, mapWriteError("list document comment anchors", ctx, err)
		}
		if len(raw) == 0 {
			continue
		}
		if err := json.Unmarshal(raw, &anchor); err != nil {
			return nil, mapWriteError("list document comment anchors", ctx, err)
		}
		if anchor == nil {
			continue
		}
		items = append(items, DocumentCommentAnchorRecord{ID: id, SelectionAnchor: *anchor})
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("list document comment anchors", ctx, err)
	}
	return items, nil
}

// Summary counts live (non-tombstoned) comments for a document in the store's
// workspace.
func (s *DocumentCommentStore) Summary(ctx context.Context, documentID string) (int64, error) {
	if err := s.validate(); err != nil {
		return 0, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return 0, invalidInputError("document comment summary", "document id is required")
	}
	var total int64
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM document_comments
		WHERE document_id = $1 AND workspace_id = $2 AND deleted_at IS NULL`,
		documentID, s.workspaceID).Scan(&total); err != nil {
		return 0, mapWriteError("document comment summary", ctx, err)
	}
	return total, nil
}
