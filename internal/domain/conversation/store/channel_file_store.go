package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *ChannelStore) messageFileByID(
	ctx context.Context,
	q dbTX,
	op, attachmentID string,
) (*ChannelMessageFileRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(attachmentID)
	query := fmt.Sprintf(`
		SELECT %s
		FROM channel_message_files cmf
		JOIN files f ON f.id = cmf.file_id
		WHERE cmf.id::text = %s LIMIT 1`, channelMessageFileColumns, idExpr)
	rec, err := scanChannelMessageFile(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ChannelStore) validateChannelFileReference(
	ctx context.Context,
	q dbTX,
	op, fileID string,
) error {
	b := &queryBuilder{}
	idExpr := b.add(fileID)
	scope := b.workspaceScopeQualified("files", s.userID, s.workspaceID, true, true, false)
	var found int
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM files WHERE id = %s AND %s LIMIT 1`, idExpr, scope,
	), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "file reference is missing, deleted or outside caller scope")
	}
	if err != nil {
		return mapDBError(op+" validate file reference", ctx, err)
	}
	return nil
}

func (s *ChannelStore) requireMessageWritePermission(
	op string,
	message *ChannelMessageRecord,
	callerMember *ChannelMemberRecord,
) error {
	author := message.UserID != nil && *message.UserID == s.userID
	role := ""
	if callerMember.Role != nil {
		role = *callerMember.Role
	}
	if !author && !core.CanManageChannel(role) {
		return channelForbiddenError(op, "only the message author or a channel owner/admin may modify attachments")
	}
	return nil
}

// AttachMessageFile links one files row to a channel message with a stable
// sort_order. Requires active channel membership and message authorship or
// owner/admin role; the file must belong to the caller's scope.
func (s *ChannelStore) AttachMessageFile(
	ctx context.Context,
	channelID string,
	input AttachChannelMessageFileInput,
) (*ChannelMessageFileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("attach channel message file", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "attach channel message file"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID := strings.TrimSpace(input.MessageID)
	fileID := strings.TrimSpace(input.FileID)
	if channelID == "" || messageID == "" || fileID == "" {
		return nil, invalidInputError("attach channel message file", "channel id, message id and file id are required")
	}
	if input.SortOrder != nil && *input.SortOrder < 0 {
		return nil, invalidInputError("attach channel message file", "sort order must be non-negative")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin attach channel message file transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "attach channel message file", channelID)
	if err != nil {
		return nil, err
	}
	message, err := s.channelMessageByID(ctx, tx, "attach channel message file", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, channelNotFoundError("attach channel message file", ErrChannelMessageNotFound, "channel message is missing")
	}
	if err := s.requireMessageWritePermission("attach channel message file", message, callerMember); err != nil {
		return nil, err
	}
	if err := s.validateChannelFileReference(ctx, tx, "attach channel message file", fileID); err != nil {
		return nil, err
	}
	sortOrder := 0
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	} else {
		if err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(MAX(sort_order), -1) + 1 FROM channel_message_files WHERE message_id = $1::uuid`,
			messageID,
		).Scan(&sortOrder); err != nil {
			return nil, mapDBError("next channel message file sort order", ctx, err)
		}
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "attach channel message file", channelID, false)
	if err != nil {
		return nil, err
	}
	var attachmentID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO channel_message_files (message_id, file_id, sort_order)
		VALUES ($1::uuid, $2, $3) RETURNING id::text`,
		messageID, fileID, sortOrder,
	).Scan(&attachmentID); err != nil {
		return nil, mapDBError("attach channel message file", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE channel_messages SET version = $3 WHERE channel_id = $1 AND id::text = $2`,
		channelID, messageID, version,
	); err != nil {
		return nil, mapDBError("update channel message version for file", ctx, err)
	}
	rec, err := s.messageFileByID(ctx, tx, "attach channel message file", attachmentID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit attach channel message file", ctx, err)
	}
	return rec, nil
}

// DetachMessageFile removes one file attachment from a channel message.
// Returns 0 when the attachment does not exist.
func (s *ChannelStore) DetachMessageFile(
	ctx context.Context,
	channelID, messageID, fileID string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("detach channel message file", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "detach channel message file"); err != nil {
		return 0, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	fileID = strings.TrimSpace(fileID)
	if channelID == "" || messageID == "" || fileID == "" {
		return 0, invalidInputError("detach channel message file", "channel id, message id and file id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin detach channel message file transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "detach channel message file", channelID)
	if err != nil {
		return 0, err
	}
	message, err := s.channelMessageByID(ctx, tx, "detach channel message file", channelID, messageID)
	if err != nil {
		return 0, err
	}
	if message == nil {
		return 0, channelNotFoundError("detach channel message file", ErrChannelMessageNotFound, "channel message is missing")
	}
	if err := s.requireMessageWritePermission("detach channel message file", message, callerMember); err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM channel_message_files
		WHERE message_id = $1::uuid AND file_id = $2`,
		messageID, fileID,
	)
	if err != nil {
		return 0, mapDBError("detach channel message file", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("detach channel message file rows affected", ctx, err)
	}
	if affected == 0 {
		if err := tx.Commit(); err != nil {
			return 0, mapDBError("commit detach channel message file", ctx, err)
		}
		return 0, nil
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "detach channel message file", channelID, false)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE channel_messages SET version = $3 WHERE channel_id = $1 AND id::text = $2`,
		channelID, messageID, version,
	); err != nil {
		return 0, mapDBError("update channel message version for file detach", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit detach channel message file", ctx, err)
	}
	return affected, nil
}

// QueryMessageFiles lists files attached to one message of a visible channel
// ordered by sort_order then attachment id, carrying files metadata.
func (s *ChannelStore) QueryMessageFiles(
	ctx context.Context,
	channelID, messageID string,
) ([]*ChannelMessageFileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query channel message files", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return nil, invalidInputError("query channel message files", "channel id and message id are required")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel message files", channelID); err != nil {
		return nil, err
	}
	message, err := s.channelMessageByID(ctx, s.db, "query channel message files", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, channelNotFoundError("query channel message files", ErrChannelMessageNotFound, "channel message is missing")
	}
	b := &queryBuilder{}
	msgExpr := b.add(messageID)
	query := fmt.Sprintf(`
		SELECT %s
		FROM channel_message_files cmf
		JOIN files f ON f.id = cmf.file_id
		WHERE cmf.message_id = %s::uuid
		ORDER BY cmf.sort_order ASC, cmf.id ASC`, channelMessageFileColumns, msgExpr)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query channel message files", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelMessageFileRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelMessageFile(rows)
		if scanErr != nil {
			return nil, mapDBError("scan channel message file row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate channel message file rows", ctx, err)
	}
	return items, nil
}

// QueryMessageFilesPage lists files attached to one message of a visible
// channel ordered by sort_order then attachment id, with pagination and total.
func (s *ChannelStore) QueryMessageFilesPage(
	ctx context.Context,
	channelID, messageID string,
	current, pageSize int,
) (QueryChannelMessageFilesResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelMessageFilesResult{}, ErrNilDB
	}
	if err := contextError("query channel message files page", ctx); err != nil {
		return QueryChannelMessageFilesResult{}, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return QueryChannelMessageFilesResult{}, invalidInputError("query channel message files page", "channel id and message id are required")
	}
	if pageSize == 0 {
		pageSize = DefaultChannelOpsPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelMessageFilesResult{}, invalidInputError("query channel message files page", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelMessageFilesResult{}, invalidInputError("query channel message files page", "pagination offset overflow")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel message files page", channelID); err != nil {
		return QueryChannelMessageFilesResult{}, err
	}
	message, err := s.channelMessageByID(ctx, s.db, "query channel message files page", channelID, messageID)
	if err != nil {
		return QueryChannelMessageFilesResult{}, err
	}
	if message == nil {
		return QueryChannelMessageFilesResult{}, channelNotFoundError("query channel message files page", ErrChannelMessageNotFound, "channel message is missing")
	}
	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM channel_message_files WHERE message_id = $1::uuid`, messageID,
	).Scan(&total); err != nil {
		return QueryChannelMessageFilesResult{}, mapDBError("count channel message files", ctx, err)
	}
	query := fmt.Sprintf(`
		SELECT %s
		FROM channel_message_files cmf
		JOIN files f ON f.id = cmf.file_id
		WHERE cmf.message_id = $1::uuid
		ORDER BY cmf.sort_order ASC, cmf.id ASC
		LIMIT $2 OFFSET $3`, channelMessageFileColumns)
	rows, err := s.db.QueryContext(ctx, query, messageID, pageSize, offset)
	if err != nil {
		return QueryChannelMessageFilesResult{}, mapDBError("query channel message files page", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelMessageFileRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelMessageFile(rows)
		if scanErr != nil {
			return QueryChannelMessageFilesResult{}, mapDBError("scan channel message file row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelMessageFilesResult{}, mapDBError("iterate channel message file rows", ctx, err)
	}
	return QueryChannelMessageFilesResult{Items: items, Total: total}, nil
}
